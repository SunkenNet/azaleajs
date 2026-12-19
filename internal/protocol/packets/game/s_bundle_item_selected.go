package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundBundleItemSelected struct {
	SlotID            int32
	SelectedItemIndex uint32
}

func (*ServerboundBundleItemSelected) ID() int32 { return packetid.PlayServerboundBundleItemSelected }

func (*ServerboundBundleItemSelected) serverboundPacket() {}

func (p *ServerboundBundleItemSelected) Read(r *buf.Reader) {
	p.SlotID = r.VarInt()
	p.SelectedItemIndex = r.VarU32()
}

func (p *ServerboundBundleItemSelected) Write(w *buf.Writer) {
	w.VarInt(p.SlotID)
	w.VarU32(p.SelectedItemIndex)
}
