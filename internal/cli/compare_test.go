package cli_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/google/go-cmp/cmp"
)

// errorTexts are lines that end with the text of an error. The recorded version words errors in another way, so only what
// stands in front is compared.
var errorTexts = []*regexp.Regexp{
	regexp.MustCompile(`(: round failed: ).*`),
	regexp.MustCompile(`(the rebuild goes on with what is there: ).*`),
	regexp.MustCompile(`(git fetch failed, the clone of \S+ stays as it is: ).*`),
	regexp.MustCompile(`(the log file cannot be written, logging goes to stderr: ).*`),
	regexp.MustCompile(`(cannot be read by this version: ).*`),
	regexp.MustCompile(`( failed, .*, error: |^\S+ +\S+ +failed .*?<seconds>s \(|its last attempt failed \().*`),
}

var (
	// parserError is a message of the option parser of the recorded version. The exit code is what callers read.
	parserError = regexp.MustCompile(`^(Missing |No such |Got unexpected|Option |Invalid value for ')`)
	// padding is what stands before the seconds of a run: a blank less when it takes ten seconds or more
	padding    = regexp.MustCompile(` +<seconds>s`)
	invalidFor = regexp.MustCompile(`^Invalid value(?: for [^:]+)?: `)
	// queryLine is a line of a text answer that shows the filter of a query, once as a dict of the recorded version and now as JSON
	queryLine = regexp.MustCompile(`^ +\d+ notes of \S+ \{`)
	inQuery   = strings.NewReplacer("'", `"`, ": ", ":", ", ", ",")
)

func loosened(line any) any {
	text, ok := line.(string)
	if !ok {
		return line
	}
	for _, pattern := range errorTexts {
		text = pattern.ReplaceAllString(text, "${1}<error>")
	}
	text = padding.ReplaceAllLiteralString(text, " <seconds>s")
	if queryLine.MatchString(text) {
		text = inQuery.Replace(text)
	}
	return text
}

func allLoosened(lines []any) []any {
	out := make([]any, len(lines))
	for i, line := range lines {
		out[i] = loosened(line)
	}
	return out
}

// compare returns what differs from the transcript of a command.
func compare(want, got outcome) []string {
	var out []string
	add := func(what string, want, got any) {
		if difference := difference(want, got); difference != "" {
			out = append(out, what+" (-want +got):\n"+difference)
		}
	}
	add("exit code", want.Exit, got.Exit)
	if want.Help != nil {
		out = append(out, compareHelp(want.Help, got.Stdout)...)
	} else {
		add("stdout", allLoosened(want.Stdout), allLoosened(got.Stdout))
	}
	for _, place := range got.compact {
		out = append(out, place+": no blank behind the colons, the scripts under deploy/ search for it")
	}
	out = append(out, compareStderr(want.Stderr, got.Stderr)...)
	for name := range want.Content {
		if _, there := got.Content[name]; there {
			add("content of "+name, shownStatus(name, want.Content[name]), shownStatus(name, got.Content[name]))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(mergedKeys(want.Files, got.Files))) {
		_, shown := want.Content[name]
		_, seen := got.Content[name]
		if old, now := want.Files[name], got.Files[name]; old != now && (!shown || !seen) {
			out = append(out, fmt.Sprintf("file %s: want the digest %q, got %q", name, old, now))
		}
	}
	add("removed", want.Removed, got.Removed)
	add("boards", shownBoards(want.Boards), shownBoards(got.Boards))
	if len(want.Clones)+len(got.Clones) > 0 {
		add("clones", want.Clones, got.Clones)
	}
	return out
}

// difference compares two values by their canonical JSON, so 3.0 is 3.
func difference(want, got any) string {
	return cmp.Diff(strings.Split(canonicalOf(want), "\n"), strings.Split(canonicalOf(got), "\n"))
}

func canonicalOf(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return err.Error()
	}
	var plain any
	if err := decode(data, &plain); err != nil {
		return err.Error()
	}
	return canonical(plain)
}

func mergedKeys(a, b map[string]string) map[string]string {
	merged := maps.Clone(b)
	if merged == nil {
		merged = make(map[string]string)
	}
	maps.Copy(merged, a)
	return merged
}

func compareStderr(want, got any) []string {
	lines, _ := got.([]any)
	fields, ok := want.(map[string]any)
	if !ok {
		recorded, _ := want.([]any)
		if difference := difference(allLoosened(recorded), allLoosened(lines)); difference != "" {
			return []string{"stderr (-want +got):\n" + difference}
		}
		return nil
	}
	if len(lines) == 0 {
		return []string{fmt.Sprintf("stderr is empty, want %v", fields)}
	}
	message, _ := fields["error"].(string)
	if message == "" || parserError.MatchString(message) { // the text is free, but there has to be one
		return nil
	}
	var text strings.Builder
	for _, line := range lines {
		fmt.Fprintf(&text, "%v ", line)
	}
	message = strings.TrimSuffix(invalidFor.ReplaceAllString(message, ""), ".")
	if !strings.Contains(strings.Join(strings.Fields(text.String()), " "), strings.Join(strings.Fields(message), " ")) {
		return []string{fmt.Sprintf("stderr: want %q in %q", message, text.String())}
	}
	return nil
}

var (
	optionText = regexp.MustCompile(`--[a-z][\w-]*`)
	listed     = regexp.MustCompile(`(?m)^ {2}(--[a-z][\w-]*)`)
)

// compareHelp checks the names in a help text. Its wording is free.
func compareHelp(want map[string][]string, stdout []any) []string {
	var text strings.Builder
	for _, line := range stdout {
		fmt.Fprintln(&text, line)
	}
	var out []string
	named := optionText.FindAllString(text.String(), -1)
	for _, name := range want["options"] {
		if !slices.Contains(named, name) {
			out = append(out, "help: "+name+" is missing")
		}
	}
	for _, match := range listed.FindAllStringSubmatch(text.String(), -1) {
		if !slices.Contains(want["options"], match[1]) {
			out = append(out, "help: "+match[1]+" is new")
		}
	}
	for _, name := range slices.Concat(want["arguments"], want["commands"]) {
		if !namedInHelp(text.String(), name) {
			out = append(out, "help: "+name+" is missing")
		}
	}
	return out
}

// namedInHelp reports whether a help text lists an argument or a command.
func namedInHelp(text, name string) bool {
	return regexp.MustCompile(`(?m)^  ` + regexp.QuoteMeta(name) + ` `).MatchString(text)
}

// shownStatus returns the status file as a reader sees it: a field that is null, 0 or empty is like one that is not there,
// and the error of a failed round is worded in another way in the recorded version.
func shownStatus(name string, content any) any {
	fields, ok := content.(map[string]any)
	if !ok || !strings.HasSuffix(name, ".status.json") {
		return content
	}
	shown := make(map[string]any)
	for key, value := range fields {
		if text := canonicalOf(value); text != "null" && text != "0" && text != "[]" {
			shown[key] = value
		}
	}
	if shown["state"] == "failed" && shown["error"] != nil {
		shown["error"] = "<error>"
	}
	return shown
}

func shownBoards(boards map[string]any) any {
	shown := make(map[string]any)
	for name, change := range boards {
		fields, _ := change.(map[string]any)
		runs, _ := fields["runs"].([]any)
		shown[name] = map[string]any{"notes": fields["notes"], "runs": allLoosened(runs)}
	}
	return shown
}
