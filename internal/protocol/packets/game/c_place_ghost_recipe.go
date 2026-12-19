package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundPlaceGhostRecipe struct {
	ContainerID int32
	Recipe      common.RecipeDisplayData
}

func (*ClientboundPlaceGhostRecipe) ID() int32 { return packetid.PlayClientboundPlaceGhostRecipe }

func (*ClientboundPlaceGhostRecipe) clientboundPacket() {}

func (p *ClientboundPlaceGhostRecipe) Read(r *buf.Reader) {
	p.ContainerID = r.VarInt()
	p.Recipe = common.ReadRecipeDisplayData(r)
}

func (p *ClientboundPlaceGhostRecipe) Write(w *buf.Writer) {
	w.VarInt(p.ContainerID)
	common.WriteRecipeDisplayData(w, p.Recipe)
}
