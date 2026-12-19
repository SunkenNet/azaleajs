package login_test

import (
	"testing"

	"azaleajs/internal/protocol/packets/login"
	"azaleajs/internal/protocol/packets/packettest"
)

func TestHelloReadWrite(t *testing.T) {
	packettest.RoundTrip(t, login.ServerboundPacket(&login.ServerboundHello{Name: "test"}), login.DecodeServerbound)
}
