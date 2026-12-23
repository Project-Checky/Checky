package jsonschema

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/Project-Checky/Checky/internal/textutil"
)

// claudeFormats are the formats of a text the Claude API can enforce.
var claudeFormats = []string{"date-time", "time", "date", "duration", "email", "hostname", "uri", "ipv4", "ipv6", "uuid"}

// ForClaude returns the schema in the form the Claude API accepts as output format. The API enforces only a part of
// JSON Schema and refuses the rest, so what it cannot enforce moves into the description, where the model may
// follow it. Every object is closed. The answer is still checked against the original with Validate.
//
// The official Go SDK transforms only the schemas of its beta endpoint, and loses the order of the properties.
func (s *Schema) ForClaude() (*Schema, error) {
	defs, err := s.Defs.forClaude()
	if err != nil {
		return nil, err
	}
	if s.Ref != "" {
		return &Schema{Defs: defs, Ref: s.Ref}, nil
	}
	out := &Schema{Defs: defs, Const: s.Const, Description: s.Description, Title: s.Title}
	if len(s.Enum) > 0 {
		out.Enum = s.Enum
	}
	kind := ""
	if out.Enum == nil && out.Const == nil { // a list of values says the type already
		if len(s.Type) > 1 {
			return nil, fmt.Errorf("the Claude API takes one type per schema, not %s: use anyOf", strings.Join(s.Type, ", "))
		}
		if len(s.Type) == 1 {
			kind = s.Type[0]
		}
	}
	if err := s.addForms(out, kind); err != nil {
		return nil, err
	}
	switch kind {
	case "object":
		if out.Properties, err = s.Properties.forClaude(); err != nil {
			return nil, err
		}
		if out.Properties == nil {
			out.Properties = Properties{}
		}
		out.AdditionalProperties, out.Required = &Additional{}, s.Required
	case "array":
		if s.Items != nil {
			if out.Items, err = s.Items.ForClaude(); err != nil {
				return nil, err
			}
		}
	}
	s.describeRest(out, kind)
	return out, nil
}

// addForms sets the type or the alternatives of out.
func (s *Schema) addForms(out *Schema, kind string) (err error) {
	switch {
	case s.AnyOf != nil:
		out.AnyOf, err = allForClaude(s.AnyOf)
	case s.OneOf != nil:
		out.AnyOf, err = allForClaude(s.OneOf)
	case s.AllOf != nil:
		out.AllOf, err = allForClaude(s.AllOf)
	case kind != "":
		out.Type = Types{kind}
	case out.Enum == nil && out.Const == nil:
		err = errors.New("a schema for the Claude API needs a type, anyOf, oneOf, allOf, const or a list of values")
	}
	return err
}

// describeRest writes the keywords the API does not enforce behind the description.
func (s *Schema) describeRest(out *Schema, kind string) {
	var rest []string
	add := func(name, value string) { rest = append(rest, name+": "+value) }
	count := func(name string, value *int) {
		if value != nil {
			add(name, strconv.Itoa(*value))
		}
	}
	number := func(name string, value *float64) {
		if value != nil {
			add(name, textutil.Number(*value))
		}
	}
	if s.Enum != nil && len(s.Enum) == 0 {
		add("enum", "[]")
	}
	if s.Pattern != "" {
		add("pattern", s.Pattern)
	}
	count("minLength", s.MinLength)
	count("maxLength", s.MaxLength)
	number("minimum", s.Minimum)
	number("maximum", s.Maximum)
	number("exclusiveMinimum", s.ExclusiveMinimum)
	count("maxItems", s.MaxItems)
	if kind == "string" && slices.Contains(claudeFormats, s.Format) {
		out.Format = s.Format
	} else if s.Format != "" {
		add("format", s.Format)
	}
	if kind == "array" && s.MinItems != nil && (*s.MinItems == 0 || *s.MinItems == 1) {
		out.MinItems = s.MinItems
	} else {
		count("minItems", s.MinItems)
	}
	if rest == nil {
		return
	}
	if out.Description != "" {
		out.Description += "\n\n"
	}
	out.Description += "{" + strings.Join(rest, ", ") + "}"
}

func (p Properties) forClaude() (Properties, error) {
	if p == nil {
		return nil, nil
	}
	out := make(Properties, len(p))
	for i, property := range p {
		schema, err := property.Schema.ForClaude()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", property.Name, err)
		}
		out[i] = Property{Name: property.Name, Schema: schema}
	}
	return out, nil
}

func allForClaude(schemas []*Schema) ([]*Schema, error) {
	out := make([]*Schema, len(schemas))
	for i, schema := range schemas {
		var err error
		if out[i], err = schema.ForClaude(); err != nil {
			return nil, err
		}
	}
	return out, nil
}
