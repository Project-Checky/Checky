package evidence

import (
	"fmt"
	"strings"
)

// Citations of code in plain prose: a file with a line, a file path, and names that only code has.
var (
	// The file name may have several dots ("ghost.component.ts") and a long ending ("application.properties"). The
	// line may be a range: "Scheduler.java:10-90".
	fileLine = compile(`(?<![\w/.-])((?:[\w.-]+/)*[\w-]+(?:\.[\w-]+)*\.[A-Za-z][A-Za-z0-9]{0,11}):(\d+)(?:\s*[-\u2013\u2014]\s*(\d+))?\b`)
	// The same as a link writes it: "Scheduler.java#L10" and "Scheduler.java#L10-L90".
	fileAnchor = compile(`((?:[\w.@~+-]+/)*[\w-]+(?:\.[\w-]+)*\.[A-Za-z][A-Za-z0-9]{0,11})#L(\d+)(?:\s*[-\u2013\u2014]\s*L?(\d+))?\b`)
	filePath   = compile(`(?<![\w/.-])((?:[\w.-]+/)+[\w-]+(?:\.[\w-]+)*\.[A-Za-z][A-Za-z0-9]{0,11})\b`)
	// A file name without a folder, for the endings that are no product names ("Node.js" and "README.md" are left
	// out). A full stop may end the sentence.
	fileName = compile(`(?<![\w/.-])([A-Za-z_][\w-]*(?:\.[\w-]+)*\.(?:java|kt|scala|ts|tsx|py|go|rb|cs|cpp|xml|ya?ml|gradle` +
		`|properties|sql|scss))(?![\w/-]|\.\w|:\d)`)
	codeName = compile(
		`\b(?:[A-Z][a-z0-9]+(?:[A-Z][A-Za-z0-9]*)+` + // InvoiceMailer: a capital inside the word
			`|[a-z][a-z0-9]*[A-Z][A-Za-z0-9]*` + // getInvoice
			`|[A-Za-z][A-Za-z0-9]*_[A-Za-z0-9_]+)\b` + // invoice_mailer
			`|\b[A-Za-z_][\w.]*\(\)` + // send()
			// HTTPClient, IOException: an acronym, then words that end in a part of a class name. Not APIs, OAuth, JUnit,
			// RESTful or product names such as CAMPUSOnline (docs/adr/0245)
			`|\b[A-Z]{2,}(?:[A-Z][a-z0-9]+)*?(?:Client|Parser|Exception|Error|Service|Factory|Context|Utils?|Repository` +
			`|Manager|Handler|Controller|Config|Configuration|Request|Response|Object|Builder|Mapper|View|Listener` +
			`|Connection|Stream|Reader|Writer|Helper|Provider|Adapter|Resource|Entity|Component|Module|Test|Dto|Event` +
			`|Filter|Interceptor|Converter|Serializer|Deserializer|Validator|Template|Session|Socket|Channel|Server)\b`)
)

// CheckCode checks citations of code in plain prose, also without back-ticks.
//
// A file with a line ("src/a.py:99", "src/a.py#L99") needs a place of the pack that covers the line, and a range
// ("src/a.py:10-90") one place that covers all of it. A file path and a file name with an ending of code ("Ghost.java")
// must occur in the pack.
func (p *Pack) CheckCode(texts ...string) string {
	return p.checkEach(texts, false)
}

// CheckCodeAndNames is CheckCode for a text that has no code of its own. A name that only code has (a capital inside
// the word, an underscore, "name()") must occur in the pack too (docs/adr/0181, 0199).
func (p *Pack) CheckCodeAndNames(texts ...string) string {
	return p.checkEach(texts, true)
}

func (p *Pack) checkEach(texts []string, names bool) string {
	for _, text := range texts {
		if problem := p.checkCode([]rune(text), names); problem != "" {
			return problem
		}
	}
	return ""
}

func (p *Pack) checkCode(text []rune, names bool) string {
	// an address alone in back-ticks is read exactly as written, then taken out of the text
	for _, ticked := range backTicks.all(text) {
		if isWholeAddress(ticked.group(1)) {
			if problem := p.checkAddresses([]rune(strings.TrimSpace(ticked.group(1))), true); problem != "" {
				return problem
			}
		}
	}
	text = backTicks.replace(text, func(ticked match) string {
		if isWholeAddress(ticked.group(1)) {
			return " "
		}
		return ticked.whole()
	})
	if problem := p.checkAddresses(text, false); problem != "" {
		return problem
	}
	// a whole address is checked as one, its parts are not read again
	text = fileAddress.replace(text, func(match) string { return " " })
	for _, m := range append(fileLine.all(text), fileAnchor.all(text)...) {
		if problem := p.checkLines(m.group(1), m.group(2), m.group(3)); problem != "" {
			return problem
		}
	}
	for _, path := range append(groups(filePath, text, 1), groups(fileName, text, 1)...) {
		if !p.hasName(path) {
			return fmt.Sprintf("names the file %s, which is not in the evidence pack", path)
		}
	}
	if !names {
		return ""
	}
	for _, name := range groups(codeName, text, 0) {
		if !p.hasName(strings.TrimSuffix(name, "()")) {
			return fmt.Sprintf("names %s, which is not in the evidence pack", name)
		}
	}
	return ""
}

// checkLines looks for one place that shows all cited lines. A short form names the end of the path: "Scheduler.java"
// for "src/sched/Scheduler.java". "legacy/src/sched/Scheduler.java" is another file.
func (p *Pack) checkLines(path, line, last string) string {
	first, final := lineRange(line, last)
	for _, shown := range p.places {
		if (shown.path == path || strings.HasSuffix(shown.path, "/"+path)) && shown.covers(first, final) {
			return ""
		}
	}
	if last != "" {
		return fmt.Sprintf("cites %s:%s-%s, and no note of the evidence pack shows these lines", path, line, last)
	}
	return fmt.Sprintf("cites %s:%s, and no note of the evidence pack shows that line", path, line)
}
