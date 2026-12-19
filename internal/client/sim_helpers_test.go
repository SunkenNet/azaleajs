package client_test

import (
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/client"
	"azaleajs/internal/client/simtest"
	"azaleajs/internal/core"
	"azaleajs/internal/inventory"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
)

const overworldSections = (384 + 64) / 16

func stone() block.State { return block.Default(registry.BlockKindStone) }

func teleport(pos core.Vec3) *game.ClientboundPlayerPosition {
	return &game.ClientboundPlayerPosition{TeleportID: 1, Change: core.PositionMoveRotation{Pos: pos}}
}

func worldName(t *testing.T, s *simtest.Simulation) string {
	t.Helper()
	name, ok := s.Client.WorldName()
	if !ok {
		t.Fatal("the client has no WorldName")
	}
	return name.String()
}

func inventoryOf(t *testing.T, c *client.Client) *inventory.Inventory {
	t.Helper()
	var out inventory.Inventory
	if !c.ViewInventory(func(inv *inventory.Inventory) { out = *inv }) {
		t.Fatal("the client has no inventory")
	}
	return &out
}

func expectMovePos(t *testing.T, sent *simtest.SentPackets, pos core.Vec3) {
	t.Helper()
	sent.Expect(t, "MovePlayerPos "+pos.String(), func(p game.ServerboundPacket) bool {
		m, ok := p.(*game.ServerboundMovePlayerPos)
		return ok && m.Pos == pos
	})
}

func expectInput(t *testing.T, sent *simtest.SentPackets, want game.ServerboundPlayerInput) {
	t.Helper()
	sent.Expect(t, "PlayerInput", func(p game.ServerboundPacket) bool {
		in, ok := p.(*game.ServerboundPlayerInput)
		return ok && *in == want
	})
}
