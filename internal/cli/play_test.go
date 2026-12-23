package cli_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
	"golang.org/x/sys/unix"
	_ "modernc.org/sqlite" // to break a board and to read what a command wrote
)

// fakeGH stands for the GitHub command line tool: logged in, and every repository is unknown.
const fakeGH = `#!/bin/sh
if [ "$1" = auth ]; then exit 0; fi
printf 'HTTP/2.0 404 Not Found\r\nContent-Type: application/json\r\n\r\n{"message": "Not Found"}'
echo 'gh: Not Found (HTTP 404)' >&2
exit 1
`

// player runs one case in a folder of its own.
type player struct {
	*masker

	bench *bench
	spec  transcript
}

func play(t *testing.T, b *bench, spec transcript) {
	from, err := b.base(spec.Base)
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(b.folder, "cases", spec.Name)
	if err := os.CopyFS(work, os.DirFS(from.folder)); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(work) }() // hundreds of boards at once would fill the disk
	p := &player{masker: newMasker(work, b.known, from.analysed), bench: b, spec: spec}
	if err := p.configure(); err != nil {
		t.Fatal(err)
	}
	before := p.state(t)
	for i, s := range spec.Steps {
		if s.Args == nil {
			if err := p.prepare(s); err != nil {
				t.Fatal(err)
			}
			before = p.state(t)
			continue
		}
		got := p.run(t, s)
		after := p.state(t)
		p.changes(&got, before, after)
		before = after
		differences := compare(s.Want, got)
		switch {
		case len(differences) == 0:
		case *update:
			spec.Steps[i].fresh = &got
			t.Logf("recorded anew: $ checky %s\n%s", strings.Join(s.Args, " "), strings.Join(differences, "\n"))
		default:
			t.Errorf("$ checky %s\n%s", strings.Join(s.Args, " "), strings.Join(differences, "\n"))
		}
	}
}

func (p *player) configure() error {
	for name, change := range p.spec.Repos {
		data, err := os.ReadFile(filepath.Join(testdata, change.From, "config.yaml"))
		if err != nil {
			return err
		}
		fields := make(map[string]yaml.Node) // nodes, so a date stays a date
		if err := yaml.Unmarshal(data, &fields); err != nil {
			return err
		}
		set := maps.Clone(change.Set)
		if set == nil {
			set = make(map[string]any)
		}
		set["name"] = name
		for key, value := range set {
			text, err := json.Marshal(value) // which is YAML too
			if err != nil {
				return err
			}
			var document yaml.Node
			if err := yaml.Unmarshal(text, &document); err != nil {
				return err
			}
			fields[key] = *document.Content[0]
		}
		for _, key := range change.Drop {
			delete(fields, key)
		}
		if data, err = yaml.Marshal(fields); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(p.work, "config", "repos", name+".yaml"), data, 0o644); err != nil {
			return err
		}
	}
	if !p.spec.GH {
		return nil
	}
	if err := os.Mkdir(filepath.Join(p.work, "bin"), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(p.work, "bin", "gh"), []byte(fakeGH), 0o755)
}

var backupName = regexp.MustCompile(`\{backup:([\w-]+):(\d+)\}`)

// fill puts the values of this run in the place of the placeholders.
func (p *player) fill(text string) string {
	text = strings.NewReplacer("{work}", p.work, "{today}", time.Now().UTC().Format(time.DateOnly)).Replace(text)
	return backupName.ReplaceAllStringFunc(text, func(match string) string {
		groups := backupName.FindStringSubmatch(match)
		entries, _ := os.ReadDir(filepath.Join(p.work, "data", "backup", groups[1])) // sorted by name
		number, _ := strconv.Atoi(groups[2])
		if number > len(entries) {
			return match
		}
		return entries[number-1].Name()
	})
}

// prepare changes the folder between two commands.
func (p *player) prepare(s step) error {
	for path, text := range s.Write {
		target := filepath.Join(p.work, path)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, []byte(p.fill(text)), 0o644); err != nil {
			return err
		}
	}
	for _, path := range s.Remove {
		if err := os.RemoveAll(filepath.Join(p.work, path)); err != nil {
			return err
		}
	}
	if s.Cache != "" {
		target := filepath.Join(p.work, "cache")
		if err := os.RemoveAll(target); err != nil {
			return err
		}
		if err := os.CopyFS(target, os.DirFS(filepath.Join(testdata, s.Cache))); err != nil {
			return err
		}
	}
	if s.Git != nil {
		if err := runGit(filepath.Join(p.work, "repos"), s.Git...); err != nil {
			return err
		}
	}
	if s.SQL != "" {
		if err := execute(filepath.Join(p.work, s.Board), s.SQL); err != nil {
			return err
		}
	}
	if s.Rename == nil {
		return nil
	}
	target := filepath.Join(p.work, s.Rename[1])
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	return os.Rename(filepath.Join(p.work, p.fill(s.Rename[0])), target)
}

func execute(board, statements string) error {
	db, err := sql.Open("sqlite", board)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	_, err = db.Exec(statements)
	return err
}

// run runs a command to its end.
func (p *player) run(t *testing.T, s step) outcome {
	t.Helper()
	env := make(map[string]string)
	for _, more := range []map[string]string{p.spec.Env, s.Env} {
		for name, value := range more {
			env[name] = p.fill(value)
		}
	}
	args := make([]string, len(s.Args))
	for i, arg := range s.Args {
		args[i] = p.fill(arg)
	}
	if n := len(p.steps); n > 0 { // two rounds in one second would have the same id
		time.Sleep(time.Until(p.steps[n-1].to.Add(1050 * time.Millisecond)))
	}
	cmd := p.bench.command(p.work, env, args...)
	if p.spec.GH {
		cmd.Env = append(cmd.Env, "PATH="+p.work+"/bin:"+filepath.Join(p.bench.folder, "path")+":/usr/bin:/bin")
	}
	release := p.hold(t, s.Hold)
	defer release()
	var stdout, stderr lockedBuffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	began := time.Now()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	timeout := time.AfterFunc(patience, func() { _ = cmd.Process.Kill() })
	defer timeout.Stop()
	ended := make(chan struct{})
	go func() {
		_ = cmd.Wait() // the exit code says it
		close(ended)
	}()
	if s.When != nil {
		p.await(t, *s.When, &stdout, &stderr, ended)
		if s.Signal == "" {
			release()
		} else if err := cmd.Process.Signal(unix.SignalNum(s.Signal)); err != nil {
			t.Errorf("send %s: %v", s.Signal, err)
		}
	}
	<-ended
	p.steps = append(p.steps, spanSince(began))
	return p.outcome(cmd.ProcessState.ExitCode(), stdout.String(), stderr.String())
}

// hold takes the locks another command would hold.
func (p *player) hold(t *testing.T, locks map[string]string) (release func()) {
	t.Helper()
	var held []*os.File
	for path, mode := range locks {
		target := filepath.Join(p.work, path)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		file, err := os.OpenFile(target, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		how := unix.LOCK_SH
		if mode == "exclusive" {
			how = unix.LOCK_EX
		}
		if err := unix.Flock(int(file.Fd()), how); err != nil {
			t.Fatal(err)
		}
		held = append(held, file)
	}
	return func() {
		for _, file := range held {
			_ = unix.Flock(int(file.Fd()), unix.LOCK_UN) // a child process may hold a copy of the descriptor
			_ = file.Close()
		}
		held = nil
	}
}

// await returns when a command has come to a point, or has ended.
func (p *player) await(t *testing.T, c condition, stdout, stderr fmt.Stringer, ended <-chan struct{}) {
	t.Helper()
	reached := func() bool {
		switch {
		case c.Stderr != "":
			return strings.Contains(stderr.String(), c.Stderr)
		case c.Stdout != "":
			return strings.Contains(stdout.String(), c.Stdout)
		}
		data, err := os.ReadFile(filepath.Join(p.work, "results", c.Status+".status.json"))
		var state map[string]any
		if err != nil || decode(data, &state) != nil {
			return false
		}
		for name, value := range c.Fields {
			if state[name] != value {
				return false
			}
		}
		return true
	}
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for !reached() {
		select {
		case <-ended:
			return
		case <-tick.C:
		}
	}
}

// lockedBuffer is a buffer that is read while a process writes to it.
type lockedBuffer struct {
	mu   sync.Mutex
	data bytes.Buffer
}

func (b *lockedBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.data.Write(data)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.data.String()
}
