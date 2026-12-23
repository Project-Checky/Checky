package feeds

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/Project-Checky/Checky/internal/textutil"
)

// maxCommentText is how many characters of cleaned text the tone question reads.
const maxCommentText = 2000

// The signs are a small lexicon on purpose: only those whose reading in a review is plain. A fire or a skull reads both
// ways. The heart stands without its variation selector, so both forms of it count once.
var (
	positiveEmoji = []string{"👍", "❤", "🎉", "🚀", "😄", "😃", "😀", "😊", "🙂", "🙏", "👏", "💯", "✨", "🙌", "😍", "🥳"}
	negativeEmoji = []string{"👎", "😕", "😠", "😡", "🙄", "😤", "😞", "😒", "🤦"}
	positiveCodes = setOf("+1", "thumbsup", "heart", "tada", "rocket", "smile", "smiley", "grinning", "blush",
		"slightly_smiling_face", "pray", "clap", "100", "sparkles", "raised_hands", "heart_eyes", "partying_face")
	negativeCodes = setOf("-1", "thumbsdown", "confused", "angry", "rage", "roll_eyes", "triumph", "disappointed",
		"unamused", "facepalm")
)

func setOf(names ...string) map[string]bool {
	set := make(map[string]bool, len(names))
	for _, name := range names {
		set[name] = true
	}
	return set
}

var (
	shortcode   = regexp.MustCompile(`:([a-z0-9_+-]+):`)
	fence       = regexp.MustCompile("(?s)```.*?(?:```|\\z)|~~~.*?(?:~~~|\\z)")
	inlineCode  = regexp.MustCompile("`[^`\n]*`")
	htmlComment = regexp.MustCompile(`(?s)<!--.*?(?:-->|\z)`)
	link        = regexp.MustCompile(`https?://` + notSpace + `+|www\.` + notSpace + `+`)
	mention     = regexp.MustCompile(`@[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?(?:/[A-Za-z0-9_.-]+)?`)
	word        = regexp.MustCompile(`[\p{L}\p{Nl}\p{No}]{2}`)
)

// withoutCode returns the words of a comment: no code, no HTML comment (templates), no quoted line, no link.
func withoutCode(body string) string {
	text := htmlComment.ReplaceAllLiteralString(fence.ReplaceAllLiteralString(body, " "), " ")
	text = inlineCode.ReplaceAllLiteralString(text, " ")
	var kept []string
	for _, line := range textutil.Lines(text) {
		if !strings.HasPrefix(textutil.TrimLeftSpace(line), ">") {
			kept = append(kept, line)
		}
	}
	return link.ReplaceAllLiteralString(strings.Join(kept, "\n"), " ")
}

// anonymous returns what the tone question reads of the words of a comment: every login reads "@someone". It is cut
// here, after the cleaning, so a long quote at the start cannot leave nothing to read.
func anonymous(words string) string {
	return textutil.Truncate(textutil.Collapse(withoutLogins(words)), maxCommentText)
}

// withoutLogins leaves an "@" inside a word alone, as in an e-mail address.
func withoutLogins(text string) string {
	var out strings.Builder
	done := 0
	for _, place := range mention.FindAllStringIndex(text, -1) {
		before, _ := utf8.DecodeLastRuneInString(text[:place[0]])
		if place[0] > 0 && (before == '@' || textutil.IsWord(before)) {
			continue
		}
		out.WriteString(text[done:place[0]])
		out.WriteString("@someone")
		done = place[1]
	}
	out.WriteString(text[done:])
	return out.String()
}

// countSigns counts the positive and negative emoji of a text, as characters and as ":shortcode:".
func countSigns(text string) (positive, negative int) {
	for _, sign := range positiveEmoji {
		positive += strings.Count(text, sign)
	}
	for _, sign := range negativeEmoji {
		negative += strings.Count(text, sign)
	}
	for _, code := range shortcode.FindAllStringSubmatch(text, -1) {
		if positiveCodes[code[1]] {
			positive++
		}
		if negativeCodes[code[1]] {
			negative++
		}
	}
	return positive, negative
}

// canBeJudged reports whether a text has at least one word. An emoji alone counts as a sign and is not judged.
func canBeJudged(text string) bool { return word.MatchString(text) }
