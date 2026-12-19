package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundRecipeBookRemove struct {
	Recipes []uint32
}

func (*ClientboundRecipeBookRemove) ID() int32 { return packetid.PlayClientboundRecipeBookRemove }

func (*ClientboundRecipeBookRemove) clientboundPacket() {}

func (p *ClientboundRecipeBookRemove) Read(r *buf.Reader) {
	p.Recipes = buf.List(r, (*buf.Reader).VarU32)
}

func (p *ClientboundRecipeBookRemove) Write(w *buf.Writer) {
	buf.WriteList(w, p.Recipes, (*buf.Writer).VarU32)
}
