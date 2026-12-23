package team

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// Themes read several signals together, by fixed rules (docs/adr/0314).
//
// The signals stay neutral: only a theme carries a judgement, and only by the rules below. A signal without enough data
// gives no sign. No model takes part, and no text here can hold a login: every sentence is a fixed template filled
// with signal names and numbers. dashboard/scripts/harmonyThemes.mjs follows the same rules for the sample, and
// tests/fixtures/harmony_themes_cases.json holds the cases both must answer alike, so a change here goes there too.

var (
	discussionSignals = []string{commentsPer100Lines, threadsPerPR}
	// merging around review: more of these is a sign of shallow review that fewer comments alone cannot give
	bypassSignals = []string{shareThin, shareWithoutApproval, shareSelfMerged}
	depthSignals  = slices.Concat(discussionSignals, bypassSignals)
	// reactions and emoji are no reading of what people wrote, so only these decide a tone
	commentSignals = []string{shareWarm, shareTense, shareThanks}
	kindSignals    = []string{shareWarm, shareThanks}
)

// The readings that another rule looks at.
const (
	notEnoughData = "Not enough data"
	notMeasured   = "Not measured"
	firstReading  = "First reading"
	shallower     = "Getting shallower"
	deeper        = "Getting deeper"
	steady        = "Steady"
	mixed         = "Mixed"
)

const (
	usedSignals = "signals the reading uses"
	// the depth theme lists the change requests too, so its sentences say which five signals the rule reads
	usedDepthSignals = usedSignals + " (comments, threads, thin reviews, merges without an approval and merges by their author)"

	toShallower = "shallower review"
	toDeeper    = "deeper review"
)

// readThemes returns the four themes of a note, in their order, from its signals.
func readThemes(signals []kind.HarmonySignal) []kind.HarmonyTheme {
	moves, reasons := make(movements, len(signals)), make(map[string]string, len(signals))
	for _, s := range signals {
		moves[s.ID] = movement{way: s.Movement, baseline: s.Baseline, now: s.Latest.Value}
		reasons[s.ID] = s.Reason
	}
	toneReason := cmp.Or(reasons[shareWarm], reasons[shareTense], reasons[shareThanks], reasons[sharePositiveSigns])
	depth := readDepth(moves)
	return []kind.HarmonyTheme{
		readSpread(moves), depth, readFlow(moves, depth.Reading, reasons[medianMinutes]), readTone(moves, toneReason),
	}
}

func theme(id, reading, flag, text string) kind.HarmonyTheme {
	d := ledger.theme(id)
	t := kind.HarmonyTheme{
		ID: id, Label: d.Label, Reading: reading, Flag: flag, Sentence: sentence(text), Signals: slices.Clone(d.Signals),
	}
	if flag == kind.FlagLook {
		t.Question = d.Question
	}
	return t
}

func tooFew(id string, moves movements, ids []string, used string) kind.HarmonyTheme {
	found := "None"
	if known := len(moves.known(ids)); known > 0 {
		found = "Only " + numberWord(known)
	}
	return theme(id, notEnoughData, kind.FlagNone, fmt.Sprintf(
		"%s of the %s %s can be compared with earlier quarters, and it needs two", found, numberWord(len(ids)), used))
}

// followed puts a further statement behind a text, when there is one.
func followed(text, by, more string) string {
	if more == "" {
		return text
	}
	return text + by + more
}

func readSpread(moves movements) kind.HarmonyTheme {
	const id = "spread"
	ids := ledger.theme(id).Signals
	if len(moves.known(ids)) < 2 {
		return tooFew(id, moves, ids, usedSignals)
	}
	up, down := moves.that(kind.MovementUp, ids), moves.that(kind.MovementDown, ids)
	rose, fell, rest := moves.steps(up, len(ids), ""), moves.steps(down, len(ids), ""), moves.rest(ids)
	switch {
	case len(up) == 0 && len(down) == 0:
		return theme(id, steady, kind.FlagNone, moves.held(ids, usedSignals))
	case len(up) > 0 && len(down) > 0:
		return theme(id, mixed, kind.FlagNone, followed(rose+", while "+fell, ", and ", rest))
	case len(up) >= 2:
		return theme(id, "Broadening", kind.FlagGood, followed(rose, ", while ", rest))
	case len(down) >= 2:
		return theme(id, "Narrowing", kind.FlagLook, followed(fell, ", while ", rest))
	}
	return theme(id, mixed, kind.FlagNone, followed(rose+fell, ", while ", rest)) // one of the two is empty
}

func readDepth(moves movements) kind.HarmonyTheme {
	const id = "depth"
	if len(moves.known(depthSignals)) < 2 {
		return tooFew(id, moves, depthSignals, usedDepthSignals)
	}
	// Signals of merging around review come first: the readings hinge on them, so the sentence names them before the
	// comments.
	shallow := slices.Concat(moves.that(kind.MovementUp, bypassSignals), moves.that(kind.MovementDown, discussionSignals))
	deep := slices.Concat(moves.that(kind.MovementDown, bypassSignals), moves.that(kind.MovementUp, discussionSignals))
	switch {
	case len(shallow) >= 2 && len(shallow) > len(deep) && hasBypass(shallow):
		return theme(id, shallower, kind.FlagLook, moves.steps(shallow, 2, toShallower))
	case len(deep) >= 2 && len(deep) > len(shallow) && hasBypass(deep):
		return theme(id, deeper, kind.FlagGood, moves.steps(deep, 2, toDeeper))
	case len(shallow) == 0 && len(deep) == 0:
		return theme(id, steady, kind.FlagNone, moves.held(depthSignals, usedDepthSignals))
	case len(shallow) > 0 && len(deep) > 0:
		return theme(id, mixed, kind.FlagNone, bothWays(moves, shallow, deep))
	case len(shallow) > 0:
		return theme(id, mixed, kind.FlagNone, oneWay(moves, shallow, toShallower, "rise"))
	}
	return theme(id, mixed, kind.FlagNone, oneWay(moves, deep, toDeeper, "fall"))
}

func hasBypass(ids []string) bool {
	return slices.ContainsFunc(ids, func(id string) bool { return slices.Contains(bypassSignals, id) })
}

func bothWays(moves movements, shallow, deep []string) string {
	text := moves.step(shallow[0]) + ", while " + moves.step(deep[0])
	more, fewer := len(shallow)-1, len(deep)-1
	switch {
	case more > 0 && fewer > 0:
		return fmt.Sprintf("%s, and %s and %s more to %s", text, alsoPointing(more, toShallower), numberWord(fewer), toDeeper)
	case more > 0:
		return text + ", and " + alsoPointing(more, toShallower)
	case fewer > 0:
		return text + ", and " + alsoPointing(fewer, toDeeper)
	}
	return text
}

// oneWay describes signals that point the same way and still give no reading.
func oneWay(moves movements, ids []string, pointTo, change string) string {
	text := moves.steps(ids, 2, pointTo)
	if hasBypass(ids) {
		return followed(text, ", while ", moves.rest(depthSignals))
	}
	// Quieter reviews alone can mean cleaner changes, so they are not read as shallower. The sentence says whether the
	// merges around review could back that up.
	if len(moves.known(bypassSignals)) > 0 {
		return fmt.Sprintf("%s, with no %s in merges around review", text, change)
	}
	return text + "; merges around review have no comparison yet"
}

// readFlow reads the time to merge together with the reading of the depth theme. reason says why it is missing.
func readFlow(moves movements, depth, reason string) kind.HarmonyTheme {
	const id = "flow"
	step := moves.step(medianMinutes)
	switch moves.way(medianMinutes) {
	case kind.MovementDown:
		switch depth {
		case shallower:
			return theme(id, "Faster", kind.FlagNone, step+", together with shallower reviews")
		case steady, deeper:
			return theme(id, "Faster", kind.FlagGood, step)
		}
		// speed counts as good only when review held or deepened
		return theme(id, "Faster", kind.FlagNone, step)
	case kind.MovementUp:
		if depth == deeper {
			return theme(id, "Slower", kind.FlagNone, step+", with the time going into deeper reviews")
		}
		return theme(id, "Slower", kind.FlagLook, step)
	case kind.MovementLevel:
		return theme(id, steady, kind.FlagNone, step)
	}
	return theme(id, notEnoughData, kind.FlagNone, cmp.Or(reason, "The median time to merge cannot be compared with earlier quarters"))
}

// readTone reads the tone of comments. reason says why it was not measured.
func readTone(moves movements, reason string) kind.HarmonyTheme {
	const id = "tone"
	if len(moves.known(commentSignals)) == 0 {
		if first := firstTone(moves); first != "" {
			return theme(id, firstReading, kind.FlagNone, first+", and there is no earlier quarter to compare with")
		}
		return theme(id, notMeasured, kind.FlagNone, toneMissing(moves, reason))
	}
	up, down := moves.that(kind.MovementUp, kindSignals), moves.that(kind.MovementDown, kindSignals)
	tense := moves.step(shareTense)
	var calmer []string
	switch moves.way(shareTense) {
	case kind.MovementUp:
		others := slices.Concat(up, down)
		return theme(id, "More tense", kind.FlagLook, followed(tense, ", while ", moves.steps(others, 2, "")))
	case kind.MovementDown:
		calmer = []string{shareTense}
	}
	switch {
	case len(up) > 0 && len(down) > 0:
		text := moves.step(up[0]) + ", while " + moves.step(down[0])
		return theme(id, mixed, kind.FlagNone, followed(text, ", and ", moves.steps(calmer, 1, "")))
	case len(up) > 0:
		return theme(id, "Warmer", kind.FlagGood, moves.steps(slices.Concat(up, calmer), 3, ""))
	case len(down) > 0:
		return theme(id, "Cooler", kind.FlagNone, moves.steps(slices.Concat(down, calmer), 3, ""))
	case len(calmer) > 0:
		return theme(id, "Calmer", kind.FlagGood, followed(tense, ", while ", moves.rest(commentSignals)))
	}
	text := moves.held(commentSignals, "comment signals")
	if way := moves.way(sharePositiveSigns); way == kind.MovementUp || way == kind.MovementDown {
		text += "; " + moves.step(sharePositiveSigns)
	}
	return theme(id, steady, kind.FlagNone, text)
}

// firstTone states the shares of the latest quarter when no earlier one can be compared, "" without any.
func firstTone(moves movements) string {
	warm, tense, thanks := moves[shareWarm].now, moves[shareTense].now, moves[shareThanks].now
	var parts []string
	if warm != nil {
		parts = append(parts, formatValue(shareWarm, *warm)+" of judged comments read as warm")
	}
	switch {
	case tense != nil && warm != nil:
		parts = append(parts, formatValue(shareTense, *tense)+" as tense")
	case tense != nil:
		parts = append(parts, formatValue(shareTense, *tense)+" of judged comments read as tense")
	case warm == nil && thanks != nil:
		parts = append(parts, formatValue(shareThanks, *thanks)+" of judged comments thank or praise")
	}
	return strings.Join(parts, " and ")
}

func toneMissing(moves movements, reason string) string {
	const missing = "The tone of comments was not measured"
	text := cmp.Or(reason, missing)
	if !strings.HasPrefix(text, missing) {
		first, size := utf8.DecodeRuneInString(text)
		text = missing + ": " + string(unicode.ToLower(first)) + text[size:]
	}
	text = strings.TrimRight(text, ".")
	if len(moves.known([]string{sharePositiveSigns})) > 0 {
		text += "; " + moves.step(sharePositiveSigns)
	}
	return text
}

// headline counts the flags in one sentence: how many themes are going well and how many are worth a look.
func headline(themes []kind.HarmonyTheme) string {
	look, good, readable, allSteady := 0, 0, 0, true
	for _, t := range themes {
		switch t.Flag {
		case kind.FlagLook:
			look++
		case kind.FlagGood:
			good++
		}
		if t.Reading != notEnoughData && t.Reading != notMeasured && t.Reading != firstReading {
			readable++
			allSteady = allSteady && t.Reading == steady
		}
	}
	switch {
	case readable == 0:
		return "Not enough data yet."
	case look == 0 && good == 0 && allSteady:
		return "Steady."
	case look == 0 && good == 0: // "Steady." would hide a theme that moved without a flag
		return "Nothing stands out."
	case good == 0 && look == 1:
		return "Steady, with one thing to look at."
	case good == 0:
		return textutil.Capitalize(numberWord(look)) + " things to look at."
	case look == 0:
		return fmt.Sprintf("%s %s going well.", textutil.Capitalize(numberWord(good)), textutil.Plural(good, "thing is", "things are"))
	}
	return fmt.Sprintf("%s %s going well, %s to look at.", textutil.Capitalize(numberWord(good)),
		textutil.Plural(good, "thing", "things"), numberWord(look))
}
