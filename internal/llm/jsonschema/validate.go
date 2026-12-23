package jsonschema

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Project-Checky/Checky/internal/llm/internal/loose"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// Validate returns the first problem of the JSON value data as a short sentence, or nil when it fits. The sentence
// goes back to the model when it is asked again.
func (s *Schema) Validate(data jsontext.Value) error {
	var value any
	if err := loose.Unmarshal(data, &value); err != nil {
		return errors.New("the answer is not JSON")
	}
	return checker{defs: s.Defs}.check(value, s, "$")
}

type checker struct {
	defs Properties // of the root
}

func (c checker) check(value any, s *Schema, path string) error {
	if s.Ref != "" {
		target, ok := c.defs.Get(strings.TrimPrefix(s.Ref, "#/$defs/"))
		if !ok {
			return fmt.Errorf("the schema of %s names %s, which does not exist", path, s.Ref)
		}
		return c.check(value, target, path)
	}
	if s.Const != nil && !equal(value, s.Const) {
		return fmt.Errorf("%s must be %s", path, literal(s.Const))
	}
	if s.Enum != nil && !slices.ContainsFunc(s.Enum, func(allowed any) bool { return equal(value, allowed) }) {
		return fmt.Errorf("%s must be one of %s", path, literal(s.Enum))
	}
	if s.Type != nil && !slices.ContainsFunc(s.Type, func(name string) bool { return isType(value, name) }) {
		return fmt.Errorf("%s must be of type %s", path, strings.Join(s.Type, " or "))
	}
	for _, options := range [][]*Schema{s.AnyOf, s.OneOf} {
		fits := func(option *Schema) bool { return c.check(value, option, path) == nil }
		if options != nil && !slices.ContainsFunc(options, fits) {
			return fmt.Errorf("%s matches none of the allowed forms", path)
		}
	}
	for _, part := range s.AllOf {
		if err := c.check(value, part, path); err != nil {
			return err
		}
	}
	switch value := value.(type) {
	case map[string]any:
		return c.checkObject(value, s, path)
	case []any:
		return c.checkArray(value, s, path)
	case string:
		return checkText(value, s, path)
	case float64:
		return checkNumber(value, s, path)
	default:
		return nil
	}
}

func (c checker) checkObject(value map[string]any, s *Schema, path string) error {
	for _, name := range s.Required {
		if _, ok := value[name]; !ok {
			return fmt.Errorf("%s.%s is missing", path, name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(value)) {
		inner := path + "." + name
		schema, ok := s.Properties.Get(name)
		if !ok {
			extra := s.AdditionalProperties
			if extra == nil || extra.Any {
				continue
			}
			if extra.Schema == nil {
				return fmt.Errorf("%s is not allowed", inner)
			}
			schema = extra.Schema
		}
		if err := c.check(value[name], schema, inner); err != nil {
			return err
		}
	}
	return nil
}

func (c checker) checkArray(value []any, s *Schema, path string) error {
	if s.MinItems != nil && len(value) < *s.MinItems {
		return fmt.Errorf("%s has fewer than %d items", path, *s.MinItems)
	}
	if s.MaxItems != nil && len(value) > *s.MaxItems {
		return fmt.Errorf("%s has more than %d items", path, *s.MaxItems)
	}
	if s.Items == nil {
		return nil
	}
	for i, item := range value {
		if err := c.check(item, s.Items, fmt.Sprintf("%s[%d]", path, i)); err != nil {
			return err
		}
	}
	return nil
}

func checkText(value string, s *Schema, path string) error {
	length := utf8.RuneCountInString(value)
	if s.MinLength != nil && length < *s.MinLength {
		return fmt.Errorf("%s is shorter than %d characters", path, *s.MinLength)
	}
	if s.MaxLength != nil && length > *s.MaxLength {
		return fmt.Errorf("%s is longer than %d characters", path, *s.MaxLength)
	}
	return nil
}

func checkNumber(value float64, s *Schema, path string) error {
	if s.Minimum != nil && value < *s.Minimum {
		return fmt.Errorf("%s is below %s", path, textutil.Number(*s.Minimum))
	}
	if s.Maximum != nil && value > *s.Maximum {
		return fmt.Errorf("%s is above %s", path, textutil.Number(*s.Maximum))
	}
	return nil
}

func isType(value any, name string) bool {
	switch value := value.(type) {
	case nil:
		return name == "null"
	case bool:
		return name == "boolean"
	case string:
		return name == "string"
	case float64:
		return name == "number" || (name == "integer" && value == math.Trunc(value))
	case []any:
		return name == "array"
	case map[string]any:
		return name == "object"
	default:
		return false
	}
}

// equal compares a decoded value with one of the schema, where Go code may have stated a number as an int.
func equal(value, stated any) bool {
	if number, ok := stated.(int); ok {
		stated = float64(number)
	}
	return reflect.DeepEqual(value, stated)
}

// literal writes a value of the schema for a message.
func literal(value any) string {
	switch value := value.(type) {
	case nil:
		return "None"
	case bool:
		if value {
			return "True"
		}
		return "False"
	case string:
		return textutil.Quote(value)
	case float64:
		return textutil.Number(value)
	case []any:
		items := make([]string, len(value))
		for i, item := range value {
			items[i] = literal(item)
		}
		return "[" + strings.Join(items, ", ") + "]"
	default:
		return fmt.Sprint(value)
	}
}
