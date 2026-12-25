package login

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetupCompression struct {
	CompressionThreshold int32
}

func (*ClientboundSetupCompression) ID() int32 { return packetid.LoginClientboundSetupCompression }

func (*ClientboundSetupCompression) clientboundPacket() {}

func (p *ClientboundSetupCompression) Read(r *buf.Reader) {
	p.CompressionThreshold = r.VarInt()
}

func (p *ClientboundSetupCompression) Write(w *buf.Writer) {
	w.VarInt(p.CompressionThreshold)
}
