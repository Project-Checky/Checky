package docscan

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// The parts of a SARIF 2.1.0 report that are read. A report that has them in another form is refused as a whole.

type sarifReport struct {
	Runs []sarifRun `json:"runs"`
}

type sarifRun struct {
	Tool struct {
		Driver struct {
			Name  string      `json:"name"`
			Rules []sarifRule `json:"rules"`
		} `json:"driver"`
	} `json:"tool"`
	Bases     map[string]sarifPlace `json:"originalUriBaseIds"`
	Revisions []sarifRevision       `json:"versionControlProvenance"`
	Results   []sarifResult         `json:"results"`
}

type sarifRule struct {
	ID         *string                   `json:"id"`
	Properties map[string]jsontext.Value `json:"properties"`
	Defaults   struct {
		Level string `json:"level"`
	} `json:"defaultConfiguration"`
}

type sarifRevision struct {
	ID       string     `json:"revisionId"`
	MappedTo sarifPlace `json:"mappedTo"`
}

type sarifPlace struct {
	URI  string `json:"uri"`
	Base string `json:"uriBaseId"`
}

type sarifResult struct {
	Kind      string `json:"kind"`
	Level     string `json:"level"`
	RuleID    string `json:"ruleId"`
	RuleIndex *int   `json:"ruleIndex"`
	Rule      struct {
		ID    string `json:"id"`
		Index *int   `json:"index"`
	} `json:"rule"`
	Message struct {
		Text string `json:"text"`
	} `json:"message"`
	Locations []struct {
		Physical struct {
			Artifact sarifPlace `json:"artifactLocation"`
			Region   struct {
				Start lineNumber `json:"startLine"`
				End   lineNumber `json:"endLine"`
			} `json:"region"`
		} `json:"physicalLocation"`
	} `json:"locations"`
	Properties map[string]jsontext.Value `json:"properties"`
}

// lineNumber is a line of a region. A value that is no whole number is stated and is no line, so the result has no place.
type lineNumber struct {
	value  int // 0: no line
	stated bool
}

// UnmarshalJSONFrom reads any JSON value.
func (l *lineNumber) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	raw, err := dec.ReadValue()
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(string(raw))
	if err != nil {
		n = 0
	}
	*l = lineNumber{n, raw.Kind() != jsontext.KindNull}
	return nil
}

// pointer returns nil for a line the report does not state.
func (l lineNumber) pointer() *int {
	if !l.stated {
		return nil
	}
	return &l.value
}

// scanResult is one result of a report, before its place is checked.
type scanResult struct {
	Tool     string
	RuleID   string
	Severity string
	Message  string
	Path     string // in the repository, "" when the report names none
	Revision string // of the scan, "" when unknown
	Line     lineNumber
	End      lineNumber
	Package  string
	Advisory string
	CVSS     *float64
	Level    string
}

// text is the whole result as canonical JSON. It decides between results that agree in everything a reader sorts by, so
// the order does not depend on the order of the files or of the results in them.
func (r scanResult) text() string {
	text, err := canon.Marshal(struct {
		Advisory *string  `json:"advisory"`
		CVSS     *float64 `json:"cvss"`
		End      *int     `json:"end"`
		Level    string   `json:"level"`
		Line     *int     `json:"line"`
		Message  string   `json:"message"`
		Package  *string  `json:"package"`
		Path     string   `json:"path"`
		Revision *string  `json:"revision"`
		RuleID   string   `json:"rule_id"`
		Severity string   `json:"severity"`
		Tool     string   `json:"tool"`
	}{
		optional(r.Advisory), r.CVSS, r.End.pointer(), r.Level, r.Line.pointer(), r.Message, optional(r.Package), r.Path,
		optional(r.Revision), r.RuleID, r.Severity, r.Tool,
	})
	if err != nil { // not for a finite score and texts that came from JSON
		return ""
	}
	return string(text)
}

func optional(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

const unknownName = "unknown"

var vulnerablePackage = regexp.MustCompile(`^Package '([^']+)' is vulnerable to`)

// readSARIF returns the results of a report that say something is wrong. fallback is the revision of the scan when the
// report itself states none.
func readSARIF(text []byte, clone filePath, fallback string) ([]scanResult, error) {
	var report sarifReport
	if jsontext.Value(text).Kind() != jsontext.KindBeginObject {
		return nil, errors.New("the report is no JSON object")
	}
	if err := json.Unmarshal(text, &report, repeatedNames); err != nil {
		return nil, err
	}
	var out []scanResult
	for _, run := range report.Runs {
		out = append(out, run.read(clone, fallback)...)
	}
	return out, nil
}

func (r sarifRun) read(clone filePath, fallback string) []scanResult {
	rules := make(map[string]sarifRule)
	for _, rule := range r.Tool.Driver.Rules {
		if rule.ID != nil {
			rules[*rule.ID] = rule
		}
	}
	r.Revisions = slices.DeleteFunc(slices.Clone(r.Revisions), func(entry sarifRevision) bool { return entry.ID == "" })
	var out []scanResult
	for _, result := range r.Results {
		if result.Kind == "pass" || result.Kind == "notApplicable" || (result.Kind == "informational" && result.Level == "") {
			continue
		}
		rule := r.ruleOf(result)
		id := cmp.Or(result.RuleID, result.Rule.ID, deref(rule.ID), unknownName)
		if named, ok := rules[id]; ok {
			rule = named
		}
		property := func(name string) jsontext.Value { // what the result states wins over its rule
			if own, ok := result.Properties[name]; ok {
				return own
			}
			return rule.Properties[name]
		}
		score := scoreOf(property("security-severity"))
		found := scanResult{
			Tool: cmp.Or(r.Tool.Driver.Name, unknownName), RuleID: id, CVSS: score,
			Message: textutil.Short(result.Message.Text, 500),
			Level:   cmp.Or(result.Level, rule.Defaults.Level, "warning"),
		}
		found.Severity = severityOf(score, propertyText(property("severity")), found.Level)
		found.Package, found.Advisory = propertyText(property("package")), propertyText(property("advisory"))
		if match := vulnerablePackage.FindStringSubmatch(textutil.TrimSpace(result.Message.Text)); match != nil {
			found.Package, found.Advisory = cmp.Or(found.Package, match[1]), cmp.Or(found.Advisory, id)
		}
		var place sarifPlace
		if len(result.Locations) > 0 {
			physical := result.Locations[0].Physical
			place, found.Line, found.End = physical.Artifact, physical.Region.Start, physical.Region.End
		}
		found.Path, found.Revision = r.source(place, clone, fallback)
		out = append(out, found)
	}
	return out
}

// ruleOf returns the rule a result names by its position, the zero rule for none.
func (r sarifRun) ruleOf(result sarifResult) sarifRule {
	index := result.RuleIndex
	if index == nil {
		index = result.Rule.Index
	}
	if rules := r.Tool.Driver.Rules; index != nil && *index >= 0 && *index < len(rules) {
		return rules[*index]
	}
	return sarifRule{}
}

// severities are the severities of a scan.finding, the worst first.
var severities = []string{"critical", "high", "medium", "low", "info"}

func rankOf(severity string) int { return slices.Index(severities, severity) }

// severityOf takes the CVSS score when the tool gives one, else a severity word in its properties, else the SARIF level.
func severityOf(score *float64, word, level string) string {
	if score != nil {
		switch {
		case *score >= 9:
			return "critical"
		case *score >= 7:
			return "high"
		case *score >= 4:
			return "medium"
		case *score > 0:
			return "low"
		}
		return "info"
	}
	if word = strings.ToLower(word); slices.Contains(severities, word) {
		return word
	}
	switch level {
	case "error":
		return "high"
	case "note":
		return "low"
	case "none":
		return "info"
	}
	return "medium"
}

// scoreOf reads a score that is a number or a text with one. nil is anything else.
func scoreOf(property jsontext.Value) *float64 {
	text := string(property)
	if property.Kind() == jsontext.KindString {
		text = textutil.TrimSpace(propertyText(property))
	}
	score, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(score) || math.IsInf(score, 0) || strings.ContainsAny(text, "xX") {
		return nil
	}
	return &score
}

func propertyText(property jsontext.Value) string {
	if property.Kind() != jsontext.KindString {
		return ""
	}
	text, err := jsontext.AppendUnquote(nil, property)
	if err != nil {
		return ""
	}
	return string(text)
}

// located resolves a place through the bases of the run it names.
func (r sarifRun) located(place sarifPlace) uri {
	at := parseURI(place.URI)
	seen := make(map[string]bool)
	for {
		base, ok := r.Bases[place.Base]
		if !ok || seen[place.Base] {
			return at
		}
		seen[place.Base] = true
		at = parseURI(base.URI).resolve(at)
		place = base
	}
}

// source returns the path of a result in the repository and the revision that was scanned. The scan root that the report
// maps to a revision comes first. Without one an absolute path may lie in the source root of the report or in the
// configured clone.
func (r sarifRun) source(place sarifPlace, clone filePath, fallback string) (path, revision string) {
	file := r.located(place).file()
	if path, revision, ok := r.mapped(file); ok {
		return path, revision
	}
	revision = fallback
	for i, entry := range r.Revisions {
		if i > 0 && entry.ID != revision { // several revisions, and nothing says which one
			revision = ""
			break
		}
		revision = entry.ID
	}
	// a declared source root also gives the original location of a report copied from another checkout
	if root := r.located(sarifPlace{Base: "%SRCROOT%"}).file(); root.absolute {
		if path := file.below(root); path != "" {
			return path, revision
		}
	}
	return file.below(clone), revision
}

// mapped looks for the deepest scan root above a file. The revision is empty when two revisions have the same root.
func (r sarifRun) mapped(file filePath) (path, revision string, ok bool) {
	if !file.absolute {
		return "", "", false
	}
	depth := -1
	for _, entry := range r.Revisions {
		root := r.located(entry.MappedTo).file()
		if !root.absolute {
			continue
		}
		below := file.below(root)
		switch {
		case below == "" || len(root.parts) < depth:
		case len(root.parts) > depth:
			path, revision, depth = below, entry.ID, len(root.parts)
		case entry.ID != revision:
			revision = ""
		}
	}
	return path, revision, depth >= 0
}

// clonePath returns the folder of the clone as a scanner sees it, without symbolic links.
func clonePath(folder string) filePath {
	if resolved, err := filepath.EvalSymlinks(folder); err == nil {
		folder = resolved
	}
	if absolute, err := filepath.Abs(folder); err == nil {
		folder = absolute
	}
	return pathOf(filepath.ToSlash(folder))
}

func deref(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}
