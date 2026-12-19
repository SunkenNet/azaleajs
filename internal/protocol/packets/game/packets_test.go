package game_test

import (
	"testing"

	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/protocol/packets/packettest"
)

var takesRest = map[string]bool{"ClientboundCustomPayload": true, "ServerboundCustomPayload": true}

var clientbound = packettest.Direction[game.ClientboundPacket]{
	State:     packetid.Play,
	Direction: packetid.Clientbound,
	New:       game.NewClientbound,
	Decode:    game.DecodeClientbound,
	TakesRest: takesRest,
}

var serverbound = packettest.Direction[game.ServerboundPacket]{
	State:     packetid.Play,
	Direction: packetid.Serverbound,
	New:       game.NewServerbound,
	Decode:    game.DecodeServerbound,
	TakesRest: takesRest,
}

func TestIDTables(t *testing.T) {
	packettest.CheckTable(t, clientbound)
	packettest.CheckTable(t, serverbound)
}

func TestClientboundRoundTrips(t *testing.T) { packettest.CheckRoundTrips(t, clientbound) }

func TestServerboundRoundTrips(t *testing.T) { packettest.CheckRoundTrips(t, serverbound) }
