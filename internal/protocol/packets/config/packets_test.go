package config_test

import (
	"testing"

	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/config"
	"azaleajs/internal/protocol/packets/packettest"
)

var takesRest = map[string]bool{"ClientboundCustomPayload": true, "ClientboundCommands": true, "ServerboundCustomPayload": true}

var clientbound = packettest.Direction[config.ClientboundPacket]{
	State:     packetid.Configuration,
	Direction: packetid.Clientbound,
	New:       config.NewClientbound,
	Decode:    config.DecodeClientbound,
	TakesRest: takesRest,
}

var serverbound = packettest.Direction[config.ServerboundPacket]{
	State:     packetid.Configuration,
	Direction: packetid.Serverbound,
	New:       config.NewServerbound,
	Decode:    config.DecodeServerbound,
	TakesRest: takesRest,
}

func TestIDTables(t *testing.T) {
	packettest.CheckTable(t, clientbound)
	packettest.CheckTable(t, serverbound)
}

func TestClientboundRoundTrips(t *testing.T) { packettest.CheckRoundTrips(t, clientbound) }

func TestServerboundRoundTrips(t *testing.T) { packettest.CheckRoundTrips(t, serverbound) }
