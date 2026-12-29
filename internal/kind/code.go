package kind

// CodeSymbols counts the parsed source files of a snapshot. The symbols are in the attachment, a SymbolTable.
type CodeSymbols struct {
	Commit           string                 `json:"commit" kind:"required"`
	Files            int                    `json:"files" kind:"required"`
	Parsed           int                    `json:"parsed" kind:"required"`
	Failed           int                    `json:"failed"`
	ByLanguage       map[string]SymbolStats `json:"by_language" kind:"free"`
	ByRole           map[string]SymbolStats `json:"by_role" kind:"extra"`
	SyntaxErrors     int                    `json:"syntax_errors" kind:"extra"`      // files the parser recovered in
	SyntaxErrorFiles []string               `json:"syntax_error_files" kind:"extra"` // at most 50 of them
}

// SymbolStats sums up the symbols of a group of files.
type SymbolStats struct {
	Files     int `json:"files"`
	LOC       int `json:"loc"`
	Functions int `json:"functions"`
	Types     int `json:"types"`
}

// SymbolTable is the attachment of a code.symbols note: path -> symbols.
type SymbolTable struct {
	Files map[string]FileSymbols `json:"files"`
}

// FileSymbols are the imports, types and functions of one file.
type FileSymbols struct {
	Language   string     `json:"language"`
	Package    string     `json:"package"`
	LOC        int        `json:"loc"` // non-blank lines
	Complexity int        `json:"complexity"`
	Imports    []Import   `json:"imports"`
	Types      []TypeDecl `json:"types"`
	Functions  []Function `json:"functions"`
	Refs       []NameRef  `json:"refs"`           // names used in the file, for access without an import
	Names      []string   `json:"names,omitzero"` // Go only: the names the file declares for its package
}

// Import is one import of a file.
type Import struct {
	Name        string           `json:"name"`
	Line        int              `json:"line"`
	Static      bool             `json:"static"`
	Wildcard    bool             `json:"wildcard"`
	Kind        string           `json:"kind,omitzero"`         // TypeScript only: import | export | dynamic
	Alias       Optional[string] `json:"alias,omitzero"`        // Go only, null without an alias
	Lines       []int            `json:"lines,omitzero"`        // Java only, for an import over several lines: the line of each word
	CommentOnly bool             `json:"comment_only,omitzero"` // Java only: just a comment uses the import
}

// TypeDecl is a type a file declares.
type TypeDecl struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Start     int    `json:"start"`
	End       int    `json:"end"`
	Qualified string `json:"qualified"` // with the enclosing types in front
}

// Function is a function or method of a file.
type Function struct {
	Name       string `json:"name"`
	Start      int    `json:"start"`
	End        int    `json:"end"`
	Complexity int    `json:"complexity"`
}

// NameRef is a name with the first line that uses it.
type NameRef struct {
	Name string `json:"name"`
	Line int    `json:"line"`
}

// DependencyGraph holds the dependencies between files, summed up to modules. The edges between the files are in
// the attachment, a FileGraph.
type DependencyGraph struct {
	Commit                  string       `json:"commit" kind:"required"`
	Modules                 []ModuleNode `json:"modules" kind:"required"`
	ModuleEdges             []ModuleEdge `json:"module_edges" kind:"required"`
	Resolution              Resolution   `json:"resolution" kind:"free"`
	FileEdges               int          `json:"file_edges" kind:"extra"`
	TestEdges               int          `json:"test_edges" kind:"extra"`
	UnmappedProductionFiles int          `json:"unmapped_production_files" kind:"extra"`
}

// ModuleNode is a module with the size of its production code.
type ModuleNode struct {
	Name  string `json:"name" kind:"required"`
	Group string `json:"group"`
	Files int    `json:"files"`
	LOC   int    `json:"loc"`
}

// ModuleEdge is a dependency between two modules.
type ModuleEdge struct {
	Src     string          `json:"src" kind:"required"`
	Dst     string          `json:"dst" kind:"required"`
	Weight  int             `json:"weight" kind:"required"` // number of file-level references
	Samples []FileReference `json:"samples" kind:"free"`    // up to 5
}

// FileReference is one import from a file to a file.
type FileReference struct {
	SrcFile   string `json:"src_file"`
	DstFile   string `json:"dst_file"`
	Line      int    `json:"line"`
	Heuristic bool   `json:"heuristic"`
}

// Resolution counts what became of the imports of a snapshot.
type Resolution struct {
	ResolutionCounts
	Ambiguous          int                         `json:"ambiguous"`
	ByLanguage         map[string]ResolutionCounts `json:"by_language"`
	UnresolvedExamples []UnresolvedImport          `json:"unresolved_examples"`
}

// ResolutionCounts are the counts of one language or of all.
type ResolutionCounts struct {
	Resolved    int     `json:"resolved"`
	Heuristic   int     `json:"heuristic"`
	External    int     `json:"external"`
	Excluded    int     `json:"excluded"`
	Unresolved  int     `json:"unresolved"`
	CommentOnly int     `json:"comment_only,omitzero"` // listed only where it occurs
	Rate        float64 `json:"rate"`
}

// UnresolvedImport is an import that points into the repository and names no file of it.
type UnresolvedImport struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Name string `json:"name"`
}

// FileGraph is the attachment of a code.dependency_graph note. Files and modules are named by their index.
type FileGraph struct {
	Files      []string   `json:"files"`
	FileModule []int      `json:"file_module"` // per file: index into Modules, -1 without a module
	FileTest   []int      `json:"file_test"`   // per file: 1 when it is no production file
	Modules    []string   `json:"modules"`
	Edges      []FileEdge `json:"edges"`      // between production files
	TestEdges  []FileEdge `json:"test_edges"` // all others
}

// FileEdge is a reference between two files: the index of the source, the index of the target, the line and a
// flag, 0 for a resolved import and 1 for a heuristic (same package, wildcard, index file).
type FileEdge [4]int

// Src returns the index of the file that holds the reference.
func (e FileEdge) Src() int { return e[0] }

// Dst returns the index of the file the reference points to.
func (e FileEdge) Dst() int { return e[1] }

// Line returns the line of the reference.
func (e FileEdge) Line() int { return e[2] }

// Heuristic reports whether the target was found through a heuristic.
func (e FileEdge) Heuristic() bool { return e[3] != 0 }

// CodeSpan is the lines of code behind a finding. A span holds at most 60 lines (limit span_max_lines). A longer
// place is cut: End is then the last line shown, Cut is true and FullEnd is the end the finding named.
type CodeSpan struct {
	Path     string `json:"path" kind:"required"`
	Start    int    `json:"start" kind:"required"`
	End      int    `json:"end" kind:"required"`
	Text     string `json:"text" kind:"required"` // the lines themselves, so the dashboard shows code without the clone
	Language string `json:"language"`
	Commit   string `json:"commit" kind:"required"`
	URL      string `json:"url"` // permalink on GitHub
	Role     string `json:"role"`
	Cut      bool   `json:"cut,omitzero" kind:"extra"`
	FullEnd  int    `json:"full_end,omitzero" kind:"extra"`
}

// TestMap says which test refers to which production file. The files are in the attachment, a TestReferences.
//
// It knows a direct reference only, of two kinds: a test file imports the production file, or a test file calls
// one of its endpoints over HTTP. It is no coverage measurement. See docs/adr/0273.
type TestMap struct {
	Tests             int    `json:"tests" kind:"required"`
	ReferencedFiles   int    `json:"referenced_files" kind:"required"` // a direct reference of either kind
	UnreferencedFiles int    `json:"unreferenced_files" kind:"required"`
	ImportedFiles     *int   `json:"imported_files"`
	HTTPCalledFiles   *int   `json:"http_called_files"` // nil for a snapshot without an api.surface note
	Commit            string `json:"commit" kind:"extra"`
}

// TestReferences is the attachment of a code.test_map note. HTTPTests and Endpoints exist only for a snapshot with
// an api.surface note.
type TestReferences struct {
	FileTests map[string][]string      `json:"file_tests"`          // production path -> test files that import it
	ByName    map[string][]string      `json:"by_name"`             // production path -> test files with its name: no reference
	HTTPTests map[string][]string      `json:"http_tests,omitzero"` // production path -> test files that call one of its endpoints
	Endpoints map[string]EndpointCalls `json:"endpoints,omitzero"`
}

// EndpointCalls counts the endpoints of one file.
type EndpointCalls struct {
	Total    int `json:"total"`
	Compared int `json:"compared"` // with a path that could be compared with a call
	Called   int `json:"called"`
}

// APISpec is an API description file in the repository. Its endpoints are in the attachment, a SpecEndpoints.
type APISpec struct {
	Path      string `json:"path" kind:"required"`
	Format    string `json:"format" kind:"required" enum:"openapi|other"`
	Endpoints int    `json:"endpoints"`
	Commit    string `json:"commit"`
	Version   string `json:"version" kind:"extra"` // of the description format
}

// SpecEndpoints is the attachment of an api.spec note.
type SpecEndpoints struct {
	Endpoints []SpecEndpoint `json:"endpoints"`
}

// SpecEndpoint is one operation of an API description.
type SpecEndpoint struct {
	Method      string `json:"method"`
	Path        string `json:"path"`
	OperationID string `json:"operation_id"`
	Line        *int   `json:"line"` // of the key of the operation, nil when unknown
}

// APISurface counts the HTTP endpoints at one snapshot. They are in the attachment, an APIEndpoints.
type APISurface struct {
	Commit    string         `json:"commit" kind:"required"`
	Endpoints int            `json:"endpoints" kind:"required"`
	ByModule  map[string]int `json:"by_module"`
	BySource  map[string]int `json:"by_source"`
}

// APIEndpoints is the attachment of an api.surface note.
type APIEndpoints struct {
	Endpoints []APIEndpoint `json:"endpoints"`
}

// APIEndpoint is an HTTP endpoint of the code or of an API description.
type APIEndpoint struct {
	Method         string  `json:"method"`
	Path           string  `json:"path"`
	File           string  `json:"file"`
	Line           *int    `json:"line"` // nil when the source position is unknown
	Handler        string  `json:"handler"`
	Module         *string `json:"module"`
	Source         string  `json:"source"`                   // annotation | spec
	UnresolvedPath bool    `json:"unresolved_path,omitzero"` // a Java path expression that could not be resolved
}

func codeSpecs() []*Spec {
	return []*Spec{
		define[CodeSymbols](Spec{
			Kind: "code.symbols", Audience: Public, Levels: []int{1}, TimeModel: State, Stage: 1,
			Description: "Imports, types and functions of every source file.",
		}),
		define[DependencyGraph](Spec{
			Kind: "code.dependency_graph", Audience: Public, Levels: []int{1}, TimeModel: State, Stage: 1,
			Description:      "Dependencies between files, summed up to modules.",
			ExportAttachment: true,
		}),
		define[CodeSpan](Spec{
			Kind: "code.span", Audience: Public, Levels: []int{0}, TimeModel: State, Stage: 2,
			Description:  "The lines of code behind a finding.",
			NeedsLocator: true,
		}),
		define[TestMap](Spec{
			Kind: "code.test_map", Audience: Public, Levels: []int{1}, TimeModel: State, Stage: 4,
			Description: "Which test refers to which file.",
		}),
		define[APISpec](Spec{
			Kind: "api.spec", Audience: Public, Levels: []int{0}, TimeModel: State, Stage: 3,
			Description:  "An API description file in the repo.",
			NeedsLocator: true,
		}),
		define[APISurface](Spec{
			Kind: "api.surface", Audience: Public, Levels: []int{1}, TimeModel: State, Stage: 4,
			Description:      "The HTTP endpoints at one snapshot.",
			ExportAttachment: true,
		}),
	}
}
