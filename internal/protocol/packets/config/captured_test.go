package config_test

import (
	"testing"

	"azaleajs/internal/protocol/packets/packettest"
)

func TestCapturedPackets(t *testing.T) {
	packettest.CheckCaptured(t, clientbound, "testdata/clientbound_*.bin")
}
