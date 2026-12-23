package drift

import (
	"cmp"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/kind"
)

// Endpoints are compared by method and resolved path, when both snapshots have an api.surface note. api_changed is the
// same method and path with another handler or file. A path is compared without the names of its variables: /users/{id}
// and /users/{userId} are one address. An endpoint that kept its method and its handler and has another path is one item
// with both paths, not a removed and an added endpoint, see pathChanges.

const fromAnnotation = "annotation" // the source of an endpoint of the code, all others come from a description file

// route is the address of an endpoint: the method and the path without the names of its variables.
type route struct{ method, path string }

func (r route) compare(other route) int {
	return cmp.Or(strings.Compare(r.method, other.method), strings.Compare(r.path, other.path))
}

func routeOf(e kind.APIEndpoint) route { return route{e.Method, routePath(e.Path)} }

var variableName = regexp.MustCompile(`\{[^}:]*`)

// routePath returns a path as a client addresses it: without the names of its variables. A pattern behind a colon stays,
// because it decides which requests match.
func routePath(p string) string { return variableName.ReplaceAllString(p, "{") }

// pathEnd returns a path from its last fixed segment on: "/api/core/courses/{courseId}" gives "courses/{}".
func pathEnd(p string) string {
	parts := strings.Split(routePath(p), "/")
	for i, part := range slices.Backward(parts) {
		if part != "" && !strings.ContainsAny(part, "{*") {
			return strings.Join(parts[i:], "/")
		}
	}
	return strings.Join(parts, "/")
}

// handler names the code behind an endpoint, whatever its path is.
type handler struct{ method, file, name string }

func handlerOf(e kind.APIEndpoint) handler { return handler{e.Method, e.File, e.Handler} }

type routes map[route]kind.APIEndpoint

// surface is the endpoints of one snapshot.
type surface struct {
	note            string // id
	routes          routes
	unknown         []kind.APIEndpoint // their path could not be resolved
	unknownHandlers map[handler]bool
	files           map[string]bool // that serve an endpoint
}

func newSurface(id string, endpoints []kind.APIEndpoint) *surface {
	s := &surface{note: id, routes: make(routes), unknownHandlers: make(map[handler]bool), files: make(map[string]bool)}
	// code comes before the same route in a description file
	for _, e := range slices.SortedStableFunc(slices.Values(endpoints), compareEndpoints) {
		s.files[e.File] = true
		if e.UnresolvedPath {
			s.unknown = append(s.unknown, e)
			s.unknownHandlers[handlerOf(e)] = true
			continue
		}
		if _, known := s.routes[routeOf(e)]; !known {
			s.routes[routeOf(e)] = e
		}
	}
	return s
}

func compareEndpoints(a, b kind.APIEndpoint) int {
	described := func(e kind.APIEndpoint) int {
		if e.Source == fromAnnotation {
			return 0
		}
		return 1
	}
	return cmp.Or(cmp.Compare(described(a), described(b)), strings.Compare(a.File, b.File),
		cmp.Compare(lineOf(a), lineOf(b)), strings.Compare(a.Handler, b.Handler))
}

func lineOf(e kind.APIEndpoint) int {
	if e.Line == nil {
		return 0
	}
	return *e.Line
}

// onlyIn returns the routes of s that the other snapshot lacks. An endpoint whose handler has an unresolved path there is
// left out: it is not known to be removed or added.
func (s *surface) onlyIn(other *surface) routes {
	only := make(routes)
	for r, e := range s.routes {
		if _, both := other.routes[r]; !both && !other.unknownHandlers[handlerOf(e)] {
			only[r] = e
		}
	}
	return only
}

// pathChanges returns the added endpoints that are a removed endpoint with another path: later route -> earlier endpoint.
// It takes them out of removed and added.
//
// A removed and an added endpoint are one endpoint when they have the same method and the same handler name and their
// class is the same. Three steps, each over what the step before left:
//
//  1. The same file.
//  2. The class moved: a file of the same name. Only an earlier file that serves no endpoint at the later snapshot and a
//     later file that served none at the earlier one take part, so a class of the same name that is still there is another
//     class.
//  3. The class was split or renamed: any file, with the same condition for the two files. A handler name alone says little
//     (get, list, update), so the path must also end the same from its last fixed segment on, and a second candidate in any
//     file refuses the pair.
//
// Only a pair without a second candidate counts. Two handlers of one name in a file that both got another path
// (overloads), or one removed endpoint and two added ones, stay removed and added: nothing here says which belongs to
// which. A handler without a name is never paired. An entry of a description file is paired within its file only: such
// files share their name (openapi.yaml) and their operation ids by convention.
//
// Whether a file is gone or new is read from the endpoint lists, so a class that stays in the code without endpoints
// counts as gone.
func pathChanges(removed, added routes, filesBefore, filesAfter map[string]bool) routes {
	pairs := make(routes)
	pair := func(where func(kind.APIEndpoint) string, before, after func(kind.APIEndpoint) bool, same func(was, is kind.APIEndpoint) bool) {
		was, is := candidates(removed, where, before), candidates(added, where, after)
		for key, from := range was {
			to := is[key]
			if len(from) != 1 || len(to) != 1 || !same(removed[from[0]], added[to[0]]) {
				continue
			}
			pairs[to[0]] = removed[from[0]]
			delete(removed, from[0])
			delete(added, to[0])
		}
	}
	everyone := func(kind.APIEndpoint) bool { return true }
	inCode := func(e kind.APIEndpoint) bool { return e.Source == fromAnnotation }
	always := func(_, _ kind.APIEndpoint) bool { return true }
	pair(func(e kind.APIEndpoint) string { return e.File }, everyone, everyone, always)
	pair(func(e kind.APIEndpoint) string { return path.Base(e.File) },
		func(e kind.APIEndpoint) bool { return inCode(e) && !filesAfter[e.File] },
		func(e kind.APIEndpoint) bool { return inCode(e) && !filesBefore[e.File] }, always)
	// here the files are looked at last, so that a candidate in a file that stayed refuses the pair too
	pair(func(kind.APIEndpoint) string { return "" }, inCode, inCode, func(was, is kind.APIEndpoint) bool {
		return !filesAfter[was.File] && !filesBefore[is.File] && pathEnd(was.Path) == pathEnd(is.Path)
	})
	return pairs
}

// candidates groups the named endpoints by method, class and handler. where says what counts as the class.
func candidates(from routes, where func(kind.APIEndpoint) string, takesPart func(kind.APIEndpoint) bool) map[handler][]route {
	groups := make(map[handler][]route)
	for r, e := range from {
		if e.Handler != "" && takesPart(e) {
			key := handler{e.Method, where(e), e.Handler}
			groups[key] = append(groups[key], r)
		}
	}
	return groups
}

func (d comparison) endpoints() []item {
	older, newer := d.older.api, d.newer.api
	if older == nil || newer == nil {
		return nil
	}
	removed, added := older.onlyIn(newer), newer.onlyIn(older)
	earlierOf := pathChanges(removed, added, older.files, newer.files)
	var out []item
	if len(older.unknown)+len(newer.unknown) > 0 {
		out = append(out, d.unresolved())
	}
	all := maps.Clone(older.routes)
	maps.Copy(all, newer.routes) // an endpoint is shown as it is at the later snapshot
	for _, r := range slices.SortedFunc(maps.Keys(all), route.compare) {
		was, before := older.routes[r]
		is, after := newer.routes[r]
		var i *item
		switch from, moved := earlierOf[r]; {
		case moved:
			i = d.pathChanged(from, is)
		case !before:
			if _, known := added[r]; known {
				i = d.endpoint(kind.DriftAPIAdded, "New endpoint: "+is.Method+" "+is.Path, is)
				i.summary = fmt.Sprintf("%s the endpoint %s %s was added (%s).", d.between, is.Method, is.Path, whereIs(is))
			}
		case !after:
			if _, known := removed[r]; known {
				i = d.endpoint(kind.DriftAPIRemoved, "Endpoint removed: "+was.Method+" "+was.Path, was)
				i.summary = fmt.Sprintf("%s the endpoint %s %s was removed (it was %s).", d.between, was.Method, was.Path, whereIs(was))
			}
		case was.Handler != is.Handler || was.File != is.File:
			i = d.endpoint(kind.DriftAPIChanged, "Endpoint moved: "+is.Method+" "+is.Path, is)
			i.summary = fmt.Sprintf("%s the endpoint %s %s moved from %s to %s.", d.between, is.Method, is.Path, whereIs(was), whereIs(is))
			i.Measures.HandlerBefore, i.Measures.FileBefore = &was.Handler, was.File
		}
		if i == nil {
			continue
		}
		if line := lineOf(is); after && line != 0 {
			i.Locations = []kind.Location{{Path: is.File, Start: line, End: line, Role: "endpoint"}}
		}
		out = append(out, *i)
	}
	return out
}

func (d comparison) pathChanged(was, is kind.APIEndpoint) *item {
	where := whereIs(is)
	if was.File != is.File {
		where += ", before in " + was.File
	}
	i := d.endpoint(kind.DriftAPIPathChanged, fmt.Sprintf("Endpoint path changed: %s %s to %s", is.Method, was.Path, is.Path), is)
	i.summary = fmt.Sprintf("%s the path of the endpoint %s %s changed to %s (%s).", d.between, is.Method, was.Path, is.Path, where)
	i.Measures.PathBefore, i.Measures.FileBefore = was.Path, was.File
	return i
}

// endpoint holds what all items about one endpoint have in common.
func (d comparison) endpoint(typ, title string, e kind.APIEndpoint) *item {
	i := &item{
		DriftItem: kind.DriftItem{
			Type: typ, Title: title, Direction: kind.Neutral,
			Magnitude: share(1, laterOr(len(d.newer.api.routes), len(d.older.api.routes))),
			Measures: kind.DriftMeasures{
				Method: e.Method, Path: e.Path, Handler: &e.Handler, File: e.File, Line: kind.SomeOrNull(e.Line),
			},
		},
		sources: []string{d.older.api.note, d.newer.api.note},
	}
	if e.Module != nil && *e.Module != "" {
		i.Modules = []string{*e.Module}
	}
	return i
}

func whereIs(e kind.APIEndpoint) string {
	return cmp.Or(e.Handler, "no handler name") + " in " + e.File
}

// unresolved counts the endpoints that could not be compared.
func (d comparison) unresolved() item {
	older, newer := d.older.api, d.newer.api
	before, after := len(older.unknown), len(newer.unknown)
	var modules []string
	for _, e := range slices.Concat(older.unknown, newer.unknown) {
		if e.Module != nil && *e.Module != "" {
			modules = append(modules, *e.Module)
		}
	}
	slices.Sort(modules)
	return item{
		DriftItem: kind.DriftItem{
			Type: kind.DriftAPIPathUnresolved, Title: "Endpoint path not resolved", Modules: slices.Compact(modules),
			Direction: kind.Neutral, Measures: kind.DriftMeasures{CountBefore: &before, CountAfter: &after},
		},
		summary: fmt.Sprintf("%s endpoint paths could not be resolved for %d entries at the earlier snapshot and %d at the later snapshot.",
			d.between, before, after),
		sources: []string{older.note, newer.note},
	}
}
