package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/registry"
)

type ClientboundRecipeBookAdd struct {
	Entries []Entry
	Replace bool
}

func (*ClientboundRecipeBookAdd) ID() int32 { return packetid.PlayClientboundRecipeBookAdd }

func (*ClientboundRecipeBookAdd) clientboundPacket() {}

func (p *ClientboundRecipeBookAdd) Read(r *buf.Reader) {
	p.Entries = buf.List(r, ReadEntry)
	p.Replace = r.Bool()
}

func (p *ClientboundRecipeBookAdd) Write(w *buf.Writer) {
	buf.WriteList(w, p.Entries, WriteEntry)
	w.Bool(p.Replace)
}

type Entry struct {
	Contents RecipeDisplayEntry
	Flags    uint8
}

func ReadEntry(r *buf.Reader) Entry {
	return Entry{
		Contents: ReadRecipeDisplayEntry(r),
		Flags:    r.U8(),
	}
}

func WriteEntry(w *buf.Writer, v Entry) {
	WriteRecipeDisplayEntry(w, v.Contents)
	w.U8(v.Flags)
}

type RecipeDisplayEntry struct {
	ID                   uint32
	Display              common.RecipeDisplayData
	Group                uint32
	Category             registry.RecipeBookCategory
	CraftingRequirements *[]common.Ingredient
}

func ReadRecipeDisplayEntry(r *buf.Reader) RecipeDisplayEntry {
	return RecipeDisplayEntry{
		ID:                   r.VarU32(),
		Display:              common.ReadRecipeDisplayData(r),
		Group:                r.VarU32(),
		Category:             registry.Read[registry.RecipeBookCategory](r),
		CraftingRequirements: buf.Option(r, func(r *buf.Reader) []common.Ingredient { return buf.List(r, common.ReadIngredient) }),
	}
}

func WriteRecipeDisplayEntry(w *buf.Writer, v RecipeDisplayEntry) {
	w.VarU32(v.ID)
	common.WriteRecipeDisplayData(w, v.Display)
	w.VarU32(v.Group)
	registry.Write[registry.RecipeBookCategory](w, v.Category)
	buf.WriteOption(w, v.CraftingRequirements, func(w *buf.Writer, v []common.Ingredient) { buf.WriteList(w, v, common.WriteIngredient) })
}
