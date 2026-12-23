package cli_test

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const testdata = "../../testdata"

// patience is how long one command may take on a busy machine.
const patience = 5 * time.Minute

// examples names the repository of each base folder. local is shop without its name on GitHub.
var examples = map[string]string{"shop": "shop", "bazaar": "bazaar", "local": "shop"}

// bench holds the folders the cases start from: clones without a board and clones with the board of a full round.
type bench struct {
	folder  string
	program string
	known   map[string]bool // ids of the notes of the recorded rounds. No time is in them

	mu    sync.Mutex
	bases map[string]func() (base, error)
}

// base is a prepared folder. analysed is when its board was written.
type base struct {
	folder   string
	analysed span
}

type span struct{ from, to time.Time }

func (s span) holds(t time.Time) bool { return !t.Before(s.from) && !t.After(s.to) }

// spanSince counts whole seconds, as the times in the files do.
func spanSince(began time.Time) span { return span{began.Add(-time.Second), time.Now()} }

func newBench(t *testing.T) *bench {
	t.Helper()
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b := &bench{folder: folder, program: program, known: knownNotes(t), bases: make(map[string]func() (base, error))}
	git, err := exec.LookPath("git")
	if err == nil {
		err = os.Mkdir(filepath.Join(folder, "path"), 0o755)
	}
	if err == nil {
		err = os.Symlink(git, filepath.Join(folder, "path", "git"))
	}
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func knownNotes(t *testing.T) map[string]bool {
	t.Helper()
	paths, err := filepath.Glob(testdata + "/*/golden/*/notes.jsonl.gz")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no recorded rounds in %s: %v", testdata, err)
	}
	known := make(map[string]bool)
	for _, path := range paths {
		lines := json.NewDecoder(strings.NewReader(unzipped(t, path)))
		for {
			var note struct {
				ID string `json:"id"`
			}
			if err := lines.Decode(&note); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				t.Fatalf("%s: %v", path, err)
			}
			known[note.ID] = true
		}
	}
	return known
}

func unzipped(t *testing.T, path string) string {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	reader, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	text, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// base returns a prepared folder by its name, for example "shop" or "shop+board". It is made when a case first asks.
func (b *bench) base(name string) (base, error) {
	b.mu.Lock()
	prepare := b.bases[name]
	if prepare == nil {
		prepare = sync.OnceValues(func() (base, error) {
			if plain, found := strings.CutSuffix(name, "+board"); found {
				return b.analyse(plain)
			}
			return b.clone(name)
		})
		b.bases[name] = prepare
	}
	b.mu.Unlock()
	return prepare()
}

func (b *bench) clone(name string) (base, error) {
	folder, example := filepath.Join(b.folder, "base", name), examples[name]
	for _, sub := range []string{"repos", "home", "config/repos"} {
		if err := os.MkdirAll(filepath.Join(folder, sub), 0o755); err != nil {
			return base{}, err
		}
	}
	for _, file := range []string{"ranking.yaml", "personas.yaml", "models.yaml"} {
		if err := copyFile(testdata+"/config/"+file, filepath.Join(folder, "config", file)); err != nil {
			return base{}, err
		}
	}
	config, err := os.ReadFile(filepath.Join(testdata, example, "config.yaml"))
	if err != nil {
		return base{}, err
	}
	var lines []string
	for line := range strings.Lines(string(config)) {
		if name != "local" || !strings.HasPrefix(line, "github:") {
			lines = append(lines, line)
		}
	}
	if err := os.WriteFile(filepath.Join(folder, "config", "repos", example+".yaml"), []byte(strings.Join(lines, "")), 0o644); err != nil {
		return base{}, err
	}
	if err := os.CopyFS(filepath.Join(folder, "cache"), os.DirFS(filepath.Join(testdata, example, "cache"))); err != nil {
		return base{}, err
	}
	bundle, err := filepath.Abs(filepath.Join(testdata, example, "repo.bundle"))
	if err != nil {
		return base{}, err
	}
	return base{folder: folder}, runGit(folder, "clone", "-q", "-b", "main", bundle, "repos/"+example)
}

// analyse makes a base with the board of a full round.
func (b *bench) analyse(name string) (base, error) {
	from, err := b.base(name)
	if err != nil {
		return base{}, err
	}
	folder := from.folder + "+board"
	if err := os.CopyFS(folder, os.DirFS(from.folder)); err != nil {
		return base{}, err
	}
	began := time.Now()
	cmd := b.command(folder, nil, "run", examples[name], "--llm", "fake")
	if out, err := cmd.CombinedOutput(); err != nil {
		return base{}, fmt.Errorf("the base round of %s: %w\n%s", name, err, out)
	}
	done := base{folder: folder, analysed: spanSince(began)}
	time.Sleep(1100 * time.Millisecond) // no step of a case shares a second with this round
	return done, nil
}

// command returns checky in a folder, with nothing of the machine but the path of git. The proxy is a closed port, so no
// request can leave.
func (b *bench) command(work string, extra map[string]string, args ...string) *exec.Cmd {
	env := map[string]string{
		asChecky: "1",
		"PATH":   filepath.Join(b.folder, "path") + ":/usr/bin:/bin", "HOME": work + "/home", "TZ": "UTC", "LC_ALL": "C.UTF-8",
		"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1",
		"HTTPS_PROXY": "http://127.0.0.1:9", "HTTP_PROXY": "http://127.0.0.1:9",
		"CHECKY_ROOT": work, "CHECKY_CONFIG": work + "/config", "CHECKY_ENV_FILE": work + "/no.env",
		"CHECKY_DATA": work + "/data", "CHECKY_RESULTS_DIR": work + "/results", "CHECKY_REPOS": work + "/repos",
		"CHECKY_FIXTURE_CACHE": work + "/cache", "CHECKY_LLM_CACHE": "off",
	}
	for name, value := range extra {
		env[name] = value
	}
	cmd := exec.Command(b.program, args...)
	cmd.Dir = work
	for name, value := range env {
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	return cmd
}

func runGit(folder string, args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Dir = folder
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "HOME=" + folder}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git %v: %w: %s", args, err, out)
	}
	return nil
}

func copyFile(from, to string) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, data, 0o644)
}
