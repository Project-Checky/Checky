// Package jsonschema states the form of a model answer and checks an answer against it.
//
// It covers the keywords the answers of the models use. Properties keep their order: the model writes the fields of
// its answer in the order of the schema, so the order is part of a request.
package jsonschema

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
)

// Schema is a JSON schema. The order of the fields is the order they are sent in. The zero value of a field means
// that the keyword is not stated.
type Schema struct {
	Defs        Properties `json:"$defs,omitzero"`
	Ref         string     `json:"$ref,omitzero"` // "#/$defs/<name>"
	Type        Types      `json:"type,omitzero"`
	Enum        []any      `json:"enum,omitzero"` // strings, numbers, booleans or nil. An empty list allows nothing
	Const       any        `json:"const,omitzero"`
	AnyOf       []*Schema  `json:"anyOf,omitzero"`
	OneOf       []*Schema  `json:"oneOf,omitzero"` // checked like AnyOf
	AllOf       []*Schema  `json:"allOf,omitzero"`
	Description string     `json:"description,omitzero"`
	Title       string     `json:"title,omitzero"`

	Properties           Properties  `json:"properties,omitzero"`
	AdditionalProperties *Additional `json:"additionalProperties,omitzero"`
	Required             []string    `json:"required,omitzero"`

	Format           string   `json:"format,omitzero"`  // sent, not checked
	Pattern          string   `json:"pattern,omitzero"` // sent, not checked
	MinLength        *int     `json:"minLength,omitzero"`
	MaxLength        *int     `json:"maxLength,omitzero"`
	Minimum          *float64 `json:"minimum,omitzero"`
	Maximum          *float64 `json:"maximum,omitzero"`
	ExclusiveMinimum *float64 `json:"exclusiveMinimum,omitzero"` // sent, not checked

	Items    *Schema `json:"items,omitzero"`
	MinItems *int    `json:"minItems,omitzero"`
	MaxItems *int    `json:"maxItems,omitzero"`
}

// Object returns the schema of an object that has all the given properties and no others. Change Required when a
// property may be missing.
func Object(properties ...Property) *Schema {
	required := make([]string, len(properties))
	for i, property := range properties {
		required[i] = property.Name
	}
	return &Schema{Type: Types{"object"}, AdditionalProperties: &Additional{}, Required: required, Properties: properties}
}

// Prop returns a property for Object.
func Prop(name string, schema *Schema) Property {
	return Property{Name: name, Schema: schema}
}

// Array returns the schema of a list. Set MinItems and MaxItems where they matter.
func Array(items *Schema) *Schema {
	return &Schema{Type: Types{"array"}, Items: items}
}

// Scalar returns the schema of a value of one type, for example "string" or "integer".
func Scalar(name string) *Schema {
	return &Schema{Type: Types{name}}
}

// Enum returns the schema of a text that is one of values.
func Enum(values ...string) *Schema {
	allowed := make([]any, len(values))
	for i, value := range values {
		allowed[i] = value
	}
	return &Schema{Type: Types{"string"}, Enum: allowed}
}

// Nullable returns the schema of a value that fits schema or is null.
func Nullable(schema *Schema) *Schema {
	return &Schema{AnyOf: []*Schema{schema, Scalar("null")}}
}

// Types are the type names a value may have. One name is written as a text, several as a list.
type Types []string

// MarshalJSONTo implements json.MarshalerTo.
func (t Types) MarshalJSONTo(enc *jsontext.Encoder) error {
	if len(t) == 1 {
		return enc.WriteToken(jsontext.String(t[0]))
	}
	return json.MarshalEncode(enc, []string(t))
}

// UnmarshalJSONFrom implements json.UnmarshalerFrom.
func (t *Types) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if dec.PeekKind() == jsontext.KindBeginArray {
		return json.UnmarshalDecode(dec, (*[]string)(t))
	}
	*t = make(Types, 1)
	return json.UnmarshalDecode(dec, &(*t)[0])
}

// Additional says what an object may hold besides its properties: values of a schema, anything (Any), or nothing
// (the zero value).
type Additional struct {
	Any    bool
	Schema *Schema
}

// MarshalJSONTo implements json.MarshalerTo.
func (a Additional) MarshalJSONTo(enc *jsontext.Encoder) error {
	if a.Schema != nil {
		return json.MarshalEncode(enc, a.Schema)
	}
	return enc.WriteToken(jsontext.Bool(a.Any))
}

// UnmarshalJSONFrom implements json.UnmarshalerFrom.
func (a *Additional) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if dec.PeekKind() == jsontext.KindBeginObject {
		return json.UnmarshalDecode(dec, &a.Schema)
	}
	return json.UnmarshalDecode(dec, &a.Any)
}

// Property is a named schema.
type Property struct {
	Name   string
	Schema *Schema
}

// Properties are named schemas in their order.
type Properties []Property

// Get returns the schema of a name.
func (p Properties) Get(name string) (*Schema, bool) {
	at := slices.IndexFunc(p, func(property Property) bool { return property.Name == name })
	if at < 0 {
		return nil, false
	}
	return p[at].Schema, true
}

// MarshalJSONTo implements json.MarshalerTo.
func (p Properties) MarshalJSONTo(enc *jsontext.Encoder) error {
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	for _, property := range p {
		if err := enc.WriteToken(jsontext.String(property.Name)); err != nil {
			return err
		}
		if err := json.MarshalEncode(enc, property.Schema); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

// UnmarshalJSONFrom implements json.UnmarshalerFrom.
func (p *Properties) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	*p = Properties{}
	if _, err := dec.ReadToken(); err != nil {
		return err
	}
	for dec.PeekKind() != jsontext.KindEndObject {
		var property Property
		if err := json.UnmarshalDecode(dec, &property.Name); err != nil {
			return err
		}
		if err := json.UnmarshalDecode(dec, &property.Schema); err != nil {
			return err
		}
		*p = append(*p, property)
	}
	_, err := dec.ReadToken()
	return err
}
