package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

// ServerboundPlaceRecipe names the recipe by the display id the server gave
// it in recipe_book_add, as vanilla 26.3 does, not by azalea's identifier.
type ServerboundPlaceRecipe struct {
	ContainerID int32
	Recipe      uint32
	ShiftDown   bool
}

func (*ServerboundPlaceRecipe) ID() int32 { return packetid.PlayServerboundPlaceRecipe }

func (*ServerboundPlaceRecipe) serverboundPacket() {}

func (p *ServerboundPlaceRecipe) Read(r *buf.Reader) {
	p.ContainerID = r.VarInt()
	p.Recipe = r.VarU32()
	p.ShiftDown = r.Bool()
}

func (p *ServerboundPlaceRecipe) Write(w *buf.Writer) {
	w.VarInt(p.ContainerID)
	w.VarU32(p.Recipe)
	w.Bool(p.ShiftDown)
}
