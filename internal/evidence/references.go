package evidence

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Project-Checky/Checky/internal/textutil"
)

var (
	hashNumber = compile(`(?<![\w/&])#(\d{1,6})\b`)
	commitHash = compile(`\b(?=[0-9a-f]*\d)(?=[0-9a-f]*[a-f])[0-9a-f]{7,40}\b`)
	// "commit 1234567": a hash of digits only
	commitNamed = compile(`\bcommits?\s+([0-9a-f]{7,40})\b`, ignoreCase)
	// every pair of back-ticks, so a short name cannot shift the pairing
	backTicks = compile("`([^`\\n]*)`")
	labelOnly = compile(`^(?:PRs?|pull\s+requests?)$`, ignoreCase)
	numberFor = compile("\\G[\\s:*_`]*#?\\d")
)

// CheckReferences checks that every pull request, issue, commit and name in back-ticks is in the pack, by type.
//
// "PR #12", "pr 12", "pull request #12" and every number of "PRs #12 and #13" must be a pull request of the pack.
// "#12" and "issue #12" may be a pull request or an issue. A hash, also one of digits only after the word "commit",
// must be a known commit. A name in back-ticks must stand in the pack as a whole name.
func (p *Pack) CheckReferences(texts ...string) string {
	for _, text := range texts {
		if problem := p.checkReferences([]rune(text)); problem != "" {
			return problem
		}
	}
	return ""
}

func (p *Pack) checkReferences(text []rune) string {
	named := make(map[int]bool) // positions of the numbers that a label calls pull requests
	for _, pull := range labelledPulls(text) {
		named[pull.position] = true
		if !p.PullRequests[pull.number] {
			return fmt.Sprintf("cites pull request #%d, which is not a pull request of the evidence pack", pull.number)
		}
	}
	for _, m := range hashNumber.all(text) {
		number := atoi(m.group(1))
		if !named[m.startOf(1)] && !p.PullRequests[number] && !p.Issues[number] {
			return fmt.Sprintf("cites #%s, which is no pull request or issue of the evidence pack", m.group(1))
		}
	}
	for _, sha := range append(groups(commitHash, text, 0), groups(commitNamed, text, 1)...) {
		if !p.knowsCommit(strings.ToLower(sha)) {
			return fmt.Sprintf("cites commit %s, which is not in the evidence pack", sha)
		}
	}
	for _, ticked := range backTicks.all(text) {
		if problem := p.checkTicked(text, ticked); problem != "" {
			return problem
		}
	}
	return ""
}

func (p *Pack) checkTicked(text []rune, ticked match) string {
	name := ticked.group(1)
	trimmed := textutil.TrimSpace(name)
	if isWholeAddress(name) {
		// checked as an address, exactly as written, not as a name
		return p.checkAddresses([]rune(trimmed), true)
	}
	if utf8.RuneCountInString(name) < 2 || p.hasName(name) {
		return ""
	}
	// a label in back-ticks that introduces a number is no name of code: "`PRs`: #12 and #13"
	if _, label := numberFor.find(text, ticked.end()); label && labelOnly.matches(trimmed) {
		return ""
	}
	return "names `" + name + "`, which is not in the evidence pack"
}

func groups(p pattern, text []rune, group int) []string {
	var out []string
	for _, m := range p.all(text) {
		out = append(out, m.group(group))
	}
	return out
}

var (
	// A whole address of a file on GitHub, with or without lines: ".../blob/<revision>/<path>#L10-L12". The path may
	// hold any sign but a blank, "?" and "#", also in the escaped form of an address ("%5Brepo%5D" for "[repo]"). A
	// query may stand between the path and the lines: ".../Scheduler.java?plain=1#L90".
	fileAddress = compile(`github\.com/([\w.-]+/[\w.-]+)/blob/([\w.-]+)/([^\s?#]+)(?:\?[^\s#]*)?` +
		`(?:#L(\d+)(?:\s*[-\u2013\u2014]\s*L?(\d+))?)?`)
	revisionHash = compile(`^[0-9a-f]{7,40}\z`)
)

// isWholeAddress reports whether the text between two back-ticks is one GitHub address of a file and nothing else.
func isWholeAddress(ticked string) bool {
	address, found := fileAddress.find([]rune(ticked), 0)
	if !found {
		return false
	}
	rest := textutil.TrimSpace(ticked)
	if after, cut := strings.CutPrefix(rest, "https://"); cut {
		rest = after
	} else {
		rest = strings.TrimPrefix(rest, "http://")
	}
	return strings.TrimPrefix(rest, "www.") == address.whole()
}

// citedPath returns the path of an address as the repository spells it: without the signs that end a sentence or
// close a Markdown link behind it, and with escapes such as "%5B" read as the sign they stand for.
func citedPath(path string) string {
	const ends = ".,;:!\"'>"
	path = strings.TrimRight(path, ends)
	for _, pair := range [][2]string{{"(", ")"}, {"[", "]"}} {
		for strings.HasSuffix(path, pair[1]) && strings.Count(path, pair[0]) < strings.Count(path, pair[1]) {
			path = strings.TrimRight(path[:len(path)-1], ends)
		}
	}
	return unescape(path)
}

// unescape reads %XX. A percent sign without two hex digits stands for itself, which url.PathUnescape refuses.
func unescape(path string) string {
	if !strings.Contains(path, "%") {
		return path
	}
	out := make([]byte, 0, len(path))
	for i := 0; i < len(path); i++ {
		if path[i] == '%' && i+2 < len(path) {
			high, low := hexDigit(path[i+1]), hexDigit(path[i+2])
			if high >= 0 && low >= 0 {
				out = append(out, byte(high<<4|low))
				i += 2
				continue
			}
		}
		out = append(out, path[i])
	}
	return strings.ToValidUTF8(string(out), "\ufffd")
}

func hexDigit(c byte) int {
	return strings.IndexByte("0123456789abcdef", c|0x20)
}

// openingMarks returns the marks of code or emphasis directly before an address ("`", "**", "_"), when they open it: a
// blank, a bracket or the start of the text stands before them. Marks inside another address
// ("https://docs.example/*github.com/...") open nothing.
func openingMarks(text []rune, start int) []rune {
	for _, scheme := range []string{"https://www.", "http://www.", "https://", "http://", "www."} {
		if n := len(scheme); start >= n && string(text[start-n:start]) == scheme {
			start -= n
			break
		}
	}
	begin := start
	for begin > 0 && strings.ContainsRune("`*_~", text[begin-1]) {
		begin--
	}
	if begin > 0 && !textutil.IsSpace(text[begin-1]) && !strings.ContainsRune("([<>\"'", text[begin-1]) {
		return nil
	}
	return text[begin:start]
}

// citation is a file on GitHub that a text names with a whole address.
type citation struct {
	repository, revision, path string
	line, last                 string // as written, "" for none
}

// checkAddresses checks the whole addresses of a text. An address states a repository, a revision, a path and maybe
// lines, and one place of the pack must show all of them together: the lines of another commit, or the file of another
// repository, do not count.
//
// The marks that open an address ("`", "**") close it again: only those are cut from the end of its path, so a path
// that really ends in such a sign keeps it. With exact, for an address alone in back-ticks, no sign is cut, because no
// sentence ends inside back-ticks. The revision must be a commit hash (docs/adr/0245).
func (p *Pack) checkAddresses(text []rune, exact bool) string {
	for _, m := range fileAddress.all(text) {
		cited := citation{
			repository: m.group(1), revision: strings.ToLower(m.group(2)), path: m.group(3), line: m.group(4), last: m.group(5),
		}
		closing := slices.Clone(openingMarks(text, m.start()))
		slices.Reverse(closing)
		if trimmed := strings.TrimRight(cited.path, ".,;:!?\"'>)"); len(closing) > 0 && cited.line == "" {
			if path, found := strings.CutSuffix(trimmed, string(closing)); found {
				cited.path = path // "See `.../Scheduler.java`."
			}
		}
		if exact {
			cited.path = unescape(cited.path)
		} else {
			cited.path = citedPath(cited.path)
		}
		if !slices.ContainsFunc(p.places, cited.isShownBy) {
			return cited.problem()
		}
	}
	return ""
}

func (c citation) isShownBy(shown place) bool {
	switch {
	case shown.path != c.path || !strings.EqualFold(shown.repository, c.repository) || shown.commit == "":
		return false
	case !revisionHash.matches(c.revision):
		return false // "1a2b3c4-preview" is a branch, not the commit 1a2b3c4
	case !strings.HasPrefix(shown.commit, c.revision) && !strings.HasPrefix(c.revision, shown.commit):
		return false
	}
	return c.line == "" || shown.covers(lineRange(c.line, c.last))
}

func (c citation) problem() string {
	cited, what := c.path, "that file at that commit"
	switch {
	case c.last != "":
		cited, what = fmt.Sprintf("%s#L%s-L%s", c.path, c.line, c.last), "these lines"
	case c.line != "":
		cited, what = c.path+"#L"+c.line, "that line"
	}
	return fmt.Sprintf("cites github.com/%s/blob/%s/%s, and no note of the evidence pack shows %s",
		c.repository, textutil.Truncate(c.revision, 12), cited, what)
}

// lineRange reads the first and the last cited line. Without a last one the first is both.
func lineRange(line, last string) (first, final int) {
	first = atoi(line)
	if last == "" {
		return first, first
	}
	return first, atoi(last)
}

// covers reports whether the place shows the whole range. A range that runs backwards names no lines, and there is no
// line 0, so a place without lines covers nothing.
func (s place) covers(first, final int) bool {
	return 1 <= first && first <= final && s.start <= first && final <= s.end
}
