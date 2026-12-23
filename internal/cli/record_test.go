package cli_test

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "record in testdata/cli what the commands do now, where the comparison finds a difference")

// record puts what the commands did in the place of what a file has recorded. Only the steps with a difference change.
func record(t *testing.T, file string, cases []transcript) {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	fresh := make(map[string][]step)
	for _, spec := range cases {
		if slices.ContainsFunc(spec.Steps, func(s step) bool { return s.fresh != nil }) {
			fresh[spec.Name] = spec.Steps
		}
	}
	if len(fresh) == 0 {
		return
	}
	var out bytes.Buffer
	for line := range bytes.Lines(data) { // one line is one case
		text := bytes.TrimRight(line, ",\n")
		var spec transcript
		if !bytes.HasPrefix(text, []byte(`{"name"`)) || json.Unmarshal(text, &spec) != nil || fresh[spec.Name] == nil {
			out.Write(line)
			continue
		}
		recorded, err := withOutcomes(text, fresh[spec.Name])
		if err != nil {
			t.Fatalf("%s: %v", spec.Name, err)
		}
		out.Write(append(recorded, line[len(text):]...))
	}
	if err := os.WriteFile(file, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

// withOutcomes changes the steps of a case and leaves every other field and the order of the fields as they are.
func withOutcomes(text jsontext.Value, steps []step) (jsontext.Value, error) {
	text, err := replaced(text, "steps", func(list jsontext.Value) (jsontext.Value, error) {
		var items []jsontext.Value
		if err := json.Unmarshal(list, &items); err != nil {
			return nil, err
		}
		for i, s := range steps {
			if s.fresh == nil {
				continue
			}
			var err error
			items[i], err = replaced(items[i], "want", func(jsontext.Value) (jsontext.Value, error) {
				return s.fresh.recorded(s.Want)
			})
			if err != nil {
				return nil, err
			}
		}
		return marshalPlain(items)
	})
	if err != nil {
		return nil, err
	}
	err = text.Format(jsontext.Multiline(false), jsontext.SpaceAfterColon(true), jsontext.SpaceAfterComma(true), jsontext.PreserveRawStrings(true))
	return text, err
}

// recorded returns an outcome as it stands in a file, without the fields that have nothing to say. The names of a help
// text are those of the old recording that are still there, and all of its options.
func (o outcome) recorded(old outcome) (jsontext.Value, error) {
	fields := map[string]any{"exit": o.Exit, "stderr": o.Stderr}
	if old.Help == nil {
		fields["stdout"] = o.Stdout
	} else {
		fields["help"] = helpOf(old.Help, o.Stdout)
	}
	for name, value := range map[string]any{"files": o.Files, "removed": o.Removed, "content": o.Content, "boards": o.Boards, "clones": o.Clones} {
		if text := canonicalOf(value); text != "{}" && text != "[]" && text != "null" {
			fields[name] = value
		}
	}
	return marshalPlain(fields)
}

func helpOf(old map[string][]string, stdout []any) map[string][]string {
	var text strings.Builder
	for _, line := range stdout {
		fmt.Fprintln(&text, line)
	}
	help := map[string][]string{"options": {}}
	for _, match := range listed.FindAllStringSubmatch(text.String(), -1) {
		help["options"] = append(help["options"], match[1])
	}
	slices.Sort(help["options"])
	for _, what := range []string{"arguments", "commands"} {
		for _, name := range old[what] {
			if namedInHelp(text.String(), name) {
				help[what] = append(help[what], name)
			}
		}
	}
	return help
}

// replaced returns an object with another value for one of its fields.
func replaced(object jsontext.Value, name string, change func(jsontext.Value) (jsontext.Value, error)) (jsontext.Value, error) {
	in, out := jsontext.NewDecoder(bytes.NewReader(object)), new(bytes.Buffer)
	if _, err := in.ReadToken(); err != nil { // {
		return nil, err
	}
	out.WriteByte('{')
	for in.PeekKind() == jsontext.KindString {
		key, err := in.ReadToken()
		if err != nil {
			return nil, err
		}
		field := key.String()
		value, err := in.ReadValue()
		if err != nil {
			return nil, err
		}
		value = value.Clone()
		if field == name {
			if value, err = change(value); err != nil {
				return nil, err
			}
		}
		if out.Len() > 1 {
			out.WriteByte(',')
		}
		quoted, err := jsontext.AppendQuote(nil, field)
		if err != nil {
			return nil, err
		}
		out.Write(quoted)
		out.WriteByte(':')
		out.Write(value)
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

// marshalPlain keeps "<" and "&" readable.
func marshalPlain(value any) (jsontext.Value, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	err := encoder.Encode(value)
	return bytes.TrimSpace(out.Bytes()), err
}

func TestRecordChangesOnlyTheStepsThatDiffer(t *testing.T) {
	t.Parallel()
	const before = `{"name": "a", "base": "shop", "steps": [{"args": ["x"], "want": {"now": "n", "exit": 0, "stdout": ["<a>"]}}, ` +
		`{"sql": "x < 1"}, {"args": ["--help"], "want": {"exit": 0, "stderr": [], "help": {"arguments": ["repo"], "options": ["--help", "--old"]}}}]}`
	const after = `{"name": "a", "base": "shop", "steps": [{"args": ["x"], "want": {"now": "n", "exit": 0, "stdout": ["<a>"]}}, ` +
		`{"sql": "x < 1"}, {"args": ["--help"], "want": {"exit": 0, "help": {"arguments": ["repo"], "options": ["--help", "--new"]}, "stderr": []}}]}`
	path := t.TempDir() + "/x.json"
	if err := os.WriteFile(path, []byte("{\"command\": \"x\", \"cases\": [\n"+before+",\n"+before+"\n]}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var spec transcript
	if err := json.Unmarshal([]byte(before), &spec); err != nil {
		t.Fatal(err)
	}
	spec.Steps[2].fresh = &outcome{Stderr: []any{}, Stdout: []any{"  repo  a name", "  --help  this", "  --new  more"}}
	record(t, path, []transcript{spec})
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "{\"command\": \"x\", \"cases\": [\n" + after + ",\n" + after + "\n]}\n"; string(data) != want {
		t.Errorf("got\n%s\nwant\n%s", data, want)
	}
}
