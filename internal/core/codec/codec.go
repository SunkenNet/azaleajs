// Package codec ports the part of azalea-codec that the client uses: decoding
// NBT, as the server sends registry data, into typed values with the same
// rules azalea's #[derive(Codec)] follows.
//
// A Decoder turns a tag into a value. The primitives here mirror azalea's
// NbtOps: numbers of any width read as any number type, integer targets
// reject floating tags, booleans are numbers, and lists of compounds that
// wrap a single "" entry are unwrapped. Struct mirrors a derived struct
// codec: required, optional and lenient fields, flattened maps, and unknown
// keys rejected unless AllowUnknownKeys is set. FirstOf mirrors an untagged
// enum and Tagged a "type"-tagged one.
//
// Decoders that look up data-driven registries (dimension types,
// enchantments, ...) take a Ctx, which the registry holder implements; a nil
// Ctx makes those lookups fail, as azalea's default context does.
package codec

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"

	"azaleajs/internal/core"
	"azaleajs/internal/nbt"
)

// Ctx resolves an entry of a data-driven registry, such as
// minecraft:enchantment, to its protocol id.
type Ctx interface {
	IdentifierToProtocolID(registry string, key core.Identifier) (uint32, bool)
}

type Decoder[T any] func(tag nbt.Tag, ctx Ctx) (T, error)

type MissingKeyError struct{ Key string }

func (e *MissingKeyError) Error() string { return fmt.Sprintf("missing key %q", e.Key) }

type UnknownKeyError struct{ Key string }

func (e *UnknownKeyError) Error() string { return fmt.Sprintf("unknown key %q", e.Key) }

// KeyError is an error while reading the value of Key.
type KeyError struct {
	Key string
	Err error
}

func (e *KeyError) Error() string { return fmt.Sprintf("while reading key %q: %v", e.Key, e.Err) }

func (e *KeyError) Unwrap() error { return e.Err }

// NoVariantError is an untagged enum none of whose variants matched.
type NoVariantError struct {
	Variants []string
	Errors   []error
}

func (e *NoVariantError) Error() string {
	var b strings.Builder
	b.WriteString("no variants matched")
	for i, err := range e.Errors {
		fmt.Fprintf(&b, "; %s: %v", e.Variants[i], err)
	}
	return b.String()
}

func (e *NoVariantError) Unwrap() []error { return e.Errors }

var (
	ErrNotNumber = errors.New("not a number")
	ErrNotString = errors.New("not a string")
	ErrNotList   = errors.New("not a list")
	ErrNotMap    = errors.New("not a map")
)

type NumberRangeError struct{ Value nbt.Tag }

func (e *NumberRangeError) Error() string {
	return fmt.Sprintf("number too big or not an integer: %v", e.Value)
}

// Float64 reads any numeric tag.
func Float64(tag nbt.Tag, _ Ctx) (float64, error) {
	switch v := tag.(type) {
	case nbt.Byte:
		return float64(v), nil
	case nbt.Short:
		return float64(v), nil
	case nbt.Int:
		return float64(v), nil
	case nbt.Long:
		return float64(v), nil
	case nbt.Float:
		return float64(v), nil
	case nbt.Double:
		return float64(v), nil
	}
	return 0, ErrNotNumber
}

func Float32(tag nbt.Tag, ctx Ctx) (float32, error) {
	v, err := Float64(tag, ctx)
	return float32(v), err
}

// Int64 reads an integer tag; float and double tags are an error.
func Int64(tag nbt.Tag, _ Ctx) (int64, error) {
	switch v := tag.(type) {
	case nbt.Byte:
		return int64(v), nil
	case nbt.Short:
		return int64(v), nil
	case nbt.Int:
		return int64(v), nil
	case nbt.Long:
		return int64(v), nil
	case nbt.Float, nbt.Double:
		return 0, &NumberRangeError{Value: tag}
	}
	return 0, ErrNotNumber
}

func integer[T ~int8 | ~int16 | ~int32 | ~uint8 | ~uint16 | ~uint32](lo, hi int64) Decoder[T] {
	return func(tag nbt.Tag, ctx Ctx) (T, error) {
		v, err := Int64(tag, ctx)
		if err != nil {
			return 0, err
		}
		if v < lo || v > hi {
			return 0, &NumberRangeError{Value: tag}
		}
		return T(v), nil
	}
}

var (
	Int8   = integer[int8](math.MinInt8, math.MaxInt8)
	Int16  = integer[int16](math.MinInt16, math.MaxInt16)
	Int32  = integer[int32](math.MinInt32, math.MaxInt32)
	Uint8  = integer[uint8](0, math.MaxUint8)
	Uint16 = integer[uint16](0, math.MaxUint16)
	Uint32 = integer[uint32](0, math.MaxUint32)
)

// Bool reads a number as true when it is not zero.
func Bool(tag nbt.Tag, ctx Ctx) (bool, error) {
	v, err := Float64(tag, ctx)
	return v != 0, err
}

func String(tag nbt.Tag, _ Ctx) (string, error) {
	if s, ok := tag.(nbt.String); ok {
		return string(s), nil
	}
	return "", ErrNotString
}

// Identifier reads a string as azalea does, without validating it.
func Identifier(tag nbt.Tag, ctx Ctx) (core.Identifier, error) {
	s, err := String(tag, ctx)
	return core.NewIdentifier(s), err
}

// List reads the elements of a list or array tag. A list of compounds each
// holding just a "" entry, which is how NBT stores a list of mixed types, is
// unwrapped.
func List(tag nbt.Tag, _ Ctx) ([]nbt.Tag, error) {
	switch v := tag.(type) {
	case nbt.ByteArray:
		return tags(v, func(b byte) nbt.Tag { return nbt.Byte(int8(b)) }), nil
	case nbt.IntArray:
		return tags(v, func(x int32) nbt.Tag { return nbt.Int(x) }), nil
	case nbt.LongArray:
		return tags(v, func(x int64) nbt.Tag { return nbt.Long(x) }), nil
	case nbt.List:
		if v.ElementID != nbt.CompoundID {
			return v.Elements, nil
		}
		out := make([]nbt.Tag, len(v.Elements))
		for i, e := range v.Elements {
			out[i] = e
			if c, ok := e.(nbt.Compound); ok && len(c) == 1 && c[0].Name == "" {
				out[i] = c[0].Value
			}
		}
		return out, nil
	}
	return nil, ErrNotList
}

func tags[T any](values []T, tag func(T) nbt.Tag) []nbt.Tag {
	out := make([]nbt.Tag, len(values))
	for i, v := range values {
		out[i] = tag(v)
	}
	return out
}

func Map(tag nbt.Tag, _ Ctx) (nbt.Compound, error) {
	if c, ok := tag.(nbt.Compound); ok {
		return c, nil
	}
	return nil, ErrNotMap
}

// Unit reads an empty map, as azalea's () and unit structs do.
func Unit(tag nbt.Tag, ctx Ctx) (struct{}, error) {
	c, err := Map(tag, ctx)
	if err != nil || len(c) != 0 {
		return struct{}{}, errors.New("not an empty map")
	}
	return struct{}{}, nil
}

// Convert is azalea's Codec for NbtTag, Mojang's convertTo: strings and
// numbers stay, compounds convert entry by entry, and lists and arrays become
// lists whose element type is homogenized.
func Convert(tag nbt.Tag, ctx Ctx) (nbt.Tag, error) {
	switch v := tag.(type) {
	case nbt.String:
		return v, nil
	case nbt.Byte, nbt.Short, nbt.Int, nbt.Long, nbt.Float, nbt.Double:
		return v, nil
	case nbt.Compound:
		return ConvertCompound(v, ctx)
	}
	items, err := List(tag, ctx)
	if err != nil {
		return nil, errors.New("unknown type")
	}
	out := make([]nbt.Tag, len(items))
	for i, item := range items {
		if out[i], err = Convert(item, ctx); err != nil {
			return nil, err
		}
	}
	return nbt.Homogenize(out), nil
}

// ConvertCompound is azalea's Codec for NbtCompound.
func ConvertCompound(tag nbt.Tag, ctx Ctx) (nbt.Compound, error) {
	c, err := Map(tag, ctx)
	if err != nil {
		return nil, err
	}
	out := make(nbt.Compound, len(c))
	for i, e := range c {
		v, err := Convert(e.Value, ctx)
		if err != nil {
			return nil, err
		}
		out[i] = nbt.Entry{Name: e.Name, Value: v}
	}
	return out, nil
}

// ListOf reads a list of values.
func ListOf[T any](dec Decoder[T]) Decoder[[]T] {
	return func(tag nbt.Tag, ctx Ctx) ([]T, error) {
		items, err := List(tag, ctx)
		if err != nil {
			return nil, err
		}
		out := make([]T, len(items))
		for i, item := range items {
			if out[i], err = dec(item, ctx); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
}

// Array reads a list of exactly n values.
func Array[T any](n int, dec Decoder[T]) Decoder[[]T] {
	list := ListOf(dec)
	return func(tag nbt.Tag, ctx Ctx) ([]T, error) {
		out, err := list(tag, ctx)
		if err == nil && len(out) != n {
			err = fmt.Errorf("wrong array length, was required to be %d but got %d", n, len(out))
		}
		return out, err
	}
}

// CompactList reads either one value or a list of them, as azalea's
// CompactListCodec.
func CompactList[T any](dec Decoder[T]) Decoder[[]T] {
	list := ListOf(dec)
	return func(tag nbt.Tag, ctx Ctx) ([]T, error) {
		one, err1 := dec(tag, ctx)
		if err1 == nil {
			return []T{one}, nil
		}
		many, err2 := list(tag, ctx)
		if err2 == nil {
			return many, nil
		}
		return nil, &NoVariantError{Variants: []string{"one", "list"}, Errors: []error{err1, err2}}
	}
}

// Entry is one key and value of a map, in order.
type Entry[K, V any] struct {
	Key   K
	Value V
}

// OrderedMap reads a map into its entries in order; a repeated key replaces
// the earlier value in its place, as an IndexMap does.
func OrderedMap[K comparable, V any](key Decoder[K], value Decoder[V]) Decoder[[]Entry[K, V]] {
	return func(tag nbt.Tag, ctx Ctx) ([]Entry[K, V], error) {
		c, err := Map(tag, ctx)
		if err != nil {
			return nil, err
		}
		out := make([]Entry[K, V], 0, len(c))
		index := make(map[K]int, len(c))
		for _, e := range c {
			k, err := key(nbt.String(e.Name), ctx)
			if err != nil {
				return nil, err
			}
			v, err := value(e.Value, ctx)
			if err != nil {
				return nil, err
			}
			if i, ok := index[k]; ok {
				out[i].Value = v
				continue
			}
			index[k] = len(out)
			out = append(out, Entry[K, V]{k, v})
		}
		return out, nil
	}
}

// MapOf reads a map into a Go map.
func MapOf[K comparable, V any](key Decoder[K], value Decoder[V]) Decoder[map[K]V] {
	ordered := OrderedMap(key, value)
	return func(tag nbt.Tag, ctx Ctx) (map[K]V, error) {
		entries, err := ordered(tag, ctx)
		if err != nil {
			return nil, err
		}
		out := make(map[K]V, len(entries))
		for _, e := range entries {
			out[e.Key] = e.Value
		}
		return out, nil
	}
}

// Variant names one alternative of FirstOf.
type Variant[T any] struct {
	Name   string
	Decode Decoder[T]
}

// FirstOf is an untagged enum: the first variant that decodes wins.
func FirstOf[T any](variants ...Variant[T]) Decoder[T] {
	return func(tag nbt.Tag, ctx Ctx) (T, error) {
		failure := &NoVariantError{}
		for _, v := range variants {
			out, err := v.Decode(tag, ctx)
			if err == nil {
				return out, nil
			}
			failure.Variants = append(failure.Variants, v.Name)
			failure.Errors = append(failure.Errors, err)
		}
		var zero T
		return zero, failure
	}
}

// Map converts a decoder's result.
func MapDecoder[T, U any](dec Decoder[T], convert func(T) U) Decoder[U] {
	return func(tag nbt.Tag, ctx Ctx) (U, error) {
		v, err := dec(tag, ctx)
		if err != nil {
			var zero U
			return zero, err
		}
		return convert(v), nil
	}
}

// Pointer decodes into a newly allocated value, for optional fields that are
// absent as nil.
func Pointer[T any](dec Decoder[T]) Decoder[*T] {
	return func(tag nbt.Tag, ctx Ctx) (*T, error) {
		v, err := dec(tag, ctx)
		if err != nil {
			return nil, err
		}
		return &v, nil
	}
}

// Registry reads an entry of a built-in registry by name, with or without
// the minecraft namespace, as azalea's registry enums do. byName is the
// registry's generated XByName.
func Registry[T any](byName func(string) (T, bool)) Decoder[T] {
	return func(tag nbt.Tag, ctx Ctx) (T, error) {
		var zero T
		s, err := String(tag, ctx)
		if err != nil {
			return zero, err
		}
		name := s
		if strings.HasPrefix(name, ":") {
			name = name[1:]
		}
		v, ok := byName(name)
		if !ok {
			return zero, fmt.Errorf("invalid variant %s", s)
		}
		return v, nil
	}
}

// Resolvable reads an entry of a data-driven registry by identifier and
// gives its protocol id in ctx.
func Resolvable(registry string) Decoder[uint32] {
	return func(tag nbt.Tag, ctx Ctx) (uint32, error) {
		id, err := Identifier(tag, ctx)
		if err != nil {
			return 0, err
		}
		if ctx == nil {
			return 0, errors.New("passed a Ctx that's not RegistryHolder")
		}
		protocolID, ok := ctx.IdentifierToProtocolID(registry, id)
		if !ok {
			return 0, fmt.Errorf("got a resolvable %s with value %s, which isn't in our registry", registry, id)
		}
		return protocolID, nil
	}
}

// Uint64 reads a non-negative integer tag.
func Uint64(tag nbt.Tag, ctx Ctx) (uint64, error) {
	v, err := Int64(tag, ctx)
	if err != nil {
		return 0, err
	}
	if v < 0 {
		return 0, &NumberRangeError{Value: tag}
	}
	return uint64(v), nil
}

// UUID reads four unsigned 32-bit integers, most significant first. As in
// azalea, a negative part is out of range.
func UUID(tag nbt.Tag, ctx Ctx) (core.UUID, error) {
	parts, err := Array(4, Uint32)(tag, ctx)
	if err != nil {
		return core.UUID{}, err
	}
	var u core.UUID
	for i, p := range parts {
		binary.BigEndian.PutUint32(u[i*4:], p)
	}
	return u, nil
}
