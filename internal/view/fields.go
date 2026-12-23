package view

import (
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/kind"
)

// shape is what a prepare makes of the rows of a block. The zero value leaves them as they are.
type shape struct {
	made    map[string]bool // new fields
	grouped map[string]bool // after a group the rows have only these. nil: there is no group
}

func (s shape) groupedNames() string {
	return strings.Join(slices.Sorted(maps.Keys(s.grouped)), ", ")
}

// source checks a field of the rows before the steps of prepare: of an entry of the list, or of the note.
func (c *checker) source(field any, b blockCheck, path string) {
	if b.rows != "" {
		c.rowField(field, b.kind, b.rows, path)
		return
	}
	c.field(field, b.kind, path)
	c.single(field, b.kind, path)
}

// prepare checks the steps of a prepare and returns what they make of the rows.
func (c *checker) prepare(value any, b blockCheck) shape {
	made := shape{made: make(map[string]bool)}
	path := b.path + ".prepare"
	steps, ok := value.(*Object)
	if !ok {
		c.problem(path, "prepare is an object with filter, derive, group, sort and limit")
		return made
	}
	for _, name := range unknownNames(steps, "filter", "derive", "group", "sort", "limit") {
		c.problem(path, "prepare has no step %s", name)
	}
	if filter, stated := steps.Lookup("filter"); stated {
		c.filter(filter, b, path+".filter")
	}
	if derive, stated := steps.Lookup("derive"); stated {
		list, isList := derive.([]any)
		if !isList {
			list = []any{nil}
		}
		for i, step := range list {
			c.derive(step, b, made.made, fmt.Sprintf("%s.derive[%d]", path, i))
		}
	}
	if group := steps.Value("group"); group != nil {
		made.grouped = c.group(group, b, made.made, path+".group")
	}
	if sort := steps.Value("sort"); sort != nil {
		c.sort(sort, b, made, path+".sort")
	}
	c.limit(steps, path)
	return made
}

func (c *checker) filter(value any, b blockCheck, path string) {
	filter, ok := value.(*Object)
	if !ok {
		c.problem(path, "must be an object {field: value}")
		return
	}
	for field, wanted := range filter.All() {
		c.source(field, b, path)
		if comparison, ok := wanted.(*Object); ok && (comparison.Len() == 0 || len(unknownNames(comparison, filterOps...)) > 0) {
			c.problem(path, "a comparison of %s uses one of: %s", field, strings.Join(filterOps, ", "))
		}
	}
}

func (c *checker) derive(value any, b blockCheck, made map[string]bool, path string) {
	step, ok := value.(*Object)
	if !ok {
		step = &Object{}
	}
	name, _ := step.Value("name").(string)
	op, _ := step.Value("op").(string)
	fields, _ := step.Value("of").([]any)
	if name == "" || !slices.Contains(deriveOps, op) || len(fields) != 2 {
		c.problem(path, "a derived field is {name, op, of: [field, field]} with op one of: %s", strings.Join(deriveOps, ", "))
		return
	}
	for _, field := range fields {
		if text, ok := field.(string); !ok || !made[text] {
			c.source(field, b, path)
		}
	}
	made[name] = true
}

// group returns the fields of the rows after a group, nil when it is refused.
func (c *checker) group(value any, b blockCheck, made map[string]bool, path string) map[string]bool {
	group, ok := value.(*Object)
	if !ok {
		group = &Object{}
	}
	by, hasBy := group.Value("by").(string)
	aggregates, isList := group.Value("agg").([]any)
	if _, stated := group.Lookup("agg"); !hasBy || stated && !isList {
		c.problem(path, "a group is {by: field, agg: [{name, op, field?}]}")
		return nil
	}
	if !made[by] {
		c.source(by, b, path+".by")
	}
	grouped := map[string]bool{by: true}
	for i, value := range aggregates {
		here := fmt.Sprintf("%s.agg[%d]", path, i)
		aggregate, ok := value.(*Object)
		if !ok {
			aggregate = &Object{}
		}
		name, _ := aggregate.Value("name").(string)
		op, _ := aggregate.Value("op").(string)
		field, hasField := aggregate.Value("field").(string)
		if name == "" || !slices.Contains(groupOps, op) || op != "count" && !hasField {
			c.problem(here, "an aggregate is {name, op, field} with op one of: %s", strings.Join(groupOps, ", "))
			continue
		}
		if op != "count" && !made[field] {
			c.source(field, b, here)
		}
		grouped[name] = true
	}
	return grouped
}

func (c *checker) sort(value any, b blockCheck, rows shape, path string) {
	sort, ok := value.(*Object)
	if !ok {
		sort = &Object{}
	}
	by, hasBy := sort.Value("by").(string)
	direction, stated := sort.Lookup("dir")
	if !hasBy || stated && direction != any("asc") && direction != any("desc") {
		c.problem(path, `a sort is {by: field, dir?: "asc" | "desc"}`)
		return
	}
	if rows.grouped != nil {
		if !rows.grouped[by] {
			c.problem(path, "after the group the rows have only: %s", rows.groupedNames())
		}
	} else if !rows.made[by] {
		c.source(by, b, path)
	}
}

func (c *checker) show(value, columns any, path string) {
	styles, ok := value.(*Object)
	if !ok {
		c.problem(path, "show is an object {field: one of %s}", strings.Join(showStyles, ", "))
		return
	}
	names, hasColumns := columns.([]any)
	for field, value := range styles.All() {
		if style, _ := value.(string); !slices.Contains(showStyles, style) {
			c.problem(path, "%s is shown as one of: %s", field, strings.Join(showStyles, ", "))
		} else if hasColumns && !slices.ContainsFunc(names, func(name any) bool { return name == any(field) }) {
			c.problem(path, "%s is not one of the columns", field)
		}
	}
}

// field checks that a kind has a field.
func (c *checker) field(value any, kindName, path string) {
	field, _ := value.(string)
	if field == "" {
		c.problem(path, "a field is a text")
		return
	}
	spec, found := kind.Lookup(kindName)
	if !found || slices.Contains(baseFields, field) { // without a kind the query was refused already
		return
	}
	if _, declared := spec.Field(strings.TrimPrefix(field, payloadPrefix)); declared {
		return
	}
	// payloads may hold more than the schema declares, so an unknown field counts when a current note has it
	for _, n := range c.ofKind(kindName) {
		if _, has := payloadValue(n.Payload, field); has {
			return
		}
	}
	c.problem(path, "%s is not a field of %s", field, kindName)
}

// single checks that a column, an axis or a colour shows one value per note: a list of entries or an object needs rows.
func (c *checker) single(value any, kindName, path string) {
	field, ok := value.(string)
	if !ok || slices.Contains(baseFields, field) {
		return
	}
	for _, n := range c.sample(kindName) {
		if value, found := payloadValue(n.Payload, field); !found || !isNested(value) {
			continue
		}
		entries := entriesOf(n.Payload, field)
		names := fieldNames(entries[:min(20, len(entries))])
		c.problem(path, "%s of %s holds %d entries, not one value. Show them with \"rows\": \"%s\" and name fields of an entry: %s",
			field, kindName, len(entries), field, strings.Join(names[:min(14, len(names))], ", "))
		return
	}
}

// rows checks that the prop rows names a list or an object that a current note of the kind holds.
func (c *checker) rows(value any, kindName, path string) {
	field, _ := value.(string)
	if field == "" {
		c.problem(path, "rows is the name of a payload field that holds a list")
		return
	}
	if kindName == "" {
		return
	}
	for _, n := range c.sample(kindName) {
		if len(entriesOf(n.Payload, field)) > 0 {
			return
		}
	}
	c.problem(path, "%s is not a list or an object in a current %s note", field, kindName)
}

// rowField checks a field of a block with rows: a field of an entry that holds one value.
func (c *checker) rowField(value any, kindName, rows, path string) {
	field, _ := value.(string)
	if field == "" {
		c.problem(path, "a field is a text")
		return
	}
	var entries []entry
	for _, n := range c.sample(kindName) {
		of := entriesOf(n.Payload, rows)
		entries = append(entries, of[:min(60, len(of))]...)
	}
	if len(entries) == 0 {
		return // the prop rows was refused already
	}
	found := false
	for _, e := range entries {
		value, has := e.field(field)
		found = found || has
		if has && isNested(value) {
			c.nestedField(field, rows, value, path)
			return
		}
	}
	if !found {
		names := fieldNames(entries[:min(20, len(entries))])
		c.problem(path, "%s is not a field of an entry of %s; an entry has: %s", field, rows, strings.Join(names, ", "))
	}
}

func (c *checker) nestedField(field, rows string, value jsontext.Value, path string) {
	if !isObject(value) {
		c.problem(path, "%s of an entry of %s is a list again; use \"rows\": \"%s\" only for single values", field, rows, rows)
		return
	}
	names := fieldNames([]entry{{value: value}})
	example := "name"
	if len(names) > 0 {
		example = names[0]
	}
	c.problem(path, "%s of an entry of %s is not one value; name one with a dot, for example %s.%s (it has: %s)",
		field, rows, field, example, strings.Join(names[:min(12, len(names))], ", "))
}

// canonicalText writes a text the way the payloads on the board hold it.
func canonicalText(text string) jsontext.Value {
	value, err := canon.Marshal(text)
	if err != nil {
		return quoted(text)
	}
	return value
}
