package findings

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"testing"

	gocmp "github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
	"github.com/Project-Checky/Checky/internal/thinkers/scenetest"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/depgraph"
)

const moduleCycle = "cycle.module:billing|orders"

// rankScene ranks the recorded findings of the example. edit changes the scene before the round.
func rankScene(t *testing.T, edit func(*scenetest.Scene)) *scenetest.Scene {
	t.Helper()
	s := scenetest.New(t)
	s.Repo.QuarterlySince = ""
	s.GiveRecorded(t, "finding.candidate", "metric.value", "code.dependency_graph")
	if edit != nil {
		edit(s)
	}
	s.Run(t, rankScore{})
	return s
}

// ranking returns the ranked findings of a snapshot in their order.
func ranking(t *testing.T, s *scenetest.Scene, label string) []thinker.Note[kind.FindingRanked] {
	t.Helper()
	notes := s.Notes[kind.FindingRanked](t, label, "finding.ranked")
	slices.SortFunc(notes, func(a, b thinker.Note[kind.FindingRanked]) int { return cmp.Compare(a.Payload.Rank, b.Payload.Rank) })
	return notes
}

func byKey(notes []thinker.Note[kind.FindingRanked]) map[string]kind.FindingRanked {
	ranked := make(map[string]kind.FindingRanked)
	for _, n := range notes {
		ranked[n.Payload.FindingKey] = n.Payload
	}
	return ranked
}

func TestRankScoreOnTheExample(t *testing.T) {
	t.Parallel()
	s := rankScene(t, nil)
	settings := s.Repo.Ranking
	head := ranking(t, s, "head")
	ranked := byKey(head)

	t.Run("one ranked note per candidate", func(t *testing.T) {
		for _, label := range []string{"t0", "head"} {
			candidates := s.Findings(t, label, "")
			notes := ranking(t, s, label)
			if len(notes) != len(candidates) || len(notes) == 0 {
				t.Errorf("%s: %d ranked notes for %d candidates", label, len(notes), len(candidates))
			}
			for i, n := range notes {
				p, candidate := n.Payload, candidates[n.Payload.FindingKey]
				if p.Rank != i+1 || p.Finding != candidate.ID || p.Title != candidate.Payload.Title || p.Detector != candidate.Payload.Detector || n.Level != 2 {
					t.Errorf("%s: got %+v for %s", label, p, candidate.ID)
				}
				if !slices.Equal(n.Subjects, candidate.Subjects) || !strings.HasPrefix(n.Summary, fmt.Sprintf("Rank %d at %s: %s", p.Rank, label, p.Title)) {
					t.Errorf("%s: got %q about %v", label, n.Summary, n.Subjects)
				}
				if from := s.Related(t, n.ID, note.DerivedFrom); len(from) != 1 || from[0].ID != candidate.ID {
					t.Errorf("%s: %s is derived from %v", label, n.ID, from)
				}
			}
		}
	})

	t.Run("score and order follow the configuration", func(t *testing.T) {
		ties := 0
		for i, n := range head {
			p, f := n.Payload, n.Payload.Factors
			severity, known := settings.Severity[p.Detector]
			if !known {
				severity = settings.DefaultSeverity
			}
			if f.Severity != severity || min(f.Reach, f.Activity) < settings.MinFactor || max(f.Reach, f.Activity) > 1 {
				t.Errorf("%s has the factors %+v", p.FindingKey, f)
			}
			if want := textutil.Round(f.Severity*f.Reach*f.Activity*f.Confidence, 6); p.AnalysisStatus == kind.Analysed && p.Score != want {
				t.Errorf("%s has the score %v, want %v", p.FindingKey, p.Score, want)
			}
			if i == 0 {
				continue
			}
			before := head[i-1].Payload
			if before.Score < p.Score || (before.Score == p.Score && before.Factors.Severity < f.Severity) {
				t.Errorf("%s stands above %s", before.FindingKey, p.FindingKey)
			}
			if before.Score == p.Score && before.Factors == f { // the finding key decides
				ties++
				if before.FindingKey >= p.FindingKey {
					t.Errorf("%s stands above %s", before.FindingKey, p.FindingKey)
				}
			}
		}
		if ties == 0 {
			t.Error("no two findings are equal, so nothing tests the tie")
		}
		// the module cycle leads among the findings below severity 1
		first := slices.IndexFunc(head, func(n thinker.Note[kind.FindingRanked]) bool { return n.Payload.Detector != kind.DetectorRuleViolation })
		if p := head[first].Payload; p.FindingKey != moduleCycle || p.Factors.Severity != 0.9 {
			t.Errorf("%s leads", p.FindingKey)
		}
	})

	t.Run("reach and activity come from the tables the finding is about", func(t *testing.T) {
		if p := ranked[moduleCycle]; p.Basis != (kind.RankBasis{Reach: "module.fan_in", Activity: "module.churn_12m"}) || len(p.Missing) != 0 {
			t.Errorf("got %+v", p)
		}
		hotspot := ranked["hotspot:"+orderService]
		if hotspot.Basis != (kind.RankBasis{Reach: "file.reach", Activity: "file.churn_12m"}) || hotspot.Factors.Activity != 0.8889 {
			t.Errorf("got %+v", hotspot) // the percentile of its five commits
		}
		// nothing depends on the export: its reach is the floor and not zero
		if got := ranked["hidden_coupling:"+stockAudit+"|"+orderExport].Factors.Reach; got != settings.MinFactor {
			t.Errorf("got the reach %v", got)
		}
	})

	t.Run("confidence is the share of edges found through an import", func(t *testing.T) {
		n := s.Notes[kind.DependencyGraph](t, "head", "code.dependency_graph")[0]
		view := depgraph.New(n, thinkertest.Attachment[kind.FileGraph](t, s.Board, n.Note))
		edges, heuristic := 0, 0
		for pair, between := range view.Between() {
			if pair.Src == "orders" || pair.Dst == "orders" {
				edges += len(between)
				heuristic += depgraph.Heuristics(between)
			}
		}
		if heuristic == 0 || heuristic == edges { // the wildcard import of inventory is a heuristic edge
			t.Fatalf("%d of %d edges are heuristic", heuristic, edges)
		}
		if got, want := ranked["hub:orders"].Factors.Confidence, textutil.Round(1-float64(heuristic)/float64(edges), 4); got != want {
			t.Errorf("got %v, want %v", got, want)
		}
		if ranked[moduleCycle].Factors.Confidence != 1 || ranked["hotspot:"+orderService].Factors.Confidence != 1 { // the hotspot has no edges
			t.Error("a finding without a heuristic edge is not certain")
		}
	})

	t.Run("a rule violation reads modules and the violating imports only", func(t *testing.T) {
		candidates := s.Findings(t, "head", kind.DetectorRuleViolation)
		if len(candidates) == 0 {
			t.Error("the example has no violation")
		}
		for key, candidate := range candidates {
			m := scenetest.Decode[kind.RuleViolationMeasures](t, candidate.Payload.Measures)
			want := textutil.Round(1-float64(m.HeuristicFileEdges)/float64(m.FileEdges), 4)
			if p := ranked[key]; p.Basis != (kind.RankBasis{Reach: "module.fan_in", Activity: "module.churn_12m"}) || p.Factors.Confidence != want {
				t.Errorf("got %+v", p)
			}
		}
	})

	t.Run("no finding is new without a comparison", func(t *testing.T) {
		for key, p := range ranked {
			if p.NewSince != "" {
				t.Errorf("%s is new since %s", key, p.NewSince)
			}
		}
	})

	t.Run("a second round on another board gives the same order", func(t *testing.T) {
		if again := ranking(t, rankScene(t, nil), "head"); !slices.Equal(thinker.IDs(again), thinker.IDs(head)) {
			t.Error("the ranked notes differ")
		}
	})

	t.Run("a changed severity changes the order and no candidate", func(t *testing.T) {
		if head[0].Payload.FindingKey == "" || ranked[moduleCycle].Rank > 5 {
			t.Fatalf("the cycle has rank %d", ranked[moduleCycle].Rank)
		}
		other := rankScene(t, func(s *scenetest.Scene) {
			s.Repo.Ranking.Severity["cycle.module"], s.Repo.Ranking.Severity["duplicates"] = 0.1, 1
		})
		changed := byKey(ranking(t, other, "head"))
		if !slices.Equal(keys(changed), keys(ranked)) {
			t.Error("other findings are ranked")
		}
		if changed[moduleCycle].Rank <= 5 {
			t.Errorf("the cycle still has rank %d", changed[moduleCycle].Rank)
		}
		for key, p := range changed {
			if p.Detector == kind.DetectorDuplicates && p.Rank >= ranked[key].Rank {
				t.Errorf("%s went from rank %d to %d", key, ranked[key].Rank, p.Rank)
			}
		}
	})

	t.Run("new_since marks what the earlier snapshot did not have", func(t *testing.T) {
		compared := rankScene(t, func(s *scenetest.Scene) { s.Give("t0..head", newUsage()) })
		marked := 0
		for _, n := range ranking(t, compared, "head") {
			if n.Payload.NewSince != "" {
				marked++
			}
			// the mark does not change score or order
			if before := ranked[n.Payload.FindingKey]; before.Rank != n.Payload.Rank || before.Score != n.Payload.Score {
				t.Errorf("%s changed its place", n.Payload.FindingKey)
			}
		}
		now := byKey(ranking(t, compared, "head"))
		if now[moduleCycle].NewSince != "t0" || now["hotspot:"+orderService].NewSince != "" || marked < 3 { // the hotspot was one at t0 already
			t.Errorf("%d findings are new, the cycle since %q", marked, now[moduleCycle].NewSince)
		}
		for _, n := range ranking(t, compared, "t0") {
			if n.Payload.NewSince != "" {
				t.Errorf("%s is new at t0", n.Payload.FindingKey)
			}
		}
	})
}

// newUsage is a drift item of the pair t0..head with one code location at head. The commits are those of the example.
func newUsage() note.Draft {
	return note.Draft{
		Kind: "drift.item", Summary: "New usage: billing uses orders.", Subjects: []note.Subject{note.About("module", "billing"), note.About("module", "orders")},
		Payload: kind.DriftItem{
			Type: kind.DriftNewUsage, Title: "New usage: billing uses orders", FromCommit: "66c379dd8cee43da43519a650ad967427b35775d",
			ToCommit: "8869e164f7ae5559330e01908b4bbf61eefc5d13", Direction: kind.Neutral, Magnitude: 0.9, Modules: []string{"billing", "orders"},
			Measures:  kind.DriftMeasures{Src: "billing", Dst: "orders", WeightAfter: new(2)},
			Locations: []kind.Location{{Path: invoiceService, Start: 4, End: 4, Role: "new import"}},
		},
	}
}

func candidateNote(detector, key, status string, about ...note.Subject) note.Draft {
	return note.Draft{
		Kind: "finding.candidate", Summary: "Candidate " + key + ".", Subjects: about, FindingKey: detector + ":" + key,
		Payload: kind.FindingCandidate{Detector: detector, Category: kind.CategoryArchitecture, Title: key, AnalysisStatus: status, Commit: "of a test"},
	}
}

func TestAFindingThatWasNotAnalysedComesLastWithScoreZero(t *testing.T) {
	t.Parallel()
	s := rankScene(t, func(s *scenetest.Scene) {
		s.Give("head", candidateNote("scanner", "no result", kind.NotAnalysed, note.About("repo", "shop")))
	})
	head := ranking(t, s, "head")
	last := head[len(head)-1].Payload
	missing := s.Repo.Ranking.MissingValue
	if last.AnalysisStatus != kind.NotAnalysed || last.Score != 0 {
		t.Errorf("got %+v", last)
	}
	// it is about the repository, so reach and activity cannot be computed: the default, with a hint
	if !slices.Equal(last.Missing, []string{"activity", "reach"}) || last.Factors.Reach != missing || last.Factors.Activity != missing || last.Basis != (kind.RankBasis{}) {
		t.Errorf("got %+v", last)
	}
	if want := "(score 0.000, activity and reach not known)."; !strings.HasSuffix(head[len(head)-1].Summary, want) {
		t.Errorf("got %q", head[len(head)-1].Summary)
	}
}

// The configuration overrides the plugin, and the plugin overrides the default.
func TestAPluginSuggestsASeverity(t *testing.T) {
	t.Parallel()
	s := &scorer{ranking: config.Ranking{Severity: map[string]float64{"acme.set": 0.9}, DefaultSeverity: 0.3}}
	suggested, zero := 0.6, 0.0
	for _, c := range []struct {
		detector string
		severity *float64
		want     float64
	}{{"acme.set", &suggested, 0.9}, {"acme.other", &suggested, 0.6}, {"acme.other", &zero, 0}, {"acme.other", nil, 0.3}} {
		got, err := s.score(thinker.Note[kind.FindingCandidate]{
			Note: &note.Note{ID: "n", Subjects: []note.Subject{note.About("module", "a")}}, Payload: kind.FindingCandidate{Detector: c.detector, Severity: c.severity, AnalysisStatus: kind.Analysed},
		})
		if err != nil || got.factors.Severity != c.want {
			t.Errorf("%s: got %v, %v, want %v", c.detector, got.factors.Severity, err, c.want)
		}
	}
}

func TestACycleRanksEveryMemberAlsoWhenTheFileListIsCut(t *testing.T) {
	t.Parallel()
	files, activity := make(map[string]string), make(map[string]float64)
	var paths []string
	var edges []fileEdge
	for i := range 40 {
		path := fmt.Sprintf("a/F%02d.java", i)
		paths = append(paths, path)
		files[path], activity[path] = "a", 0
		edges = append(edges, fileEdge{path, fmt.Sprintf("a/F%02d.java", (i+1)%40), 1, false})
	}
	last := paths[len(paths)-1]
	activity[last] = 1
	s := scenetest.New(t)
	s.Repo.QuarterlySince = ""
	s.Give("head", graphNotes(files, edges)...)
	s.Give("head", tableNote("file.churn_12m", activity))
	s.Run(t, detectorStructure{}, rankScore{})
	candidates := s.Findings(t, "head", kind.DetectorFileCycle)
	for key, candidate := range candidates {
		p := candidate.Payload
		if !slices.Equal(p.Members, paths) || len(p.Files) != 30 || len(p.Locations) > 5 || slices.Contains(p.Files, last) {
			t.Errorf("got %+v", p)
		}
		if got := byKey(ranking(t, s, "head"))[key].Factors.Activity; got != 1 {
			t.Errorf("got the activity %v", got)
		}
	}
	if len(candidates) != 1 {
		t.Errorf("got %v", keys(candidates))
	}
}

func TestARuleViolationGetsModuleReachAndActivity(t *testing.T) {
	t.Parallel()
	about := []note.Subject{note.About("rule", "no-b-to-c"), note.About("module", "b"), note.About("module", "c")}
	s := scenetest.New(t)
	s.Repo.QuarterlySince = ""
	s.Give("head", graphNotes(map[string]string{"a/A.java": "a", "b/B.java": "b", "c/C.java": "c"}, []fileEdge{{"b/B.java", "c/C.java", 1, false}})...)
	for i, module := range []string{"a", "b", "c"} {
		s.Give("head", note.Draft{
			Kind: "metric.value", Summary: "Activity of " + module + ".", Subjects: []note.Subject{note.About("module", module)},
			Payload: kind.MetricValue{Metric: "module.churn_12m", Scope: "module", Value: new(float64(i))},
		})
	}
	s.Give("head", candidateNote(kind.DetectorRuleViolation, "r|b|c", kind.Analysed, about...))
	s.Run(t, rankScore{})
	n := ranking(t, s, "head")[0]
	if !slices.Equal(n.Subjects, about) || n.Payload.Score != 1 || len(n.Payload.Missing) != 0 ||
		n.Payload.Basis != (kind.RankBasis{Reach: "module.fan_in", Activity: "module.churn_12m"}) {
		t.Errorf("got %+v", n.Payload)
	}
}

func TestNewSinceNeedsAnEarlierWriterAndACountBelowTheCap(t *testing.T) {
	t.Parallel()
	repo := note.About("repo", "shop")
	s := scenetest.New(t)
	s.Repo.QuarterlySince = ""
	s.Repo.Limits.MaxCandidatesPerDetector = 2
	s.Give("head", tableNote("file.reach", map[string]float64{"a": 1}))
	s.Give("t0..head", newUsage())
	s.GiveAs("t.candidate", "t0",
		candidateNote("rule_violation", "older-a", kind.Analysed, note.About("rule", "a")),
		candidateNote("rule_violation", "older-b", kind.Analysed, note.About("rule", "b")),
		candidateNote("missing", "unknown", kind.NotAnalysed, repo))
	s.GiveAs("t.candidate", "head",
		candidateNote("rule_violation", "later-c", kind.Analysed, note.About("rule", "c")),
		candidateNote("new-type", "reported", kind.Analysed, repo),
		candidateNote("missing", "reported", kind.Analysed, repo))
	s.GiveAs("t.headonly", "head", candidateNote("scanner", "reported", kind.Analysed, repo))

	for _, tt := range []struct {
		limit int
		want  map[string]string
	}{
		{2, map[string]string{"rule_violation:later-c": "", "scanner:reported": "", "missing:reported": "", "new-type:reported": "t0"}},
		{3, map[string]string{"rule_violation:later-c": "t0", "scanner:reported": "", "missing:reported": "", "new-type:reported": "t0"}},
	} {
		s.Repo.Limits.MaxCandidatesPerDetector = tt.limit
		s.Run(t, rankScore{})
		got := make(map[string]string)
		for key, p := range byKey(ranking(t, s, "head")) {
			got[key] = p.NewSince
		}
		if diff := gocmp.Diff(tt.want, got); diff != "" {
			t.Errorf("with a cap of %d (- want, + got):\n%s", tt.limit, diff)
		}
	}
}

func TestALowerRankDoesNotReplaceTheUnchangedNotes(t *testing.T) {
	t.Parallel()
	billing := note.About("module", "billing")
	s := scenetest.New(t)
	s.Repo.QuarterlySince = ""
	s.Give("head", tableNote("file.reach", map[string]float64{"a": 1}), candidateNote("cycle.module", "billing", kind.Analysed, billing))
	s.Run(t, rankScore{})
	first := ranking(t, s, "head")
	s.Give("head", candidateNote("duplicates", "billing", kind.Analysed, billing))
	s.Run(t, rankScore{})
	after := ranking(t, s, "head")
	if len(first) != 1 || len(after) != 2 || after[0].ID != first[0].ID {
		t.Errorf("got %v after %v", thinker.IDs(after), thinker.IDs(first))
	}
}

func TestATieBreakThatNamesNothingIsAnError(t *testing.T) {
	t.Parallel()
	if _, err := scoreOrder([]string{"severity", "colour"}); err == nil || !strings.Contains(err.Error(), "colour") {
		t.Errorf("got %v", err)
	}
}
