package client_test

import (
	"fmt"
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/client/simtest"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
)

func blockAt(t *testing.T, s *simtest.Simulation, pos core.BlockPos, want registry.BlockKind, msg string) {
	t.Helper()
	got, ok := s.GetBlockState(pos)
	if !ok || got != block.Default(want) {
		t.Fatalf("%s: block at %v is %v (loaded %v), want %v", msg, pos, got, ok, want)
	}
}

func mineTntSetup(t *testing.T) (*simtest.Simulation, core.BlockPos) {
	s := simtest.New(packetid.Play)
	s.ReceivePacket(simtest.DefaultLoginPacket(s))
	s.ReceivePacket(simtest.MakeBasicEmptyChunk(core.ChunkPos{}, overworldSections))
	s.Tick()
	pos := core.BlockPos{X: 1, Y: 2, Z: 3}
	s.ReceivePacket(&game.ClientboundBlockUpdate{Pos: pos, BlockState: block.Default(registry.BlockKindTnt)})
	s.Tick()
	blockAt(t, s, pos, registry.BlockKindTnt, "set serverside tnt")
	s.Client.StartMiningBlock(pos, true)
	s.Tick()
	blockAt(t, s, pos, registry.BlockKindAir, "set clientside air")
	return s, pos
}

func TestMineBlockRollback(t *testing.T) {
	s, pos := mineTntSetup(t)
	s.ReceivePacket(&game.ClientboundBlockChangedAck{Seq: 1})
	s.Tick()
	blockAt(t, s, pos, registry.BlockKindTnt, "reset serverside tnt")
}

func TestMineBlockWithoutRollback(t *testing.T) {
	s, pos := mineTntSetup(t)
	s.ReceivePacket(&game.ClientboundBlockUpdate{Pos: pos, BlockState: block.Default(registry.BlockKindAir)})
	s.ReceivePacket(&game.ClientboundBlockChangedAck{Seq: 1})
	s.Tick()
	blockAt(t, s, pos, registry.BlockKindAir, "stays air")
}

func isPunch(p game.ServerboundPacket) bool {
	_, ok := p.(*game.ServerboundPunch)
	return ok
}

func isMovePos(p game.ServerboundPacket) bool {
	_, ok := p.(*game.ServerboundMovePlayerPos)
	return ok
}

func isPlayerAction(kind game.PlayerActionKind) func(game.ServerboundPacket) bool {
	return func(p game.ServerboundPacket) bool {
		a, ok := p.(*game.ServerboundPlayerAction)
		return ok && a.Action == kind
	}
}

func expectStartDestroy(t *testing.T, sent *simtest.SentPackets, pos core.BlockPos) {
	t.Helper()
	sent.Expect(t, "PlayerAction StartDestroyBlock", func(p game.ServerboundPacket) bool {
		a, ok := p.(*game.ServerboundPlayerAction)
		return ok && *a == game.ServerboundPlayerAction{Action: game.PlayerActionKindStartDestroyBlock, Pos: pos, Direction: core.Up, Seq: 1}
	})
}

// standAboveStoneLookingDown stands the player on pos, looking straight
// down at it.
func standAboveStoneLookingDown(t *testing.T, extra ...core.BlockPos) (*simtest.Simulation, *simtest.SentPackets, core.BlockPos) {
	s := simtest.New(packetid.Play)
	sent := simtest.NewSentPackets(s)
	s.ReceivePacket(simtest.DefaultLoginPacket(s))
	s.ReceivePacket(simtest.MakeBasicEmptyChunk(core.ChunkPos{}, overworldSections))
	s.Tick()
	pos := core.BlockPos{X: 0, Y: 2, Z: 0}
	s.ReceivePacket(&game.ClientboundBlockUpdate{Pos: pos, BlockState: stone()})
	for _, p := range extra {
		s.ReceivePacket(&game.ClientboundBlockUpdate{Pos: p, BlockState: stone()})
	}
	s.ReceivePacket(teleport(pos.Up(1).CenterBottom()))
	s.Tick()
	blockAt(t, s, pos, registry.BlockKindStone, "set serverside stone")
	look := s.Client.Direction().UpdateXRot(90)
	s.Client.SetDirection(look.YRot, look.XRot)
	s.Tick()
	s.Tick()
	s.Tick()
	return s, sent, pos
}

func TestMineBlockTimingHand(t *testing.T) {
	pos2 := core.BlockPos{X: 0, Y: 1, Z: 0}
	s, sent, pos := standAboveStoneLookingDown(t, pos2)
	s.Client.StartMiningBlock(pos, false)
	sent.Clear()
	s.Tick()
	expectStartDestroy(t, sent, pos)
	sent.Expect(t, "Swing 1", isPunch)
	sent.Expect(t, "Swing 2", isPunch)
	sent.ExpectTickEnd(t)
	sent.ExpectEmpty(t)

	for i := 3; i <= 151; i++ {
		s.Tick()
		sent.Expect(t, fmt.Sprintf("Swing %d", i), isPunch)
		sent.MaybeExpect(isMovePos)
		sent.ExpectTickEnd(t)
		sent.ExpectEmpty(t)
	}
	s.Tick()
	sent.Expect(t, "PlayerAction StopDestroyBlock", isPlayerAction(game.PlayerActionKindStopDestroyBlock))
	sent.Expect(t, "Last swing", isPunch)
	for range 5 {
		sent.Expect(t, "MovePlayerPos", isMovePos)
		sent.ExpectTickEnd(t)
		sent.ExpectEmpty(t)
		s.Tick()
	}

	s.Client.StartMiningBlock(pos2, false)
	for range 150 {
		s.Tick()
	}
	sent.Clear()
	s.Tick()
	sent.Expect(t, "PlayerAction StopDestroyBlock", isPlayerAction(game.PlayerActionKindStopDestroyBlock))
}

func TestPacketOrderSetCarriedItem(t *testing.T) {
	s, sent, pos := standAboveStoneLookingDown(t)
	s.Client.SetSelectedHotbarSlot(1)
	s.Client.StartMiningBlock(pos, false)
	sent.Clear()
	s.Tick()
	expectStartDestroy(t, sent, pos)
	sent.Expect(t, "Swing 1", isPunch)
	sent.Expect(t, "SetCarriedItem", func(p game.ServerboundPacket) bool {
		c, ok := p.(*game.ServerboundSetCarriedItem)
		return ok && c.Slot == 1
	})
	sent.Expect(t, "Swing 2", isPunch)
	sent.ExpectTickEnd(t)
	sent.ExpectEmpty(t)
	s.Tick()
	sent.Expect(t, "Swing", isPunch)
	sent.ExpectTickEnd(t)
	sent.ExpectEmpty(t)
}
