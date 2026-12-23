package kind

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/Project-Checky/Checky/internal/canon"
)

// model is the schema of a payload struct, read once from its type.
type model struct {
	typ      reflect.Type
	declared []Field
	shapes   []shape                   // of the declared fields, in the same order
	defaults map[string]jsontext.Value // key -> default of a field that is not required
}

// shape is what a value of a field looks like.
type shape struct {
	kind     shapeKind
	nullable bool
	elem     *shape // of a list or a map
	model    *model // of a struct the schema describes. nil: its inside is not checked
}

type shapeKind int

const (
	shapeAny shapeKind = iota
	shapeString
	shapeInteger
	shapeNumber
	shapeBool
	shapeList
	shapeMap // an object with keys of its own
	shapeStruct
)

func modelOf[T any]() *model {
	return newModel(reflect.TypeFor[T]())
}

func newModel(typ reflect.Type) *model {
	m := &model{typ: typ, defaults: make(map[string]jsontext.Value)}
	stated := zeroFields(typ)
	for field := range typ.Fields() {
		key, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		options := strings.Split(field.Tag.Get("kind"), ",")
		if key == "" || slices.Contains(options, "extra") {
			continue
		}
		free := slices.Contains(options, "free")
		declared := Field{Name: key, Key: key, Required: slices.Contains(options, "required")}
		for _, option := range options {
			if name, found := strings.CutPrefix(option, "name="); found {
				declared.Name = name
			}
		}
		if enum := field.Tag.Get("enum"); enum != "" {
			declared.Enum = strings.Split(enum, "|")
		}
		fieldShape := shapeOf(field.Type, free)
		declared.Nullable = fieldShape.nullable
		m.declared = append(m.declared, declared)
		m.shapes = append(m.shapes, fieldShape)
		if !declared.Required {
			m.defaults[key] = stated[key]
			if free && fieldShape.kind == shapeStruct && !fieldShape.nullable {
				m.defaults[key] = jsontext.Value("{}") // the struct names its fields also when none is known
			}
		}
	}
	return m
}

// zeroFields returns the fields of a payload that nobody filled, with the defaults of the type.
func zeroFields(typ reflect.Type) map[string]jsontext.Value {
	payload := reflect.New(typ).Interface()
	if d, ok := payload.(defaulter); ok {
		d.setDefaults()
	}
	fields := make(map[string]jsontext.Value)
	text, err := json.Marshal(payload)
	if err == nil {
		err = json.Unmarshal(text, &fields)
	}
	if err != nil {
		panic(fmt.Sprintf("kind: the type %s has no JSON form: %v", typ, err)) // a mistake in a struct tag, found by every test
	}
	return fields
}

var (
	objectType = reflect.TypeFor[Object]()
	valueType  = reflect.TypeFor[jsontext.Value]()
)

// shapeOf reads the shape of a Go type. With free, the inside of a struct is not checked.
func shapeOf(typ reflect.Type, free bool) shape {
	switch typ {
	case objectType:
		return shape{kind: shapeStruct}
	case valueType:
		return shape{kind: shapeAny}
	}
	switch typ.Kind() {
	case reflect.Pointer:
		inner := shapeOf(typ.Elem(), free)
		inner.nullable = true
		return inner
	case reflect.String:
		return shape{kind: shapeString}
	case reflect.Bool:
		return shape{kind: shapeBool}
	case reflect.Int, reflect.Int64:
		return shape{kind: shapeInteger}
	case reflect.Float64:
		return shape{kind: shapeNumber}
	case reflect.Slice:
		elem := shapeOf(typ.Elem(), free)
		return shape{kind: shapeList, elem: &elem}
	case reflect.Map:
		elem := shapeOf(typ.Elem(), free)
		return shape{kind: shapeMap, elem: &elem}
	case reflect.Struct:
		if free {
			return shape{kind: shapeStruct}
		}
		return shape{kind: shapeStruct, model: newModel(typ)}
	}
	return shape{kind: shapeAny}
}

// complete checks canonical JSON against the model and fills the defaults of missing fields. Fields the model does
// not declare stay as they are.
func (m *model) complete(raw jsontext.Value, path string) (jsontext.Value, error) {
	if raw.Kind() != jsontext.KindBeginObject {
		return nil, &PayloadError{Path: path, Reason: shape{kind: shapeStruct}.expected()}
	}
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, payloadError(err)
	}
	for i, field := range m.declared {
		here := join(path, field.Key)
		value, stated := fields[field.Key]
		switch {
		case !stated && field.Required:
			return nil, &PayloadError{Path: here, Reason: "Field required"}
		case !stated:
			fields[field.Key] = m.defaults[field.Key]
		default:
			full, err := m.shapes[i].complete(value, here)
			if err != nil {
				return nil, err
			}
			fields[field.Key] = full
		}
	}
	return canon.Marshal(fields)
}

func (s shape) complete(raw jsontext.Value, path string) (jsontext.Value, error) {
	if s.kind == shapeAny || s.nullable && raw.Kind() == jsontext.KindNull {
		return raw, nil
	}
	if !s.accepts(raw) {
		return nil, &PayloadError{Path: path, Reason: s.expected()}
	}
	switch {
	case s.model != nil:
		return s.model.complete(raw, path)
	case s.kind == shapeList:
		var items []jsontext.Value
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, payloadError(err)
		}
		for i := range items {
			full, err := s.elem.complete(items[i], join(path, strconv.Itoa(i)))
			if err != nil {
				return nil, err
			}
			items[i] = full
		}
		return canon.Marshal(items)
	case s.kind == shapeMap:
		var items map[string]jsontext.Value
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, payloadError(err)
		}
		for _, key := range slices.Sorted(maps.Keys(items)) {
			full, err := s.elem.complete(items[key], join(path, key))
			if err != nil {
				return nil, err
			}
			items[key] = full
		}
		return canon.Marshal(items)
	}
	return raw, nil
}

func (s shape) accepts(raw jsontext.Value) bool {
	switch kind := raw.Kind(); s.kind {
	case shapeString:
		return kind == jsontext.KindString
	case shapeInteger:
		return kind == jsontext.KindNumber && !strings.ContainsAny(string(raw), ".e") // canonical JSON writes 3.0 as 3
	case shapeNumber:
		return kind == jsontext.KindNumber
	case shapeBool:
		return kind == jsontext.KindTrue || kind == jsontext.KindFalse
	case shapeList:
		return kind == jsontext.KindBeginArray
	case shapeMap, shapeStruct:
		return kind == jsontext.KindBeginObject
	default:
		return true
	}
}

// expected is the sentence a refused note states in the run record. The export shows it.
func (s shape) expected() string {
	switch s.kind {
	case shapeString:
		return "Input should be a valid string"
	case shapeInteger:
		return "Input should be a valid integer"
	case shapeNumber:
		return "Input should be a valid number"
	case shapeBool:
		return "Input should be a valid boolean"
	case shapeList:
		return "Input should be a valid list"
	case shapeMap, shapeStruct:
		return "Input should be a valid dictionary"
	default:
		return "Input is not valid"
	}
}

func join(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}
