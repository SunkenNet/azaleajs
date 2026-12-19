package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundMoveEntityPos struct {
	EntityID   core.MinecraftEntityID
	Properties MoveEntityProperties
	Delta      VecDelta
}

func (*ClientboundMoveEntityPos) ID() int32 { return packetid.PlayClientboundMoveEntityPos }

func (*ClientboundMoveEntityPos) clientboundPacket() {}

func (p *ClientboundMoveEntityPos) Read(r *buf.Reader) {
	p.EntityID, p.Properties, p.Delta = readMoveEntity(r)
}

func (p *ClientboundMoveEntityPos) Write(w *buf.Writer) {
	writeMoveEntity(w, p.EntityID, p.Properties, p.Delta)
}
