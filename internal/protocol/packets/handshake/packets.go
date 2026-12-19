// Package handshake holds the packets of the handshake, the first packet of every connection, ported from
// azalea-protocol's packets/handshake.
package handshake

import (
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundPacket interface {
	common.Packet
	clientboundPacket()
}

type ServerboundPacket interface {
	common.Packet
	serverboundPacket()
}

var clientbound = []func() ClientboundPacket{}

var serverbound = []func() ServerboundPacket{
	packetid.HandshakeServerboundIntention: func() ServerboundPacket { return new(ServerboundIntention) },
}

func DecodeClientbound(id int32, payload []byte) (ClientboundPacket, error) {
	return common.Decode(packetid.Handshake, packetid.Clientbound, clientbound, id, payload)
}

func DecodeServerbound(id int32, payload []byte) (ServerboundPacket, error) {
	return common.Decode(packetid.Handshake, packetid.Serverbound, serverbound, id, payload)
}

func NewClientbound(id int32) (ClientboundPacket, bool) { return common.New(clientbound, id) }

func NewServerbound(id int32) (ServerboundPacket, bool) { return common.New(serverbound, id) }
