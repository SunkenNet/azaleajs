package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundChunkBatchReceived struct {
	DesiredChunksPerTick float32
}

func (*ServerboundChunkBatchReceived) ID() int32 { return packetid.PlayServerboundChunkBatchReceived }

func (*ServerboundChunkBatchReceived) serverboundPacket() {}

func (p *ServerboundChunkBatchReceived) Read(r *buf.Reader) {
	p.DesiredChunksPerTick = r.F32()
}

func (p *ServerboundChunkBatchReceived) Write(w *buf.Writer) {
	w.F32(p.DesiredChunksPerTick)
}
