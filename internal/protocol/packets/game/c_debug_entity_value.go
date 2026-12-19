package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundDebugEntityValue struct {
	EntityID core.MinecraftEntityID
	Update   common.DebugSubscriptionUpdate
}

func (*ClientboundDebugEntityValue) ID() int32 { return packetid.PlayClientboundDebugEntityValue }

func (*ClientboundDebugEntityValue) clientboundPacket() {}

func (p *ClientboundDebugEntityValue) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
	p.Update = common.ReadDebugSubscriptionUpdate(r)
}

func (p *ClientboundDebugEntityValue) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
	common.WriteDebugSubscriptionUpdate(w, p.Update)
}
