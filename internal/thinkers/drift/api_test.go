package drift

import (
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/kind"
)

// endpointAt returns an endpoint of the code from "GET /a get A.java", or of a description file with " spec" at the end. A
// handler "-" has no name.
func endpointAt(text string) kind.APIEndpoint {
	parts := strings.Fields(text)
	e := kind.APIEndpoint{Method: parts[0], Path: parts[1], Handler: strings.Trim(parts[2], "-"), File: parts[3], Line: new(3), Module: new("orders"), Source: fromAnnotation}
	if len(parts) > 4 {
		e.Source = parts[4]
	}
	return e
}

func surfaceOf(texts ...string) *side {
	s := sideOf("a", nil)
	var endpoints []kind.APIEndpoint
	for _, text := range texts {
		endpoints = append(endpoints, endpointAt(text))
	}
	s.api = newSurface("surface", endpoints)
	return s
}

func TestEndpointsAddedRemovedAndMoved(t *testing.T) {
	t.Parallel()
	described := endpointAt("GET /a getA openapi.yaml spec")
	described.Line = nil
	at := func(line int, text string) kind.APIEndpoint {
		e := endpointAt(text)
		e.Line = &line
		return e
	}
	older, newer := sideOf("a", nil), sideOf("a", nil)
	older.api = newSurface("older", []kind.APIEndpoint{
		described, at(5, "GET /a get A.java"), at(9, "POST /a post A.java"), at(12, "GET /gone gone A.java"),
	})
	newer.api = newSurface("newer", []kind.APIEndpoint{
		described, at(7, "GET /a get B.java"), at(9, "POST /a post A.java"), at(11, "DELETE /a delete B.java"),
	})
	items := byTitle(compare(t, older, newer).endpoints())
	if got := keys(items); !slices.Equal(got, []string{"Endpoint moved: GET /a", "Endpoint removed: GET /gone", "New endpoint: DELETE /a"}) {
		t.Fatalf("got %v", got)
	}
	moved := items["Endpoint moved: GET /a"] // the entry of the code counts, not the one of the description file
	equal(t, "measures", kind.DriftMeasures{
		Method: "GET", Path: "/a", Handler: new("get"), File: "B.java", Line: kind.Some(7), HandlerBefore: new("get"), FileBefore: "A.java",
	}, moved.Measures)
	if moved.Type != kind.DriftAPIChanged || moved.summary != "Between x and y the endpoint GET /a moved from get in A.java to get in B.java." {
		t.Errorf("got %+v", moved)
	}
	if gone := items["Endpoint removed: GET /gone"]; gone.Type != kind.DriftAPIRemoved || gone.Locations != nil ||
		gone.summary != "Between x and y the endpoint GET /gone was removed (it was gone in A.java)." {
		t.Errorf("got %+v", gone)
	}
	if added := items["New endpoint: DELETE /a"]; added.Magnitude != 1.0/3 || !slices.Equal(added.Modules, []string{"orders"}) ||
		added.summary != "Between x and y the endpoint DELETE /a was added (delete in B.java)." {
		t.Errorf("got %+v", added)
	}
	if got := compare(t, older, sideOf("a", nil)).endpoints(); got != nil {
		t.Errorf("got %+v without a surface", got)
	}
}

func TestAnEndpointWithAnotherPathIsOneItem(t *testing.T) {
	t.Parallel()
	items := byTitle(compare(t,
		surfaceOf("GET /course/{id}/rating rating web/Rating.java", "GET /kept kept web/Rating.java", "PUT /core/account save core/web/Account.java"),
		surfaceOf("GET /courses/{id}/rating rating web/Rating.java", "GET /kept kept web/Rating.java", "PUT /account save account/web/Account.java"),
	).endpoints())
	renamed, moved := items["Endpoint path changed: GET /course/{id}/rating to /courses/{id}/rating"], items["Endpoint path changed: PUT /core/account to /account"]
	if len(items) != 2 || renamed.Type != kind.DriftAPIPathChanged || moved.Type != kind.DriftAPIPathChanged {
		t.Fatalf("got %v", keys(items))
	}
	equal(t, "item", kind.DriftItem{
		Type: kind.DriftAPIPathChanged, Title: "Endpoint path changed: GET /course/{id}/rating to /courses/{id}/rating", Direction: kind.Neutral, Magnitude: 1.0 / 3,
		Measures: kind.DriftMeasures{
			Method: "GET", Path: "/courses/{id}/rating", Handler: new("rating"), File: "web/Rating.java", Line: kind.Some(3),
			PathBefore: "/course/{id}/rating", FileBefore: "web/Rating.java",
		},
		Modules: []string{"orders"}, Locations: []kind.Location{{Path: "web/Rating.java", Start: 3, End: 3, Role: "endpoint"}},
	}, renamed.DriftItem)
	if want := "Between x and y the path of the endpoint GET /course/{id}/rating changed to /courses/{id}/rating (rating in web/Rating.java)."; renamed.summary != want {
		t.Errorf("got  %q\nwant %q", renamed.summary, want)
	}
	// the class moved to another folder in the same time: the file name is enough, and the item names both files
	if moved.Measures.File != "account/web/Account.java" || moved.Measures.FileBefore != "core/web/Account.java" ||
		!strings.HasSuffix(moved.summary, "changed to /account (save in account/web/Account.java, before in core/web/Account.java).") {
		t.Errorf("got %+v", moved)
	}
}

func TestWhichEndpointsBelongTogether(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		before, after []string
		want          string // type and later path of each item
	}{
		"a path under other variable names is the same address": {
			[]string{"GET /a/{id} get A.java"}, []string{"GET /a/{userId} get A.java"}, "",
		},
		"the same address with another handler moved, and is shown with its later path": {
			[]string{"GET /a/{id}/files files A.java"}, []string{"GET /a/{userId}/files userFiles A.java"}, "api_changed /a/{userId}/files",
		},
		"a pattern decides which requests match, so it belongs to the address": {
			[]string{"GET /a/{id:[0-9]+} get A.java"}, []string{"GET /a/{name:[a-z]+} get A.java"}, "api_path_changed /a/{name:[a-z]+}",
		},
		"of two handlers of one name that both got another path nothing says which became which": {
			[]string{"GET /a get A.java", "GET /b get A.java"}, []string{"GET /c get A.java", "GET /d get A.java"},
			"api_added /c, api_added /d, api_removed /a, api_removed /b",
		},
		"only one of them got another path": {
			[]string{"GET /a get A.java", "GET /b get A.java"}, []string{"GET /a get A.java", "GET /c get A.java"}, "api_path_changed /c",
		},
		"one removed endpoint and two added ones": {
			[]string{"GET /a get A.java"}, []string{"GET /c get A.java", "GET /d get A.java"}, "api_added /c, api_added /d, api_removed /a",
		},
		"another method or another handler name is another endpoint": {
			[]string{"GET /a get A.java"}, []string{"POST /c get A.java", "GET /d find A.java"}, "api_added /c, api_added /d, api_removed /a",
		},
		"an entry without a handler name is never paired": {
			[]string{"GET /a - openapi.yaml"}, []string{"GET /c - openapi.yaml"}, "api_added /c, api_removed /a",
		},
		"an entry of a description file is paired within its file": {
			[]string{"GET /status getStatus openapi.yaml spec"}, []string{"GET /state getStatus openapi.yaml spec"}, "api_path_changed /state",
		},
		"description files share their name and their operation ids": {
			[]string{"GET /billing/status getStatus billing/openapi.yaml spec"}, []string{"GET /search/status getStatus search/openapi.yaml spec"},
			"api_added /search/status, api_removed /billing/status",
		},
		"the earlier class is still there with another endpoint": {
			[]string{"GET /v1/users list v1/Users.java", "GET /v1/me me v1/Users.java"}, []string{"GET /v2/users list v2/Users.java", "GET /v1/me me v1/Users.java"},
			"api_added /v2/users, api_removed /v1/users",
		},
		"the later class was there before": {
			[]string{"GET /v1/users list v1/Users.java", "GET /v2/me me v2/Users.java"}, []string{"GET /v2/users list v2/Users.java", "GET /v2/me me v2/Users.java"},
			"api_added /v2/users, api_removed /v1/users",
		},
		"each handler is paired within its own file, not refused as two candidates": {
			[]string{"GET /v1/users list v1/Users.java", "GET /v2/users list v2/Users.java"},
			[]string{"GET /v1/people list v1/Users.java", "GET /v2/people list v2/Users.java"},
			"api_path_changed /v1/people, api_path_changed /v2/people",
		},
		// a/X.java is still there and cannot say which of its handlers became which, so it takes no part
		"a class that stayed does not stand between one that moved and its handler": {
			[]string{"GET /a1 get a/X.java", "GET /a2 get a/X.java", "GET /b get b/X.java"}, []string{"GET /a3 get a/X.java", "GET /c get c/X.java"},
			"api_added /a3, api_path_changed /c, api_removed /a1, api_removed /a2",
		},
		"a handler of a split or renamed class, when the path ends the same": {
			[]string{"GET /core/courses/{id} getCourse core/CourseResource.java"},
			[]string{"GET /course/courses/{courseId} getCourse course/CourseOverviewResource.java"}, "api_path_changed /course/courses/{courseId}",
		},
		"the earlier class still serves an endpoint, so it was not split or renamed as a whole": {
			[]string{"GET /core/courses/{id} getCourse core/CourseResource.java", "GET /core/kept kept core/CourseResource.java"},
			[]string{"GET /course/courses/{courseId} getCourse course/CourseOverviewResource.java", "GET /core/kept kept core/CourseResource.java"},
			"api_added /course/courses/{courseId}, api_removed /core/courses/{id}",
		},
		"the later class served an endpoint before, so a handler of that name may be new there": {
			[]string{"GET /core/courses/{id} getCourse core/CourseResource.java", "GET /course/there there course/CourseOverviewResource.java"},
			[]string{"GET /course/courses/{courseId} getCourse course/CourseOverviewResource.java", "GET /course/there there course/CourseOverviewResource.java"},
			"api_added /course/courses/{courseId}, api_removed /core/courses/{id}",
		},
		"a second candidate in any file": {
			[]string{"GET /core/courses/{id} getCourse core/CourseResource.java"},
			[]string{"GET /course/courses/{courseId} getCourse course/CourseOverviewResource.java", "GET /exam/courses/{id} getCourse exam/ExamResource.java"},
			"api_added /course/courses/{courseId}, api_added /exam/courses/{id}, api_removed /core/courses/{id}",
		},
		"a path that ends otherwise is another resource": {
			[]string{"GET /audits/{id} get AuditResource.java"}, []string{"GET /courses/{id}/home get CourseHomeResource.java"},
			"api_added /courses/{id}/home, api_removed /audits/{id}",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var got []string
			for _, i := range compare(t, surfaceOf(tt.before...), surfaceOf(tt.after...)).endpoints() {
				got = append(got, i.Type+" "+i.Measures.Path)
			}
			slices.Sort(got)
			if text := strings.Join(got, ", "); text != tt.want {
				t.Errorf("got  %s\nwant %s", text, tt.want)
			}
		})
	}
}

func TestAnUnresolvedPathIsNeitherRemovedNorAdded(t *testing.T) {
	t.Parallel()
	unknown := endpointAt("GET ? list A.java")
	unknown.UnresolvedPath = true
	older, newer := surfaceOf("GET /users list A.java"), sideOf("a", nil)
	newer.api = newSurface("newer", []kind.APIEndpoint{unknown})
	items := compare(t, older, newer).endpoints()
	if len(items) != 1 || items[0].Type != kind.DriftAPIPathUnresolved || !items[0].alwaysKept() || !slices.Equal(items[0].Modules, []string{"orders"}) {
		t.Fatalf("got %+v", items)
	}
	equal(t, "measures", kind.DriftMeasures{CountBefore: new(0), CountAfter: new(1)}, items[0].Measures)
	if want := "Between x and y endpoint paths could not be resolved for 0 entries at the earlier snapshot and 1 at the later snapshot."; items[0].summary != want {
		t.Errorf("got %q", items[0].summary)
	}
}

func TestPathEnd(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]string{
		"/api/core/courses/{courseId}": "courses/{}", "/files/{id}/*": "files/{}/*", "/{id}": "/{}",
	} {
		if got := pathEnd(path); got != want {
			t.Errorf("%s: got %s, want %s", path, got, want)
		}
	}
}
