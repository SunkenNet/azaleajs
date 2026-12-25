package login

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

// ServerboundKey is the client's half of the key exchange: its X.509 X25519
// key and its signature over what both sides saw.
type ServerboundKey struct {
	ClientKey []byte
	Signature [32]byte
}

func (*ServerboundKey) ID() int32 { return packetid.LoginServerboundKey }

func (*ServerboundKey) serverboundPacket() {}

func (p *ServerboundKey) Read(r *buf.Reader) {
	p.ClientKey = r.ByteArray()
	copy(p.Signature[:], r.Bytes(len(p.Signature)))
}

func (p *ServerboundKey) Write(w *buf.Writer) {
	w.ByteArray(p.ClientKey)
	w.Raw(p.Signature[:])
}
