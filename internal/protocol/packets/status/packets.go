// Package status holds the packets of the status state, the server list ping, ported from
// azalea-protocol's packets/status.
package status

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

var clientbound = []func() ClientboundPacket{
	packetid.StatusClientboundPongResponse:   func() ClientboundPacket { return new(ClientboundPongResponse) },
	packetid.StatusClientboundStatusResponse: func() ClientboundPacket { return new(ClientboundStatusResponse) },
}

var serverbound = []func() ServerboundPacket{
	packetid.StatusServerboundPingRequest:   func() ServerboundPacket { return new(ServerboundPingRequest) },
	packetid.StatusServerboundStatusRequest: func() ServerboundPacket { return new(ServerboundStatusRequest) },
}

func DecodeClientbound(id int32, payload []byte) (ClientboundPacket, error) {
	return common.Decode(packetid.Status, packetid.Clientbound, clientbound, id, payload)
}

func DecodeServerbound(id int32, payload []byte) (ServerboundPacket, error) {
	return common.Decode(packetid.Status, packetid.Serverbound, serverbound, id, payload)
}

func NewClientbound(id int32) (ClientboundPacket, bool) { return common.New(clientbound, id) }

func NewServerbound(id int32) (ServerboundPacket, bool) { return common.New(serverbound, id) }
