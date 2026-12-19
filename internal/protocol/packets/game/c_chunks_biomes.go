package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundChunksBiomes struct {
	ChunkBiomeData []ChunkBiomeData
}

func (*ClientboundChunksBiomes) ID() int32 { return packetid.PlayClientboundChunksBiomes }

func (*ClientboundChunksBiomes) clientboundPacket() {}

func (p *ClientboundChunksBiomes) Read(r *buf.Reader) {
	p.ChunkBiomeData = buf.List(r, ReadChunkBiomeData)
}

func (p *ClientboundChunksBiomes) Write(w *buf.Writer) {
	buf.WriteList(w, p.ChunkBiomeData, WriteChunkBiomeData)
}

type ChunkBiomeData struct {
	Pos    core.ChunkPos
	Buffer []byte
}

func ReadChunkBiomeData(r *buf.Reader) ChunkBiomeData {
	return ChunkBiomeData{
		Pos:    core.ReadChunkPos(r),
		Buffer: r.ByteArray(),
	}
}

func WriteChunkBiomeData(w *buf.Writer, v ChunkBiomeData) {
	core.WriteChunkPos(w, v.Pos)
	w.ByteArray(v.Buffer)
}
