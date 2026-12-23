package evidence

import (
	"encoding/json/v2"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// Pack is what the notes a model has seen can vouch for, by type (docs/adr/0180).
type Pack struct {
	PullRequests map[int]bool    // github.pull_request notes, the pull request of changes and commits, subjects
	Issues       map[int]bool    // github.issue notes, the issues of changes, subjects
	Commits      map[string]bool // git.commit notes, commits of changes, locators, subjects, commit fields. Lower case

	names  string  // the text of the notes, without what people wrote freely about a change
	places []place // every place a locator or a payload names
}

// place is a part of a file one note shows, or the file as a whole when the note names no lines: start and end are 0
// then, and the place vouches for no line. commit and repository are set when the note states them for this place.
type place struct {
	path       string
	start, end int
	commit     string
	repository string // "owner/name" in lower case
}

// freeText are the fields in which a person wrote about a change. They may name anything, so they vouch for no name.
var freeText = map[string][]string{
	"github.pull_request": {"body", "body_rest"},
	"github.issue":        {"body", "body_rest"},
	"git.commit":          {"body", "body_rest", "trailers"},
	"change":              {"intent"},
}

// commitFields are the payload fields that hold commit hashes as data, not as text.
var commitFields = []string{"sha", "commit", "commits", "from_commit", "to_commit", "commit_from", "head_sha", "merge_commit_sha"}

// NewPack reads what the notes vouch for.
func NewPack(notes []*note.Note) *Pack {
	return newPack(notes, false)
}

// NewDecisionPack is NewPack for the draft of a decision. The draft is written from what people said about a change, so
// a name that stands in the text of a pull request, an issue or a change is not made up. The body of a commit still
// vouches for nothing (docs/adr/0231).
func NewDecisionPack(notes []*note.Note) *Pack {
	return newPack(notes, true)
}

func newPack(notes []*note.Note, decision bool) *Pack {
	p := &Pack{PullRequests: make(map[int]bool), Issues: make(map[int]bool), Commits: make(map[string]bool)}
	names := make([]string, len(notes))
	seen := make(map[place]bool)
	for i, n := range notes {
		payload := fieldsOf(n)
		p.addNumbers(n, payload)
		p.addCommits(n, payload)
		skip := freeText[n.Kind]
		if decision && n.Kind != "git.commit" {
			skip = nil
		}
		names[i] = Text(n, skip...)
		p.addPlaces(n, payload, seen)
	}
	p.names = strings.Join(names, "\n")
	return p
}

// fieldsOf reads a payload whatever its kind. A payload is a JSON object, so it cannot fail for a note of the board.
func fieldsOf(n *note.Note) map[string]any {
	var fields map[string]any
	if err := json.Unmarshal(n.Payload, &fields); err != nil {
		return nil
	}
	return fields
}

func (p *Pack) addNumbers(n *note.Note, payload map[string]any) {
	add := func(to map[int]bool, value any) {
		for _, item := range list(value) {
			if number, ok := wholeNumber(item); ok {
				to[number] = true
			}
		}
	}
	switch n.Kind {
	case "github.pull_request":
		add(p.PullRequests, payload["number"])
	case "github.issue":
		add(p.Issues, payload["number"])
	case "change":
		add(p.Issues, payload["issue_numbers"])
	}
	add(p.PullRequests, payload["pr_number"])
	for _, s := range n.Subjects {
		number, err := strconv.ParseUint(s.Ref, 10, 31)
		switch {
		case err != nil:
		case s.Type == "pr":
			p.PullRequests[int(number)] = true
		case s.Type == "issue":
			p.Issues[int(number)] = true
		}
	}
}

func (p *Pack) addCommits(n *note.Note, payload map[string]any) {
	add := func(value any) {
		if sha, ok := value.(string); ok && len(sha) >= 7 {
			p.Commits[strings.ToLower(sha)] = true
		}
	}
	if n.Kind == "change" {
		if sha, found := strings.CutPrefix(stringOf(payload["change_id"]), "commit:"); found {
			add(sha)
		}
	}
	for _, sha := range n.Refs("commit") {
		add(sha)
	}
	if n.Locator != nil {
		add(n.Locator.Commit)
	}
	for _, name := range commitFields {
		for _, sha := range list(payload[name]) {
			add(sha)
		}
	}
}

func (p *Pack) addPlaces(n *note.Note, payload map[string]any, seen map[place]bool) {
	// the commit and the repository of the note itself hold for its places, unless a place states its own
	base := place{commit: strings.ToLower(stringOf(payload["commit"])), repository: repositoryOf(stringOf(payload["url"]))}
	add := func(found place) {
		if !seen[found] {
			seen[found] = true
			p.places = append(p.places, found)
		}
	}
	if l := n.Locator; l != nil {
		if l.Commit != "" {
			base.commit = strings.ToLower(l.Commit)
		}
		if l.URL != nil && repositoryOf(*l.URL) != "" {
			base.repository = repositoryOf(*l.URL)
		}
		if l.Path != "" {
			// a locator without lines shows a file as a whole. A path inside a payload does not: the file list of a
			// commit names also the files the commit deleted
			shown := place{path: l.Path, start: l.Start, end: l.End, commit: base.commit, repository: base.repository}
			switch {
			case l.Start == 0:
				shown.end = 0
			case l.End == 0:
				shown.end = l.Start
			}
			add(shown)
		}
	}
	collectPlaces(payload, base, add)
}

// collectPlaces finds every {path, start, end} and {path, line} inside a payload.
func collectPlaces(value any, base place, add func(place)) {
	switch value := value.(type) {
	case map[string]any:
		if path := stringOf(value["path"]); path != "" {
			first, stated := value["start"]
			if !stated {
				first = value["line"]
			}
			if start, ok := wholeNumber(first); ok {
				found := place{path: path, start: start, end: start, commit: base.commit, repository: base.repository}
				if end, ok := wholeNumber(value["end"]); ok {
					found.end = end
				}
				if commit := stringOf(value["commit"]); commit != "" {
					found.commit = strings.ToLower(commit)
				}
				if repository := repositoryOf(stringOf(value["url"])); repository != "" {
					found.repository = repository
				}
				add(found)
			}
		}
		for _, inner := range value {
			collectPlaces(inner, base, add)
		}
	case []any:
		for _, inner := range value {
			collectPlaces(inner, base, add)
		}
	}
}

var repositoryPattern = regexp.MustCompile(`github\.com/([\pL\pN_.-]+/[\pL\pN_.-]+)/`)

// repositoryOf returns "owner/name" of a GitHub address in lower case, or "".
func repositoryOf(url string) string {
	found := repositoryPattern.FindStringSubmatch(url)
	if found == nil {
		return ""
	}
	return strings.ToLower(found[1])
}

// knowsCommit accepts a short hash that names the start of a known one, and a full hash for a stored short one.
func (p *Pack) knowsCommit(sha string) bool {
	for known := range p.Commits {
		if strings.HasPrefix(known, sha) || strings.HasPrefix(sha, known) {
			return true
		}
	}
	return false
}

// hasName reports whether name stands in the pack as a whole name: "Schedule" is not in "Scheduler". A name that
// starts or ends with another sign than a letter, a digit or an underscore has no boundary on that side.
func (p *Pack) hasName(name string) bool {
	if name == "" {
		return true
	}
	runes := []rune(name)
	left, right := textutil.IsWord(runes[0]), textutil.IsWord(runes[len(runes)-1])
	for from := 0; ; {
		at := strings.Index(p.names[from:], name)
		if at < 0 {
			return false
		}
		start, end := from+at, from+at+len(name)
		if (!left || start == 0 || !isASCIIWord(p.names[start-1])) && (!right || end == len(p.names) || !isASCIIWord(p.names[end])) {
			return true
		}
		from = start + 1
	}
}

func isASCIIWord(c byte) bool {
	return c == '_' || '0' <= c && c <= '9' || 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z'
}

// list returns the items of a list, or the value as the only item.
func list(value any) []any {
	if items, ok := value.([]any); ok {
		return items
	}
	return []any{value}
}

func stringOf(value any) string {
	text, _ := value.(string)
	return text
}

func wholeNumber(value any) (int, bool) {
	number, ok := value.(float64)
	if !ok || number != math.Trunc(number) || math.Abs(number) > 1<<53 {
		return 0, false
	}
	return int(number), true
}
