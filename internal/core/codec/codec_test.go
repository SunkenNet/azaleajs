package codec

import (
	"errors"
	"reflect"
	"testing"

	"azaleajs/internal/core"
	"azaleajs/internal/nbt"
)

func compound(kv ...any) nbt.Compound {
	var c nbt.Compound
	for i := 0; i < len(kv); i += 2 {
		c = append(c, nbt.Entry{Name: kv[i].(string), Value: kv[i+1].(nbt.Tag)})
	}
	return c
}

type sample struct {
	Name    string
	Count   int32
	Scale   float32
	Enabled bool
	Extra   map[string]string
}

func decodeSample(tag nbt.Tag, ctx Ctx, allowUnknown bool) (sample, error) {
	out := sample{Scale: 1}
	s := Struct{
		Fields: []Field{
			Required("name", Into(&out.Name, String)),
			Optional("count", Into(&out.Count, Int32)),
			Lenient("scale", Into(&out.Scale, Float32)),
			Optional("enabled", Into(&out.Enabled, Bool)),
		},
		AllowUnknownKeys: allowUnknown,
	}
	err := s.Decode(tag, ctx)
	return out, err
}

func TestStruct(t *testing.T) {
	got, err := decodeSample(compound("name", nbt.String("a"), "count", nbt.Byte(3), "enabled", nbt.Byte(1)), nil, false)
	if err != nil || !reflect.DeepEqual(got, sample{Name: "a", Count: 3, Scale: 1, Enabled: true}) {
		t.Fatalf("got %+v %v", got, err)
	}

	var missing *MissingKeyError
	if _, err := decodeSample(compound("count", nbt.Int(3)), nil, false); !errors.As(err, &missing) || missing.Key != "name" {
		t.Fatalf("missing: %v", err)
	}

	var keyErr *KeyError
	if _, err := decodeSample(compound("name", nbt.String("a"), "count", nbt.Float(1)), nil, false); !errors.As(err, &keyErr) || keyErr.Key != "count" {
		t.Fatalf("bad optional: %v", err)
	}

	got, err = decodeSample(compound("name", nbt.String("a"), "scale", nbt.String("big")), nil, false)
	if err != nil || got.Scale != 1 {
		t.Fatalf("lenient: %+v %v", got, err)
	}

	var unknown *UnknownKeyError
	if _, err := decodeSample(compound("name", nbt.String("a"), "other", nbt.Int(1)), nil, false); !errors.As(err, &unknown) || unknown.Key != "other" {
		t.Fatalf("unknown: %v", err)
	}
	if _, err := decodeSample(compound("name", nbt.String("a"), "other", nbt.Int(1)), nil, true); err != nil {
		t.Fatalf("allowed unknown: %v", err)
	}
	if _, err := decodeSample(nbt.Int(1), nil, false); !errors.Is(err, ErrNotMap) {
		t.Fatalf("not a map: %v", err)
	}
}

func TestStructRepeatedKeyLastWins(t *testing.T) {
	got, err := decodeSample(compound("name", nbt.Int(1), "name", nbt.String("b")), nil, false)
	if err != nil || got.Name != "b" {
		t.Fatalf("got %+v %v", got, err)
	}
	if _, err := decodeSample(compound("name", nbt.String("b"), "name", nbt.Int(1)), nil, false); err == nil {
		t.Fatal("a failing last value should fail")
	}
}

func TestFlatten(t *testing.T) {
	var level int32
	var limit uint8
	inner := &Struct{Fields: []Field{
		Required("light", Into(&level, Int32)),
		Required("limit", Into(&limit, Uint8)),
	}}
	var extra map[string]nbt.Tag
	outer := Struct{
		Fields:  []Field{Required("height", Into(new(int32), Int32))},
		Flatten: []MapCodec{inner, FlattenMap(&extra, String, Convert)},
	}
	err := outer.Decode(compound("height", nbt.Int(1), "light", nbt.Int(7), "limit", nbt.Int(15), "other", nbt.String("x")), nil)
	if err != nil || level != 7 || limit != 15 || !reflect.DeepEqual(extra, map[string]nbt.Tag{"other": nbt.String("x")}) {
		t.Fatalf("got %v %v %v %v", err, level, limit, extra)
	}

	inner = &Struct{Fields: []Field{Required("light", Into(&level, Int32))}}
	outer = Struct{Flatten: []MapCodec{inner, FlattenDrain}}
	var missing *MissingKeyError
	if err := outer.Decode(compound("other", nbt.Int(1)), nil); !errors.As(err, &missing) || missing.Key != "light" {
		t.Fatalf("flattened required: %v", err)
	}
}

func TestPrimitives(t *testing.T) {
	if _, err := Int32(nbt.Long(1<<40), nil); err == nil {
		t.Error("int32 range")
	}
	if _, err := Uint8(nbt.Int(-1), nil); err == nil {
		t.Error("uint8 range")
	}
	if v, err := Float32(nbt.Int(3), nil); err != nil || v != 3 {
		t.Error("float from int")
	}
	if v, err := Bool(nbt.Double(0.5), nil); err != nil || !v {
		t.Error("bool")
	}
	if v, err := Identifier(nbt.String(":stone"), nil); err != nil || v != core.MinecraftID("stone") {
		t.Errorf("identifier %v", v)
	}
	if _, err := Unit(compound(), nil); err != nil {
		t.Error("unit")
	}
	if _, err := Unit(compound("a", nbt.Int(1)), nil); err == nil {
		t.Error("unit with keys")
	}
}

func TestLists(t *testing.T) {
	mixed := nbt.List{ElementID: nbt.CompoundID, Elements: []nbt.Tag{
		compound("", nbt.Int(1)),
		compound("", nbt.String("x")),
		compound("a", nbt.Int(2)),
	}}
	items, err := List(mixed, nil)
	if err != nil || !reflect.DeepEqual(items, []nbt.Tag{nbt.Int(1), nbt.String("x"), compound("a", nbt.Int(2))}) {
		t.Fatalf("dehomogenize: %v %v", items, err)
	}
	ints, err := Array(3, Int32)(nbt.IntArray{1, 2, 3}, nil)
	if err != nil || !reflect.DeepEqual(ints, []int32{1, 2, 3}) {
		t.Fatalf("array: %v %v", ints, err)
	}
	if _, err := Array(3, Int32)(nbt.IntArray{1, 2}, nil); err == nil {
		t.Fatal("short array")
	}
	compact := CompactList(Int32)
	one, err := compact(nbt.Int(5), nil)
	if err != nil || !reflect.DeepEqual(one, []int32{5}) {
		t.Fatalf("compact one: %v %v", one, err)
	}
	many, err := compact(nbt.List{ElementID: nbt.IntID, Elements: []nbt.Tag{nbt.Int(1), nbt.Int(2)}}, nil)
	if err != nil || !reflect.DeepEqual(many, []int32{1, 2}) {
		t.Fatalf("compact many: %v %v", many, err)
	}
	converted, err := Convert(mixed, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(converted, nbt.Homogenize([]nbt.Tag{nbt.Int(1), nbt.String("x"), compound("a", nbt.Int(2))})) {
		t.Fatalf("convert: %v", converted)
	}
}

func TestOrderedMap(t *testing.T) {
	got, err := OrderedMap(String, Int32)(compound("b", nbt.Int(1), "a", nbt.Int(2), "b", nbt.Int(3)), nil)
	want := []Entry[string, int32]{{"b", 3}, {"a", 2}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v %v", got, err)
	}
}

type kind int32

func kindByName(name string) (kind, bool) {
	switch name {
	case "constant", "minecraft:constant":
		return 0, true
	case "linear", "minecraft:linear":
		return 1, true
	}
	return 0, false
}

func TestTaggedAndFirstOf(t *testing.T) {
	k, err := Tagged(compound("type", nbt.String("minecraft:linear"), "base", nbt.Int(1)), nil, "type", Registry(kindByName))
	if err != nil || k != 1 {
		t.Fatalf("tagged: %v %v", k, err)
	}
	if _, err := Tagged(compound("base", nbt.Int(1)), nil, "type", Registry(kindByName)); err == nil {
		t.Fatal("missing tag")
	}
	if _, err := Tagged(compound("type", nbt.String("cubic")), nil, "type", Registry(kindByName)); err == nil {
		t.Fatal("unknown tag")
	}
	dec := FirstOf(
		Variant[string]{"int", MapDecoder(Int32, func(int32) string { return "int" })},
		Variant[string]{"string", String},
	)
	if v, _ := dec(nbt.Int(1), nil); v != "int" {
		t.Fatal(v)
	}
	if v, _ := dec(nbt.String("s"), nil); v != "s" {
		t.Fatal(v)
	}
	var none *NoVariantError
	if _, err := dec(nbt.Float(1), nil); !errors.As(err, &none) || len(none.Errors) != 2 {
		t.Fatalf("no variant: %v", err)
	}
}

type fakeCtx map[string][]core.Identifier

func (c fakeCtx) IdentifierToProtocolID(registry string, key core.Identifier) (uint32, bool) {
	for i, k := range c[registry] {
		if k == key {
			return uint32(i), true
		}
	}
	return 0, false
}

func TestResolvable(t *testing.T) {
	ctx := fakeCtx{"enchantment": {core.MinecraftID("sharpness"), core.MinecraftID("smite")}}
	dec := Resolvable("enchantment")
	if id, err := dec(nbt.String("minecraft:smite"), ctx); err != nil || id != 1 {
		t.Fatalf("got %v %v", id, err)
	}
	if _, err := dec(nbt.String("minecraft:mending"), ctx); err == nil {
		t.Fatal("unknown entry")
	}
	if _, err := dec(nbt.String("minecraft:smite"), nil); err == nil {
		t.Fatal("no ctx")
	}
}

func TestUUID(t *testing.T) {
	want := core.UUID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	got, err := UUID(nbt.IntArray{0x01020304, 0x05060708, 0x090a0b0c, 0x0d0e0f10}, nil)
	if err != nil || got != want {
		t.Fatalf("got %v %v", got, err)
	}
	if _, err := UUID(nbt.IntArray{-1, 0, 0, 0}, nil); err == nil {
		t.Fatal("negative part should be out of range")
	}
	if _, err := Uint64(nbt.Long(-1), nil); err == nil {
		t.Fatal("negative uint64")
	}
}
