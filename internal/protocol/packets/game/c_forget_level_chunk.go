package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundForgetLevelChunk struct {
	Pos core.ChunkPos
}

func (*ClientboundForgetLevelChunk) ID() int32 { return packetid.PlayClientboundForgetLevelChunk }

func (*ClientboundForgetLevelChunk) clientboundPacket() {}

func (p *ClientboundForgetLevelChunk) Read(r *buf.Reader) {
	p.Pos = core.ReadChunkPos(r)
}

func (p *ClientboundForgetLevelChunk) Write(w *buf.Writer) {
	core.WriteChunkPos(w, p.Pos)
}
