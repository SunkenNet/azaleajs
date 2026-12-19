package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundServerData struct {
	Motd      chat.FormattedText
	IconBytes *[]byte
}

func (*ClientboundServerData) ID() int32 { return packetid.PlayClientboundServerData }

func (*ClientboundServerData) clientboundPacket() {}

func (p *ClientboundServerData) Read(r *buf.Reader) {
	p.Motd = chat.Read(r)
	p.IconBytes = buf.Option(r, (*buf.Reader).ByteArray)
}

func (p *ClientboundServerData) Write(w *buf.Writer) {
	chat.Write(w, p.Motd)
	buf.WriteOption(w, p.IconBytes, (*buf.Writer).ByteArray)
}
