package docscan

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/Project-Checky/Checky/internal/textutil"
)

// Front matter and API descriptions are read by the rules of YAML 1.1, where "yes" is true, 010 is eight and a date is a
// date, and a value that breaks these rules spoils its file. The library decodes by other rules, so only its nodes are
// used here.

// yamlDocument is the content of a file or of a front matter, without a value that cannot be read.
type yamlDocument struct {
	root   *yaml.Node                // nil for an empty text
	merged map[*yaml.Node]yamlFields // mappings with what they merge, so an alias costs nothing the second time
}

// laterVersion is the directive of YAML 1.2, which the library refuses. The files that state it read the same.
var laterVersion = regexp.MustCompile(`(?m)^(%YAML[ \t]+1\.)2([ \t\r]*)$`)

// parseYAML reads a text that holds one YAML document.
func parseYAML(text []byte) (*yamlDocument, error) {
	if bytes.Contains(text, []byte("%YAML")) {
		text = laterVersion.ReplaceAll(text, []byte("${1}1${2}"))
	}
	decoder := yaml.NewDecoder(bytes.NewReader(text))
	doc := &yamlDocument{merged: make(map[*yaml.Node]yamlFields)}
	var document yaml.Node
	if err := decoder.Decode(&document); err != nil {
		if errors.Is(err, io.EOF) {
			return doc, nil
		}
		return nil, err
	}
	if err := decoder.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return nil, errors.Join(errors.New("more than one document"), err)
	}
	if len(document.Content) > 0 {
		doc.root = document.Content[0]
	}
	return doc, nil
}

func isMapping(node *yaml.Node) bool { return node != nil && node.Kind == yaml.MappingNode }

// target returns the node an alias stands for.
func target(node *yaml.Node) *yaml.Node {
	for node.Kind == yaml.AliasNode {
		node = node.Alias
	}
	return node
}

// scalarType is the type of a scalar in YAML 1.1.
type scalarType int

const (
	textScalar scalarType = iota
	nullScalar
	boolScalar
	intScalar
	floatScalar
	timeScalar
	mergeScalar // "<<", which has a meaning only as a key
	valueScalar // "="
)

// plainTypes are the texts without quotes that are no text, in the order in which they are tried.
var plainTypes = []struct {
	typ     scalarType
	pattern *regexp.Regexp
}{
	{boolScalar, regexp.MustCompile(`^(?:yes|Yes|YES|no|No|NO|true|True|TRUE|false|False|FALSE|on|On|ON|off|Off|OFF)$`)},
	{floatScalar, regexp.MustCompile(`^(?:[-+]?[0-9][0-9_]*\.[0-9_]*(?:[eE][-+][0-9]+)?|\.[0-9][0-9_]*(?:[eE][-+][0-9]+)?|` +
		`[-+]?[0-9][0-9_]*(?::[0-5]?[0-9])+\.[0-9_]*|[-+]?\.(?:inf|Inf|INF)|\.(?:nan|NaN|NAN))$`)},
	{intScalar, regexp.MustCompile(`^(?:[-+]?0b[01_]+|[-+]?0[0-7_]+|[-+]?(?:0|[1-9][0-9_]*)|[-+]?0x[0-9a-fA-F_]+|` +
		`[-+]?[1-9][0-9_]*(?::[0-5]?[0-9])+)$`)},
	{timeScalar, regexp.MustCompile(`^(?:[0-9]{4}-[0-9]{2}-[0-9]{2}|[0-9]{4}-[0-9]{1,2}-[0-9]{1,2}(?:[Tt]|[ \t]+)[0-9]{1,2}:` +
		`[0-9]{2}:[0-9]{2}(?:\.[0-9]*)?(?:[ \t]*(?:Z|[-+][0-9]{1,2}(?::[0-9]{2})?))?)$`)},
}

// taggedTypes are the types a scalar can state itself. The other known tags hold no value that is read here.
var taggedTypes = map[string]scalarType{
	"!!str": textScalar, "!!binary": textScalar, "!!null": nullScalar, "!!bool": boolScalar, "!!int": intScalar,
	"!!float": floatScalar, "!!timestamp": timeScalar,
}

func typeOf(scalar *yaml.Node) (scalarType, error) {
	if scalar.Style&yaml.TaggedStyle != 0 {
		typ, ok := taggedTypes[scalar.ShortTag()]
		if !ok {
			return 0, fmt.Errorf("line %d: unknown tag %s", scalar.Line, scalar.Tag)
		}
		return typ, nil
	}
	if scalar.Style&(yaml.SingleQuotedStyle|yaml.DoubleQuotedStyle|yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
		return textScalar, nil
	}
	switch scalar.Value {
	case "", "~", "null", "Null", "NULL":
		return nullScalar, nil
	case "<<":
		return mergeScalar, nil
	case "=":
		return valueScalar, nil
	}
	if !strings.ContainsRune("yYnNtTfFoO-+0123456789.", rune(scalar.Value[0])) { // most texts are plain words
		return textScalar, nil
	}
	for _, plain := range plainTypes {
		if plain.pattern.MatchString(scalar.Value) {
			return plain.typ, nil
		}
	}
	return textScalar, nil
}

// value is a scalar as a text shows it.
type value struct {
	text  string
	empty bool // null, false, zero or an empty text
}

var noValue = value{"None", true}

// scalarValue reads a scalar. The error is an *invalidValue for a text of the right form that names nothing, such as the
// day 2024-13-45.
func scalarValue(scalar *yaml.Node) (value, error) {
	typ, err := typeOf(scalar)
	if err != nil {
		return value{}, err
	}
	var v value
	switch typ {
	case nullScalar:
		return noValue, nil
	case textScalar:
		return value{scalar.Value, scalar.Value == ""}, nil
	case boolScalar:
		v, err = boolValue(scalar.Value)
	case intScalar:
		v, err = intValue(scalar.Value)
	case floatScalar:
		v, err = floatValue(scalar.Value)
	case timeScalar:
		v, err = timeValue(scalar.Value)
	case mergeScalar, valueScalar:
		return value{}, fmt.Errorf("line %d: %s stands for no value here", scalar.Line, scalar.Value)
	}
	if err != nil {
		return value{}, &invalidValue{scalar.Line, scalar.Value}
	}
	return v, nil
}

// invalidValue is a scalar that looks like a number or a time and is none.
type invalidValue struct {
	line int
	text string
}

func (e *invalidValue) Error() string { return fmt.Sprintf("line %d: %s is no value", e.line, e.text) }

var errNoValue = errors.New("no value")

func boolValue(text string) (value, error) {
	switch strings.ToLower(text) {
	case "yes", "true", "on":
		return value{"True", false}, nil
	case "no", "false", "off":
		return value{"False", true}, nil
	}
	return value{}, errNoValue
}

func intValue(text string) (value, error) {
	digits, negative := unsigned(text)
	base := 10
	switch {
	case strings.HasPrefix(digits, "0b"):
		digits, base = digits[2:], 2
	case strings.HasPrefix(digits, "0x"):
		digits, base = digits[2:], 16
	case len(digits) > 1 && digits[0] == '0':
		base = 8
	}
	sum := new(big.Int)
	for part := range strings.SplitSeq(digits, ":") { // "1:30" has the base 60
		n, ok := new(big.Int).SetString(part, base)
		if !ok {
			return value{}, errNoValue
		}
		sum.Add(sum.Mul(sum, big.NewInt(60)), n)
	}
	if negative {
		sum.Neg(sum)
	}
	return value{sum.String(), sum.Sign() == 0}, nil
}

func floatValue(text string) (value, error) {
	digits, negative := unsigned(strings.ToLower(text))
	sum := 0.0
	switch digits {
	case ".inf":
		sum = math.Inf(1)
	case ".nan":
		return value{"nan", false}, nil
	default:
		for part := range strings.SplitSeq(digits, ":") {
			n, err := strconv.ParseFloat(part, 64)
			if err != nil && !errors.Is(err, strconv.ErrRange) { // a number out of range is infinite
				return value{}, errNoValue
			}
			sum = sum*60 + n
		}
	}
	shown := textutil.Float(sum)
	if negative {
		shown = "-" + shown
	}
	return value{shown, sum == 0}, nil
}

// unsigned takes the sign and the underscores off a number.
func unsigned(text string) (digits string, negative bool) {
	return strings.CutPrefix(strings.TrimPrefix(strings.ReplaceAll(text, "_", ""), "+"), "-")
}

var timeParts = regexp.MustCompile(`^([0-9]{4})-([0-9]{1,2})-([0-9]{1,2})(?:(?:[Tt]|[ \t]+)([0-9]{1,2}):([0-9]{2}):([0-9]{2})` +
	`(?:\.([0-9]*))?(?:[ \t]*(?:(Z)|([-+])([0-9]{1,2})(?::([0-9]{2}))?))?)?$`)

// timeValue writes a day as "2026-06-28" and a time as "2026-06-28 21:21:06+02:00", without the offset when it states none.
func timeValue(text string) (value, error) {
	match := timeParts.FindStringSubmatch(text)
	if match == nil {
		return value{}, errNoValue
	}
	number := func(i int) int {
		n, _ := strconv.Atoi(match[i]) //nolint:errcheck // digits, or empty for 0
		return n
	}
	zone, layout := time.UTC, time.DateOnly
	if match[4] != "" {
		layout = time.DateTime
		if number(4) > 23 || number(5) > 59 || number(6) > 59 {
			return value{}, errNoValue
		}
	}
	microseconds, _ := strconv.Atoi((match[7] + "000000")[:6]) //nolint:errcheck // digits
	if microseconds > 0 {
		layout += ".000000"
	}
	if match[8] != "" || match[9] != "" {
		layout += "-07:00"
	}
	if match[9] != "" {
		offset := number(10)*3600 + number(11)*60
		if offset >= 24*3600 {
			return value{}, errNoValue
		}
		if match[9] == "-" {
			offset = -offset
		}
		zone = time.FixedZone("", offset)
	}
	t := time.Date(number(1), time.Month(number(2)), number(3), number(4), number(5), number(6), microseconds*1000, zone)
	if number(1) == 0 || int(t.Month()) != number(2) || t.Day() != number(3) {
		return value{}, errNoValue // a day the calendar does not have
	}
	return value{t.Format(layout), false}, nil
}

// valueOf is scalarValue for any node of a checked document. A list and a mapping show their own notation, without what
// stands in the lists and mappings inside: an alias can make them as large as it likes, or endless.
func valueOf(node *yaml.Node) value {
	if node == nil {
		return noValue
	}
	node = target(node)
	switch node.Kind {
	case yaml.SequenceNode:
		parts := make([]string, 0, len(node.Content))
		for _, item := range node.Content {
			parts = append(parts, itemText(item))
		}
		return value{"[" + strings.Join(parts, ", ") + "]", len(parts) == 0}
	case yaml.MappingNode:
		var parts []string
		for _, e := range writtenEntries(node) {
			parts = append(parts, itemText(e.key)+": "+itemText(e.value))
		}
		return value{"{" + strings.Join(parts, ", ") + "}", len(parts) == 0}
	}
	if typ, err := typeOf(node); err == nil && typ == valueScalar { // as a key it is a text
		return value{node.Value, false}
	}
	v, err := scalarValue(node)
	if err != nil {
		return noValue
	}
	return v
}

// itemText shows a node inside a list or a mapping.
func itemText(node *yaml.Node) string {
	node = target(node)
	switch node.Kind {
	case yaml.SequenceNode:
		return "[...]"
	case yaml.MappingNode:
		return "{...}"
	}
	if typ, err := typeOf(node); err == nil && typ == textScalar {
		return textutil.Quote(node.Value)
	}
	return valueOf(node).text
}

// entry is a key of a mapping with its value. Both are no alias.
type entry struct{ key, value *yaml.Node }

// writtenEntries returns the entries of a mapping as they stand in the text, none for any other node.
func writtenEntries(node *yaml.Node) []entry {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	entries := make([]entry, 0, len(node.Content)/2)
	for pair := range slices.Chunk(node.Content, 2) {
		entries = append(entries, entry{target(pair[0]), target(pair[1])})
	}
	return entries
}

// yamlFields are the values of a mapping by the text of their key.
type yamlFields map[yamlKey]*yaml.Node

// yamlKey tells the key 404 from the key "404".
type yamlKey struct {
	text   string
	isText bool
}

// text returns the value of a key that is a text, nil for none.
func (f yamlFields) text(name string) *yaml.Node { return f[yamlKey{name, true}] }

// fields returns the values of a mapping with those that a "<<" merges into it, none for any other node. What the mapping
// states itself wins over what it merges, and else the later of two values.
func (d *yamlDocument) fields(node *yaml.Node) yamlFields {
	if fields, known := d.merged[node]; known {
		return fields
	}
	fields := make(yamlFields)
	d.merged[node] = nil // a mapping that merges itself adds nothing
	entries := writtenEntries(node)
	for _, e := range entries {
		if !isMerge(e.key) {
			continue
		}
		sources := []*yaml.Node{e.value}
		if e.value.Kind == yaml.SequenceNode {
			sources = e.value.Content
		}
		for _, source := range sources {
			maps.Copy(fields, d.fields(target(source)))
		}
	}
	for _, e := range entries {
		if !isMerge(e.key) {
			fields[keyOf(e.key)] = e.value
		}
	}
	d.merged[node] = fields
	return fields
}

func keyOf(key *yaml.Node) yamlKey {
	typ, err := typeOf(key)
	return yamlKey{valueOf(key).text, err == nil && (typ == textScalar || typ == valueScalar)}
}

func isMerge(key *yaml.Node) bool {
	if key.Kind != yaml.ScalarNode {
		return false
	}
	typ, err := typeOf(key)
	return err == nil && typ == mergeScalar
}

// check looks at every value. A document with one that cannot be read is not used at all.
func (d *yamlDocument) check() error {
	return yamlCheck{anchors: make(map[string]bool)}.node(d.root)
}

type yamlCheck struct{ anchors map[string]bool }

func (c yamlCheck) node(node *yaml.Node) error {
	if node == nil || node.Kind == yaml.AliasNode { // what it stands for is checked in its own place
		return nil
	}
	if node.Anchor != "" {
		if c.anchors[node.Anchor] {
			return fmt.Errorf("line %d: the anchor %s stands there twice", node.Line, node.Anchor)
		}
		c.anchors[node.Anchor] = true
	}
	switch node.Kind {
	case yaml.ScalarNode:
		_, err := scalarValue(node)
		return err
	case yaml.MappingNode:
		return c.mapping(node)
	default:
		if err := checkTag(node, "!!seq", "!!omap", "!!pairs"); err != nil {
			return err
		}
		for _, item := range node.Content {
			if err := c.node(item); err != nil {
				return err
			}
		}
		return nil
	}
}

func (c yamlCheck) mapping(node *yaml.Node) error {
	if err := checkTag(node, "!!map", "!!set"); err != nil {
		return err
	}
	for pair := range slices.Chunk(node.Content, 2) {
		key, content := target(pair[0]), target(pair[1])
		if key.Kind != yaml.ScalarNode {
			return fmt.Errorf("line %d: a list or a mapping as a key", key.Line)
		}
		typ, err := typeOf(key)
		if err != nil {
			return err
		}
		switch typ {
		case valueScalar: // a text as a key
		case mergeScalar:
			items := []*yaml.Node{content}
			if content.Kind == yaml.SequenceNode {
				items = content.Content
			}
			if slices.ContainsFunc(items, func(n *yaml.Node) bool { return target(n).Kind != yaml.MappingNode }) {
				return fmt.Errorf("line %d: only mappings can be merged", key.Line)
			}
		default:
			if err := c.node(pair[0]); err != nil {
				return err
			}
		}
		if err := c.node(pair[1]); err != nil {
			return err
		}
	}
	return nil
}

func checkTag(node *yaml.Node, known ...string) error {
	if node.Style&yaml.TaggedStyle != 0 && !slices.Contains(known, node.ShortTag()) {
		return fmt.Errorf("line %d: unknown tag %s", node.Line, node.Tag)
	}
	return nil
}
