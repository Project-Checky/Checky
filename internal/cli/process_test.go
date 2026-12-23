package cli_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestProcesses covers what the transcripts cannot: commands beside each other, and a stop in the middle of the work.
func TestProcesses(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	for name, test := range map[string]func(*testing.T, *bench){
		"questions beside a round":               questionsBesideARound,
		"the answer comes before the export":     answerBeforeTheExport,
		"a stop lets an open request settle":     stopLetsARequestSettle,
		"a second signal does not wait":          secondSignal,
		"a stop in the middle of a round":        stopInARound,
		"nobody reads the output any more":       closedPipe,
		"values and texts that begin with -":     dashes,
		"no log and no board for a wrong option": nothingWrittenForAWrongOption,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			test(t, b)
		})
	}
}

// workspace returns a copy of a base folder.
func workspace(t *testing.T, b *bench, name string) string {
	t.Helper()
	from, err := b.base(name)
	if err != nil {
		t.Fatal(err)
	}
	work, err := filepath.EvalSymlinks(t.TempDir())
	if err == nil {
		err = os.CopyFS(work, os.DirFS(from.folder))
	}
	if err != nil {
		t.Fatal(err)
	}
	return work
}

// process is a command that runs beside the test.
type process struct {
	*exec.Cmd

	stdout *bufio.Reader
	stderr lockedBuffer
}

func start(t *testing.T, cmd *exec.Cmd) *process {
	t.Helper()
	p := &process{Cmd: cmd}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	p.stdout, cmd.Stderr = bufio.NewReader(out), &p.stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	timeout := time.AfterFunc(patience, func() { _ = cmd.Process.Kill() })
	t.Cleanup(func() {
		timeout.Stop()
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	return p
}

// finish returns the rest of the output and the exit code.
func (p *process) finish(t *testing.T) (stdout string, exit int) {
	t.Helper()
	rest, err := io.ReadAll(p.stdout)
	if err != nil {
		t.Fatal(err)
	}
	_ = p.Wait() // the exit code says it
	return string(rest), p.ProcessState.ExitCode()
}

func (p *process) signal(t *testing.T, sig syscall.Signal) {
	t.Helper()
	if err := p.Process.Signal(sig); err != nil {
		t.Fatal(err)
	}
}

type answered struct {
	Question struct {
		ID string `json:"id"`
	} `json:"question"`
	Answer struct {
		ID string `json:"id"`
	} `json:"answer"`
	Error *string `json:"error"`
}

func readAnswer(t *testing.T, line string) answered {
	t.Helper()
	var a answered
	if err := json.Unmarshal([]byte(line), &a); err != nil {
		t.Fatalf("%q: %v", line, err)
	}
	if a.Error != nil || a.Answer.ID == "" {
		t.Errorf("no answer: %s", line)
	}
	return a
}

// exportedAnswers returns the answers of the export by the id of their question.
func exportedAnswers(t *testing.T, work string) map[string]string {
	t.Helper()
	data, err := os.ReadFile(work + "/results/shop/notes/answer.json")
	if err != nil {
		t.Fatal(err)
	}
	var export struct {
		Notes []struct {
			ID      string `json:"id"`
			Current bool   `json:"current"`
			Payload struct {
				Question string `json:"question"`
			} `json:"payload"`
		} `json:"notes"`
	}
	if err := json.Unmarshal(data, &export); err != nil {
		t.Fatal(err)
	}
	found := make(map[string]string)
	for _, n := range export.Notes {
		if n.Current {
			found[n.Payload.Question] = n.ID
		}
	}
	return found
}

func holdFile(t *testing.T, work, name string) (release func()) {
	t.Helper()
	p := &player{masker: &masker{work: work}}
	return p.hold(t, map[string]string{name: "exclusive"})
}

// Several questions at once do not wait for a command that holds the board, and none is lost (docs/adr/0290).
func questionsBesideARound(t *testing.T, b *bench) {
	work := workspace(t, b, "shop+board")
	manifest, err := os.ReadFile(work + "/results/shop/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	release := holdFile(t, work, "data/boards/shop.sqlite.lock")
	defer release()
	waiting := start(t, b.command(work, nil, "run", "shop", "--llm", "fake", "--only", "feed.git"))
	var asked []*process
	for _, text := range []string{
		"What is wrong in billing?", "Where are the hotspots?", "What changed since March?", "Which modules depend on each other in a cycle?",
	} {
		asked = append(asked, start(t, b.command(work, nil, "ask", "shop", text, "--llm", "fake", "--json")))
	}
	want := make(map[string]string)
	for _, p := range asked {
		out, exit := p.finish(t)
		if exit != 0 {
			t.Fatalf("exit code %d: %s", exit, p.stderr.String())
		}
		answer := readAnswer(t, out)
		want[answer.Question.ID] = answer.Answer.ID
		if text := p.stderr.String(); strings.Contains(text, "Waiting") || !strings.Contains(text, "Export skipped: another command works on shop") {
			t.Errorf("stderr %q", text)
		}
	}
	if now, err := os.ReadFile(work + "/results/shop/manifest.json"); err != nil || !bytes.Equal(now, manifest) {
		t.Errorf("a question wrote the export in the middle of a round (%v)", err)
	}
	for !strings.Contains(waiting.stderr.String(), "Waiting for another command on shop.\n") {
		time.Sleep(20 * time.Millisecond)
	}
	release()
	if out, exit := waiting.finish(t); exit != 0 {
		t.Fatalf("the round ended with %d: %s%s", exit, out, waiting.stderr.String())
	}
	exported := exportedAnswers(t, work)
	for question, answer := range want {
		if exported[question] != answer {
			t.Errorf("the export has the answer %q to %s, want %s", exported[question], question, answer)
		}
	}
	if len(want) != 4 {
		t.Errorf("%d questions on the board, want 4", len(want))
	}
}

// The dashboard shows the answer from the printed line and does not wait for the export (docs/adr/0299).
func answerBeforeTheExport(t *testing.T, b *bench) {
	work := workspace(t, b, "shop+board")
	release := holdFile(t, work, "results/.shop.export.lock")
	defer release()
	p := start(t, b.command(work, nil, "ask", "shop", "Where are the hotspots?", "--llm", "fake", "--json"))
	line, err := p.stdout.ReadString('\n')
	if err != nil {
		t.Fatalf("no answer while the export waits: %v %s", err, p.stderr.String())
	}
	answer := readAnswer(t, line)
	if _, there := exportedAnswers(t, work)[answer.Question.ID]; there {
		t.Error("the export has the answer before it could be written")
	}
	release()
	if _, exit := p.finish(t); exit != 0 {
		t.Fatalf("exit code %d: %s", exit, p.stderr.String())
	}
	if exportedAnswers(t, work)[answer.Question.ID] != answer.Answer.ID {
		t.Error("the export lacks the answer")
	}
}

// claude stands for the service. It tells requests when one has come and answers when answer is closed.
func claude(t *testing.T) (env map[string]string, requests <-chan struct{}, answer chan struct{}) {
	t.Helper()
	came := make(chan struct{}, 8)
	answer = make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		came <- struct{}{}
		select {
		case <-answer:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"id":"msg_1","type":"message","role":"assistant","model":"claude-haiku-5-5","stop_reason":"end_turn","stop_sequence":null,`+
			`"content":[{"type":"text","text":"{\"line\":\"Two modules use each other.\"}"}],"usage":{"input_tokens":100,"output_tokens":20}}`)
	}))
	t.Cleanup(server.CloseClientConnections)
	t.Cleanup(server.Close)
	t.Cleanup(server.CloseClientConnections)
	return map[string]string{
		"ANTHROPIC_API_KEY": "no-key", "ANTHROPIC_BASE_URL": server.URL, "CHECKY_CLAUDE_MODEL": "claude-haiku-5-5", "HTTP_PROXY": "", "HTTPS_PROXY": "",
	}, came, answer
}

// The dashboard stops a slow command with SIGTERM: what an open request costs must still get into the usage log.
func stopLetsARequestSettle(t *testing.T, b *bench) {
	work := workspace(t, b, "shop")
	env, requests, answer := claude(t)
	p := start(t, b.command(work, env, "explain", "shop", "--title", "Cycles", "--llm", "live", "--json"))
	awaitRequest(t, p, requests)
	p.signal(t, syscall.SIGTERM)
	time.Sleep(200 * time.Millisecond)
	close(answer)
	if _, exit := p.finish(t); exit != 143 || p.stderr.String() != "" {
		t.Errorf("exit code %d, stderr %q", exit, p.stderr.String())
	}
	data, err := os.ReadFile(work + "/data/llm-usage.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var entry struct {
		Status string  `json:"status"`
		Input  int     `json:"input_tokens"`
		Output int     `json:"output_tokens"`
		Cost   float64 `json:"cost_usd"`
	}
	if err := json.Unmarshal(data, &entry); err != nil || entry.Input != 100 || entry.Output != 20 || entry.Cost <= 0 {
		t.Errorf("the usage log has %s (%v)", data, err)
	}
}

func awaitRequest(t *testing.T, p *process, requests <-chan struct{}) {
	t.Helper()
	select {
	case <-requests:
	case <-time.After(time.Minute):
		t.Fatalf("no request came: %s", p.stderr.String())
	}
}

func secondSignal(t *testing.T, b *bench) {
	work := workspace(t, b, "shop")
	env, requests, _ := claude(t)
	p := start(t, b.command(work, env, "explain", "shop", "--title", "Cycles", "--llm", "live"))
	awaitRequest(t, p, requests)
	p.signal(t, syscall.SIGTERM)
	time.Sleep(300 * time.Millisecond)
	began := time.Now()
	p.signal(t, syscall.SIGTERM)
	_, _ = p.finish(t)
	if waited := time.Since(began); waited > 10*time.Second {
		t.Errorf("the process went on for %v", waited)
	}
}

func stopInARound(t *testing.T, b *bench) {
	work := workspace(t, b, "shop")
	p := start(t, b.command(work, nil, "run", "shop", "--llm", "fake"))
	for {
		line, err := p.stdout.ReadString('\n')
		if err != nil {
			t.Fatalf("the round ended early: %v %s", err, p.stderr.String())
		}
		if strings.Contains(line, " done ") {
			break
		}
	}
	p.signal(t, syscall.SIGTERM)
	if _, exit := p.finish(t); exit != 143 || p.stderr.String() != "" {
		t.Errorf("exit code %d, stderr %q", exit, p.stderr.String())
	}
	data, err := os.ReadFile(work + "/results/shop.status.json")
	if err != nil || !strings.Contains(string(data), `"state": "failed"`) || !strings.Contains(string(data), "stopped by a signal") {
		t.Errorf("status %s (%v)", data, err)
	}
	if again, err := b.command(work, nil, "run", "shop", "--llm", "fake").CombinedOutput(); err != nil { // nothing is left broken
		t.Errorf("the next round: %v\n%s", err, again)
	}
	if sound, err := b.command(work, nil, "doctor", "shop").CombinedOutput(); err != nil {
		t.Errorf("doctor: %v\n%s", err, sound)
	}
}

// A reader that has gone ends the command with 1 and without a word, not with SIGPIPE: the round still ends in order.
func closedPipe(t *testing.T, b *bench) {
	work := workspace(t, b, "shop")
	for _, args := range [][]string{
		{"run", "shop", "--llm", "fake"}, {"catalog"}, {"catalog", "--json"}, {"usage"}, {"--help"}, {"watch", "shop", "--llm", "fake"},
	} {
		reader, writer, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		_ = reader.Close()
		cmd := b.command(work, nil, args...)
		var stderr lockedBuffer
		cmd.Stdout, cmd.Stderr = writer, &stderr
		timeout := time.AfterFunc(time.Minute, func() { _ = cmd.Process.Kill() })
		_ = cmd.Run()
		timeout.Stop()
		_ = writer.Close()
		if exit := cmd.ProcessState.ExitCode(); exit != 1 || stderr.String() != "" {
			t.Errorf("%v: %v, stderr %q", args, cmd.ProcessState, stderr.String())
		}
	}
}

func dashes(t *testing.T, b *bench) {
	work := workspace(t, b, "shop+board")
	for _, test := range []struct {
		args []string
		want string
	}{
		{[]string{"review", "shop", "derived-pr-10", "--verdict=confirmed", "--reviewer=-x", "--comment", "--json"}, "-x confirmed derived-pr-10."},
		{[]string{"ask", "shop", "--persona", "cto", "--llm", "fake", "--", "--json is what?"}, "Question: --json is what?\n"},
		{[]string{"ask", "shop", "--context=-12%", "--llm=fake", "--json", "Why?"}, `"context": "-12%"`},
		{[]string{"chat", "shop", "--context", "-5", "--llm", "fake", "--", "-why"}, `part of "-why"`},
		{[]string{"explain", "shop", "--title=- item", "--text", "--", "--llm", "fake"}, "check - item before"},
	} {
		out, err := b.command(work, map[string]string{"CHECKY_LLM_MODE": "fake"}, test.args...).CombinedOutput()
		if err != nil || !strings.Contains(string(out), test.want) {
			t.Errorf("%q: %v, no %q in %s", test.args, err, test.want, out)
		}
	}
	for _, args := range [][]string{{"ask", "shop", "-why"}, {"chat", "shop", "--why"}, {"run", "-h"}, {"run", "shop", "--export=false"}} {
		cmd := b.command(work, nil, args...)
		if out, _ := cmd.CombinedOutput(); cmd.ProcessState.ExitCode() != 2 || !strings.Contains(string(out), "Usage: checky "+args[0]) {
			t.Errorf("%q: %v %s", args, cmd.ProcessState, out)
		}
	}
}

func nothingWrittenForAWrongOption(t *testing.T, b *bench) {
	work := workspace(t, b, "shop")
	before := entries(t, work)
	for _, args := range [][]string{{}, {"--help"}, {"run", "--help"}, {"run", "shop", "--nonsense"}, {"run"}} {
		_ = b.command(work, nil, args...).Run()
	}
	if after := entries(t, work); !slices.Equal(before, after) {
		t.Errorf("got %v, want %v", after, before)
	}
}

func entries(t *testing.T, folder string) []string {
	t.Helper()
	found, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(found))
	for i, entry := range found {
		names[i] = entry.Name()
	}
	return names
}
