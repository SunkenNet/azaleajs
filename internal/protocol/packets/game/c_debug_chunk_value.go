package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundDebugChunkValue struct {
	ChunkPos core.ChunkPos
	Update   common.DebugSubscriptionUpdate
}

func (*ClientboundDebugChunkValue) ID() int32 { return packetid.PlayClientboundDebugChunkValue }

func (*ClientboundDebugChunkValue) clientboundPacket() {}

func (p *ClientboundDebugChunkValue) Read(r *buf.Reader) {
	p.ChunkPos = core.ReadChunkPos(r)
	p.Update = common.ReadDebugSubscriptionUpdate(r)
}

func (p *ClientboundDebugChunkValue) Write(w *buf.Writer) {
	core.WriteChunkPos(w, p.ChunkPos)
	common.WriteDebugSubscriptionUpdate(w, p.Update)
}
