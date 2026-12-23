package feeds

import (
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

func TestRunsAndReleases(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	runOnce(t, bench, feedCI{})
	runs := thinkertest.Notes[kind.CIRun](t, bench.Board, "ci.run")
	if len(runs) != 6 {
		t.Fatalf("got %d runs", len(runs))
	}
	runs = slices.DeleteFunc(runs, func(n thinker.Note[kind.CIRun]) bool { return n.Payload.Conclusion != "failure" })
	if len(runs) != 1 {
		t.Fatalf("got %d failed runs", len(runs))
	}
	failed := runs[0]
	sha := failed.Payload.HeadSHA
	if !hasSubjects(failed.Note, note.About("commit", sha)) || failed.Locator.Commit != sha || failed.Level != 0 ||
		*failed.Locator.URL != failed.Payload.URL || !strings.Contains(failed.Payload.URL, "/runs/") ||
		!strings.Contains(failed.Summary, "ended with failure") {
		t.Errorf("got %+v", failed.Note)
	}

	var releases []string
	deployments := 0
	for _, n := range thinkertest.Notes[kind.DeployEvent](t, bench.Board, "deploy.event") {
		if n.Payload.Type == deploymentEvent {
			deployments++
			if orNone(n.Payload.Environment) != "staging" || !strings.HasPrefix(n.Summary, "Deployment to the environment") {
				t.Errorf("got %+v", n.Note)
			}
			continue
		}
		releases = append(releases, n.Payload.Name)
		if n.Payload.Environment != nil || strings.Contains(strings.ToLower(n.Summary), "production") ||
			!strings.HasPrefix(n.Summary, "Release "+n.Payload.Name) {
			t.Errorf("got %+v", n.Note)
		}
	}
	slices.Sort(releases)
	if deployments != 1 || !slices.Equal(releases, []string{"1.0.0", "2.0.0"}) {
		t.Errorf("got %d deployments and the releases %q", deployments, releases)
	}
}

func TestADeploymentKeepsItsEnvironment(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	sha := strings.Repeat("c", 40)
	useCache(t, bench, map[string]string{
		"deployments.jsonl": `{"type": "deployment", "name": "playwright-e2e-tests", "sha": "` + sha +
			`", "environment": "playwright-e2e-tests", "created_at": "2026-05-01T10:00:00Z", ` +
			`"url": "https://api.github.com/repos/example/shop/deployments/7"}` + "\n" +
			`{"type": "deployment", "name": "", "sha": "", "created_at": "2026-05-02T10:00:00Z"}` + "\n" +
			`{"type": "other", "created_at": "2026-05-03T10:00:00Z"}` + "\n",
		"runs.jsonl": `{"run_id": 5, "workflow": "ci", "conclusion": "", "head_sha": "` + sha + `", "created_at": "2026-05-01T09:00:00Z"}` + "\n",
	})
	if line := runOnce(t, bench, feedCI{}); line.Rejected != 1 { // the row of an unknown type
		t.Errorf("got %+v", line)
	}
	events := make(map[string]thinker.Note[kind.DeployEvent])
	for _, n := range thinkertest.Notes[kind.DeployEvent](t, bench.Board, "deploy.event") {
		events[orNone(n.Payload.Environment)] = n
	}
	if len(events) != 2 {
		t.Fatalf("got %+v", events)
	}
	tests := events["playwright-e2e-tests"]
	if !strings.Contains(tests.Summary, "playwright-e2e-tests") || strings.Contains(strings.ToLower(tests.Summary), "production") ||
		tests.Locator.Commit != sha || *tests.Locator.URL != "https://api.github.com/repos/example/shop/deployments/7" {
		t.Errorf("got %+v", tests.Note)
	}
	if !hasSubjects(events["none"].Note, note.About("repo", "shop")) {
		t.Errorf("got %+v", events["none"].Note)
	}
	// a run without a result is kept
	if runs := thinkertest.Notes[kind.CIRun](t, bench.Board, "ci.run"); len(runs) != 1 || runs[0].Payload.Conclusion != "" ||
		!strings.Contains(runs[0].Summary, "ended with no result") {
		t.Errorf("got %+v", runs)
	}
}

// The rows "checky fetch" writes for a run in progress, a deployment and two releases.
func TestFeedCIReadsWhatFetchWrites(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	sha := strings.Repeat("a", 40)
	useCache(t, bench, map[string]string{
		"runs.jsonl": `{"run_id":1,"workflow":"build","conclusion":"success","head_sha":"` + sha + `","created_at":"2025-03-02T00:00:00Z",` +
			`"event":"push","url":"https://github.com/example/shop/actions/runs/1"}` + "\n" +
			`{"run_id":2,"workflow":"build","conclusion":"in_progress","head_sha":"` + sha + `","created_at":"2025-03-03T00:00:00Z",` +
			`"event":"push","url":"https://github.com/example/shop/actions/runs/2"}` + "\n",
		"releases.jsonl": `{"type":"release","name":"v1","sha":"` + sha + `","created_at":"2025-01-01T00:00:00Z","url":"u"}` + "\n" +
			`{"type":"release","name":"v2","sha":"` + strings.Repeat("b", 40) + `","created_at":"2025-02-02T00:00:00Z","url":"u"}` + "\n",
		"deployments.jsonl": `{"type":"deployment","name":"playwright-e2e-tests","sha":"` + sha + `","environment":"playwright-e2e-tests",` +
			`"created_at":"2025-03-01T00:00:00Z","url":"https://api.github.com/repos/example/shop/deployments/9"}` + "\n",
	})
	runOnce(t, bench, feedCI{})
	if events := thinkertest.Notes[kind.DeployEvent](t, bench.Board, "deploy.event"); len(events) != 3 {
		t.Errorf("got %d events", len(events))
	}
	conclusions := make(map[int]string)
	for _, n := range thinkertest.Notes[kind.CIRun](t, bench.Board, "ci.run") {
		conclusions[n.Payload.RunID] = n.Payload.Conclusion
	}
	if len(conclusions) != 2 || conclusions[2] != "in_progress" {
		t.Errorf("got %v", conclusions)
	}
}

// A row that cannot be read or lacks its time is refused alone, wherever the order would put it.
func TestABrokenRowDoesNotCostTheOthers(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	useCache(t, bench, map[string]string{"runs.jsonl": `{"run_id": 1, "created_at": null}` + "\n" + `{"run_id": "2", "created_at": "2025-03-02T00:00:00Z"}` +
		"\n" + `{"run_id": 3, "workflow": 7, "created_at": "2025-03-02T00:00:00Z"}` + "\n" + `{"run_id": 4, "created_at": "2025-03-02T00:00:00Z"}` + "\n"})
	if line := runOnce(t, bench, feedCI{}); line.Rejected != 3 || line.Notes != 1 {
		t.Errorf("got %+v", line)
	}
}
