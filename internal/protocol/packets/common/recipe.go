package common

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/item"
	"azaleajs/internal/registry"
	"azaleajs/internal/registry/data"
)

type RecipeDisplayData interface{ isRecipeDisplayData() }

type RecipeDisplayDataShapeless struct {
	Value ShapelessCraftingRecipeDisplay
}

type RecipeDisplayDataShaped struct {
	Value ShapedCraftingRecipeDisplay
}

type RecipeDisplayDataFurnace struct {
	Value FurnaceRecipeDisplay
}

type RecipeDisplayDataStonecutter struct {
	Value StonecutterRecipeDisplay
}

type RecipeDisplayDataSmithing struct {
	Value SmithingRecipeDisplay
}

func (RecipeDisplayDataShapeless) isRecipeDisplayData()   {}
func (RecipeDisplayDataShaped) isRecipeDisplayData()      {}
func (RecipeDisplayDataFurnace) isRecipeDisplayData()     {}
func (RecipeDisplayDataStonecutter) isRecipeDisplayData() {}
func (RecipeDisplayDataSmithing) isRecipeDisplayData()    {}

func ReadRecipeDisplayData(r *buf.Reader) RecipeDisplayData {
	switch r.VarU32() {
	case 1:
		return RecipeDisplayDataShaped{Value: ReadShapedCraftingRecipeDisplay(r)}
	case 2:
		return RecipeDisplayDataFurnace{Value: ReadFurnaceRecipeDisplay(r)}
	case 3:
		return RecipeDisplayDataStonecutter{Value: ReadStonecutterRecipeDisplay(r)}
	case 4:
		return RecipeDisplayDataSmithing{Value: ReadSmithingRecipeDisplay(r)}
	}
	return RecipeDisplayDataShapeless{Value: ReadShapelessCraftingRecipeDisplay(r)}
}

func WriteRecipeDisplayData(w *buf.Writer, v RecipeDisplayData) {
	switch v := v.(type) {
	case RecipeDisplayDataShapeless:
		w.VarU32(0)
		WriteShapelessCraftingRecipeDisplay(w, v.Value)
	case RecipeDisplayDataShaped:
		w.VarU32(1)
		WriteShapedCraftingRecipeDisplay(w, v.Value)
	case RecipeDisplayDataFurnace:
		w.VarU32(2)
		WriteFurnaceRecipeDisplay(w, v.Value)
	case RecipeDisplayDataStonecutter:
		w.VarU32(3)
		WriteStonecutterRecipeDisplay(w, v.Value)
	case RecipeDisplayDataSmithing:
		w.VarU32(4)
		WriteSmithingRecipeDisplay(w, v.Value)
	default:
		w.Failf("unknown RecipeDisplayData variant %T", v)
	}
}

type ShapelessCraftingRecipeDisplay struct {
	Ingredients     []SlotDisplayData
	Result          SlotDisplayData
	CraftingStation SlotDisplayData
}

func ReadShapelessCraftingRecipeDisplay(r *buf.Reader) ShapelessCraftingRecipeDisplay {
	return ShapelessCraftingRecipeDisplay{
		Ingredients:     buf.List(r, ReadSlotDisplayData),
		Result:          ReadSlotDisplayData(r),
		CraftingStation: ReadSlotDisplayData(r),
	}
}

func WriteShapelessCraftingRecipeDisplay(w *buf.Writer, v ShapelessCraftingRecipeDisplay) {
	buf.WriteList(w, v.Ingredients, WriteSlotDisplayData)
	WriteSlotDisplayData(w, v.Result)
	WriteSlotDisplayData(w, v.CraftingStation)
}

type ShapedCraftingRecipeDisplay struct {
	Width           uint32
	Height          uint32
	Ingredients     []SlotDisplayData
	Result          SlotDisplayData
	CraftingStation SlotDisplayData
}

func ReadShapedCraftingRecipeDisplay(r *buf.Reader) ShapedCraftingRecipeDisplay {
	return ShapedCraftingRecipeDisplay{
		Width:           r.VarU32(),
		Height:          r.VarU32(),
		Ingredients:     buf.List(r, ReadSlotDisplayData),
		Result:          ReadSlotDisplayData(r),
		CraftingStation: ReadSlotDisplayData(r),
	}
}

func WriteShapedCraftingRecipeDisplay(w *buf.Writer, v ShapedCraftingRecipeDisplay) {
	w.VarU32(v.Width)
	w.VarU32(v.Height)
	buf.WriteList(w, v.Ingredients, WriteSlotDisplayData)
	WriteSlotDisplayData(w, v.Result)
	WriteSlotDisplayData(w, v.CraftingStation)
}

type FurnaceRecipeDisplay struct {
	Ingredient      SlotDisplayData
	Fuel            SlotDisplayData
	Result          SlotDisplayData
	CraftingStation SlotDisplayData
	Duration        uint32
	Experience      float32
}

func ReadFurnaceRecipeDisplay(r *buf.Reader) FurnaceRecipeDisplay {
	return FurnaceRecipeDisplay{
		Ingredient:      ReadSlotDisplayData(r),
		Fuel:            ReadSlotDisplayData(r),
		Result:          ReadSlotDisplayData(r),
		CraftingStation: ReadSlotDisplayData(r),
		Duration:        r.VarU32(),
		Experience:      r.F32(),
	}
}

func WriteFurnaceRecipeDisplay(w *buf.Writer, v FurnaceRecipeDisplay) {
	WriteSlotDisplayData(w, v.Ingredient)
	WriteSlotDisplayData(w, v.Fuel)
	WriteSlotDisplayData(w, v.Result)
	WriteSlotDisplayData(w, v.CraftingStation)
	w.VarU32(v.Duration)
	w.F32(v.Experience)
}

type StonecutterRecipeDisplay struct {
	Input           SlotDisplayData
	Result          SlotDisplayData
	CraftingStation SlotDisplayData
}

func ReadStonecutterRecipeDisplay(r *buf.Reader) StonecutterRecipeDisplay {
	return StonecutterRecipeDisplay{
		Input:           ReadSlotDisplayData(r),
		Result:          ReadSlotDisplayData(r),
		CraftingStation: ReadSlotDisplayData(r),
	}
}

func WriteStonecutterRecipeDisplay(w *buf.Writer, v StonecutterRecipeDisplay) {
	WriteSlotDisplayData(w, v.Input)
	WriteSlotDisplayData(w, v.Result)
	WriteSlotDisplayData(w, v.CraftingStation)
}

type SmithingRecipeDisplay struct {
	Template        SlotDisplayData
	Base            SlotDisplayData
	Addition        SlotDisplayData
	Result          SlotDisplayData
	CraftingStation SlotDisplayData
}

func ReadSmithingRecipeDisplay(r *buf.Reader) SmithingRecipeDisplay {
	return SmithingRecipeDisplay{
		Template:        ReadSlotDisplayData(r),
		Base:            ReadSlotDisplayData(r),
		Addition:        ReadSlotDisplayData(r),
		Result:          ReadSlotDisplayData(r),
		CraftingStation: ReadSlotDisplayData(r),
	}
}

func WriteSmithingRecipeDisplay(w *buf.Writer, v SmithingRecipeDisplay) {
	WriteSlotDisplayData(w, v.Template)
	WriteSlotDisplayData(w, v.Base)
	WriteSlotDisplayData(w, v.Addition)
	WriteSlotDisplayData(w, v.Result)
	WriteSlotDisplayData(w, v.CraftingStation)
}

type Ingredient struct {
	Allowed registry.HolderSet[registry.ItemKind]
}

func ReadIngredient(r *buf.Reader) Ingredient {
	return Ingredient{
		Allowed: registry.ReadRegistryHolderSet[registry.ItemKind](r),
	}
}

func WriteIngredient(w *buf.Writer, v Ingredient) {
	registry.WriteRegistryHolderSet(w, v.Allowed)
}

type SlotDisplayData interface{ isSlotDisplayData() }

type SlotDisplayDataEmpty struct{}

type SlotDisplayDataAnyFuel struct{}

type SlotDisplayDataWithAnyPotion struct {
	Value WithAnyPotionSlotDisplay
}

type SlotDisplayDataOnlyWithComponent struct {
	Value OnlyWithComponentSlotDisplay
}

type SlotDisplayDataItem struct {
	Value ItemSlotDisplay
}

type SlotDisplayDataItemStack struct {
	Value ItemStackSlotDisplay
}

type SlotDisplayDataTag struct {
	Value TagSlotDisplay
}

type SlotDisplayDataDyed struct {
	Value DyedSlotDemo
}

type SlotDisplayDataSmithingTrim struct {
	Value SmithingTrimDemoSlotDisplay
}

type SlotDisplayDataWithRemainder struct {
	Value WithRemainderSlotDisplay
}

type SlotDisplayDataComposite struct {
	Value CompositeSlotDisplay
}

func (SlotDisplayDataEmpty) isSlotDisplayData()             {}
func (SlotDisplayDataAnyFuel) isSlotDisplayData()           {}
func (SlotDisplayDataWithAnyPotion) isSlotDisplayData()     {}
func (SlotDisplayDataOnlyWithComponent) isSlotDisplayData() {}
func (SlotDisplayDataItem) isSlotDisplayData()              {}
func (SlotDisplayDataItemStack) isSlotDisplayData()         {}
func (SlotDisplayDataTag) isSlotDisplayData()               {}
func (SlotDisplayDataDyed) isSlotDisplayData()              {}
func (SlotDisplayDataSmithingTrim) isSlotDisplayData()      {}
func (SlotDisplayDataWithRemainder) isSlotDisplayData()     {}
func (SlotDisplayDataComposite) isSlotDisplayData()         {}

func ReadSlotDisplayData(r *buf.Reader) SlotDisplayData {
	switch r.VarU32() {
	case 1:
		return SlotDisplayDataAnyFuel{}
	case 2:
		return SlotDisplayDataWithAnyPotion{Value: WithAnyPotionSlotDisplay{Contents: ReadSlotDisplayData(r)}}
	case 3:
		return SlotDisplayDataOnlyWithComponent{Value: ReadOnlyWithComponentSlotDisplay(r)}
	case 4:
		return SlotDisplayDataItem{Value: ItemSlotDisplay{Item: registry.Read[registry.ItemKind](r)}}
	case 5:
		return SlotDisplayDataItemStack{Value: ItemStackSlotDisplay{Stack: item.ReadTemplateStack(r)}}
	case 6:
		return SlotDisplayDataTag{Value: TagSlotDisplay{Tag: registry.ReadRegistryHolderSet[registry.ItemKind](r)}}
	case 7:
		return SlotDisplayDataDyed{Value: ReadDyedSlotDemo(r)}
	case 8:
		return SlotDisplayDataSmithingTrim{Value: ReadSmithingTrimDemoSlotDisplay(r)}
	case 9:
		return SlotDisplayDataWithRemainder{Value: ReadWithRemainderSlotDisplay(r)}
	case 10:
		return SlotDisplayDataComposite{Value: CompositeSlotDisplay{Contents: buf.List(r, ReadSlotDisplayData)}}
	}
	return SlotDisplayDataEmpty{}
}

func WriteSlotDisplayData(w *buf.Writer, v SlotDisplayData) {
	switch v := v.(type) {
	case SlotDisplayDataEmpty:
		w.VarU32(0)
	case SlotDisplayDataAnyFuel:
		w.VarU32(1)
	case SlotDisplayDataWithAnyPotion:
		w.VarU32(2)
		WriteSlotDisplayData(w, v.Value.Contents)
	case SlotDisplayDataOnlyWithComponent:
		w.VarU32(3)
		WriteOnlyWithComponentSlotDisplay(w, v.Value)
	case SlotDisplayDataItem:
		w.VarU32(4)
		registry.Write[registry.ItemKind](w, v.Value.Item)
	case SlotDisplayDataItemStack:
		w.VarU32(5)
		item.WriteTemplateStack(w, v.Value.Stack)
	case SlotDisplayDataTag:
		w.VarU32(6)
		registry.WriteRegistryHolderSet(w, v.Value.Tag)
	case SlotDisplayDataDyed:
		w.VarU32(7)
		WriteDyedSlotDemo(w, v.Value)
	case SlotDisplayDataSmithingTrim:
		w.VarU32(8)
		WriteSmithingTrimDemoSlotDisplay(w, v.Value)
	case SlotDisplayDataWithRemainder:
		w.VarU32(9)
		WriteWithRemainderSlotDisplay(w, v.Value)
	case SlotDisplayDataComposite:
		w.VarU32(10)
		buf.WriteList(w, v.Value.Contents, WriteSlotDisplayData)
	default:
		w.Failf("unknown SlotDisplayData variant %T", v)
	}
}

type WithAnyPotionSlotDisplay struct {
	Contents SlotDisplayData
}

type OnlyWithComponentSlotDisplay struct {
	Contents  SlotDisplayData
	Component registry.DataComponentKind
}

func ReadOnlyWithComponentSlotDisplay(r *buf.Reader) OnlyWithComponentSlotDisplay {
	return OnlyWithComponentSlotDisplay{
		Contents:  ReadSlotDisplayData(r),
		Component: registry.Read[registry.DataComponentKind](r),
	}
}

func WriteOnlyWithComponentSlotDisplay(w *buf.Writer, v OnlyWithComponentSlotDisplay) {
	WriteSlotDisplayData(w, v.Contents)
	registry.Write[registry.DataComponentKind](w, v.Component)
}

type ItemSlotDisplay struct {
	Item registry.ItemKind
}

type ItemStackSlotDisplay struct {
	Stack item.ItemStack
}

type DyedSlotDemo struct {
	Dye    SlotDisplayData
	Target SlotDisplayData
}

func ReadDyedSlotDemo(r *buf.Reader) DyedSlotDemo {
	return DyedSlotDemo{
		Dye:    ReadSlotDisplayData(r),
		Target: ReadSlotDisplayData(r),
	}
}

func WriteDyedSlotDemo(w *buf.Writer, v DyedSlotDemo) {
	WriteSlotDisplayData(w, v.Dye)
	WriteSlotDisplayData(w, v.Target)
}

type TagSlotDisplay struct {
	Tag registry.HolderSet[registry.ItemKind]
}

type SmithingTrimDemoSlotDisplay struct {
	Base     SlotDisplayData
	Material SlotDisplayData
	Pattern  data.TrimPattern
}

func ReadSmithingTrimDemoSlotDisplay(r *buf.Reader) SmithingTrimDemoSlotDisplay {
	return SmithingTrimDemoSlotDisplay{
		Base:     ReadSlotDisplayData(r),
		Material: ReadSlotDisplayData(r),
		Pattern:  data.Read[data.TrimPattern](r),
	}
}

func WriteSmithingTrimDemoSlotDisplay(w *buf.Writer, v SmithingTrimDemoSlotDisplay) {
	WriteSlotDisplayData(w, v.Base)
	WriteSlotDisplayData(w, v.Material)
	data.Write[data.TrimPattern](w, v.Pattern)
}

type WithRemainderSlotDisplay struct {
	Input     SlotDisplayData
	Remainder SlotDisplayData
}

func ReadWithRemainderSlotDisplay(r *buf.Reader) WithRemainderSlotDisplay {
	return WithRemainderSlotDisplay{
		Input:     ReadSlotDisplayData(r),
		Remainder: ReadSlotDisplayData(r),
	}
}

func WriteWithRemainderSlotDisplay(w *buf.Writer, v WithRemainderSlotDisplay) {
	WriteSlotDisplayData(w, v.Input)
	WriteSlotDisplayData(w, v.Remainder)
}

type CompositeSlotDisplay struct {
	Contents []SlotDisplayData
}
