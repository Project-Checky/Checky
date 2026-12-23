package syntax

import (
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/kind"
)

// readGoNames adds package, imports, refs and names. An import names a package, which is a folder, so the resolver
// needs more than the import to find a file: Names are the names the file declares for its package, and Refs are the
// names it uses, "alias.Name" for a name of an imported package and "Name" for one of its own.
func readGoNames(symbols *Symbols, captures map[string][]node) {
	if packages := captures["package"]; len(packages) > 0 {
		symbols.Package = packages[0].text()
	}
	for _, spec := range captures["import"] {
		entry := kind.Import{
			Name:  strings.Trim(spec.field("path").text(), "\"`"),
			Line:  spec.line(),
			Alias: kind.Null[string](),
		}
		if alias := spec.field("name"); alias.exists() {
			entry.Alias = kind.Some(alias.text())
		}
		symbols.Imports = append(symbols.Imports, entry)
	}

	used := make(lineOf)
	for _, name := range captures["qualified"] {
		used.add(name.name(), name.line())
	}
	for _, name := range captures["ref"] {
		if name.parent().kind() != "qualified_type" { // the type of "pkg.Type" is no name of this package
			used.add(name.name(), name.line())
		}
	}
	symbols.Refs = used.refs()

	symbols.Names = make([]string, 0, len(captures["name"]))
	for _, name := range captures["name"] {
		symbols.Names = append(symbols.Names, name.text())
	}
	slices.Sort(symbols.Names)
	symbols.Names = slices.Compact(symbols.Names)
}
