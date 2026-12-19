package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/item"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSwingAnimation struct {
	EntityID  core.MinecraftEntityID
	Hand      InteractionHand
	Animation item.SwingAnimation
}

func (*ClientboundSwingAnimation) ID() int32 { return packetid.PlayClientboundSwingAnimation }

func (*ClientboundSwingAnimation) clientboundPacket() {}

func (p *ClientboundSwingAnimation) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
	p.Hand = ReadInteractionHand(r)
	p.Animation = item.ReadSwingAnimation(r)
}

func (p *ClientboundSwingAnimation) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
	WriteInteractionHand(w, p.Hand)
	item.WriteSwingAnimation(w, p.Animation)
}
