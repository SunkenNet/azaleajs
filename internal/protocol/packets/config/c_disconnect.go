package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundDisconnect struct {
	Reason chat.FormattedText
}

func (*ClientboundDisconnect) ID() int32 { return packetid.ConfigurationClientboundDisconnect }

func (*ClientboundDisconnect) clientboundPacket() {}

func (p *ClientboundDisconnect) Read(r *buf.Reader) {
	p.Reason = chat.Read(r)
}

func (p *ClientboundDisconnect) Write(w *buf.Writer) {
	chat.Write(w, p.Reason)
}
