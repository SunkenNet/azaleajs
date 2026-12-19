package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ServerboundInteract struct {
	EntityID             core.MinecraftEntityID
	Hand                 InteractionHand
	Location             core.LpVec3
	UsingSecondaryAction bool
}

func (*ServerboundInteract) ID() int32 { return packetid.PlayServerboundInteract }

func (*ServerboundInteract) serverboundPacket() {}

func (p *ServerboundInteract) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
	p.Hand = ReadInteractionHand(r)
	p.Location = core.ReadLpVec3(r)
	p.UsingSecondaryAction = r.Bool()
}

func (p *ServerboundInteract) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
	WriteInteractionHand(w, p.Hand)
	core.WriteLpVec3(w, p.Location)
	w.Bool(p.UsingSecondaryAction)
}

type InteractionHand int32

const (
	InteractionHandMainHand InteractionHand = iota
	InteractionHandOffHand
)

func ReadInteractionHand(r *buf.Reader) InteractionHand {
	return common.ReadEnum[InteractionHand](r, 2)
}

func WriteInteractionHand(w *buf.Writer, v InteractionHand) { w.VarU32(uint32(v)) }
