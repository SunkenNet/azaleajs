// Package login holds the packets of the login state, ported from
// azalea-protocol's packets/login.
package login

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
	packetid.LoginClientboundCookieRequest:    func() ClientboundPacket { return new(ClientboundCookieRequest) },
	packetid.LoginClientboundCustomQuery:      func() ClientboundPacket { return new(ClientboundCustomQuery) },
	packetid.LoginClientboundHello:            func() ClientboundPacket { return new(ClientboundHello) },
	packetid.LoginClientboundLoginCompression: func() ClientboundPacket { return new(ClientboundLoginCompression) },
	packetid.LoginClientboundLoginDisconnect:  func() ClientboundPacket { return new(ClientboundLoginDisconnect) },
	packetid.LoginClientboundLoginFinished:    func() ClientboundPacket { return new(ClientboundLoginFinished) },
}

var serverbound = []func() ServerboundPacket{
	packetid.LoginServerboundCookieResponse:    func() ServerboundPacket { return new(ServerboundCookieResponse) },
	packetid.LoginServerboundCustomQueryAnswer: func() ServerboundPacket { return new(ServerboundCustomQueryAnswer) },
	packetid.LoginServerboundHello:             func() ServerboundPacket { return new(ServerboundHello) },
	packetid.LoginServerboundKey:               func() ServerboundPacket { return new(ServerboundKey) },
	packetid.LoginServerboundLoginAcknowledged: func() ServerboundPacket { return new(ServerboundLoginAcknowledged) },
}

func DecodeClientbound(id int32, payload []byte) (ClientboundPacket, error) {
	return common.Decode(packetid.Login, packetid.Clientbound, clientbound, id, payload)
}

func DecodeServerbound(id int32, payload []byte) (ServerboundPacket, error) {
	return common.Decode(packetid.Login, packetid.Serverbound, serverbound, id, payload)
}

func NewClientbound(id int32) (ClientboundPacket, bool) { return common.New(clientbound, id) }

func NewServerbound(id int32) (ServerboundPacket, bool) { return common.New(serverbound, id) }
