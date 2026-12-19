package login

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundHello struct {
	ServerID           string
	PublicKey          []byte
	Challenge          []byte
	ShouldAuthenticate bool
}

func (*ClientboundHello) ID() int32 { return packetid.LoginClientboundHello }

func (*ClientboundHello) clientboundPacket() {}

func (p *ClientboundHello) Read(r *buf.Reader) {
	p.ServerID = r.LimitedText(20)
	p.PublicKey = r.ByteArray()
	p.Challenge = r.ByteArray()
	p.ShouldAuthenticate = r.Bool()
}

func (p *ClientboundHello) Write(w *buf.Writer) {
	w.LimitedText(p.ServerID, 20)
	w.ByteArray(p.PublicKey)
	w.ByteArray(p.Challenge)
	w.Bool(p.ShouldAuthenticate)
}
