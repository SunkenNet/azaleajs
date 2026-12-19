package item

import (
	"bytes"
	"reflect"
	"testing"

	"azaleajs/internal/buf"
	"azaleajs/internal/nbt"
	"azaleajs/internal/registry"
)

func TestBlockPredicateAlwaysWritesItsMatchers(t *testing.T) {
	w := newWriter()
	WriteBlockPredicate(w, BlockPredicate{})
	if want := []byte{0, 0, 0, 0, 0}; !bytes.Equal(w.B, want) {
		t.Fatalf("an empty predicate wrote % x, want % x", w.B, want)
	}

	damage := registry.DataComponentKindDamage
	durability := nbt.Compound{{Name: "durability", Value: nbt.Compound{{Name: "min", Value: nbt.Int(1)}}}}
	p := BlockPredicate{
		Blocks:     ptr(registry.DirectHolderSet(registry.BlockKindStone)),
		Components: []Component{Damage{0}},
		Predicates: []ComponentPredicate{{Type: 1, Value: durability}, {AnyValueOf: &damage, Value: nbt.Compound{}}},
	}
	if back := roundTrip(t, p, WriteBlockPredicate, ReadBlockPredicate); !reflect.DeepEqual(back, p) {
		t.Fatalf("read back %+v, want %+v", back, p)
	}
}

func TestUntrustedItemStackDelimitsEachComponent(t *testing.T) {
	stack := NewItemStack(registry.ItemKindDiamondSword, 1).WithComponent(Damage{5})
	kind := newWriter()
	registry.Write(kind, registry.ItemKindDiamondSword)
	want := append(append([]byte{1}, kind.B...), 1, 0, byte(registry.DataComponentKindDamage), 1, 5)

	w := newWriter()
	WriteUntrustedItemStack(w, stack)
	if !bytes.Equal(w.B, want) {
		t.Fatalf("wrote % x, want % x", w.B, want)
	}
	back := roundTrip(t, stack, WriteUntrustedItemStack, ReadUntrustedItemStack)
	if !back.Components.Equal(stack.Components) || back.Kind != stack.Kind || back.Count != 1 {
		t.Fatalf("read back %+v, want %+v", back, stack)
	}

	r := buf.NewReader(append(want[:len(want)-2], 2, 5, 0))
	if ReadUntrustedItemStack(r); r.Err() == nil {
		t.Fatal("a component shorter than its length read without error")
	}
}
