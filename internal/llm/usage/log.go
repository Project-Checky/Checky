// Package usage holds the usage log and the spending limits of the paid models.
//
// The log is the only memory of what was spent. It has one JSON line per request and nothing from a prompt. Several
// processes share it through a lock on the log file.
//
// A request first reserves its worst-case cost, then writes its line with the real cost. Open reservations live in a
// small file next to the log (<log>.open) and count as spent, so requests that run at the same time cannot cross the
// limit together. One reservation covers one request: a retry is a new request with a new reservation and a new line.
// A reservation that is still open after openFor belongs to a process that was stopped while its request was open.
// It becomes a line of its own with the worst case as cost (StatusAbandoned), so it counts on the day it was made and
// not on every later day.
package usage

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Project-Checky/Checky/internal/atomicfile"
	"github.com/Project-Checky/Checky/internal/filelock"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/textutil"
)

const (
	// LimitShare is the share of a budget that may be spent or reserved. Requests stop there.
	LimitShare = 0.9
	// openFor is longer than any request stays open: the longest wait for one answer is 15 minutes.
	openFor = time.Hour
)

// The values of Entry.Status that do not come from the service. A finished request has the stop reason of the model,
// StatusOK, or http_<code> for an error answer.
const (
	StatusOK           = "ok"
	StatusUnknown      = "unknown"          // sent, and no answer came back: counted with the worst case
	StatusUnreadable   = "usage_unreadable" // answered without readable token counts: counted with the worst case
	StatusNoConnection = "no_connection"    // never sent
	StatusAbandoned    = "abandoned"        // the process was stopped: counted with the worst case
	StatusNoStopReason = "no_stop_reason"
)

// Entry is one line of the log.
type Entry struct {
	Timestamp        string  `json:"timestamp"` // before the request was sent
	Provider         string  `json:"provider"`
	Model            string  `json:"model"`
	Purpose          string  `json:"purpose"`
	InputTokens      int     `json:"input_tokens"` // with those of the cache
	OutputTokens     int     `json:"output_tokens"`
	CostUSD          float64 `json:"cost_usd"`
	CacheReadTokens  int     `json:"cache_read_tokens"`
	CacheWriteTokens int     `json:"cache_write_tokens"`
	Status           string  `json:"status"`
	Seconds          float64 `json:"seconds"`
	Reservation      string  `json:"reservation"`
}

// WorstCase reports whether the request counts with its worst case because nobody knows what it cost.
func (e Entry) WorstCase() bool {
	return e.CostUSD != 0 && slices.Contains([]string{StatusUnknown, StatusUnreadable, StatusAbandoned}, e.Status)
}

// Reservation is an open request with its worst-case cost.
type Reservation struct {
	ID        string  `json:"id"`
	Timestamp string  `json:"timestamp"`
	Provider  string  `json:"provider"`
	Model     string  `json:"model"`
	Purpose   string  `json:"purpose"`
	CostUSD   float64 `json:"cost_usd"`
}

// abandoned is the line of a reservation whose request never settled.
type abandoned struct {
	Timestamp   string  `json:"timestamp"`
	Provider    string  `json:"provider"`
	Model       string  `json:"model"`
	Purpose     string  `json:"purpose"`
	CostUSD     float64 `json:"cost_usd"`
	Status      string  `json:"status"`
	Reservation string  `json:"reservation"`
}

// Path returns the log file: CHECKY_USAGE_LOG, by default <data folder>/llm-usage.jsonl.
func Path(env llm.Env, dataDir string) string {
	return env.Path("CHECKY_USAGE_LOG", filepath.Join(dataDir, "llm-usage.jsonl"))
}

// Log is the log file, the open reservations next to it, and the limits. It is safe for concurrent use, also by
// several processes and by several Logs on one file.
type Log struct {
	path   string
	limits Limits
	now    func() time.Time

	mu    sync.Mutex // guards tally, and keeps the requests of this process from queueing at the file lock
	tally tally
}

// New returns the log at path. The file need not exist.
func New(path string, limits Limits) *Log {
	return &Log{path: path, limits: limits, now: time.Now}
}

// FromEnv returns the log and the limits the environment names.
func FromEnv(env llm.Env, dataDir string) (*Log, error) {
	limits, err := LimitsFromEnv(env)
	if err != nil {
		return nil, err
	}
	return New(Path(env, dataDir), limits), nil
}

// Path returns the log file.
func (l *Log) Path() string { return l.path }

// Budget returns the budget of a provider.
func (l *Log) Budget(provider string) float64 { return l.limits.Budget[provider] }

// Limit returns the spending at which the requests to a provider stop.
func (l *Log) Limit(provider string) float64 { return l.limits.Budget[provider] * LimitShare }

// PerDay returns the budget of a provider per UTC day. ok is false when there is none.
func (l *Log) PerDay(provider string) (budget float64, ok bool) {
	budget, ok = l.limits.PerDay[provider]
	return budget, ok
}

// Entries returns the lines of the log. Of several lines for one reservation only one counts: the line of the
// settled request, else the abandoned one. A request that settles after it was taken for abandoned, or a stop between
// writing an abandoned line and dropping the reservation, so costs nothing twice.
func (l *Log) Entries() ([]Entry, error) {
	lines, err := readRows[Entry](l.path)
	if err != nil {
		return nil, err
	}
	var entries []Entry
	settled := map[string]int{}
	for _, entry := range lines {
		at, known := settled[entry.Reservation]
		switch {
		case entry.Reservation == "" || !known:
			settled[entry.Reservation] = len(entries)
			entries = append(entries, entry)
		case entry.Status != StatusAbandoned:
			entries[at] = entry
		}
	}
	return entries, nil
}

// OpenBeside returns the open reservations that have no line in entries yet.
func (l *Log) OpenBeside(entries []Entry) ([]Reservation, error) {
	open, err := l.openReservations()
	if err != nil {
		return nil, err
	}
	done := map[string]bool{}
	for _, entry := range entries {
		done[entry.Reservation] = true
	}
	return slices.DeleteFunc(open, func(r Reservation) bool { return done[r.ID] }), nil
}

func (l *Log) openPath() string { return l.path + ".open" }

func (l *Log) openReservations() ([]Reservation, error) {
	return readRows[Reservation](l.openPath())
}

// Request is what a reservation is made for.
type Request struct {
	Provider     string
	Model        string
	Purpose      string
	WorstCaseUSD float64
}

// Reserve checks the limits and reserves the worst case of one request. It returns the id for Settle. The error is an
// llm.ErrBudgetExceeded when a limit is reached, or when this request could cross it.
func (l *Log) Reserve(request Request) (id string, err error) {
	err = l.locked(func(file *os.File) error {
		if err := l.tally.read(l.path); err != nil {
			return err
		}
		open, err := l.closeAbandoned(file)
		if err != nil {
			return err
		}
		if err := l.tally.read(l.path); err != nil { // the abandoned lines it wrote
			return err
		}
		if err := l.checkLimits(request, reservedCost(open, request.Provider)); err != nil {
			return err
		}
		id = newID()
		return l.writeOpen(append(open, Reservation{ID: id, Timestamp: isotime.Format(l.now()), Provider: request.Provider,
			Model: request.Model, Purpose: request.Purpose, CostUSD: request.WorstCaseUSD}))
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

func (l *Log) checkLimits(request Request, reserved float64) error {
	provider, worst := request.Provider, request.WorstCaseUSD
	spent := l.tally.total[provider] + reserved
	limit := l.Limit(provider)
	if spent >= limit {
		return llm.Errorf(llm.ErrBudgetExceeded, "%s: %.4f USD are spent or reserved, the limit is %.2f USD (%s%% of %.2f USD)",
			provider, spent, limit, textutil.Percent(LimitShare, 0), l.Budget(provider))
	}
	if spent+worst > limit {
		return llm.Errorf(llm.ErrBudgetExceeded, "%s: this request could cost up to %.4f USD, with %.4f USD spent or reserved "+
			"it would cross the limit of %.2f USD", provider, worst, spent, limit)
	}
	perDay, ok := l.PerDay(provider)
	if !ok {
		return nil
	}
	today := l.tally.byDay[dayOf{isotime.Day(l.now()), provider}] + reserved
	if today+worst > perDay {
		return llm.Errorf(llm.ErrBudgetExceeded, "%s: %.4f USD are spent or reserved today, this request could cost up to %.4f USD, "+
			"the limit per day is %.2f USD", provider, today, worst, perDay)
	}
	return nil
}

// Settle appends the line of a finished request and drops its reservation.
func (l *Log) Settle(id string, entry Entry) error {
	entry.Reservation = id
	return l.locked(func(file *os.File) error {
		// the line first: a stop in between leaves a reservation that is known to be done, never a lost cost
		if err := appendRows(file, entry); err != nil {
			return err
		}
		open, err := l.openReservations()
		if err != nil {
			return err
		}
		return l.writeOpen(slices.DeleteFunc(open, func(r Reservation) bool { return r.ID == id }))
	})
}

// closeAbandoned writes the reservations older than openFor as lines with their worst case and returns the rest. A
// reservation that has a line already is dropped: a stop came before the drop.
func (l *Log) closeAbandoned(file *os.File) ([]Reservation, error) {
	all, err := l.openReservations()
	if err != nil {
		return nil, err
	}
	var open []Reservation
	var closed []any
	for _, r := range all {
		if _, done := l.tally.counted[r.ID]; done {
			continue
		}
		// a reservation without a readable time cannot be told from an abandoned one
		if made, err := isotime.Parse(r.Timestamp); err == nil && l.now().Sub(made) <= openFor {
			open = append(open, r)
			continue
		}
		closed = append(closed, abandoned{Timestamp: r.Timestamp, Provider: r.Provider, Model: r.Model, Purpose: r.Purpose,
			CostUSD: r.CostUSD, Status: StatusAbandoned, Reservation: r.ID})
	}
	if len(open) == len(all) {
		return open, nil
	}
	if err := appendRows(file, closed...); err != nil {
		return nil, err
	}
	return open, l.writeOpen(open)
}

// locked runs do with the log file open for appending, under an exclusive lock.
func (l *Log) locked(do func(*os.File) error) (err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(l.path), 0o755); err != nil {
		return fmt.Errorf("usage log: %w", err)
	}
	file, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("usage log: %w", err)
	}
	defer func() {
		// closing gives the lock back. An error of do stays as it is, because callers look at its type
		if closed := file.Close(); err == nil && closed != nil {
			err = fmt.Errorf("usage log: %w", closed)
		}
	}()
	if err := filelock.OnFile(file, unix.LOCK_EX); err != nil {
		return fmt.Errorf("lock usage log %s: %w", l.path, err)
	}
	return do(file)
}

func (l *Log) writeOpen(open []Reservation) error {
	if len(open) == 0 {
		if err := os.Remove(l.openPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("usage log: %w", err)
		}
		return nil
	}
	data, err := encodeRows(open...)
	if err != nil {
		return err
	}
	return atomicfile.Write(l.openPath(), data, 0o644)
}

// appendRows adds lines and waits until they are on the disk.
func appendRows[T any](file *os.File, rows ...T) error {
	data, err := encodeRows(rows...)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		return fmt.Errorf("usage log: %w", err)
	}
	if err := file.Sync(); err != nil {
		return fmt.Errorf("usage log: %w", err)
	}
	return nil
}

func encodeRows[T any](rows ...T) ([]byte, error) {
	var text bytes.Buffer
	for _, row := range rows {
		if err := json.MarshalWrite(&text, row); err != nil {
			return nil, fmt.Errorf("usage log: %w", err)
		}
		text.WriteByte('\n')
	}
	return text.Bytes(), nil
}

func newID() string {
	id := make([]byte, 16)
	_, _ = rand.Read(id) // never fails, see its documentation
	return hex.EncodeToString(id)
}
