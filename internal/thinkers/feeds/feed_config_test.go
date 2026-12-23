package feeds

import (
	"encoding/json/jsontext"
	"slices"
	"testing"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

func TestFeedConfigWritesWhatTheRepoFileStates(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	bench.Repo.Questions = []jsontext.Value{
		jsontext.Value(`{"text": "Which modules depend on each other in a cycle?", "persona": "engineer", "saved": true}`),
		jsontext.Value(`{"text": "A question nobody saved", "persona": "cto"}`),
		jsontext.Value(`{"persona": "cto", "saved": true}`),
	}
	if line := runOnce(t, bench, feedConfig{}); line.Rejected != 0 {
		t.Errorf("got %+v", line)
	}

	maps := thinkertest.Notes[kind.ModuleMap](t, bench.Board, "module.map")
	if len(maps) != 1 || maps[0].ValidFrom != note.Always || !hasSubjects(maps[0].Note, note.About("repo", "shop")) {
		t.Fatalf("got %+v", maps)
	}
	layout := maps[0].Payload
	var patterns []string
	for _, p := range layout.Patterns {
		patterns = append(patterns, p.Pattern)
	}
	if !slices.Equal(patterns, []string{"server/src/main/java/com/example/shop/{module}/**", "client/app/{module}/**"}) ||
		layout.Patterns[1].Name != "client-{module}" || len(layout.SourceRoots) != 3 ||
		!slices.Equal(layout.TestPatterns, []string{"**/*.spec.ts", "server/src/test/**"}) {
		t.Errorf("got %+v", layout)
	}

	rules := make(map[string]thinker.Note[kind.Rule])
	for _, n := range thinkertest.Notes[kind.Rule](t, bench.Board, "rule") {
		rules[n.Payload.RuleID] = n
	}
	access := rules["module-api-access"]
	if len(rules) != 2 || !hasSubjects(access.Note, note.About("rule", "module-api-access")) ||
		access.Payload.Type != kind.RuleAllowedAccess || !slices.Equal(access.Payload.Params.AllowedSubpackages, []string{"api", "domain", "dto"}) {
		t.Errorf("got %+v", rules)
	}
	if p := rules["notifications-not-billing"].Payload.Params; p.From != "notifications" || p.To != "billing" {
		t.Errorf("got %+v", p)
	}

	// the example configuration names no personas, so the shared ones are used
	var personas []string
	for _, n := range thinkertest.Notes[kind.Persona](t, bench.Board, "persona") {
		personas = append(personas, n.Payload.PersonaID)
	}
	slices.Sort(personas)
	if !slices.Equal(personas, []string{"cto", "engineer"}) {
		t.Errorf("got the personas %q", personas)
	}

	questions := thinkertest.Notes[kind.Question](t, bench.Board, "question")
	if len(questions) != 1 {
		t.Fatalf("got %d questions", len(questions))
	}
	q := questions[0]
	if *q.Payload.Text != "Which modules depend on each other in a cycle?" || !q.Payload.Saved || q.Payload.Persona != "engineer" ||
		q.Payload.Scope != "repo:shop" || !hasSubjects(q.Note, note.About("persona", "engineer"), note.About("repo", "shop")) {
		t.Errorf("got %+v", q.Note)
	}
	if q.Level != 0 || q.Frame != "repo" {
		t.Errorf("got the level %d and the frame %s", q.Level, q.Frame)
	}
}

func TestFeedConfigRunsAgainOnlyWhenTheConfigurationChanges(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	runOnce(t, bench, feedConfig{})
	runsNothing(t, bench, feedConfig{})
	bench.Repo.Rules = []jsontext.Value{jsontext.Value(
		`{"rule_id": "only-one", "title": "billing must not depend on orders", "type": "forbidden_dependency", ` +
			`"params": {"from": "billing", "to": "orders"}}`)}
	runOnce(t, bench, feedConfig{})
	if rules := thinkertest.Notes[kind.Rule](t, bench.Board, "rule"); len(rules) != 1 || rules[0].Payload.RuleID != "only-one" {
		t.Errorf("got %+v", rules) // the view shows the last run only
	}
}

func TestABrokenEntryOfTheConfigurationDoesNotStopTheOthers(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	bench.Repo.Rules = append(bench.Repo.Rules, jsontext.Value(`{"title": "a rule without an id"}`), jsontext.Value(`{"rule_id": 5}`))
	bench.Repo.Questions = []jsontext.Value{jsontext.Value(`{"text": ["no text"], "saved": true}`)}
	if line := runOnce(t, bench, feedConfig{}); line.Rejected != 3 {
		t.Errorf("got %+v", line)
	}
	if rules := thinkertest.Notes[kind.Rule](t, bench.Board, "rule"); len(rules) != 2 {
		t.Errorf("got %d rules", len(rules))
	}
}
