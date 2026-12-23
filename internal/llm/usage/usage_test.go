package usage

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/llm"
)

var now = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func newLog(t *testing.T, limits Limits) *Log {
	t.Helper()
	log := New(filepath.Join(t.TempDir(), "usage.jsonl"), limits)
	log.now = func() time.Time { return now }
	return log
}

func budgets(anthropic, typesafe float64) Limits {
	return Limits{Budget: map[string]float64{llm.Anthropic: anthropic, llm.TypeSafe: typesafe}}
}

func add(t *testing.T, path, text string) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString(text); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func content(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// must returns a function that takes the two results of a call and fails the test on an error.
func must[T any](t *testing.T) func(T, error) T {
	return func(value T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func readTally(t *testing.T, sums *tally, path string) {
	t.Helper()
	if err := sums.read(path); err != nil {
		t.Fatal(err)
	}
}

type vectors struct {
	Lines []struct {
		Entry       Entry  `json:"entry"`
		Reservation string `json:"reservation"`
		Line        string `json:"line"`
	} `json:"lines"`
	Logs []struct {
		Name       string             `json:"name"`
		Log        string             `json:"log"`
		Entries    int                `json:"entries"`
		Spent      map[string]float64 `json:"spent"`
		SpentToday map[string]float64 `json:"spent_today"`
		Tally      map[string]float64 `json:"tally"`
		TallyByDay [][3]any           `json:"tally_by_day"`
		State      map[string]State   `json:"state"`
	} `json:"logs"`
}

func readVectors(t *testing.T) (v vectors) {
	t.Helper()
	if err := json.Unmarshal([]byte(content(t, "../../../testdata/vectors/usage.json")), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestLinesAsInTheReference(t *testing.T) {
	t.Parallel()
	for _, tt := range readVectors(t).Lines {
		if !strings.Contains(tt.Line, "input_tokens") { // a line no gateway writes
			continue
		}
		entry := tt.Entry
		entry.Reservation = tt.Reservation
		data, err := encodeRows(entry)
		if err != nil {
			t.Fatal(err)
		}
		// the same members with the same values in the same order. Only blanks and the form of a number differ
		if got, want := members(t, string(data)), members(t, tt.Line); !slices.Equal(got, want) {
			t.Errorf("got  %v\nwant %v", got, want)
		}
	}
}

func members(t *testing.T, object string) []string {
	t.Helper()
	dec := jsontext.NewDecoder(strings.NewReader(object))
	var out []string
	for {
		token, err := dec.ReadToken()
		if err != nil {
			t.Fatal(err)
		}
		if token.Kind() == jsontext.KindEndObject {
			return out
		}
		if token.Kind() == jsontext.KindNumber {
			value, err := token.Float()
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, fmt.Sprint(value))
			continue
		}
		out = append(out, token.String())
	}
}

func TestLogsAsInTheReference(t *testing.T) {
	t.Parallel()
	for _, tt := range readVectors(t).Logs {
		t.Run(tt.Name, func(t *testing.T) {
			t.Parallel()
			log := newLog(t, budgets(50, 10))
			add(t, log.Path(), tt.Log)
			if got := len(must[[]Entry](t)(log.Entries())); got != tt.Entries {
				t.Errorf("%d entries, want %d", got, tt.Entries)
			}
			for _, provider := range llm.Providers() {
				if got := must[float64](t)(log.Spent(provider)); got != tt.Spent[provider] {
					t.Errorf("%s: spent %v, want %v", provider, got, tt.Spent[provider])
				}
				if got := must[float64](t)(log.SpentToday(provider)); got != tt.SpentToday[provider] {
					t.Errorf("%s: spent today %v, want %v", provider, got, tt.SpentToday[provider])
				}
			}
			if diff := cmp.Diff(tt.State, must[map[string]State](t)(log.States())); diff != "" {
				t.Error(diff)
			}
			var sums tally
			readTally(t, &sums, log.Path())
			if diff := cmp.Diff(tt.Tally, sums.total); diff != "" {
				t.Error(diff)
			}
			byDay := map[dayOf]float64{}
			for _, row := range tt.TallyByDay {
				byDay[dayOf{fmt.Sprint(row[0]), fmt.Sprint(row[1])}], _ = row[2].(float64)
			}
			if diff := cmp.Diff(byDay, sums.byDay, cmp.AllowUnexported(dayOf{})); diff != "" {
				t.Error(diff)
			}
		})
	}
}

func TestTallyReadInPiecesCountsWhatTheWholeLogCounts(t *testing.T) {
	t.Parallel()
	log := newLog(t, budgets(50, 10))
	var sums tally
	add(t, log.Path(), `{"provider":"anthropic","cost_usd":1,"timestamp":"2026-11-29T01:00:00Z"}
{"provider":"anthropic","cost_usd":2,"timestamp":"2026-11-29T01:00:00Z","reservation":"r1","status":"abandoned"}
`)
	readTally(t, &sums, log.Path())
	// the request settles after it was taken for abandoned: its real cost replaces the worst case
	add(t, log.Path(), `{"provider":"anthropic","cost_usd":0.5,"timestamp":"2026-11-29T01:00:00Z","reservation":"r1"}
{"provider":"typesafe","cost_usd":0.25,"timestamp":"2026-11-28T23:00:00Z"}
`)
	readTally(t, &sums, log.Path())
	// an abandoned line after the settled one counts nothing, and a line without its end waits
	add(t, log.Path(), `{"provider":"anthropic","cost_usd":9,"timestamp":"2026-11-29T01:00:00Z","reservation":"r1","status":"abandoned"}
{"provider":"anthropic","cost_usd":4,"timestamp":"2026-11-29T01:00:00Z"}`)
	readTally(t, &sums, log.Path())
	if diff := cmp.Diff(map[string]float64{"anthropic": 1.5, "typesafe": 0.25}, sums.total); diff != "" {
		t.Error(diff)
	}
	add(t, log.Path(), "\n")
	readTally(t, &sums, log.Path())
	if spent := must[float64](t)(log.Spent(llm.Anthropic)); sums.total["anthropic"] != 5.5 || spent != 5.5 {
		t.Errorf("tally %v, log %v, want 5.5", sums.total["anthropic"], spent)
	}
	want := map[dayOf]float64{{"2026-11-29", "anthropic"}: 5.5, {"2026-11-28", "typesafe"}: 0.25}
	if diff := cmp.Diff(want, sums.byDay, cmp.AllowUnexported(dayOf{})); diff != "" {
		t.Error(diff)
	}
	if _, ok := sums.counted["r1"]; !ok || len(sums.counted) != 1 {
		t.Errorf("counted %v", sums.counted)
	}
}

func TestLogThatGotShorterIsReadAgain(t *testing.T) {
	t.Parallel()
	log := newLog(t, budgets(50, 10))
	var sums tally
	add(t, log.Path(), `{"provider":"anthropic","cost_usd":3}`+"\n"+`{"provider":"anthropic","cost_usd":2}`+"\n")
	readTally(t, &sums, log.Path())
	if err := os.WriteFile(log.Path(), []byte(`{"provider":"anthropic","cost_usd":1}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	readTally(t, &sums, log.Path())
	if sums.total["anthropic"] != 1 {
		t.Errorf("got %v", sums.total)
	}
	if err := os.Remove(log.Path()); err != nil {
		t.Fatal(err)
	}
	readTally(t, &sums, log.Path())
	if len(sums.total) != 0 {
		t.Errorf("a log that is gone still counts %v", sums.total)
	}
}

func reserve(log *Log, worst float64) (string, error) {
	return log.Reserve(Request{Provider: llm.Anthropic, Model: "m", Purpose: "p", WorstCaseUSD: worst})
}

func wantRefused(t *testing.T, err error, text string) {
	t.Helper()
	if !errors.Is(err, llm.ErrBudgetExceeded) || !strings.Contains(err.Error(), text) {
		t.Errorf("got %v, want a refusal with %q", err, text)
	}
}

func TestLimitSeesTheLinesOfAnotherProcess(t *testing.T) {
	t.Parallel()
	limits := budgets(10, 10)
	limits.PerDay = map[string]float64{llm.Anthropic: 5}
	log := newLog(t, limits)
	id := must[string](t)(reserve(log, 1))
	if err := log.Settle(id, Entry{Provider: llm.Anthropic, CostUSD: 1, Timestamp: isotime.Format(now)}); err != nil {
		t.Fatal(err)
	}
	other := New(log.Path(), limits)
	other.now = log.now
	id = must[string](t)(reserve(other, 3.5))
	if err := other.Settle(id, Entry{Provider: llm.Anthropic, CostUSD: 3.5, Timestamp: isotime.Format(now)}); err != nil {
		t.Fatal(err)
	}
	_, err := reserve(log, 1) // 1.0 + 3.5 + 1.0 crosses the 5 USD of the day
	wantRefused(t, err, "anthropic: 4.5000 USD are spent or reserved today, this request could cost up to 1.0000 USD, the limit per day is 5.00 USD")
}

func TestLimits(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name  string
		log   string
		open  string
		worst float64
		want  string // empty: the request may go out
	}{
		{"below", `{"provider":"anthropic","cost_usd":44.9}`, "", 0.05, ""},
		{"at the limit", `{"provider":"anthropic","cost_usd":45}`, "", 0,
			"anthropic: 45.0000 USD are spent or reserved, the limit is 45.00 USD (90% of 50.00 USD)"},
		{"above", `{"provider":"anthropic","cost_usd":47}`, "", 0, "limit is 45.00 USD"},
		{"the worst case crosses it", `{"provider":"anthropic","cost_usd":44.9}`, "", 0.2,
			"anthropic: this request could cost up to 0.2000 USD, with 44.9000 USD spent or reserved it would cross the limit of 45.00 USD"},
		{"another provider", `{"provider":"typesafe","cost_usd":9}`, "", 1, ""},
		{"an open reservation", "", `{"id":"x","timestamp":"2026-12-01T11:30:00Z","provider":"anthropic","cost_usd":45}`, 0, "45.0000 USD are spent or reserved"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			log := newLog(t, budgets(50, 10))
			add(t, log.Path(), tt.log+"\n")
			add(t, log.openPath(), tt.open+"\n")
			_, err := reserve(log, tt.worst)
			if tt.want == "" {
				if err != nil {
					t.Error(err)
				}
				return
			}
			wantRefused(t, err, tt.want)
		})
	}
}

func TestParallelReservationsCannotCrossTheLimit(t *testing.T) {
	t.Parallel()
	first := newLog(t, budgets(1, 1))
	second := New(first.Path(), first.limits) // like another process: it shares only the files
	second.now = first.now
	var wg sync.WaitGroup
	var mu sync.Mutex
	reserved := 0
	for i := range 12 {
		log := []*Log{first, second}[i%2]
		wg.Go(func() {
			_, err := reserve(log, 0.25)
			if err != nil && !errors.Is(err, llm.ErrBudgetExceeded) {
				t.Error(err)
			}
			if err == nil {
				mu.Lock()
				defer mu.Unlock()
				reserved++
			}
		})
	}
	wg.Wait()
	if reserved != 3 { // 0.75 USD, a fourth would cross 0.90 USD
		t.Errorf("%d reservations", reserved)
	}
	if spent := must[float64](t)(first.Spent(llm.Anthropic)); !near(spent, 0.75) {
		t.Errorf("spent %v", spent)
	}
}

func TestAbandonedReservationBecomesALineOfItsOwnDay(t *testing.T) {
	t.Parallel()
	limits := budgets(50, 10)
	limits.PerDay = map[string]float64{llm.Anthropic: 0.5}
	log := newLog(t, limits)
	add(t, log.openPath(), `{"id":"old","timestamp":"2026-11-30T12:00:00Z","provider":"anthropic","model":"m","purpose":"p","cost_usd":0.7}
{"id":"new","timestamp":"2026-12-01T11:59:00Z","provider":"anthropic","model":"m","purpose":"p","cost_usd":0.1}
`)
	must[string](t)(reserve(log, 0.3)) // today 0.1 is open, and 0.3 fits under 0.5. The 0.7 of yesterday do not count
	want := `{"timestamp":"2026-11-30T12:00:00Z","provider":"anthropic","model":"m","purpose":"p","cost_usd":0.7,"status":"abandoned","reservation":"old"}` + "\n"
	if got := content(t, log.Path()); got != want {
		t.Errorf("got %s", got)
	}
	open := must[[]Reservation](t)(log.openReservations())
	if len(open) != 2 || open[0].ID != "new" {
		t.Errorf("open %v", open)
	}
	if spent := must[float64](t)(log.Spent(llm.Anthropic)); !near(spent, 1.1) { // the overall limit still counts it
		t.Errorf("spent %v", spent)
	}
	if today := must[float64](t)(log.SpentToday(llm.Anthropic)); !near(today, 0.4) {
		t.Errorf("today %v", today)
	}
}

func TestReservationWithoutAReadableTimeIsAbandoned(t *testing.T) {
	t.Parallel()
	log := newLog(t, budgets(50, 10))
	add(t, log.openPath(), `{"id":"x","timestamp":"soon","provider":"anthropic","cost_usd":0.7}`+"\n")
	must[string](t)(reserve(log, 0.1))
	entries := must[[]Entry](t)(log.Entries())
	if len(entries) != 1 || !entries[0].WorstCase() || entries[0].Reservation != "x" {
		t.Errorf("entries %v", entries)
	}
}

func TestReservationIsCountedOnceAfterAStopOrALateAnswer(t *testing.T) {
	t.Parallel()
	log := newLog(t, budgets(50, 10))
	// a stop came after the abandoned line was written and before the reservation was dropped
	add(t, log.Path(), `{"timestamp":"2026-12-01T10:00:00Z","provider":"anthropic","model":"m","purpose":"p","cost_usd":0.7,"status":"abandoned","reservation":"r1"}`+"\n")
	add(t, log.openPath(), `{"id":"r1","timestamp":"2026-12-01T10:00:00Z","provider":"anthropic","model":"m","purpose":"p","cost_usd":0.7}`+"\n")
	if spent := must[float64](t)(log.Spent(llm.Anthropic)); !near(spent, 0.7) {
		t.Errorf("spent %v", spent)
	}
	must[string](t)(reserve(log, 0.1))
	if spent := must[float64](t)(log.Spent(llm.Anthropic)); !near(spent, 0.8) || strings.Count(content(t, log.Path()), "\n") != 1 {
		t.Errorf("spent %v, log %s", spent, content(t, log.Path()))
	}
	// the request was not dead: it answers late and settles with its real cost, which replaces the worst case
	if err := log.Settle("r1", Entry{Timestamp: "2026-12-01T10:00:00Z", Provider: llm.Anthropic, CostUSD: 0.05, Status: "end_turn"}); err != nil {
		t.Fatal(err)
	}
	entries := must[[]Entry](t)(log.Entries())
	if len(entries) != 1 || entries[0].Status != "end_turn" {
		t.Errorf("entries %v", entries)
	}
	if spent := must[float64](t)(log.Spent(llm.Anthropic)); !near(spent, 0.15) {
		t.Errorf("spent %v", spent)
	}
}

func TestLastSettleRemovesTheFileOfTheReservations(t *testing.T) {
	t.Parallel()
	log := newLog(t, budgets(50, 10))
	first, second := must[string](t)(reserve(log, 0.1)), must[string](t)(reserve(log, 0.1))
	for _, id := range []string{first, second} {
		if err := log.Settle(id, Entry{Provider: llm.Anthropic}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(log.openPath()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the file is still there: %v", err)
	}
}

// Spending that cannot be read must stop the requests, not look like nothing.
func TestLineThatIsNoEntryIsAnError(t *testing.T) {
	t.Parallel()
	log := newLog(t, budgets(50, 10))
	add(t, log.Path(), `{"provider":"anthropic","cost_usd":"many"}`+"\n")
	if _, err := reserve(log, 0.1); err == nil || !strings.Contains(err.Error(), "cost_usd") {
		t.Errorf("got %v", err)
	}
}

func TestFromEnv(t *testing.T) {
	t.Parallel()
	env := map[string]string{}
	lookup := func(name string) string { return env[name] }
	log := must[*Log](t)(FromEnv(lookup, "/data"))
	if log.Path() != "/data/llm-usage.jsonl" || log.Budget(llm.Anthropic) != 50 || log.Limit(llm.TypeSafe) != 9 {
		t.Errorf("defaults: %s %+v", log.Path(), log.limits)
	}
	if _, ok := log.PerDay(llm.Anthropic); ok {
		t.Error("a limit per day without the variable")
	}
	home := must[string](t)(os.UserHomeDir())
	env = map[string]string{"CHECKY_USAGE_LOG": "~/u.jsonl", "CHECKY_BUDGET_ANTHROPIC_USD": "5", "CHECKY_BUDGET_ANTHROPIC_PER_DAY_USD": " 6 "}
	log = must[*Log](t)(FromEnv(lookup, "/data"))
	if perDay, ok := log.PerDay(llm.Anthropic); log.Path() != filepath.Join(home, "u.jsonl") || log.Budget(llm.Anthropic) != 5 || !ok || perDay != 6 {
		t.Errorf("got %s %+v", log.Path(), log.limits)
	}
	env = map[string]string{"CHECKY_BUDGET_TYPESAFE_USD": "ten"}
	if _, err := FromEnv(lookup, ""); err == nil || !strings.Contains(err.Error(), "CHECKY_BUDGET_TYPESAFE_USD") {
		t.Errorf("got %v", err)
	}
}
