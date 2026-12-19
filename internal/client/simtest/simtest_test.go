package simtest_test

import (
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/client/simtest"
	"azaleajs/internal/core"
	"azaleajs/internal/physics"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

func stoneFloor() *world.ChunkStorage {
	chunks := world.NewDefaultChunkStorage()
	for x := int32(-1); x <= 1; x++ {
		for z := int32(-1); z <= 1; z++ {
			chunks.Upsert(core.ChunkPos{X: x, Z: z}, world.NewChunk())
		}
	}
	stone := block.Default(registry.BlockKindStone)
	for x := int32(-16); x < 32; x++ {
		for z := int32(-16); z < 32; z++ {
			chunks.SetBlockState(core.BlockPos{X: x, Y: 63, Z: z}, stone)
		}
	}
	return chunks
}

func TestPlayerSimulationWalks(t *testing.T) {
	s := simtest.NewPlayerSimulation(stoneFloor(), core.Vec3{X: 0.5, Y: 64, Z: 0.5})
	for range 5 {
		s.Tick()
	}
	if !s.Physics().OnGround {
		t.Fatal("the player should stand on the floor")
	}
	s.Walk(physics.WalkForward)
	for range 20 {
		s.Tick()
	}
	pos := s.Position()
	if pos.Z <= 2 || pos.Y != 64 {
		t.Fatalf("the player should have walked south, at %v", pos)
	}
	if s.World() == nil || s.Menu() == nil {
		t.Fatal("no world or menu")
	}
}

func TestPlayerSimulationMines(t *testing.T) {
	chunks := stoneFloor()
	target := core.BlockPos{X: 0, Y: 64, Z: 1}
	chunks.SetBlockState(target, block.Default(registry.BlockKindDirt))
	s := simtest.NewPlayerSimulation(chunks, core.Vec3{X: 0.5, Y: 64, Z: 0.5})
	s.Tick()
	s.LookAt(target.Center())
	s.StartMining(target)
	s.Tick()
	if !s.IsMining() {
		t.Fatal("should be mining")
	}
	for i := 0; i < 40 && s.IsMining(); i++ {
		s.Tick()
	}
	if state, _ := s.World().GetBlockState(target); !state.IsAir() {
		t.Fatalf("the dirt should be broken, is %v", state)
	}
	s.Reset(core.Vec3{X: 3.5, Y: 64, Z: 3.5})
	if got := s.Position(); got != (core.Vec3{X: 3.5, Y: 64, Z: 3.5}) {
		t.Fatalf("reset to %v", got)
	}
}
