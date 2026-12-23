package decisiontext

import (
	"maps"
	"slices"
	"testing"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/internal/vectors"
)

func TestTitles(t *testing.T) {
	t.Parallel()
	for _, tt := range vectors.Read[[]struct {
		Title    string
		Keywords []string
		Decision bool
	}](t, "titles") {
		if got := slices.Sorted(maps.Keys(Keywords(tt.Title))); !slices.Equal(got, tt.Keywords) {
			t.Errorf("keywords of %q: got %q, want %q", tt.Title, got, tt.Keywords)
		}
		if got := SoundsLikeDecision(tt.Title); got != tt.Decision {
			t.Errorf("%q sounds like a decision: got %v", tt.Title, got)
		}
	}
}

func TestTemplates(t *testing.T) {
	t.Parallel()
	want := vectors.Read[struct {
		Bodies []struct {
			Text  string
			Lines []string
		}
		Headings []struct {
			Line, Text string
			Level      int
		}
	}](t, "bodies")
	for _, tt := range want.Bodies {
		if got := WithoutTemplate(tt.Text); !slices.Equal(got, tt.Lines) {
			t.Errorf("%q: got %q, want %q", tt.Text, got, tt.Lines)
		}
	}
	for _, tt := range want.Headings {
		if level, text := Heading(tt.Line); level != tt.Level || text != tt.Text {
			t.Errorf("%q: got %d %q, want %d %q", tt.Line, level, text, tt.Level, tt.Text)
		}
	}
}

func TestPassedOn(t *testing.T) {
	t.Parallel()
	for sort, want := range map[string]bool{kind.SortArchitecture: true, kind.SortUnclear: true, kind.SortFeature: false, kind.SortNone: false, "": false} {
		if got := PassedOn(sort); got != want {
			t.Errorf("%q: got %v", sort, got)
		}
	}
}
