package history

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"github.com/dlclark/regexp2"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// marker is an explicit credit to an AI tool in a text.
type marker struct {
	start int // in characters
	tool  string
	text  string
}

func (m marker) compare(other marker) int {
	return cmp.Or(cmp.Compare(m.start, other.start), strings.Compare(m.tool, other.tool), strings.Compare(m.text, other.text))
}

// aiTool is the identity of a tool in the forms a credit has.
type aiTool struct {
	id     string // as a note states it
	name   string // as a credit writes it
	login  string // the GitHub accounts, in lower case without "[bot]"
	emails string // the addresses of its credits, "" when it has none
}

// otherTool is the id of the tools without a value of their own, the last row of the table.
const otherTool = "other"

var aiTools = []aiTool{
	{"claude", `(?:Anthropic[ \t]+)?Claude(?:\.ai)?(?:[ \t]+(?:Code|Opus|Sonnet|Haiku|Fable))?`, `claude(?:-code)?`,
		`(?:noreply|claude)@anthropic\.com`},
	{"copilot", `(?:GitHub[ \t]+)?Copilot(?:[ \t-]+CLI)?`, `(?:github-)?copilot(?:-swe-agent)?`, `copilot@github\.com`},
	{"cursor", `Cursor(?:[ \t]+Agent)?`, `cursor(?:-?agent)?`, `cursoragent@cursor\.com`},
	{"codex", `(?:OpenAI[ \t]+)?Codex`, `(?:openai-)?codex|chatgpt-codex-connector`, `noreply@openai\.com`},
	{"jules", `(?:Google[ \t]+)?Jules`, `google-labs-jules`, ``},
	{"devin", `Devin(?:[ \t]+AI)?`, `devin(?:-ai-integration)?`, ``},
	{"aider", `aider`, `aider`, `[` + word + `.+-]+@aider\.chat`},
	{"gemini", `(?:Google[ \t]+)?Gemini(?:[ \t]+(?:CLI|Code[ \t]+Assist))?`, `gemini-code-assist`, ``},
	{otherTool, `Grok|CodeRabbit|OpenCode|GLM|(?:OpenAI[ \t]+)?(?:Chat)?GPT(?:-[` + word + `.]+)?|OpenAI`, `coderabbitai`,
		`grok@x\.ai`},
}

// toolTraces are in every text that can hold a marker, because each form names a tool or its address. The patterns need
// regexp2 and are far slower, and most messages of a long history name none.
var toolTraces = []string{
	"claude", "anthropic", "copilot", "cursor", "codex", "openai", "jules", "devin", "aider", "gemini", "grok", "x.ai", "coderabbit",
	"opencode", "glm", "gpt",
}

func mayCredit(text string) bool {
	text = strings.ToLower(text)
	return slices.ContainsFunc(toolTraces, func(trace string) bool { return strings.Contains(text, trace) })
}

// The patterns below look at what stands before and after a match, which package regexp cannot do.
const (
	perLine = regexp2.RegexOptions(regexp2.IgnoreCase | regexp2.Multiline)

	word      = `\p{L}\p{N}_` // inside of a character class. \w of regexp2 leaves out some
	notBefore = `(?<![` + word + `-])`
	notAfter  = `(?![` + word + `-])`
	wordEnds  = `(?![` + word + `])`
	// tail is what may follow a name in a credit: a version and a remark in brackets, as in "Claude Opus 5.5 (1M context)"
	// The remark has a limit, far above any real one: a stranger can write a pull request that repeats "claude (" ten thousand
	// times on one line, and every name would else be read on to the end of that line.
	tail = `(?:[ \t]+v?\d[` + word + `.]*)?(?:[ \t]*\([^)\r\n]{0,200}\))?`
)

// toolPattern says which tool a pattern stands for.
type toolPattern struct {
	tool string
	*regexp2.Regexp
}

func (p toolPattern) in(s string) bool {
	found, _ := p.MatchString(s) // the only error is a time limit, and none is set
	return found
}

func toolPatterns(build func(aiTool) string) []toolPattern {
	var patterns []toolPattern
	for _, tool := range aiTools {
		if expr := build(tool); expr != "" {
			patterns = append(patterns, toolPattern{tool.id, regexp2.MustCompile(expr, regexp2.IgnoreCase)})
		}
	}
	return patterns
}

var (
	toolNames  = toolPatterns(func(t aiTool) string { return notBefore + `(?:` + t.name + `)` + notAfter })
	toolEmails = toolPatterns(func(t aiTool) string {
		if t.emails == "" {
			return ""
		}
		return `(?<![` + word + `.+-])(?:` + t.emails + `)(?![` + word + `.-])`
	})
	// the whole name of a co-author: the tool name, then the end, an address, a comma or the next key of the line
	wholeNames = toolPatterns(func(t aiTool) string {
		return `\A[ \t]*(?:` + t.name + `)` + tail + `[ \t]*(?=$|[<,]|[A-Za-z-]+:)`
	})
	toolLogins = toolPatterns(func(t aiTool) string { return `\A(?:` + t.login + `)\z` })

	noreply    = regexp2.MustCompile(`<\d+\+([`+word+`-]+)(?:\[bot\])?@users\.noreply\.github\.com>`, regexp2.IgnoreCase)
	nextPerson = regexp.MustCompile(`>[ \t]*,`)
)

func anyName(tools []aiTool) string {
	var names []string
	for _, tool := range tools {
		names = append(names, "(?:"+tool.name+")")
	}
	return "(?:" + strings.Join(names, "|") + ")"
}

var (
	// "Co-authored by" without the colon occurs too
	creditLine = regexp2.MustCompile(
		`^[ \t]*((Co-authored[- ]by|Generated-by|Assisted-by)`+wordEnds+`:?[ \t]*([^\r\n]*))`, perLine)
	phrases = creditPhrases()
	// the quoted subject of a reverted change is not a statement about the revert
	reverted = regexp2.MustCompile(`(?<![`+word+`])Revert[ \t]+"[^\r\n]*"`, regexp2.IgnoreCase)
)

func creditPhrases() []*regexp2.Regexp {
	names := anyName(aiTools)
	// a cursor is also a thing in code, so "the cursor was used" credits nobody
	noCursor := anyName(slices.DeleteFunc(slices.Clone(aiTools), func(t aiTool) bool { return t.id == "cursor" }))
	var compiled []*regexp2.Regexp
	for _, expr := range []string{
		`Generated[ \t]+(?:with|by)[ \t]+(?:\[` + names + `\]|` + names + notAfter + `)`,
		`(?:with[ \t]+(?:the[ \t]+)?assistance(?:[ \t]+(?:of|from|by))?|assisted[ \t]+by)[ \t]+` + names + notAfter,
		`claude\.ai/code/session_[` + word + `]+`,
		notBefore + noCursor + tail + `[ \t]+was[ \t]+used` + wordEnds,
		// the phrase the pull request template of Hadoop asks for. Its placeholder "<tool>" is no tool
		`Contains[ \t]+(?:content|code)[ \t]+(?:generated|written|contributed)[ \t]+by[ \t]+` + names + notAfter + tail,
	} {
		compiled = append(compiled, regexp2.MustCompile(expr, perLine))
	}
	return compiled
}

// creditIn returns the first credit line for a tool in a text, nil without one.
func creditIn(text string) *marker {
	if !mayCredit(text) {
		return nil
	}
	return first(credits(text))
}

// markerIn returns the first credit line or phrase that names a tool in a text, nil without one.
func markerIn(text string) *marker {
	if !mayCredit(text) {
		return nil
	}
	return first(append(credits(text), creditsInPhrases(text)...))
}

func first(found []marker) *marker {
	if len(found) == 0 {
		return nil
	}
	m := slices.MinFunc(found, marker.compare)
	m.text = textutil.TrimRightSpace(m.text)
	return &m
}

func credits(text string) []marker {
	var found []marker
	for m := range matches(creditLine, text) {
		groups := m.Groups()
		key, value := strings.ToLower(groups[2].String()), groups[3].String()
		tool := ""
		if strings.HasPrefix(key, "co-authored") {
			tool = toolOfCoAuthors(value)
		} else {
			tool = toolNamed(value) // "Generated-by: Protobuf" names no AI tool
		}
		if tool != "" {
			found = append(found, marker{m.Index, tool, groups[1].String()})
		}
	}
	return found
}

func creditsInPhrases(text string) []marker {
	// blanks in its place keep the positions of the rest
	text, _ = reverted.ReplaceFunc(text, func(m regexp2.Match) string { return strings.Repeat(" ", m.Length) }, -1, -1)
	var found []marker
	for _, phrase := range phrases {
		for m := range matches(phrase, text) {
			found = append(found, marker{m.Index, cmp.Or(toolNamed(m.String()), otherTool), m.String()})
		}
	}
	return found
}

// matches yields every match of a pattern. The error of regexp2 is a time limit, and none is set.
func matches(pattern *regexp2.Regexp, text string) func(yield func(*regexp2.Match) bool) {
	return func(yield func(*regexp2.Match) bool) {
		m, _ := pattern.FindStringMatch(text)
		for m != nil && yield(m) {
			m, _ = pattern.FindNextMatch(m)
		}
	}
}

// toolNamed returns the tool whose name or address stands first in a text, "" for none.
func toolNamed(text string) string {
	var found []marker
	for _, pattern := range slices.Concat(toolNames, toolEmails) {
		if m, _ := pattern.FindStringMatch(text); m != nil {
			found = append(found, marker{start: m.Index, tool: pattern.tool})
		}
	}
	if len(found) == 0 {
		return ""
	}
	return slices.MinFunc(found, marker.compare).tool
}

func toolOfLogin(name string) string {
	login := strings.TrimSuffix(strings.ToLower(textutil.TrimSpace(name)), "[bot]")
	return firstTool(toolLogins, login)
}

func firstTool(patterns []toolPattern, text string) string {
	i := slices.IndexFunc(patterns, func(p toolPattern) bool { return p.in(text) })
	if i < 0 {
		return ""
	}
	return patterns[i].tool
}

// toolOfCoAuthors returns the tool among the co-authors of one line, "" when all of them are people.
func toolOfCoAuthors(line string) string {
	for _, person := range people(line) {
		name, _, _ := strings.Cut(person, "<")
		if m, _ := noreply.FindStringMatch(person); m != nil {
			name = m.Groups()[1].String()
		}
		if tool := cmp.Or(firstTool(toolEmails, person), toolOfLogin(name), firstTool(wholeNames, person)); tool != "" {
			return tool
		}
	}
	return ""
}

// people splits "A <a@x>, B" behind the addresses.
func people(line string) []string {
	var found []string
	start := 0
	for _, at := range nextPerson.FindAllStringIndex(line, -1) {
		found = append(found, line[start:at[0]+len(">")])
		start = at[1]
	}
	return append(found, line[start:])
}

// markerOfAuthor returns the marker of a change whose author is the bot account of a tool.
func markerOfAuthor(author, authorType string) *marker {
	if authorType != kind.AuthorBot && !strings.HasSuffix(strings.ToLower(author), "[bot]") {
		return nil
	}
	if tool := toolOfLogin(author); tool != "" {
		return &marker{tool: tool, text: author}
	}
	return nil
}
