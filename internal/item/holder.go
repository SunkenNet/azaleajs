package item

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/registry/data"
)

// DataHolder is azalea's Holder over a data-driven registry: an entry the
// server sent, or a value given inline when Direct is set.
type DataHolder[R data.Kind, D any] struct {
	Reference R
	Direct    *D
}

// ReadDataHolder reads a VarInt that is 0 for an inline value and otherwise
// the entry's protocol id plus one.
func ReadDataHolder[R data.Kind, D any](r *buf.Reader, readDirect func(*buf.Reader) D) DataHolder[R, D] {
	id := r.VarU32()
	if r.Err() != nil {
		return DataHolder[R, D]{}
	}
	if id == 0 {
		v := readDirect(r)
		return DataHolder[R, D]{Direct: &v}
	}
	return DataHolder[R, D]{Reference: R(id - 1)}
}

func WriteDataHolder[R data.Kind, D any](w *buf.Writer, h DataHolder[R, D], writeDirect func(*buf.Writer, D)) {
	if h.Direct == nil {
		w.VarU32(uint32(h.Reference) + 1)
		return
	}
	w.VarU32(0)
	writeDirect(w, *h.Direct)
}

// EnchantmentLevel is one entry of an enchantment map. Levels start at 1.
type EnchantmentLevel struct {
	Enchantment data.Enchantment
	Level       int32
}

// EnchantmentLevels is azalea's HashMap<Enchantment, i32> with VarInt levels,
// kept in wire order.
type EnchantmentLevels []EnchantmentLevel

// Level is the level of e, or 0.
func (l EnchantmentLevels) Level(e data.Enchantment) int32 {
	for _, entry := range l {
		if entry.Enchantment == e {
			return entry.Level
		}
	}
	return 0
}

func ReadEnchantmentLevels(r *buf.Reader) EnchantmentLevels {
	return buf.List(r, func(r *buf.Reader) EnchantmentLevel {
		return EnchantmentLevel{Enchantment: data.Read[data.Enchantment](r), Level: r.VarInt()}
	})
}

func WriteEnchantmentLevels(w *buf.Writer, l EnchantmentLevels) {
	buf.WriteList(w, l, func(w *buf.Writer, e EnchantmentLevel) {
		data.Write(w, e.Enchantment)
		w.VarInt(e.Level)
	})
}

// StringPair is one entry of a string map, kept in wire order.
type StringPair struct{ Key, Value string }

func readStringPairs(r *buf.Reader) []StringPair {
	return buf.List(r, func(r *buf.Reader) StringPair { return StringPair{r.Text(), r.Text()} })
}

func writeStringPairs(w *buf.Writer, pairs []StringPair) {
	buf.WriteList(w, pairs, func(w *buf.Writer, p StringPair) {
		w.Text(p.Key)
		w.Text(p.Value)
	})
}

func readIdentifierOption(r *buf.Reader) *core.Identifier { return buf.Option(r, core.ReadIdentifier) }

func writeIdentifierOption(w *buf.Writer, id *core.Identifier) {
	buf.WriteOption(w, id, core.WriteIdentifier)
}

func readI32List(r *buf.Reader) []int32 { return buf.List(r, (*buf.Reader).I32) }

func writeI32List(w *buf.Writer, v []int32) { buf.WriteList(w, v, (*buf.Writer).I32) }
