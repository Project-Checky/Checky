package code

import (
	"context"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

func ptr(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

func TestTestMapKeepsReferencesAndNamesApart(t *testing.T) {
	t.Parallel()
	const (
		nameOnly    = testRoot + "/billing/service/InvoiceServiceTests.java"
		integration = testRoot + "/orders/service/OrderServiceIT.java"
		adjacent    = javaRoot + "/billing/service/TaxCalculatorTest.java"
	)
	repo := shop(t)
	commit(t, repo.Path, "2026-10-06", map[string]string{
		nameOnly:    "public class InvoiceServiceTests {}\n",
		integration: "public class OrderServiceIT {}\n",
		adjacent:    "public class TaxCalculatorTest {}\n",
		// the folder of another module: no match
		testRoot + "/inventory/service/InvoiceServiceTest.java": "public class InvoiceServiceTest {}\n",
	})
	layout := repo.Layout.ModuleMap()
	layout.TestPatterns = append([]string{"**/*Test.java"}, layout.TestPatterns...)
	var err error
	if repo.Layout, err = config.NewLayout(layout); err != nil {
		t.Fatal(err)
	}
	r := play(t, repo, &parseTreesitter{}, resolveImports{}, testMap{})
	for _, test := range []struct {
		label               string
		tests, unreferenced int
		byName              map[string][]string
	}{
		{"t0", 2, 15, map[string][]string{component: {componentTest}}},
		{"head", 6, 17, map[string][]string{
			component: {componentTest}, invoiceService: {nameOnly}, orderService: {integration},
			javaRoot + "/billing/service/TaxCalculator.java": {adjacent},
		}},
	} {
		n := r.at[kind.TestMap]("code.test_map", test.label)
		found := r.attachment[kind.TestReferences](n.Note)
		check(t, "imports at "+test.label, found.FileTests, map[string][]string{orderService: {orderTest}, component: {componentTest}})
		check(t, "names at "+test.label, found.ByName, test.byName)
		// without an api.surface note only imports are looked at
		if found.HTTPTests != nil || found.Endpoints != nil {
			t.Errorf("calls at %s: %+v", test.label, found)
		}
		p := n.Payload
		check(t, "counts at "+test.label, []any{p.Tests, p.ReferencedFiles, ptr(p.ImportedFiles), p.UnreferencedFiles, ptr(p.HTTPCalledFiles)},
			[]any{test.tests, 2, 2, test.unreferenced, nil})
		check(t, "summary at "+test.label, n.Summary, "2 production files have a direct test reference.")
	}
}

func TestTestMapCountsCallsOverHTTP(t *testing.T) {
	t.Parallel()
	const (
		notes  = javaRoot + "/orders/web/OrderNoteResource.java"
		byID   = testRoot + "/orders/web/OrderApiTest.java"
		latest = testRoot + "/orders/web/LatestOrderTest.java"
	)
	repo := shop(t)
	commit(t, repo.Path, "2026-10-06", map[string]string{
		// a second controller below the prefix of OrderResource, which has GET and DELETE /api/orders/{id} and POST /api/orders
		notes: `package com.example.shop.orders.web;

@RestController
@RequestMapping("/api/orders")
public class OrderNoteResource {
    @GetMapping("/{id}/notes") public String notes() { return "notes"; }
    @GetMapping("/latest") public String latest() { return "latest"; }
}
`,
		byID: "class OrderApiTest {\n    void reads() {\n" +
			"        request.get(\"/api/orders/\" + order.getId(), HttpStatus.OK, Order.class);\n    }\n}\n",
		// the fixed word wins over the path variable of GET /api/orders/{id}, as in the web framework
		latest: "class LatestOrderTest {\n    void reads() {\n        request.get(\"/api/orders/latest\", HttpStatus.OK, String.class);\n    }\n}\n",
		// below the same prefix, but no endpoint has this template with this verb
		testRoot + "/orders/web/NearMissTest.java": "class NearMissTest {\n    void calls() {\n" +
			"        request.get(\"/api/orders\", HttpStatus.OK, Order.class);\n" +
			"        request.get(\"/api/orders/\" + id + \"/items\", HttpStatus.OK, String.class);\n" +
			"        request.put(\"/api/orders/\" + id, order, HttpStatus.OK);\n" +
			"        request.post(\"/api/orders/\" + id + \"/notes\", note, HttpStatus.OK);\n    }\n}\n",
	})
	// the endpoints of the description belong to no production file and are not counted
	r := play(t, repo, specs(kind.SpecEndpoint{Method: "get", Path: "/api/orders/{id}"}), &parseTreesitter{}, resolveImports{}, apiSurface{}, testMap{})

	n := r.at[kind.TestMap]("code.test_map", "head")
	found := r.attachment[kind.TestReferences](n.Note)
	check(t, "imports", found.FileTests, map[string][]string{orderService: {orderTest}, component: {componentTest}})
	check(t, "calls", found.HTTPTests, map[string][]string{notes: {latest}, orderResource: {byID}})
	check(t, "endpoints", found.Endpoints, map[string]kind.EndpointCalls{
		notes: {Total: 2, Compared: 2, Called: 1}, orderResource: {Total: 3, Compared: 3, Called: 1},
	})
	p := n.Payload
	check(t, "counts", []any{p.ReferencedFiles, ptr(p.ImportedFiles), ptr(p.HTTPCalledFiles), p.UnreferencedFiles}, []any{4, 2, 2, 16})
	check(t, "summary", n.Summary, "4 production files have a direct test reference: a test file imports 2 of them, and for 2 of them a call of "+
		"an endpoint over HTTP was read in a test file.")
	relations, err := r.board.Outgoing(t.Context(), n.ID, board.RelationQuery{Type: note.DerivedFrom})
	if err != nil {
		t.Fatal(err)
	}
	surface, derived := r.at[kind.APISurface]("api.surface", "head").ID, false
	for _, relation := range relations {
		derived = derived || relation.Dst == surface
	}
	if !derived {
		t.Errorf("not derived from the endpoints: %+v", relations)
	}

	// the tests were added after t0: the endpoints are known there, and no test calls them
	n = r.at[kind.TestMap]("code.test_map", "t0")
	found = r.attachment[kind.TestReferences](n.Note)
	check(t, "calls at t0", found.HTTPTests, map[string][]string{})
	check(t, "endpoints at t0", found.Endpoints, map[string]kind.EndpointCalls{orderResource: {Total: 2, Compared: 2}})
	check(t, "counts at t0", []any{n.Payload.ReferencedFiles, ptr(n.Payload.ImportedFiles), ptr(n.Payload.HTTPCalledFiles)}, []any{2, 2, 0})
}

// inRun calls use inside of a run over the head of a clone.
func inRun(t *testing.T, folder string, use func(ctx context.Context, rc *thinker.Run) error) {
	t.Helper()
	repo := shop(t)
	repo.Path, repo.Snapshots, repo.Compare = folder, []config.Snapshot{{Label: "head", Ref: "main"}}, nil
	play(t, repo, thinkertest.Fake{
		Manifest: thinker.Manifest{ID: "stub.use", Type: thinker.Deterministic, Level: 1, Frame: note.SnapshotFrame, Consumes: thinker.Own("repo.snapshot")},
		OnRun:    use,
	}.Thinker())
}

func TestHTTPCallersCompareVerbAndTemplate(t *testing.T) {
	t.Parallel()
	endpoints := []kind.APIEndpoint{
		{Method: "GET", Path: "/api/orders/{id}"},
		{Method: "GET", Path: "/api/orders/{id}"}, // differs in its request parameters only
		{Method: "DELETE", Path: "/api/orders/{id}"},
		{Method: "ANY", Path: "/api/ping"},
		{Method: "GET", Path: "/api/orders/{id}/state", UnresolvedPath: true},
		{Method: "GET", Path: "/{name}"}, // no fixed word
	}
	folder := newClone(t)
	commit(t, folder, "2026-01-01", map[string]string{
		"OrderApiTest.java": `class OrderApiTest {
            void calls(long id, String name) {
                mockMvc.perform(request(RequestMethod.GET, "/api/orders/" + id));
                request.post("/api/ping", null, HttpStatus.OK);
                request.get("/api/orders/" + id + "/state", HttpStatus.OK, String.class);
                request.get("/" + name, HttpStatus.OK, String.class);
            }
        }`,
		"order.spec.ts": `http.get("/api/orders/1")`,
	})
	inRun(t, folder, func(ctx context.Context, rc *thinker.Run) error {
		found, err := httpCallers(ctx, rc, endpoints, []string{"OrderApiTest.java", "order.spec.ts"})
		if err != nil {
			return err
		}
		callers := []string{"OrderApiTest.java"}
		check(t, "callers", found, map[int][]string{0: callers, 1: callers, 3: callers})

		// without an endpoint that can be compared no test file is read, not even one that is missing
		found, err = httpCallers(ctx, rc, endpoints[4:], []string{"MissingTest.java"})
		check(t, "nothing to compare", len(found), 0)
		return err
	})
}

func TestNameMatches(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, production, test string }{
		{"go", "orders/order.go", "orders/order_test.go"},
		{"php", "src/Orders/Order.php", "tests/Orders/OrderTest.php"},
		{"a folder of tests beside the code", "app/a.ts", "app/__tests__/a.spec.ts"},
		{"a folder of tests in the root", "a.ts", "tests/a.spec.ts"},
		{"integration tests", "m/src/main/java/a/A.java", "m/src/integrationTest/java/a/AIT.java"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			check(t, "matches", nameMatches([]string{"other/" + test.production, test.production}, []string{test.test, "x/Order.java"}),
				map[string][]string{test.production: {test.test}})
		})
	}
}

func TestMirrorFolder(t *testing.T) {
	t.Parallel()
	for folder, want := range map[string]string{
		".": ".", "src/main/java/a": "src/java/a", "m/src/test/java/a": "m/src/java/a", "src/main": "src/main", "src/test": "src/src",
		"tests/a": "src/a", "a/test/tests": "a/src/src", "a/__tests__": "a/src", "src/main/src/it/a": "src/src/a", "mysrc/main/a": "mysrc/main/a",
	} {
		check(t, folder, mirrorFolder(folder), want)
	}
}
