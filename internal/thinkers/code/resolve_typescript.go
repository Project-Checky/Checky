package code

import (
	"cmp"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/kind"
)

// typescriptResolver finds the files behind the imports of TypeScript: relative paths, the paths aliases and baseUrl of
// the tsconfig at the snapshot commit (extends is not followed), then the extensions .ts, .tsx, .d.ts and /index.ts. A
// bare package name is external. Re-exports and dynamic imports count as imports.
type typescriptResolver struct {
	src     *sources
	paths   []string
	tree    map[string]bool // every file of the snapshot
	baseURL string          // "" when the tsconfig states none
	aliases []alias         // the longest prefix first
}

// alias maps an import name, or a pattern with one star, to files.
type alias struct {
	prefix, suffix string
	star           bool
	targets        []string
	byHand         bool // stated in the configuration of the repository and not read from the build
}

func newAlias(pattern string, targets []string) alias {
	prefix, suffix, star := strings.Cut(pattern, "*")
	return alias{prefix: prefix, suffix: suffix, star: star, targets: targets}
}

func (a alias) samePattern(other alias) bool {
	return a.prefix == other.prefix && a.suffix == other.suffix && a.star == other.star
}

// match returns the part of an import name the star stands for.
func (a alias) match(name string) (middle string, ok bool) {
	if !a.star {
		return "", name == a.prefix
	}
	rest, ok := strings.CutPrefix(name, a.prefix)
	if !ok {
		return "", false
	}
	return strings.CutSuffix(rest, a.suffix)
}

func newTypeScriptResolver(src *sources, tree map[string]bool, settings kind.TypeScript, options compilerOptions) *typescriptResolver {
	r := &typescriptResolver{src: src, paths: src.of("typescript"), tree: tree}
	folder := folderOf(settings.TSConfig)
	root := path.Clean(folder)
	if options.baseURL != nil {
		r.baseURL = joined(folder, *options.baseURL)
		root = r.baseURL
	}
	for _, stated := range options.paths {
		var targets []string
		for _, target := range stated.targets {
			targets = append(targets, joined(root, target))
		}
		r.add(newAlias(stated.pattern, targets))
	}
	for _, pattern := range slices.Sorted(maps.Keys(settings.Aliases)) { // relative to the root of the repository
		byHand := newAlias(pattern, []string{path.Clean(settings.Aliases[pattern])})
		byHand.byHand = true
		r.add(byHand)
	}
	slices.SortStableFunc(r.aliases, func(a, b alias) int {
		return cmp.Or(cmp.Compare(len(b.prefix), len(a.prefix)), cmp.Compare(a.prefix, b.prefix))
	})
	return r
}

// add adds an alias. A later one with the same pattern replaces the earlier one.
func (r *typescriptResolver) add(a alias) {
	r.aliases = append(slices.DeleteFunc(r.aliases, a.samePattern), a)
}

func (r *typescriptResolver) resolve(graph *fileGraph) {
	for _, file := range r.paths {
		for _, imp := range r.src.files[file].Imports {
			target := r.lookup(file, imp.Name)
			switch target.what {
			case resolved:
				graph.link(file, target.path, imp.Line, resolvedEdge)
			case heuristic:
				graph.link(file, target.path, imp.Line, heuristicEdge)
			}
			graph.count("typescript", target.what, kind.UnresolvedImport{File: file, Line: imp.Line, Name: imp.Name})
		}
	}
}

// target is what an import name leads to. path is set for a file of the repository.
type target struct {
	what outcome
	path string
}

func (r *typescriptResolver) lookup(file, name string) target {
	if name == "." || name == ".." || strings.HasPrefix(name, "./") || strings.HasPrefix(name, "../") {
		if found, ok := r.probe(joined(folderOf(file), name)); ok {
			return found
		}
		return target{what: unresolved}
	}
	for _, a := range r.aliases {
		middle, ok := a.match(name)
		if !ok {
			continue
		}
		for _, pattern := range a.targets {
			found, ok := r.probe(strings.ReplaceAll(pattern, "*", middle))
			if !ok {
				continue
			}
			if a.byHand && found.what == resolved {
				found.what = heuristic // not read from the build, so it can be wrong
			}
			return found
		}
		return target{what: unresolved}
	}
	if r.baseURL != "" {
		if found, ok := r.probe(joined(r.baseURL, name)); ok {
			return found
		}
	}
	return target{what: external}
}

var typescriptSuffixes = []string{"", ".ts", ".tsx", ".d.ts", "/index.ts", "/index.tsx"}

// probe looks for the file of a path without extension. The real target of an index file is behind a re-export, so such
// a file is a heuristic one.
func (r *typescriptResolver) probe(base string) (target, bool) {
	base = strings.TrimPrefix(base, "./")
	var candidates []string
	for _, suffix := range typescriptSuffixes {
		candidates = append(candidates, base+suffix)
	}
	if stem, ok := strings.CutSuffix(base, ".js"); ok {
		candidates = append(candidates, stem+".ts")
	}
	for i, candidate := range candidates {
		if r.src.files[candidate].Language != "typescript" {
			continue
		}
		if i < len(typescriptSuffixes) && strings.HasPrefix(typescriptSuffixes[i], "/index") {
			return target{heuristic, candidate}, true
		}
		return target{resolved, candidate}, true
	}
	for _, candidate := range candidates {
		if r.tree[candidate] {
			return target{excluded, candidate}, true
		}
	}
	return target{}, false
}

// joined returns the normal form of a path relative to a folder. An absolute path stays as it is.
func joined(folder, relative string) string {
	if path.IsAbs(relative) {
		return path.Clean(relative)
	}
	return path.Clean(path.Join(folder, relative))
}
