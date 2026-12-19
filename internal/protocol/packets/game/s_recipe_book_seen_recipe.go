package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

// ServerboundRecipeBookSeenRecipe names the recipe by its display id, as
// vanilla 26.3 does, not by azalea's identifier.
type ServerboundRecipeBookSeenRecipe struct {
	Recipe uint32
}

func (*ServerboundRecipeBookSeenRecipe) ID() int32 {
	return packetid.PlayServerboundRecipeBookSeenRecipe
}

func (*ServerboundRecipeBookSeenRecipe) serverboundPacket() {}

func (p *ServerboundRecipeBookSeenRecipe) Read(r *buf.Reader) {
	p.Recipe = r.VarU32()
}

func (p *ServerboundRecipeBookSeenRecipe) Write(w *buf.Writer) {
	w.VarU32(p.Recipe)
}
