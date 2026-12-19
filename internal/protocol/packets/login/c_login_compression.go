package login

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundLoginCompression struct {
	CompressionThreshold int32
}

func (*ClientboundLoginCompression) ID() int32 { return packetid.LoginClientboundLoginCompression }

func (*ClientboundLoginCompression) clientboundPacket() {}

func (p *ClientboundLoginCompression) Read(r *buf.Reader) {
	p.CompressionThreshold = r.VarInt()
}

func (p *ClientboundLoginCompression) Write(w *buf.Writer) {
	w.VarInt(p.CompressionThreshold)
}
