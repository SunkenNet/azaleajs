package nbt

import (
	"math"

	"azaleajs/internal/nbt/jsonvalue"
)

// RootToJSON is the engine's nbt_json: the plain JSON scripts see for an
// optional root. No root is null; numbers lose their NBT width.
func RootToJSON(c *Compound) any {
	if c == nil {
		return nil
	}
	return ToJSON(*c)
}

// ToJSON is the engine's tag_json. Integers become int64, floats float64 (a
// non-finite one null), byte arrays arrays of 0..255, and compounds objects
// in which a repeated name keeps its first place and its last value.
func ToJSON(t Tag) any {
	switch v := t.(type) {
	case Byte:
		return int64(v)
	case Short:
		return int64(v)
	case Int:
		return int64(v)
	case Long:
		return int64(v)
	case Float:
		return jsonvalue.Float(float64(v))
	case Double:
		return jsonvalue.Float(float64(v))
	case ByteArray:
		return intsToJSON(v)
	case String:
		return string(v)
	case List:
		out := make([]any, len(v.Elements))
		for i, e := range v.Elements {
			out[i] = ToJSON(e)
		}
		return out
	case Compound:
		o := jsonvalue.NewObject()
		for _, e := range v {
			o.Set(e.Name, ToJSON(e.Value))
		}
		return o
	case IntArray:
		return intsToJSON(v)
	case LongArray:
		return intsToJSON(v)
	}
	return nil
}

func intsToJSON[T byte | int32 | int64](xs []T) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = int64(x)
	}
	return out
}

// RootFromJSON is the engine's json_to_nbt, which builds a dialog's
// custom_click_action payload: an object becomes a root compound, anything
// else (and an object carrying "$nbt") no root.
func RootFromJSON(v any) *Compound {
	if _, ok := v.(*jsonvalue.Object); !ok {
		return nil
	}
	c, ok := FromJSON(v).(Compound)
	if !ok {
		return nil
	}
	return &c
}

// FromJSON is the engine's json_to_tag. null is Byte 0 and booleans bytes;
// an integer that fits an int is Int and any other number Float; an array is
// a list of the JSON text of each item; {"$nbt": type, "value": v} picks the
// width ("byte", "short", "int", "long", "float", "double", else a string).
func FromJSON(v any) Tag {
	switch x := v.(type) {
	case nil:
		return Byte(0)
	case bool:
		if x {
			return Byte(1)
		}
		return Byte(0)
	case int64:
		if x >= math.MinInt32 && x <= math.MaxInt32 {
			return Int(x)
		}
		return Float(float32(float64(x)))
	case uint64:
		if x <= math.MaxInt32 {
			return Int(x)
		}
		return Float(float32(float64(x)))
	case float64:
		return Float(float32(x))
	case string:
		return String(x)
	case []any:
		elements := make([]Tag, len(x))
		for i, item := range x {
			text, _ := jsonvalue.Marshal(item)
			elements[i] = String(text)
		}
		return List{ElementID: StringID, Elements: elements}
	case *jsonvalue.Object:
		if x.Has("$nbt") {
			return typedFromJSON(x)
		}
		c := Compound{}
		for k, item := range x.All() {
			c = append(c, Entry{Name: k, Value: FromJSON(item)})
		}
		return c
	}
	return Byte(0)
}

func typedFromJSON(o *jsonvalue.Object) Tag {
	item, _ := o.Get("value")
	number := jsonNumber(item)
	kind, _ := o.Get("$nbt")
	kindName, _ := kind.(string)
	switch kindName {
	case "byte":
		return Byte(saturate(number, math.MinInt8, math.MaxInt8))
	case "short":
		return Short(saturate(number, math.MinInt16, math.MaxInt16))
	case "int":
		return Int(saturate(number, math.MinInt32, math.MaxInt32))
	case "long":
		return Long(saturate(number, math.MinInt64, math.MaxInt64))
	case "float":
		return Float(float32(number))
	case "double":
		return Double(number)
	}
	if s, ok := item.(string); ok {
		return String(s)
	}
	text, _ := jsonvalue.Marshal(item)
	return String(text)
}

func jsonNumber(v any) float64 {
	switch x := v.(type) {
	case int64:
		return float64(x)
	case uint64:
		return float64(x)
	case float64:
		return x
	}
	return 0
}

// saturate is Rust's float-to-integer `as`: truncation toward zero, clamped
// to the target range, NaN as zero.
func saturate(f float64, lowest, highest int64) int64 {
	switch {
	case math.IsNaN(f):
		return 0
	case f <= float64(lowest):
		return lowest
	case f >= float64(highest):
		return highest
	}
	return int64(f)
}
