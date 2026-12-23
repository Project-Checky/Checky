package export

import (
	"cmp"
	"compress/gzip"
	"encoding/json/v2"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// result is an export as a reader finds it.
type result struct {
	folder    string
	manifest  manifest
	relations []note.Relation
}

func readResult(t *testing.T, folder string) result {
	t.Helper()
	return result{
		folder: folder, manifest: readJSON[manifest](t, filepath.Join(folder, manifestFile)),
		relations: readJSON[[]note.Relation](t, filepath.Join(folder, "relations.json")),
	}
}

// notes returns the exported notes of a kind, none when it has no file.
func (r result) notes(t *testing.T, name string) []exportedNote {
	t.Helper()
	path := filepath.Join(r.folder, "notes", name+".json")
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	return readJSON[struct {
		Notes []exportedNote `json:"notes"`
	}](t, path).Notes
}

// omitted reads what the manifest says about a kind under not_exported.
func omitted[T any](t *testing.T, r result, name string) T {
	t.Helper()
	var value T
	data, err := json.Marshal(r.manifest.NotExported[name])
	if err == nil {
		err = json.Unmarshal(data, &value)
	}
	if err != nil {
		t.Fatal(err)
	}
	return value
}

// exportPlayed exports the recorded round of an example with some limits changed.
func exportPlayed(t *testing.T, example string, change func(*policy)) (playedRound, result) {
	t.Helper()
	played, err := playOnce[example]()
	if err != nil {
		t.Fatal(err)
	}
	e := newTestExporter(t, recordedThinkers(t), nil)
	if change != nil {
		change(&e.policy)
	}
	folder, err := e.Export(t.Context(), played.repo, played.board, nil)
	if err != nil {
		t.Fatal(err)
	}
	return played, readResult(t, folder)
}

// labels returns the labels of the frames of a type by their keys.
func labels(t *testing.T, example string, typ note.FrameType, light bool) map[string]string {
	t.Helper()
	out := make(map[string]string)
	for _, f := range thinkertest.Frames(t, example) {
		if f.Type == typ && f.Light == light {
			out[f.Key] = f.Label
		}
	}
	return out
}

func payloadOf[T any](t *testing.T, n exportedNote) T {
	t.Helper()
	payload, err := kind.Decode[T](n.Payload)
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

func outgoing(t *testing.T, b *board.Board, id string, typ note.RelationType) []note.Relation {
	t.Helper()
	relations, err := b.Outgoing(t.Context(), id, board.RelationQuery{Type: typ})
	if err != nil {
		t.Fatal(err)
	}
	return relations
}

func equalSets(t *testing.T, what string, got, want set) {
	t.Helper()
	if !maps.Equal(got, want) {
		t.Errorf("%s: got %v, want %v", what, slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)))
	}
}

func TestACommitIsExportedWithoutItsFileList(t *testing.T) {
	t.Parallel()
	shop, out := exportPlayed(t, "shop", nil)
	commits := out.notes(t, "git.commit")
	for _, n := range commits {
		commit := payloadOf[kind.GitCommit](t, n)
		if strings.Contains(string(n.Payload), `"files"`) || !slices.Equal(n.PayloadFieldsOmitted, []string{"files"}) || commit.NFiles == 0 {
			t.Errorf("got %s without %v", n.Payload, n.PayloadFieldsOmitted)
		}
	}
	if got := omitted[omittedFields](t, out, "git.commit"); len(commits) == 0 || got.Notes != len(commits) || !slices.Equal(got.Fields, []string{"files"}) {
		t.Errorf("%d commits, the manifest says %+v", len(commits), got)
	}
	if onBoard := thinkertest.Notes[kind.GitCommit](t, shop.board, "git.commit"); len(onBoard[0].Payload.Files) == 0 {
		t.Error("the board lost the files")
	}
}

func TestLightSnapshotsKeepWhatATrendChartReads(t *testing.T) {
	t.Parallel()
	shop, out := exportPlayed(t, "shop", nil)
	light, key := labels(t, "shop", note.SnapshotFrame, true), labels(t, "shop", note.SnapshotFrame, false)
	inLight, inKey := map[string]set{"repo": {}, "module": {}}, make(set)
	shown := 0
	for _, n := range out.notes(t, metricValue) {
		value := payloadOf[kind.MetricValue](t, n)
		switch {
		case n.PayloadOmitted:
		case light[n.Frame] != "":
			shown++
			if inLight[value.Scope] == nil {
				t.Errorf("a light snapshot exports %s of the scope %s", value.Metric, value.Scope)
				continue
			}
			inLight[value.Scope][value.Metric] = true
		case key[n.Frame] != "":
			inKey[value.Metric] = true
		}
	}
	equalSets(t, "module values", inLight["module"], set{"module.instability": true, "module.loc": true})
	if !inLight["repo"]["repo.cycle_count"] || !inLight["repo"]["repo.loc"] || !inKey["module.fan_in"] || !inKey["file.hotspot"] {
		t.Errorf("values are missing: %v, %v", inLight["repo"], inKey)
	}
	onBoard := 0
	for _, n := range thinkertest.Notes[kind.MetricValue](t, shop.board, metricValue) {
		if light[n.Frame] != "" {
			onBoard++
		}
	}
	if missing := omitted[omittedNotes](t, out, metricValue); missing.Notes != onBoard-shown || missing.Notes == 0 {
		t.Errorf("%d of %d values are exported, the manifest says %+v", shown, onBoard, missing)
	}
}

func TestLightStepsKeepTheEventsOnTheModuleGraph(t *testing.T) {
	t.Parallel()
	shop, out := exportPlayed(t, "shop", nil)
	steps := labels(t, "shop", note.PairFrame, true)
	named := make(set)
	for _, n := range thinkertest.Notes[kind.DriftChangepoint](t, shop.board, "drift.changepoint") {
		for _, id := range n.Payload.Items {
			named[id] = true
		}
	}
	events := []string{
		"new_usage", "edge_removed", "cycle_added", "cycle_removed", "cycle_merged", "cycle_split", "api_path_unresolved",
	}
	want, got := make(set), make(set)
	for _, n := range thinkertest.Notes[kind.DriftItem](t, shop.board, driftItem) {
		if steps[n.Frame] != "" && (slices.Contains(events, n.Payload.Type) || named[n.ID]) {
			want[n.ID] = true
		}
	}
	for _, n := range out.notes(t, driftItem) {
		if steps[n.Frame] != "" {
			got[n.ID] = true
		}
	}
	equalSets(t, "drift items of light steps", got, want)
	if missing := omitted[omittedNotes](t, out, driftItem); missing.ByType["metric_delta"] == 0 {
		t.Errorf("the manifest says %+v", missing)
	}
}

func TestAKeyPairKeepsTheLargestItemsAndWhatAnotherNoteNames(t *testing.T) {
	t.Parallel()
	shop, out := exportPlayed(t, "shop", func(p *policy) { p.driftItemsPerType = 1 })
	pairs := labels(t, "shop", note.PairFrame, false)
	onBoard := thinkertest.Notes[kind.DriftItem](t, shop.board, driftItem)
	slices.SortFunc(onBoard, func(a, b thinker.Note[kind.DriftItem]) int {
		return cmp.Or(cmp.Compare(b.Payload.Magnitude, a.Payload.Magnitude), cmp.Compare(a.Payload.Title, b.Payload.Title), cmp.Compare(a.ID, b.ID))
	})
	// what leads to an item: a verdict, a changepoint, and the facts and causes that name items as sources
	want := make(set)
	for _, name := range []string{"drift.verdict", "drift.changepoint", "news.facts", "drift.cause"} {
		notes, err := shop.board.Notes(t.Context(), board.Query{Kind: name})
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range notes {
			for _, rel := range outgoing(t, shop.board, n.ID, "") {
				want[rel.Dst] = true
			}
		}
	}
	largest, total := make(set), 0
	for _, n := range onBoard {
		if pairs[n.Frame] == "" {
			delete(want, n.ID)
			continue
		}
		total++
		if !largest[n.Payload.Type] {
			largest[n.Payload.Type] = true
			want[n.ID] = true
		}
	}
	isItem := make(set)
	for _, n := range onBoard {
		isItem[n.ID] = true
	}
	maps.DeleteFunc(want, func(id string, _ bool) bool { return !isItem[id] })
	got := make(set)
	for _, n := range out.notes(t, driftItem) {
		if pairs[n.Frame] != "" {
			got[n.ID] = true
		}
	}
	equalSets(t, "drift items of the key pair", got, want)
	if missing := omitted[omittedNotes](t, out, driftItem).ByFrame["t0..head"]; missing != total-len(got) {
		t.Errorf("%d of %d items are exported, the manifest says %d are missing", len(got), total, missing)
	}
	differences := 0
	for _, count := range out.manifest.DriftTotals[onlyKey(t, pairs)] {
		differences += count
	}
	directions := 0
	for _, count := range out.manifest.DriftDirections[onlyKey(t, pairs)] {
		directions += count
	}
	if differences != total || directions != total { // the limits do not change the totals
		t.Errorf("the totals state %d and %d differences of %d", differences, directions, total)
	}
}

func onlyKey(t *testing.T, m map[string]string) string {
	t.Helper()
	keys := slices.Collect(maps.Keys(m))
	if len(keys) != 1 {
		t.Fatalf("got the keys %v, want one", keys)
	}
	return keys[0]
}

func TestAnEarlierKeySnapshotKeepsTheRankingAndTheDetailOfTheFindingsShown(t *testing.T) {
	t.Parallel()
	bazaar, out := exportPlayed(t, "bazaar", func(p *policy) { p.findingsInDetail = 2 })
	key := labels(t, "bazaar", note.SnapshotFrame, false)
	briefed := make(set)
	for _, n := range thinkertest.Notes[kind.Briefing](t, bazaar.board, "briefing") {
		for _, item := range n.Payload.FixFirst {
			briefed[item.Finding] = true
		}
	}
	shown, ranked := make(set), out.notes(t, "finding.ranked")
	for _, n := range ranked {
		r := payloadOf[kind.FindingRanked](t, n)
		if n.PayloadOmitted {
			t.Errorf("the ranking lost %s", r.Title)
		}
		if key[n.Frame] != "head" && (r.Rank <= 2 || briefed[r.Finding]) {
			shown[r.Finding] = true
		}
	}
	if onBoard := thinkertest.Notes[kind.FindingRanked](t, bazaar.board, "finding.ranked"); len(ranked) != len(onBoard) {
		t.Errorf("%d of %d ranked findings are exported", len(ranked), len(onBoard))
	}
	withCode, starts := make(set), make(set)
	spans := make(set)
	for _, n := range out.notes(t, codeSpan) {
		spans[n.ID] = true
	}
	for _, rel := range out.relations {
		starts[rel.Src] = true
		if rel.Type == note.Evidence && spans[rel.Dst] {
			withCode[rel.Src] = true
		}
	}
	inDetail, envelopes := make(set), make(map[string]int)
	for _, n := range out.notes(t, findingCandidate) {
		located := !n.PayloadOmitted && len(payloadOf[kind.FindingCandidate](t, n).Locations) > 0
		switch {
		case key[n.Frame] == "head":
			if n.PayloadOmitted || located && !withCode[n.ID] {
				t.Errorf("the finding %s at head lacks its detail", n.Summary)
			}
		case !n.PayloadOmitted:
			inDetail[n.ID] = true
		default:
			envelopes[key[n.Frame]]++
			if string(n.Payload) != "{}" || n.FindingKey == nil || n.Summary == "" || starts[n.ID] { // it ends the chain
				t.Errorf("the envelope %+v", n)
			}
		}
	}
	equalSets(t, "findings of earlier snapshots in detail", inDetail, shown)
	total := 0
	for _, count := range envelopes {
		total += count
	}
	if got := omitted[omittedNotes](t, out, findingCandidate); total == 0 || got.Notes != total || got.Envelopes != total ||
		!maps.Equal(got.ByFrame, envelopes) {
		t.Errorf("the manifest says %+v, want %v", got, envelopes)
	}
}

func TestADriftItemCountsTheCodeSpansItLost(t *testing.T) {
	t.Parallel()
	shop, out := exportPlayed(t, "shop", nil)
	spans, onBoard := make(set), make(set)
	for _, n := range out.notes(t, codeSpan) {
		spans[n.ID] = true
	}
	for _, n := range thinkertest.Notes[kind.CodeSpan](t, shop.board, codeSpan) {
		onBoard[n.ID] = true
	}
	lost := 0
	for _, n := range out.notes(t, driftItem) {
		missing := 0
		for _, rel := range outgoing(t, shop.board, n.ID, note.Evidence) {
			if onBoard[rel.Dst] && !spans[rel.Dst] {
				missing++
			}
		}
		lost += missing
		if n.OmittedEvidence[codeSpan] != missing || missing > 0 && len(payloadOf[kind.DriftItem](t, n).Locations) == 0 {
			t.Errorf("%s lacks %d spans and says %v", n.Summary, missing, n.OmittedEvidence)
		}
	}
	missing := omitted[omittedNotes](t, out, codeSpan).Notes
	if lost == 0 || missing != len(onBoard)-len(spans) || out.manifest.Kinds[codeSpan] != len(spans) {
		t.Errorf("%d of %d spans are exported, the manifest says %d and %d", len(spans), len(onBoard), out.manifest.Kinds[codeSpan], missing)
	}
}

func TestTheFileEdgesOfTheGraphAreExportedForTheLastKeySnapshotOnly(t *testing.T) {
	t.Parallel()
	_, out := exportPlayed(t, "shop", nil)
	key := labels(t, "shop", note.SnapshotFrame, false)
	graphs := make(map[string]exportedNote)
	for _, n := range out.notes(t, dependencyGraph) {
		if !n.PayloadOmitted {
			graphs[key[n.Frame]] = n
		}
	}
	if len(graphs) != 2 || graphs["t0"].AttachmentFile != "" || !graphs["t0"].HasAttachment {
		t.Fatalf("got %+v", graphs)
	}
	file, err := os.Open(filepath.Join(out.folder, graphs["head"].AttachmentFile))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	unzipped, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	var graph kind.FileGraph
	if err := json.UnmarshalRead(unzipped, &graph); err != nil || len(graph.Edges) == 0 {
		t.Errorf("got %d edges, %v", len(graph.Edges), err)
	}
	if !unzipped.ModTime.IsZero() {
		t.Error("the file names a time, so the same content would give another file")
	}
	if got := omitted[omittedAttachments](t, out, dependencyGraph); got.Attachments != 1 || !slices.Equal(got.Frames, []string{"t0"}) {
		t.Errorf("the manifest says %+v", got)
	}
}

func TestCommentTextAndLoginsNeverReachTheExport(t *testing.T) {
	t.Parallel()
	shop, out := exportPlayed(t, "shop", nil)
	const sentinel, commenter = "zanzibar-quokka-77", "quill-outsider"
	if !slices.ContainsFunc(thinkertest.Notes[kind.PullComment](t, shop.board, "github.comment"), func(n thinker.Note[kind.PullComment]) bool {
		return strings.Contains(n.Payload.Text, sentinel)
	}) {
		t.Fatal("no comment on the board holds the sentinel")
	}
	if text := allText(t, out.folder); strings.Contains(text, sentinel) || strings.Contains(text, commenter) {
		t.Error("the export holds the text or the author of a comment")
	}
	for _, name := range defaultPolicy().neverExported {
		if out.notes(t, name) != nil || out.manifest.Kinds[name] > 0 || out.manifest.BoardKinds[name] == 0 {
			t.Errorf("%s: %d in the manifest, %d on the board", name, out.manifest.Kinds[name], out.manifest.BoardKinds[name])
		}
	}
	harmony := out.notes(t, "team.harmony")
	sources := 0
	for _, count := range harmony[0].OmittedSources {
		sources += count
	}
	if len(harmony) != 1 || sources == 0 || sources != len(outgoing(t, shop.board, harmony[0].ID, note.DerivedFrom)) {
		t.Errorf("got %+v", harmony[0].OmittedSources)
	}
}

func allText(t *testing.T, folder string) string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(folder, "notes", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	for _, path := range append(paths, filepath.Join(folder, manifestFile), filepath.Join(folder, "relations.json")) {
		text.Write(readFile(t, path))
	}
	return text.String()
}

func TestRulesOfFrames(t *testing.T) {
	t.Parallel()
	snap := func(label, commit, date string, light bool) note.Frame {
		return note.Frame{Type: note.SnapshotFrame, Key: "snap:" + commit, Label: label, Commit: commit, Date: date, Light: light}
	}
	for _, tt := range []struct {
		name           string
		frames         []note.Frame
		light, earlier set
		last           string
	}{
		{"none", nil, set{}, set{}, ""},
		{"by date", []note.Frame{snap("head", "c", "2026", false), snap("t0", "a", "2025", false)}, set{}, set{"snap:a": true}, "snap:c"},
		// "t0" and "head" name the same commit: the detail of that snapshot must stay in the export
		{"one commit twice", []note.Frame{snap("t0", "c", "2026", false), snap("head", "c", "2026", false)}, set{}, set{}, "snap:c"},
		{"the same moment", []note.Frame{snap("t0", "a", "2026", false), snap("head", "c", "2026", false)}, set{}, set{"snap:a": true}, "snap:c"},
		// "prev" on the first day of a quarter: the quarter start and the day before the head are one commit
		{"light and key", []note.Frame{snap("2026-07", "d", "2026-07", true), snap("2026-10", "c", "2026-10", true), snap("prev", "c", "2026-10", false)},
			set{"snap:d": true}, set{}, "snap:c"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r, err := newRules(t.Context(), newSource(thinkertest.NewBoard(t).Reader), defaultPolicy(), tt.frames)
			if err != nil {
				t.Fatal(err)
			}
			equalSets(t, "light", r.light, tt.light)
			equalSets(t, "earlier", r.earlier, tt.earlier)
			if r.last != tt.last {
				t.Errorf("last: got %q, want %q", r.last, tt.last)
			}
		})
	}
}

func TestRulesOfOneNote(t *testing.T) {
	t.Parallel()
	r := &rules{policy: defaultPolicy(), light: set{"light": true}, earlier: set{"earlier": true}, last: "last", shown: set{"shown": true}}
	for _, tt := range []struct {
		name, kind, frame, id, payload string
		starts, envelope, attaches     bool
	}{
		{"graph in full", dependencyGraph, "last", "n", `{}`, true, false, true},
		{"earlier graph", dependencyGraph, "earlier", "n", `{}`, true, false, false},
		{"light graph", dependencyGraph, "light", "n", `{}`, false, true, false},
		{"light event", driftItem, "light", "n", `{"type":"cycle_split"}`, true, false, false},
		{"light coverage", driftItem, "light", "n", `{"type":"api_path_unresolved"}`, true, false, false},
		{"light change of a metric", driftItem, "light", "n", `{"type":"metric_delta"}`, false, false, false},
		{"small change of a key pair", driftItem, "key", "n", `{"type":"cycle_split"}`, false, false, false},
		{"light value of the repo", metricValue, "light", "n", `{"scope":"repo","metric":"repo.loc"}`, true, false, false},
		{"light value of a module", metricValue, "light", "n", `{"scope":"module","metric":"module.fan_in"}`, false, true, false},
		{"span", codeSpan, "last", "n", `{}`, false, false, false},
		{"earlier finding", findingCandidate, "earlier", "n", `{}`, false, true, false},
		{"earlier finding in detail", findingCandidate, "earlier", "shown", `{}`, true, false, false},
		{"last finding", findingCandidate, "last", "n", `{}`, true, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := &note.Note{ID: tt.id, Kind: tt.kind, Frame: tt.frame, Payload: []byte(tt.payload), Attachment: "hash"}
			starts, err := r.starts(n)
			if err != nil {
				t.Fatal(err)
			}
			envelope, err := r.envelope(n)
			if err != nil {
				t.Fatal(err)
			}
			if attaches := r.attaches(n); starts != tt.starts || envelope != tt.envelope || attaches != tt.attaches {
				t.Errorf("starts %v, envelope %v, attaches %v", starts, envelope, attaches)
			}
		})
	}
}
