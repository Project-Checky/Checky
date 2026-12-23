// Package status writes the status file of a repository: what a round does right now.
//
// The export is written when a round ends, so it never shows a run that is under way. The runner writes this small file
// beside the export while it works, and the dashboard sends it on to an open page. It is for a reader who waits: a
// round never fails because the file could not be written, so no method returns an error (docs/adr/0294).
package status

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/Project-Checky/Checky/internal/atomicfile"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/llm/usage"
)

const (
	writeEvery = 500 * time.Millisecond // a thinker may report progress far more often than a reader can follow
	eventsKept = 30                     // the runs of a round that a reader sees, newest last
	// BeatEvery is how often the file is written while nothing happens: a fetch or a thinker can work for many minutes
	// without a word. A reader takes ten minutes without a write as dead.
	BeatEvery = 30 * time.Second
)

// RoundState is the state of a round.
type RoundState string

// The states of a round.
const (
	Running RoundState = "running"
	Idle    RoundState = "idle"
	Failed  RoundState = "failed" // the round broke, State.Error says why
)

// State is the content of the file. A pointer that is nil is null.
type State struct {
	State          RoundState             `json:"state,omitzero"`
	Source         string                 `json:"source,omitzero"` // the command that started the round: run, watch, once, ask, review, rebuild
	RoundStartedAt string                 `json:"round_started_at,omitzero"`
	FinishedAt     *string                `json:"finished_at"`
	UpdatedAt      string                 `json:"updated_at"`
	Round          int                    `json:"round"` // which pass over the thinkers this is
	Step           int                    `json:"step"`
	Steps          int                    `json:"steps"`
	Ran            int                    `json:"ran"`    // runs executed in this round so far
	Failed         int                    `json:"failed"` // how many of them did not end done
	CostUSD        float64                `json:"cost_usd"`
	Phase          *string                `json:"phase"`  // what happens while no thinker runs, for example a fetch
	Detail         *string                `json:"detail"` // the last line that step printed
	Error          *string                `json:"error"`  // why the round broke, in one line
	Events         []Event                `json:"events"`
	Interval       *int                   `json:"interval,omitzero"` // seconds between two rounds of the watcher
	Current        *Current               `json:"current"`
	Last           *Last                  `json:"last,omitzero"`
	Budget         map[string]usage.State `json:"budget,omitzero"`
}

// Event is a run that ended in the round under way.
type Event struct {
	Thinker  string  `json:"thinker"`
	Frame    string  `json:"frame"` // the label
	FrameKey string  `json:"frame_key"`
	Status   string  `json:"status"`
	Seconds  float64 `json:"seconds"`
	CostUSD  float64 `json:"cost_usd"`
	Notes    int     `json:"notes"`
	Rejected int     `json:"rejected"`
	Error    *string `json:"error"` // its first line
	EndedAt  string  `json:"ended_at"`
}

// Current is the run under way.
type Current struct {
	Thinker   string  `json:"thinker"`
	Frame     string  `json:"frame"`
	FrameKey  string  `json:"frame_key"`
	StartedAt string  `json:"started_at"`
	Done      *int    `json:"done"`
	Total     *int    `json:"total"`
	CostUSD   float64 `json:"cost_usd"`
	Calls     int     `json:"calls,omitzero"` // model answers of this run so far
	LastCall  *Call   `json:"last_call,omitzero"`
}

// Call is the last answer a model gave in the run under way.
type Call struct {
	Kind    string  `json:"kind"` // decision_model | llm
	Model   string  `json:"model"`
	Seconds float64 `json:"seconds"`
	Tokens  int     `json:"tokens"`
	Answer  *string `json:"answer"` // a decision model: its answers in a few words
}

// Last is the run that ended last.
type Last struct {
	Thinker  string `json:"thinker"`
	Frame    string `json:"frame"`
	FrameKey string `json:"frame_key"`
	Status   string `json:"status"`
}

// File is the status file of a repository. A nil File writes nothing, for a round nobody follows. It is safe for
// concurrent use.
type File struct {
	path string
	now  func() time.Time

	mu      sync.Mutex // the heartbeat writes from its own goroutine
	state   State
	written time.Time
}

// New returns the file at path. It starts empty: the first Update sets what a reader sees.
func New(path string) *File {
	return &File{path: path, now: time.Now}
}

// Load is New with what the file holds now, so a command can add to the state another one wrote.
func Load(path string) *File {
	f := New(path)
	data, err := os.ReadFile(path)
	if err != nil {
		return f
	}
	var state State
	if json.Unmarshal(data, &state) == nil {
		f.state = state
	}
	return f
}

// State returns what was set last. Its lists and pointers are shared: do not change them.
func (f *File) State() State {
	if f == nil {
		return State{}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state
}

// Update changes the state and writes the file.
func (f *File) Update(change func(*State)) {
	f.write(change, true)
}

// UpdateSoon is Update for a change that comes many times a second: it skips the write when the last one was a moment
// ago. The change is kept for the next write.
func (f *File) UpdateSoon(change func(*State)) {
	f.write(change, false)
}

func (f *File) write(change func(*State), always bool) {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	change(&f.state)
	now := f.now()
	if !always && now.Sub(f.written) < writeEvery {
		return
	}
	f.written = now
	f.state.UpdatedAt = isotime.Format(now)
	// deploy/local-deploy.sh searches for "state": "running", with the blank
	data, err := json.Marshal(f.state, jsontext.SpaceAfterColon(true), jsontext.SpaceAfterComma(true))
	if err != nil {
		return
	}
	_ = atomicfile.Write(f.path, append(data, '\n'), 0o644)
}

// Fail says that the round broke. A reader sees it until the next round starts.
func (f *File) Fail(reason string) {
	f.Update(func(s *State) {
		s.State, s.Error, s.Current, s.Phase, s.FinishedAt = Failed, &reason, nil, nil, new(isotime.Format(f.now()))
	})
}

// AddEvent keeps a run that ended in the list of the round.
func (s *State) AddEvent(e Event) {
	kept := s.Events[max(0, len(s.Events)+1-eventsKept):]
	s.Events = append(slices.Clone(kept), e) // a State that was handed out keeps its list
}

// KeepAlive writes the file every so often until stop is called, so a reader can tell a long step from a process that
// died.
func (f *File) KeepAlive(every time.Duration) (stop func()) {
	if f == nil {
		return func() {}
	}
	done := make(chan struct{})
	var beat sync.WaitGroup
	beat.Go(func() {
		ticker := time.NewTicker(every)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if f.State().State == Running {
					f.Update(func(*State) {})
				}
			}
		}
	})
	return sync.OnceFunc(func() {
		close(done)
		beat.Wait()
	})
}
