package codec

import (
	"azaleajs/internal/nbt"
)

// Field is one key of a Struct. Read stores the value it decodes; it must
// leave its destination alone when it fails.
type Field struct {
	Key  string
	Read func(tag nbt.Tag, ctx Ctx) error
	mode fieldMode
}

type fieldMode uint8

const (
	required fieldMode = iota
	optional
	lenient
)

// Required is a key that must be present and decode.
func Required(key string, read func(nbt.Tag, Ctx) error) Field {
	return Field{Key: key, Read: read, mode: required}
}

// Optional is a key that may be absent, leaving its destination as it was;
// present, it must decode.
func Optional(key string, read func(nbt.Tag, Ctx) error) Field {
	return Field{Key: key, Read: read, mode: optional}
}

// Lenient is a key that may be absent or fail to decode, leaving its
// destination as it was either way.
func Lenient(key string, read func(nbt.Tag, Ctx) error) Field {
	return Field{Key: key, Read: read, mode: lenient}
}

// Tag is the tag key of a tagged enum's variant, which Tagged has already
// checked.
func Tag(key string) Field {
	return Required(key, func(nbt.Tag, Ctx) error { return nil })
}

// Into decodes into dst.
func Into[T any](dst *T, dec Decoder[T]) func(nbt.Tag, Ctx) error {
	return func(tag nbt.Tag, ctx Ctx) error {
		v, err := dec(tag, ctx)
		if err == nil {
			*dst = v
		}
		return err
	}
}

// IntoPointer decodes into a new value that dst then points to.
func IntoPointer[T any](dst **T, dec Decoder[T]) func(nbt.Tag, Ctx) error {
	return Into(dst, Pointer(dec))
}

// MapCodec is something a Struct can flatten: it takes the keys the struct
// has no field for.
type MapCodec interface {
	// ReadItem takes one key and value and reports whether it accepted it.
	ReadItem(key string, value nbt.Tag, ctx Ctx) bool
	// Build reports whether everything required was read.
	Build() error
}

// Struct decodes a map into fields as a derived struct codec does. Keys
// without a field go to each of Flatten in turn until one accepts them; a key
// none accepts is an error unless AllowUnknownKeys is set. A Struct decodes
// once.
type Struct struct {
	Fields           []Field
	Flatten          []MapCodec
	AllowUnknownKeys bool

	states  []error
	unknown error
}

func (s *Struct) init() {
	if s.states != nil {
		return
	}
	s.states = make([]error, len(s.Fields))
	for i, f := range s.Fields {
		if f.mode == required {
			s.states[i] = &MissingKeyError{Key: f.Key}
		}
	}
}

// Decode reads tag, which must be a map, into the fields.
func (s *Struct) Decode(tag nbt.Tag, ctx Ctx) error {
	c, err := Map(tag, ctx)
	if err != nil {
		return err
	}
	for _, e := range c {
		if !s.ReadItem(e.Name, e.Value, ctx) && s.unknown == nil {
			s.unknown = &UnknownKeyError{Key: e.Name}
		}
	}
	if s.unknown != nil {
		return s.unknown
	}
	return s.Build()
}

func (s *Struct) ReadItem(key string, value nbt.Tag, ctx Ctx) bool {
	s.init()
	for i, f := range s.Fields {
		if f.Key != key {
			continue
		}
		err := f.Read(value, ctx)
		switch {
		case f.mode == lenient:
			if err == nil {
				s.states[i] = nil
			}
		case err != nil:
			s.states[i] = &KeyError{Key: key, Err: err}
		default:
			s.states[i] = nil
		}
		return true
	}
	for _, m := range s.Flatten {
		if m.ReadItem(key, value, ctx) {
			return true
		}
	}
	return s.AllowUnknownKeys
}

func (s *Struct) Build() error {
	s.init()
	for _, err := range s.states {
		if err != nil {
			return err
		}
	}
	for _, m := range s.Flatten {
		if err := m.Build(); err != nil {
			return err
		}
	}
	return nil
}

// FlattenMap takes every key and value that decode into dst, which it
// creates; a key or value that does not decode is not taken.
func FlattenMap[K comparable, V any](dst *map[K]V, key Decoder[K], value Decoder[V]) MapCodec {
	return &flatMap[K, V]{dst: dst, key: key, value: value}
}

type flatMap[K comparable, V any] struct {
	dst   *map[K]V
	key   Decoder[K]
	value Decoder[V]
}

func (m *flatMap[K, V]) ReadItem(key string, value nbt.Tag, ctx Ctx) bool {
	k, err := m.key(nbt.String(key), ctx)
	if err != nil {
		return false
	}
	v, err := m.value(value, ctx)
	if err != nil {
		return false
	}
	if *m.dst == nil {
		*m.dst = map[K]V{}
	}
	(*m.dst)[k] = v
	return true
}

func (m *flatMap[K, V]) Build() error { return nil }

// FlattenDrain takes every key, for unimplemented parts.
var FlattenDrain MapCodec = drain{}

type drain struct{}

func (drain) ReadItem(string, nbt.Tag, Ctx) bool { return true }
func (drain) Build() error                       { return nil }

// Tagged reads the tag key of a tagged enum, decoding its value with kind,
// and returns it with the map; the caller then decodes the variant the tag
// names. The last occurrence of the key counts, as azalea's field reads do.
func Tagged[K any](tag nbt.Tag, ctx Ctx, key string, kind Decoder[K]) (K, error) {
	var zero K
	c, err := Map(tag, ctx)
	if err != nil {
		return zero, err
	}
	var value nbt.Tag
	for _, e := range c {
		if e.Name == key {
			value = e.Value
		}
	}
	if value == nil {
		return zero, &MissingKeyError{Key: key}
	}
	k, err := kind(value, ctx)
	if err != nil {
		return zero, &KeyError{Key: key, Err: err}
	}
	return k, nil
}
