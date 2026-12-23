package news

import (
	"fmt"
	"slices"
	"testing"
	"time"

	gocmp "github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/changes"
)

func windowOf(t *testing.T, start, end string) changes.Window {
	t.Helper()
	return changes.Window{Start: at(t, start), End: at(t, end)}
}

func TestReferenceNeedsHistory(t *testing.T) {
	t.Parallel()
	oneDay := windowOf(t, "2026-11-26T22:00:00Z", "2026-11-27T20:00:00Z")
	month := windowOf(t, "2026-10-28T00:00:00Z", "2026-11-27T00:00:00Z")
	if referenceOf(oneDay, nil) != nil {
		t.Error("without an event there is no reference")
	}
	for _, tt := range []struct {
		name    string
		window  changes.Window
		history string
		days    int // 0: no reference by day
		first   string
		basis   string // "": no reference
	}{
		{"one second short of 14 days", oneDay, "2026-11-13T22:00:01Z", 0, "", ""},
		{"14 days", oneDay, "2026-11-12T22:00:00Z", 14, "2026-11-12", "the 14 days before"},
		{"the 30 UTC days before the day of the start", oneDay, "2025-01-01T00:00:00Z", 30, "2026-10-27", "the 30 days before"},
		{"27 days for a window of 30", month, "2026-10-01T00:00:00Z", 0, "", ""},
		{"the span before a long window", month, "2026-09-01T00:00:00Z", 0, "", "the 30 days before"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ref := referenceOf(tt.window, new(at(t, tt.history)))
			if tt.basis == "" {
				if ref != nil {
					t.Errorf("got %+v, want none", ref)
				}
				return
			}
			if ref == nil || ref.basis() != tt.basis || len(ref.days) != tt.days {
				t.Fatalf("got %+v", ref)
			}
			if tt.days > 0 && ref.days[0] != tt.first {
				t.Errorf("got the first day %s, want %s", ref.days[0], tt.first)
			}
			if want := (changes.Window{Start: at(t, "2026-09-28T00:00:00Z"), End: tt.window.Start}); tt.days == 0 && ref.span != want {
				t.Errorf("got the span %v, want %v", ref.span, want)
			}
		})
	}
}

func TestUsualCountOfAShortWindow(t *testing.T) {
	t.Parallel()
	window, history := windowOf(t, "2026-11-26T22:00:00Z", "2026-11-27T20:00:00Z"), at(t, "2026-01-01T00:00:00Z")
	var quiet, busy []time.Time // one on three of the 30 days, and four a day
	for _, d := range []int{3, 10, 17} {
		quiet = append(quiet, at(t, fmt.Sprintf("2026-11-%02dT12:00:00Z", d)))
	}
	for d := 1; d <= 25; d++ {
		busy = append(busy, slices.Repeat([]time.Time{at(t, fmt.Sprintf("2026-11-%02dT12:00:00Z", d))}, 4)...)
	}
	for _, tt := range []struct {
		name    string
		before  []time.Time
		inside  int
		usual   float64
		unusual bool
	}{
		{"three on quiet days", quiet, 3, 0, true}, {"two are never a rate", quiet, 2, 0, false},
		{"three on busy days", busy, 3, 4, false}, {"four on busy days", busy, 4, 4, true},
	} {
		events := slices.Concat(tt.before, slices.Repeat([]time.Time{at(t, "2026-11-27T08:00:00Z")}, tt.inside))
		usual, unusual := usualCount(events, window, &history)
		if want := (kind.Usual{Value: tt.usual, Basis: "median per day, 30 days before"}); usual == nil || *usual != want || unusual != tt.unusual {
			t.Errorf("%s: got %+v, %v", tt.name, usual, unusual)
		}
		if usual, unusual := usualCount(events, window, nil); usual != nil || unusual {
			t.Errorf("%s: got %+v without history", tt.name, usual)
		}
	}
}

func TestUsualCountAndShareOfALongWindow(t *testing.T) {
	t.Parallel()
	window, history := windowOf(t, "2026-10-28T00:00:00Z", "2026-11-27T00:00:00Z"), at(t, "2026-01-01T00:00:00Z")
	events := func(before, inside int) []time.Time {
		return slices.Concat(slices.Repeat([]time.Time{at(t, "2026-10-10T00:00:00Z")}, before),
			slices.Repeat([]time.Time{at(t, "2026-11-10T00:00:00Z")}, inside))
	}
	const basis = "the 30 days before"
	for _, tt := range []struct {
		name           string
		before, inside int
		unusual        bool
	}{
		{"one and a half times", 10, 15, true}, {"less than that", 10, 14, false}, {"three times as many, but only four more", 2, 6, false},
		{"from none", 0, 5, true},
	} {
		usual, unusual := usualCount(events(tt.before, tt.inside), window, &history)
		if usual == nil || *usual != (kind.Usual{Value: float64(tt.before), Basis: basis}) || unusual != tt.unusual {
			t.Errorf("%s: got %+v, %v", tt.name, usual, unusual)
		}
	}
	for _, tt := range []struct {
		name                   string
		part, total, value, of int
		unusual                bool
	}{
		{"10% to 30%", 10, 100, 3, 10, true}, {"seven items", 10, 100, 3, 7, false}, {"ten points, not twice", 20, 100, 3, 10, false},
		{"three times, nine points", 4, 100, 13, 100, false}, {"three times, ten points", 4, 100, 14, 100, true},
	} {
		usual, unusual := usualShare(events(tt.part, tt.value), events(tt.total, tt.of), window, &history)
		if diff := gocmp.Diff(&kind.Usual{Value: float64(tt.part), Of: &tt.total, Basis: basis}, usual); diff != "" || unusual != tt.unusual {
			t.Errorf("%s: got %v\n%s", tt.name, unusual, diff)
		}
	}
	if usual, unusual := usualShare(events(0, 5), events(0, 10), window, &history); usual != nil || unusual {
		t.Errorf("nothing to compare with: got %+v, %v", usual, unusual)
	}
}

func TestDaySeries(t *testing.T) {
	t.Parallel()
	points := daySeries([]time.Time{at(t, "2026-11-27T23:59:59Z"), at(t, "2026-11-14T00:00:00Z"), at(t, "2026-11-13T23:59:59Z")},
		at(t, "2026-11-27T20:00:00Z"))
	want := make([]kind.DayValue, 14)
	for i := range want {
		want[i].Date = isotime.Day(at(t, "2026-11-14").AddDate(0, 0, i))
	}
	want[0].Value, want[13].Value = 1, 1
	if diff := gocmp.Diff(want, points); diff != "" {
		t.Error(diff)
	}
}

func TestLineFrames(t *testing.T) {
	t.Parallel()
	snapshot := func(label, date string, relative bool) note.Frame {
		return note.Frame{Type: note.SnapshotFrame, Key: "snap:" + label, Label: label, Date: date, Relative: relative}
	}
	frames, err := lineFrames([]note.Frame{
		snapshot("d30", "2026-10-20T00:00:00Z", true), snapshot("day", "2026-11-12T12:00:00Z", true),
		snapshot("quarter", "2026-11-20T12:00:00Z", false), snapshot("prev", "2026-11-26T22:00:00Z", true),
		snapshot("head", "2026-11-27T12:00:00Z", false),
	})
	var labels []string
	for _, f := range frames {
		labels = append(labels, f.Label)
	}
	if want := []string{"day", "prev", "head"}; err != nil || !slices.Equal(labels, want) {
		t.Errorf("got %v, %v, want %v", labels, err, want)
	}
}

func TestTexts(t *testing.T) {
	t.Parallel()
	names := []string{"a", "b", "c", "d", "e"}
	for got, want := range map[string]string{
		listing(names[:1], 3): "a", listing(names[:3], 3): "a, b and c", listing(names, 3): "a, b, c and 2 more",
		count(1092, "commit"): "1,092 commits", count(1, "commit"): "1 commit", count(0.5, "issue"): "0.5 issues",
		span(34 * time.Hour): "1.4 days", span(30 * day): "30 days", span(24 * time.Hour): "1 day",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
