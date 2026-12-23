package syntax

import (
	"cmp"
	"iter"
	"slices"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/Project-Checky/Checky/internal/textutil"
)

// tree is a parsed file.
type tree struct {
	grammar *grammar
	root    *ts.Node
	src     []byte
}

func (t *tree) rootNode() node {
	return node{raw: t.root, tree: t}
}

// broken reports whether the file has a syntax error. A token the parser had to add counts as one.
func (t *tree) broken() bool {
	return t.root.HasError()
}

// captures runs a query over the file. The nodes of a capture are sorted by their first byte, then by their last. The
// library yields them pattern by pattern.
func (t *tree) captures(query *ts.Query) map[string][]node {
	found := make(map[string][]node)
	if t.root == nil {
		return found
	}
	cursor := query.Exec(t.root, t.grammar.language, t.src)
	for {
		capture, ok := cursor.NextCapture()
		if !ok {
			break
		}
		found[capture.Name] = append(found[capture.Name], node{raw: capture.Node, tree: t})
	}
	for _, nodes := range found {
		slices.SortStableFunc(nodes, func(a, b node) int {
			return cmp.Or(cmp.Compare(a.start(), b.start()), cmp.Compare(a.end(), b.end()))
		})
	}
	return found
}

// span is a range of bytes, without its end.
type span struct {
	start, end int
}

func (s span) contains(other span) bool {
	return s.start <= other.start && other.end <= s.end
}

// node is a node of a tree. A node that does not exist, such as the parent of the root, is a node too: it has no kind,
// no text and no children, so a reader can walk on and check once. Two values of the same node are not always equal
// with ==, compare their spans.
type node struct {
	raw  *ts.Node
	tree *tree
}

func (n node) exists() bool { return n.raw != nil }

func (n node) kind() string {
	if n.raw == nil {
		return ""
	}
	return n.raw.Type(n.tree.grammar.language)
}

func (n node) start() int { return int(n.raw.StartByte()) }

func (n node) end() int { return int(n.raw.EndByte()) }

func (n node) span() span { return span{start: n.start(), end: n.end()} }

// line is the line the node starts on, counted from 1.
func (n node) line() int { return int(n.raw.StartPoint().Row) + 1 }

// lastLine is the line the node ends on.
func (n node) lastLine() int { return int(n.raw.EndPoint().Row) + 1 }

func (n node) text() string {
	if n.raw == nil {
		return ""
	}
	return decode(n.tree.src[n.start():n.end()])
}

// name is the text of a node without white space, for a dotted name that may be written over several lines.
func (n node) name() string { return withoutSpace(n.text()) }

func (n node) isComment() bool { return strings.Contains(n.kind(), "comment") }

func (n node) parent() node { return node{raw: n.raw.Parent(), tree: n.tree} }

func (n node) previous() node { return node{raw: n.raw.PrevSibling(), tree: n.tree} }

func (n node) field(name string) node {
	if n.raw == nil {
		return node{}
	}
	return node{raw: n.raw.ChildByFieldName(name, n.tree.grammar.language), tree: n.tree}
}

// fields yields every child with that field name.
func (n node) fields(name string) iter.Seq[node] {
	return func(yield func(node) bool) {
		for i := range n.raw.ChildCount() {
			if n.raw.FieldNameForChild(i, n.tree.grammar.language) != name {
				continue
			}
			if !yield(node{raw: n.raw.Child(i), tree: n.tree}) {
				return
			}
		}
	}
}

// children returns all children, brackets and keywords too.
func (n node) children() []node {
	return n.childrenThat(func(*ts.Node) bool { return true })
}

// named returns the children that are no plain token. Comments are among them.
func (n node) named() []node {
	return n.childrenThat((*ts.Node).IsNamed)
}

// parts returns the named children without comments.
func (n node) parts() []node {
	return n.childrenThat(func(child *ts.Node) bool { return child.IsNamed() && !child.IsExtra() })
}

func (n node) childrenThat(want func(*ts.Node) bool) []node {
	if n.raw == nil {
		return nil
	}
	var found []node
	for _, child := range n.raw.Children() {
		if want(child) {
			found = append(found, node{raw: child, tree: n.tree})
		}
	}
	return found
}

// first returns the first node of a list, or one that does not exist.
func first(nodes []node) node {
	if len(nodes) == 0 {
		return node{}
	}
	return nodes[0]
}

func withoutSpace(s string) string {
	return strings.Join(textutil.Fields(s), "")
}

// inner returns s without its first and its last character: what stands between two quotes.
func inner(s string) string {
	runes := []rune(s)
	if len(runes) < 2 {
		return ""
	}
	return string(runes[1 : len(runes)-1])
}
