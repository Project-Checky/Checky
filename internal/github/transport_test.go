package github

import (
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) == "gh" {
		os.Exit(fakeGH(filepath.Dir(os.Args[0])))
	}
	os.Exit(m.Run())
}

// fakeGH is what this test program does when it is started under the name gh. The files beside it say how it behaves,
// and it writes down what it was asked.
func fakeGH(folder string) int {
	args, err := json.Marshal(os.Args[1:])
	if err != nil {
		return 3
	}
	input, err := io.ReadAll(os.Stdin)
	if err != nil {
		return 3
	}
	for name, content := range map[string][]byte{"args": args, "input": input} {
		if err := os.WriteFile(filepath.Join(folder, name), content, 0o600); err != nil {
			return 3
		}
	}
	if _, err := os.Stat(filepath.Join(folder, "hang")); err == nil {
		time.Sleep(time.Minute)
	}
	for name, stream := range map[string]io.Writer{"stdout": os.Stdout, "stderr": os.Stderr} {
		if content, err := os.ReadFile(filepath.Join(folder, name)); err == nil {
			_, _ = stream.Write(content)
		}
	}
	if _, err := os.Stat(filepath.Join(folder, "fail")); err == nil {
		return 1
	}
	return 0
}

// installGH puts the fake gh into a new folder, with files that say how it behaves.
func installGH(t *testing.T, files map[string]string) (program string) {
	t.Helper()
	folder := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program = filepath.Join(folder, "gh")
	if err := os.Symlink(self, program); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return program
}

func asked(t *testing.T, program string) (args []string, input string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(filepath.Dir(program), "args"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &args); err != nil {
		t.Fatal(err)
	}
	sent, err := os.ReadFile(filepath.Join(filepath.Dir(program), "input"))
	if err != nil {
		t.Fatal(err)
	}
	return args, string(sent)
}

func TestGH(t *testing.T) {
	t.Parallel()
	program := installGH(t, map[string]string{"stdout": "HTTP/2.0 200 OK\nX-Ratelimit-Remaining: 4999\n\n{\"data\": {}}"})
	gh := NewGH(program)
	reply, err := gh.GraphQL(t.Context(), "query { x }", map[string]any{"owner": "example"})
	if err != nil {
		t.Fatal(err)
	}
	args, input := asked(t, program)
	if diff := cmp.Diff([]string{"api", "-i", "graphql", "--input", "-"}, args); diff != "" {
		t.Error(diff)
	}
	if want := `{"query":"query { x }","variables":{"owner":"example"}}`; input != want || string(reply.Body) != `{"data": {}}` {
		t.Errorf("sent %s, got %s", input, reply.Body)
	}

	if _, err := gh.Get(t.Context(), "repos/example/shop/pulls", url.Values{"state": {"all"}, "page": {"2"}}); err != nil {
		t.Fatal(err)
	}
	args, _ = asked(t, program)
	if diff := cmp.Diff([]string{"api", "-i", "repos/example/shop/pulls?page=2&state=all"}, args); diff != "" {
		t.Error(diff)
	}
}

// gh ends with an error code for an answer that is an error, and prints the answer all the same.
func TestGHAnswersThatAreErrors(t *testing.T) {
	t.Parallel()
	gone := NewGH(installGH(t, map[string]string{
		"stdout": "HTTP/2.0 410 Gone\r\nX-A: b\r\n\r\n{\"message\": \"Issues are disabled\"}", "stderr": "gh: Gone", "fail": "",
	}))
	reply, err := gone.Get(t.Context(), "x", nil)
	if err != nil || reply.Status != http.StatusGone || reply.message() != "Issues are disabled" {
		t.Errorf("%+v, %v", reply, err)
	}

	_, err = NewGH(installGH(t, map[string]string{"stderr": "gh: not logged in\n", "fail": ""})).Get(t.Context(), "x", nil)
	if failure, ok := errors.AsType[*APIError](err); !ok || failure.Status != 0 || failure.Message != "gh: not logged in" {
		t.Errorf("no answer: %v", err)
	}

	slow := NewGH(installGH(t, map[string]string{"hang": ""}))
	slow.timeout = 100 * time.Millisecond
	_, err = slow.Get(t.Context(), "x", nil)
	if failure, ok := errors.AsType[*APIError](err); !ok || failure.Status != 0 || !strings.Contains(failure.Message, "timed out") {
		t.Errorf("no answer in time: %v", err)
	}

	_, err = NewGH(filepath.Join(t.TempDir(), "gh")).Get(t.Context(), "x", nil)
	if _, ok := errors.AsType[*APIError](err); err == nil || ok {
		t.Errorf("no gh: %v", err)
	}
}

func TestParseGH(t *testing.T) {
	t.Parallel()
	reply, err := parseGH("HTTP/2.0 200 OK\nContent-Type: application/json\nX-Ratelimit-Remaining: 4936\n\n[{\"a\": 1}]\n", "")
	if err != nil || reply.Status != 200 || reply.Header.Get("x-ratelimit-remaining") != "4936" || string(reply.Body) != "[{\"a\": 1}]\n" {
		t.Errorf("%+v, %v", reply, err)
	}
	for _, tt := range []struct{ stdout, stderr, want string }{
		{"", "gh: not logged in", "HTTP 0: gh: not logged in"},
		{"what is this", "", "HTTP 0: what is this"},
		{"", "", "HTTP 0: no answer from gh"},
		{"HTTP/2.0", "", "HTTP 0: HTTP/2.0"},
		{"HTTP/2.0 many\n\n", "", "HTTP 0: HTTP/2.0 many"},
	} {
		if _, err := parseGH(tt.stdout, tt.stderr); err == nil || err.Error() != tt.want {
			t.Errorf("%q, %q: %v", tt.stdout, tt.stderr, err)
		}
	}
}

func TestHTTPS(t *testing.T) {
	t.Parallel()
	type request struct{ Method, URL, Auth, Agent, Body string }
	var seen []request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen = append(seen, request{r.Method, r.URL.String(), r.Header.Get("Authorization"), r.UserAgent(), string(body)})
		if r.URL.Path == "/moved" {
			http.Redirect(w, r, "/repositories/1", http.StatusMovedPermanently)
			return
		}
		w.Header().Set("X-RateLimit-Remaining", "59")
		_, _ = io.WriteString(w, `[{"n": 1}]`)
	}))
	defer server.Close()

	anonymous, member := NewHTTPS(server.URL, ""), NewHTTPS(server.URL, "secret-token")
	reply, err := anonymous.Get(t.Context(), "repos/example/shop/pulls", url.Values{"state": {"all"}, "page": {"2"}})
	if err != nil || reply.Status != 200 || string(reply.Body) != `[{"n": 1}]` || reply.Header.Get("x-ratelimit-remaining") != "59" {
		t.Errorf("%+v, %v", reply, err)
	}
	if _, err := member.GraphQL(t.Context(), "query { x }", map[string]any{"a": 1}); err != nil {
		t.Error(err)
	}
	if reply, err := member.Get(t.Context(), "moved", nil); err != nil || reply.Status != http.StatusMovedPermanently {
		t.Errorf("a redirect is not followed: %+v, %v", reply, err)
	}
	want := []request{
		{"GET", "/repos/example/shop/pulls?page=2&state=all", "", "checky-fetch", ""},
		{"POST", "/graphql", "Bearer secret-token", "checky-fetch", `{"query":"query { x }","variables":{"a":1}}`},
		{"GET", "/moved", "Bearer secret-token", "checky-fetch", ""},
	}
	if diff := cmp.Diff(want, seen); diff != "" {
		t.Error(diff)
	}
}

func TestConnect(t *testing.T) {
	for _, tt := range []struct {
		name  string
		files map[string]string // of the gh in the path, nil for none
		want  string
	}{
		{"no gh", nil, "https"},
		{"not logged in", map[string]string{"fail": ""}, "https"},
		{"logged in", map[string]string{}, "gh api"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			folder := t.TempDir()
			if tt.files != nil {
				folder = filepath.Dir(installGH(t, tt.files))
			}
			t.Setenv("PATH", folder)
			if got := Connect(t.Context(), "token").Name(); got != tt.want {
				t.Errorf("connected via %s", got)
			}
		})
	}
	hanging := installGH(t, map[string]string{"hang": ""})
	if loggedIn(t.Context(), hanging, 100*time.Millisecond) {
		t.Error("a gh that gives no answer counts as logged in")
	}
}
