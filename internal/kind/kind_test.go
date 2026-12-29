package kind_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/jsonl"
	"github.com/Project-Checky/Checky/internal/kind"
)

// declaredKind is one entry of testdata/kinds.json: the registry as the first version of Checky declared it.
type declaredKind struct {
	Kind             string          `json:"kind"`
	Levels           []int           `json:"levels"`
	TimeModel        kind.TimeModel  `json:"time_model"`
	Stage            int             `json:"stage"`
	Description      string          `json:"description"`
	Version          int             `json:"version"`
	HalfLifeDays     float64         `json:"half_life_days"`
	Weight           float64         `json:"weight"`
	NeedsLocator     bool            `json:"needs_locator"`
	Export           bool            `json:"export"`
	ExportAttachment bool            `json:"export_attachment"`
	TextFields       []string        `json:"text_fields"`
	TextTrees        []string        `json:"text_trees"`
	CitationFields   []string        `json:"citation_fields"`
	ReferenceFields  []string        `json:"reference_fields"`
	Fields           []declaredField `json:"fields"`
}

type declaredField struct {
	Name     string         `json:"name"`
	Key      string         `json:"key"`
	Required bool           `json:"required"`
	Nullable bool           `json:"nullable"`
	Default  jsontext.Value `json:"default"`
	Enum     []string       `json:"enum"`
}

func readDeclared(t *testing.T) []declaredKind {
	t.Helper()
	data, err := os.ReadFile("testdata/kinds.json")
	if err != nil {
		t.Fatal(err)
	}
	var kinds []declaredKind
	if err := json.Unmarshal(data, &kinds); err != nil {
		t.Fatal(err)
	}
	return kinds
}

func TestRegistryMatchesTheDeclaration(t *testing.T) {
	t.Parallel()
	declared := readDeclared(t)
	if len(declared) != 55 || len(kind.All()) != 55 {
		t.Fatalf("%d kinds declared, %d registered, want 55", len(declared), len(kind.All()))
	}
	for i, want := range declared {
		t.Run(want.Kind, func(t *testing.T) {
			t.Parallel()
			spec, ok := kind.Lookup(want.Kind)
			if !ok || kind.All()[i] != spec {
				t.Fatalf("not registered, or not in order")
			}
			got := declaredKind{
				Kind: spec.Kind, Levels: spec.Levels, TimeModel: spec.TimeModel, Stage: spec.Stage,
				Description: spec.Description, Version: spec.Version, HalfLifeDays: spec.HalfLifeDays, Weight: spec.Weight,
				NeedsLocator: spec.NeedsLocator, Export: !spec.OnlyLinked, ExportAttachment: spec.ExportAttachment,
				TextFields: spec.TextFields, TextTrees: spec.TextTrees, CitationFields: spec.CitationFields,
				ReferenceFields: spec.ReferenceFields,
			}
			for _, f := range spec.Fields() {
				got.Fields = append(got.Fields, declaredField{Name: f.Name, Key: f.Key, Required: f.Required, Nullable: f.Nullable, Enum: f.Enum})
			}
			ignoreDefaults := cmpopts.IgnoreFields(declaredField{}, "Default")
			if diff := cmp.Diff(want, got, cmpopts.EquateEmpty(), ignoreDefaults); diff != "" {
				t.Error(diff)
			}
		})
	}
	if _, ok := kind.Lookup("nope"); ok {
		t.Error("an unknown kind was found")
	}
}

// A changed audience can publish what people wrote, so the kinds that are not public are written down here once more.
func TestWhoMaySeeWhat(t *testing.T) {
	t.Parallel()
	hidden := map[string]kind.Audience{
		"question": kind.Private, "answer": kind.Private, "persona": kind.Private,
		"github.comment": kind.BoardOnly, "github.discussion": kind.BoardOnly, "comment.tone": kind.BoardOnly,
	}
	for _, spec := range kind.All() {
		want, listed := hidden[spec.Kind]
		if !listed {
			want = kind.Public
		}
		if spec.Audience != want || kind.AudienceOf(spec.Kind) != want {
			t.Errorf("%s has the audience %d, want %d", spec.Kind, spec.Audience, want)
		}
	}
	if kind.AudienceOf("nope") != kind.BoardOnly {
		t.Error("an unknown kind can be seen")
	}
}

// A payload with the required fields alone gets the declared default of every other field.
func TestMissingFieldsGetTheirDefault(t *testing.T) {
	t.Parallel()
	small := smallestPayloads(t)
	for _, want := range readDeclared(t) {
		t.Run(want.Kind, func(t *testing.T) {
			t.Parallel()
			payload := make(map[string]jsontext.Value)
			expected := make(map[string]jsontext.Value)
			for _, f := range want.Fields {
				if f.Required {
					payload[f.Key] = small[want.Kind][f.Key]
					expected[f.Key] = payload[f.Key]
				} else {
					expected[f.Key] = f.Default
				}
			}
			spec, _ := kind.Lookup(want.Kind)
			got, err := spec.Normalize(payload)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(string(mustCanon(t, expected)), string(got)); diff != "" {
				t.Error(diff)
			}
			for _, f := range want.Fields { // and without one of the required fields it is refused
				if !f.Required {
					continue
				}
				value := payload[f.Key]
				delete(payload, f.Key)
				_, err := spec.Normalize(payload)
				var refused *kind.PayloadError
				if !errors.As(err, &refused) || refused.Path != f.Key || refused.Reason != "Field required" {
					t.Errorf("without %s: %v", f.Key, err)
				}
				payload[f.Key] = value
			}
		})
	}
}

// sample is one line of testdata/payloads.jsonl: a payload as a thinker wrote it, when it differs from want, and as
// the write gate stored it.
type sample struct {
	Kind string         `json:"kind"`
	Raw  jsontext.Value `json:"raw"`
	Want jsontext.Value `json:"want"`
}

// readSamples reads the payloads of a full run on the example repository. CHECKY_KIND_SAMPLES names a larger file
// of the same form, to check every payload of a real board.
func readSamples(t *testing.T) []sample {
	t.Helper()
	path := os.Getenv("CHECKY_KIND_SAMPLES")
	if path == "" {
		path = "testdata/payloads.jsonl"
	}
	samples, err := jsonl.Read[sample](path)
	if err != nil || len(samples) == 0 {
		t.Fatalf("%d samples, %v", len(samples), err)
	}
	return samples
}

func smallestPayloads(t *testing.T) map[string]map[string]jsontext.Value {
	t.Helper()
	small := make(map[string]map[string]jsontext.Value)
	for _, s := range readSamples(t) {
		if small[s.Kind] != nil {
			continue
		}
		var fields map[string]jsontext.Value
		if err := json.Unmarshal(s.Want, &fields); err != nil {
			t.Fatal(err)
		}
		small[s.Kind] = fields
	}
	return small
}

func mustCanon(t *testing.T, v any) []byte {
	t.Helper()
	out, err := canon.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSamplesSurvive(t *testing.T) {
	t.Parallel()
	covered := make(map[string]bool)
	for i, s := range readSamples(t) {
		spec, ok := kind.Lookup(s.Kind)
		if !ok {
			t.Fatalf("sample %d has the unknown kind %s", i, s.Kind)
		}
		covered[s.Kind] = true
		want := string(mustCanon(t, s.Want))
		raw := s.Raw
		if raw == nil {
			raw = s.Want
		}
		got, err := spec.Normalize(raw)
		if err != nil {
			t.Errorf("%s, sample %d: %v", s.Kind, i, err)
			continue
		}
		if string(got) != want {
			t.Errorf("%s, sample %d, from JSON:\n%s", s.Kind, i, cmp.Diff(want, string(got)))
		}
		payload, err := roundTrip(s.Kind, s.Want)
		if err != nil {
			t.Errorf("%s, sample %d: %v", s.Kind, i, err)
			continue
		}
		if got, err := spec.Normalize(payload); err != nil || string(got) != want {
			t.Errorf("%s, sample %d, through the struct: %v\n%s", s.Kind, i, err, cmp.Diff(want, string(got)))
		}
	}
	if len(covered) != 55 {
		t.Errorf("the samples cover %d kinds", len(covered))
	}
}

func TestNormalizeRefuses(t *testing.T) {
	t.Parallel()
	judgment := kind.Judgment{Finding: "n_1", Verdict: kind.JudgmentConfirmed, Confidence: "high", Evidence: []kind.EvidenceRef{{Note: "n_2"}}}
	without := judgment
	without.Evidence = nil
	for _, tt := range []struct {
		name, kind string
		payload    any
		want       string
	}{
		{"no payload", "judgment", nil, "the payload is missing"},
		{"nil struct", "judgment", (*kind.Judgment)(nil), "the payload is missing"},
		{"struct of another kind", "topic", judgment, "a payload of kind topic is a kind.Topic, not a kind.Judgment"},
		{"no evidence", "judgment", without, "evidence: List should have at least 1 item after validation, not 0"},
		{"no evidence in JSON", "judgment", jsontext.Value(`{"finding":"n","verdict":"confirmed","claim":"c","impact":"i","action":"a","confidence":"high","evidence":[]}`),
			"evidence: List should have at least 1 item after validation, not 0"},
		{"evidence without a note", "judgment", jsontext.Value(`{"finding":"n","verdict":"confirmed","claim":"c","impact":"i","action":"a","confidence":"high","evidence":[{"note":"n"},{}]}`),
			"evidence.1.note: Field required"},
		{"null", "judgment", jsontext.Value(`{"finding":"n","verdict":"confirmed","claim":"c","impact":null}`), "impact: Input should be a valid string"},
		{"probability above 1", "finding.triage", kind.FindingTriage{Finding: "n", Plausible: 1.5}, "plausible: Input should be less than or equal to 1"},
		{"severity 0", "finding.triage", kind.FindingTriage{Finding: "n", SeverityScore: new(0.0)}, "severity_score: Input should be greater than or equal to 1"},
		{"text for a number", "persona", map[string]any{"persona_id": "cto", "title": "CTO", "implicit_question": "?", "top_n": "many"}, "top_n: Input should be a valid integer"},
		{"fraction for a whole number", "persona", map[string]any{"persona_id": "cto", "title": "CTO", "implicit_question": "?", "levels": []any{1, 2.5}}, "levels.1: Input should be a valid integer"},
		{"number for a text", "persona", map[string]any{"persona_id": "cto", "title": 1}, "title: Input should be a valid string"},
		{"wrong further field", "persona", map[string]any{"persona_id": "cto", "title": "CTO", "implicit_question": "?", "wants": "all"}, "wants: Input should be a valid list"},
		{"no object", "persona", jsontext.Value(`[1]`), "Input should be a valid dictionary"},
		{"no JSON", "persona", []byte(`{`), "unexpected EOF"},
		{"not a number", "drift.item", kind.DriftItem{Magnitude: math.NaN()}, "magnitude"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			spec, ok := kind.Lookup(tt.kind)
			if !ok {
				t.Fatal("unknown kind")
			}
			got, err := spec.Normalize(tt.payload)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %s, %v, want an error with %q", got, err, tt.want)
			}
		})
	}
}

func TestFreeFieldsStay(t *testing.T) {
	t.Parallel()
	const text = `{"adr":"0001","approximation":"","description":"","origin":"documented","owner":{"b":1,"a":[null]},"params":{"depth":3,"from":"a","to":"b"},` +
		`"rule_id":"r","source_path":null,"title":"t","type":"forbidden_dependency"}`
	rule, err := kind.Decode[kind.Rule]([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	if rule.Params.From != "a" || string(rule.Params.Extra["depth"]) != "3" || *rule.ADR != "0001" {
		t.Errorf("got %+v", rule)
	}
	spec, _ := kind.Lookup("rule")
	for _, payload := range []any{rule, &rule, jsontext.Value(text)} {
		got, err := spec.Normalize(payload)
		if want := string(mustCanon(t, jsontext.Value(text))); err != nil || string(got) != want {
			t.Errorf("%T: %v\n%s", payload, err, cmp.Diff(want, string(got)))
		}
	}
}

func TestDefaultsOfAStruct(t *testing.T) {
	t.Parallel()
	question := kind.New[kind.Question]()
	if question.Persona != "cto" || question.Intent != "question" {
		t.Errorf("New: %+v", question)
	}
	review, err := kind.Decode[kind.PullReview]([]byte(`{"number":1}`))
	if err != nil || !review.ReviewsComplete || review.AuthorType != kind.AuthorUser {
		t.Errorf("Decode: %+v, %v", review, err)
	}
	if _, err := kind.Decode[kind.PullReview]([]byte(`{"number":"one"}`)); err == nil || err.Error() != "number: Input should be a valid integer" {
		t.Errorf("Decode of a wrong type: %v", err)
	}
}

func TestOptional(t *testing.T) {
	t.Parallel()
	type holder struct {
		A kind.Optional[int] `json:"a,omitzero"`
	}
	for text, want := range map[string]kind.Optional[int]{
		`{}`: {}, `{"a":null}`: kind.Null[int](), `{"a":0}`: kind.Some(0), `{"a":5}`: kind.SomeOrNull(new(5)),
	} {
		var got holder
		if err := json.Unmarshal([]byte(text), &got); err != nil || got.A != want {
			t.Errorf("%s: got %+v, %v", text, got, err)
		}
		if back := string(mustCanon(t, got)); back != text {
			t.Errorf("%s came back as %s", text, back)
		}
	}
	if value, ok := kind.Null[int]().Get(); ok || value != 0 || kind.Null[int]().Pointer() != nil || kind.Null[int]().Or(7) != 7 {
		t.Error("null has a value")
	}
	if *kind.Some(3).Pointer() != 3 || kind.Some(3).Or(7) != 3 {
		t.Error("the value is lost")
	}
}

func TestObject(t *testing.T) {
	t.Parallel()
	written := kind.ObjectOf(kind.HubMeasures{FanIn: 3, EdgeConfidence: kind.EdgeConfidence{FileEdges: new(4), HeuristicFileEdges: new(0)}})
	text := mustCanon(t, written)
	const want = `{"fan_in":3,"fan_in_cut":0,"fan_out":0,"fan_out_cut":0,"file_edges":4,"heuristic_file_edges":0,"percentile":0}`
	if string(text) != want {
		t.Errorf("got %s", text)
	}
	var read kind.Object
	if err := json.Unmarshal(text, &read); err != nil {
		t.Fatal(err)
	}
	for _, o := range []kind.Object{written, read} {
		edges, err := kind.DecodeObject[kind.EdgeConfidence](o)
		if err != nil || *edges.FileEdges != 4 || *edges.HeuristicFileEdges != 0 {
			t.Errorf("got %+v, %v", edges, err)
		}
	}
	if edges, err := kind.DecodeObject[kind.EdgeConfidence](kind.Object{}); err != nil || edges.FileEdges != nil {
		t.Errorf("the empty object: %+v, %v", edges, err)
	}
	if err := json.Unmarshal([]byte(`[1]`), &read); err == nil {
		t.Error("a list was read as an object")
	}
	if _, err := kind.ObjectOf(math.NaN()).JSON(); err == nil {
		t.Error("NaN was encoded")
	}
}

func TestTheDraftOfAReviewStaysAsItIs(t *testing.T) {
	t.Parallel()
	const line = `{"adr_id":"a","alternatives":"","at":"now","comment":"","draft":{"title":"T","votes":3},"ground":"","in_force":true,"line":4,"reason":"","refs":null,"reviewer":"Ada","verdict":"confirmed"}`
	review, err := kind.Decode[kind.ADRReview]([]byte(line))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(mustCanon(t, review)); got != line {
		t.Error(cmp.Diff(line, got))
	}
	draft, err := kind.DecodeObject[kind.ADRDraft](review.Draft)
	if err != nil || draft.Title != "T" || !draft.Kind.IsZero() || string(draft.Extra["votes"]) != "3" {
		t.Errorf("got %+v, %v", draft, err)
	}
	if refs, err := kind.DecodeObject[kind.ADRRefs](review.Refs); err != nil || refs.PRs != nil {
		t.Errorf("got %+v, %v", refs, err)
	}
}

func TestTuples(t *testing.T) {
	t.Parallel()
	const text = `{"pairs":[["a","b",5,0.7143]]}`
	table := kind.CochangeTable{Pairs: []kind.CochangePair{{A: "a", B: "b", Shared: 5, Share: 0.7143}}}
	if got := string(mustCanon(t, table)); got != text {
		t.Errorf("got %s", got)
	}
	var read kind.CochangeTable
	if err := json.Unmarshal([]byte(text), &read); err != nil || !slices.Equal(read.Pairs, table.Pairs) {
		t.Errorf("got %+v, %v", read, err)
	}
	var files kind.CommitFiles
	if err := json.Unmarshal([]byte(`{"remaining_files":[["a.go",1,2]]}`), &files); err != nil || files.Remaining[0] != (kind.FileStat{Path: "a.go", Added: 1, Deleted: 2}) {
		t.Errorf("got %+v, %v", files, err)
	}
	if err := json.Unmarshal([]byte(`{"remaining_files":[["a.go",1]]}`), &files); err == nil {
		t.Error("a short list was read")
	}
	edge := kind.FileEdge{1, 2, 30, 1}
	if edge.Src() != 1 || edge.Dst() != 2 || edge.Line() != 30 || !edge.Heuristic() {
		t.Errorf("got %v", edge)
	}
}
