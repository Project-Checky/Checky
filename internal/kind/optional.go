package kind

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
)

// Optional is a payload field that is absent, null or a value, for the few fields where a reader tells an absent
// field from null. Its zero value is absent. The JSON tag of the field needs the option omitzero.
type Optional[T any] struct {
	value  T
	stated bool // the payload has the field
	valid  bool // and it is not null
}

// Some returns a stated value.
func Some[T any](value T) Optional[T] {
	return Optional[T]{value: value, stated: true, valid: true}
}

// Null returns a field that is stated and null.
func Null[T any]() Optional[T] {
	return Optional[T]{stated: true}
}

// SomeOrNull returns the value p points to, and null for a nil pointer.
func SomeOrNull[T any](p *T) Optional[T] {
	if p == nil {
		return Null[T]()
	}
	return Some(*p)
}

// Get returns the value. ok is false when the field is absent or null.
func (o Optional[T]) Get() (value T, ok bool) {
	return o.value, o.valid
}

// Or returns the value, or fallback when the field is absent or null.
func (o Optional[T]) Or(fallback T) T {
	if o.valid {
		return o.value
	}
	return fallback
}

// Pointer returns the value as a pointer, nil when the field is absent or null.
func (o Optional[T]) Pointer() *T {
	if !o.valid {
		return nil
	}
	return &o.value
}

// IsZero reports whether the field is absent.
func (o Optional[T]) IsZero() bool {
	return !o.stated
}

// MarshalJSONTo writes the value or null.
func (o Optional[T]) MarshalJSONTo(enc *jsontext.Encoder) error {
	if !o.valid {
		return enc.WriteToken(jsontext.Null)
	}
	return json.MarshalEncode(enc, o.value)
}

// UnmarshalJSONFrom reads a value or null.
func (o *Optional[T]) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if dec.PeekKind() == jsontext.KindNull {
		*o = Null[T]()
		return dec.SkipValue()
	}
	var value T
	if err := json.UnmarshalDecode(dec, &value); err != nil {
		return err
	}
	*o = Some(value)
	return nil
}
