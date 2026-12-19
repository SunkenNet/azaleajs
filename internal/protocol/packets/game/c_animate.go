package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundAnimate struct {
	EntityID core.MinecraftEntityID
	Action   AnimationAction
}

func (*ClientboundAnimate) ID() int32 { return packetid.PlayClientboundAnimate }

func (*ClientboundAnimate) clientboundPacket() {}

func (p *ClientboundAnimate) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
	p.Action = common.ReadEnum[AnimationAction](r, 6)
}

func (p *ClientboundAnimate) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
	w.VarU32(uint32(p.Action))
}

type AnimationAction int32

const (
	AnimationActionSwingMainHand AnimationAction = iota
	AnimationActionHurt
	AnimationActionWakeUp
	AnimationActionSwingOffHand
	AnimationActionCriticalHit
	AnimationActionMagicCriticalHit
)
