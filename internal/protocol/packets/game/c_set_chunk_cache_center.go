package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetChunkCacheCenter struct {
	X int32
	Z int32
}

func (*ClientboundSetChunkCacheCenter) ID() int32 { return packetid.PlayClientboundSetChunkCacheCenter }

func (*ClientboundSetChunkCacheCenter) clientboundPacket() {}

func (p *ClientboundSetChunkCacheCenter) Read(r *buf.Reader) {
	p.X = r.VarInt()
	p.Z = r.VarInt()
}

func (p *ClientboundSetChunkCacheCenter) Write(w *buf.Writer) {
	w.VarInt(p.X)
	w.VarInt(p.Z)
}
