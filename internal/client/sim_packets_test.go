package client_test

import (
	"testing"

	"azaleajs/internal/client/simtest"
	"azaleajs/internal/core"
	"azaleajs/internal/physics"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
)

func TestPacketOrder(t *testing.T) {
	s := simtest.New(packetid.Play)
	sent := simtest.NewSentPackets(s)
	s.ReceivePacket(simtest.DefaultLoginPacket(s))
	s.Tick()
	sent.ExpectTickEnd(t)
	sent.ExpectEmpty(t)

	s.ReceivePacket(simtest.MakeBasicEmptyChunk(core.ChunkPos{}, overworldSections))
	s.ReceivePacket(&game.ClientboundBlockUpdate{Pos: core.BlockPos{X: 1, Y: 1, Z: 3}, BlockState: stone()})
	s.ReceivePacket(teleport(core.Vec3{X: 1.5, Y: 2, Z: 3.5}))
	s.Tick()
	blockAt(t, s, core.BlockPos{X: 1, Y: 1, Z: 3}, registry.BlockKindStone, "stone")

	sent.Expect(t, "AcceptTeleportation", func(p game.ServerboundPacket) bool {
		a, ok := p.(*game.ServerboundAcceptTeleportation)
		return ok && a.TeleportID == 1
	})
	simtest.ExpectType[*game.ServerboundPlayerLoaded](t, sent)
	sent.Expect(t, "MovePlayerPos", func(p game.ServerboundPacket) bool {
		m, ok := p.(*game.ServerboundMovePlayerPos)
		return ok && m.Flags == core.MoveFlags{}
	})
	sent.ExpectTickEnd(t)
	sent.ExpectEmpty(t)

	s.Tick()
	sent.Expect(t, "MovePlayerStatusOnly", func(p game.ServerboundPacket) bool {
		m, ok := p.(*game.ServerboundMovePlayerStatusOnly)
		return ok && m.Flags == core.MoveFlags{OnGround: true}
	})
	sent.ExpectTickEnd(t)
	sent.ExpectEmpty(t)

	s.Tick()
	sent.ExpectTickEnd(t)
	sent.ExpectEmpty(t)

	s.Client.Sprint(physics.SprintForward)
	s.Tick()
	simtest.ExpectType[*game.ServerboundPlayerInput](t, sent)
	simtest.ExpectType[*game.ServerboundPlayerCommand](t, sent)
	simtest.ExpectType[*game.ServerboundMovePlayerPos](t, sent)
	sent.ExpectTickEnd(t)
	sent.ExpectEmpty(t)
}

func TestTeleportMovement(t *testing.T) {
	s := simtest.New(packetid.Play)
	sent := simtest.NewSentPackets(s)
	s.ReceivePacket(simtest.DefaultLoginPacket(s))
	s.Tick()
	sent.ExpectTickEnd(t)
	sent.ExpectEmpty(t)

	s.ReceivePacket(&game.ClientboundSetChunkCacheCenter{X: 1, Z: 23})
	s.ReceivePacket(simtest.MakeBasicEmptyChunk(core.ChunkPos{X: 1, Z: 23}, overworldSections))
	s.ReceivePacket(&game.ClientboundBlockUpdate{Pos: core.BlockPos{X: 31, Y: 63, Z: 370}, BlockState: stone()})
	s.ReceivePacket(teleport(core.Vec3{X: 31.5, Y: 64, Z: 370.5}))
	s.Tick()
	s.Tick()
	sent.Clear()

	s.ReceivePacket(&game.ClientboundPing{PingID: 1})
	s.ReceivePacket(&game.ClientboundPlayerPosition{TeleportID: 2, Change: core.PositionMoveRotation{Pos: core.Vec3{X: 10000.5, Y: 70, Z: 0.5}}})
	s.ReceivePacket(&game.ClientboundPing{PingID: 2})
	s.Tick()
	sent.ExpectPong(t, 1)
	simtest.ExpectType[*game.ServerboundAcceptTeleportation](t, sent)
	sent.ExpectPong(t, 2)
	sent.Expect(t, "MovePlayerPos 10000.5 70 0.5", func(p game.ServerboundPacket) bool {
		m, ok := p.(*game.ServerboundMovePlayerPos)
		return ok && *m == game.ServerboundMovePlayerPos{Pos: core.Vec3{X: 10000.5, Y: 70, Z: 0.5}}
	})
	sent.ExpectTickEnd(t)
	sent.ExpectEmpty(t)

	s.ReceivePacket(&game.ClientboundForgetLevelChunk{Pos: core.ChunkPos{X: 1, Z: 23}})
	s.ReceivePacket(&game.ClientboundSetChunkCacheCenter{X: 625, Z: 0})
	s.ReceivePacket(&game.ClientboundPing{PingID: 3})
	s.ReceivePacket(&game.ClientboundPlayerPosition{TeleportID: 3, Change: core.PositionMoveRotation{Pos: core.Vec3{X: 10000.5, Y: 70.0000001, Z: 0.5}}})
	s.ReceivePacket(&game.ClientboundPing{PingID: 4})
	s.ReceivePacket(&game.ClientboundSetEntityMotion{EntityID: 0, Delta: core.LpVec3FromVec3(core.PositionDelta8{YA: -627}.Vec3())})
	s.ReceivePacket(&game.ClientboundPing{PingID: 5})
	s.Tick()
	sent.ExpectPong(t, 3)
	simtest.ExpectType[*game.ServerboundAcceptTeleportation](t, sent)
	sent.ExpectPong(t, 4)
	sent.ExpectPong(t, 5)
	sent.Expect(t, "MovePlayerPos 10000.5 69.84691458452664 0.5", func(p game.ServerboundPacket) bool {
		m, ok := p.(*game.ServerboundMovePlayerPos)
		return ok && *m == game.ServerboundMovePlayerPos{Pos: core.Vec3{X: 10000.5, Y: 69.84691458452664, Z: 0.5}}
	})
	sent.ExpectTickEnd(t)
	sent.ExpectEmpty(t)
}
