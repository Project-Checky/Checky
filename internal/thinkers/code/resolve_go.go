package code

import (
	"cmp"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/kind"
)

// goResolver finds the files behind the imports of Go.
//
// An import names a package, which is a folder below the module path of a go.mod. The edge goes to the file of that
// folder that declares the name the code uses ("alias.Name"), to every file when build variants declare it more than
// once, and for a blank import to the files with an init function. An import of a folder of the repository whose names
// are used only through methods and fields is unresolved. Names of the own package need no import: a used name that
// another file of the folder declares is a heuristic edge, as in Java.
type goResolver struct {
	src      *sources
	paths    []string
	modules  []goModule                     // the longest module path first
	declared map[string]map[string][]string // folder -> name -> files that declare it
	packages map[string]string              // folder -> the package name its production files state
}

type goModule struct{ path, folder string }

// newGoResolver takes the folder of every module by its path, "" for the root of the repository.
func newGoResolver(src *sources, modules map[string]string) *goResolver {
	r := &goResolver{src: src, paths: src.of("go"), declared: make(map[string]map[string][]string), packages: make(map[string]string)}
	for _, name := range slices.SortedFunc(maps.Keys(modules), func(a, b string) int {
		return cmp.Or(cmp.Compare(len(b), len(a)), cmp.Compare(a, b))
	}) {
		r.modules = append(r.modules, goModule{name, modules[name]})
	}
	for _, file := range r.paths {
		folder, symbols := folderOf(file), src.files[file]
		for _, name := range symbols.Names {
			if r.declared[folder] == nil {
				r.declared[folder] = make(map[string][]string)
			}
			r.declared[folder][name] = append(r.declared[folder][name], file)
		}
		if _, known := r.packages[folder]; !known || src.isProduction(file) {
			r.packages[folder] = strings.TrimSuffix(symbols.Package, "_test")
		}
	}
	return r
}

func (r *goResolver) resolve(graph *fileGraph) {
	for _, file := range r.paths {
		symbols := r.src.files[file]
		lines, used := namedLines(symbols)
		for _, imp := range symbols.Imports {
			graph.count("go", r.resolveImport(graph, file, imp, used, lines), kind.UnresolvedImport{File: file, Line: imp.Line, Name: imp.Name})
		}
		for _, name := range used {
			if strings.Contains(name, ".") {
				continue
			}
			for _, target := range r.targets(folderOf(file), name, file) {
				graph.link(file, target, lines[name], heuristicEdge)
				graph.count("go", heuristic, kind.UnresolvedImport{})
			}
		}
	}
}

func (r *goResolver) resolveImport(graph *fileGraph, file string, imp kind.Import, used []string, lines map[string]int) outcome {
	folder, ok := r.folder(imp.Name)
	if !ok {
		return external
	}
	if r.declared[folder] == nil {
		return unresolved
	}
	// a dot import, or only methods and fields are used: the folder is known, the file is not
	what := unresolved
	alias := cmp.Or(imp.Alias.Or(""), r.packages[folder], path.Base(folder))
	if alias == "_" { // imported for its side effects: these are the init functions of the package
		for _, target := range r.targets(folder, "init", file) {
			graph.link(file, target, imp.Line, resolvedEdge)
			what = resolved
		}
	}
	for _, name := range used {
		head, member, _ := strings.Cut(name, ".")
		if member == "" || head != alias {
			continue
		}
		for _, target := range r.targets(folder, member, file) {
			graph.link(file, target, lines[name], resolvedEdge)
			what = resolved
		}
	}
	return what
}

// folder returns the folder of an import path. ok is false for a library.
func (r *goResolver) folder(name string) (folder string, ok bool) {
	for _, module := range r.modules {
		rest, inside := strings.CutPrefix(name, module.path)
		if inside && (rest == "" || rest[0] == '/') {
			return path.Join(module.folder, strings.TrimLeft(rest, "/")), true
		}
	}
	return "", false
}

// targets returns the files of a folder that declare a name. Production code never resolves to a test file.
func (r *goResolver) targets(folder, name, file string) []string {
	found := without(r.declared[folder][name], file)
	if r.src.isProduction(file) {
		found = r.src.production(found)
	}
	return found
}
