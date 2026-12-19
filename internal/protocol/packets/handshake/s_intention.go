package handshake

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundIntention struct {
	ProtocolVersion int32
	Hostname        string
	Port            uint16
	Intention       ClientIntention
}

func (*ServerboundIntention) ID() int32 { return packetid.HandshakeServerboundIntention }

func (*ServerboundIntention) serverboundPacket() {}

func (p *ServerboundIntention) Read(r *buf.Reader) {
	p.ProtocolVersion = r.VarInt()
	p.Hostname = r.Text()
	p.Port = r.U16()
	p.Intention = ReadClientIntention(r)
}

func (p *ServerboundIntention) Write(w *buf.Writer) {
	w.VarInt(p.ProtocolVersion)
	w.Text(p.Hostname)
	w.U16(p.Port)
	WriteClientIntention(w, p.Intention)
}

// ClientIntention is the state a client asks for after the handshake.
type ClientIntention int32

const (
	IntentionStatus   ClientIntention = 1
	IntentionLogin    ClientIntention = 2
	IntentionTransfer ClientIntention = 3
)

// State is the protocol state the intention leads to.
func (i ClientIntention) State() packetid.State {
	if i == IntentionStatus {
		return packetid.Status
	}
	return packetid.Login
}

// ReadClientIntention fails on an intention vanilla does not define, unlike
// derived enums.
func ReadClientIntention(r *buf.Reader) ClientIntention {
	id := r.VarInt()
	if r.Err() != nil {
		return 0
	}
	switch i := ClientIntention(id); i {
	case IntentionStatus, IntentionLogin, IntentionTransfer:
		return i
	}
	r.Failf("unexpected enum variant %d", id)
	return 0
}

func WriteClientIntention(w *buf.Writer, i ClientIntention) { w.VarInt(int32(i)) }
