package textutil_test

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/Project-Checky/Checky/internal/textutil"
)

type reference struct {
	Numbers []struct {
		X      float64
		Float  string
		Short6 string
		Round2 string
		Round4 string
		Fixed1 string
		Fixed0 string
		Round  *int
	}
	Sums []struct {
		In  []float64
		Sum string
	}
	Texts []struct {
		In         string
		Fields     []string
		Strip      string
		Lines      []string
		Head5      string
		Mid        string
		Short20    string
		Repr       string
		Capitalize string
	}
}

// The expected texts were written once by the first version of Checky. Stored notes and prompts read like them.
func readReference(t *testing.T) reference {
	t.Helper()
	data, err := os.ReadFile("testdata/reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var ref reference
	if err := json.Unmarshal(data, &ref); err != nil {
		t.Fatal(err)
	}
	return ref
}

func TestNumbersReadAsInTheReference(t *testing.T) {
	t.Parallel()
	for _, n := range readReference(t).Numbers {
		for what, pair := range map[string][2]string{
			"Float":    {textutil.Float(n.X), n.Float},
			"Short6":   {textutil.Short6(n.X), n.Short6},
			"Round 2":  {textutil.Float(textutil.Round(n.X, 2)), n.Round2},
			"Round 4":  {textutil.Float(textutil.Round(n.X, 4)), n.Round4},
			"Fixed 1":  {textutil.Fixed(n.X, 1), n.Fixed1},
			"Fixed 0":  {textutil.Fixed(n.X, 0), n.Fixed0},
			"RoundInt": {textutil.Number(float64(textutil.RoundInt(n.X))), wholeText(n.X, n.Round)},
		} {
			if pair[0] != pair[1] {
				t.Errorf("%s(%v) = %s, want %s", what, n.X, pair[0], pair[1])
			}
		}
	}
}

func wholeText(x float64, want *int) string {
	if want == nil {
		return textutil.Number(float64(textutil.RoundInt(x)))
	}
	return textutil.Number(float64(*want))
}

func TestSum(t *testing.T) {
	t.Parallel()
	for _, s := range readReference(t).Sums {
		if got := textutil.Float(textutil.Sum(s.In)); got != s.Sum {
			t.Errorf("Sum(%v) = %s, want %s", s.In, got, s.Sum)
		}
	}
}

func TestTextsReadAsInTheReference(t *testing.T) {
	t.Parallel()
	for _, r := range readReference(t).Texts {
		for what, pair := range map[string][2]string{
			"TrimSpace":  {textutil.TrimSpace(r.In), r.Strip},
			"Truncate":   {textutil.Truncate(r.In, 5), r.Head5},
			"Slice":      {textutil.Slice(r.In, 3, 9), r.Mid},
			"Short":      {textutil.Short(r.In, 20), r.Short20},
			"Quote":      {textutil.Quote(r.In), r.Repr},
			"Capitalize": {textutil.Capitalize(r.In), r.Capitalize},
		} {
			if pair[0] != pair[1] {
				t.Errorf("%s(%q) = %q, want %q", what, r.In, pair[0], pair[1])
			}
		}
		if got := textutil.Fields(r.In); !slices.Equal(got, r.Fields) {
			t.Errorf("Fields(%q) = %q, want %q", r.In, got, r.Fields)
		}
		if got := textutil.Lines(r.In); !slices.Equal(got, r.Lines) {
			t.Errorf("Lines(%q) = %q, want %q", r.In, got, r.Lines)
		}
	}
}

func TestWords(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ got, want string }{
		{textutil.Count(1, "commit"), "1 commit"},
		{textutil.Count(0, "commit"), "0 commits"},
		{textutil.CountOf(2, "module is", "modules are"), "2 modules are"},
		{textutil.Listing(nil), ""},
		{textutil.Listing([]string{"a"}), "a"},
		{textutil.Listing([]string{"a", "b"}), "a and b"},
		{textutil.Listing([]string{"a", "b", "c"}), "a, b and c"},
		{textutil.Number(3), "3"},
		{textutil.Number(0.5), "0.5"},
		{textutil.Thousands(1092), "1,092"},
		{textutil.Thousands(999), "999"},
		{textutil.Thousands(-1234567), "-1,234,567"},
		{textutil.ThousandsNumber(1092), "1,092"},
		{textutil.ThousandsNumber(1092.5), "1,092.5"},
		{textutil.ThousandsNumber(-0.5), "-0.5"},
		{textutil.ThousandsNumber(8.5), "8.5"},
		{textutil.Percent(0.285, 0), "28"},
		{textutil.Fold("Bug STRAßE"), "bug strasse"},
	} {
		if tt.got != tt.want {
			t.Errorf("got %q, want %q", tt.got, tt.want)
		}
	}
}
