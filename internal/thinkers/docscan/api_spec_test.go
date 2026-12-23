package docscan

import (
	"strings"
	"testing"
	"time"

	"github.com/Project-Checky/Checky/internal/kind"
)

func TestParseSpec(t *testing.T) {
	t.Parallel()
	swagger := `{"swagger": "2.0", "paths": {"/b": {"post": {"operationId": "b"}, "parameters": []}, ` +
		`"/a": {"get": {}, "delete": {"operationId": "d"}}}}`
	spec := parseSpec([]byte(swagger), "api/swagger.json")
	want := []kind.SpecEndpoint{
		{Method: "DELETE", Path: "/a", OperationID: "d", Line: new(1)}, {Method: "GET", Path: "/a", Line: new(1)},
		{Method: "POST", Path: "/b", OperationID: "b", Line: new(1)},
	}
	if spec == nil || spec.version != "2.0" || !sameEndpoints(spec.endpoints, want) {
		t.Errorf("got %+v", spec)
	}
	// found by its top-level key, not by its name
	if spec := parseSpec([]byte("openapi: 3.1.0\npaths: {}\n"), "api/shop.yaml"); spec == nil || spec.version != "3.1.0" ||
		len(spec.endpoints) != 0 || spec.lines != 2 {
		t.Errorf("got %+v", spec)
	}
	if spec := parseSpec([]byte("%YAML 1.2\n---\nopenapi: 3.10\n"), "openapi.yaml"); spec == nil || spec.version != "3.1" {
		t.Errorf("got %+v", spec)
	}
	for text, path := range map[string]string{
		`{"name": "x", "version": "1"}`: "package.json", "key: [unclosed": "openapi.yaml", "- a\n- b\n": "openapi.yaml",
		"openapi: 3\nday: 2024-13-45\n": "openapi.yaml",
	} {
		if spec := parseSpec([]byte(text), path); spec != nil {
			t.Errorf("%q: got %+v", text, spec)
		}
	}
}

// Aliases can make a small file endless or huge for a reader that follows them. A repository must not stop a round.
func TestAliasesThatGrowAreHarmless(t *testing.T) {
	t.Parallel()
	bomb := "openapi: *l0\n"
	var lists, merges strings.Builder
	lists.WriteString("l0: &l0 [x, x]\n")
	merges.WriteString("m0: &m0 {get: {}}\n")
	for i := 1; i < 60; i++ {
		a, b := string(rune('0'+(i-1)/10))+string(rune('0'+(i-1)%10)), string(rune('0'+i/10))+string(rune('0'+i%10))
		if i == 1 {
			a = "0"
		}
		lists.WriteString("l" + b + ": &l" + b + " [*l" + a + ", *l" + a + "]\n")
		merges.WriteString("m" + b + ": &m" + b + " {<<: [*m" + a + ", *m" + a + "]}\n")
	}
	start := time.Now()
	for name, text := range map[string]string{
		"lists":             lists.String() + strings.Replace(bomb, "l0", "l59", 1),
		"merges":            "openapi: 3\n" + merges.String() + "paths: {/a: *m59}\n",
		"a list in itself":  "openapi: &a [*a]\n",
		"a merge of itself": "openapi: 3\npaths: &p\n  <<: *p\n  /a:\n    get: *p\n",
	} {
		if spec := parseSpec([]byte(text), "openapi.yaml"); spec == nil {
			t.Errorf("%s: not read", name)
		}
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("took %s", took)
	}
}

// Both notations show a value that is no text in the same words, on one line.
func TestAValueReadsTheSameInJSONAndYAML(t *testing.T) {
	t.Parallel()
	const block = "{\n\t\"openapi\": [\n\t\t1,\n\t\t\"a\",\n\t\ttrue,\n\t\tnull\n\t],\n\t\"paths\": {\"/a\": {\"get\": {\"operationId\": {\n\t\t\"x\": \"y\"\n\t}}}}\n}"
	const inYAML = "openapi: [1, a, true, null]\npaths:\n  /a:\n    get:\n      operationId: {x: y}\n"
	for path, text := range map[string]string{"openapi.json": block, "openapi.yaml": inYAML} {
		spec := parseSpec([]byte(text), path)
		if spec == nil || len(spec.endpoints) != 1 {
			t.Fatalf("%s: got %+v", path, spec)
		}
		if spec.version != "[1, 'a', True, None]" || spec.endpoints[0].OperationID != "{'x': 'y'}" {
			t.Errorf("%s: got %q and %q", path, spec.version, spec.endpoints[0].OperationID)
		}
	}
	if spec := parseSpec([]byte(`{"openapi": [ ], "swagger": "2.0"}`), "swagger.json"); spec == nil || spec.version != "2.0" {
		t.Errorf("an empty list: got %+v", spec)
	}
}
