package login_test

import (
	"testing"

	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/login"
	"azaleajs/internal/protocol/packets/packettest"
)

var takesRest = map[string]bool{"ClientboundCustomQuery": true, "ServerboundCustomQueryAnswer": true}

var clientbound = packettest.Direction[login.ClientboundPacket]{
	State:     packetid.Login,
	Direction: packetid.Clientbound,
	New:       login.NewClientbound,
	Decode:    login.DecodeClientbound,
	TakesRest: takesRest,
}

var serverbound = packettest.Direction[login.ServerboundPacket]{
	State:     packetid.Login,
	Direction: packetid.Serverbound,
	New:       login.NewServerbound,
	Decode:    login.DecodeServerbound,
	TakesRest: takesRest,
}

func TestIDTables(t *testing.T) {
	packettest.CheckTable(t, clientbound)
	packettest.CheckTable(t, serverbound)
}

func TestClientboundRoundTrips(t *testing.T) { packettest.CheckRoundTrips(t, clientbound) }

func TestServerboundRoundTrips(t *testing.T) { packettest.CheckRoundTrips(t, serverbound) }
