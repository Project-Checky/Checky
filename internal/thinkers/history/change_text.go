package history

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// blank is every white space of Unicode, inside of a character class. \s of package regexp knows only ASCII.
const blank = `\t-\r\x1c-\x20\x{85}\p{Z}`

var (
	prSuffix   = regexp.MustCompile(`[` + blank + `]*\(#\p{Nd}+\)[` + blank + `]*$`)
	mention    = regexp.MustCompile(`#(\p{Nd}+)`)
	comment    = regexp.MustCompile(`(?s)<!--.*?-->`)
	checklist  = regexp.MustCompile(`(?m)^[` + blank + `]*[-*][` + blank + `]*\[[ xX]\].*$`)
	headingRow = regexp.MustCompile(`^#{1,6}[` + blank + `]+(.*)$`)
)

// notTickets are upper-case names with a number that are no tickets, the frequent ones in the analysed histories.
var notTickets = map[string]bool{"UTF": true, "SHA": true, "ISO": true, "JDK": true, "GPT": true, "CWE": true, "PR": true}

// closingWords make an issue number behind them the issue a change closes.
var closingWords = []string{"fix", "fixes", "fixed", "close", "closes", "closed", "resolve", "resolves", "resolved"}

// closedNumbers returns the numbers behind a closing keyword: "Fixes #12", "closed: #12".
func closedNumbers(text string) []int {
	return numbersOf(text, func(before string) bool {
		rest := textutil.TrimRightSpace(before)
		if len(rest) == len(before) { // no white space in front of the number
			return false
		}
		rest = textutil.TrimRightSpace(strings.TrimSuffix(rest, ":"))
		last := rest[len(strings.TrimRightFunc(rest, textutil.IsWord)):]
		return slices.ContainsFunc(closingWords, func(word string) bool { return strings.EqualFold(last, word) })
	})
}

// mentionedNumbers returns the numbers of a plain "#12", which is no part of a word, a path or an HTML entity.
func mentionedNumbers(text string) []int {
	return numbersOf(text, func(before string) bool {
		last, size := utf8.DecodeLastRuneInString(before)
		return size == 0 || !textutil.IsWord(last) && last != '/' && last != '&'
	})
}

// numbersOf returns the numbers "#12" in a text that nothing continues, when the text before them passes.
func numbersOf(text string, follows func(before string) bool) []int {
	var numbers []int
	for _, at := range mention.FindAllStringSubmatchIndex(text, -1) {
		if after, size := utf8.DecodeRuneInString(text[at[1]:]); size > 0 && textutil.IsWord(after) || !follows(text[:at[0]]) {
			continue
		}
		if number, err := strconv.Atoi(textutil.ASCIIDigits(text[at[2]:at[3]])); err == nil { // no pull request has a number beyond an int
			numbers = append(numbers, number)
		}
	}
	return numbers
}

// externalRefs returns the ticket keys of another tracker in a text, such as "KAFKA-1234", each once, by name and
// number. A key that touches a letter, a digit, an underscore or a further hyphen is a part of something else.
func externalRefs(text string) []string {
	joins := func(r rune, size int) bool { return size > 0 && (r == '-' || textutil.IsWord(r)) }
	var refs []string
	for at := range len(text) {
		if text[at] != '-' {
			continue
		}
		before := strings.TrimRightFunc(text[:at], func(r rune) bool { return 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' })
		name := text[len(before):at]
		number := text[at+1 : len(text)-len(strings.TrimLeftFunc(text[at+1:], func(r rune) bool { return unicode.Is(unicode.Nd, r) }))]
		if len(name) < 2 || name[0] < 'A' || number == "" || notTickets[name] || joins(utf8.DecodeLastRuneInString(before)) ||
			joins(utf8.DecodeRuneInString(text[at+1+len(number):])) {
			continue
		}
		refs = append(refs, name+"-"+number)
	}
	slices.SortFunc(refs, func(a, b string) int {
		nameA, numberA, _ := strings.Cut(a, "-")
		nameB, numberB, _ := strings.Cut(b, "-")
		return cmp.Or(strings.Compare(nameA, nameB), compareDigits(textutil.ASCIIDigits(numberA), textutil.ASCIIDigits(numberB)), strings.Compare(a, b))
	})
	return slices.Compact(refs)
}

// compareDigits compares two numbers of any length.
func compareDigits(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
}

// intentBody is how many characters of the text follow the title in an intent.
const intentBody = 600

// intentOf returns the title and the start of the text on one line: what the change was meant to do.
//
// HTML comments and checklist lines are dropped, and so is a heading with no text under it: pull request templates
// leave many of those. A heading with text becomes "Heading: text".
func intentOf(title, body string) string {
	var kept []string
	heading := ""
	body = comment.ReplaceAllString(body, "")
	if strings.Contains(body, "[") { // the pattern looks at every line, and many texts have no box
		body = checklist.ReplaceAllString(body, "")
	}
	for _, line := range textutil.Lines(body) {
		line = textutil.TrimSpace(line)
		if found := headingRow.FindStringSubmatch(line); found != nil {
			heading = strings.TrimRight(textutil.TrimSpace(found[1]), ":")
			continue
		}
		if line == "" {
			continue
		}
		if heading != "" {
			kept = append(kept, heading+":")
			heading = ""
		}
		kept = append(kept, line)
	}
	text := textutil.TrimRightSpace(textutil.Truncate(textutil.Collapse(strings.Join(kept, " ")), intentBody))
	title = textutil.Collapse(title)
	if text == "" {
		return title
	}
	return strings.TrimRight(title, ".") + ". " + text
}

// inUTC writes a time in UTC. A value that cannot be read comes back as it is.
func inUTC(value string) string {
	t, err := isotime.Parse(value)
	if err != nil {
		return value
	}
	return isotime.Format(t)
}
