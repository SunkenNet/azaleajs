package game_test

import (
	"testing"

	"azaleajs/internal/protocol/packets/packettest"
)

// The serverbound packets are a scripted client's, encoded as the 26.3
// server's codecs read them; the server accepted each.
func TestCapturedPackets(t *testing.T) {
	packettest.CheckCaptured(t, clientbound, "testdata/clientbound_*.bin")
	packettest.CheckCaptured(t, serverbound, "testdata/serverbound_*.bin")
}
