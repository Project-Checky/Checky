package syntax_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/syntax"
)

type lookup = func(class string) (syntax.Constants, error)

func noOtherClass(string) (syntax.Constants, error) { return nil, nil }

// routesIn returns "VERB path" of every route, sorted, with a "?" in front of a path that could not be resolved.
func routesIn(t *testing.T, source string, constantsOf lookup) []string {
	t.Helper()
	routes, err := syntax.NewParser().Routes(t.Context(), []byte(source), constantsOf)
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, route := range routes {
		if route.Unresolved {
			route.Path = "?" + route.Path
		}
		texts = append(texts, route.Method+" "+route.Path)
	}
	slices.Sort(texts)
	return texts
}

const orderRoutes = `package com.example.shop.orders.web;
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

const constantsClass = `package com.example.shop.orders.config;
public class Constants {
    public static final String BASE = "/shipping";
    public static final String PATH = BASE + "/status";
}
`

func TestRoutesResolveConstants(t *testing.T) {
	parser := syntax.NewParser()
	routes := routesIn(t, orderRoutes, func(class string) (syntax.Constants, error) {
		if class != "com.example.shop.orders.config.Constants" {
			t.Errorf("asked for the class %s, which the file declares itself", class)
			return nil, nil
		}
		return parser.Constants(t.Context(), []byte(constantsClass), class)
	})
	equal(t, "routes", routes, []string{
		"GET /cache", "GET /exact/", "GET /history", "GET /orders", "GET /reports/today", "GET /shipping/status",
		"GET /system/override", "GET /system/shortcut", "GET /system/status", `GET ?"/" + computedPath()`,
		"HEAD /system/override", "PATCH /system/override", "PATCH /system/shortcut",
	})
}

func TestRoutesReadTheSyntaxOfAnnotations(t *testing.T) {
	want := []string{"GET /inventory", "HEAD /inventory/{id : .+}", `GET ?PREFIX + "/fixed"`}
	for _, prefix := range []string{"/api", "/v2"} {
		want = append(want, "DELETE "+prefix, "POST "+prefix, "PUT "+prefix+"/", "GET "+prefix+"/hello", "GET "+prefix+"/colon:colon")
		for _, verb := range []string{"GET", "PATCH"} {
			want = append(want, verb+" "+prefix+"/items/{id}", verb+` ?"`+prefix+`" + ITEM_PATH + "/latest"`)
		}
	}
	slices.Sort(want)
	equal(t, "routes", routesIn(t, `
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
        `, noOtherClass), want)
}

func TestRouteNamesHandlerAndLine(t *testing.T) {
	routes, err := syntax.NewParser().Routes(t.Context(), []byte("class Bare {\n @GetMapping\n void root() {}\n}\n"), noOtherClass)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "routes", routes, []syntax.Route{{Method: "GET", Path: "/", Line: 2, Handler: "root"}})
}

func TestRoutesReportAFailedLookup(t *testing.T) {
	broken := errors.New("blob not found")
	source := "import a.K; class A { @GetMapping(K.PATH) void a() {} }"
	_, err := syntax.NewParser().Routes(t.Context(), []byte(source), func(string) (syntax.Constants, error) { return nil, broken })
	if !errors.Is(err, broken) || !strings.Contains(err.Error(), "a.K") {
		t.Errorf("got %v", err)
	}
}

func TestConstants(t *testing.T) {
	const source = `package a.b;
class K {
    static final String SELF = SELF + "x", ONE = "1", TWO = ONE + K.ONE, SMILE = "\uD83D\uDE00", TAB = "\t\101";
    static final String OTHER = Else.WHERE;
    static final int NUMBER = 3;
    final String field = "f";
}`
	tests := []struct {
		class string
		want  syntax.Constants
	}{
		{"a.b.K", syntax.Constants{"ONE": "1", "TWO": "11", "SMILE": "\U0001F600", "TAB": "\tA"}},
		{"a.c.K", nil}, // the file declares another package
		{"a.b.L", nil},
	}
	for _, test := range tests {
		t.Run(test.class, func(t *testing.T) {
			constants, err := syntax.NewParser().Constants(t.Context(), []byte(source), test.class)
			if err != nil {
				t.Fatal(err)
			}
			equal(t, "constants", constants, test.want)
		})
	}
}
