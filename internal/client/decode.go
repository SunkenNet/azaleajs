package client

import (
	"fmt"

	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

// decodeLenient reads a clientbound packet the way azalea's release builds
// do: bytes left over after the packet are ignored. Failing to read the
// packet is an error for that packet only.
func decodeLenient[P common.Packet](newPacket func(int32) (P, bool), state packetid.State, id int32, payload []byte) (p P, err error) {
	packet, ok := newPacket(id)
	name, known := packetid.Name(state, packetid.Clientbound, id)
	if !ok {
		if known {
			return p, &common.UnavailablePacketError{State: state, Direction: packetid.Clientbound, ID: id, Name: name}
		}
		return p, &common.UnknownPacketError{State: state, Direction: packetid.Clientbound, ID: id}
	}
	defer func() {
		if v := recover(); v != nil {
			var zero P
			p = zero
			err = &common.ParseError{State: state, Direction: packetid.Clientbound, ID: id, Name: name, Err: fmt.Errorf("panic: %v", v)}
		}
	}()
	r := buf.NewReader(payload)
	packet.Read(r)
	if rerr := r.Err(); rerr != nil {
		return p, &common.ParseError{State: state, Direction: packetid.Clientbound, ID: id, Name: name, Err: rerr}
	}
	return packet, nil
}
