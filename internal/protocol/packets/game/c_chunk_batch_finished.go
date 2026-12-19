package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundChunkBatchFinished struct {
	BatchSize uint32
}

func (*ClientboundChunkBatchFinished) ID() int32 { return packetid.PlayClientboundChunkBatchFinished }

func (*ClientboundChunkBatchFinished) clientboundPacket() {}

func (p *ClientboundChunkBatchFinished) Read(r *buf.Reader) {
	p.BatchSize = r.VarU32()
}

func (p *ClientboundChunkBatchFinished) Write(w *buf.Writer) {
	w.VarU32(p.BatchSize)
}
