package scope_test

import (
	"testing"

	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/scope"
)

func TestParse(t *testing.T) {
	t.Parallel()
	exam := &note.Note{Subjects: []note.Subject{note.About("repo", "shop"), note.About("module", "exam")}}
	other := &note.Note{Subjects: []note.Subject{note.About("file", "exam")}}
	for _, test := range []struct {
		text, want      string
		hasExam, hasOth bool
	}{
		{"module:exam", "module:exam", true, false},
		{"file:exam", "file:exam", false, true},
		{"adr:a:b", "adr:a:b", false, false},
		{"repo:shop", "", true, true},
		{"module:", "", true, true},
		{"module", "", true, true},
		{"", "", true, true},
	} {
		t.Run(test.text, func(t *testing.T) {
			t.Parallel()
			s := scope.Parse(test.text)
			if s.String() != test.want {
				t.Errorf("read as %q, want %q", s, test.want)
			}
			if subject, limited := s.Subject(); limited != (test.want != "") || limited && subject.Type+":"+subject.Ref != test.want {
				t.Errorf("the subject is %v, %v", subject, limited)
			}
			if s.Has(exam) != test.hasExam || s.Has(other) != test.hasOth {
				t.Errorf("holds the notes %v and %v, want %v and %v", s.Has(exam), s.Has(other), test.hasExam, test.hasOth)
			}
		})
	}
}
