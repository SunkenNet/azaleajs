// Package packettest fills packets with deterministic, populated values and
// checks that they survive Encode and Decode byte for byte. Only tests
// import it.
package packettest

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/nbt"
	"azaleajs/internal/protocol/packets/common"
)

// Hook builds the value of a type for a seed.
type Hook func(seed int) any

var (
	variants = map[reflect.Type][]reflect.Type{}
	enums    = map[reflect.Type][]reflect.Value{}
	hooks    = map[reflect.Type]Hook{}
	fixups   = map[reflect.Type]func(ptr any, seed int){}
)

// RegisterVariants records the types that implement a sum type's interface.
func RegisterVariants[I any](vs ...I) {
	t := reflect.TypeFor[I]()
	for _, v := range vs {
		variants[t] = append(variants[t], reflect.TypeOf(v))
	}
}

// RegisterEnum records every value of an enum.
func RegisterEnum[T any](values ...T) {
	t := reflect.TypeFor[T]()
	enums[t] = nil
	for _, v := range values {
		enums[t] = append(enums[t], reflect.ValueOf(v))
	}
}

// RegisterHook makes Fill use build for every value of type T.
func RegisterHook[T any](build func(seed int) T) {
	hooks[reflect.TypeFor[T]()] = func(seed int) any { return build(seed) }
}

// RegisterFixup makes Fill call fix after filling a T, for values whose
// fields constrain each other.
func RegisterFixup[T any](fix func(v *T, seed int)) {
	fixups[reflect.TypeFor[T]()] = func(ptr any, seed int) { fix(ptr.(*T), seed) }
}

// MaxVariants is the most variants any registered sum type has, so that
// seeds 0 to MaxVariants-1 pick each variant of every sum type at least once.
func MaxVariants() int {
	n := 2
	for _, vs := range variants {
		n = max(n, len(vs))
	}
	for _, vs := range enums {
		n = max(n, len(vs))
	}
	return n
}

func init() {
	RegisterHook(func(seed int) core.Identifier {
		return core.NewIdentifier(fmt.Sprintf("minecraft:test_%d", seed%5))
	})
	RegisterHook(func(seed int) chat.FormattedText {
		if seed%2 == 0 {
			return chat.Text(fmt.Sprintf("text %d", seed))
		}
		return chat.TranslatableComponent{Key: "chat.type.text", Args: []chat.Argument{chat.StringArgument("a")}}
	})
	RegisterHook(func(seed int) nbt.Tag { return nbt.Int(int32(seed)) })
	RegisterHook(func(seed int) nbt.Compound {
		return nbt.Compound{{Name: "key", Value: nbt.String(fmt.Sprintf("v%d", seed))}}
	})
	RegisterHook(func(seed int) *nbt.Compound {
		if seed%3 == 2 {
			return nil
		}
		c := nbt.Compound{{Name: "n", Value: nbt.Int(int32(seed))}}
		return &c
	})
	RegisterHook(func(seed int) core.LpVec3 {
		return core.LpVec3FromVec3(core.Vec3{X: 0.5, Y: float64(seed%4) - 1, Z: -0.25})
	})
	RegisterHook(func(seed int) core.BitSet { return core.BitSetFromWords([]uint64{uint64(seed) + 5, 1 << 63}) })
	RegisterHook(func(seed int) core.UUID {
		var id core.UUID
		for i := range id {
			id[i] = byte(i*17 + seed)
		}
		return id
	})
}

// New allocates a T filled for seed.
func New[T any](seed int) T {
	var v T
	Fill(&v, seed)
	return v
}

// Fill sets every field reachable from ptr: true, small numbers, short
// strings, two-element lists, set pointers (absent on some seeds), and for
// sum types the variant seed picks.
func Fill(ptr any, seed int) {
	fill(reflect.ValueOf(ptr).Elem(), seed, 0)
}

func fill(v reflect.Value, seed, depth int) {
	t := v.Type()
	if h, ok := hooks[t]; ok {
		if x := h(seed); x != nil {
			v.Set(reflect.ValueOf(x))
		}
		return
	}
	if depth > 12 {
		return
	}
	if vs, ok := enums[t]; ok {
		v.Set(vs[(seed+1)%len(vs)])
		return
	}
	switch t.Kind() {
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Int:
		v.SetInt(int64(validInt(t, 3+seed%5)))
	case reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uint:
		v.SetUint(uint64(validInt(t, 3+seed%5)))
	case reflect.Float32, reflect.Float64:
		v.SetFloat(1.5 + float64(seed%3))
	case reflect.String:
		v.SetString(fmt.Sprintf("s%d", seed))
	case reflect.Slice:
		n := 2
		if t.Elem().Kind() == reflect.Uint8 {
			n = 3
		}
		s := reflect.MakeSlice(t, n, n)
		for i := range n {
			fill(s.Index(i), seed+i, depth+1)
		}
		v.Set(s)
	case reflect.Array:
		for i := range v.Len() {
			fill(v.Index(i), seed+i, depth+1)
		}
	case reflect.Pointer:
		if seed%4 == 3 {
			return
		}
		p := reflect.New(t.Elem())
		fill(p.Elem(), seed, depth+1)
		v.Set(p)
	case reflect.Interface:
		vs := variants[t]
		if len(vs) == 0 {
			panic(fmt.Sprintf("packettest: no variants registered for %v", t))
		}
		x := reflect.New(vs[seed%len(vs)]).Elem()
		fill(x, seed/len(vs), depth+1)
		v.Set(x)
	case reflect.Struct:
		fillStruct(v, seed, depth)
	}
	if fix, ok := fixups[t]; ok {
		fix(v.Addr().Interface(), seed)
	}
}

func fillStruct(v reflect.Value, seed, depth int) {
	t := v.Type()
	name := t.Name()
	switch {
	case strings.HasPrefix(name, "Holder[") || strings.HasPrefix(name, "DataHolder["):
		if seed%2 == 0 {
			fill(v.FieldByName("Reference"), seed, depth+1)
		} else {
			p := reflect.New(v.FieldByName("Direct").Type().Elem())
			fill(p.Elem(), seed, depth+1)
			v.FieldByName("Direct").Set(p)
		}
		return
	case strings.HasPrefix(name, "HolderSet["):
		if seed%2 == 0 {
			fill(v.FieldByName("Contents"), seed, depth+1)
		} else {
			v.FieldByName("Named").SetBool(true)
			fill(v.FieldByName("Key"), seed, depth+1)
		}
		return
	}
	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() {
			panic(fmt.Sprintf("packettest: %v has unexported field %s; register a hook", t, f.Name))
		}
		fill(v.Field(i), seed+i, depth+1)
	}
}

// validInt is n, or a smaller value when the type's Valid method rejects n.
func validInt(t reflect.Type, n int) int {
	m, ok := t.MethodByName("Valid")
	if !ok || m.Type.NumIn() != 1 || m.Type.NumOut() != 1 {
		return n
	}
	for _, c := range []int{n, 1, 0} {
		x := reflect.New(t).Elem()
		if x.CanInt() {
			x.SetInt(int64(c))
		} else {
			x.SetUint(uint64(c))
		}
		if m.Func.Call([]reflect.Value{x})[0].Bool() {
			return c
		}
	}
	return 0
}

// RoundTrip encodes p, decodes it with decode, and checks that nothing was
// left over and that the decoded packet encodes to the same bytes and equals
// p.
func RoundTrip[P common.Packet](t testing.TB, p P, decode func(int32, []byte) (P, error)) []byte {
	t.Helper()
	b, err := common.Marshal(p)
	if err != nil {
		t.Fatalf("%T: encode: %v", p, err)
	}
	q, err := decode(p.ID(), b)
	if err != nil {
		t.Fatalf("%T: decode: %v\n% x", p, err, b)
	}
	b2, err := common.Marshal(q)
	if err != nil {
		t.Fatalf("%T: re-encode: %v", p, err)
	}
	if !bytes.Equal(b, b2) {
		t.Fatalf("%T: re-encoded bytes differ\nfirst  % x\nsecond % x", p, b, b2)
	}
	if !reflect.DeepEqual(any(p), any(q)) {
		t.Fatalf("%T: decoded value differs\nwant %+v\ngot  %+v", p, p, q)
	}
	return b
}

// CheckErrors checks that a byte appended to the payload of p is reported as
// left over, and that the payload cut short fails to decode, unless the
// packet's last field takes the rest of the payload.
func CheckErrors[P common.Packet](t testing.TB, p P, decode func(int32, []byte) (P, error), takesRest bool) {
	t.Helper()
	b := common.Encode(p)
	if !takesRest {
		_, err := decode(p.ID(), append(bytes.Clone(b), 0))
		var leftover *common.LeftoverDataError
		if !errors.As(err, &leftover) {
			t.Errorf("%T with a byte appended: got %v, want a LeftoverDataError", p, err)
		}
	}
	if len(b) == 0 || takesRest {
		return
	}
	_, err := decode(p.ID(), b[:len(b)-1])
	var parse *common.ParseError
	var leftover *common.LeftoverDataError
	if !errors.As(err, &parse) && !errors.As(err, &leftover) {
		t.Errorf("%T cut short: got %v, want an error", p, err)
	}
}
