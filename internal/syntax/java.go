package syntax

import (
	"bytes"
	"regexp"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/textutil"
)

var javaWord = regexp.MustCompile(`[A-Za-z_$][A-Za-z0-9_$]*`)

// readJavaNames adds package, imports and refs. The refs are capitalised names used as a type, as the target of a
// static call or field access, in a method reference or as an annotation. The resolver needs them for access inside a
// package, which has no import.
func readJavaNames(symbols *Symbols, t *tree, captures map[string][]node) {
	for _, name := range captures["package"] {
		symbols.Package = name.name()
	}
	for _, statement := range captures["import"] {
		symbols.Imports = append(symbols.Imports, javaImport(statement.text(), statement.line()))
	}
	used := javaRefs(captures)
	symbols.Refs = used.refs()
	if !symbols.SyntaxError { // a syntax error may hide a use
		markCommentOnly(symbols.Imports, used, t.src, captures["comment"], captures["import"])
	}
}

func javaRefs(captures map[string][]node) lineOf {
	tails := make(map[int]bool) // where the last name of "a.b.Name" starts
	for _, name := range captures["qualified"] {
		tails[name.start()] = true
	}
	// A type parameter such as <Item> is no reference to a class Item. It hides the name only inside the class or
	// method that declares it, which is the parent of its type_parameters list.
	parameters := make(map[string][]span)
	for _, name := range captures["tparam"] {
		if scope := name.parent().parent().parent(); scope.exists() {
			parameters[name.text()] = append(parameters[name.text()], scope.span())
		}
	}
	used := make(lineOf)
	for _, ref := range captures["ref"] {
		name := ref.text()
		if name == "" || name[0] < 'A' || name[0] > 'Z' || tails[ref.start()] {
			continue
		}
		isParameter := slices.ContainsFunc(parameters[name], func(scope span) bool {
			return scope.start <= ref.start() && ref.start() < scope.end
		})
		if !isParameter {
			used.add(name, ref.line())
		}
	}
	return used
}

// javaImport reads one statement: "import static a.b.C.member;" has the name "a.b.C.member" and is static,
// "import a.b.*;" has the name "a.b" and is a wildcard.
//
// Line is where the statement starts. A statement over several lines also gets the line of each name segment, so the
// resolver can cite the line that names the type.
func javaImport(text string, line int) kind.Import {
	text = textutil.TrimSpace(text)
	body := textutil.TrimSpace(strings.TrimRight(strings.TrimPrefix(text, "import"), ";"))
	entry := kind.Import{Line: line}
	if rest, ok := strings.CutPrefix(body, "static"); ok && textutil.IsSpace(runeAt(rest, 0)) {
		entry.Static = true
		body = rest
	}
	entry.Name, entry.Wildcard = strings.CutSuffix(withoutSpace(body), ".*")
	if !strings.Contains(text, "\n") {
		return entry
	}
	entry.Lines = []int{}
	for _, at := range javaWord.FindAllStringIndex(text, -1) {
		if word := text[at[0]:at[1]]; word != "import" && word != "static" {
			entry.Lines = append(entry.Lines, line+strings.Count(text[:at[0]], "\n"))
		}
	}
	return entry
}

// markCommentOnly marks an import whose type no code of the file names while a comment does: a Javadoc link. Such an
// import is no dependency. A static import names a member and a lower-case name is not among the refs, so both stay
// unmarked, and so does a dead import that no comment names. Code that writes the type with its full name uses it,
// although no ref holds the name: the refs leave out the tail of a qualified name. Such an import stays unmarked too.
func markCommentOnly(imports []kind.Import, used lineOf, src []byte, comments, statements []node) {
	var unused []*kind.Import
	for i := range imports {
		imp := &imports[i]
		name := lastSegment(imp.Name)
		if _, ok := used[name]; !ok && !imp.Static && !imp.Wildcard && startsUpper(name) {
			unused = append(unused, imp)
		}
	}
	if len(unused) == 0 {
		return
	}
	mentioned := make(map[string]bool)
	for _, comment := range comments {
		for _, word := range javaWord.FindAllString(comment.text(), -1) {
			mentioned[word] = true
		}
	}
	unused = slices.DeleteFunc(unused, func(imp *kind.Import) bool { return !mentioned[lastSegment(imp.Name)] })
	if len(unused) == 0 {
		return
	}
	code := blanked(src, comments, statements)
	for _, imp := range unused {
		imp.CommentOnly = !namesInFull(code, imp.Name)
	}
}

func lastSegment(name string) string {
	return name[strings.LastIndexByte(name, '.')+1:]
}

// blanked returns the source with the given nodes replaced by spaces.
func blanked(src []byte, groups ...[]node) string {
	text := bytes.Clone(src)
	for _, nodes := range groups {
		for _, n := range nodes {
			for i := n.start(); i < n.end(); i++ {
				text[i] = ' '
			}
		}
	}
	return decode(text)
}

// namesInFull reports whether code holds a dotted name, with white space allowed around the dots. It must stand by
// itself: "x.a.B" and "a.Bc" do not hold "a.B".
func namesInFull(code, name string) bool {
	head, rest, _ := strings.Cut(name, ".")
	for from := 0; ; {
		at := strings.Index(code[from:], head)
		if at < 0 {
			return false
		}
		start := from + at
		before := runeBefore(code, start)
		if !textutil.IsWord(before) && before != '$' && before != '.' {
			if end, ok := followsDotted(code, start+len(head), rest); ok {
				if after := runeAt(code, end); !textutil.IsWord(after) && after != '$' {
					return true
				}
			}
		}
		from = start + max(len(head), 1)
	}
}

// followsDotted reports whether ".segment" for every segment of rest stands at position i of code, and where it ends.
func followsDotted(code string, i int, rest string) (int, bool) {
	if rest == "" {
		return i, true
	}
	for segment := range strings.SplitSeq(rest, ".") {
		tail, ok := strings.CutPrefix(textutil.TrimLeftSpace(code[i:]), ".")
		if !ok {
			return 0, false
		}
		if tail, ok = strings.CutPrefix(textutil.TrimLeftSpace(tail), segment); !ok {
			return 0, false
		}
		i = len(code) - len(tail)
	}
	return i, true
}
