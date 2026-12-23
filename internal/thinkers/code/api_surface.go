package code

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/syntax"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// The sources of an endpoint.
const (
	fromAnnotation = "annotation"
	fromSpec       = "spec"
)

// apiSurface lists the HTTP endpoints of a snapshot, from the Java annotations of Spring and JAX-RS and from the API
// descriptions in the repository.
type apiSurface struct{}

func (apiSurface) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "api.surface", Version: "1.3.0", Type: thinker.Deterministic, Level: 1, Stage: 3, Frame: note.SnapshotFrame,
		Consumes: slices.Concat(thinker.Own("repo.snapshot"), thinker.Optional("api.spec")),
		Produces: []string{"api.surface"},
	}
}

func (apiSurface) Run(ctx context.Context, rc *thinker.Run) error {
	snapshot, err := rc.One[kind.RepoSnapshot](ctx, "repo.snapshot")
	if err != nil || snapshot == nil {
		return err
	}
	tree, err := rc.Attachment[kind.SnapshotFiles](snapshot.Note)
	if err != nil {
		return err
	}
	endpoints, err := annotatedEndpoints(ctx, rc, tree.Files)
	if err != nil {
		return err
	}
	described, specs, err := describedEndpoints(ctx, rc, tree.Files)
	if err != nil {
		return err
	}
	endpoints = append(endpoints, described...)
	slices.SortStableFunc(endpoints, compareEndpoints)

	payload := kind.APISurface{
		Commit: rc.Frame.Commit, Endpoints: len(endpoints), ByModule: make(map[string]int), BySource: make(map[string]int),
	}
	for _, endpoint := range endpoints {
		payload.ByModule[deref(endpoint.Module)]++
		payload.BySource[endpoint.Source]++
	}
	draft := rc.Draft("api.surface", fmt.Sprintf("This snapshot exposes %d HTTP endpoint entries.", len(endpoints)), payload,
		note.About("repo", rc.Repo.Name))
	draft.Attachment = kind.APIEndpoints{Endpoints: endpoints}
	_, err = rc.Emit(draft, thinker.From(append([]string{snapshot.ID}, specs...)...))
	return err
}

func compareEndpoints(a, b kind.APIEndpoint) int {
	return cmp.Or(
		cmp.Compare(a.Path, b.Path), cmp.Compare(a.Method, b.Method), cmp.Compare(a.File, b.File),
		cmp.Compare(lineOf(a), lineOf(b)), cmp.Compare(a.Handler, b.Handler),
	)
}

// lineOf returns the line of an endpoint, 0 for one without.
func lineOf(endpoint kind.APIEndpoint) int {
	if endpoint.Line == nil {
		return 0
	}
	return *endpoint.Line
}

// annotatedEndpoints reads the production files of Java, in the order of the snapshot.
func annotatedEndpoints(ctx context.Context, rc *thinker.Run, tree []kind.SnapshotFile) ([]kind.APIEndpoint, error) {
	var java []kind.SnapshotFile
	var blobs []string
	for _, file := range tree {
		if deref(file.Language) == "java" && file.Role == config.RoleProduction {
			java = append(java, file)
			blobs = append(blobs, file.Blob)
		}
	}
	classes := newClassFinder(rc.Git, java)
	routes := make([][]syntax.Route, len(java))
	var odd unreadable
	err := eachBlob(ctx, rc.Git, blobs, func(ctx context.Context, parser *syntax.Parser, i int, read func() ([]byte, error)) error {
		data, err := read()
		if err != nil {
			return err
		}
		routes[i], err = parser.Routes(ctx, data, func(class string) (syntax.Constants, error) {
			return classes.constants(ctx, parser, class)
		})
		if err != nil {
			return odd.add(ctx, java[i].Path, err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	odd.report(rc, "api.surface")

	var endpoints []kind.APIEndpoint
	for i, file := range java {
		for _, route := range routes[i] {
			endpoints = append(endpoints, kind.APIEndpoint{
				Method: route.Method, Path: route.Path, File: file.Path, Line: &route.Line, Handler: route.Handler, Module: file.Module,
				Source: fromAnnotation, UnresolvedPath: route.Unresolved,
			})
		}
	}
	return endpoints, nil
}

// describedEndpoints returns the operations of the API descriptions of this commit, and the ids of their notes.
func describedEndpoints(ctx context.Context, rc *thinker.Run, tree []kind.SnapshotFile) (endpoints []kind.APIEndpoint, specs []string, err error) {
	notes, err := rc.Inputs[kind.APISpec](ctx, "api.spec")
	if err != nil {
		return nil, nil, err
	}
	for _, spec := range notes {
		if spec.Payload.Commit != rc.Frame.Commit {
			continue
		}
		specs = append(specs, spec.ID)
		var module *string
		if at := slices.IndexFunc(tree, func(file kind.SnapshotFile) bool { return file.Path == spec.Payload.Path }); at >= 0 {
			module = tree[at].Module
		}
		operations, err := rc.Attachment[kind.SpecEndpoints](spec.Note)
		if err != nil {
			return nil, nil, err
		}
		for _, operation := range operations.Endpoints {
			endpoints = append(endpoints, kind.APIEndpoint{
				Method: strings.ToUpper(operation.Method), Path: operation.Path, File: spec.Payload.Path, Line: operation.Line,
				Handler: operation.OperationID, Module: module, Source: fromSpec,
			})
		}
	}
	return endpoints, specs, nil
}

// classFinder finds the constants of a class in another file: a route may be written with one. It is safe for
// concurrent use and reads each class once.
type classFinder struct {
	git    *gitrepo.Repo
	byName map[string][]kind.SnapshotFile // file name -> production files of Java

	mu    sync.Mutex
	known map[string]func() (syntax.Constants, error)
}

func newClassFinder(git *gitrepo.Repo, java []kind.SnapshotFile) *classFinder {
	f := &classFinder{git: git, byName: make(map[string][]kind.SnapshotFile), known: make(map[string]func() (syntax.Constants, error))}
	for _, file := range java {
		name := file.Path[strings.LastIndexByte(file.Path, '/')+1:]
		f.byName[name] = append(f.byName[name], file)
	}
	return f
}

func (f *classFinder) constants(ctx context.Context, parser *syntax.Parser, class string) (syntax.Constants, error) {
	f.mu.Lock()
	read, ok := f.known[class]
	if !ok {
		// the first who asks reads with its parser, the others wait for the result
		read = sync.OnceValues(func() (syntax.Constants, error) { return f.read(ctx, parser, class) })
		f.known[class] = read
	}
	f.mu.Unlock()
	return read()
}

// read returns nil when no file, or more than one, can hold the class.
func (f *classFinder) read(ctx context.Context, parser *syntax.Parser, class string) (syntax.Constants, error) {
	path := strings.ReplaceAll(class, ".", "/") + ".java"
	var found []kind.SnapshotFile
	for _, file := range f.byName[path[strings.LastIndexByte(path, '/')+1:]] {
		if file.Path == path || strings.HasSuffix(file.Path, "/"+path) {
			found = append(found, file)
		}
	}
	if len(found) != 1 {
		return nil, nil
	}
	data, err := f.git.Blob(ctx, found[0].Blob)
	if err != nil {
		return nil, err
	}
	constants, err := parser.Constants(ctx, data, class)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil { // a route that uses the class is then listed with its path unresolved
		return nil, nil
	}
	return constants, nil
}
