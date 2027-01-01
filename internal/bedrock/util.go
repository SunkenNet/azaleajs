package bedrock

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

func unknownName(what, name string, known ...string) error {
	return fmt.Errorf("unknown %s %q, expected one of %s", what, name, strings.Join(known, ", "))
}

// printable keeps what a server sends from steering a terminal or adding lines
// to the log.
func printable(text string) string {
	return strings.Map(func(r rune) rune {
		if r == utf8.RuneError || !unicode.IsPrint(r) {
			return '?'
		}
		return r
	}, text)
}

// Unique ids use all 64 bits, which a script's numbers cannot hold.
func formatID(id int64) string { return strconv.FormatInt(id, 10) }

func formatNumber(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

var gameModes = map[int32]string{0: "survival", 1: "creative", 2: "adventure", 3: "survival_spectator", 4: "creative_spectator", 5: "default", 6: "spectator"}

func gameModeName(mode int32) string {
	if name, ok := gameModes[mode]; ok {
		return name
	}
	return fmt.Sprintf("mode_%d", mode)
}

// Blocks are kept under short names, which a script gets in full.
func fullName(name string) string {
	if strings.Contains(name, ":") {
		return name
	}
	return "minecraft:" + name
}

func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }

// encode gives the JSON of a result. Numbers that JSON does not have, which a
// server can send like any other, become zero.
func encode(result any) ([]byte, error) {
	data, err := json.Marshal(result)
	var bad *json.UnsupportedValueError
	if errors.As(err, &bad) {
		scrub(reflect.ValueOf(&result).Elem(), 0)
		data, err = json.Marshal(result)
	}
	return data, err
}

func scrub(v reflect.Value, depth int) {
	if depth > 64 {
		return
	}
	// What an interface or a map holds cannot be changed in place.
	changed := func(old reflect.Value) reflect.Value {
		x := reflect.New(old.Type()).Elem()
		x.Set(old)
		scrub(x, depth+1)
		return x
	}
	switch v.Kind() {
	case reflect.Float32, reflect.Float64:
		if f := v.Float(); (math.IsNaN(f) || math.IsInf(f, 0)) && v.CanSet() {
			v.SetFloat(0)
		}
	case reflect.Pointer:
		if !v.IsNil() {
			scrub(v.Elem(), depth+1)
		}
	case reflect.Interface:
		if !v.IsNil() && v.CanSet() {
			v.Set(changed(v.Elem()))
		}
	case reflect.Map:
		for _, key := range v.MapKeys() {
			v.SetMapIndex(key, changed(v.MapIndex(key)))
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			scrub(v.Index(i), depth+1)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if f := v.Field(i); f.CanSet() {
				scrub(f, depth+1)
			}
		}
	}
}
