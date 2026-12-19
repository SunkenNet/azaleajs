package client_test

import (
	"testing"

	"azaleajs/internal/client"
	"azaleajs/internal/client/simtest"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/config"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
)

func countKind(s *simtest.Simulation, kind registry.EntityKind) int {
	n := 0
	s.Client.Store().Each(func(e *entity.Entity) bool {
		if e.Kind == kind {
			n++
		}
		return true
	})
	return n
}

func health(t *testing.T, s *simtest.Simulation) float32 {
	t.Helper()
	h, ok := s.Client.Health()
	if !ok {
		t.Fatal("the client has no Health")
	}
	return h
}

func joinGame(t *testing.T, s *simtest.Simulation) {
	t.Helper()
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
}

func TestDespawnEntitiesWhenChangingDimension(t *testing.T) {
	s := simtest.New(packetid.Configuration)
	simtest.ReceiveDefaultRegistries(s)
	s.Tick()
	s.ReceivePacket(&config.ClientboundFinishConfiguration{})
	s.Tick()
	s.ReceivePacket(simtest.MakeBasicLoginPacket(s, "minecraft:overworld", core.NewIdentifier("azalea:a")))
	s.Tick()
	s.ReceivePacket(simtest.MakeBasicEmptyChunk(core.ChunkPos{}, overworldSections))
	s.Tick()
	s.ReceivePacket(simtest.MakeBasicAddEntity(registry.EntityKindCow, 123, core.Vec3{X: 0.5, Y: 64, Z: 0.5}))
	s.Tick()
	if n := countKind(s, registry.EntityKindCow); n != 1 {
		t.Fatalf("cow should be spawned, have %d", n)
	}
	s.ReceivePacket(simtest.MakeBasicRespawnPacket(s, "minecraft:the_nether", core.NewIdentifier("azalea:b")))
	s.Tick()
	if n := countKind(s, registry.EntityKindCow); n != 0 {
		t.Fatalf("cow should be despawned after switching dimensions, have %d", n)
	}
}

func TestFastLogin(t *testing.T) {
	s := simtest.New(packetid.Configuration)
	if !s.Client.InConfig() {
		t.Fatal("should start in the configuration state")
	}
	simtest.ReceiveDefaultRegistries(s)
	s.ReceivePacket(&config.ClientboundFinishConfiguration{})
	s.ReceivePacket(&game.ClientboundSetHealth{Health: 15, Food: 20, Saturation: 20})
	s.Tick()
	s.Tick()
	if h := health(t, s); h != 15 {
		t.Fatalf("health %v, want 15", h)
	}
}

func TestLoginToDimensionWithSameName(t *testing.T) {
	s := simtest.New(packetid.Configuration)
	joinGame(t, s)
	s.ReceivePacket(simtest.MakeBasicLoginPacket(s, "minecraft:overworld", core.NewIdentifier("azalea:overworld")))
	s.Tick()
	if got := worldName(t, s); got != "azalea:overworld" {
		t.Fatalf("WorldName should be azalea:overworld after setting dimension to that, got %s", got)
	}
	s.ReceivePacket(simtest.MakeBasicEmptyChunk(core.ChunkPos{}, overworldSections))
	s.Tick()
	if !s.HasChunk(core.ChunkPos{}) {
		t.Fatal("chunk should exist")
	}

	s.ReceivePacket(&game.ClientboundStartConfiguration{})
	simtest.ReceiveDefaultRegistriesWithDimensions(s, []simtest.DimensionSpec{{Name: "overworld", MinY: 0, Height: 256}})
	s.ReceivePacket(&config.ClientboundFinishConfiguration{})
	s.ReceivePacket(simtest.MakeBasicLoginPacket(s, "minecraft:overworld", core.NewIdentifier("azalea:overworld")))
	s.Tick()
	if s.HasChunk(core.ChunkPos{}) {
		t.Fatal("chunk should not exist immediately after changing dimensions")
	}
	if got := worldName(t, s); got != "azalea:overworld" {
		t.Fatalf("WorldName should still be azalea:overworld after changing dimensions to that, got %s", got)
	}
	if h := s.World().Height(); h != 256 {
		t.Fatalf("world height %d, want 256", h)
	}
	s.ReceivePacket(simtest.MakeBasicEmptyChunk(core.ChunkPos{}, 256/16))
	s.Tick()
	if !s.HasChunk(core.ChunkPos{}) {
		t.Fatal("chunk should exist")
	}
}

func loggedInWithChunkAndCow(t *testing.T) *simtest.Simulation {
	s := simtest.New(packetid.Play)
	s.ReceivePacket(simtest.DefaultLoginPacket(s))
	s.ReceivePacket(simtest.MakeBasicEmptyChunk(core.ChunkPos{}, overworldSections))
	s.Tick()
	s.ReceivePacket(simtest.MakeBasicAddEntity(registry.EntityKindCow, 123, core.Vec3{X: 0.5, Y: 64, Z: 0.5}))
	s.Tick()
	return s
}

func TestMoveAndDespawnEntity(t *testing.T) {
	s := loggedInWithChunkAndCow(t)
	all := core.RelativeMovements{X: true, Y: true, Z: true, YRot: true, XRot: true, DeltaX: true, DeltaY: true, DeltaZ: true, RotateDelta: true}
	s.ReceivePacket(&game.ClientboundTeleportEntity{
		EntityID: 123,
		Change:   core.PositionMoveRotation{Pos: core.Vec3{X: 16}},
		Relative: all,
		OnGround: true,
	})
	s.ReceivePacket(&game.ClientboundRemoveEntities{EntityIds: []core.MinecraftEntityID{123}})
	s.Tick()
}

func TestMoveDespawnedEntity(t *testing.T) {
	s := loggedInWithChunkAndCow(t)
	if n := countKind(s, registry.EntityKindCow); n != 1 {
		t.Fatalf("cow should be spawned, have %d", n)
	}
	s.ReceivePacket(simtest.DefaultLoginPacket(s))
	s.Tick()
	if n := countKind(s, registry.EntityKindCow); n != 0 {
		t.Fatalf("cow should be despawned, have %d", n)
	}
	s.ReceivePacket(&game.ClientboundMoveEntityRot{EntityID: 123})
	s.Tick()
}

func TestReceiveSpawnEntityAndStartConfigPacket(t *testing.T) {
	s := simtest.New(packetid.Play)
	s.ReceivePacket(simtest.DefaultLoginPacket(s))
	s.Tick()
	if !s.Client.LoggedIn() {
		t.Fatal("no WorldName")
	}
	s.Tick()
	s.ReceivePacket(&game.ClientboundAddEntity{EntityID: 123, UUID: simtest.UUID(0xa2b3c4d5e6f7), EntityType: registry.EntityKindArmorStand})
	s.ReceivePacket(&game.ClientboundStartConfiguration{})
	s.Tick()
	if !s.Client.InConfig() {
		t.Fatal("should be in the configuration state")
	}
}

func TestReceiveStartConfigPacket(t *testing.T) {
	s := simtest.New(packetid.Play)
	s.ReceivePacket(simtest.DefaultLoginPacket(s))
	s.Tick()
	if !s.Client.LoggedIn() {
		t.Fatal("no WorldName")
	}
	s.Tick()
	s.ReceivePacket(&game.ClientboundStartConfiguration{})
	s.Tick()
	if !s.Client.InConfig() {
		t.Fatal("should be in the configuration state")
	}
}

func TestReplyToPingWithPong(t *testing.T) {
	s := simtest.NewWithOptions(packetid.Configuration, client.Options{EmitSent: true})
	pongs := func(state packetid.State, id uint32) int {
		t.Helper()
		n := 0
		for _, e := range s.Events() {
			sent, ok := e.(client.SentPacketEvent)
			if !ok || sent.State != state {
				continue
			}
			var got uint32
			switch p := sent.Packet.(type) {
			case *config.ServerboundPong:
				got = p.PingID
			case *game.ServerboundPong:
				got = p.PingID
			default:
				continue
			}
			if got != id {
				t.Fatalf("pong id %d, want %d", got, id)
			}
			n++
		}
		return n
	}
	s.Events()
	s.ReceivePacket(&config.ClientboundPing{PingID: 321})
	s.Tick()
	if n := pongs(packetid.Configuration, 321); n != 1 {
		t.Fatalf("config pongs %d, want 1", n)
	}

	simtest.ReceiveDefaultRegistries(s)
	s.ReceivePacket(&config.ClientboundFinishConfiguration{})
	s.Tick()
	s.Events()
	s.Tick()
	s.ReceivePacket(&game.ClientboundPing{PingID: 123})
	s.Tick()
	if n := pongs(packetid.Play, 123); n != 1 {
		t.Fatalf("game pongs %d, want 1", n)
	}
}

func TestSetHealthBeforeLogin(t *testing.T) {
	s := simtest.New(packetid.Configuration)
	joinGame(t, s)
	s.ReceivePacket(&game.ClientboundSetHealth{Health: 15, Food: 20, Saturation: 20})
	s.Tick()
	if h := health(t, s); h != 15 {
		t.Fatalf("health %v, want 15", h)
	}
	s.ReceivePacket(simtest.DefaultLoginPacket(s))
	s.Tick()
	if h := health(t, s); h != 15 {
		t.Fatalf("health after login %v, want 15", h)
	}
}

func TestTicksConnectedIncrementsAndResetsOnDisconnect(t *testing.T) {
	s := simtest.New(packetid.Play)
	s.Tick()
	if s.Client.HasTicksConnected() {
		t.Fatal("TicksConnected before login")
	}
	s.ReceivePacket(simtest.DefaultLoginPacket(s))
	s.Tick()
	if !s.Client.HasTicksConnected() {
		t.Fatal("no TicksConnected after login")
	}
	if n := s.Client.TicksConnected(); n != 1 {
		t.Fatalf("ticks connected %d, want 1", n)
	}
	for expected := uint64(2); expected <= 4; expected++ {
		s.Tick()
		if n := s.Client.TicksConnected(); n != expected {
			t.Fatalf("after %d tick(s) counter should be %d, got %d", expected, expected, n)
		}
	}
	s.Disconnect()
	s.Tick()
	if s.Client.HasTicksConnected() {
		t.Fatal("TicksConnected after disconnecting")
	}
}
