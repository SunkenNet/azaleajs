package handshake_test

import (
	"testing"

	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/handshake"
	"azaleajs/internal/protocol/packets/packettest"
)

var takesRest = map[string]bool{}

var clientbound = packettest.Direction[handshake.ClientboundPacket]{
	State:     packetid.Handshake,
	Direction: packetid.Clientbound,
	New:       handshake.NewClientbound,
	Decode:    handshake.DecodeClientbound,
	TakesRest: takesRest,
}

var serverbound = packettest.Direction[handshake.ServerboundPacket]{
	State:     packetid.Handshake,
	Direction: packetid.Serverbound,
	New:       handshake.NewServerbound,
	Decode:    handshake.DecodeServerbound,
	TakesRest: takesRest,
}

func TestIDTables(t *testing.T) {
	packettest.CheckTable(t, clientbound)
	packettest.CheckTable(t, serverbound)
}

func TestClientboundRoundTrips(t *testing.T) { packettest.CheckRoundTrips(t, clientbound) }

func TestServerboundRoundTrips(t *testing.T) { packettest.CheckRoundTrips(t, serverbound) }
