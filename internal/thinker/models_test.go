package thinker_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/answers"
	"github.com/Project-Checky/Checky/internal/llm/jsonschema"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// slowGateway is live, answers after a second and counts how many requests are open at the same time.
type slowGateway struct {
	mu         sync.Mutex
	open, most int
	requests   []string
}

func (*slowGateway) Mode() llm.Mode         { return llm.ModeLive }
func (*slowGateway) Identity(string) string { return "live:stub" }

func (g *slowGateway) answer(text string) (llm.Result, error) {
	g.mu.Lock()
	g.requests = append(g.requests, text)
	g.open++
	g.most = max(g.most, g.open)
	g.mu.Unlock()
	time.Sleep(time.Second)
	g.mu.Lock()
	g.open--
	g.mu.Unlock()
	paid := llm.Result{Data: jsontext.Value(`{"echo":"` + text + `"}`), Model: "m", InputTokens: 100, OutputTokens: 50, CostUSD: 0.5}
	if strings.HasPrefix(text, "refuse") {
		refused := llm.Errorf(llm.ErrRefused, "no")
		refused.Paid = &paid
		return llm.Result{}, refused
	}
	return paid, nil
}

func (g *slowGateway) Claude(_ context.Context, r llm.ClaudeRequest) (llm.Result, error) {
	return g.answer(r.User)
}

func (g *slowGateway) Jev(_ context.Context, r llm.JevRequest) (llm.Result, error) {
	return g.answer(fmt.Sprint(r.State))
}

// answersSeen are the calls a reader who waits sees.
type answersSeen struct{ calls []thinker.Answered }

func newRun(access thinker.ModelAccess, budget int) (*thinker.Run, *answersSeen) {
	seen := &answersSeen{}
	manifest := thinker.Manifest{ID: "judge.finding", TokenBudget: budget}
	return thinker.NewRun(thinker.Setup{
		Thinker: declared(manifest), Manifest: manifest, Access: access,
		OnAnswer: func(a thinker.Answered) { seen.calls = append(seen.calls, a) },
	}), seen
}

func claude(m *thinker.Models, user string) func(context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		result, err := m.Claude(ctx, llm.ClaudeRequest{System: "s", User: user, Schema: jsonschema.Object()})
		return string(result.Data), err
	}
}

func TestTogetherOverlapsAndKeepsTheOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gateway := &slowGateway{}
		rc, seen := newRun(thinker.ModelAccess{Gateway: gateway, ClaudeParallel: 4}, 0)
		var asks []func(context.Context) (string, error)
		for _, user := range []string{"a", "b", "refuse", "c", "d", "e"} {
			asks = append(asks, claude(rc.Models, user))
		}
		started := time.Now()
		var got []string
		for answer, err := range rc.Models.Together(t.Context(), asks) {
			if errors.Is(err, llm.ErrRefused) {
				answer = "refused"
			}
			got = append(got, answer)
		}
		want := []string{`{"echo":"a"}`, `{"echo":"b"}`, "refused", `{"echo":"c"}`, `{"echo":"d"}`, `{"echo":"e"}`}
		if !slices.Equal(got, want) || gateway.most != 4 || time.Since(started) != 2*time.Second {
			t.Errorf("got %v with %d open requests in %v", got, gateway.most, time.Since(started))
		}
		if used := rc.Models.Usage(); used.InputTokens != 600 || used.CostUSD != 3 || len(seen.calls) != 5 || seen.calls[4].Usage.CostUSD < 2.5 {
			t.Errorf("used %+v, %d answers", used, len(seen.calls))
		}
	})
}

func TestTogetherStartsNothingAfterItsEnd(t *testing.T) {
	for name, stop := range map[string]func(cancel context.CancelFunc) (goOn bool){
		"the loop ends":    func(context.CancelFunc) bool { return false },
		"the context ends": func(cancel context.CancelFunc) bool { cancel(); return true },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				gateway := &slowGateway{}
				rc, _ := newRun(thinker.ModelAccess{Gateway: gateway, ClaudeParallel: 2}, 0)
				var asks []func(context.Context) (string, error)
				for i := range 6 {
					asks = append(asks, claude(rc.Models, fmt.Sprint(i)))
				}
				stopped := 0
				for _, err := range rc.Models.Together(ctx, asks) {
					if errors.Is(err, llm.ErrStopped) {
						stopped++
					}
					if !stop(cancel) {
						break
					}
				}
				synctest.Wait()
				// at most the ones that took the place of the first two answers
				if len(gateway.requests) > 4 || gateway.open != 0 {
					t.Errorf("%d requests went out, %d are open", len(gateway.requests), gateway.open)
				}
				if ctx.Err() != nil && stopped < 2 {
					t.Errorf("%d asks say that they were stopped", stopped)
				}
			})
		})
	}
}

func TestWithoutLiveModelsAnAskRunsWhenItIsRead(t *testing.T) {
	t.Parallel()
	rc, _ := newRun(thinker.ModelAccess{Gateway: llm.Fake{}, ClaudeParallel: 8, JevParallel: 8}, 0)
	ran := 0
	var asks []func(context.Context) (int, error)
	for i := range 3 {
		asks = append(asks, func(context.Context) (int, error) { ran++; return i, nil })
	}
	read := 0
	for i, err := range rc.Models.Together(t.Context(), asks) {
		read++
		if err != nil || i != read-1 || ran != read {
			t.Errorf("ask %d, %v: %d ran", i, err, ran)
		}
	}
}

func jevRequests(names ...string) []llm.JevRequest {
	var out []llm.JevRequest
	for _, name := range names {
		out = append(out, llm.JevRequest{State: name, Questions: []llm.Question{{Name: "plausible", Type: llm.Noul}}})
	}
	return out
}

func TestRequestsSentAheadAreAnsweredInTheOrderOfTheCalls(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gateway := &slowGateway{}
		rc, seen := newRun(thinker.ModelAccess{Gateway: gateway, JevParallel: 8}, 0)
		requests := jevRequests("0", "1", "refuse", "3", "4", "5", "6", "7", "8", "9", "9")
		if err := rc.Models.JevAhead(t.Context(), requests); err != nil {
			t.Fatal(err)
		}
		if len(gateway.requests) != 10 || gateway.most != 8 {
			t.Errorf("%d requests, %d at the same time", len(gateway.requests), gateway.most)
		}
		if used := rc.Models.Usage(); used.InputTokens != 0 {
			t.Errorf("%+v is counted before the thinker asks", used)
		}
		for i, request := range requests[:10] {
			result, err := rc.Models.Jev(t.Context(), request)
			if refused := i == 2; errors.Is(err, llm.ErrRefused) != refused || !refused && string(result.Data) != fmt.Sprintf(`{"echo":%q}`, request.State) {
				t.Errorf("request %d: %s, %v", i, result.Data, err)
			}
			if used := rc.Models.Usage(); used.InputTokens != 100*(i+1) {
				t.Errorf("request %d: %+v", i, used)
			}
		}
		if len(gateway.requests) != 10 || len(seen.calls) != 9 || seen.calls[0].Took != time.Second || seen.calls[0].Call != thinker.JevCall {
			t.Errorf("%d requests, answers %+v", len(gateway.requests), seen.calls)
		}
	})
}

func TestTheTokenBudgetStopsTheRunAtTheSameCall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rc, _ := newRun(thinker.ModelAccess{Gateway: &slowGateway{}, JevParallel: 8}, 300)
		requests := jevRequests("0", "1", "2", "3")
		if err := rc.Models.JevAhead(t.Context(), requests); err != nil {
			t.Fatal(err)
		}
		for i, request := range requests[:3] {
			_, err := rc.Models.Jev(t.Context(), request)
			if want := i == 2; errors.Is(err, llm.ErrBudgetExceeded) != want {
				t.Errorf("request %d: %v", i, err)
			}
			if err != nil && err.Error() != "token budget of judge.finding reached (300)" {
				t.Errorf("got %q", err)
			}
		}
	})
}

func TestNothingIsSentAhead(t *testing.T) {
	t.Parallel()
	for name, access := range map[string]thinker.ModelAccess{
		"without live models":      {Gateway: llm.Fake{}, JevParallel: 8},
		"with one after the other": {Gateway: &slowGateway{}, JevParallel: 1},
	} {
		rc, _ := newRun(access, 0)
		// the fake requests build no answer, so sending one would fail
		if err := rc.Models.JevAhead(t.Context(), jevRequests("a", "b")); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if gateway, ok := access.Gateway.(*slowGateway); ok && len(gateway.requests) != 0 {
			t.Errorf("%s: %v went out", name, gateway.requests)
		}
	}
}

func TestKeptAnswersCostNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gateway := &slowGateway{}
		access := thinker.ModelAccess{Gateway: gateway, Answers: answers.New(filepath.Join(t.TempDir(), "answers")), JevParallel: 8}
		requests := jevRequests("0", "1", "2")
		first, _ := newRun(access, 1)
		if err := first.Models.JevAhead(t.Context(), requests); err != nil {
			t.Fatal(err)
		}
		// that run ended before it read one of them. The next one is not held back by its budget either
		second, seen := newRun(access, 1)
		if err := second.Models.JevAhead(t.Context(), requests); err != nil {
			t.Fatal(err)
		}
		for _, request := range requests {
			if _, err := second.Models.Jev(t.Context(), request); err != nil {
				t.Error(err)
			}
		}
		if used := second.Models.Usage(); len(gateway.requests) != 3 || used.CostUSD != 0 || len(seen.calls) != 3 {
			t.Errorf("%d requests, %+v, %d answers", len(gateway.requests), used, len(seen.calls))
		}
		if err := second.Models.Forget(); err != nil {
			t.Fatal(err)
		}
		third, _ := newRun(access, 0)
		if _, err := third.Models.Jev(t.Context(), requests[0]); err != nil || len(gateway.requests) != 4 {
			t.Errorf("%v, %d requests", err, len(gateway.requests))
		}
	})
}

func TestModelAccessFromTheEnvironment(t *testing.T) {
	t.Parallel()
	env := func(values map[string]string) llm.Env { return func(name string) string { return values[name] } }
	access, err := thinker.NewModelAccess(&slowGateway{}, env(map[string]string{"CHECKY_JEV_PARALLEL": " 12 "}), t.TempDir())
	if err != nil || access.JevParallel != 12 || access.ClaudeParallel != 8 || access.Answers == nil {
		t.Errorf("got %+v, %v", access, err)
	}
	if access, err = thinker.NewModelAccess(llm.Fake{}, env(nil), t.TempDir()); err != nil || access.Answers != nil {
		t.Errorf("only live answers are kept: %+v, %v", access, err)
	}
	for _, value := range []string{"many", "0", "-1", "1.5"} {
		if _, err := thinker.NewModelAccess(llm.Fake{}, env(map[string]string{"CHECKY_CLAUDE_PARALLEL": value}), ""); err == nil {
			t.Errorf("%q was accepted", value)
		}
	}
}
