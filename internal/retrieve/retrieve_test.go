package retrieve

import (
	"context"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/scope"
	"github.com/Project-Checky/Checky/internal/view/viewtest"
)

// TestTheRecordedSearches compares with testdata/vectors/retrieve.json: what the first version of Checky found on both
// example boards.
func TestTheRecordedSearches(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile(filepath.Join("..", "..", "testdata", "vectors", "retrieve.json"))
	if err != nil {
		t.Fatal(err)
	}
	var examples map[string][]struct {
		Text  string   `json:"text"`
		Scope string   `json:"scope"`
		AsOf  string   `json:"as_of"`
		Limit int      `json:"limit"`
		IDs   []string `json:"ids"`
	}
	if err := json.Unmarshal(text, &examples); err != nil {
		t.Fatal(err)
	}
	for example, cases := range examples {
		t.Run(example, func(t *testing.T) {
			t.Parallel()
			b := viewtest.Recorded(t, example)
			for _, c := range cases {
				found := lookFor(t, b, Query{Text: c.Text, Scope: scope.Parse(c.Scope), AsOf: c.AsOf, Limit: c.Limit})
				if diff := cmp.Diff(c.IDs, ids(found), cmpopts.EquateEmpty()); diff != "" {
					t.Errorf("%q in %q at %q, limit %d: %s", c.Text, c.Scope, c.AsOf, c.Limit, diff)
				}
			}
		})
	}
}

func lookFor(t *testing.T, b Board, q Query) []*note.Note {
	t.Helper()
	if q.Limit == 0 {
		q.Limit = 40
	}
	found, err := Find(t.Context(), b, q)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func ids(notes []*note.Note) []string {
	out := make([]string, len(notes))
	for i, n := range notes {
		out[i] = n.ID
	}
	return out
}

func kinds(notes []*note.Note) []string {
	out := make([]string, len(notes))
	for i, n := range notes {
		out[i] = n.Kind
	}
	return out
}

func about(n *note.Note, typ, ref string) bool {
	return slices.Contains(n.Subjects, note.About(typ, ref))
}

func stage(t *testing.T, questions ...viewtest.Question) *board.Board {
	t.Helper()
	s := viewtest.NewStage(t)
	s.Run(t, viewtest.Stubs{Questions: questions})
	return s.Board
}

func TestAModuleNameComesFirst(t *testing.T) {
	t.Parallel()
	found := lookFor(t, stage(t), Query{Text: "What is wrong in Billing?"})
	exact := slices.DeleteFunc(slices.Clone(found), func(n *note.Note) bool { return !about(n, "module", "billing") })
	if len(exact) != 8 || !slices.Equal(ids(found[:8]), ids(exact)) { // per snapshot: two metrics, the cycle and its rank
		t.Fatalf("%d notes about billing, found %v", len(exact), kinds(found))
	}
	var dates []string
	for _, n := range exact {
		dates = append(dates, n.ValidFrom)
	}
	h, z := viewtest.Head, viewtest.T0
	if diff := cmp.Diff([]string{h, z, h, h, h, z, z, z}, dates); diff != "" {
		t.Error(diff)
	}
	if exact[0].Kind != "finding.ranked" || exact[1].Kind != "finding.ranked" {
		t.Errorf("starts with %v", kinds(exact))
	}
	rest := found[8:] // reached over relations, level 2 before level 0
	if len(rest) == 0 || !slices.IsSortedFunc(rest, func(a, b *note.Note) int { return b.Level - a.Level }) {
		t.Errorf("the rest is %v", kinds(rest))
	}
}

func TestFullTextIgnoresStopWords(t *testing.T) {
	t.Parallel()
	b := stage(t)
	found := lookFor(t, b, Query{Text: "Which code is complex?", Limit: 2})
	if len(found) != 2 || found[0].ValidFrom != viewtest.Head || found[1].ValidFrom != viewtest.T0 {
		t.Fatalf("found %v", found)
	}
	for _, n := range found {
		if n.Summary != "OrderService.java is complex and changes often." {
			t.Errorf("found %q", n.Summary)
		}
	}
	for _, text := range []string{"is the of what", "zzz"} {
		if found := lookFor(t, b, Query{Text: text}); len(found) != 0 {
			t.Errorf("%q finds %v", text, kinds(found))
		}
	}
}

func TestGraphStep(t *testing.T) {
	t.Parallel()
	b := stage(t)
	found := lookFor(t, b, Query{Text: "Hotspot", AsOf: "2025-06-01"})
	if len(found) == 0 || found[0].Kind != "finding.ranked" { // the only summary with the word
		t.Fatalf("found %v", kinds(found))
	}
	// one step down along derived_from lies the candidate, two steps down what it was derived from
	want := []string{"finding.candidate", "metric.value", "metric.value", "metric.value", "metric.value"}
	if diff := cmp.Diff(want, slices.Sorted(slices.Values(kinds(found[1:])))); diff != "" {
		t.Error(diff)
	}
	// the steps are no order of their own: these are all states of one snapshot, so the id decides
	if !slices.IsSorted(ids(found[1:])) {
		t.Errorf("not sorted: %v", ids(found[1:]))
	}
	for _, n := range found {
		if n.ValidFrom != viewtest.T0 {
			t.Errorf("%s is from %s", n.ID, n.ValidFrom)
		}
	}
	side := lookFor(t, b, Query{Text: "cycle", Scope: scope.Parse("module:billing")})
	for _, name := range []string{"finding.ranked", "finding.candidate", "code.span"} {
		if !slices.Contains(kinds(side), name) {
			t.Errorf("no %s in %v", name, kinds(side))
		}
	}
	if side[0].Level != 2 || side[len(side)-1].Level != 0 {
		t.Errorf("levels %d to %d", side[0].Level, side[len(side)-1].Level)
	}
}

func TestADecisionByItsIDAndAFileByItsPath(t *testing.T) {
	t.Parallel()
	b := stage(t)
	if got := kinds(lookFor(t, b, Query{Text: "Tell me about the decision ADR-0001"})); !slices.Equal(got, []string{"adr"}) {
		t.Errorf("found %v", got)
	}
	found := lookFor(t, b, Query{Text: "What about " + viewtest.OrderService + "?", Limit: 4})
	if len(found) != 4 {
		t.Errorf("found %d notes", len(found))
	}
	for _, n := range found {
		if !about(n, "file", viewtest.OrderService) {
			t.Errorf("found %q", n.Summary)
		}
	}
}

func TestScopeCutoffAndWhatIsLeftOut(t *testing.T) {
	t.Parallel()
	b := stage(t, viewtest.Ask("What about the cycle in billing?", "2026-11-01T00:00:00Z", "cto"))
	found := lookFor(t, b, Query{Text: "cycle", Scope: scope.Parse("module:orders")})
	first := slices.IndexFunc(found, func(n *note.Note) bool { return !about(n, "module", "orders") })
	if first != 12 || slices.ContainsFunc(found[first:], func(n *note.Note) bool { return about(n, "module", "orders") }) {
		t.Errorf("%d notes about orders come first", first)
	}
	everything := lookFor(t, b, Query{Text: "cto engineer cycle billing"})
	if len(everything) == 0 || slices.ContainsFunc(everything, func(n *note.Note) bool { return Excluded(n.Kind) }) {
		t.Errorf("found %v", kinds(everything))
	}
	if found := lookFor(t, b, Query{Text: "billing", AsOf: "2024-01-01"}); len(found) != 0 { // nothing was valid yet
		t.Errorf("found %v", kinds(found))
	}
}

func TestTheOrderIsStable(t *testing.T) {
	t.Parallel()
	one, other := stage(t), stage(t)
	for _, text := range []string{"What is wrong in billing?", "Which code is complex?", "cycle"} {
		first := ids(lookFor(t, one, Query{Text: text}))
		if !slices.Equal(first, ids(lookFor(t, one, Query{Text: text}))) || !slices.Equal(first, ids(lookFor(t, other, Query{Text: text}))) {
			t.Errorf("%q has another order", text)
		}
		if len(slices.Compact(slices.Sorted(slices.Values(first)))) != len(first) {
			t.Errorf("%q finds a note twice", text)
		}
	}
	five := ids(lookFor(t, one, Query{Text: "billing", Limit: 5}))
	if diff := cmp.Diff(ids(lookFor(t, one, Query{Text: "billing"}))[:5], five); diff != "" {
		t.Error(diff)
	}
}

func TestANamedModuleKeepsItsTopFindingsWhenDirectHitsFillTheLimit(t *testing.T) {
	t.Parallel()
	b := stage(t)
	for _, limit := range []string{"", "module:orders"} {
		found := lookFor(t, b, Query{Text: "What does the orders module depend on?", Scope: scope.Parse(limit), Limit: 2})
		if len(found) != 2 {
			t.Fatalf("found %v", kinds(found))
		}
		for i, n := range found {
			ranked, err := note.PayloadOf[kind.FindingRanked](n)
			if err != nil {
				t.Fatal(err)
			}
			if n.Kind != "finding.ranked" || n.ValidFrom != viewtest.Head || ranked.Rank != i+1 || !about(n, "module", "orders") {
				t.Errorf("place %d with scope %q: %s of %s, rank %d", i, limit, n.Kind, n.ValidFrom, ranked.Rank)
			}
		}
	}
}

func TestACutoffIncludesNotesFromLaterThatDay(t *testing.T) {
	t.Parallel()
	b := stage(t)
	from := func(asOf string) []string {
		var dates []string
		for _, n := range lookFor(t, b, Query{Text: "billing", AsOf: asOf}) {
			dates = append(dates, n.ValidFrom)
		}
		return dates
	}
	if day := from("2026-10-05"); !slices.Contains(day, viewtest.Head) {
		t.Errorf("the day finds notes from %v", day)
	}
	morning := from("2026-10-05T09:00:00Z")
	if !slices.Contains(morning, viewtest.T0) || slices.Max(morning) >= viewtest.Head {
		t.Errorf("the morning finds notes from %v", morning)
	}
}

// TestCommentTextAndToneAreNeverFound is the rule of docs/adr/0315.
func TestCommentTextAndToneAreNeverFound(t *testing.T) {
	t.Parallel()
	const sentinel = "zanzibar-quokka-77" // stands in one comment of the example
	private := []string{"comment.tone", "github.comment", "github.discussion"}
	b := viewtest.Recorded(t, "shop")
	questions := []string{
		"What is the tone of the sampled comments on pull request 10?", "comment", sentinel,
		"Which review text asks to read the current order state?",
	}
	leaked := func(excluded func(string) bool) (found []string, text bool) {
		for _, q := range questions {
			notes, err := find(t.Context(), b, Query{Text: q, Limit: 40}, excluded)
			if err != nil {
				t.Fatal(err)
			}
			for _, n := range notes {
				if slices.Contains(private, n.Kind) {
					found = append(found, n.Kind)
				}
				text = text || strings.Contains(string(n.Payload), sentinel)
			}
		}
		slices.Sort(found)
		return slices.Compact(found), text
	}
	if found, text := leaked(Excluded); len(found) > 0 || text {
		t.Errorf("found %v, the text of the comment: %v", found, text)
	}
	// the guard is what keeps them out: without it the same questions reach the comment and its text
	if found, text := leaked(func(kind string) bool { return Excluded(kind) && !slices.Contains(private, kind) }); !slices.Equal(found, private) || !text {
		t.Errorf("without the guard found %v, the text of the comment: %v", found, text)
	}
}

// spy notes the kinds a search asks for.
type spy struct {
	Board

	asked [][]string
}

func (s *spy) Search(ctx context.Context, text string, limit int, kinds ...string) ([]*note.Note, error) {
	s.asked = append(s.asked, kinds)
	return s.Board.Search(ctx, text, limit, kinds...)
}

// TestTheFullTextSearchLeavesOutTheExcludedKindsItself holds because, filtered afterwards, thousands of discussion
// summaries of a large repository would take every slot.
func TestTheFullTextSearchLeavesOutTheExcludedKindsItself(t *testing.T) {
	t.Parallel()
	b := &spy{Board: stage(t)}
	if found := lookFor(t, b, Query{Text: "Which code is complex?", Limit: 2}); len(found) == 0 {
		t.Error("found nothing")
	}
	if len(b.asked) == 0 {
		t.Fatal("no full-text search")
	}
	for _, kinds := range b.asked {
		if slices.ContainsFunc(kinds, Excluded) || !slices.Contains(kinds, "finding.ranked") || !slices.Contains(kinds, "team.harmony") {
			t.Errorf("asked for %v", kinds)
		}
	}
}

func TestNoStepLeadsFromTheTeamToTheReviewsOfSinglePullRequests(t *testing.T) {
	t.Parallel()
	b := viewtest.Recorded(t, "shop")
	harmony, err := b.Notes(t.Context(), board.Query{Kind: "team.harmony"})
	if err != nil || len(harmony) != 1 {
		t.Fatalf("%d notes about the team, %v", len(harmony), err)
	}
	s := search{board: b, excluded: Excluded, found: map[string]hit{}}
	near, err := s.neighbours(t.Context(), harmony[0])
	if err != nil {
		t.Fatal(err)
	}
	notes, err := b.GetMany(t.Context(), near)
	if err != nil {
		t.Fatal(err)
	}
	sources, err := b.Outgoing(t.Context(), harmony[0].ID, board.RelationQuery{Type: note.DerivedFrom})
	if err != nil || len(sources) == 0 {
		t.Fatalf("%d sources, %v", len(sources), err)
	}
	for _, n := range notes {
		if n.Kind == "change.review" || n.Kind == "github.review" {
			t.Errorf("a step leads to %s", n.Summary)
		}
	}
	if found := lookFor(t, b, Query{Text: "team harmony"}); !slices.Contains(ids(found), harmony[0].ID) {
		t.Errorf("found %v", kinds(found))
	}
}
