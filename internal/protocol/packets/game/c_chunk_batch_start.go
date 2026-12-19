package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundChunkBatchStart struct {
}

func (*ClientboundChunkBatchStart) ID() int32 { return packetid.PlayClientboundChunkBatchStart }

func (*ClientboundChunkBatchStart) clientboundPacket() {}

func (*ClientboundChunkBatchStart) Read(*buf.Reader) {}

func (*ClientboundChunkBatchStart) Write(*buf.Writer) {}
