package game_test

import (
	"testing"

	"azaleajs/internal/protocol/packets/packettest"
)

// The clientbound packets are what Mojang's 26.4.1 server sent a scripted
// client. The serverbound ones are a scripted client's, encoded as the
// server's codecs read them; the server accepted each.
func TestCapturedPackets(t *testing.T) {
	packettest.CheckCaptured(t, clientbound, "testdata/clientbound_*.bin")
	packettest.CheckCaptured(t, serverbound, "testdata/serverbound_*.bin")
}
