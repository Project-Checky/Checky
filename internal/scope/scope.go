// Package scope reads the scope of a question: the one subject its answer is about.
package scope

import (
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/note"
)

// Scope limits a search or a view to the notes about one subject. The zero value sets no limit.
type Scope struct {
	subject note.Subject
}

// Parse reads a scope such as "module:exam". The scope of the whole repository ("repo:artemis") and a text without a
// subject set no limit.
func Parse(text string) Scope {
	typ, ref, _ := strings.Cut(text, ":")
	if ref == "" || typ == "repo" {
		return Scope{}
	}
	return Scope{subject: note.About(typ, ref)}
}

// Subject returns the subject the scope is limited to, and false when it sets no limit.
func (s Scope) Subject() (note.Subject, bool) {
	return s.subject, s != Scope{}
}

// Has reports whether a note is inside the scope.
func (s Scope) Has(n *note.Note) bool {
	return s == Scope{} || slices.Contains(n.Subjects, s.subject)
}

// String returns the scope as Parse reads it, "" for no limit.
func (s Scope) String() string {
	if s == (Scope{}) {
		return ""
	}
	return s.subject.Type + ":" + s.subject.Ref
}
