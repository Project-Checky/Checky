package round_test

import (
	"database/sql"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/round/roundtest"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// readsWhenIdle are the kinds whose notes the fingerprint of a thinker decodes in every round. For all others the ids of
// their input have to tell that nothing is new.
var readsWhenIdle = map[string][]string{
	"answer.agent":     {"question", "answer"},
	"briefing.persona": {"finding.ranked", "metric.value"},
	"classify.drift":   {"drift.item", "metric.value"},
	"cohort.ai":        {"finding.candidate"},
	"import.scan":      {"repo.snapshot"},
	"judge.finding":    {"finding.ranked"},
	"news.facts":       {"metric.value"},
	"rank.score":       {"drift.item", "finding.candidate"},
}

// A watcher plays an idle round every minute, and decoding the notes of a large repository in each step would be most of
// it.
func TestAnIdleRoundDecodesOnlyWhatFingerprintsNeed(t *testing.T) {
	t.Parallel()
	shop := roundtest.New(t)
	shop.Round(t)
	setup := shop.Setup.WithDefaults()
	thinkers, err := setup.Thinkers()
	if err != nil {
		t.Fatal(err)
	}
	var others []string
	for _, one := range thinkers {
		if _, reads := readsWhenIdle[one.Manifest.ID]; !reads {
			others = append(others, one.Manifest.ID)
		}
	}
	db, err := sql.Open("sqlite", shop.Board)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	execute := func(statement string) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	execute("CREATE TABLE whole AS SELECT id, subject FROM notes")
	b := openBoard(t, shop)
	play := func(kinds []string, only ...string) {
		t.Helper()
		// a subject that cannot be read ends every step that decodes the note
		execute("UPDATE notes SET subject='broken'")
		execute("UPDATE notes SET subject=(SELECT w.subject FROM whole w WHERE w.id=notes.id) WHERE kind IN ('" + strings.Join(kinds, "','") + "')")
		r, err := setup.Runner(t.Context(), runner.Options{Repo: shop.Repo, Board: b, Gateway: llm.Fake{}, Only: only})
		if err != nil {
			t.Fatal(err)
		}
		if report, err := r.Run(t.Context()); err != nil || len(report.Lines) != 0 {
			t.Errorf("only %q may be read: ran %+v, %v", kinds, report.Lines, err)
		}
	}
	play(nil, others...)
	for id, kinds := range readsWhenIdle {
		if !slices.ContainsFunc(thinkers, func(th thinker.Registered) bool { return th.Manifest.ID == id }) {
			t.Errorf("there is no thinker %s", id)
		}
		play(kinds, id)
	}
}
