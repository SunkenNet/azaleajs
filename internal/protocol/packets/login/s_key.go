package login

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundKey struct {
	KeyBytes           []byte
	EncryptedChallenge []byte
}

func (*ServerboundKey) ID() int32 { return packetid.LoginServerboundKey }

func (*ServerboundKey) serverboundPacket() {}

func (p *ServerboundKey) Read(r *buf.Reader) {
	p.KeyBytes = r.ByteArray()
	p.EncryptedChallenge = r.ByteArray()
}

func (p *ServerboundKey) Write(w *buf.Writer) {
	w.ByteArray(p.KeyBytes)
	w.ByteArray(p.EncryptedChallenge)
}
