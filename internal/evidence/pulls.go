package evidence

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/Project-Checky/Checky/internal/textutil"
)

var (
	// A label says that the numbers after it are pull requests, in any spelling, also for a list: "PRs #12, #13 and
	// #14". A colon and the marks of Markdown emphasis may stand behind it: "Merged PRs: #12", "**PRs:** #12".
	pullLabel = compile("(?<![A-Za-z0-9])(PRs?|pull\\s+requests?)[\\s:*_`]*(?=#?\\d)", ignoreCase)
	// The marks of emphasis may stand around a number: "**#12** and **#14**".
	listItem = compile("\\G[\\s*_`]*(#?)(\\d{1,6})(?![0-9A-Za-z])[*_`]*")
	// A short note in brackets may stand behind an item: "PRs #12 (implementation) and #14 (tests)".
	listSeparator = compile("\\G\\s*(?:\\([^()\\n]{0,80}\\)\\s*)?(,\\s*and|,\\s*or|,|and|or|&|/)\\s*(?=[*_`]*#?\\d)", ignoreCase)
)

// labelled is a number that a label calls a pull request.
type labelled struct {
	position int // in characters
	number   int
}

// labelledPulls returns every number of a text that a label calls a pull request.
//
// "PR #12", "pr 12", "PR #1 and #2" and every number of "PRs 12, 13 and 14". A number without "#" goes on the list only
// after a plural label. It is a count, and ends the list, when the word after it is one of the listed words for what
// is counted: in "PR #13013, 2 modules changed" and "PRs #12, #13, and 2 commits" the 2 is a count. Before any other
// word it is a pull request: "PRs 12 and 99 changed billing", "PRs 12 and 99 address the same regression".
func labelledPulls(text []rune) []labelled {
	var found []labelled
	for _, label := range pullLabel.all(text) {
		plural := strings.HasSuffix(strings.ToLower(label.group(1)), "s")
		if plural && isStatusCount(text, label) {
			continue // "Merged PRs: 37." states how many, it names no pull request
		}
		for position := label.end(); ; {
			item, ok := listItem.find(text, position)
			if !ok {
				break
			}
			number := atoi(item.group(2))
			if position != label.end() && item.group(1) == "" && (!plural || isCount(number, text[item.end():])) {
				break
			}
			found = append(found, labelled{position: item.startOf(2), number: number})
			next, ok := listSeparator.find(text, item.end())
			if !ok {
				break
			}
			position = next.end()
		}
	}
	return found
}

// atoi reads digits. A number beyond the range of int is the largest one, which no note has.
func atoi(digits string) int {
	number, _ := strconv.Atoi(asciiDigits(digits))
	return number
}

// asciiDigits writes the decimal digits of every script as 0 to 9, which is what strconv reads.
func asciiDigits(text string) string {
	return strings.Map(func(r rune) rune {
		if r < unicode.MaxASCII || !unicode.IsDigit(r) {
			return r
		}
		first := r
		for unicode.IsDigit(first - 1) {
			first-- // the ten digits of a script follow each other, and so do scripts
		}
		return '0' + (r-first)%10
	}, text)
}

var (
	wordBeforeLabel = compile("([A-Za-z]+)[ *_`]*$")
	countOfThem     = compile("\\G,\\s*(?:and\\s+)?[*_`]*\\d{1,6}\\s+of\\s+(?:them|these|those|which)\\b", ignoreCase)
	listOnNextLine  = compile("\\G\\s*\\n\\s*[*_`]*#\\d")
	endOfLine       = compile("\\G[*_`]*\\s*(?:\\.\\s*(?:\\n|$)|\\.?\\s*\\n|\\.?$)")
)

// pullStates are the states of pull requests a heading counts: "Merged PRs: 37", "Open pull requests: 5".
var pullStates = textutil.WordSet("merged open opened closed new total")

// isStatusCount recognises a count behind a heading of a state of pull requests: a state word, a plural label, a
// colon, one bare number that ends the sentence or the line ("Merged PRs: 37.", "**Open pull requests:** 5"). Anything
// else after the number keeps it a pull request: "Merged PRs: 14 was the cache fix" and "Merged PRs: 12, 14 and 15"
// are checked. "Merged PRs: 2, 1 of them automated" is a count too (docs/adr/0245).
func isStatusCount(text []rune, label match) bool {
	state, found := wordBeforeLabel.find(text[max(0, label.start()-40):label.start()], 0)
	if !found || !pullStates[strings.ToLower(state.group(1))] || !strings.Contains(string(text[label.endOf(1):label.end()]), ":") {
		return false
	}
	item, found := listItem.find(text, label.end())
	if !found || item.group(1) != "" {
		return false
	}
	if _, more := countOfThem.find(text, item.end()); more {
		return true
	}
	if _, more := listSeparator.find(text, item.end()); more {
		return false
	}
	if _, more := listOnNextLine.find(text, item.end()); more {
		return false // the list goes on: "Merged PRs: 13013\nand 14"
	}
	_, ends := endOfLine.find(text, item.end())
	return ends
}

// counted is what a text counts next to pull requests. Only these words make a bare number a count: any other word
// may be a verb ("PRs 12 and 99 address the same regression"), and then the number is a pull request and is checked.
var counted = textutil.WordSet(`others commits files modules changes lines tests issues classes packages edges findings imports
	reviews comments regressions bugs functions methods endpoints cycles authors days weeks months years times
	services components dependencies references contributors developers violations hotspots decisions snapshots rules
	releases versions branches quarters hours minutes seconds teams owners repositories repos folders directories
	interfaces layers adrs failures errors warnings revisions migrations tables entities controllers resources pages
	routes events messages topics partitions nodes`)

// countedOne is the same in the singular. It reads as a count only behind the number 1: "change" and "test" are verbs too.
var countedOne = textutil.WordSet(`commit file module change line test issue class package edge finding import review comment
	regression bug function method endpoint cycle author day week month year time`)

// betweenCount are the words that may stand between a count and what is counted: "2 more commits", "3 other files".
var betweenCount = textutil.WordSet("more other further additional new small large later earlier")

var (
	nextWords = regexp.MustCompile(`^(?:[\s\pZ]+[A-Za-z]+){0,3}`)
	markedAs  = regexp.MustCompile(`(?i)^[\s\pZ]+(?:other|more|further|additional)[\s\pZ]`)
	latinWord = regexp.MustCompile(`[A-Za-z]+`)
)

// isCount reports whether the text after a bare number says that the number is a count: one of the listed words for
// what is counted ("2 commits"), its singular behind the number 1 ("1 file"), or "of them", "of these", "of those",
// "of which". One word may stand between ("2 more commits"). Alone it says nothing: "PRs 12 and 99 further reduce
// latency".
func isCount(number int, rest []rune) bool {
	text := string(rest)
	words := latinWord.FindAllString(strings.ToLower(nextWords.FindString(text)), -1)
	if len(words) > 0 && betweenCount[words[0]] {
		words = words[1:] // "2 more commits", "2 more of those"
	}
	first, second := at(words, 0), at(words, 1)
	switch {
	case first == "of" && (second == "them" || second == "these" || second == "those" || second == "which"):
		return true // "PRs 12 and 14 of the series" names two pull requests
	case (first == "prs" || first == "pull" && second == "requests") && markedAs.MatchString(text):
		// "3 other PRs". "PRs 12 and 14 pull requests from the queue" names two pull requests
		return true
	}
	return counted[first] || number == 1 && countedOne[first]
}

func at(words []string, i int) string {
	if i < len(words) {
		return words[i]
	}
	return ""
}
