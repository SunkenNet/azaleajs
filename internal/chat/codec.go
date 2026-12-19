package chat

import (
	"math"
	"strconv"

	"azaleajs/internal/nbt"
	"azaleajs/internal/nbt/jsonvalue"
)

// The codec reads and writes components the same way over JSON and NBT, as
// azalea-codec's Ops do (JsonOps, NbtOps). A source is a value being read; a
// sink builds values of one format.

type numberKind uint8

const (
	byteNumber numberKind = iota
	shortNumber
	intNumber
	longNumber
	floatNumber
	doubleNumber
)

// number is azalea-codec's Number, a port of java.lang.Number.
type number struct {
	kind    numberKind
	integer int64
	float   float64
}

func (n number) isInteger() bool { return n.kind < floatNumber }

func (n number) toFloat64() float64 {
	if n.isInteger() {
		return float64(n.integer)
	}
	return n.float
}

// toInt is TryFrom<Number> for an integer type: only integer kinds, in range.
func (n number) toInt(lowest, highest int64) (int64, bool) {
	if !n.isInteger() || n.integer < lowest || n.integer > highest {
		return 0, false
	}
	return n.integer, true
}

type mapEntry struct {
	key   string
	value source
}

type source interface {
	asString() (string, bool)
	asNumber() (number, bool)
	asBool() (bool, bool)
	asList() ([]source, bool)
	asMap() ([]mapEntry, bool)
	// identity names a list or map so that a decode can be remembered; nil
	// for scalars.
	identity() any
}

type identityKey struct {
	first  any
	length int
}

type jsonSource struct{ v any }

func (s jsonSource) asString() (string, bool) {
	v, ok := s.v.(string)
	return v, ok
}

// asNumber follows the simd-json Ops: a string that parses as an i32 is a
// number too.
func (s jsonSource) asNumber() (number, bool) {
	switch v := s.v.(type) {
	case int64:
		return number{kind: longNumber, integer: v}, true
	case uint64:
		if v > math.MaxInt64 {
			return number{}, false
		}
		return number{kind: longNumber, integer: int64(v)}, true
	case float64:
		return number{kind: doubleNumber, float: v}, true
	case string:
		// As Rust's str::parse::<i32>: an optional sign then at least one
		// ASCII digit, without overflow.
		if n, err := strconv.ParseInt(v, 10, 32); err == nil {
			return number{kind: intNumber, integer: n}, true
		}
	}
	return number{}, false
}

func (s jsonSource) asBool() (bool, bool) {
	v, ok := s.v.(bool)
	return v, ok
}

func (s jsonSource) asList() ([]source, bool) {
	items, ok := s.v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]source, len(items))
	for i, item := range items {
		out[i] = jsonSource{item}
	}
	return out, true
}

func (s jsonSource) asMap() ([]mapEntry, bool) {
	o, ok := s.v.(*jsonvalue.Object)
	if !ok {
		return nil, false
	}
	out := make([]mapEntry, 0, o.Len())
	for k, v := range o.All() {
		out = append(out, mapEntry{key: k, value: jsonSource{v}})
	}
	return out, true
}

func (s jsonSource) identity() any {
	switch v := s.v.(type) {
	case *jsonvalue.Object:
		return v
	case []any:
		if len(v) > 0 {
			return identityKey{&v[0], len(v)}
		}
	}
	return nil
}

type nbtSource struct{ t nbt.Tag }

func (s nbtSource) asString() (string, bool) {
	v, ok := s.t.(nbt.String)
	return string(v), ok
}

func (s nbtSource) asNumber() (number, bool) {
	switch v := s.t.(type) {
	case nbt.Byte:
		return number{kind: byteNumber, integer: int64(v)}, true
	case nbt.Short:
		return number{kind: shortNumber, integer: int64(v)}, true
	case nbt.Int:
		return number{kind: intNumber, integer: int64(v)}, true
	case nbt.Long:
		return number{kind: longNumber, integer: int64(v)}, true
	case nbt.Float:
		return number{kind: floatNumber, float: float64(v)}, true
	case nbt.Double:
		return number{kind: doubleNumber, float: float64(v)}, true
	}
	return number{}, false
}

// asBool follows NbtOps: any number, true unless it is zero.
func (s nbtSource) asBool() (bool, bool) {
	n, ok := s.asNumber()
	if !ok {
		return false, false
	}
	return n.toFloat64() != 0, true
}

// asList follows NbtOps: arrays are lists of their numbers, and a list of
// compounds is unwrapped where a compound only holds the key "".
func (s nbtSource) asList() ([]source, bool) {
	switch v := s.t.(type) {
	case nbt.ByteArray:
		return nbtSources(v, func(b byte) nbt.Tag { return nbt.Byte(int8(b)) }), true
	case nbt.IntArray:
		return nbtSources(v, func(x int32) nbt.Tag { return nbt.Int(x) }), true
	case nbt.LongArray:
		return nbtSources(v, func(x int64) nbt.Tag { return nbt.Long(x) }), true
	case nbt.List:
		return nbtSources(listAsTags(v), func(t nbt.Tag) nbt.Tag { return t }), true
	}
	return nil, false
}

func nbtSources[T any](xs []T, tag func(T) nbt.Tag) []source {
	out := make([]source, len(xs))
	for i, x := range xs {
		out[i] = nbtSource{tag(x)}
	}
	return out
}

func listAsTags(l nbt.List) []nbt.Tag {
	if l.ElementID != nbt.CompoundID {
		return l.Elements
	}
	out := make([]nbt.Tag, len(l.Elements))
	for i, e := range l.Elements {
		out[i] = e
		if c, ok := e.(nbt.Compound); ok && len(c) == 1 && c[0].Name == "" {
			out[i] = c[0].Value
		}
	}
	return out
}

func (s nbtSource) asMap() ([]mapEntry, bool) {
	c, ok := s.t.(nbt.Compound)
	if !ok {
		return nil, false
	}
	out := make([]mapEntry, len(c))
	for i, e := range c {
		out[i] = mapEntry{key: e.Name, value: nbtSource{e.Value}}
	}
	return out, true
}

func (s nbtSource) identity() any {
	switch v := s.t.(type) {
	case nbt.Compound:
		if len(v) > 0 {
			return identityKey{&v[0], len(v)}
		}
	case nbt.List:
		if len(v.Elements) > 0 {
			return identityKey{&v.Elements[0], len(v.Elements)}
		}
	}
	return nil
}

type sinkEntry struct {
	key   string
	value any
}

type sink interface {
	str(s string) any
	num(n number) any
	boolean(b bool) any
	list(items []any) any
	object(entries []sinkEntry) any
}

// jsonSink builds what serde_json::to_value gives for the simd-json value
// azalea writes: integers as int64, floats as float64 or null.
type jsonSink struct{}

func (jsonSink) str(s string) any { return s }

func (jsonSink) num(n number) any {
	if n.isInteger() {
		return n.integer
	}
	return jsonvalue.Float(n.float)
}

func (jsonSink) boolean(b bool) any { return b }

func (jsonSink) list(items []any) any {
	if items == nil {
		items = []any{}
	}
	return items
}

func (jsonSink) object(entries []sinkEntry) any {
	o := jsonvalue.NewObject()
	for _, e := range entries {
		o.Set(e.key, e.value)
	}
	return o
}

type nbtSink struct{}

func (nbtSink) str(s string) any { return nbt.String(s) }

func (nbtSink) num(n number) any {
	switch n.kind {
	case byteNumber:
		return nbt.Byte(n.integer)
	case shortNumber:
		return nbt.Short(n.integer)
	case intNumber:
		return nbt.Int(n.integer)
	case longNumber:
		return nbt.Long(n.integer)
	case floatNumber:
		return nbt.Float(n.float)
	default:
		return nbt.Double(n.float)
	}
}

func (nbtSink) boolean(b bool) any {
	if b {
		return nbt.Byte(1)
	}
	return nbt.Byte(0)
}

func (nbtSink) list(items []any) any {
	tags := make([]nbt.Tag, len(items))
	for i, item := range items {
		tags[i] = item.(nbt.Tag)
	}
	return nbt.Homogenize(tags)
}

func (nbtSink) object(entries []sinkEntry) any {
	c := make(nbt.Compound, len(entries))
	for i, e := range entries {
		c[i] = nbt.Entry{Name: e.key, Value: e.value.(nbt.Tag)}
	}
	return c
}
