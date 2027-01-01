package bedrock

import (
	"bytes"
	"math"
	"reflect"
	"strings"

	"github.com/sandertv/gophertunnel/minecraft/nbt"
)

// Readers for values out of NBT. A server picks the number type of a tag, so
// every reader takes any of them, and what is missing reads as zero.

func nbtMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

const maxNBTList = 1 << 16

func nbtList(v any) []any {
	switch x := v.(type) {
	case nil:
		return nil
	case []any:
		return x[:min(len(x), maxNBTList)]
	}
	r := reflect.ValueOf(v)
	if r.Kind() != reflect.Slice && r.Kind() != reflect.Array {
		return nil
	}
	out := make([]any, min(r.Len(), maxNBTList))
	for i := range out {
		out[i] = r.Index(i).Interface()
	}
	return out
}

func nbtString(v any) string {
	s, _ := v.(string)
	return clip(s, 1<<15)
}

func nbtNumber(v any) (float64, bool) {
	var f float64
	switch x := v.(type) {
	case uint8:
		f = float64(x)
	case int8:
		f = float64(x)
	case bool:
		if x {
			f = 1
		}
	case int16:
		f = float64(x)
	case uint16:
		f = float64(x)
	case int32:
		f = float64(x)
	case uint32:
		f = float64(x)
	case int64:
		f = float64(x)
	case int:
		f = float64(x)
	case float32:
		f = float64(x)
	case float64:
		f = x
	default:
		return 0, false
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

func nbtFloat(v any, fallback float64) float64 {
	if f, ok := nbtNumber(v); ok {
		return f
	}
	return fallback
}

func nbtInt(v any, fallback int) int {
	if f, ok := nbtNumber(v); ok && math.Abs(f) <= math.MaxInt32 {
		return int(f)
	}
	return fallback
}

func nbtBool(v any, fallback bool) bool {
	if f, ok := nbtNumber(v); ok {
		return f != 0
	}
	return fallback
}

func nbtVec(v any, fallback [3]float64) [3]float64 {
	list := nbtList(v)
	if len(list) != 3 {
		return fallback
	}
	for i := range fallback {
		fallback[i] = nbtFloat(list[i], fallback[i])
	}
	return fallback
}

func nbtStrings(v any, limit int) []string {
	var out []string
	for _, item := range nbtList(v) {
		if s, ok := item.(string); ok && len(out) < limit {
			out = append(out, clip(s, 512))
		}
	}
	return out
}

// plain copies an NBT value into what encodes as JSON, bounded in depth and size.
func plain(v any, budget *int) any {
	if *budget <= 0 {
		return nil
	}
	*budget--
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, min(len(x), *budget+1))
		for k, item := range x {
			if *budget <= 0 {
				break
			}
			out[clip(k, 256)] = plain(item, budget)
		}
		return out
	case string:
		return clip(x, 4096)
	}
	if f, ok := nbtNumber(v); ok {
		return f
	}
	list := nbtList(v)
	if list == nil {
		return nil
	}
	out := make([]any, 0, min(len(list), *budget+1))
	for _, item := range list {
		if *budget <= 0 {
			break
		}
		out = append(out, plain(item, budget))
	}
	return out
}

func plainNBT(v any) any {
	budget := 2048
	return plain(v, &budget)
}

// decodeNBT reads one compound in the network encoding.
func decodeNBT(b *bytes.Buffer) (map[string]any, error) {
	var m map[string]any
	err := nbt.NewDecoderWithEncoding(b, nbt.NetworkLittleEndian).Decode(&m)
	return m, err
}

// Names are compared without the game's own namespace.
func shortName(name string) string { return strings.TrimPrefix(strings.ToLower(name), "minecraft:") }

func finite(f float64) float64 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return f
}

// Positions from a server stay within what a float32 can tell apart.
func finiteVec(v vec) vec {
	for i, f := range v {
		v[i] = float32(max(-3e7, min(3e7, finite(float64(f)))))
	}
	return v
}
