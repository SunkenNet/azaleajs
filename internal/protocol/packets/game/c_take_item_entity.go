package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundTakeItemEntity struct {
	ItemID   uint32
	PlayerID core.MinecraftEntityID
	Amount   uint32
}

func (*ClientboundTakeItemEntity) ID() int32 { return packetid.PlayClientboundTakeItemEntity }

func (*ClientboundTakeItemEntity) clientboundPacket() {}

func (p *ClientboundTakeItemEntity) Read(r *buf.Reader) {
	p.ItemID = r.VarU32()
	p.PlayerID = core.ReadMinecraftEntityIDVar(r)
	p.Amount = r.VarU32()
}

func (p *ClientboundTakeItemEntity) Write(w *buf.Writer) {
	w.VarU32(p.ItemID)
	core.WriteMinecraftEntityIDVar(w, p.PlayerID)
	w.VarU32(p.Amount)
}
