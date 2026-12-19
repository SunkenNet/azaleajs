package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/nbt"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/registry/data"
)

type ClientboundShowDialog struct {
	Dialog common.DataHolder[data.Dialog, *nbt.Compound]
}

func (*ClientboundShowDialog) ID() int32 { return packetid.PlayClientboundShowDialog }

func (*ClientboundShowDialog) clientboundPacket() {}

func (p *ClientboundShowDialog) Read(r *buf.Reader) {
	p.Dialog = common.ReadDataHolder[data.Dialog](r, nbt.ReadRoot)
}

func (p *ClientboundShowDialog) Write(w *buf.Writer) {
	common.WriteDataHolder(w, p.Dialog, nbt.WriteRoot)
}
