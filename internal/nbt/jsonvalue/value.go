// Package jsonvalue is a JSON value model that keeps the order of object keys,
// as serde_json does with its preserve_order feature, which the Rust build
// enables everywhere. Values are plain Go values:
//
//	nil, bool, int64, uint64, float64, string, []any, *Object
//
// Integers and floats stay apart, as in serde_json, so that 1 and 1.0 print
// differently. A non-finite float has no JSON form; Float turns it into nil,
// as serde_json does.
package jsonvalue

import (
	"iter"
	"math"
	"slices"
)

// Object is a JSON object whose keys keep the order they were first set in.
type Object struct {
	keys   []string
	values []any
	index  map[string]int
}

// Below this many keys a linear scan beats a map.
const indexThreshold = 8

func NewObject() *Object { return &Object{} }

// Set adds key or, when it is already there, replaces its value in place, as
// an IndexMap insert does.
func (o *Object) Set(key string, value any) {
	if i, ok := o.find(key); ok {
		o.values[i] = value
		return
	}
	o.keys = append(o.keys, key)
	o.values = append(o.values, value)
	if o.index != nil {
		o.index[key] = len(o.keys) - 1
	} else if len(o.keys) > indexThreshold {
		o.index = make(map[string]int, len(o.keys)*2)
		for i, k := range o.keys {
			o.index[k] = i
		}
	}
}

func (o *Object) Get(key string) (any, bool) {
	if o == nil {
		return nil, false
	}
	if i, ok := o.find(key); ok {
		return o.values[i], true
	}
	return nil, false
}

func (o *Object) Has(key string) bool {
	_, ok := o.Get(key)
	return ok
}

func (o *Object) Len() int {
	if o == nil {
		return 0
	}
	return len(o.keys)
}

// Keys returns the keys in order. The slice is a copy.
func (o *Object) Keys() []string {
	if o == nil {
		return nil
	}
	return append([]string(nil), o.keys...)
}

// All yields every key and value in order.
func (o *Object) All() iter.Seq2[string, any] {
	return func(yield func(string, any) bool) {
		if o == nil {
			return
		}
		for i, k := range o.keys {
			if !yield(k, o.values[i]) {
				return
			}
		}
	}
}

func (o *Object) find(key string) (int, bool) {
	if o.index != nil {
		i, ok := o.index[key]
		return i, ok
	}
	i := slices.Index(o.keys, key)
	return i, i >= 0
}

// Float is f as a JSON value: nil when f is NaN or infinite.
func Float(f float64) any {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	return f
}

// Equal reports whether a and b are the same JSON value, keys compared in
// order.
func Equal(a, b any) bool {
	switch x := a.(type) {
	case nil:
		return b == nil
	case bool, int64, uint64, string:
		return a == b
	case float64:
		y, ok := b.(float64)
		return ok && (x == y || math.IsNaN(x) && math.IsNaN(y))
	case []any:
		y, ok := b.([]any)
		return ok && slices.EqualFunc(x, y, Equal)
	case *Object:
		y, ok := b.(*Object)
		if !ok || x.Len() != y.Len() {
			return false
		}
		for i, k := range x.keys {
			if y.keys[i] != k || !Equal(x.values[i], y.values[i]) {
				return false
			}
		}
		return true
	}
	return false
}
