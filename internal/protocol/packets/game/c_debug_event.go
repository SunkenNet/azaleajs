package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundDebugEvent struct {
	Event common.DebugSubscriptionEvent
}

func (*ClientboundDebugEvent) ID() int32 { return packetid.PlayClientboundDebugEvent }

func (*ClientboundDebugEvent) clientboundPacket() {}

func (p *ClientboundDebugEvent) Read(r *buf.Reader) {
	p.Event = common.ReadDebugSubscriptionEvent(r)
}

func (p *ClientboundDebugEvent) Write(w *buf.Writer) {
	common.WriteDebugSubscriptionEvent(w, p.Event)
}
