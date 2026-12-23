package code

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/syntax"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// testMap maps production files to test references and naming matches.
//
// A production file has a direct test reference of one of two kinds. The attachment keeps them apart:
//
//   - file_tests: a test file imports the production file (an edge in test_edges of the graph).
//   - http_tests: a Java test file calls an endpoint of the production file over HTTP. A controller is wired by the
//     framework, so its tests name a path and never import the class. The endpoints come from the api.surface note of
//     the snapshot. Without that note there is no http_tests and no endpoints.
//
// endpoints counts, for every production file with endpoints, how many it has (total), how many of them have a path
// that can be compared with a call (compared: api.surface resolved the path, and the template has a fixed word) and for
// how many a call was read (called). by_name holds test files that only carry the name of a production file. That is no
// reference.
//
// What counts as a call over HTTP (docs/adr/0273): a method call in a test file whose name starts with an HTTP verb
// (request.getList(path, ...), get(path), postWithResponseBody(path, ...)), or that gets the verb as an argument
// (multipart(HttpMethod.PUT, path)), and whose first other argument is a path that fits the template of an endpoint with
// that verb, segment by segment. Every part of the path that only the running test knows stands for one path variable:
// "/api/courses/" + id + "/exams" fits /api/courses/{courseId}/exams and nothing else below /api/courses. Like the web
// framework, a call goes to the fitting template with the fewest variables. The path may be built by concatenation,
// String.format or .formatted, carry {name} placeholders, and use a variable, a constant or a method of the same file
// that returns it. A name stands for a text only when the file states it once: a local variable with a value, declared
// above the use in a block around it, or the one field of that name. A parameter, a loop, catch or pattern variable and
// a variable that is assigned again are open.
//
// Not seen: a path that comes from another file (a constant or a helper of a base class), from a field that a set-up
// method assigns, from the answer of an earlier request, from a text block, or from a helper that fills a template; a
// segment the test passes in as a variable where the endpoint has a fixed word; an absolute address
// ("http://localhost:" + port + "/api/..."); a client that names the path in a call of its own
// (webTestClient.get().uri(path)) or builds it call by call (target.path("ws").path("v1")); a request object
// (new HttpGet(path)); a helper with the verb not in front (executeGet(url, path)); tests that are not Java. So a file
// without http_tests has no call this thinker can read. It may still be tested, and called undercounts.
//
// Seen too widely: the receiver of the call is not looked at, so a stubbed client (when(client.getForObject(path))) or
// a map (cache.get(path)) counts when verb and path fit an endpoint. Endpoints of one file that differ only in their
// request parameters share verb and template, so one call counts for all of them.
type testMap struct{}

func (testMap) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "test.map", Version: "1.2.0", Type: thinker.Deterministic, Level: 1, Stage: 4, Frame: note.SnapshotFrame,
		Consumes: slices.Concat(thinker.Needs("code.symbols", "code.dependency_graph"), thinker.Optional("api.surface")),
		Produces: []string{"code.test_map"},
	}
}

func (testMap) Run(ctx context.Context, rc *thinker.Run) error {
	symbols, err := rc.One[kind.CodeSymbols](ctx, "code.symbols")
	if err != nil {
		return err
	}
	graph, err := rc.One[kind.DependencyGraph](ctx, "code.dependency_graph")
	if err != nil || symbols == nil || graph == nil {
		return err
	}
	table, err := rc.Attachment[kind.SymbolTable](symbols.Note)
	if err != nil {
		return err
	}
	dependencies, err := rc.Attachment[kind.FileGraph](graph.Note)
	if err != nil {
		return err
	}
	roles := make(map[string]string, len(table.Files))
	for file := range table.Files {
		roles[file] = rc.Repo.Layout.Role(file)
	}
	for _, file := range dependencies.Files {
		if _, known := roles[file]; !known {
			roles[file] = rc.Repo.Layout.Role(file)
		}
	}
	var production, tests []string
	for _, file := range slices.Sorted(maps.Keys(roles)) {
		switch roles[file] {
		case config.RoleProduction:
			production = append(production, file)
		case config.RoleTest:
			tests = append(tests, file)
		}
	}

	imported := importingTests(dependencies, roles)
	attachment := kind.TestReferences{FileTests: imported.sorted(), ByName: nameMatches(production, tests)}
	referenced := len(imported)
	payload := kind.TestMap{Commit: rc.Frame.Commit, Tests: len(tests), ImportedFiles: new(len(imported))}
	summary := fmt.Sprintf("%d production files have a direct test reference", len(imported))
	sources := []string{symbols.ID, graph.ID}

	surface, err := rc.One[kind.APISurface](ctx, "api.surface")
	if err != nil {
		return err
	}
	if surface != nil {
		endpoints, err := rc.Attachment[kind.APIEndpoints](surface.Note)
		if err != nil {
			return err
		}
		callers, err := httpCallers(ctx, rc, endpoints.Endpoints, tests)
		if err != nil {
			return err
		}
		var called references
		called, attachment.Endpoints = countCalls(endpoints.Endpoints, callers, roles)
		attachment.HTTPTests = called.sorted()
		for file := range called {
			if imported[file] == nil {
				referenced++
			}
		}
		payload.HTTPCalledFiles = new(len(called))
		summary = fmt.Sprintf("%d production files have a direct test reference: a test file imports %d of them, and for %d of them "+
			"a call of an endpoint over HTTP was read in a test file", referenced, len(imported), len(called))
		sources = append(sources, surface.ID)
	}
	payload.ReferencedFiles, payload.UnreferencedFiles = referenced, len(production)-referenced
	draft := rc.Draft("code.test_map", summary+".", payload, note.About("repo", rc.Repo.Name))
	draft.Attachment = attachment
	_, err = rc.Emit(draft, thinker.From(sources...))
	return err
}

// references are the test files of every production file.
type references map[string]map[string]bool

func (r references) add(file, test string) {
	if r[file] == nil {
		r[file] = make(map[string]bool)
	}
	r[file][test] = true
}

func (r references) sorted() map[string][]string {
	sorted := make(map[string][]string, len(r))
	for file, tests := range r {
		sorted[file] = slices.Sorted(maps.Keys(tests))
	}
	return sorted
}

func importingTests(graph kind.FileGraph, roles map[string]string) references {
	found := make(references)
	for _, edge := range graph.TestEdges {
		test, file := graph.Files[edge.Src()], graph.Files[edge.Dst()]
		if roles[test] == config.RoleTest && roles[file] == config.RoleProduction {
			found.add(file, test)
		}
	}
	return found
}

// countCalls sums up the calls per production file. callers holds the tests that call an endpoint, by its position.
func countCalls(endpoints []kind.APIEndpoint, callers map[int][]string, roles map[string]string) (references, map[string]kind.EndpointCalls) {
	called, counts := make(references), make(map[string]kind.EndpointCalls)
	for position, endpoint := range endpoints {
		if roles[endpoint.File] != config.RoleProduction {
			continue
		}
		count := counts[endpoint.File]
		count.Total++
		if templateOf(endpoint) != nil {
			count.Compared++
		}
		if tests := callers[position]; len(tests) > 0 {
			count.Called++
			for _, test := range tests {
				called.add(endpoint.File, test)
			}
		}
		counts[endpoint.File] = count
	}
	return called, counts
}

// templateOf returns the segments a call is compared with. It is nil for an endpoint that is not compared: api.surface
// could not resolve its path, or the template has no fixed word and would fit every path of its length.
func templateOf(endpoint kind.APIEndpoint) []syntax.Segment {
	if endpoint.UnresolvedPath {
		return nil
	}
	segments := syntax.Segments(endpoint.Path)
	if !slices.ContainsFunc(segments, func(s syntax.Segment) bool { return s.Text != "" }) {
		return nil
	}
	return segments
}

// template is the path of an endpoint, ready to be compared.
type template struct {
	position  int // of the endpoint
	method    string
	segments  []syntax.Segment
	variables int
}

func (t template) fits(call syntax.HTTPCall) bool {
	if t.method != call.Method && t.method != "ANY" {
		return false
	}
	return slices.EqualFunc(t.segments, call.Path, func(part, called syntax.Segment) bool { return part.Open || part == called })
}

// httpCallers returns the test files that call an endpoint over HTTP, by the position of the endpoint.
func httpCallers(ctx context.Context, rc *thinker.Run, endpoints []kind.APIEndpoint, tests []string) (map[int][]string, error) {
	templates := make(map[int][]template) // by the number of segments
	for position, endpoint := range endpoints {
		if segments := templateOf(endpoint); segments != nil {
			t := template{position: position, method: endpoint.Method, segments: segments}
			for _, segment := range segments {
				if segment.Open {
					t.variables++
				}
			}
			templates[len(segments)] = append(templates[len(segments)], t)
		}
	}
	if len(templates) == 0 {
		return nil, nil
	}
	calls, java, err := httpCalls(ctx, rc, tests)
	if err != nil {
		return nil, err
	}
	callers := make(map[int][]string)
	for i, test := range java {
		for _, position := range calledPositions(templates, calls[i]) {
			callers[position] = append(callers[position], test)
		}
	}
	return callers, nil
}

// calledPositions returns the endpoints the calls of one test file go to, each once.
func calledPositions(templates map[int][]template, calls []syntax.HTTPCall) []int {
	var positions []int
	for _, call := range calls {
		var fitting []template
		for _, t := range templates[len(call.Path)] {
			if t.fits(call) {
				fitting = append(fitting, t)
			}
		}
		if len(fitting) == 0 {
			continue
		}
		fewest := slices.MinFunc(fitting, func(a, b template) int { return cmp.Compare(a.variables, b.variables) }).variables
		for _, t := range fitting {
			if t.variables == fewest {
				positions = append(positions, t.position)
			}
		}
	}
	slices.Sort(positions)
	return slices.Compact(positions)
}

// httpCalls reads the calls over HTTP of the Java files among the tests, in the order of these files.
func httpCalls(ctx context.Context, rc *thinker.Run, tests []string) (calls [][]syntax.HTTPCall, java []string, err error) {
	tree, err := rc.Git.Tree(ctx, rc.Frame.Commit)
	if err != nil {
		return nil, nil, err
	}
	blobOf := make(map[string]string, len(tree))
	for _, entry := range tree {
		blobOf[entry.Path] = entry.Blob
	}
	var blobs []string
	for _, test := range tests {
		if !strings.HasSuffix(test, ".java") {
			continue
		}
		blob, ok := blobOf[test]
		if !ok {
			return nil, nil, fmt.Errorf("%s: %w", test, gitrepo.ErrNotFound)
		}
		java, blobs = append(java, test), append(blobs, blob)
	}
	calls = make([][]syntax.HTTPCall, len(java))
	var odd unreadable
	err = eachBlob(ctx, rc.Git, blobs, func(ctx context.Context, parser *syntax.Parser, i int, read func() ([]byte, error)) error {
		data, err := read()
		if err != nil {
			return err
		}
		if !bytes.Contains(data, []byte(`"/`)) { // a path the file states starts in a string with a slash
			return nil
		}
		if calls[i], err = parser.HTTPCalls(ctx, data); err != nil {
			return odd.add(ctx, java[i], err)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	odd.report(rc, "code.test_map")
	return calls, java, nil
}

var testName = regexp.MustCompile(`(?:(?:Tests?|IT)\.java|\.spec\.ts|_test\.go|Test\.php)$`)

// nameMatches returns the test files that carry the name of a production file, by that file.
func nameMatches(production, tests []string) map[string][]string {
	type place struct{ folder, name string }
	index := make(map[place][]string)
	for _, file := range production {
		folder, name := path.Dir(file), path.Base(file)
		index[place{folder, name}] = append(index[place{folder, name}], file)
		if mirror := mirrorFolder(folder); mirror != folder {
			index[place{mirror, name}] = append(index[place{mirror, name}], file)
		}
	}
	matches := make(map[string][]string)
	for _, test := range tests {
		folder, base := path.Dir(test), path.Base(test)
		at := testName.FindStringIndex(base)
		if at == nil {
			continue
		}
		name := base[:at[0]] + path.Ext(base)
		found := slices.Concat(index[place{folder, name}], index[place{mirrorFolder(folder), name}])
		if isTestFolder(path.Base(folder)) {
			found = append(found, index[place{path.Dir(folder), name}]...)
		}
		slices.Sort(found)
		for _, file := range slices.Compact(found) {
			matches[file] = append(matches[file], test)
		}
	}
	return matches
}

func isTestFolder(name string) bool { return name == "test" || name == "tests" || name == "__tests__" }

// mirrorFolder gives a folder of tests and the folder of the code they test the same name: "src/main/java/a" and
// "src/test/java/a" become "src/java/a", and "tests/a" becomes "src/a".
func mirrorFolder(folder string) string {
	parts := strings.Split(folder, "/")
	var mirrored []string
	for i := 0; i < len(parts); i++ {
		mirrored = append(mirrored, parts[i])
		if parts[i] == "src" && i+2 < len(parts) && slices.Contains([]string{"main", "test", "it", "integrationTest"}, parts[i+1]) {
			i++
		}
	}
	for i, part := range mirrored {
		if isTestFolder(part) {
			mirrored[i] = "src"
		}
	}
	return strings.Join(mirrored, "/")
}
