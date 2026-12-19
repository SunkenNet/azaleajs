package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetChunkCacheRadius struct {
	Radius uint32
}

func (*ClientboundSetChunkCacheRadius) ID() int32 { return packetid.PlayClientboundSetChunkCacheRadius }

func (*ClientboundSetChunkCacheRadius) clientboundPacket() {}

func (p *ClientboundSetChunkCacheRadius) Read(r *buf.Reader) {
	p.Radius = r.VarU32()
}

func (p *ClientboundSetChunkCacheRadius) Write(w *buf.Writer) {
	w.VarU32(p.Radius)
}
