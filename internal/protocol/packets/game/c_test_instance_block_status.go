package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundTestInstanceBlockStatus struct {
	Status chat.FormattedText
	Size   *core.Vec3
}

func (*ClientboundTestInstanceBlockStatus) ID() int32 {
	return packetid.PlayClientboundTestInstanceBlockStatus
}

func (*ClientboundTestInstanceBlockStatus) clientboundPacket() {}

func (p *ClientboundTestInstanceBlockStatus) Read(r *buf.Reader) {
	p.Status = chat.Read(r)
	p.Size = buf.Option(r, core.ReadVec3)
}

func (p *ClientboundTestInstanceBlockStatus) Write(w *buf.Writer) {
	chat.Write(w, p.Status)
	buf.WriteOption(w, p.Size, core.WriteVec3)
}
