package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundTabList struct {
	Header chat.FormattedText
	Footer chat.FormattedText
}

func (*ClientboundTabList) ID() int32 { return packetid.PlayClientboundTabList }

func (*ClientboundTabList) clientboundPacket() {}

func (p *ClientboundTabList) Read(r *buf.Reader) {
	p.Header = chat.Read(r)
	p.Footer = chat.Read(r)
}

func (p *ClientboundTabList) Write(w *buf.Writer) {
	chat.Write(w, p.Header)
	chat.Write(w, p.Footer)
}
