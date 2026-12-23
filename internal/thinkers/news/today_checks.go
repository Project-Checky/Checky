package news

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/dlclark/regexp2"

	"github.com/Project-Checky/Checky/internal/evidence"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm/jsonschema"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
)

// These patterns need a word boundary that knows the letters and digits of every language, which package regexp has not:
// "5 Dec" is no date in a word that goes on with an accent. \b of regexp2 does not count a superscript to the word.
const (
	wordStart = `(?<![\p{L}\p{N}_])`
	wordEnd   = `(?![\p{L}\p{N}_])`
)

var (
	// causeWords state a cause. "after", "following", "since" and "once" count only before a pull request, an issue, a change
	// or a merge: "after #12", "since pull request 12 was merged", "following the merge". "since 26 Nov" is a date.
	causeWords = regexp2.MustCompile(
		wordStart+`(?:because|caus(?:e|ed|es|ing)|due to|as a result|result(?:s|ed|ing)? in|led to|leads to|leading to|result of`+
			`|stem(?:s|med|ming)? from|consequence of|introduced by|thanks to|triggered|therefore|hence|which is why)`+wordEnd+
			`|`+wordStart+`(?:after|following|since|once)\s+(?:(?:the\s+)?(?:PRs?|pull requests?|issues?)\s+#?\d+|#\d+`+
			`|(?:merging|the (?:change|merge))`+wordEnd+`)`, regexp2.IgnoreCase)
	// storedDate is a date as the notes store it: "2026-11-27", "2026-11-27T10:00:00Z".
	storedDate = regexp2.MustCompile(
		wordStart+`(\d{4})-(\d{2})-(\d{2})(?:T\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?(?:Z|[+-]\d{2}:\d{2})?)?`, regexp2.None)
	// writtenDate is a date as a sentence writes it: "27 Nov 2026", "27 November", "Nov 2026".
	writtenDate = regexp2.MustCompile(
		wordStart+`(?:(\d{1,2})(?:st|nd|rd|th)?\s+)?`+
			`(Jan(?:uary)?|Feb(?:ruary)?|Mar(?:ch)?|Apr(?:il)?|May|June?|July?|Aug(?:ust)?|Sep(?:t(?:ember)?)?|Oct(?:ober)?`+
			`|Nov(?:ember)?|Dec(?:ember)?)`+wordEnd+`(?:\s+(\d{4})`+wordEnd+`)?`, regexp2.None)
	citedNumber = regexp2.MustCompile(`#(\d{1,6})`+wordEnd, regexp2.None)
)

var monthNames = []string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}

// answerChecks are the checks of the answer for one role. The program checks an answer before a note is built, and asks once
// more with the reason when a check fails:
//
//  1. Every pull request, issue, commit, file and back-ticked name in a text is in the pack, and every note a row cites is a
//     note of the pack.
//  2. Every number with two or more digits is a number of the pack, and every date is a date of it.
//  3. A sentence states no cause, unless it names a pull request and an issue that one change note links.
//  4. The answer fits the schema, and no candidate type is in two tiles.
//  5. Every candidate of tier 1 that got worse is in a tile, and the first of them in the first tile.
//  6. No text names a label of a snapshot: a label is an internal name, and the reader knows the days.
//
// Check 5 alone is repaired after the second answer, not refused, see leadFirst.
type answerChecks struct {
	pack   []*note.Note // as it was sent
	schema *jsonschema.Schema
	labels []string
	leads  []kind.NewsCandidate // must have a tile
	known  knownFigures
	links  []changeLink
}

func newAnswerChecks(pack []*note.Note, schema *jsonschema.Schema, labels []string, leads []kind.NewsCandidate) (answerChecks, error) {
	sent, err := asSent(pack)
	if err != nil {
		return answerChecks{}, err
	}
	c := answerChecks{pack: sent, schema: schema, labels: labels, leads: leads, known: figuresOf(sent)}
	c.links, err = linksOf(sent)
	return c, err
}

// problem says why an answer cannot become the briefing as it stands, "" for no reason.
func (c answerChecks) problem(data jsontext.Value) string {
	if problem := c.refusal(data); problem != "" {
		return problem
	}
	answer, err := readAnswer(data)
	if err != nil {
		return err.Error()
	}
	return leadProblem(c.leads, answer.Tiles)
}

// refusal returns the problem of all checks but the fifth. The shape comes first: the other checks read the answer as the
// schema states it.
func (c answerChecks) refusal(data jsontext.Value) string {
	if err := c.schema.Validate(data); err != nil {
		return fmt.Sprintf("the answer does not fit the schema: %v", err)
	}
	answer, err := readAnswer(data)
	if err != nil {
		return fmt.Sprintf("the answer does not fit the schema: %v", err)
	}
	if twice := namedTwice(answer.Tiles); twice != "" {
		return fmt.Sprintf("the candidate type %s is named twice in the tiles", twice)
	}
	texts, cited := answer.texts(), answer.cited()
	refs := make([]kind.EvidenceRef, len(cited))
	for i, id := range cited {
		refs[i] = kind.EvidenceRef{Note: id}
	}
	return cmp.Or(modelrun.GateProblem(c.pack, texts, refs), c.known.problem(texts), causeProblem(texts, c.links), labelProblem(texts, c.labels))
}

func readAnswer(data jsontext.Value) (todayAnswer, error) {
	var answer todayAnswer
	err := json.Unmarshal(data, &answer)
	return answer, err
}

// texts returns every text of the answer a reader sees.
func (a todayAnswer) texts() []string {
	texts := []string{a.Headline, a.Detail}
	for _, tile := range a.Tiles {
		texts = append(texts, tile.Title, tile.Statement)
		for _, row := range tile.Rows {
			texts = append(texts, row.Text)
		}
		texts = append(texts, tile.Why)
	}
	return texts
}

// cited returns the ids of the notes the rows name.
func (a todayAnswer) cited() []string {
	var ids []string
	for _, tile := range a.Tiles {
		for _, row := range tile.Rows {
			if id := textOf(row.Note); id != "" {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

// namedTwice returns the first type by name that the tiles name more than once.
func namedTwice(tiles []answerTile) string {
	var named []string
	for _, tile := range tiles {
		named = append(named, tile.Candidates...)
	}
	slices.Sort(named)
	for i := 1; i < len(named); i++ {
		if named[i] == named[i-1] {
			return named[i]
		}
	}
	return ""
}

// date is a date of a text. A part that is not stated is 0.
type date struct {
	year, month, day int
}

// statedDate is a date with the words that state it.
type statedDate struct {
	date

	words string
}

// splitDates returns a text without its dates, and the dates. The parts of a date are no counts, so the number check does not
// read them. A month name alone is a word.
func splitDates(text string) (rest string, dates []statedDate) {
	rest = replaceAll(storedDate, text, func(m *regexp2.Match) string {
		dates = append(dates, statedDate{date{numberOf(m, 1), numberOf(m, 2), numberOf(m, 3)}, m.String()})
		return " "
	})
	rest = replaceAll(writtenDate, rest, func(m *regexp2.Match) string {
		day, year := numberOf(m, 1), numberOf(m, 3)
		if m.GroupByNumber(1).Length == 0 && m.GroupByNumber(3).Length == 0 {
			return m.String()
		}
		month := slices.Index(monthNames, m.GroupByNumber(2).String()[:3]) + 1
		dates = append(dates, statedDate{date{year, month, day}, m.String()})
		return " "
	})
	return rest, dates
}

func replaceAll(pattern *regexp2.Regexp, text string, with func(*regexp2.Match) string) string {
	replaced, err := pattern.ReplaceFunc(text, func(m regexp2.Match) string { return with(&m) }, -1, -1)
	if err != nil { // only a time limit is an error, and no pattern has one
		return text
	}
	return replaced
}

func numberOf(m *regexp2.Match, group int) int {
	n, err := strconv.Atoi(textutil.ASCIIDigits(m.GroupByNumber(group).String()))
	if err != nil {
		return 0
	}
	return n
}

// knownFigures are the numbers and dates of a pack.
type knownFigures struct {
	numbers map[float64]bool
	dates   []date
}

// figuresOf reads every number the notes of a pack hold, by its value, and every date. A date or a time is no number here: the
// day or the hour of a stored time is no count.
func figuresOf(pack []*note.Note) knownFigures {
	texts := make([]string, len(pack))
	for i, n := range pack {
		texts[i] = evidence.Text(n)
	}
	rest, dates := splitDates(strings.Join(texts, "\n"))
	known := knownFigures{numbers: make(map[float64]bool)}
	for _, stated := range dates {
		if !slices.Contains(known.dates, stated.date) {
			known.dates = append(known.dates, stated.date)
		}
	}
	for _, quantity := range evidence.Quantities(rest) {
		if value, err := strconv.ParseFloat(textutil.ASCIIDigits(quantity.Value), 64); err == nil {
			known.numbers[value] = true
		}
	}
	return known
}

// has reports whether the pack holds a date: its month, and its day and year when they are stated.
func (k knownFigures) has(d date) bool {
	return slices.ContainsFunc(k.dates, func(known date) bool {
		return known.month == d.month && (d.day == 0 || d.day == known.day) && (d.year == 0 || known.year == 0 || d.year == known.year)
	})
}

// hasNumber reports whether the pack holds a value, or a date of that year.
func (k knownFigures) hasNumber(value float64) bool {
	return k.numbers[value] || slices.ContainsFunc(k.dates, func(d date) bool { return d.year != 0 && float64(d.year) == value })
}

// problem is check 2. Only the value of a number is compared: "38%" and "38 files" both need a 38. A number written with a
// sign needs that sign.
func (k knownFigures) problem(texts []string) string {
	for _, text := range texts {
		rest, dates := splitDates(text)
		for _, stated := range dates {
			if !k.has(stated.date) {
				return fmt.Sprintf("states the date %s, which is not in the request", stated.words)
			}
		}
		for _, quantity := range evidence.Quantities(rest) {
			value, err := strconv.ParseFloat(textutil.ASCIIDigits(quantity.Value), 64)
			if err != nil || countDigits(quantity.Value) < 2 {
				continue
			}
			signed := strings.HasPrefix(quantity.Value, "+") || strings.HasPrefix(quantity.Value, "-")
			if !k.hasNumber(value) && (signed || !k.hasNumber(-math.Abs(value))) {
				return fmt.Sprintf("states the number %s%s, which is not in the request", quantity.Value, quantity.Unit)
			}
		}
	}
	return ""
}

func countDigits(text string) int {
	digits := 0
	for _, r := range text {
		if unicode.IsDigit(r) {
			digits++
		}
	}
	return digits
}

// linksOf returns the changes of a pack that came from a pull request.
func linksOf(pack []*note.Note) ([]changeLink, error) {
	var links []changeLink
	for _, n := range pack {
		if n.Kind != "change" {
			continue
		}
		link, err := note.PayloadOf[changeLink](n)
		if err != nil {
			return nil, err
		}
		if link.PRNumber != 0 {
			links = append(links, link)
		}
	}
	return links, nil
}

// causeProblem is check 3. The exception holds for the sentence that names the linked pair, not for the next one.
func causeProblem(texts []string, links []changeLink) string {
	for _, text := range texts {
		for _, sentence := range sentences(text) {
			word, err := causeWords.FindStringMatch(sentence)
			if err != nil || word == nil {
				continue
			}
			var cited []int
			for m, err := citedNumber.FindStringMatch(sentence); err == nil && m != nil; m, err = citedNumber.FindNextMatch(m) {
				cited = append(cited, numberOf(m, 1))
			}
			isCited := func(number int) bool { return slices.Contains(cited, number) }
			if !slices.ContainsFunc(links, func(link changeLink) bool {
				return isCited(link.PRNumber) && slices.ContainsFunc(link.IssueNumbers, isCited)
			}) {
				return "states a cause (\"" + word.String() + "\") that no change of the request names: say that both things happened"
			}
		}
	}
	return ""
}

// sentences cuts a text at the white space behind a full stop, a question or exclamation mark or a semicolon.
func sentences(text string) []string {
	var found []string
	start, before := 0, ' '
	for i, r := range text {
		if textutil.IsSpace(r) && strings.ContainsRune(".!?;", before) {
			found = append(found, text[start:i])
			start = i
		}
		before = r
	}
	return append(found, text[start:])
}

// labelsOf returns the labels check 6 looks for: of every snapshot and of the window, each with a letter. A label without one
// is a date, and "head" is an English word: the prompt keeps that one out.
func labelsOf(snapshots []note.Frame, window kind.NewsWindow) []string {
	labels := []string{window.FromLabel, window.ToLabel}
	for _, f := range snapshots {
		labels = append(labels, f.Label)
	}
	return slices.DeleteFunc(sortedSet(labels), func(label string) bool {
		return !strings.ContainsFunc(label, unicode.IsLetter) || strings.EqualFold(label, "head")
	})
}

// labelProblem is check 6: no text names a label of a snapshot, as a whole word in any case.
func labelProblem(texts, labels []string) string {
	if len(labels) == 0 {
		return ""
	}
	quoted := make([]string, len(labels))
	for i, label := range labels {
		quoted[i] = regexp.QuoteMeta(label)
	}
	slices.SortStableFunc(quoted, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	pattern, err := regexp.Compile(`(?i)(?:^|[^\p{L}\p{N}_])(` + strings.Join(quoted, "|") + `)(?:$|[^\p{L}\p{N}_])`)
	if err != nil {
		return fmt.Sprintf("the labels of the snapshots cannot be checked: %v", err)
	}
	for _, text := range texts {
		if found := pattern.FindStringSubmatch(text); found != nil {
			return fmt.Sprintf("names the snapshot label %s, an internal name: name the day as \"from_day\" or \"to_day\" of the window names it",
				found[1])
		}
	}
	return ""
}

// leading returns the candidates that must have a tile, in the order of the facts. The first of them must lead.
func leading(candidates []kind.NewsCandidate) []kind.NewsCandidate {
	return slices.DeleteFunc(slices.Clone(candidates), func(c kind.NewsCandidate) bool { return c.Tier != 1 || c.Direction != kind.Worse })
}

// leadProblem is check 5.
func leadProblem(leads []kind.NewsCandidate, tiles []answerTile) string {
	for i, lead := range leads {
		where, missing := tiles, "in no tile"
		if i == 0 {
			where, missing = tiles[:min(1, len(tiles))], "not in the first tile"
		}
		if !slices.ContainsFunc(where, func(tile answerTile) bool { return slices.Contains(tile.Candidates, lead.Type) }) {
			return fmt.Sprintf("the candidate %s has tier 1 and the direction \"worse\", and it is %s", lead.Type, missing)
		}
	}
	return ""
}
