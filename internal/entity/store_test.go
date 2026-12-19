package entity

import (
	"sync"
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

var world0 = world.NewWorldName("minecraft:overworld")

func lookup(t *testing.T, kind registry.BlockKind, props map[string]string) block.State {
	t.Helper()
	s, ok := block.Lookup(kind, props)
	if !ok {
		t.Fatalf("no state %s %v", kind, props)
	}
	return s
}

func testWorld() *world.World {
	w := world.NewWorld(world0, 384, -64, nil)
	w.Chunks.Upsert(core.ChunkPos{}, world.NewChunk())
	return w
}

// azalea's test_is_trapdoor_useable_as_ladder.
func TestIsTrapdoorUsableAsLadder(t *testing.T) {
	w := testWorld()
	w.SetBlockState(core.BlockPos{}, block.Default(registry.BlockKindStone))
	w.SetBlockState(core.BlockPos{}, lookup(t, registry.BlockKindLadder, map[string]string{"facing": "east"}))
	trapdoor := lookup(t, registry.BlockKindOakTrapdoor, map[string]string{"facing": "east", "half": "bottom", "open": "true"})
	w.SetBlockState(core.BlockPos{Y: 1}, trapdoor)
	state, _ := w.GetBlockState(core.BlockPos{Y: 1})
	if !IsTrapdoorUsableAsLadder(w, state, core.BlockPos{Y: 1}) {
		t.Error("an open trapdoor over a ladder facing the same way is a ladder")
	}
	if !IsClimbable(w, core.BlockPos{Y: 1}, nil) || !IsClimbable(w, core.BlockPos{}, nil) || IsClimbable(w, core.BlockPos{Y: 2}, nil) {
		t.Error("IsClimbable")
	}
	closed := lookup(t, registry.BlockKindOakTrapdoor, map[string]string{"facing": "east", "open": "false"})
	if IsTrapdoorUsableAsLadder(w, closed, core.BlockPos{Y: 1}) {
		t.Error("a closed trapdoor is not a ladder")
	}
	west := lookup(t, registry.BlockKindOakTrapdoor, map[string]string{"facing": "west", "open": "true"})
	if IsTrapdoorUsableAsLadder(w, west, core.BlockPos{Y: 1}) {
		t.Error("a trapdoor facing away from the ladder is not a ladder")
	}
	if IsTrapdoorUsableAsLadder(w, trapdoor, core.BlockPos{Y: 5}) {
		t.Error("a trapdoor over air is not a ladder")
	}
	e := New(core.UUID{1}, 1, core.Vec3{X: 0.5, Y: 1, Z: 0.5}, registry.EntityKindPlayer, world0)
	e.UpdateOnClimbable(w, core.Survival, nil)
	if !e.OnClimbable {
		t.Error("on the trapdoor")
	}
	e.OnClimbable = false
	e.UpdateOnClimbable(w, core.Spectator, nil)
	if e.OnClimbable {
		t.Error("spectators never climb")
	}
}

func TestEntityComponents(t *testing.T) {
	w := testWorld()
	e := New(core.UUID{1}, 7, core.Vec3{X: 1.5, Y: 70, Z: 14.5}, registry.EntityKindPlayer, world0)
	if e.EyeHeight() != float64(float32(1.62)) || e.EyePosition().Y != 70+float64(float32(1.62)) {
		t.Errorf("eye %v", e.EyeHeight())
	}
	if e.Physics.BoundingBox.Max.Y != 70+float64(float32(1.8)) {
		t.Errorf("box %+v", e.Physics.BoundingBox)
	}
	if h, ok := e.Health(); !ok || h != 1 {
		t.Errorf("health %v %v", h, ok)
	}
	err := e.ApplyMetadata(MetadataItems{{Index: 6, Value: PoseCrouching}})
	if err != nil {
		t.Fatal(err)
	}
	if !e.Crouching || e.Dimensions.Height != 1.5 || e.Physics.BoundingBox.Max.Y != 70+float64(float32(1.5)) {
		t.Errorf("crouching %v %+v", e.Crouching, e.Dimensions)
	}
	e.Local = true
	e.Crouching = false
	e.ApplyMetadata(MetadataItems{{Index: 6, Value: PoseCrouching}})
	if e.Crouching {
		t.Error("a bot's own crouching is its input, not its pose")
	}
	e.ApplyMetadata(MetadataItems{{Index: metaIndex(t, registry.EntityKindPlayer, "DATA_HEALTH_ID"), Value: FloatValue(0)}})
	if !e.Dead {
		t.Error("health 0 is dead")
	}
	e.ApplyMetadata(MetadataItems{{Index: metaIndex(t, registry.EntityKindPlayer, "DATA_HEALTH_ID"), Value: FloatValue(20)}})
	if !e.Dead {
		t.Error("dead entities stay dead")
	}

	e.Handle = 1
	w.AddEntityToChunk(e.ChunkPos, e.Handle)
	look := core.LookDirection{YRot: 90, XRot: 10}
	e.Move(&core.PositionDelta8{XA: 4096 * 2, ZA: 4096 * 7}, &look, true, w)
	if e.Position != (core.Vec3{X: 3.5, Y: 70, Z: 21.5}) || e.Look != look || !e.Physics.OnGround {
		t.Errorf("after move %+v %+v", e.Position, e.Look)
	}
	if e.ChunkPos != (core.ChunkPos{X: 0, Z: 1}) || len(w.EntitiesInChunk(core.ChunkPos{Z: 1})) != 1 || len(w.EntitiesInChunk(core.ChunkPos{})) != 0 {
		t.Errorf("chunk index %v", e.ChunkPos)
	}
	e.Move(&core.PositionDelta8{YA: -4096}, nil, false, w)
	if e.Position.Y != 69 || e.Look != look || e.Physics.OnGround || !e.Physics.LastOnGround {
		t.Errorf("second move %+v", e.Position)
	}

	before := e.Position
	e.Teleport(core.PositionMoveRotation{Pos: core.Vec3{X: 1, Y: 2, Z: 3}, LookDirection: core.LookDirection{YRot: 5}},
		core.RelativeMovements{X: true, Y: true, Z: true, YRot: true}, w)
	if e.Position != before.Add(core.Vec3{X: 1, Y: 2, Z: 3}) || e.Look.YRot != 95 || e.Physics.OldPosition != before {
		t.Errorf("teleport %+v %+v", e.Position, e.Look)
	}
	e.Local = false
	e.SyncPosition(core.Vec3{X: 100, Y: 64, Z: 100}, core.LookDirection{}, true, w)
	if e.Position != (core.Vec3{X: 100, Y: 64, Z: 100}) || e.Physics.VecDeltaCodec.Base() != e.Position {
		t.Errorf("sync %+v", e.Position)
	}
	e.Local = true
	e.SyncPosition(core.Vec3{X: 5, Y: 5, Z: 5}, core.LookDirection{}, true, w)
	if e.Position.X != 100 || e.Physics.VecDeltaCodec.Base().X != 5 {
		t.Error("a bot's own position is not synced")
	}
}

func TestFluidOnEyes(t *testing.T) {
	w := testWorld()
	water := block.Default(registry.BlockKindWater)
	for y := int32(64); y < 66; y++ {
		w.SetBlockState(core.BlockPos{Y: y}, water)
	}
	e := New(core.UUID{1}, 1, core.Vec3{X: 0.5, Y: 64, Z: 0.5}, registry.EntityKindPlayer, world0)
	e.UpdateFluidOnEyes(w)
	if e.FluidOnEyes != FluidWater {
		t.Errorf("under water: %v", e.FluidOnEyes)
	}
	e.Position.Y = 65
	e.UpdateFluidOnEyes(w)
	if e.FluidOnEyes != FluidEmpty {
		t.Errorf("head out of the water: %v", e.FluidOnEyes)
	}
	attrs := NewAttributes(registry.EntityKindPlayer)
	e.Position.Y = 64
	e.UpdateFluidOnEyes(w)
	m := Miner{Attributes: &attrs, FluidOnEyes: e.FluidOnEyes, OnGround: true}
	if got := m.DestroySpeed(registry.BlockKindDirt); got != 0.2 {
		t.Errorf("by hand under water: %v", got)
	}
	e.UpdateInLoadedChunk(w)
	if !e.InLoadedChunk {
		t.Error("in a loaded chunk")
	}
	e.Position.X = 1000
	e.UpdateInLoadedChunk(w)
	if e.InLoadedChunk {
		t.Error("outside the loaded chunk")
	}
}

func TestLookVectors(t *testing.T) {
	v := ViewVector(core.LookDirection{})
	if !near(v.Z, 1) || !near(v.X, 0) || !near(v.Y, 0) {
		t.Errorf("looking south %+v", v)
	}
	v = ViewVector(core.LookDirection{XRot: 90})
	if v.Y > -0.999 {
		t.Errorf("looking down %+v", v)
	}
	in := InputVector(core.LookDirection{YRot: 90}, 0.1, core.Vec3{Z: 1})
	if in.X > -0.0999 || in.Z > 1e-6 {
		t.Errorf("forward facing west %+v", in)
	}
	if InputVector(core.LookDirection{}, 1, core.Vec3{}) != (core.Vec3{}) {
		t.Error("no input")
	}
	var p Physics
	MoveRelative(&p, core.LookDirection{}, 0.02, core.Vec3{X: 3, Z: 4})
	if !near(p.Velocity.Length(), 0.02) {
		t.Errorf("normalised input %+v", p.Velocity)
	}
	if OnPosLegacy(core.Vec3{X: 0.5, Y: 64, Z: -0.5}) != (core.BlockPos{X: 0, Y: 63, Z: -1}) {
		t.Error("OnPosLegacy")
	}
}

func TestIDIndex(t *testing.T) {
	x := NewIDIndex()
	x.Insert(1, 10)
	x.Insert(2, 20)
	x.Insert(1, 30)
	if e, _ := x.Get(1); e != 30 || x.ContainsEntity(10) || x.Len() != 2 {
		t.Errorf("replacing an id: %v", e)
	}
	x.Insert(3, 20)
	if x.Contains(2) {
		t.Error("an entity under a new id keeps its old one")
	}
	if id, ok := x.GetByEntity(20); !ok || id != 3 {
		t.Errorf("GetByEntity %v", id)
	}
	if _, ok := x.RemoveByEntity(20); !ok || x.Contains(3) {
		t.Error("RemoveByEntity")
	}
	if e, ok := x.RemoveByID(1); !ok || e != 30 || x.Len() != 0 {
		t.Error("RemoveByID")
	}
}

type bot struct {
	*Viewer
}

func newBot(store *Store, w *world.World, uuid byte, id core.MinecraftEntityID) bot {
	v := &Viewer{Store: store, World: w, Partial: world.NewPartialWorld(8, world.NoEntity), IDs: NewIDIndex()}
	v.AddLocal(New(core.UUID{uuid}, id, core.Vec3{X: 0.5, Y: 64, Z: 0.5}, registry.EntityKindPlayer, world0))
	return bot{v}
}

func (b bot) position(t *testing.T, h world.Entity) core.Vec3 {
	t.Helper()
	var pos core.Vec3
	if !b.Store.View(h, func(e *Entity) { pos = e.Position }) {
		t.Fatalf("entity %d is gone", h)
	}
	return pos
}

// Patch 0013: bots sharing a world apply each update to an entity they both
// see once, and the one still seeing it takes over when the other unloads it.
func TestSharedWorldUpdates(t *testing.T) {
	store := NewStore()
	w := testWorld()
	a := newBot(store, w, 1, 1)
	b := newBot(store, w, 2, 2)
	zombie := Spawn{ID: 100, UUID: core.UUID{100}, Kind: registry.EntityKindZombie, Position: core.Vec3{X: 4, Y: 64, Z: 4}}
	h, isNew := a.AddEntity(zombie)
	if !isNew {
		t.Fatal("first add is new")
	}
	if hb, isNew := b.AddEntity(zombie); isNew || hb != h {
		t.Fatalf("second add: %v %v", hb, isNew)
	}
	if store.Len() != 3 {
		t.Errorf("store has %d entities", store.Len())
	}
	if got, _ := store.UUIDs().Get(core.UUID{100}); got != h {
		t.Error("uuid index")
	}
	step := &core.PositionDelta8{XA: 4096}
	applied := 0
	for range 3 {
		if a.MoveEntity(100, step, nil, true) {
			applied++
		}
		if b.MoveEntity(100, step, nil, true) {
			applied++
		}
	}
	if applied != 3 || a.position(t, h).X != 7 {
		t.Errorf("%d of 6 moves applied, x %v", applied, a.position(t, h).X)
	}
	a.RemoveEntities(100)
	if !store.Has(h) || a.IDs.Contains(100) {
		t.Fatal("the zombie leaves the store while b still sees it")
	}
	if !b.MoveEntity(100, step, nil, true) || a.position(t, h).X != 8 {
		t.Error("b takes over the zombie's updates")
	}
	if !b.SetEntityMotion(100, core.Vec3{Y: 0.5}) {
		t.Error("motion")
	}
	applied2, err := b.SetEntityData(100, MetadataItems{{Index: metaIndex(t, registry.EntityKindZombie, "DATA_BABY_ID"), Value: BooleanValue(true)}})
	if err != nil || !applied2 {
		t.Fatal(err)
	}
	store.View(h, func(e *Entity) {
		if !e.Metadata.(*ZombieMetadata).ZombieBaby || e.Physics.Velocity.Y != 0.5 {
			t.Error("data and motion")
		}
		if _, ok := e.LoadedBy[b.Self]; !ok || len(e.LoadedBy) != 1 {
			t.Errorf("loaded by %v", e.LoadedBy)
		}
	})
	if _, isNew := a.AddEntity(zombie); isNew {
		t.Error("a loads the zombie again")
	}
	applied = 0
	for range 2 {
		if b.MoveEntity(100, step, nil, true) {
			applied++
		}
		if a.MoveEntity(100, step, nil, true) {
			applied++
		}
	}
	if applied != 2 || a.position(t, h).X != 10 {
		t.Errorf("after reloading: %d applied, x %v", applied, a.position(t, h).X)
	}
	b.RemoveEntities(100)
	a.RemoveEntities(100)
	if store.Has(h) || store.UUIDs().Contains(core.UUID{100}) {
		t.Error("the zombie stays after both bots unload it")
	}
	if _, ok := w.EntityByID(100); ok || len(w.EntitiesInChunk(core.ChunkPos{})) != 2 {
		t.Errorf("world index %v", w.EntitiesInChunk(core.ChunkPos{}))
	}
}

func TestBotsSeeEachOther(t *testing.T) {
	store := NewStore()
	w := testWorld()
	a := newBot(store, w, 1, 1)
	b := newBot(store, w, 2, 2)
	if _, isNew := b.AddEntity(Spawn{ID: 1, UUID: core.UUID{1}, Kind: registry.EntityKindPlayer, Position: core.Vec3{X: 0.5, Y: 64, Z: 0.5}}); isNew {
		t.Fatal("b sees a's own entity, not a copy")
	}
	if b.SyncEntityPosition(1, core.Vec3{X: 50, Y: 64, Z: 50}, core.LookDirection{}, true) {
		t.Error("b updates a's own entity")
	}
	if !a.SyncEntityPosition(1, core.Vec3{X: 50, Y: 64, Z: 50}, core.LookDirection{}, true) {
		t.Error("a always updates itself")
	}
	if a.position(t, a.Self).X != 0.5 {
		t.Error("a's position is its own")
	}
	if !a.UpdateMobEffect(1, registry.MobEffectSpeed, MobEffectData{Amplifier: 0}) {
		t.Error("effect")
	}
	store.View(a.Self, func(e *Entity) {
		if _, ok := e.Effects[registry.MobEffectSpeed]; !ok {
			t.Error("speed missing")
		}
	})
	if !a.RemoveMobEffect(1, registry.MobEffectSpeed) {
		t.Error("remove effect")
	}
	b.AddEntity(Spawn{ID: 300, UUID: core.UUID{3}, Kind: registry.EntityKindPig, Position: core.Vec3{X: 1, Y: 64, Z: 1}})
	b.Leave()
	if !store.Has(a.Self) || !store.Has(b.Self) || store.Len() != 2 || b.IDs.Len() != 0 {
		t.Errorf("after b leaves: %d entities", store.Len())
	}
	store.View(a.Self, func(e *Entity) {
		if _, ok := e.LoadedBy[b.Self]; ok {
			t.Error("b still loads a")
		}
	})
}

func TestStoreConcurrent(t *testing.T) {
	store := NewStore()
	var handles []world.Entity
	for i := range 64 {
		handles = append(handles, store.Insert(New(core.UUID{byte(i)}, core.MinecraftEntityID(i), core.Vec3{}, registry.EntityKindPig, world0)))
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 100 {
				for _, h := range handles {
					store.Update(h, func(e *Entity) { e.Position.X++ })
				}
			}
		})
	}
	wg.Wait()
	total := 0.0
	store.Each(func(e *Entity) bool {
		total += e.Position.X
		return true
	})
	if total != 64*800 {
		t.Errorf("total %v", total)
	}
	if _, ok := store.Remove(handles[0]); !ok || store.Len() != 63 || store.Has(handles[0]) {
		t.Error("remove")
	}
}

// Two bots that load an entity before its first update apply that update
// once, whichever gets it first.
func TestSharedWorldFirstUpdate(t *testing.T) {
	for _, bFirst := range []bool{false, true} {
		store := NewStore()
		w := testWorld()
		a := newBot(store, w, 1, 1)
		b := newBot(store, w, 2, 2)
		pig := Spawn{ID: 5, UUID: core.UUID{5}, Kind: registry.EntityKindPig, Position: core.Vec3{X: 2, Y: 64, Z: 2}}
		h, _ := a.AddEntity(pig)
		b.AddEntity(pig)
		first, second := a, b
		if bFirst {
			first, second = b, a
		}
		step := &core.PositionDelta8{ZA: 4096}
		if !first.MoveEntity(5, step, nil, true) || second.MoveEntity(5, step, nil, true) {
			t.Errorf("b first %v: the first update did not land once", bFirst)
		}
		if z := a.position(t, h).Z; z != 3 {
			t.Errorf("b first %v: z %v", bFirst, z)
		}
	}
}
