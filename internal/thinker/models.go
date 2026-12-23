package thinker

import (
	"context"
	"fmt"
	"iter"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/answers"
)

// ModelAccess is how the runs of a round reach the models.
type ModelAccess struct {
	Gateway llm.Gateway
	// Answers keeps live answers by their request, so the same request is not paid for twice (docs/adr/0316). nil: none.
	Answers *answers.Store
	// How many requests of one run may be open at the same time. 1 sends them one after the other.
	ClaudeParallel int
	JevParallel    int
}

// defaultParallel requests of a run are open at the same time, unless a variable says otherwise.
const defaultParallel = 8

// NewModelAccess reads CHECKY_LLM_CACHE, CHECKY_CLAUDE_PARALLEL and CHECKY_JEV_PARALLEL.
func NewModelAccess(gateway llm.Gateway, env llm.Env, dataDir string) (ModelAccess, error) {
	access := ModelAccess{Gateway: gateway}
	if gateway.Mode() == llm.ModeLive {
		access.Answers = answers.FromEnv(env, dataDir)
	}
	var err error
	if access.ClaudeParallel, err = parallel(env, "CHECKY_CLAUDE_PARALLEL"); err != nil {
		return ModelAccess{}, err
	}
	access.JevParallel, err = parallel(env, "CHECKY_JEV_PARALLEL")
	return access, err
}

func parallel(env llm.Env, name string) (int, error) {
	value := strings.TrimSpace(env(name))
	if value == "" {
		return defaultParallel, nil
	}
	count, err := strconv.Atoi(value)
	if err != nil || count < 1 {
		return 0, fmt.Errorf("%s must be a whole number of 1 or more, not %q", name, value)
	}
	return count, nil
}

// Usage is what the models of a run have cost.
type Usage struct {
	InputTokens  int
	OutputTokens int
	CostUSD      float64
	Models       []string // that answered, sorted
}

// Call says which model a request went to.
type Call string

// The calls of a run, as the status file names them.
const (
	ClaudeCall Call = "llm"
	JevCall    Call = "decision_model"
)

// Answered is an answer that came in, for a reader who waits.
type Answered struct {
	Call   Call
	Result llm.Result
	Took   time.Duration
	Usage  Usage // of the run, with this answer
}

// Models asks the models for one run. It adds what they cost to the run, enforces the token budget of the thinker and
// keeps live answers.
//
// A call that ends in an error after a paid attempt counts too, whether the answer was refused, the service failed on
// a retry or a limit stopped it. An error is told apart with errors.Is: a thinker may record llm.ErrRefused and go on,
// because one unusable answer must not cost the others. Every other error ends the run, with what it has so far.
type Models struct {
	access   ModelAccess
	purpose  string
	identity string
	budget   func() (int, error)
	onAnswer func(Answered)

	mu    sync.Mutex // the requests of Together count into the same run
	usage Usage
	used  map[string]bool        // models that answered
	asked []string               // the keys of the answers this run used
	ahead map[string]aheadAnswer // what JevAhead got, by request
}

type aheadAnswer struct {
	result llm.Result
	err    error
	took   time.Duration
}

func newModels(access ModelAccess, purpose string, onAnswer func(Answered), budget func() (int, error)) *Models {
	m := &Models{
		access: access, purpose: purpose, budget: budget, onAnswer: onAnswer, used: make(map[string]bool), ahead: make(map[string]aheadAnswer),
	}
	if access.Gateway != nil {
		m.identity = access.Gateway.Identity(purpose)
	}
	return m
}

// Mode says where the answers come from.
func (m *Models) Mode() llm.Mode { return m.access.Gateway.Mode() }

// Identity is the mode and the models this thinker gets: part of what "same input" means for the output of a model. The
// runner records the same value with the run.
func (m *Models) Identity() string { return m.identity }

// Usage returns what the run has cost so far.
func (m *Models) Usage() Usage {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.usageNow()
}

func (m *Models) usageNow() Usage {
	usage := m.usage
	usage.Models = slices.Sorted(maps.Keys(m.used))
	return usage
}

// Claude asks a Claude model. The purpose of the request is the thinker.
func (m *Models) Claude(ctx context.Context, request llm.ClaudeRequest) (llm.Result, error) {
	request.Purpose = m.purpose
	return m.ask(ClaudeCall, request, func() (llm.Result, error) { return m.access.Gateway.Claude(ctx, request) })
}

// Jev asks typed questions to the decision model. The purpose of the request is the thinker.
func (m *Models) Jev(ctx context.Context, request llm.JevRequest) (llm.Result, error) {
	request.Purpose = m.purpose
	answer, found, err := m.takeAhead(request)
	if err != nil {
		return llm.Result{}, err
	}
	if !found {
		return m.ask(JevCall, request, func() (llm.Result, error) { return m.access.Gateway.Jev(ctx, request) })
	}
	if err := m.checkBudget(); err != nil {
		return llm.Result{}, err
	}
	return m.account(JevCall, answer)
}

func (m *Models) takeAhead(request llm.JevRequest) (answer aheadAnswer, found bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.ahead) == 0 {
		return aheadAnswer{}, false, nil
	}
	key, err := request.Key(m.identity)
	if err != nil {
		return aheadAnswer{}, false, err
	}
	answer, found = m.ahead[key]
	delete(m.ahead, key)
	return answer, found, nil
}

// keyed is a request that names its answer.
type keyed interface {
	Key(identity string) (string, error)
}

// ask returns the kept answer to a request, or sends it and keeps the answer. A kept answer costs nothing and is not
// held back by the token budget.
func (m *Models) ask(call Call, request keyed, send func() (llm.Result, error)) (llm.Result, error) {
	key := ""
	if m.access.Answers != nil {
		var err error
		if key, err = request.Key(m.identity); err != nil {
			return llm.Result{}, err
		}
		m.remember(key)
		if kept, found := m.access.Answers.Get(key); found {
			return m.account(call, aheadAnswer{result: kept})
		}
	}
	if err := m.checkBudget(); err != nil {
		return llm.Result{}, err
	}
	started := time.Now()
	result, err := send()
	if err == nil {
		m.keep(key, result)
	}
	return m.account(call, aheadAnswer{result: result, err: err, took: time.Since(started)})
}

func (m *Models) remember(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.asked = append(m.asked, key)
}

func (m *Models) keep(key string, result llm.Result) {
	// a folder that cannot be written costs the next request, not this run
	_ = m.access.Answers.Put(key, result)
}

// account counts what a request has cost and passes its outcome on.
func (m *Models) account(call Call, answer aheadAnswer) (llm.Result, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if answer.err != nil {
		if paid := llm.PaidBy(answer.err); paid != nil {
			m.add(*paid)
		}
		return llm.Result{}, answer.err
	}
	m.add(answer.result)
	if m.onAnswer != nil {
		m.onAnswer(Answered{Call: call, Result: answer.result, Took: answer.took, Usage: m.usageNow()})
	}
	return answer.result, nil
}

func (m *Models) add(paid llm.Result) {
	m.usage.InputTokens += paid.InputTokens
	m.usage.OutputTokens += paid.OutputTokens
	m.usage.CostUSD += paid.CostUSD
	m.used[paid.Model] = true
}

func (m *Models) checkBudget() error {
	budget, err := m.budget()
	if err != nil {
		return err
	}
	if used := m.Usage(); budget > 0 && used.InputTokens+used.OutputTokens >= budget {
		return llm.Errorf(llm.ErrBudgetExceeded, "token budget of %s reached (%d)", m.purpose, budget)
	}
	return nil
}

// Forget drops the kept answers this run used. The runner calls it when the run failed or something of its output was
// refused: the same answer would be refused again, so the next run asks anew.
func (m *Models) Forget() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.access.Answers.Forget(m.asked...)
}

// Together runs requests of a run at the same time and gives their outcomes back in the order of asks. The thinker
// reads them one after the other and emits as before, only the waiting for the models overlaps (docs/adr/0336). An ask
// may call the models, never the board or the run. Without live models each ask runs when its outcome is read.
//
// When the loop over the outcomes ends early, or ctx ends, no request that is still waiting starts.
func (m *Models) Together[T any](ctx context.Context, asks []func(context.Context) (T, error)) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		workers := min(m.access.ClaudeParallel, len(asks))
		if m.Mode() != llm.ModeLive || workers < 2 {
			for _, ask := range asks {
				if !yield(ask(ctx)) {
					return
				}
			}
			return
		}
		type outcome struct {
			value T
			err   error
		}
		outcomes := make([]chan outcome, len(asks))
		for i := range outcomes {
			outcomes[i] = make(chan outcome, 1)
		}
		var group sync.WaitGroup
		var next atomic.Int64
		defer group.Wait()                 // an open request is paid for, so it may end
		defer next.Store(int64(len(asks))) // no further one starts
		for range workers {
			group.Go(func() {
				for i := next.Add(1) - 1; i < int64(len(asks)); i = next.Add(1) - 1 {
					var o outcome
					if ctx.Err() != nil {
						o.err = llm.Stopped(ctx)
					} else {
						o.err = Safely(func() (err error) {
							o.value, err = asks[i](ctx)
							return err
						})
					}
					outcomes[i] <- o
				}
			})
		}
		for _, answered := range outcomes {
			if o := <-answered; !yield(o.value, o.err) {
				return
			}
		}
	}
}

// JevAhead sends the requests of a run to the decision model at the same time. Nothing else changes for the thinker:
// its later Jev call with the same request gets the answer, or the error of the request, and the cost is counted
// there, in the order of the calls. Only live requests are sent ahead, and a kept answer is not asked again.
//
// An answer is kept as soon as it is in, so a run that stops early pays no answer twice. Its tokens then count in the
// usage log and not in the run. The token budget is checked before the requests go out and again at each Jev call, so
// the requests in flight can pass it.
func (m *Models) JevAhead(ctx context.Context, requests []llm.JevRequest) error {
	if m.Mode() != llm.ModeLive || len(requests) < 2 || m.access.JevParallel < 2 {
		return nil
	}
	open := make(map[string]llm.JevRequest)
	var keys []string // in the order of the requests
	for _, request := range requests {
		request.Purpose = m.purpose
		key, err := request.Key(m.identity)
		if err != nil {
			return err
		}
		_, kept := m.access.Answers.Get(key)
		if _, twice := open[key]; kept || twice || m.isAhead(key) {
			continue
		}
		open[key] = request
		keys = append(keys, key)
	}
	if len(open) < 2 {
		return nil
	}
	if err := m.checkBudget(); err != nil {
		return err
	}
	places := make(chan struct{}, m.access.JevParallel)
	var group sync.WaitGroup
	for _, key := range keys {
		places <- struct{}{}
		group.Go(func() {
			defer func() { <-places }()
			answer := m.askAhead(ctx, open[key])
			if answer.err == nil {
				m.keep(key, answer.result)
			}
			m.mu.Lock()
			defer m.mu.Unlock()
			m.ahead[key] = answer
			m.asked = append(m.asked, key)
		})
	}
	group.Wait()
	return nil
}

func (m *Models) isAhead(key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, found := m.ahead[key]
	return found
}

func (m *Models) askAhead(ctx context.Context, request llm.JevRequest) aheadAnswer {
	if ctx.Err() != nil {
		return aheadAnswer{err: llm.Stopped(ctx)}
	}
	started := time.Now()
	var answer aheadAnswer
	answer.err = Safely(func() (err error) {
		answer.result, err = m.access.Gateway.Jev(ctx, request)
		return err
	})
	answer.took = time.Since(started)
	return answer
}
