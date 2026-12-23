package changes

import (
	"slices"
	"testing"
	"time"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/internal/vectors"
)

func at(t *testing.T, text string) time.Time {
	t.Helper()
	parsed, err := isotime.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func TestMonths(t *testing.T) {
	t.Parallel()
	want := vectors.Read[struct {
		Before []struct {
			Time   string
			Months int
			Want   string
		}
		Between []struct {
			First, Last string
			Want        []string
		}
	}](t, "months")
	for _, tt := range want.Before {
		if got := isotime.Format(MonthsBefore(at(t, tt.Time), tt.Months)); got != tt.Want {
			t.Errorf("%d months before %s: got %s, want %s", tt.Months, tt.Time, got, tt.Want)
		}
	}
	for _, tt := range want.Between {
		if got := Months(at(t, tt.First), at(t, tt.Last)); !slices.Equal(got, tt.Want) {
			t.Errorf("%s to %s: got %v, want %v", tt.First, tt.Last, got, tt.Want)
		}
	}
}

func TestWindow(t *testing.T) {
	t.Parallel()
	w := Window{at(t, "2026-01-01"), at(t, "2026-01-03")}
	times := []time.Time{w.Start, w.Start.Add(time.Second), w.End, w.End.Add(time.Second)}
	if got := w.Count(times); got != 2 {
		t.Errorf("got %d times in the window, want 2: it leaves its start out and holds its end", got)
	}
	if w.Length() != 48*time.Hour {
		t.Errorf("got the length %s", w.Length())
	}
}
