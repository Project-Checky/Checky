package export

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Project-Checky/Checky/internal/backup"
	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/filelock"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// export writes the board of a bench with the frames recorded there.
func export(t *testing.T, e *Exporter, bench *thinkertest.Bench) result {
	t.Helper()
	folder, err := e.Export(t.Context(), bench.Repo, bench.Board, nil)
	if err != nil {
		t.Fatal(err)
	}
	return readResult(t, folder)
}

func shopBench(t *testing.T) *thinkertest.Bench {
	t.Helper()
	return thinkertest.NewBench(t, thinkertest.Repo(t, "shop"))
}

// ruleFeed writes one rule, a source for the notes of a test.
func ruleFeed() thinker.Thinker {
	return thinkertest.Fake{
		Manifest: thinker.Manifest{
			ID: "t.rules", Type: thinker.Feeder, Frame: note.RepoFrame, Produces: []string{"rule"}, Sources: []string{"a test"},
		},
		OnRun: func(_ context.Context, rc *thinker.Run) error {
			_, err := rc.Emit(note.Draft{
				Kind: "rule", Summary: "Rule a", Subjects: []note.Subject{note.About("rule", "a")}, ValidFrom: note.Always,
				Payload: kind.Rule{RuleID: "a", Title: "a", Type: kind.RuleForbiddenDependency},
			})
			return err
		},
	}.Thinker()
}

func TestAnExportReplacesTheOldOneAsAWhole(t *testing.T) {
	t.Parallel()
	bench, e := shopBench(t), newTestExporter(t, recordedThinkers(t), nil)
	bench.Run(t, ruleFeed())
	first := export(t, e, bench)
	marker := filepath.Join(first.folder, "marker")
	for _, path := range []string{marker, filepath.Join(e.Results, ".shop.new", "leftover"), filepath.Join(e.Results, ".shop.old", "leftover")} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	out := export(t, e, bench)
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the old export is still there: %v", err)
	}
	entries, err := os.ReadDir(e.Results)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if want := []string{".index.lock", ".shop.export.lock", "index.json", "shop"}; !slices.Equal(names, want) {
		t.Errorf("got %v, want %v", names, want)
	}
	if len(out.manifest.Kinds) != 1 || out.manifest.Kinds["rule"] != 1 || len(out.manifest.Pairs) == 0 {
		t.Errorf("got %+v", out.manifest)
	}
	if out.manifest.Limits.ByFrame != nil || out.manifest.Limits.Smallest != nil { // no run wrote a finding
		t.Errorf("got the limits %+v", out.manifest.Limits)
	}
	if text := string(readFile(t, filepath.Join(out.folder, "relations.json"))); text != "[\n\n]\n" {
		t.Errorf("no relation is written as %q", text)
	}
	if text := string(readFile(t, filepath.Join(out.folder, "notes", "rule.json"))); !strings.HasPrefix(text, "{\"kind\":\"rule\",\"notes\":[\n{\"confidence\":null,\"current\":true,") ||
		!strings.HasSuffix(text, "}\n]}\n") {
		t.Errorf("the notes are written as %q", text)
	}
	if text := string(readFile(t, filepath.Join(out.folder, manifestFile))); !strings.HasPrefix(text, "{\n \"backups\": [],\n \"board_kinds\": {\n  \"rule\": 1\n },\n") {
		t.Errorf("the manifest starts with %q", text[:80])
	}
}

func TestAnExportNeedsAPlainRepoName(t *testing.T) {
	t.Parallel()
	bench, e := shopBench(t), newTestExporter(t, recordedThinkers(t), nil)
	for _, name := range []string{"", ".", "..", "../elsewhere", "a/b"} {
		repo := *bench.Repo
		repo.Name = name
		if _, err := e.Export(t.Context(), &repo, bench.Board, nil); err == nil || !strings.Contains(err.Error(), "is not a plain folder name") {
			t.Errorf("%q: %v", name, err)
		}
	}
	if _, err := os.Stat(e.Results); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("something was written: %v", err)
	}
}

func TestTheIndexKeepsTheOtherRepositories(t *testing.T) {
	t.Parallel()
	bench, e := shopBench(t), newTestExporter(t, recordedThinkers(t), nil)
	bench.Run(t, ruleFeed())
	for _, name := range []string{"zoo", "shop", "alpha", "shop"} {
		repo := *bench.Repo
		repo.Name, repo.GitHub = name, ""
		if _, err := e.Export(t.Context(), &repo, bench.Board, nil); err != nil {
			t.Fatal(err)
		}
	}
	var names []string
	for _, entry := range readJSON[index](t, filepath.Join(e.Results, "index.json")).Repos {
		names = append(names, entry.Name)
		if entry.GitHub != nil || entry.DisplayName != bench.Repo.DisplayName {
			t.Errorf("got %+v", entry)
		}
	}
	if want := []string{"alpha", "shop", "zoo"}; !slices.Equal(names, want) {
		t.Errorf("got %v, want %v", names, want)
	}
}

// Two boards of one repository export into one folder, one of them through a symbolic link.
func TestExportsFromDifferentBoardsTakeTheSameLock(t *testing.T) {
	t.Parallel()
	first, second := shopBench(t), shopBench(t)
	first.Run(t, ruleFeed())
	second.Run(t, ruleFeed())
	first.Repo.DisplayName, second.Repo.DisplayName = "First board", "Second board"

	staged, release := make(chan struct{}), make(chan struct{})
	one := newTestExporter(t, recordedThinkers(t), func() time.Time { // the manifest asks for the time, when the notes are written
		close(staged)
		<-release
		return time.Now()
	})
	if err := os.Mkdir(one.Results, 0o755); err != nil {
		t.Fatal(err)
	}
	other := newTestExporter(t, recordedThinkers(t), nil)
	if err := os.Symlink(one.Results, other.Results); err != nil {
		t.Fatal(err)
	}

	type done struct {
		folder string
		err    error
	}
	publish := func(e *Exporter, bench *thinkertest.Bench) <-chan done {
		end := make(chan done, 1)
		go func() {
			folder, err := e.Export(t.Context(), bench.Repo, bench.Board, nil)
			end <- done{folder, err}
		}()
		return end
	}
	firstDone := publish(one, first)
	<-staged
	if _, err := os.Stat(filepath.Join(one.Results, ".shop.new", "relations.json")); err != nil {
		t.Error(err)
	}
	secondDone := publish(other, second)
	path, err := filelock.ExportPath(other.Results, "shop")
	if err != nil {
		t.Fatal(err)
	}
	if lock, err := filelock.Try(path); lock != nil || err != nil {
		t.Errorf("the lock is free during an export: %v", err)
	}
	select {
	case end := <-secondDone:
		t.Errorf("the second export did not wait: %+v", end)
	case <-time.After(150 * time.Millisecond):
	}
	close(release)
	a, b := <-firstDone, <-secondDone
	if err := errors.Join(a.err, b.err); err != nil || a.folder != b.folder {
		t.Fatalf("got %s and %s, %v", a.folder, b.folder, err)
	}
	if got := readResult(t, a.folder).manifest.DisplayName; got != "Second board" {
		t.Errorf("the export is that of %q", got)
	}
}

func TestAnExportIsOutdatedAfterNewCode(t *testing.T) {
	t.Parallel()
	bench, e := shopBench(t), newTestExporter(t, recordedThinkers(t), nil)
	bench.Run(t, ruleFeed())
	outdated := func(want bool, when string) {
		t.Helper()
		if got, err := e.Outdated("shop"); err != nil || got != want {
			t.Errorf("%s: got %v, %v", when, got, err)
		}
	}
	outdated(true, "without an export")
	out := export(t, e, bench)
	outdated(false, "after an export")
	thinkers := e.Thinkers
	e.Thinkers = append(slices.Clone(thinkers), thinker.Register(ruleFeed(), ""))
	outdated(true, "with another catalogue")
	e.Thinkers = thinkers
	for _, broken := range []string{"[]", "{", `{"export_code":null}`} {
		if err := os.WriteFile(filepath.Join(out.folder, manifestFile), []byte(broken), 0o600); err != nil {
			t.Fatal(err)
		}
		outdated(true, broken)
	}
}

func TestTheManifestAsksForBudgetAndBackups(t *testing.T) {
	t.Parallel()
	bench, e := shopBench(t), newTestExporter(t, recordedThinkers(t), nil)
	bench.Run(t, ruleFeed())
	want := backup.Backup{ID: "20260101T000000Z", SetAsideAt: "2026-01-01T00:00:00Z"}
	e.Backups = func(repo string) ([]backup.Backup, error) {
		if repo != "shop" {
			t.Errorf("asked for %s", repo)
		}
		return []backup.Backup{want}, nil
	}
	out := export(t, e, bench)
	if budget, ok := out.manifest.Budget.(map[string]any); !ok || len(budget) != 2 || !slices.Equal(out.manifest.Backups, []backup.Backup{want}) {
		t.Errorf("got %+v and %+v", out.manifest.Backups, out.manifest.Budget)
	}
	broken := errors.New("the log cannot be read")
	e.Budget = func() (any, error) { return nil, broken }
	if _, err := e.Export(t.Context(), bench.Repo, bench.Board, nil); !errors.Is(err, broken) {
		t.Errorf("got %v", err)
	}
	if got := readResult(t, filepath.Join(e.Results, "shop")).manifest.Backups; len(got) != 1 {
		t.Error("a broken export touched the old one")
	}
}

func TestFramesComeFromTheRunsBeforeTheFirstRoundEnds(t *testing.T) {
	t.Parallel()
	b := thinkertest.NewBoard(t)
	frames := []note.Frame{
		{Type: note.PairFrame, Key: "pair:a..b", Label: "t0..head", Date: "2026"},
		{Type: note.SnapshotFrame, Key: "snap:b", Label: "head", Date: "2026"}, note.WholeRepo(),
		{Type: note.SnapshotFrame, Key: "snap:a", Label: "t0", Date: "2025"},
	}
	for i, f := range frames {
		id := fmt.Sprintf("r_%d", i)
		if err := b.StartRun(t.Context(), board.RunStart{ID: id, Thinker: "t", Frame: f}); err != nil {
			t.Fatal(err)
		}
		if err := b.FinishRun(t.Context(), board.RunResult{RunID: id, Status: board.Done}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := recordedFrames(t.Context(), b.Reader)
	if want := []note.Frame{frames[2], frames[3], frames[1], frames[0]}; err != nil || !slices.Equal(got, want) {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestTheChainThroughLightFramesIsKept(t *testing.T) {
	t.Parallel()
	bench, e := shopBench(t), newTestExporter(t, recordedThinkers(t), nil)
	aboutShop := note.About("repo", "shop")
	perSnapshot := thinker.Manifest{Type: thinker.Deterministic, Frame: note.SnapshotFrame, Detail: thinker.AllFrames}
	symbols, size := perSnapshot, perSnapshot
	symbols.ID, symbols.Level, symbols.Consumes, symbols.Produces = "t.symbols", 1, thinker.Needs("rule"), []string{"code.symbols"}
	size.ID, size.Level, size.Consumes, size.Produces = "t.size", 2, thinker.Needs("code.symbols"), []string{metricValue}
	bench.Run(t, ruleFeed(),
		thinkertest.Fake{Manifest: symbols, OnRun: func(_ context.Context, rc *thinker.Run) error {
			_, err := rc.Emit(rc.Draft("code.symbols", "Symbols at "+rc.Frame.Label, kind.CodeSymbols{Commit: rc.Frame.Commit, Files: 1, Parsed: 1}, aboutShop))
			return err
		}}.Thinker(),
		thinkertest.Fake{Manifest: size, OnRun: func(_ context.Context, rc *thinker.Run) error {
			_, err := rc.Emit(rc.Draft(metricValue, "Files at "+rc.Frame.Label, kind.MetricValue{Metric: "repo.files", Scope: "repo", Value: new(1.0)}, aboutShop))
			return err
		}}.Thinker())
	out := export(t, e, bench)
	light := labels(t, "shop", note.SnapshotFrame, true)
	if len(out.manifest.Snapshots) != len(light)+2 {
		t.Errorf("got %d snapshots", len(out.manifest.Snapshots))
	}
	stubs, full := make(map[string]string), 0
	for _, n := range out.notes(t, "code.symbols") {
		if light[n.Frame] == "" {
			full++
			continue
		}
		stubs[n.Frame] = n.ID
		if string(n.Payload) != "{}" || !n.PayloadOmitted {
			t.Errorf("%s is exported with %s", n.Summary, n.Payload)
		}
	}
	for _, n := range out.notes(t, metricValue) {
		if light[n.Frame] != "" && !slices.ContainsFunc(out.relations, func(r note.Relation) bool { return r.Src == n.ID && r.Dst == stubs[n.Frame] }) {
			t.Errorf("%s has lost its source", n.Summary)
		}
	}
	if len(stubs) != len(light) || out.manifest.Kinds["code.symbols"] != full {
		t.Errorf("%d envelopes, %d in full, the manifest counts %d", len(stubs), full, out.manifest.Kinds["code.symbols"])
	}
}

// A finding is replaced, and the new one points to the old one: the old chain stays readable, with the evidence another
// thinker attached to it.
func TestAReplacedNoteKeepsItsRelations(t *testing.T) {
	t.Parallel()
	bench, e := shopBench(t), newTestExporter(t, recordedThinkers(t), nil)
	title := "first wording"
	finder := thinkertest.Fake{
		Manifest: thinker.Manifest{
			ID: "t.finder", Type: thinker.Deterministic, Level: 2, Frame: note.RepoFrame, Consumes: thinker.Needs("rule"),
			Produces: []string{findingCandidate},
		},
		OnFingerprint: func() any { return title },
		OnRun: func(ctx context.Context, rc *thinker.Run) error {
			found, err := rc.Emit(note.Draft{
				Kind: findingCandidate, Summary: title, Subjects: []note.Subject{note.About("repo", "shop")}, ValidFrom: note.Always,
				FindingKey: "hub:x", Payload: kind.FindingCandidate{Detector: "hub", Category: "architecture", Title: title},
			})
			if err != nil {
				return err
			}
			earlier, err := rc.Board.Notes(ctx, board.Query{Kind: findingCandidate, History: true})
			for _, old := range earlier {
				rc.Relate(note.Relation{Src: found.ID, Dst: old.ID, Type: note.Supersedes})
			}
			return err
		},
	}.Thinker()
	spans := thinkertest.Fake{
		Manifest: thinker.Manifest{
			ID: "t.evidence", Type: thinker.Deterministic, Frame: note.RepoFrame, Consumes: thinker.Needs(findingCandidate),
			Produces: []string{codeSpan},
		},
		OnRun: func(ctx context.Context, rc *thinker.Run) error {
			findings, err := rc.Inputs[kind.FindingCandidate](ctx, findingCandidate)
			if err != nil {
				return err
			}
			for _, f := range findings {
				name := f.Payload.Title
				span, err := rc.Emit(note.Draft{
					Kind: codeSpan, Summary: "Line for " + name, Subjects: []note.Subject{note.About("file", name)}, ValidFrom: note.Always,
					Locator: &note.Locator{Commit: "abc1234", Path: name, Start: 1, End: 1},
					Payload: kind.CodeSpan{Path: name, Start: 1, End: 1, Text: name, Commit: "abc1234"},
				})
				if err != nil {
					return err
				}
				rc.Relate(note.Relation{Src: f.ID, Dst: span.ID, Type: note.Evidence})
			}
			return nil
		},
	}.Thinker()
	bench.Run(t, ruleFeed(), finder, spans)
	title = "second wording"
	bench.Run(t, ruleFeed(), finder, spans)

	out := export(t, e, bench)
	current := make(map[string]bool)
	for _, n := range out.notes(t, codeSpan) {
		current[n.Summary] = n.Current
	}
	if now, found := current["Line for first wording"]; !found || now || !current["Line for second wording"] {
		t.Errorf("got the spans %v", current)
	}
	var types []string
	for _, n := range out.notes(t, findingCandidate) {
		for _, rel := range out.relations {
			if !n.Current && rel.Src == n.ID {
				types = append(types, string(rel.Type))
			}
		}
	}
	slices.Sort(types)
	if !slices.Equal(types, []string{"derived_from", "evidence"}) {
		t.Errorf("the replaced finding has the relations %v", types)
	}
	if out.manifest.Kinds[findingCandidate] != 1 || out.manifest.Kinds[codeSpan] != 1 { // only current notes count
		t.Errorf("the manifest counts %v", out.manifest.Kinds)
	}
}

func TestOmittedSourcesCountOnlyWhatIsNotExported(t *testing.T) {
	t.Parallel()
	bench, e := shopBench(t), newTestExporter(t, recordedThinkers(t), nil)
	for i := range 60 {
		sha := fmt.Sprintf("%040x", i)
		bench.Give("repo", note.Draft{
			Kind: "git.commit", Summary: "Commit " + sha, Subjects: []note.Subject{note.About("commit", sha)},
			ValidFrom: "2026-01-01T00:00:00Z", Locator: &note.Locator{Commit: sha},
			Payload: kind.GitCommit{SHA: sha, AuthorName: "a", AuthorKey: "k", AuthorDate: "2026-01-01T00:00:00Z", Subject: sha},
		})
	}
	bench.Run(t, thinkertest.Fake{
		Manifest: thinker.Manifest{
			ID: "t.sum", Type: thinker.Deterministic, Level: 2, Frame: note.RepoFrame, Consumes: thinker.Needs("git.commit"),
			Produces: []string{metricValue},
		},
		OnRun: func(_ context.Context, rc *thinker.Run) error {
			commits, err := rc.InputIDs("git.commit")
			if err != nil {
				return err
			}
			n, err := rc.Emit(note.Draft{
				Kind: metricValue, Summary: "60 commits", Subjects: []note.Subject{note.About("repo", "shop")}, ValidFrom: note.Always,
				Payload: kind.MetricValue{Metric: "repo.files", Scope: "repo", Value: new(60.0)},
			}, thinker.From(commits...))
			if err == nil {
				// one commit is pulled into the export as evidence
				rc.Relate(note.Relation{Src: n.ID, Dst: commits[0], Type: note.Evidence})
			}
			return err
		},
	}.Thinker())
	out := export(t, e, bench)
	values := out.notes(t, metricValue)
	if len(values) != 1 || values[0].OmittedSources["git.commit"] != 59 || len(out.notes(t, "git.commit")) != 1 {
		t.Errorf("got %+v and %d commits", values, len(out.notes(t, "git.commit")))
	}
}

// privateNotes writes a comment with the sentinel, its tone and its discussion, a review record with a login, and two
// exported notes that point to them: what the export must cut, whichever relation leads there.
func privateNotes(sentinel, login string) thinker.Thinker {
	return thinkertest.Fake{
		Manifest: thinker.Manifest{
			ID: "t.private", Type: thinker.Feeder, Level: 2, Frame: note.RepoFrame, Sources: []string{"a test"},
			Produces: []string{
				"module.map", "github.comment", "github.discussion", "comment.tone", "change.review", "team.harmony", "cohort.report",
			},
		},
		OnRun: func(_ context.Context, rc *thinker.Run) error {
			const at = "2025-01-01T00:00:00Z"
			pull := &note.Locator{URL: new("https://github.com/example/shop/pull/1")}
			var failed error
			emit := func(name string, about note.Subject, locator *note.Locator, payload string, options ...thinker.EmitOption) string {
				draft := rc.Draft(name, "A "+name, jsontext.Value(payload), about)
				draft.ValidFrom, draft.Locator = note.Always, locator
				n, err := rc.Emit(draft, options...)
				if n == nil {
					failed = errors.Join(failed, err, fmt.Errorf("%s was refused", name))
					return ""
				}
				return n.ID
			}
			pr, shop := note.About("pr", "1"), note.About("repo", "shop")
			root := emit("module.map", shop, nil, `{"patterns":[]}`)
			comment := emit("github.comment", pr, pull, `{"comment_id":"c1","number":1,"type":"conversation","merged_at":"`+at+`","text":"`+sentinel+`"}`)
			talk := emit("github.discussion", pr, pull, `{"number":1,"merged_at":"`+at+`","secret":"`+sentinel+`"}`)
			tone := emit("comment.tone", pr, nil, `{"comment":"`+comment+`","number":1,"merged_at":"`+at+`","tone":"warm","echo":"`+sentinel+`"}`, thinker.From(comment))
			record := emit("change.review", pr, nil, `{"change_id":"pr:1","pr_number":1,"merged_at":"`+at+`","author":"`+login+`"}`, thinker.From(root))
			emit("team.harmony", shop, nil, `{"window_from":"2025-01-01","window_to":"`+at+`","coverage":{}}`, thinker.From(record, tone))
			report := emit("cohort.report", shop, nil, `{"cutoff":"2025-01-01","window_from":"2024-01-01","window_to":"2025-01-01"}`, thinker.From(comment, talk, tone))
			rc.Relate(note.Relation{Src: report, Dst: comment, Type: note.Evidence})
			return failed
		},
	}.Thinker()
}

func TestNoRelationLeadsTheExportToCommentTextOrALogin(t *testing.T) {
	t.Parallel()
	const sentinel, login = "zanzibar-quokka-77", "secret-login-ann"
	bench, e := shopBench(t), newTestExporter(t, recordedThinkers(t), nil)
	if report := bench.Run(t, privateNotes(sentinel, login)); len(report.Lines) != 1 || report.Lines[0].Status != board.Done || report.Lines[0].Rejected > 0 {
		t.Fatalf("got %+v", report.Lines)
	}
	out := export(t, e, bench)
	if text := allText(t, out.folder); strings.Contains(text, sentinel) || strings.Contains(text, login) {
		t.Error("the export holds a comment or a login")
	}
	harmony, report := out.notes(t, "team.harmony")[0], out.notes(t, "cohort.report")[0]
	for _, tt := range []struct {
		name string
		got  map[string]int
		want string
	}{
		{"sources of the harmony", harmony.OmittedSources, "map[change.review:1 comment.tone:1]"},
		{"sources of the report", report.OmittedSources, "map[comment.tone:1 github.comment:1 github.discussion:1]"},
		{"evidence of the report", report.OmittedEvidence, "map[github.comment:1]"},
	} {
		if got := fmt.Sprint(tt.got); got != tt.want {
			t.Errorf("%s: got %s, want %s", tt.name, got, tt.want)
		}
	}
	// the policy is what keeps them out: without it the export follows the links and writes the payloads
	e.policy.neverExported, e.policy.withoutSources = nil, nil
	if text := allText(t, export(t, e, bench).folder); !strings.Contains(text, sentinel) || !strings.Contains(text, login) {
		t.Error("the test does not show what the policy does")
	}
}
