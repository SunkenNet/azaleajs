package handshake_test

import (
	"azaleajs/internal/protocol/packets/handshake"
	"azaleajs/internal/protocol/packets/packettest"
)

func init() {
	packettest.RegisterEnum(handshake.IntentionStatus, handshake.IntentionLogin, handshake.IntentionTransfer)
}
