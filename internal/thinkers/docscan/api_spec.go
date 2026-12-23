package docscan

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/textutil"
)

const (
	maxSpecBytes = 5_000_000
	specPeek     = 4096 // the bytes in which a description with another name must say what it is
)

// apiSpec is an OpenAPI or Swagger file.
type apiSpec struct {
	version   string
	endpoints []kind.SpecEndpoint
	lines     int
}

var (
	methods     = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}
	specSuffix  = regexp.MustCompile(`\.(?:yaml|yml|json)$`)
	specKeyLine = regexp.MustCompile(`(?m)^` + space + `*["']?(?:openapi|swagger)["']?` + space + `*:`)
)

// mayBeSpec reports whether a file is worth reading for an API description.
func mayBeSpec(file gitrepo.TreeEntry) bool {
	low := strings.ToLower(file.Path)
	return specSuffix.MatchString(low) && file.Size <= maxSpecBytes && !strings.Contains(low, "node_modules/") &&
		!strings.HasSuffix(low, "package-lock.json")
}

// parseSpec reads the endpoints of an OpenAPI or Swagger file. It returns nil when the file is something else.
func parseSpec(raw []byte, path string) *apiSpec {
	low := strings.ToLower(path)
	name := low[strings.LastIndexByte(low, '/')+1:]
	if !strings.Contains(name, "openapi") && !strings.Contains(name, "swagger") && !specKeyLine.Match(raw[:min(specPeek, len(raw))]) {
		return nil
	}
	read := readYAMLSpec
	if strings.HasSuffix(low, ".json") {
		read = readJSONSpec
	}
	doc, ok := read(raw)
	if !ok {
		return nil
	}
	spec := &apiSpec{version: doc.version, lines: countLines(raw)}
	lines := operationLines(doc.nodes)
	for _, op := range doc.operations {
		op.Line = lines[route{op.Path, op.Method}]
		op.Method = strings.ToUpper(op.Method)
		spec.endpoints = append(spec.endpoints, op)
	}
	slices.SortFunc(spec.endpoints, func(a, b kind.SpecEndpoint) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Method, b.Method))
	})
	return spec
}

// specDocument is what a description says, in either notation. The methods are in lower case and have no line.
type specDocument struct {
	version    string
	operations []kind.SpecEndpoint
	nodes      *yaml.Node // the text as YAML, for the lines. nil: they stay unknown
}

// versionOf takes the first of the two version fields that states something.
func versionOf(openapi, swagger value) string {
	if openapi.empty {
		return swagger.text
	}
	return openapi.text
}

func readYAMLSpec(raw []byte) (doc specDocument, ok bool) {
	text, err := parseYAML(raw)
	if err != nil || text.check() != nil {
		return doc, false
	}
	fields := text.fields(text.root)
	openapi, swagger := fields.text("openapi"), fields.text("swagger")
	if openapi == nil && swagger == nil {
		return doc, false
	}
	doc.nodes, doc.version = text.root, versionOf(valueOf(openapi), valueOf(swagger))
	for path, item := range text.fields(fields.text("paths")) {
		operations := text.fields(item)
		for _, method := range methods {
			if op := operations.text(method); isMapping(op) {
				id := valueOf(text.fields(op).text("operationId"))
				doc.operations = append(doc.operations, endpoint(method, path.text, id))
			}
		}
	}
	return doc, true
}

func readJSONSpec(raw []byte) (doc specDocument, ok bool) {
	raw = bytes.TrimPrefix(raw, []byte("\ufeff"))
	if !jsontext.Value(raw).IsValid(repeatedNames) {
		return doc, false
	}
	fields := jsonObject(raw)
	if fields["openapi"] == nil && fields["swagger"] == nil {
		return doc, false
	}
	doc.version = versionOf(jsonValue(fields["openapi"]), jsonValue(fields["swagger"]))
	if text, err := parseYAML(raw); err == nil { // JSON is YAML, and its nodes know their lines
		doc.nodes = text.root
	}
	for path, item := range jsonObject(fields["paths"]) {
		operations := jsonObject(item)
		for _, method := range methods {
			if op := operations[method]; op.Kind() == jsontext.KindBeginObject {
				doc.operations = append(doc.operations, endpoint(method, path, jsonValue(jsonObject(op)["operationId"])))
			}
		}
	}
	return doc, true
}

func endpoint(method, path string, id value) kind.SpecEndpoint {
	op := kind.SpecEndpoint{Method: method, Path: path}
	if !id.empty {
		op.OperationID = id.text
	}
	return op
}

// repeatedNames reads files of other programs, in which the last value of a repeated name counts.
var repeatedNames = jsontext.AllowDuplicateNames(true)

// jsonObject returns the fields of a valid JSON object, none for any other value.
func jsonObject(raw jsontext.Value) map[string]jsontext.Value {
	var fields map[string]jsontext.Value
	if raw.Kind() != jsontext.KindBeginObject || json.Unmarshal(raw, &fields, repeatedNames) != nil {
		return nil
	}
	return fields
}

// jsonValue shows a JSON value as valueOf shows the same value in YAML. nil is a field that is not there.
func jsonValue(raw jsontext.Value) value {
	text := string(raw)
	switch raw.Kind() {
	case jsontext.KindString:
		text, err := jsontext.AppendUnquote(nil, raw)
		return value{string(text), err != nil || len(text) == 0}
	case jsontext.KindTrue:
		return value{"True", false}
	case jsontext.KindFalse:
		return value{"False", true}
	case jsontext.KindNumber:
		x, err := strconv.ParseFloat(text, 64)
		if strings.ContainsAny(text, ".eE") {
			text = textutil.Float(x)
		}
		return value{text, x == 0 && err == nil}
	case jsontext.KindBeginObject, jsontext.KindBeginArray:
		// a file is indented, often with tabs, which YAML refuses, and a value is shown on one line
		raw = raw.Clone()
		if err := raw.Compact(repeatedNames); err != nil {
			return noValue
		}
		if doc, err := parseYAML(raw); err == nil && doc.check() == nil {
			return valueOf(doc.root)
		}
		return value{string(raw), len(raw) == len("[]")}
	}
	return noValue
}

// route names an operation of a description.
type route struct{ path, method string }

// operationLines returns the line of the key of every operation, also in a mapping between braces. An operation that
// stands in front of its path, where an alias took it from, has none.
func operationLines(root *yaml.Node) map[route]*int {
	lines := make(map[route]*int)
	var paths *yaml.Node
	for _, e := range writtenEntries(root) {
		if e.key.Kind == yaml.ScalarNode && e.key.Value == "paths" {
			paths = e.value
		}
	}
	for _, path := range writtenEntries(paths) {
		if path.key.Kind != yaml.ScalarNode {
			continue
		}
		for _, op := range writtenEntries(path.value) {
			if op.key.Kind != yaml.ScalarNode || !isMapping(op.value) {
				continue
			}
			key := route{path.key.Value, op.key.Value}
			if cmp.Or(cmp.Compare(op.key.Line, path.key.Line), cmp.Compare(op.key.Column, path.key.Column)) > 0 {
				lines[key] = new(op.key.Line)
			} else {
				delete(lines, key)
			}
		}
	}
	return lines
}

// countLines counts the lines of a file as a locator does. A line ends with LF, CR LF or CR.
func countLines(raw []byte) int {
	ends := bytes.Count(raw, []byte("\n")) + bytes.Count(raw, []byte("\r")) - bytes.Count(raw, []byte("\r\n"))
	if len(raw) > 0 && raw[len(raw)-1] != '\n' && raw[len(raw)-1] != '\r' {
		ends++
	}
	return ends
}
