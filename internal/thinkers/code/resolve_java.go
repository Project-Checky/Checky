package code

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Project-Checky/Checky/internal/kind"
)

// javaResolver finds the files behind the imports of Java, and of PHP.
//
// Java: an index of fully qualified type names (package + type, nested types included) gives the file. Static imports
// lose the member. The package of an import is the part before the first capitalised segment. Code never resolves from
// production to a test file. Fully qualified names inside the code, reflection and Spring injection by name are out of
// scope.
//
// PHP: the parser writes a PHP name with dots, and the Java rules apply. A use clause names a type, a group and a name
// written in full count too, and a name without a use clause is looked up in the namespace of the file (heuristic). A
// name without a namespace that no file declares is built into PHP: external. "use function", "use const", require and
// include are not read, and a relative name counts from the namespace, not from an alias.
type javaResolver struct {
	src      *sources
	language string
	paths    []string
	types    map[string][]string            // fully qualified type name -> files
	packages map[string]map[string][]string // package -> top-level type name -> files
	// packageOf returns the package a name points into when no file declares the name, "" and false for none.
	packageOf func(name string) (string, bool)
}

func newJavaResolver(src *sources) *javaResolver { return newTypeResolver(src, "java", javaPackage) }

func newPHPResolver(src *sources) *javaResolver { return newTypeResolver(src, "php", phpNamespace) }

func newTypeResolver(src *sources, language string, packageOf func(string) (string, bool)) *javaResolver {
	r := &javaResolver{
		src: src, language: language, paths: src.of(language),
		types: make(map[string][]string), packages: make(map[string]map[string][]string), packageOf: packageOf,
	}
	for _, file := range r.paths {
		symbols := src.files[file]
		names := r.packages[symbols.Package]
		if names == nil {
			names = make(map[string][]string)
			r.packages[symbols.Package] = names
		}
		for _, declared := range symbols.Types {
			full := declared.Qualified
			if symbols.Package != "" {
				full = symbols.Package + "." + full
			}
			r.types[full] = append(r.types[full], file)
			if !strings.Contains(declared.Qualified, ".") {
				names[declared.Name] = append(names[declared.Name], file)
			}
		}
	}
	return r
}

// javaPackage cuts a name at its first capitalised segment, or at the last one.
func javaPackage(name string) (string, bool) {
	parts := strings.Split(name, ".")
	cut := slices.IndexFunc(parts, func(part string) bool {
		first, _ := utf8.DecodeRuneInString(part)
		return unicode.IsUpper(first)
	})
	if cut < 0 {
		cut = len(parts) - 1
	}
	return strings.Join(parts[:cut], "."), true
}

// phpNamespace returns everything before the last segment. A namespace starts with a capital like a class, so the rule
// of Java fails, and a library can share the first segment with the repository (Composer\Pcre next to Composer\Util). A
// name without a namespace that no file declares is built into PHP (\Exception, \count).
func phpNamespace(name string) (string, bool) {
	dot := strings.LastIndexByte(name, '.')
	if dot <= 0 {
		return "", false
	}
	return name[:dot], true
}

func (r *javaResolver) resolve(graph *fileGraph) {
	for _, file := range r.paths {
		r.resolveFile(graph, file)
	}
}

func (r *javaResolver) resolveFile(graph *fileGraph, file string) {
	symbols := r.src.files[file]
	ownPackage := r.packages[symbols.Package]
	lines, used := namedLines(symbols)
	shadowed := make(map[string]bool, len(symbols.Types)+len(symbols.Imports)) // names that mean no type of the own package
	for _, declared := range symbols.Types {
		shadowed[declared.Name] = true
	}
	var wildcards []kind.Import
	for _, imp := range symbols.Imports {
		if imp.Wildcard && !imp.Static && r.types[imp.Name] == nil {
			wildcards = append(wildcards, imp)
			continue
		}
		if !imp.Wildcard {
			shadowed[imp.Name[strings.LastIndexByte(imp.Name, '.')+1:]] = true
		}
		r.resolveImport(graph, file, imp)
	}
	r.resolvePackageAccess(graph, file, used, lines, shadowed)
	for _, imp := range wildcards {
		names, ok := r.packages[imp.Name]
		if !ok {
			graph.count(r.language, external, kind.UnresolvedImport{})
			continue
		}
		what := unresolved
		for _, name := range used {
			if shadowed[name] || ownPackage[name] != nil {
				continue
			}
			if target, ok := r.pick(names[name], file); ok {
				graph.link(file, target, imp.Line, heuristicEdge)
				what = heuristic
			}
		}
		graph.count(r.language, what, kind.UnresolvedImport{File: file, Line: imp.Line, Name: imp.Name + ".*"})
	}
}

func (r *javaResolver) resolveImport(graph *fileGraph, file string, imp kind.Import) {
	candidates, segments := r.typeFiles(imp.Name)
	switch {
	case candidates == nil:
		what := external
		if name, ok := r.packageOf(imp.Name); ok && r.packages[name] != nil {
			what = unresolved
		}
		graph.count(r.language, what, kind.UnresolvedImport{File: file, Line: imp.Line, Name: imp.Name})
	case imp.CommentOnly:
		graph.count(r.language, commentOnly, kind.UnresolvedImport{})
	default:
		line := imp.Line
		if segments <= len(imp.Lines) { // an import over several lines: the line of the type name
			line = imp.Lines[segments-1]
		}
		r.link(graph, file, candidates, reference{resolvedEdge, line}, imp.Name)
	}
}

// resolvePackageAccess links the types of the own package that the file uses and no import explains.
func (r *javaResolver) resolvePackageAccess(graph *fileGraph, file string, used []string, lines map[string]int, shadowed map[string]bool) {
	pkg := r.src.files[file].Package
	ownPackage := r.packages[pkg]
	for _, name := range used {
		if shadowed[name] || ownPackage[name] == nil {
			continue
		}
		candidates := without(ownPackage[name], file)
		if r.src.isProduction(file) {
			candidates = r.src.production(candidates)
		}
		if len(candidates) > 0 {
			r.link(graph, file, candidates, reference{heuristicEdge, lines[name]}, pkg+"."+name)
		}
	}
}

// link adds the edge to the one file that fits, or counts the import as unresolved.
func (r *javaResolver) link(graph *fileGraph, file string, candidates []string, ref reference, name string) {
	if len(candidates) == 1 && candidates[0] == file {
		return // a file that names itself
	}
	target, ok := r.pick(candidates, file)
	if !ok {
		// An open choice needs more than one file. None is left when production code names a type of test code.
		if r.src.isProduction(file) {
			candidates = r.src.production(candidates)
		}
		if len(candidates) > 1 {
			graph.ambiguous++
		}
		graph.count(r.language, unresolved, kind.UnresolvedImport{File: file, Line: ref.line, Name: name})
		return
	}
	graph.link(file, target, ref.line, ref.flag)
	what := resolved
	if ref.flag == heuristicEdge {
		what = heuristic
	}
	graph.count(r.language, what, kind.UnresolvedImport{})
}

// pick returns one file out of several with the same type name: the same module first, then production. Production code
// never resolves to a test file. ok is false when the choice stays open.
func (r *javaResolver) pick(candidates []string, file string) (target string, ok bool) {
	if r.src.isProduction(file) {
		candidates = r.src.production(candidates)
	}
	if len(candidates) > 1 {
		var same []string
		for _, candidate := range candidates {
			if r.src.places[candidate].module == r.src.places[file].module {
				same = append(same, candidate)
			}
		}
		if same != nil {
			candidates = same
		}
	}
	if len(candidates) > 1 {
		if production := r.src.production(candidates); production != nil {
			candidates = production
		}
	}
	if len(candidates) != 1 {
		return "", false
	}
	return candidates[0], true
}

// typeFiles returns the files of the type an import names, and the number of segments that name the type. Segments are
// cut from the right: a static import ends with a member, and a nested type lives in the file of its outer type.
func (r *javaResolver) typeFiles(name string) (files []string, segments int) {
	for {
		if files := r.types[name]; files != nil {
			return files, strings.Count(name, ".") + 1
		}
		dot := strings.LastIndexByte(name, '.')
		if dot < 0 {
			return nil, 0
		}
		name = name[:dot]
	}
}

// without returns the paths but one.
func without(paths []string, dropped string) []string {
	return slices.DeleteFunc(slices.Clone(paths), func(file string) bool { return file == dropped })
}
