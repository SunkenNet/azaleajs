package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundRecipeBookSettings struct {
	BookSettings RecipeBookSettings
}

func (*ClientboundRecipeBookSettings) ID() int32 { return packetid.PlayClientboundRecipeBookSettings }

func (*ClientboundRecipeBookSettings) clientboundPacket() {}

func (p *ClientboundRecipeBookSettings) Read(r *buf.Reader) {
	p.BookSettings = ReadRecipeBookSettings(r)
}

func (p *ClientboundRecipeBookSettings) Write(w *buf.Writer) {
	WriteRecipeBookSettings(w, p.BookSettings)
}

type RecipeBookSettings struct {
	GuiOpen                        bool
	FilteringCraftable             bool
	FurnaceGuiOpen                 bool
	FurnaceFilteringCraftable      bool
	BlastFurnaceGuiOpen            bool
	BlastFurnaceFilteringCraftable bool
	SmokerGuiOpen                  bool
	SmokerFilteringCraftable       bool
}

func ReadRecipeBookSettings(r *buf.Reader) RecipeBookSettings {
	return RecipeBookSettings{
		GuiOpen:                        r.Bool(),
		FilteringCraftable:             r.Bool(),
		FurnaceGuiOpen:                 r.Bool(),
		FurnaceFilteringCraftable:      r.Bool(),
		BlastFurnaceGuiOpen:            r.Bool(),
		BlastFurnaceFilteringCraftable: r.Bool(),
		SmokerGuiOpen:                  r.Bool(),
		SmokerFilteringCraftable:       r.Bool(),
	}
}

func WriteRecipeBookSettings(w *buf.Writer, v RecipeBookSettings) {
	w.Bool(v.GuiOpen)
	w.Bool(v.FilteringCraftable)
	w.Bool(v.FurnaceGuiOpen)
	w.Bool(v.FurnaceFilteringCraftable)
	w.Bool(v.BlastFurnaceGuiOpen)
	w.Bool(v.BlastFurnaceFilteringCraftable)
	w.Bool(v.SmokerGuiOpen)
	w.Bool(v.SmokerFilteringCraftable)
}
