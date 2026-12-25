package login

import (
	"azaleajs/internal/auth"
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundLoginFinished struct {
	GameProfile auth.GameProfile
	SessionID   core.UUID
	Options     uint8
}

func (*ClientboundLoginFinished) ID() int32 { return packetid.LoginClientboundLoginFinished }

func (*ClientboundLoginFinished) clientboundPacket() {}

func (p *ClientboundLoginFinished) Read(r *buf.Reader) {
	p.GameProfile = auth.ReadGameProfile(r)
	p.SessionID = core.ReadUUID(r)
	p.Options = r.U8()
}

func (p *ClientboundLoginFinished) Write(w *buf.Writer) {
	auth.WriteGameProfile(w, p.GameProfile)
	core.WriteUUID(w, p.SessionID)
	w.U8(p.Options)
}
