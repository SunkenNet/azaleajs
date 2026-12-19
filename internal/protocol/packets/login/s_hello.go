package login

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundHello struct {
	Name      string
	ProfileID core.UUID
}

func (*ServerboundHello) ID() int32 { return packetid.LoginServerboundHello }

func (*ServerboundHello) serverboundPacket() {}

func (p *ServerboundHello) Read(r *buf.Reader) {
	p.Name = r.LimitedText(16)
	p.ProfileID = core.ReadUUID(r)
}

func (p *ServerboundHello) Write(w *buf.Writer) {
	w.LimitedText(p.Name, 16)
	core.WriteUUID(w, p.ProfileID)
}
