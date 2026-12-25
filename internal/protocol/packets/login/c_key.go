package login

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundKey struct {
	Salt               int64
	ServerID           string
	PublicKey          []byte
	ShouldAuthenticate bool
}

func (*ClientboundKey) ID() int32 { return packetid.LoginClientboundKey }

func (*ClientboundKey) clientboundPacket() {}

func (p *ClientboundKey) Read(r *buf.Reader) {
	p.Salt = r.I64()
	p.ServerID = r.LimitedText(20)
	p.PublicKey = r.ByteArray()
	p.ShouldAuthenticate = r.Bool()
}

func (p *ClientboundKey) Write(w *buf.Writer) {
	w.I64(p.Salt)
	w.LimitedText(p.ServerID, 20)
	w.ByteArray(p.PublicKey)
	w.Bool(p.ShouldAuthenticate)
}
