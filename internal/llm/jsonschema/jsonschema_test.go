package jsonschema_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/Project-Checky/Checky/internal/llm/jsonschema"
)

func readVectors(t *testing.T, name string, v any) {
	t.Helper()
	data, err := os.ReadFile("../../../testdata/vectors/" + name)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatal(err)
	}
}

func encode(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// The transformed schemas are compared through the Go type, which fixes the order of the keywords and keeps the order
// of the properties.
func TestForClaudeAsInTheReference(t *testing.T) {
	t.Parallel()
	var vectors []struct {
		From  string             `json:"from"`
		In    *jsonschema.Schema `json:"in"`
		Out   *jsonschema.Schema `json:"out"`
		Error string             `json:"error"`
	}
	readVectors(t, "schemas.json", &vectors)
	if len(vectors) == 0 {
		t.Fatal("no vectors")
	}
	for i, tt := range vectors {
		t.Run(fmt.Sprintf("%d %s", i, tt.From), func(t *testing.T) {
			t.Parallel()
			before := encode(t, tt.In)
			got, err := tt.In.ForClaude()
			if (err != nil) != (tt.Error != "") {
				t.Fatalf("error %v, want %q", err, tt.Error)
			}
			if err != nil {
				return
			}
			if got, want := encode(t, got), encode(t, tt.Out); got != want {
				t.Errorf("got  %s\nwant %s", got, want)
			}
			if encode(t, tt.In) != before {
				t.Error("the schema was changed")
			}
		})
	}
}

// Every keyword of the reference schemas must survive the Go type, or the comparison above would miss it.
func TestSchemaKeepsEveryKeyword(t *testing.T) {
	t.Parallel()
	var raw []map[string]jsontext.Value
	readVectors(t, "schemas.json", &raw)
	for _, vector := range raw {
		for _, side := range []string{"in", "out"} {
			value, ok := vector[side]
			if !ok {
				continue
			}
			var schema jsonschema.Schema
			if err := json.Unmarshal(value, &schema); err != nil {
				t.Fatal(err)
			}
			got, want := jsontext.Value(encode(t, &schema)), value.Clone()
			if err := got.Canonicalize(); err != nil {
				t.Fatal(err)
			}
			if err := want.Canonicalize(); err != nil {
				t.Fatal(err)
			}
			if string(got) != string(want) {
				t.Errorf("got  %s\nwant %s", got, want)
			}
		}
	}
}

func TestValidateAsInTheReference(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../../testdata/vectors/answers.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors struct {
		Validate []struct {
			Value  jsontext.Value     `json:"value"`
			Schema *jsonschema.Schema `json:"schema"`
			Out    string             `json:"out"`
		} `json:"validate"`
	}
	if err := json.Unmarshal(withoutNaN(data), &vectors); err != nil {
		t.Fatal(err)
	}
	for _, tt := range vectors.Validate {
		if got := problem(tt.Schema.Validate(tt.Value)); got != tt.Out {
			t.Errorf("%s: got %q, want %q", tt.Value, got, tt.Out)
		}
	}
}

// withoutNaN makes the reference file valid JSON: it holds NaN and Infinity, which no JSON has.
func withoutNaN(data []byte) []byte {
	return regexp.MustCompile(`: (NaN|Infinity)`).ReplaceAll(data, []byte(`: "$1"`))
}

func problem(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func TestValidate(t *testing.T) {
	t.Parallel()
	five, one := 5, 1
	low, high := 0.5, 2.0
	text := jsonschema.Scalar("string")
	text.MaxLength = &five
	list := jsonschema.Array(jsonschema.Scalar("integer"))
	list.MaxItems = &one
	number := jsonschema.Scalar("number")
	number.Minimum, number.Maximum = &low, &high
	open := jsonschema.Object()
	open.AdditionalProperties = &jsonschema.Additional{Schema: text}
	for _, tt := range []struct {
		schema *jsonschema.Schema
		value  string
		want   string
	}{
		{text, `"Größe"`, ""}, // characters, not bytes
		{text, `"Größen"`, "$ is longer than 5 characters"},
		{list, `[1.0]`, ""}, // a whole number is an integer however it is written
		{list, `[1.5]`, "$[0] must be of type integer"},
		{list, `[1,2]`, "$ has more than 1 items"},
		{number, `0.4`, "$ is below 0.5"},
		{number, `3`, "$ is above 2"},
		{open, `{"a":"b"}`, ""},
		{open, `{"a":1}`, "$.a must be of type string"},
		{jsonschema.Nullable(text), `null`, ""},
		{jsonschema.Enum(), `"a"`, "$ must be one of []"},
		{&jsonschema.Schema{Enum: []any{1, true, nil, "it's"}}, `1`, ""},
		{&jsonschema.Schema{Enum: []any{1, true, nil, "it's"}}, `2`, `$ must be one of [1, True, None, "it's"]`},
		{&jsonschema.Schema{Const: "x"}, `"y"`, "$ must be 'x'"},
		{&jsonschema.Schema{Type: jsonschema.Types{"string", "null"}}, `1`, "$ must be of type string or null"},
		{&jsonschema.Schema{AllOf: []*jsonschema.Schema{text}}, `1`, "$ must be of type string"},
		{&jsonschema.Schema{Ref: "#/$defs/no"}, `1`, "the schema of $ names #/$defs/no, which does not exist"},
		{text, `{`, "the answer is not JSON"},
		{jsonschema.Object(jsonschema.Prop("a", text)), `{"a":1,"a":"b"}`, ""}, // the last one counts
	} {
		if got := problem(tt.schema.Validate(jsontext.Value(tt.value))); got != tt.want {
			t.Errorf("%s against %s: got %q, want %q", tt.value, encode(t, tt.schema), got, tt.want)
		}
	}
}
