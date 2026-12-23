package code

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

const openAPI = "docs/openapi.yaml"

// specs writes one API description with these operations for the snapshot head.
func specs(operations ...kind.SpecEndpoint) thinker.Thinker {
	return thinkertest.Fake{
		Manifest: thinker.Manifest{
			ID: "stub.spec", Type: thinker.Feeder, Frame: note.RepoFrame, Detail: thinker.AllFrames, Produces: []string{"api.spec"},
			Sources: []string{"git clone"},
		},
		OnRun: func(_ context.Context, rc *thinker.Run) error {
			frames := rc.Snapshots()
			head := frames[len(frames)-1]
			draft := rc.Draft("api.spec", "An API description", kind.APISpec{
				Path: openAPI, Format: "openapi", Commit: head.Commit, Endpoints: len(operations),
			}, note.About("file", openAPI))
			draft.ValidFrom, draft.Locator = head.Date, &note.Locator{Commit: head.Commit, Path: openAPI, Start: 1}
			draft.Attachment = kind.SpecEndpoints{Endpoints: operations}
			_, err := rc.Emit(draft)
			return err
		},
	}.Thinker()
}

func endpointTexts(endpoints []kind.APIEndpoint, keep func(kind.APIEndpoint) bool) []string {
	var texts []string
	for _, e := range endpoints {
		if !keep(e) {
			continue
		}
		text := e.Method + " " + e.Path
		if e.UnresolvedPath {
			text += " ?"
		}
		texts = append(texts, text)
	}
	slices.Sort(texts)
	return texts
}

func TestAPISurfaceOfTheShop(t *testing.T) {
	t.Parallel()
	repo := shop(t)
	r := play(t, repo, specs(
		kind.SpecEndpoint{Method: "get", Path: "/api/orders/{id}", OperationID: "getOrder"},
		kind.SpecEndpoint{Method: "post", Path: "/api/orders", OperationID: "createOrder"},
	), apiSurface{})
	for label, want := range map[string]struct {
		annotated []string
		bySource  map[string]int
	}{
		"t0": {[]string{"GET /api/orders/{id}", "POST /api/orders"}, map[string]int{"annotation": 2}},
		"head": {
			[]string{"DELETE /api/orders/{id}", "GET /api/orders/{id}", "POST /api/orders"}, map[string]int{"annotation": 3, "spec": 2},
		},
	} {
		n := r.at[kind.APISurface]("api.surface", label)
		endpoints := r.attachment[kind.APIEndpoints](n.Note).Endpoints
		check(t, "annotations at "+label, endpointTexts(endpoints, func(e kind.APIEndpoint) bool { return e.Source == fromAnnotation }), want.annotated)
		check(t, "by source at "+label, n.Payload.BySource, want.bySource)
		check(t, "by module at "+label, n.Payload.ByModule["orders"], len(want.annotated))
		if !slices.IsSortedFunc(endpoints, compareEndpoints) {
			t.Errorf("not sorted at %s: %+v", label, endpoints)
		}
		for _, e := range endpoints {
			if e.Source == fromSpec {
				if e.File != openAPI || e.Module != nil || e.Line != nil || e.Handler != map[string]string{"GET": "getOrder", "POST": "createOrder"}[e.Method] {
					t.Errorf("got %+v", e)
				}
				continue
			}
			if e.Method == "DELETE" {
				check(t, "handler", e.Handler, "cancelOrder")
			}
			text := git(t, repo.Path, "2026-01-01", "show", n.Payload.Commit+":"+e.File)
			line := strings.Split(text, "\n")[*e.Line-1]
			if want := fmt.Sprintf("@%s%sMapping", e.Method[:1], strings.ToLower(e.Method[1:])); !strings.Contains(line, want) {
				t.Errorf("line %d is %q, want %s", *e.Line, line, want)
			}
		}
	}
}

const routesBefore = `package com.example.shop.orders.web;
import com.example.shop.orders.config.Constants;

@RequestMapping("/")
class OrderRoutes {
    static final String OLD_NAME = "/orders";
    static final String REPORT = "/reports";

    @GetMapping(OLD_NAME) void orders() {}
    @GetMapping(REPORT + "/today") void report() {}
    @GetMapping(Constants.PATH) void shipping() {}
    @GetMapping(ExtraPaths.PATH) void history() {}
    @GetMapping("/cache") void cache() {}
    @GetMapping(computedPath()) void archive() {}
}

@RequestMapping(path = "/system", method = RequestMethod.GET)
class SystemRoutes {
    @RequestMapping("/status") void status() {}
    @RequestMapping(path = "/override", method = {RequestMethod.PATCH, RequestMethod.HEAD}) void override() {}
    @PatchMapping("/shortcut") void shortcut() {}
}

class ExtraPaths {
    static final String PATH = "/history";
}

@RequestMapping("/exact/")
class ExactRoute {
    @GetMapping void exact() {}
}
`

// The constants of another class are read at the commit of the snapshot, and a path without a known value is marked.
func TestAPISurfaceFollowsConstantsBetweenCommits(t *testing.T) {
	t.Parallel()
	const routes = javaRoot + "/orders/web/OrderRoutes.java"
	repo := shop(t)
	first := commit(t, repo.Path, "2026-11-02", map[string]string{
		routes: routesBefore,
		javaRoot + "/orders/config/Constants.java": `package com.example.shop.orders.config;
public class Constants {
    public static final String BASE = "/shipping";
    public static final String PATH = BASE + "/status";
}
`,
	})
	commit(t, repo.Path, "2026-11-03", map[string]string{
		routes: strings.NewReplacer("OLD_NAME", "NEW_NAME", `"/reports"`, `"/sales"`, `"/cache"`, "CACHE_PATH", "computedPath()", `"/archive"`,
			"RequestMethod.GET", "RequestMethod.POST").Replace(routesBefore),
	})
	repo.Snapshots[0].Before, repo.Snapshots[0].Commit = "", first
	r := play(t, repo, specs(
		kind.SpecEndpoint{Method: "post", Path: "/updates", OperationID: "update", Line: new(6)},
		kind.SpecEndpoint{Method: "get", Path: "/imported", OperationID: "imported"},
	), apiSurface{})
	inRoutes := func(e kind.APIEndpoint) bool { return e.File == routes }
	endpointsAt := func(label string) []kind.APIEndpoint {
		return r.attachment[kind.APIEndpoints](r.at[kind.APISurface]("api.surface", label).Note).Endpoints
	}
	check(t, "before", endpointTexts(endpointsAt("t0"), inRoutes), []string{
		`GET "/" + computedPath() ?`, "GET /cache", "GET /exact/", "GET /history", "GET /orders", "GET /reports/today", "GET /shipping/status", "GET /system/override",
		"GET /system/shortcut", "GET /system/status", "HEAD /system/override", "PATCH /system/override",
		"PATCH /system/shortcut",
	})
	check(t, "after", endpointTexts(endpointsAt("head"), inRoutes), []string{
		`GET "/" + CACHE_PATH ?`, "GET /archive", "GET /exact/", "GET /history", "GET /orders", "GET /sales/today", "GET /shipping/status",
		"HEAD /system/override", "PATCH /system/override", "PATCH /system/shortcut", "POST /system/override", "POST /system/shortcut",
		"POST /system/status",
	})
	for _, e := range endpointsAt("head") {
		if e.Source == fromSpec && (e.Path == "/updates") != (e.Line != nil && *e.Line == 6) {
			t.Errorf("got %+v", e)
		}
	}
}

func TestAPISurfaceReadsProductionCodeOnly(t *testing.T) {
	t.Parallel()
	const extra, bare = javaRoot + "/orders/web/Extra.java", javaRoot + "/orders/web/Bare.java"
	repo := shop(t)
	commit(t, repo.Path, "2026-10-06", map[string]string{
		extra: `
            // @GetMapping("/made-up")
            @RequestMapping(path = {"/api", "/v2"})
            class SpringRoutes {
                @RequestMapping(
                    value = {"/items" + "/{id}", ITEM_PATH + "/latest"},
                    method = {RequestMethod.GET, RequestMethod.PATCH})
                public void byId() {}
                @PutMapping(path = "/")
                public void update() {}
                @DeleteMapping
                public void remove() {}
                @PostMapping
                public void add() {}
                @GetMapping(path = {"/hello", "/colon:colon"})
                public void list() {}
            }

            @jakarta.ws.rs.Path("/inventory")
            class InventoryRoutes {
                @Path("{id : .+}")
                @HEAD
                public void exists() {}
                @GET
                public void root() {}
            }

            @RequestMapping(PREFIX)
            class DynamicPrefix {
                @GetMapping("/fixed")
                void fixed() {}
            }
        `,
		testRoot + "/orders/FakeResource.java": "class FakeResource { @GetMapping(\"/test\") void fake() {} }\n",
		bare:                                   "class Bare {\n @GetMapping\n void root() {}\n}\n",
	})
	r := play(t, repo, apiSurface{})
	endpoints := r.attachment[kind.APIEndpoints](r.at[kind.APISurface]("api.surface", "head").Note).Endpoints
	want := []string{"GET /inventory", "HEAD /inventory/{id : .+}", `GET PREFIX + "/fixed" ?`}
	for _, prefix := range []string{"/api", "/v2"} {
		want = append(want, "DELETE "+prefix, "POST "+prefix, "PUT "+prefix+"/", "GET "+prefix+"/hello", "GET "+prefix+"/colon:colon")
		for _, verb := range []string{"GET", "PATCH"} {
			want = append(want, verb+" "+prefix+"/items/{id}", fmt.Sprintf(`%s %q + ITEM_PATH + "/latest" ?`, verb, prefix))
		}
	}
	slices.Sort(want)
	check(t, "routes", endpointTexts(endpoints, func(e kind.APIEndpoint) bool { return e.File == extra }), want)
	check(t, "a class without a mapping", endpointTexts(endpoints, func(e kind.APIEndpoint) bool { return e.File == bare }), []string{"GET /"})
	check(t, "test code", endpointTexts(endpoints, func(e kind.APIEndpoint) bool { return e.Path == "/test" }), []string(nil))
}
