package client_test

import (
	"testing"

	"azaleajs/internal/chat"
	"azaleajs/internal/client/simtest"
	"azaleajs/internal/core"
	"azaleajs/internal/physics"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/config"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
)

func TestChangeDimensionToNetherAndBack(t *testing.T) {
	for _, usingRespawn := range []bool{true, false} {
		changeDimensionToNetherAndBack(t, usingRespawn)
	}
}

func changeDimensionToNetherAndBack(t *testing.T, usingRespawn bool) {
	s := simtest.New(packetid.Configuration)
	loginOrRespawn := func(dimType string, name string) {
		if usingRespawn {
			s.ReceivePacket(simtest.MakeBasicRespawnPacket(s, dimType, core.NewIdentifier(name)))
		} else {
			s.ReceivePacket(simtest.MakeBasicLoginPacket(s, dimType, core.NewIdentifier(name)))
		}
	}
	if !s.Client.InConfig() || s.Client.Joined() {
		t.Fatal("should start in the configuration state")
	}
	simtest.ReceiveDefaultRegistries(s)
	s.Tick()
	s.ReceivePacket(&config.ClientboundFinishConfiguration{})
	s.Tick()
	if s.Client.InConfig() || !s.Client.Joined() {
		t.Fatal("should be in game")
	}

	s.ReceivePacket(simtest.MakeBasicLoginPacket(s, "minecraft:overworld", core.NewIdentifier("azalea:a")))
	s.Tick()
	if got := worldName(t, s); got != "azalea:a" {
		t.Fatalf("WorldName should be azalea:a after setting dimension to that, got %s", got)
	}
	if _, ok := s.Client.Entity(); !ok {
		t.Fatal("no LocalEntity")
	}
	s.ReceivePacket(simtest.MakeBasicEmptyChunk(core.ChunkPos{}, overworldSections))
	s.Tick()
	if !s.HasChunk(core.ChunkPos{}) {
		t.Fatal("chunk should exist")
	}

	loginOrRespawn("minecraft:the_nether", "azalea:b")
	s.Tick()
	if s.HasChunk(core.ChunkPos{}) {
		t.Fatal("chunk should not exist immediately after changing dimensions")
	}
	if got := worldName(t, s); got != "azalea:b" {
		t.Fatalf("WorldName should be azalea:b after changing dimensions to that, got %s", got)
	}
	s.ReceivePacket(simtest.MakeBasicEmptyChunk(core.ChunkPos{}, 256/16))
	s.Tick()
	if !s.HasChunk(core.ChunkPos{}) {
		t.Fatal("chunk should exist")
	}

	loginOrRespawn("minecraft:the_nether", "minecraft:nether")
	s.Tick()

	s.ReceivePacket(simtest.MakeBasicLoginPacket(s, "minecraft:overworld", core.NewIdentifier("azalea:a")))
	s.Tick()
	if got := worldName(t, s); got != "azalea:a" {
		t.Fatalf("WorldName should be azalea:a after setting dimension back to that, got %s", got)
	}
	if s.HasChunk(core.ChunkPos{}) {
		t.Fatal("chunk should not exist immediately after switching back to overworld")
	}
	s.ReceivePacket(simtest.MakeBasicEmptyChunk(core.ChunkPos{}, overworldSections))
	s.Tick()
	if !s.HasChunk(core.ChunkPos{}) {
		t.Fatal("chunk should exist")
	}
}

func TestClientDisconnect(t *testing.T) {
	s := simtest.New(packetid.Play)
	s.Disconnect()
	s.Tick()
	if s.Client.LoggedIn() {
		t.Fatal("should not be connected")
	}
	s.Tick()
}

func TestCloseOpenContainer(t *testing.T) {
	s := simtest.New(packetid.Play)
	s.ReceivePacket(simtest.DefaultLoginPacket(s))
	s.Tick()
	s.ReceivePacket(&game.ClientboundSetChunkCacheCenter{X: 1, Z: 23})
	s.ReceivePacket(simtest.MakeBasicEmptyChunk(core.ChunkPos{X: 1, Z: 23}, overworldSections))
	s.Tick()
	check := func(open bool, id int32) {
		t.Helper()
		inv := inventoryOf(t, s.Client)
		if (inv.ContainerMenu != nil) != open || inv.ID != id {
			t.Fatalf("container open %v id %d, want %v %d", inv.ContainerMenu != nil, inv.ID, open, id)
		}
	}
	check(false, 0)
	s.ReceivePacket(&game.ClientboundOpenScreen{ContainerID: 1, MenuType: registry.MenuKindGeneric9x3, Title: chat.FormattedText(nil)})
	s.Tick()
	check(true, 1)
	s.ReceivePacket(&game.ClientboundContainerClose{ContainerID: 1})
	s.ReceivePacket(&game.ClientboundOpenScreen{ContainerID: 2, MenuType: registry.MenuKindGeneric9x3})
	s.Tick()
	check(true, 2)
	s.ReceivePacket(&game.ClientboundContainerClose{ContainerID: 123})
	s.Tick()
	check(false, 0)
}

func TestCorrectMovement(t *testing.T) {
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

	s.Client.Walk(physics.WalkForward)
	sent.Clear()
	s.Tick()
	simtest.ExpectType[*game.ServerboundPlayerInput](t, sent)
	sent.Expect(t, "MovePlayerPos { pos.z: 370.59800000336764, ... }", func(p game.ServerboundPacket) bool {
		m, ok := p.(*game.ServerboundMovePlayerPos)
		return ok && *m == game.ServerboundMovePlayerPos{
			Pos:   core.Vec3{X: 31.5, Y: 64, Z: 370.59800000336764},
			Flags: core.MoveFlags{OnGround: true},
		}
	})
	sent.ExpectTickEnd(t)
	sent.ExpectEmpty(t)
}

func standOnStoneAt120(t *testing.T) (*simtest.Simulation, *simtest.SentPackets) {
	s := simtest.New(packetid.Play)
	sent := simtest.NewSentPackets(s)
	s.ReceivePacket(simtest.DefaultLoginPacket(s))
	s.Tick()
	sent.ExpectTickEnd(t)
	sent.ExpectEmpty(t)
	s.ReceivePacket(simtest.MakeBasicEmptyChunk(core.ChunkPos{}, overworldSections))
	s.ReceivePacket(&game.ClientboundBlockUpdate{Pos: core.BlockPos{X: 0, Y: 119, Z: 0}, BlockState: stone()})
	s.ReceivePacket(&game.ClientboundBlockUpdate{Pos: core.BlockPos{X: 0, Y: 119, Z: 1}, BlockState: stone()})
	s.ReceivePacket(teleport(core.Vec3{X: 0.5, Y: 120, Z: 0.5}))
	s.Tick()
	s.Tick()
	s.Tick()
	sent.Clear()
	return s, sent
}

func TestCorrectSneakMovement(t *testing.T) {
	s, sent := standOnStoneAt120(t)
	s.Client.SetCrouching(true)
	s.Tick()
	expectInput(t, sent, game.ServerboundPlayerInput{Shift: true})
	sent.ExpectTickEnd(t)
	sent.ExpectEmpty(t)
	s.Tick()
	s.Client.Walk(physics.WalkForward)
	sent.ExpectTickEnd(t)
	sent.ExpectEmpty(t)

	s.Tick()
	expectInput(t, sent, game.ServerboundPlayerInput{Forward: true, Shift: true})
	expectMovePos(t, sent, core.Vec3{X: 0.5, Y: 120, Z: 0.5294000033944846})
	sent.ExpectTickEnd(t)
	sent.ExpectEmpty(t)
	s.Tick()
	expectMovePos(t, sent, core.Vec3{X: 0.5, Y: 120, Z: 0.5748524105068866})
	sent.ExpectTickEnd(t)
	sent.ExpectEmpty(t)
	s.Tick()
	expectMovePos(t, sent, core.Vec3{X: 0.5, Y: 120, Z: 0.6290694310673044})
	sent.ExpectTickEnd(t)
	sent.ExpectEmpty(t)
}

func TestCorrectSprintSneakMovement(t *testing.T) {
	s, sent := standOnStoneAt120(t)
	s.Client.Sprint(physics.SprintForward)
	s.Tick()
	expectInput(t, sent, game.ServerboundPlayerInput{Forward: true, Sprint: true})
	simtest.ExpectType[*game.ServerboundPlayerCommand](t, sent)
	expectMovePos(t, sent, core.Vec3{X: 0.5, Y: 120, Z: 0.6274000124096872})
	sent.ExpectTickEnd(t)
	sent.ExpectEmpty(t)
	s.Tick()
	expectMovePos(t, sent, core.Vec3{X: 0.5, Y: 120, Z: 0.8243604396746886})
	sent.ExpectTickEnd(t)
	sent.ExpectEmpty(t)

	s.Client.SetCrouching(true)
	s.Tick()
	expectInput(t, sent, game.ServerboundPlayerInput{Forward: true, Sprint: true, Shift: true})
	expectMovePos(t, sent, core.Vec3{X: 0.5, Y: 120, Z: 1.0593008578621674})
	sent.ExpectTickEnd(t)
	sent.ExpectEmpty(t)
	s.Tick()
	expectMovePos(t, sent, core.Vec3{X: 0.5, Y: 120, Z: 1.2257983479146455})
	sent.ExpectTickEnd(t)
	sent.ExpectEmpty(t)
	s.Tick()
	expectMovePos(t, sent, core.Vec3{X: 0.5, Y: 120, Z: 1.3549259948648078})
	sent.ExpectTickEnd(t)
	sent.ExpectEmpty(t)
}
