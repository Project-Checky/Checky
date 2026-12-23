package recordedtest

import (
	"bytes"
	"compress/gzip"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/jsonschema"
	"github.com/Project-Checky/Checky/internal/note"
)

func golden(t *testing.T, example string, variant Variant) *Recording {
	t.Helper()
	rec, err := ReadGolden(example, variant)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// copyOf returns a copy whose runs, notes and requests can be replaced.
func copyOf(rec *Recording) *Recording {
	c := *rec
	c.Runs, c.Requests = slices.Clone(rec.Runs), slices.Clone(rec.Requests)
	c.Notes, c.Attachments = maps.Clone(rec.Notes), maps.Clone(rec.Attachments)
	return &c
}

// runOf returns the last run of a thinker, which has output.
func runOf(t *testing.T, rec *Recording, thinker string) *Run {
	t.Helper()
	for i := len(rec.Runs) - 1; i >= 0; i-- {
		if rec.Runs[i].Thinker == thinker && len(rec.Runs[i].OutputIDs) > 0 {
			return &rec.Runs[i]
		}
	}
	t.Fatalf("%s wrote nothing", thinker)
	return nil
}

// Every sort of difference must be found: a comparison that finds nothing looks like equal rounds.
func TestDiffFindsEachDifference(t *testing.T) {
	t.Parallel()
	recorded := golden(t, "bazaar", Round2)
	if found := Diff(recorded, copyOf(recorded)); len(found) > 0 {
		t.Fatalf("equal recordings differ: %s", Report(found, 5))
	}
	// change replaces the first note of a run by a changed copy with another id
	change := func(t *testing.T, rec *Recording, thinker string, edit func(*note.Note)) {
		run := runOf(t, rec, thinker)
		n := *rec.Notes[run.OutputIDs[0]]
		edit(&n)
		id, err := n.ComputeID()
		if err != nil {
			t.Fatal(err)
		}
		run.OutputIDs = slices.Clone(run.OutputIDs)
		delete(rec.Notes, n.ID)
		run.OutputIDs[0], n.ID = id, id
		rec.Notes[id] = &n
	}
	t.Run("a changed note is one difference", func(t *testing.T) {
		t.Parallel()
		played := copyOf(recorded)
		change(t, played, "adr.retro", func(n *note.Note) { n.Summary += " indeed" })
		run := runOf(t, played, "adr.retro")
		run.Relations = slices.Clone(run.Relations)
		old := without(runOf(t, recorded, "adr.retro").OutputIDs, run.OutputIDs)[0]
		for i, rel := range run.Relations {
			if rel.Src == old {
				run.Relations[i].Src = run.OutputIDs[0]
			}
		}
		if found := DiffRuns(recorded, played); len(found) != 2 { // the numbers and the note, but no relation
			t.Errorf("%d differences:\n%s", len(found), Report(found, 9))
		}
	})
	for name, test := range map[string]struct {
		edit func(*testing.T, *Recording)
		want []string
	}{
		"text of a note": {
			func(t *testing.T, rec *Recording) {
				change(t, rec, "adr.retro", func(n *note.Note) { n.Summary += " indeed" })
			},
			[]string{
				"adr.retro in repo, run 2, missing adr.occasion n_", "the closest new one", "indeed", `"summary"`,
			},
		},
		"field of a payload": {
			func(t *testing.T, rec *Recording) {
				change(t, rec, "metric.change", func(n *note.Note) {
					n.Payload = jsontext.Value(strings.Replace(string(n.Payload), `"unit":"`, `"unit":"xx`, 1))
				})
			},
			[]string{"metric.change in ", "missing metric.value", `"unit"`, "xx"},
		},
		"level, which is not in the id": {
			func(t *testing.T, rec *Recording) {
				id := runOf(t, rec, "metric.change").OutputIDs[0]
				n := *rec.Notes[id]
				n.Level++
				rec.Notes[id] = &n
			},
			[]string{"has its id, but not its content", `"level"`},
		},
		"attachment, which is not in the id": {
			func(_ *testing.T, rec *Recording) {
				i := slices.IndexFunc(rec.Runs, func(r Run) bool { return r.Current && r.Thinker == "history.churn" })
				id := rec.Runs[i].OutputIDs[0]
				n := *rec.Notes[id]
				rec.Attachments["other"] = jsontext.Value(`{"files":{}}`)
				n.Attachment = "other"
				rec.Notes[id] = &n
			},
			[]string{"history.churn in ", "its attachment:", `"files"`},
		},
		"a note less": {
			func(t *testing.T, rec *Recording) {
				run := runOf(t, rec, "tone.comment")
				run.OutputIDs = run.OutputIDs[1:]
			},
			[]string{"tone.comment in repo", "1 of", "missing, 0 new", "nothing like it is new"},
		},
		"relation": {
			func(t *testing.T, rec *Recording) {
				run := runOf(t, rec, "adr.retro")
				run.Relations = slices.Clone(run.Relations)
				run.Relations[0].Selector = "a->b"
			},
			[]string{"relations: 1 missing, 1 new", "a->b"},
		},
		"status": {
			func(t *testing.T, rec *Recording) { runOf(t, rec, "adr.retro").Status = "partial" },
			[]string{"adr.retro in repo, run 2, the run:", "partial"},
		},
		"number of input notes": {
			func(t *testing.T, rec *Recording) { runOf(t, rec, "adr.retro").InputCount++ },
			[]string{"adr.retro in repo, run 2, the run:", "Inputs"},
		},
		"refused item": {
			func(t *testing.T, rec *Recording) {
				runOf(t, rec, "adr.retro").Rejected = []note.Rejection{{What: "note", Reason: "for a test"}}
			},
			[]string{"for a test"},
		},
		"a run less": {
			func(_ *testing.T, rec *Recording) { rec.Runs = rec.Runs[1:] },
			[]string{"feed.ci in repo: 2 recorded runs, 1 now", "order of the runs: run 1 was"},
		},
		"order of the runs": {
			func(_ *testing.T, rec *Recording) { rec.Runs[0], rec.Runs[1] = rec.Runs[1], rec.Runs[0] },
			[]string{"order of the runs: run 1 was"},
		},
		"note of an earlier round": {
			func(_ *testing.T, rec *Recording) { delete(rec.Notes, rec.replaced()[0]) },
			[]string{"no longer current: 1 missing, 0 new"},
		},
		"prompt": {
			func(_ *testing.T, rec *Recording) {
				i := slices.IndexFunc(rec.Requests, func(r Request) bool { return r.Call == "claude" })
				rec.Requests[i].User += "!"
			},
			[]string{"request 1, recorded in", "User"},
		},
		"order of a schema": {
			func(t *testing.T, rec *Recording) {
				i := slices.IndexFunc(rec.Requests, func(r Request) bool { return r.Call == "claude" })
				var schema jsonschema.Schema
				if err := json.Unmarshal(rec.Requests[i].Schema, &schema); err != nil {
					t.Fatal(err)
				}
				slices.Reverse(schema.Properties)
				reversed, err := json.Marshal(&schema)
				if err != nil {
					t.Fatal(err)
				}
				rec.Requests[i].Schema = reversed
			},
			[]string{"request 1, recorded in", "Schema"},
		},
		"answer": {
			func(_ *testing.T, rec *Recording) { rec.Requests[0].Answer = jsontext.Value(`{"tone":1}`) },
			[]string{"the same request, but another answer"},
		},
		"a request less": {
			func(_ *testing.T, rec *Recording) { rec.Requests = rec.Requests[:len(rec.Requests)-1] },
			[]string{"recorded requests to the models"},
		},
		"problem of the round": {
			func(_ *testing.T, rec *Recording) { rec.Problems = []string{"round 1 did not settle"} },
			[]string{"round 1 did not settle"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			played := copyOf(recorded)
			test.edit(t, played)
			report := Report(Diff(recorded, played), 100)
			for _, want := range test.want {
				if !strings.Contains(report, want) {
					t.Errorf("the report lacks %q:\n%s", want, report)
				}
			}
		})
	}
}

func TestOfKeepsOneThinkerInSomeFrames(t *testing.T) {
	t.Parallel()
	rec := golden(t, "bazaar", Fake)
	i := slices.IndexFunc(rec.Requests, func(r Request) bool { return r.Thinker == "classify.drift" })
	frame := rec.Requests[i].Frame
	part := rec.Of("classify.drift", frame)
	if len(part.Runs) != 1 || len(part.Requests) == 0 {
		t.Fatalf("got %d runs and %d requests", len(part.Runs), len(part.Requests))
	}
	for _, r := range part.Requests {
		if r.Thinker != "classify.drift" || r.Frame != frame {
			t.Errorf("a request of %s in %s", r.Thinker, r.Frame)
		}
	}
	if all := rec.Of("classify.drift"); len(all.Runs) != 3 || len(all.Requests) != 32 {
		t.Errorf("got %d runs and %d requests in all frames", len(all.Runs), len(all.Requests))
	}
}

func TestTheRecorderWritesRequestsAsTestdataHasThem(t *testing.T) {
	t.Parallel()
	g := &Recorder{Gateway: llm.Fake{}, RefuseEvery: 2}
	_, err := g.Jev(t.Context(), llm.JevRequest{
		Purpose: "a.jev", State: map[string]any{"share": 3.0},
		Questions: []llm.Question{{Name: "ok", Type: llm.Noul, Instructions: "Is it?"}},
		Fake:      func() any { return map[string]any{"ok": llm.NoulAnswer{Noul: 1}} },
	})
	if err != nil {
		t.Fatal(err)
	}
	claude := llm.ClaudeRequest{
		Purpose: "a.claude", User: "Why?", Schema: jsonschema.Object(jsonschema.Prop("b", jsonschema.Scalar("string")), jsonschema.Prop("a", jsonschema.Scalar("string"))),
		Fake: func() any { return map[string]any{"b": "1", "a": "2"} },
	}
	if _, err := g.Claude(t.Context(), claude); err == nil {
		t.Error("the second request was not refused")
	}
	if _, err := g.Claude(t.Context(), claude); err != nil {
		t.Error(err)
	}
	schema := jsontext.Value(`{"type": "object", "additionalProperties": false, "required": ["b", "a"], ` +
		`"properties": {"b": {"type": "string"}, "a": {"type": "string"}}}`)
	recorded := []Request{
		{
			Thinker: "a.jev", Frame: "repo", Call: "jev", State: jsontext.Value(`{"share": 3.0}`),
			Questions: jsontext.Value(`{"ok": {"type": "noul", "instructions": "Is it?"}}`), Answer: jsontext.Value(`{"ok": {"noul": 1.0}}`),
		},
		{Thinker: "a.claude", Frame: "repo", Call: "claude", User: "Why?", MaxTokens: 2000, Schema: schema, Error: "ModelRefused: refused"},
		{Thinker: "a.claude", Frame: "repo", Call: "claude", User: "Why?", MaxTokens: 2000, Schema: schema, Answer: jsontext.Value(`{"a": "2", "b": "1"}`)},
	}
	if found := DiffRequests(recorded, g.Requests()); len(found) > 0 {
		t.Error(Report(found, 10))
	}
}

func TestDiffExport(t *testing.T) {
	t.Parallel()
	recorded, err := ReadExport("shop", Fake)
	if err != nil {
		t.Fatal(err)
	}
	results := t.TempDir()
	for path, text := range recorded {
		text = strings.ReplaceAll(strings.ReplaceAll(text, "<round 1>", firstRound), `"export_code": "<code>"`, `"export_code":"0123"`)
		data := []byte(text)
		if strings.HasSuffix(path, ".gz") {
			data = zipped(t, data)
		}
		target := filepath.Join(results, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	found, err := DiffExport(recorded, results)
	if err != nil || len(found) > 0 {
		t.Fatalf("the same export differs: %v %s", err, Report(found, 5))
	}

	changed := maps.Clone(recorded)
	changed["index.json"] = strings.Replace(changed["index.json"], "Shop", "Laden", 1)
	changed["shop/gone.json"] = "{}"
	delete(changed, "shop/manifest.json")
	found, err = DiffExport(changed, results)
	if err != nil {
		t.Fatal(err)
	}
	report := Report(found, 10)
	for _, want := range []string{"missing file shop/gone.json", "new file shop/manifest.json", "file index.json:", "Laden"} {
		if !strings.Contains(report, want) {
			t.Errorf("the report lacks %q:\n%s", want, report)
		}
	}
	if len(found) != 3 {
		t.Errorf("%d differences, want 3:\n%s", len(found), report)
	}
}

func zipped(t *testing.T, data []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
