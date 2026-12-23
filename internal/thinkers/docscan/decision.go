package docscan

import (
	"cmp"
	"errors"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// maxSection is how many characters of a section a note holds.
const maxSection = 2000

// decision is what a decision record says. An empty date is unknown.
type decision struct {
	title, status, date             string
	context, decision, consequences string
}

const (
	space    = `[\t-\r\x{1c}-\x{20}\x{85}\p{Z}]` // white space in the sense of textutil.IsSpace
	noWord   = `[^\p{L}\p{N}_]`
	taskMark = space + `*(?:(?:[-+*]|[0-9]+[.)])` + space + `+)?` // what stands in front of the box of a task
)

var (
	heading    = regexp.MustCompile(`^(#{1,6})` + space + `+(.*?)` + space + `*#*` + space + `*$`)
	dateInText = regexp.MustCompile(`[0-9]{4}-[0-9]{2}-[0-9]{2}(?:[Tt ][0-9]{2}:[0-9]{2}(?::[0-9]{2}(?:[.,][0-9]+)?)?` +
		`(?:[Zz]|[+-][0-9]{2}:?[0-9]{2})?)?`)
	statusLine = regexp.MustCompile(`^(?i)` + noWord + `*status` + noWord + `*:` + space + `*(.+)$`)
	dateLine   = regexp.MustCompile(`^(?i)` + noWord + `*date` + noWord + `*:` + space + `*(.+)$`)
	// the word may stand in Markdown emphasis: "_Rejected_", "**Accepted**"
	statusWord = regexp.MustCompile(`^(?:_|` + noWord + `)*` +
		`(?:accepted|approved|proposed|draft|pending|discussion|rejected|superseded|deprecated|obsolete)`)
	taskMarker  = regexp.MustCompile(`^` + taskMark + `\[[ xX]\]` + space + `+`)
	checkedTask = regexp.MustCompile(`^` + taskMark + `\[[xX]\]` + space + `+`)
	htmlTag     = regexp.MustCompile(`<[^>]*>`)
	plainWord   = regexp.MustCompile(`[a-z]+`)
	numberFirst = regexp.MustCompile(`^(?i)(?:adr(?:` + space + `|-)*)?[0-9]+` + space + `*[.:)-]` + space + `*`)
	adrNumber   = regexp.MustCompile(`^(?i)adr(?:` + space + `|-)*[0-9]+` + space + `*`)
)

// section is a part of a record under a heading.
type section struct {
	heading string
	level   int
	lines   []string
}

// parseDecision reads a decision record, whatever template it follows. stem is the name of the file, the title of a
// record without one. The error says that the front matter states a day or a number that does not exist.
func parseDecision(text, stem string) (decision, error) {
	meta, body, err := frontMatter(text)
	if err != nil {
		return decision{}, err
	}
	title, preamble, sections := splitSections(body)
	named := make(map[sectionName]string)
	for _, s := range sections {
		name := nameOf(s.heading)
		if _, known := named[name]; name != "" && !known {
			named[name] = textutil.TrimSpace(strings.Join(s.lines, "\n"))
		}
	}
	d := decision{
		context: named[contextSection], decision: named[decisionSection], consequences: named[consequencesSection],
		status: normalStatus(cmp.Or(meta["status"], statedStatus(named[statusSection]), firstMatch(statusLine, preamble))),
		date:   decisionDate(cmp.Or(meta["date"], firstMatch(dateLine, preamble), firstLine(named[dateSection]))),
		title:  cleanTitle(cmp.Or(title, meta["title"], strings.NewReplacer("-", " ", "_", " ").Replace(stem))),
	}
	if d.context == "" && d.decision == "" { // a free-form note: the first paragraphs stand in
		for _, s := range sections {
			preamble = append(preamble, s.lines...)
		}
		found := append(paragraphs(preamble), "", "")
		d.context, d.decision = found[0], found[1]
	}
	d.context = textutil.Truncate(d.context, maxSection)
	d.decision = textutil.Truncate(d.decision, maxSection)
	d.consequences = textutil.Truncate(d.consequences, maxSection)
	return d, nil
}

// splitSections returns the first heading of level 1, the lines in front of the first section, and the sections. A
// heading below another one belongs to its section, unless it has a known name.
func splitSections(body string) (title string, preamble []string, sections []section) {
	fenced := false
	for _, line := range textutil.Lines(body) {
		if start := textutil.TrimLeftSpace(line); strings.HasPrefix(start, "```") || strings.HasPrefix(start, "~~~") {
			fenced = !fenced
		}
		if match := heading.FindStringSubmatch(line); match != nil && !fenced {
			level, text := len(match[1]), textutil.TrimSpace(match[2])
			if title == "" && level == 1 {
				title = text
				continue
			}
			if nameOf(text) != "" || len(sections) == 0 || level <= sections[len(sections)-1].level {
				sections = append(sections, section{heading: text, level: level})
				continue
			}
		}
		if len(sections) == 0 {
			preamble = append(preamble, line)
		} else {
			last := &sections[len(sections)-1]
			last.lines = append(last.lines, line)
		}
	}
	return title, preamble, sections
}

// frontMatter returns the fields of a YAML block at the start of the text that have a value, and the text behind it. A
// block that is no mapping is text.
func frontMatter(text string) (fields map[string]string, body string, err error) {
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return nil, text, nil
	}
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return nil, text, nil
	}
	doc, err := parseYAML([]byte(rest[:end]))
	if err == nil {
		err = doc.check()
	}
	if _, invalid := errors.AsType[*invalidValue](err); invalid {
		return nil, "", err
	}
	if err != nil || !isMapping(doc.root) {
		return nil, text, nil
	}
	fields = make(map[string]string)
	for _, name := range []string{"title", "status", "date"} {
		if v := valueOf(fieldAnyCase(doc, name)); !v.empty {
			fields[name] = v.text
		}
	}
	return fields, rest[end+len("\n---"):], nil
}

// fieldAnyCase returns the last field of the front matter with a name, however it is written.
func fieldAnyCase(doc *yamlDocument, name string) *yaml.Node {
	var found *yaml.Node
	for _, e := range writtenEntries(doc.root) {
		if e.key.Kind == yaml.ScalarNode && strings.EqualFold(e.key.Value, name) {
			found = e.value
		}
	}
	if found == nil { // it may come from a mapping that is merged
		found = doc.fields(doc.root).text(name)
	}
	return found
}

// sectionName is a part that most templates of decision records have.
type sectionName string

const (
	statusSection       sectionName = "status"
	dateSection         sectionName = "date"
	contextSection      sectionName = "context"
	decisionSection     sectionName = "decision"
	consequencesSection sectionName = "consequences"
)

func nameOf(heading string) sectionName {
	low := strings.Trim(strings.ToLower(heading), " :*")
	switch {
	case low == "status":
		return statusSection
	case low == "date":
		return dateSection
	case strings.HasPrefix(low, "context"):
		return contextSection
	case low == "decision", low == "the decision", strings.HasPrefix(low, "decision outcome"):
		return decisionSection
	case strings.HasPrefix(low, "consequences"):
		return consequencesSection
	}
	return ""
}

// statedStatus returns the line of a status section that states the status. A section that lists the choices as tasks
// ("- [ ] Accepted", "- [x] Rejected") states the checked one. Else it is the first line.
func statedStatus(text string) string {
	for _, line := range textutil.Lines(text) {
		// only a checked status word counts: "- [x] Review completed" under "Rejected" is no status
		if checkedTask.MatchString(line) && startsWithStatus(withoutTask(strings.ToLower(textutil.TrimSpace(line)))) {
			return textutil.TrimSpace(line)
		}
	}
	return firstLine(text)
}

// startsWithStatus reports whether a text in lower case starts with a status. A word that only starts like one is none.
func startsWithStatus(text string) bool {
	word := statusWord.FindString(text)
	if word == "" {
		return false
	}
	rest := text[len(word):]
	return rest == "" || rest[0] < 'a' || rest[0] > 'z'
}

func withoutTask(line string) string { return line[len(taskMarker.FindString(line)):] }

func firstLine(text string) string {
	for _, line := range textutil.Lines(text) {
		if line = textutil.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

// firstMatch returns what a pattern finds in the first 40 lines: further down it is no field of the record.
func firstMatch(pattern *regexp.Regexp, lines []string) string {
	for _, line := range lines[:min(40, len(lines))] {
		if match := pattern.FindStringSubmatch(textutil.TrimSpace(line)); match != nil {
			return match[1]
		}
	}
	return ""
}

func paragraphs(lines []string) []string {
	var out, current []string
	for _, line := range append(slices.Clip(lines), "") {
		line = textutil.TrimSpace(line)
		if line != "" && !statusLine.MatchString(line) && !dateLine.MatchString(line) {
			current = append(current, line)
		} else if len(current) > 0 {
			out = append(out, strings.Join(current, " "))
			current = nil
		}
	}
	return out
}

// cleanTitle drops the number of the decision and the emphasis from a title.
func cleanTitle(title string) string {
	title = textutil.TrimSpace(title)
	title = title[len(numberFirst.FindString(title)):]
	title = title[len(adrNumber.FindString(title)):]
	return cmp.Or(strings.Trim(title, " *_`"), "Untitled decision")
}

// decisionDate returns the first date in a text: a day as it is, a time in UTC, and "" when there is none.
func decisionDate(text string) string {
	found := dateInText.FindString(text)
	if len(found) <= len("2026-06-28") {
		return found
	}
	t, err := isotime.Parse(strings.ToUpper(found))
	if err != nil {
		return ""
	}
	return isotime.FormatExact(t)
}

// normalStatus reads the status from the leading word only: "Accepted. Supersedes 0001" is accepted. A record without a
// status that is known counts as accepted.
func normalStatus(text string) string {
	text = withoutTask(htmlTag.ReplaceAllLiteralString(strings.ToLower(text), ""))
	switch plainWord.FindString(text) {
	case "superseded", "deprecated", "obsolete":
		return kind.ADRSuperseded
	case "rejected":
		return kind.ADRRejected
	case "proposed", "draft", "pending", "discussion":
		return kind.ADRProposed
	}
	return kind.ADRAccepted
}
