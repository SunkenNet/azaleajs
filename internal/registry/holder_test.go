package registry

import (
	"bytes"
	"errors"
	"reflect"
	"testing"

	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/core/codec"
	"azaleajs/internal/nbt"
)

func TestRegistryWire(t *testing.T) {
	w := &buf.Writer{}
	Write(w, BlockKindStone)
	Write(w, BlockKind(NumBlockKind-1))
	if !bytes.Equal(w.B[:1], []byte{1}) {
		t.Fatalf("stone wrote %x", w.B)
	}
	w.VarU32(NumBlockKind)
	w.VarInt(-1)
	r := buf.NewReader(w.B)
	got := []BlockKind{Read[BlockKind](r), Read[BlockKind](r), Read[BlockKind](r), Read[BlockKind](r)}
	want := []BlockKind{BlockKindStone, NumBlockKind - 1, BlockKindAir, BlockKindAir}
	if !reflect.DeepEqual(got, want) || r.Err() != nil || r.Len() != 0 {
		t.Fatalf("got %v, %v", got, r.Err())
	}
}

func TestOptionalRegistryWire(t *testing.T) {
	stone := BlockKindStone
	w := &buf.Writer{}
	WriteOptional[BlockKind](w, nil)
	WriteOptional(w, &stone)
	if !bytes.Equal(w.B, []byte{0, 2}) {
		t.Fatalf("wrote %x", w.B)
	}
	r := buf.NewReader(w.B)
	if v := ReadOptional[BlockKind](r); v != nil {
		t.Fatalf("none read %v", *v)
	}
	if v := ReadOptional[BlockKind](r); v == nil || *v != stone {
		t.Fatalf("stone read %v", v)
	}
	w = &buf.Writer{}
	w.VarU32(NumBlockKind + 1)
	r = buf.NewReader(w.B)
	if v := ReadOptional[BlockKind](r); v != nil || r.Err() == nil {
		t.Fatal("unknown id should fail")
	}
}

func TestCustomRegistryWire(t *testing.T) {
	stone := BlockKindStone
	values := []CustomRegistry[BlockKind, core.Identifier]{
		{Direct: &stone},
		{Custom: core.NewIdentifier("custom:block")},
	}
	w := &buf.Writer{}
	for _, v := range values {
		WriteCustomRegistry(w, v, core.WriteIdentifier)
	}
	r := buf.NewReader(w.B)
	for _, want := range values {
		got := ReadCustomRegistry[BlockKind](r, core.ReadIdentifier)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	}
	if r.Err() != nil || r.Len() != 0 {
		t.Fatal(r.Err())
	}
}

func TestHolderWire(t *testing.T) {
	holders := []Holder[SoundEvent, core.CustomSound]{
		ReferenceHolder[SoundEvent, core.CustomSound](SoundEvent(5)),
		DirectHolder[SoundEvent](core.CustomSound{SoundID: core.NewIdentifier("custom:sound")}),
	}
	w := &buf.Writer{}
	for _, h := range holders {
		WriteHolder(w, h, core.WriteCustomSound)
	}
	if w.B[0] != 6 || w.B[1] != 0 {
		t.Fatalf("wrote %x", w.B)
	}
	r := buf.NewReader(w.B)
	for _, want := range holders {
		got := ReadHolder[SoundEvent](r, core.ReadCustomSound)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	}
	if r.Err() != nil || r.Len() != 0 {
		t.Fatal(r.Err())
	}

	w = &buf.Writer{}
	w.VarU32(NumSoundEvent + 1)
	r = buf.NewReader(w.B)
	ReadHolder[SoundEvent](r, core.ReadCustomSound)
	if r.Err() == nil {
		t.Fatal("unknown holder id should fail")
	}
}

func TestHolderSetWire(t *testing.T) {
	sets := []HolderSet[BlockKind]{
		NamedHolderSet[BlockKind](core.NewIdentifier("minecraft:logs")),
		DirectHolderSet(BlockKindStone, BlockKindAir),
		{},
	}
	w := &buf.Writer{}
	for _, s := range sets {
		WriteRegistryHolderSet(w, s)
	}
	want := append([]byte{0, 14}, "minecraft:logs"...)
	want = append(want, 3, 1, 0, 1)
	if !bytes.Equal(w.B, want) {
		t.Fatalf("wrote %x, want %x", w.B, want)
	}
	r := buf.NewReader(w.B)
	for _, want := range sets {
		got := ReadRegistryHolderSet[BlockKind](r)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	}
	if r.Err() != nil || r.Len() != 0 {
		t.Fatal(r.Err())
	}
}

func TestHolderSetCodec(t *testing.T) {
	dec := DecodeRegistryHolderSet(BlockKindByName)
	cases := []struct {
		tag  nbt.Tag
		want HolderSet[BlockKind]
	}{
		{nbt.String("#minecraft:infiniburn_overworld"), NamedHolderSet[BlockKind](core.NewIdentifier("#minecraft:infiniburn_overworld"))},
		{nbt.String("stone"), NamedHolderSet[BlockKind](core.NewIdentifier("stone"))},
		{nbt.List{ElementID: nbt.StringID, Elements: []nbt.Tag{nbt.String("minecraft:stone"), nbt.String("air")}}, DirectHolderSet(BlockKindStone, BlockKindAir)},
	}
	for _, c := range cases {
		got, err := dec(c.tag, nil)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v: got %+v, %v", c.tag, got, err)
		}
	}
	if got := cases[0].want.Key; got.Namespace() != "#minecraft" || got.Path() != "infiniburn_overworld" {
		t.Errorf("tag key %q %q", got.Namespace(), got.Path())
	}
	if _, err := dec(nbt.Int(1), nil); !errors.Is(err, errInvalidHolderSet) {
		t.Errorf("int: %v", err)
	}

	single := DecodeHolderSet(codec.Int32)
	got, err := single(nbt.Int(4), nil)
	if err != nil || !reflect.DeepEqual(got, DirectHolderSet[int32](4)) {
		t.Errorf("single: %+v %v", got, err)
	}
}

func TestHolderCodec(t *testing.T) {
	dec := DecodeHolder(SoundEventByName, codec.Identifier)
	got, err := dec(nbt.String("minecraft:"+SoundEvent(3).Name()), nil)
	if err != nil || got.Direct != nil || got.Reference != 3 {
		t.Fatalf("reference: %+v %v", got, err)
	}
	got, err = dec(nbt.String("custom:sound"), nil)
	if err != nil || got.Direct == nil || *got.Direct != core.NewIdentifier("custom:sound") {
		t.Fatalf("direct: %+v %v", got, err)
	}
}

func TestHolderSetContains(t *testing.T) {
	if !Contains(DirectHolderSet(BlockKindStone), BlockKindStone) || Contains(DirectHolderSet(BlockKindStone), BlockKindAir) {
		t.Fatal("direct contains")
	}
	named := NamedHolderSet[BlockKind](core.NewIdentifier("minecraft:base_stone_overworld"))
	named.Tagged = []core.Identifier{core.NewIdentifier("minecraft:stone")}
	if !Contains(named, BlockKindStone) || Contains(named, BlockKindAir) {
		t.Fatal("named contains")
	}
}
