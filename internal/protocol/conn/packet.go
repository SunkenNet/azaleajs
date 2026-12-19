package conn

import "azaleajs/internal/buf"

// Packet is a packet id and its undecoded payload.
type Packet struct {
	ID      int32
	Payload []byte
}

// DecodePacket splits a raw packet into id and payload, which aliases raw.
func DecodePacket(raw []byte) (Packet, error) {
	r := buf.NewReader(raw)
	id := r.VarInt()
	if err := r.Err(); err != nil {
		return Packet{}, &PacketIDError{Raw: raw, Err: err}
	}
	return Packet{ID: id, Payload: raw[r.Offset():]}, nil
}

// AppendRaw appends the VarInt id and the payload to b.
func (p Packet) AppendRaw(b []byte) []byte {
	return append(buf.AppendVarInt(b, p.ID), p.Payload...)
}
