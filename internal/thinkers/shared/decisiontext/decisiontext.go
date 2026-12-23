// Package decisiontext reads the titles and texts of changes and decisions: which words can link two decisions, which
// titles sound like one, and what of a pull request text comes from its template.
package decisiontext

import (
	"embed"
	"regexp"
	"strings"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

//go:embed *.go
var files embed.FS

// Source is the code of this package, for the Sources of a topic that uses it.
var Source = thinker.Source{Package: "internal/thinkers/shared/decisiontext", Files: files}

var (
	keyword = regexp.MustCompile(`[a-z][a-z0-9_-]{3,}`)

	// \b and \w of RE2 know ASCII only, so the ends of a word are written out. Behind \w* there always is one.
	decisionWord = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])(?:` +
		`migrat|replac|switch|introduc|adopt|deprecat|convert|enforc|standardi[sz]|consolidat|extract|split|convention` +
		`|(?:unif(?:y|ies|ied)|instead of|drop[\p{L}\p{N}_]* support)(?:$|[^\p{L}\p{N}_]))`)

	comment   = regexp.MustCompile(`(?s)<!--.*?-->`)
	checklist = regexp.MustCompile(`(?m)^` + space + `*[-*]` + space + `*\[[ xX]\].*$`)
	heading   = regexp.MustCompile(`^(#{1,6})` + space + `+(.*)$`)
)

// space is the white space of Unicode, of which \s of RE2 knows only a part.
const space = `[\s\v\x1c-\x1f\x{85}\p{Z}]`

var fillers = func() map[string]bool {
	words := make(map[string]bool)
	for word := range strings.FieldsSeq(`about adopt after also architecture before between decision decisions derived draft
		from have into module modules must only other over restructure shall should than that their them then these this
		through under use uses using when where which will with without`) {
		words[word] = true
	}
	return words
}()

// Keywords returns the words of a title that can link two decisions: four letters or more, no filler words.
func Keywords(title string) map[string]bool {
	words := make(map[string]bool)
	// the lower case of this one letter is two characters, and the second one ends a word
	title = strings.ToLower(strings.ReplaceAll(title, "\u0130", "i\u0307"))
	for _, word := range keyword.FindAllString(title, -1) {
		if !fillers[word] {
			words[word] = true
		}
	}
	return words
}

// SoundsLikeDecision reports whether a title has a word that often stands for an architecture decision. The answers of
// the fake models use it, so a run without a key passes changes on too.
func SoundsLikeDecision(title string) bool {
	return decisionWord.MatchString(title)
}

// PassedOn reports whether a larger model reads a change of this sort on, see kind.ChangeTriage.
func PassedOn(sort string) bool {
	return sort == kind.SortArchitecture || sort == kind.SortUnclear
}

// WithoutTemplate returns the lines of a text without the comments and the check boxes a pull request template leaves.
func WithoutTemplate(text string) []string {
	return textutil.Lines(checklist.ReplaceAllString(comment.ReplaceAllString(text, ""), ""))
}

// Heading reads a Markdown heading. line has no white space at its ends. level is 0 when it is none.
func Heading(line string) (level int, text string) {
	match := heading.FindStringSubmatch(line)
	if match == nil {
		return 0, ""
	}
	return len(match[1]), match[2]
}
