package isotime_test

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/Project-Checky/Checky/internal/isotime"
)

// testdata/times.json holds pairs of a text and the time the first version of Checky read from it, or null.
func TestParseAgainstTheReference(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("testdata/times.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows [][2]*string
	if err := json.Unmarshal(data, &rows); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		got, err := isotime.Parse(*row[0])
		switch {
		case row[1] == nil && err == nil:
			t.Errorf("Parse(%q) = %s, want an error", *row[0], isotime.FormatExact(got))
		case row[1] != nil && err != nil:
			t.Errorf("Parse(%q): %v, want %s", *row[0], err, *row[1])
		case row[1] != nil && isotime.FormatExact(got) != *row[1]:
			t.Errorf("Parse(%q) = %s, want %s", *row[0], isotime.FormatExact(got), *row[1])
		}
	}
}

func TestFormats(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, time.November, 5, 1, 30, 2, 987_000, time.FixedZone("", 2*3600))
	for _, tt := range []struct{ name, got, want string }{
		{"Format", isotime.Format(at), "2026-11-04T23:30:02Z"},
		{"FormatExact", isotime.FormatExact(at), "2026-11-04T23:30:02.000987Z"},
		{"FormatExact without a fraction", isotime.FormatExact(at.Truncate(time.Second)), "2026-11-04T23:30:02Z"},
		{"FromUnix", isotime.FromUnix(0), "1970-01-01T00:00:00Z"},
		{"Day", isotime.Day(at), "2026-11-04"},
		{"DayName", isotime.DayName(at), "4 Nov 2026"},
		{"WeekdayName", isotime.WeekdayName(at), "Wednesday 4 Nov 2026"},
		{"Month", isotime.Month(at), "2026-11"},
		{"Quarter", isotime.Quarter(at), "2026-Q4"},
		{"QuarterStart", isotime.Format(isotime.QuarterStart(at)), "2026-10-01T00:00:00Z"},
		{"NextQuarter", isotime.Format(isotime.NextQuarter(at)), "2027-01-01T00:00:00Z"},
		{"DayStart", isotime.Format(isotime.DayStart(at)), "2026-11-04T00:00:00Z"},
	} {
		if tt.got != tt.want {
			t.Errorf("%s: got %s, want %s", tt.name, tt.got, tt.want)
		}
	}
}

func TestParseEnd(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"2026-11-28":           "2026-11-28T23:59:59.999999Z",
		"2026-11-28T10:00:00Z": "2026-11-28T10:00:00Z",
	} {
		got, err := isotime.ParseEnd(in)
		if err != nil || isotime.FormatExact(got) != want {
			t.Errorf("ParseEnd(%q) = %s, %v, want %s", in, isotime.FormatExact(got), err, want)
		}
	}
	if _, err := isotime.ParseEnd("yesterday!"); err == nil {
		t.Error("want an error")
	}
}
