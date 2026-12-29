package plugin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/hashicorp/go-hclog"
	goplugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/Project-Checky/Checky/internal/atomicfile"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/sdk/pluginv1"
)

const (
	startLimit = 10 * time.Second // to start and to describe itself
	retryAfter = 10 * time.Minute // a program that did not start is left alone for this long
	grace      = 2 * time.Second  // for a plugin to wind down before it is killed
	outputKept = 4000             // bytes of what the plugin printed last, for the error of a crash
	hostID     = 1                // broker id of the host service. Every process has a broker of its own
)

// described is a plugin whose thinkers are known.
type described struct {
	entry

	path     string // of the program
	code     string // hash of the program and of the files among its arguments
	thinkers []*pluginv1.Manifest
}

// open returns a plugin with its thinkers. It starts the program unless an earlier call already did.
func (l *loader) open(e entry) (*described, error) {
	path, err := l.program(e)
	if err != nil {
		return nil, err
	}
	hash, code, err := codeOf(path, e.Command[1:])
	if err != nil {
		return nil, err
	}
	if e.SHA256 != "" && !strings.EqualFold(e.SHA256, hash) {
		return nil, fmt.Errorf("the program has the hash %s and not the one in the list", hash)
	}
	d := &described{entry: e, path: path, code: code}
	key := d.key()
	l.mu.Lock()
	known := l.known[key]
	l.mu.Unlock()
	if known != nil {
		return known, nil
	}
	if reason := l.failedBefore(key); reason != "" {
		return nil, &failedEarlier{reason}
	}
	// started only to ask, because many commands read the catalogue and never run a thinker
	p, err := start(context.Background(), d)
	if err != nil {
		l.rememberFailure(key, err)
		return nil, err
	}
	p.stop()
	d.thinkers = p.thinkers
	l.mu.Lock()
	l.known[key] = d
	l.mu.Unlock()
	return d, nil
}

func (d *described) key() string {
	digest := sha256.New()
	// includes the values of the variables, so a plugin that failed on a missing one is retried once it is set
	for _, part := range slices.Concat([]string{d.Name, d.path, d.code, string(d.Config)}, environment(d.Env), d.Command[1:]) {
		_, _ = fmt.Fprintf(digest, "%d:%s", len(part), part) // a hash takes everything
	}
	return hex.EncodeToString(digest.Sum(nil))[:32]
}

// codeOf returns the hash of a program, and one that also covers files in its arguments. For a script the program is only
// the interpreter.
func codeOf(path string, arguments []string) (program, code string, err error) {
	if program, err = hashFile(path); err != nil {
		return "", "", err
	}
	hashes := []string{program}
	for _, argument := range arguments {
		if info, err := os.Stat(argument); err != nil || !info.Mode().IsRegular() {
			continue
		}
		hash, err := hashFile(argument)
		if err != nil {
			return "", "", err
		}
		hashes = append(hashes, hash)
	}
	if len(hashes) == 1 {
		return program, program, nil
	}
	all := sha256.Sum256([]byte(strings.Join(hashes, " ")))
	return program, hex.EncodeToString(all[:]), nil
}

func hashFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }() // only read
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

// A plugin that hangs at startup delays the command by startLimit. The dashboard starts a new process for every question,
// so failures are kept in a file.
func (l *loader) failedBefore(key string) string {
	path := filepath.Join(l.State, key+".failed")
	info, err := os.Stat(path)
	if l.State == "" || err != nil || time.Since(info.ModTime()) > retryAfter {
		return ""
	}
	text, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(text)
}

func (l *loader) rememberFailure(key string, reason error) {
	if l.State == "" {
		return
	}
	err := os.MkdirAll(l.State, 0o750)
	if err == nil {
		err = atomicfile.Write(filepath.Join(l.State, key+".failed"), []byte(reason.Error()), 0o600)
	}
	if err != nil {
		l.warn(fmt.Sprintf("The failure of a plugin cannot be remembered: %v", err))
	}
}

// process is a running plugin. One run at a time uses it.
type process struct {
	client   *goplugin.Client
	cmd      *exec.Cmd
	plugin   *pluginv1.Connection
	host     *host
	serving  sync.Once
	output   *tail
	thinkers []*pluginv1.Manifest
}

// start starts a program and lets it describe itself.
func start(ctx context.Context, d *described) (*process, error) {
	p := &process{output: &tail{}, host: &host{}}
	p.cmd = exec.Command(d.path, d.Command[1:]...) // not with ctx: stop ends the whole process group
	p.cmd.Env = environment(d.Env)
	p.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // Ctrl+C reaches only us, and a kill reaches its children too
	p.client = goplugin.NewClient(&goplugin.ClientConfig{
		HandshakeConfig: pluginv1.Handshake, Plugins: pluginv1.ClientSet(), Cmd: p.cmd, SkipHostEnv: true, AutoMTLS: true,
		AllowedProtocols: []goplugin.Protocol{goplugin.ProtocolGRPC}, StartTimeout: startLimit, Logger: hclog.NewNullLogger(),
		Stderr: p.output, SyncStdout: io.Discard, SyncStderr: p.output,
	})
	err := p.connect(ctx, d)
	if err != nil {
		p.kill() // it never started properly, so there is nothing to shut down
		return nil, p.explain(err)
	}
	return p, nil
}

func (p *process) connect(ctx context.Context, d *described) (err error) {
	if p.plugin, err = pluginv1.Connect(p.client); err != nil {
		return &startError{err}
	}
	ctx, cancel := context.WithTimeoutCause(ctx, startLimit, fmt.Errorf("it did not describe itself within %s", startLimit))
	defer cancel()
	answer, err := p.plugin.Describe(ctx, &pluginv1.DescribeRequest{ConfigJson: configOf(d.Config)})
	switch {
	case ctx.Err() != nil:
		return context.Cause(ctx)
	case err != nil:
		return err
	case answer.GetName() != d.Name:
		return fmt.Errorf("the program calls itself %q", answer.GetName())
	}
	p.thinkers = answer.GetThinkers()
	return answer.Check()
}

// serveHost lets the plugin call Checky. It is not needed just to list the thinkers.
func (p *process) serveHost() {
	p.serving.Do(func() {
		go p.plugin.Broker.AcceptAndServe(hostID, func(options []grpc.ServerOption) *grpc.Server {
			server := grpc.NewServer(append(options, grpc.MaxRecvMsgSize(pluginv1.MaxReport),
				grpc.UnaryInterceptor(guardCall), grpc.StreamInterceptor(guardStream))...)
			pluginv1.RegisterHostServer(server, p.host)
			return server
		})
	})
}

func configOf(config jsontext.Value) []byte {
	if config.Kind() == jsontext.KindNull {
		return nil
	}
	return config
}

// sameAs reports whether the process still offers the thinkers in the catalogue.
func (p *process) sameAs(d *described) bool {
	return proto.Equal(&pluginv1.DescribeResponse{Thinkers: p.thinkers}, &pluginv1.DescribeResponse{Thinkers: d.thinkers})
}

// environment passes on only the listed variables, so the model keys do not end up in a plugin's logs by accident. It does
// not stop a plugin that looks for them.
func environment(names []string) []string {
	var env []string
	for _, name := range append([]string{"PATH", "HOME", "TMPDIR", "LANG"}, names...) {
		if value, set := os.LookupEnv(name); set {
			env = append(env, name+"="+value)
		}
	}
	return env
}

// kill ends the program at once.
func (p *process) kill() {
	p.killGroup()
	p.client.Kill()
}

// stop asks the program to end, and kills it when it does not.
func (p *process) stop() {
	ended := make(chan struct{})
	go func() {
		p.client.Kill()
		close(ended)
	}()
	select {
	case <-ended:
	case <-time.After(2 * grace): // Kill waits until stdout is closed, and a child process can keep it open
	}
	p.killGroup() // child processes it left behind
	<-ended
}

func (p *process) killGroup() {
	if p.cmd.Process != nil {
		_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL) // an error means that nothing is left
	}
}

// startError is an error of go-plugin at the start of a program. Its text explains the handshake over many lines.
type startError struct{ err error }

func (e *startError) Error() string { return "it did not start: " + textutil.FirstLine(e.err.Error()) }

func (e *startError) Unwrap() error { return e.err }

// explain makes the error of a call readable. If the program is gone, it adds the last output.
func (p *process) explain(err error) error {
	if start, ok := errors.AsType[*startError](err); ok {
		switch printed := p.output.String(); {
		case strings.Contains(start.err.Error(), "timeout"):
			return fmt.Errorf("it did not start within %s", startLimit)
		case printed != "": // what the program says about itself is better than what the handshake misses
			return errors.New("it did not start: " + printed[strings.LastIndexByte(printed, '\n')+1:])
		}
		return start
	}
	if s, ok := status.FromError(err); ok {
		if s.Code() == codes.Unavailable && p.gone() {
			return errors.New(strings.TrimSpace("the plugin ended: " + p.output.String()))
		}
		return errors.New(s.Message())
	}
	if text := p.output.String(); text != "" {
		return fmt.Errorf("%w: %s", err, text)
	}
	return err
}

// gone reports whether the program has ended. The connection breaks slightly earlier, so it waits a moment.
func (p *process) gone() bool {
	for range 100 {
		if p.client.Exited() {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// tail keeps the end of what is written to it.
type tail struct {
	mu   sync.Mutex
	kept []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.kept = append(t.kept, p...)
	t.kept = t.kept[max(0, len(t.kept)-outputKept):]
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(bytes.TrimSpace(t.kept))
}
