package findings

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/scenetest"
)

// spansOf returns the spans behind a finding or a drift item.
func spansOf(t *testing.T, s *scenetest.Scene, id string) []thinker.Note[kind.CodeSpan] {
	t.Helper()
	var spans []thinker.Note[kind.CodeSpan]
	for _, related := range s.Related(t, id, note.Evidence) {
		if related.Kind != "code.span" {
			continue
		}
		span, err := thinker.As[kind.CodeSpan](related.Note)
		if err != nil {
			t.Fatal(err)
		}
		spans = append(spans, span)
	}
	return spans
}

func TestEvidenceSpansOnTheExample(t *testing.T) {
	t.Parallel()
	s := scenetest.New(t)
	s.Repo.QuarterlySince = ""
	s.GiveRecorded(t, "finding.candidate", "repo.snapshot", "drift.item")
	s.Run(t, evidenceSpans{})
	git, err := gitrepo.Open(s.Repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := git.Close(); err != nil {
			t.Error(err)
		}
	})

	t.Run("the text of a span is the lines of the file at that commit", func(t *testing.T) {
		spans := s.Notes[kind.CodeSpan](t, "", "code.span")
		if len(spans) <= 30 {
			t.Errorf("got %d spans", len(spans))
		}
		for _, span := range spans {
			p := span.Payload
			text, err := git.FileText(t.Context(), p.Commit, p.Path)
			if err != nil {
				t.Fatal(err)
			}
			if want := strings.Join(strings.Split(text, "\n")[p.Start-1:p.End], "\n"); p.Text != want || strings.TrimSpace(want) == "" || p.Language != "java" {
				t.Errorf("%s: got the %s text %q, want %q", span.Summary, p.Language, p.Text, want)
			}
			url := "https://github.com/example/shop/blob/" + p.Commit + "/" + p.Path + "#L" + strconv.Itoa(p.Start) + "-L" + strconv.Itoa(p.End)
			if diff := cmp.Diff(&note.Locator{Commit: p.Commit, Path: p.Path, Start: p.Start, End: p.End, URL: &url}, span.Locator); diff != "" || p.URL != url {
				t.Errorf("%s: locator (- want, + got):\n%s", span.Summary, diff)
			}
			if span.Level != 0 || !slices.Equal(span.Subjects, []note.Subject{note.About("file", p.Path)}) || !strings.Contains(span.Summary, p.Path+" at ") {
				t.Errorf("got %q at level %d about %v", span.Summary, span.Level, span.Subjects)
			}
			if from := s.Targets(t, span.ID, note.DerivedFrom); !slices.Equal(from, []scenetest.Target{{Kind: "repo.snapshot"}}) {
				t.Errorf("%s is derived from %v", span.Summary, from)
			}
		}
	})

	t.Run("every location of every candidate has its span", func(t *testing.T) {
		for _, label := range []string{"t0", "head"} {
			for key, n := range s.Findings(t, label, "") {
				wanted, found := make(map[[2]string]int), make(map[[2]string]int)
				for _, place := range n.Payload.Locations {
					wanted[[2]string{place.Path, place.Role}] = place.Start
				}
				for _, span := range spansOf(t, s, n.ID) {
					found[[2]string{span.Payload.Path, span.Payload.Role}] = span.Payload.Start
					if span.Frame != s.Frame(t, label).Key {
						t.Errorf("%s has a span of %s", key, span.Frame)
					}
				}
				if len(found) != len(wanted) {
					t.Errorf("%s: got %v, want %v", key, found, wanted)
				}
			}
		}
	})

	t.Run("a long place is cut and says so", func(t *testing.T) {
		n := s.Findings(t, "head", "hotspot")["hotspot:"+invoiceReport]
		place, spans := n.Payload.Locations[0], spansOf(t, s, n.ID)
		if len(spans) != 1 || place.End-place.Start < 60 {
			t.Fatalf("got %d spans for %+v", len(spans), place)
		}
		p := spans[0].Payload
		if p.End != place.Start+59 || !p.Cut || p.FullEnd != place.End || len(strings.Split(p.Text, "\n")) != 60 || !strings.HasSuffix(p.URL, "-L"+strconv.Itoa(place.Start+59)) {
			t.Errorf("got %+v", p)
		}
	})

	t.Run("the same span for two findings is one note", func(t *testing.T) {
		hotspot := s.Findings(t, "head", "hotspot")["hotspot:"+orderService]
		island := s.Findings(t, "head", "knowledge_island")["knowledge_island:"+orderService]
		shared := spansOf(t, s, island.ID)
		if len(shared) != 1 || !slices.Contains(thinker.IDs(spansOf(t, s, hotspot.ID)), shared[0].ID) {
			t.Errorf("got %v", thinker.IDs(shared))
		}
	})
}

func TestALocationThatDoesNotExistIsDroppedCountedAndLogged(t *testing.T) {
	t.Parallel()
	s := scenetest.New(t)
	s.Repo.QuarterlySince = ""
	s.GiveRecorded(t, "repo.snapshot")
	s.Give("t0..head", newUsage())
	for _, label := range []string{"t0", "head"} {
		draft := candidateNote("hub", orderService, kind.Analysed, note.About("file", orderService))
		draft.Payload = kind.FindingCandidate{
			Detector: "hub", Category: kind.CategoryArchitecture, Title: "A finding of a test", AnalysisStatus: kind.Analysed,
			Locations: []kind.Location{
				{Path: orderService, Start: 1, End: 3, Role: "top of the file"},
				{Path: "server/Missing.java", Start: 1, End: 2, Role: "no such file"},
				{Path: orderService, Start: 5, End: 99999, Role: "behind the end"},
				{Path: orderService, Start: 0, End: 2, Role: "before the start"},
			},
		}
		s.Give(label, draft)
	}
	s.Run(t, evidenceSpans{})

	byRole := make(map[string]thinker.Note[kind.CodeSpan])
	for _, span := range s.Notes[kind.CodeSpan](t, "head", "code.span") {
		byRole[span.Payload.Role] = span
	}
	if got := keys(byRole); !slices.Equal(got, []string{"new import", "top of the file"}) {
		t.Fatalf("got the spans %v", got)
	}
	if !strings.HasPrefix(byRole["top of the file"].Payload.Text, "package com.example.shop.orders.service;") {
		t.Errorf("got the text %q", byRole["top of the file"].Payload.Text)
	}
	run := s.LastRun(t, "evidence.spans", "head")
	if run.Status != board.Done || len(run.Rejected) != 3 {
		t.Fatalf("got a run %s with %+v", run.Status, run.Rejected)
	}
	for i, want := range []string{"server/Missing.java:1-2", orderService + ":5-99999", orderService + ":0-2"} {
		if r := run.Rejected[i]; r.What != "location" || r.Kind != "code.span" || r.Summary != "finding.candidate hub:"+orderService+": "+want {
			t.Errorf("got %+v, want %s", r, want)
		}
	}
	if !s.Said("evidence.spans: head: 2 spans for 2 findings and drift items, 2 relations, 3 locations dropped") {
		t.Errorf("the log says %q", s.Lines)
	}

	// the drift item of the pair that ends at head points to its span, and t0 has none of it
	spans := spansOf(t, s, s.Notes[kind.DriftItem](t, "", "drift.item")[0].ID)
	if len(spans) != 1 || spans[0].ID != byRole["new import"].ID || spans[0].Payload.Text != "import com.example.shop.orders.service.OrderService;" {
		t.Errorf("got %+v", spans)
	}
	if early := s.Notes[kind.CodeSpan](t, "t0", "code.span"); len(early) != 1 || early[0].Payload.Role != "top of the file" {
		t.Errorf("got %+v at t0", early)
	}
}

func TestLanguageOf(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]string{
		"a/X.java": "java", "a/x.component.TS": "typescript", "build.gradle": "groovy", "Makefile": "", "a.java/Makefile": "", "a/x.zig": "",
	} {
		if got := languageOf(path); got != want {
			t.Errorf("%s: got %q, want %q", path, got, want)
		}
	}
}
