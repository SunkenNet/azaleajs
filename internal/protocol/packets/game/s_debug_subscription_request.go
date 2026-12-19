package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/registry"
)

type ServerboundDebugSubscriptionRequest struct {
	Subscriptions []registry.DebugSubscription
}

func (*ServerboundDebugSubscriptionRequest) ID() int32 {
	return packetid.PlayServerboundDebugSubscriptionRequest
}

func (*ServerboundDebugSubscriptionRequest) serverboundPacket() {}

func (p *ServerboundDebugSubscriptionRequest) Read(r *buf.Reader) {
	p.Subscriptions = buf.List(r, registry.Read[registry.DebugSubscription])
}

func (p *ServerboundDebugSubscriptionRequest) Write(w *buf.Writer) {
	buf.WriteList(w, p.Subscriptions, registry.Write[registry.DebugSubscription])
}
