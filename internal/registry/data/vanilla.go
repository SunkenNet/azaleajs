package data

import (
	"fmt"
	"math"

	"azaleajs/internal/core"
	"azaleajs/internal/nbt"
	"azaleajs/internal/nbt/jsonvalue"
)

// Vanilla gives vanilla's data for the dimension type key as NBT, for a
// server that sends the entry without data although the client said it knows
// no packs (it assumes minecraft:core).
func Vanilla(key core.Identifier) (nbt.Compound, bool) {
	if key.Namespace() != core.DefaultNamespace {
		return nil, false
	}
	text, ok := vanillaDimensionTypes[key.Path()]
	if !ok {
		return nil, false
	}
	value, err := jsonvalue.Unmarshal([]byte(text))
	if err != nil {
		panic(fmt.Sprintf("vanilla dimension type %s: %v", key, err))
	}
	c, ok := jsonToNBT(value).(nbt.Compound)
	return c, ok
}

// jsonToNBT types JSON as the server's codecs would encode it closely enough
// for azalea's decoding, which takes any number as a float but only whole
// numbers as integers: booleans become bytes, whole numbers ints (longs past
// int32), other numbers doubles.
func jsonToNBT(v any) nbt.Tag {
	switch v := v.(type) {
	case bool:
		if v {
			return nbt.Byte(1)
		}
		return nbt.Byte(0)
	case int64:
		if v >= math.MinInt32 && v <= math.MaxInt32 {
			return nbt.Int(v)
		}
		return nbt.Long(v)
	case uint64:
		return nbt.Double(float64(v))
	case float64:
		return nbt.Double(v)
	case string:
		return nbt.String(v)
	case []any:
		tags := make([]nbt.Tag, len(v))
		for i, e := range v {
			tags[i] = jsonToNBT(e)
		}
		return nbt.Homogenize(tags)
	case *jsonvalue.Object:
		c := make(nbt.Compound, 0, v.Len())
		for k, e := range v.All() {
			if tag := jsonToNBT(e); tag != nil {
				c = append(c, nbt.Entry{Name: k, Value: tag})
			}
		}
		return c
	}
	return nil
}
