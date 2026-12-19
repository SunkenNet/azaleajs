package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ServerboundRecipeBookChangeSettings struct {
	BookType    RecipeBookType
	IsOpen      bool
	IsFiltering bool
}

func (*ServerboundRecipeBookChangeSettings) ID() int32 {
	return packetid.PlayServerboundRecipeBookChangeSettings
}

func (*ServerboundRecipeBookChangeSettings) serverboundPacket() {}

func (p *ServerboundRecipeBookChangeSettings) Read(r *buf.Reader) {
	p.BookType = common.ReadEnum[RecipeBookType](r, 4)
	p.IsOpen = r.Bool()
	p.IsFiltering = r.Bool()
}

func (p *ServerboundRecipeBookChangeSettings) Write(w *buf.Writer) {
	w.VarU32(uint32(p.BookType))
	w.Bool(p.IsOpen)
	w.Bool(p.IsFiltering)
}

type RecipeBookType int32

const (
	RecipeBookTypeCrafting RecipeBookType = iota
	RecipeBookTypeFurnace
	RecipeBookTypeBlastFurnace
	RecipeBookTypeSmoker
)
