package code

import (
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
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// maxSamples is how many references a dependency between two modules shows.
const maxSamples = 5

// resolveImports makes a graph of files and modules from the imports of every file.
//
// An edge is written only when the target file is known. Nothing is guessed. Each reference of a file falls into one
// class:
//
//   - resolved: an import that names one file of the repository (flag 0 on the edge).
//   - heuristic: the target is found through a rule that can be wrong (flag 1): a Java wildcard import or access inside
//     a package (both through the type names the file uses), and a TypeScript import that lands on an index file, where
//     the real target is behind a re-export.
//   - external: the import names nothing in the repository (a library).
//   - comment_only: Java only. The import names a file of the repository, but only a comment of the importing file uses
//     the name (a Javadoc link). It is no dependency and gets no edge.
//   - excluded: TypeScript only. The target is a file of the repository that is not analysed source (generated code, an
//     asset, a file outside the source roots).
//   - unresolved: the import points into the repository, but no file was found: a Java import into a package that has
//     files in the repository (often generated code), a wildcard import of such a package with no matching use, several
//     candidate files that cannot be told apart, or a TypeScript relative or alias import without a file.
//
// resolution rate = (resolved + heuristic) / (resolved + heuristic + unresolved).
//
// The rules per language are written at javaResolver, goResolver and typescriptResolver. The module, role and TypeScript
// settings come from the module.map note. See docs/adr/0032 and 0307.
type resolveImports struct{}

func (resolveImports) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "resolve.imports", Version: "1.2.0", Type: thinker.Deterministic, Level: 1, Stage: 1,
		Frame: note.SnapshotFrame, Detail: thinker.AllFrames,
		Consumes: thinker.Needs("code.symbols", "module.map"),
		Produces: []string{"code.dependency_graph"},
	}
}

func (resolveImports) Run(ctx context.Context, rc *thinker.Run) error {
	symbols, err := rc.One[kind.CodeSymbols](ctx, "code.symbols")
	if err != nil {
		return err
	}
	moduleMaps, err := rc.Inputs[kind.ModuleMap](ctx, "module.map")
	if err != nil || symbols == nil || len(moduleMaps) == 0 {
		return err
	}
	moduleMap := moduleMaps[len(moduleMaps)-1]
	table, err := rc.Attachment[kind.SymbolTable](symbols.Note)
	if err != nil {
		return err
	}
	layout, err := config.NewLayout(moduleMap.Payload)
	if err != nil {
		return err
	}
	src := newSources(table.Files, layout)
	graph, err := resolveAll(ctx, rc, src, moduleMap.Payload.TypeScript)
	if err != nil {
		return err
	}
	return writeGraph(rc, src, graph, thinker.From(symbols.ID, moduleMap.ID))
}

// resolveAll runs the resolver of every language the snapshot has.
func resolveAll(ctx context.Context, rc *thinker.Run, src *sources, settings kind.TypeScript) (*fileGraph, error) {
	graph := newFileGraph()
	newJavaResolver(src).resolve(graph)
	if src.has("php") {
		newPHPResolver(src).resolve(graph)
	}
	if !src.has("go") && !src.has("typescript") {
		return graph, nil
	}
	tree, err := rc.Git.Tree(ctx, rc.Frame.Commit)
	if err != nil {
		return nil, err
	}
	if src.has("go") {
		modules, err := goModules(ctx, rc, tree)
		if err != nil {
			return nil, err
		}
		newGoResolver(src, modules).resolve(graph)
	}
	if src.has("typescript") {
		paths := make(map[string]bool, len(tree))
		for _, entry := range tree {
			paths[entry.Path] = true
		}
		options, err := readTSConfig(ctx, rc, settings.TSConfig, paths)
		if err != nil {
			return nil, err
		}
		newTypeScriptResolver(src, paths, settings, options).resolve(graph)
	}
	return graph, nil
}

var goModuleLine = regexp.MustCompile(`(?m)^module[\s\v]+(\S+)`)

// goModules returns the folder of every Go module by its path, from the go.mod files of the snapshot.
func goModules(ctx context.Context, rc *thinker.Run, tree []gitrepo.TreeEntry) (map[string]string, error) {
	modules := make(map[string]string)
	for _, entry := range tree {
		if path.Base(entry.Path) != "go.mod" {
			continue
		}
		data, err := rc.Git.Blob(ctx, entry.Blob)
		if err != nil {
			return nil, err
		}
		if stated := goModuleLine.FindStringSubmatch(gitrepo.Text(data)); stated != nil {
			modules[strings.Trim(stated[1], `"`)] = folderOf(entry.Path)
		}
	}
	return modules, nil
}

// readTSConfig returns the compiler options at the snapshot. Without a readable file the aliases are lost, and the
// imports through them show up as unresolved.
func readTSConfig(ctx context.Context, rc *thinker.Run, file string, tree map[string]bool) (compilerOptions, error) {
	if !tree[file] {
		return compilerOptions{}, nil
	}
	text, err := rc.Git.FileText(ctx, rc.Frame.Commit, file)
	if err != nil {
		return compilerOptions{}, err
	}
	options, err := parseTSConfig(text)
	if err != nil {
		rc.Reject(note.Rejection{
			What: "tsconfig", Reason: fmt.Sprintf("%s could not be read: %v", file, err), Kind: "code.dependency_graph", Summary: file,
		})
	}
	return options, nil
}

// folderOf returns the folder of a path, "" for a file in the root folder.
func folderOf(file string) string {
	folder, _ := path.Split(file)
	return strings.TrimSuffix(folder, "/")
}

// sources are the parsed files of a snapshot and where each belongs.
type sources struct {
	files  map[string]kind.FileSymbols
	paths  []string // sorted
	places map[string]place
}

type place struct {
	role, module, group string // module and group are "" for a file outside every module
}

func newSources(files map[string]kind.FileSymbols, layout *config.Layout) *sources {
	s := &sources{files: files, paths: slices.Sorted(maps.Keys(files)), places: make(map[string]place, len(files))}
	for _, file := range s.paths {
		module, group := layout.Module(file)
		s.places[file] = place{layout.Role(file), module, group}
	}
	return s
}

// of returns the paths of the files in a language, sorted.
func (s *sources) of(language string) []string {
	var paths []string
	for _, file := range s.paths {
		if s.files[file].Language == language {
			paths = append(paths, file)
		}
	}
	return paths
}

func (s *sources) has(language string) bool {
	return slices.ContainsFunc(s.paths, func(file string) bool { return s.files[file].Language == language })
}

func (s *sources) isProduction(file string) bool { return s.places[file].role == config.RoleProduction }

// production returns the files among paths that are production code.
func (s *sources) production(paths []string) []string {
	var found []string
	for _, file := range paths {
		if s.isProduction(file) {
			found = append(found, file)
		}
	}
	return found
}

// namedLines returns the names a file uses with the first line of each, and the names sorted.
func namedLines(file kind.FileSymbols) (lines map[string]int, names []string) {
	lines = make(map[string]int, len(file.Refs))
	for _, ref := range file.Refs {
		lines[ref.Name] = ref.Line
	}
	return lines, slices.Sorted(maps.Keys(lines))
}

// writeGraph emits the note: the edges between files in the attachment, and their sum per pair of modules.
func writeGraph(rc *thinker.Run, src *sources, graph *fileGraph, from thinker.EmitOption) error {
	index := make(map[string]int, len(src.paths))
	for i, file := range src.paths {
		index[file] = i
	}
	attachment := kind.FileGraph{Files: src.paths, Modules: src.modules()}
	unmapped := 0
	for _, file := range src.paths {
		module, test := -1, 1
		if name := src.places[file].module; name != "" {
			module, _ = slices.BinarySearch(attachment.Modules, name)
		}
		if src.isProduction(file) {
			test = 0
			if module < 0 {
				unmapped++
			}
		}
		attachment.FileModule = append(attachment.FileModule, module)
		attachment.FileTest = append(attachment.FileTest, test)
	}
	edges := graph.sorted()
	var production []fileEdge
	for _, e := range edges {
		numbered := kind.FileEdge{index[e.src], index[e.dst], e.line, e.flag}
		if src.isProduction(e.src) && src.isProduction(e.dst) {
			production = append(production, e)
			attachment.Edges = append(attachment.Edges, numbered)
		} else {
			attachment.TestEdges = append(attachment.TestEdges, numbered)
		}
	}
	payload := kind.DependencyGraph{
		Commit: rc.Frame.Commit, Modules: src.moduleNodes(), ModuleEdges: moduleEdges(src, production), Resolution: graph.resolution(),
		FileEdges: len(attachment.Edges), TestEdges: len(attachment.TestEdges), UnmappedProductionFiles: unmapped,
	}
	summary := fmt.Sprintf("Dependency graph of %s at %s: %d modules, %d module edges, %d file edges, resolution rate %s%%",
		rc.Repo.Name, rc.Frame.Label, len(payload.Modules), len(payload.ModuleEdges), payload.FileEdges,
		textutil.Percent(payload.Resolution.Rate, 1))
	draft := rc.Draft("code.dependency_graph", summary, payload, note.About("repo", rc.Repo.Name))
	draft.Attachment = attachment
	if _, err := rc.Emit(draft, from); err != nil {
		return err
	}
	rc.Logf("%s", summary)
	return nil
}

// modules returns the names of all modules, also of those that hold only tests, sorted.
func (s *sources) modules() []string {
	names := make(map[string]bool)
	for _, p := range s.places {
		if p.module != "" {
			names[p.module] = true
		}
	}
	return slices.Sorted(maps.Keys(names))
}

// moduleNodes returns the modules with production code, sorted by name.
func (s *sources) moduleNodes() []kind.ModuleNode {
	nodes := make(map[string]*kind.ModuleNode)
	for _, file := range s.paths {
		p := s.places[file]
		if p.module == "" || p.role != config.RoleProduction {
			continue
		}
		if nodes[p.module] == nil {
			nodes[p.module] = &kind.ModuleNode{Name: p.module, Group: p.group}
		}
		nodes[p.module].Files++
		nodes[p.module].LOC += s.files[file].LOC
	}
	var sorted []kind.ModuleNode
	for _, name := range slices.Sorted(maps.Keys(nodes)) {
		sorted = append(sorted, *nodes[name])
	}
	return sorted
}

// moduleEdges sums up the edges between files of different modules, sorted by the two modules.
func moduleEdges(src *sources, edges []fileEdge) []kind.ModuleEdge {
	type pair struct{ src, dst string }
	between := make(map[pair][]fileEdge)
	for _, e := range edges {
		p := pair{src.places[e.src].module, src.places[e.dst].module}
		if p.src != "" && p.dst != "" && p.src != p.dst {
			between[p] = append(between[p], e)
		}
	}
	pairs := slices.SortedFunc(maps.Keys(between), func(a, b pair) int {
		return cmp.Or(cmp.Compare(a.src, b.src), cmp.Compare(a.dst, b.dst))
	})
	var found []kind.ModuleEdge
	for _, p := range pairs {
		references := between[p]
		// the surest references are the samples. The edges are sorted by file already
		slices.SortStableFunc(references, func(a, b fileEdge) int { return cmp.Compare(a.flag, b.flag) })
		edge := kind.ModuleEdge{Src: p.src, Dst: p.dst, Weight: len(references)}
		for _, e := range references[:min(len(references), maxSamples)] {
			edge.Samples = append(edge.Samples, kind.FileReference{SrcFile: e.src, DstFile: e.dst, Line: e.line, Heuristic: e.flag != resolvedEdge})
		}
		found = append(found, edge)
	}
	return found
}
