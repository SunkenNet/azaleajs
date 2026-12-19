package status_test

import (
	"testing"

	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/packettest"
	"azaleajs/internal/protocol/packets/status"
)

var takesRest = map[string]bool{}

var clientbound = packettest.Direction[status.ClientboundPacket]{
	State:     packetid.Status,
	Direction: packetid.Clientbound,
	New:       status.NewClientbound,
	Decode:    status.DecodeClientbound,
	TakesRest: takesRest,
}

var serverbound = packettest.Direction[status.ServerboundPacket]{
	State:     packetid.Status,
	Direction: packetid.Serverbound,
	New:       status.NewServerbound,
	Decode:    status.DecodeServerbound,
	TakesRest: takesRest,
}

func TestIDTables(t *testing.T) {
	packettest.CheckTable(t, clientbound)
	packettest.CheckTable(t, serverbound)
}

func TestClientboundRoundTrips(t *testing.T) { packettest.CheckRoundTrips(t, clientbound) }

func TestServerboundRoundTrips(t *testing.T) { packettest.CheckRoundTrips(t, serverbound) }
