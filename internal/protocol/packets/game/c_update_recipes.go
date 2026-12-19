package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/registry"
)

type ClientboundUpdateRecipes struct {
	ItemSets           []buf.Pair[core.Identifier, RecipePropertySet]
	StonecutterRecipes []SingleInputEntry
}

func (*ClientboundUpdateRecipes) ID() int32 { return packetid.PlayClientboundUpdateRecipes }

func (*ClientboundUpdateRecipes) clientboundPacket() {}

func (p *ClientboundUpdateRecipes) Read(r *buf.Reader) {
	p.ItemSets = buf.Map(r, core.ReadIdentifier, ReadRecipePropertySet)
	p.StonecutterRecipes = buf.List(r, ReadSingleInputEntry)
}

func (p *ClientboundUpdateRecipes) Write(w *buf.Writer) {
	buf.WriteMap(w, p.ItemSets, core.WriteIdentifier, WriteRecipePropertySet)
	buf.WriteList(w, p.StonecutterRecipes, WriteSingleInputEntry)
}

type SingleInputEntry struct {
	Input  common.Ingredient
	Recipe SelectableRecipe
}

func ReadSingleInputEntry(r *buf.Reader) SingleInputEntry {
	return SingleInputEntry{
		Input:  common.ReadIngredient(r),
		Recipe: SelectableRecipe{OptionDisplay: common.ReadSlotDisplayData(r)},
	}
}

func WriteSingleInputEntry(w *buf.Writer, v SingleInputEntry) {
	common.WriteIngredient(w, v.Input)
	common.WriteSlotDisplayData(w, v.Recipe.OptionDisplay)
}

type SelectableRecipe struct {
	OptionDisplay common.SlotDisplayData
}

type RecipePropertySet struct {
	Items []registry.ItemKind
}

func ReadRecipePropertySet(r *buf.Reader) RecipePropertySet {
	return RecipePropertySet{
		Items: buf.List(r, registry.Read[registry.ItemKind]),
	}
}

func WriteRecipePropertySet(w *buf.Writer, v RecipePropertySet) {
	buf.WriteList(w, v.Items, registry.Write[registry.ItemKind])
}
