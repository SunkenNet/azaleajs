package pathfinder

import (
	"math"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/inventory"
	"azaleajs/internal/item"
	"azaleajs/internal/physics"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

type placedBlock struct {
	pos   core.BlockPos
	state string
}

type simulationTestWorld struct {
	name       string
	start, end core.BlockPos
	stone      []core.BlockPos
	extra      []placedBlock
	mining     bool
}

func bp(x, y, z int32) core.BlockPos { return core.BlockPos{X: x, Y: y, Z: z} }

// simulationTestWorlds are the worlds of azalea's pathfinder tests.rs,
// whose tests simulate a client following the path.
var simulationTestWorlds = []simulationTestWorld{
	{name: "sim_simple_forward", start: bp(0, 71, 0), end: bp(0, 71, 1),
		stone: []core.BlockPos{bp(0, 70, 0), bp(0, 70, 1)}},
	{name: "sim_double_diagonal_with_walls", start: bp(0, 71, 0), end: bp(2, 71, 2),
		stone: []core.BlockPos{bp(0, 70, 0), bp(1, 70, 1), bp(2, 70, 2), bp(1, 72, 0), bp(2, 72, 1)}},
	{name: "sim_jump_with_sideways_momentum", start: bp(0, 71, 3), end: bp(5, 76, 0),
		stone: []core.BlockPos{bp(0, 70, 3), bp(0, 70, 2), bp(0, 70, 1), bp(0, 70, 0), bp(1, 71, 0), bp(2, 72, 0), bp(3, 73, 0), bp(4, 74, 0), bp(5, 75, 0)}},
	{name: "sim_parkour_2_block_gap", start: bp(0, 71, 0), end: bp(0, 71, 3),
		stone: []core.BlockPos{bp(0, 70, 0), bp(0, 70, 3)}},
	{name: "sim_descend_and_parkour_2_block_gap", start: bp(0, 71, 0), end: bp(3, 67, 4),
		stone: []core.BlockPos{bp(0, 70, 0), bp(0, 69, 1), bp(0, 68, 2), bp(0, 67, 3), bp(0, 66, 4), bp(3, 66, 4)}},
	{name: "sim_small_descend_and_parkour_2_block_gap", start: bp(0, 71, 0), end: bp(0, 70, 5),
		stone: []core.BlockPos{bp(0, 70, 0), bp(0, 70, 1), bp(0, 69, 2), bp(0, 69, 5)}},
	{name: "sim_quickly_descend", start: bp(0, 71, 0), end: bp(0, 68, 3),
		stone: []core.BlockPos{bp(0, 70, 0), bp(0, 69, 1), bp(0, 68, 2), bp(0, 67, 3)}},
	{name: "sim_2_gap_ascend_thrice", start: bp(0, 71, 0), end: bp(3, 74, 0),
		stone: []core.BlockPos{bp(0, 70, 0), bp(0, 71, 3), bp(3, 72, 3), bp(3, 73, 0)}},
	{name: "sim_consecutive_3_gap_parkour", start: bp(0, 71, 0), end: bp(4, 71, 12),
		stone: []core.BlockPos{bp(0, 70, 0), bp(0, 70, 4), bp(0, 70, 8), bp(0, 70, 12), bp(4, 70, 12)}},
	{name: "sim_jumps_with_more_sideways_momentum", start: bp(0, 71, 0), end: bp(4, 74, 9),
		stone: []core.BlockPos{bp(0, 70, 0), bp(0, 70, 1), bp(0, 70, 2), bp(0, 71, 3), bp(0, 72, 6), bp(0, 73, 9), bp(2, 73, 9), bp(4, 73, 9)}},
	{name: "sim_mine_through_non_colliding_block", start: bp(0, 72, 1), end: bp(0, 70, 0), mining: true,
		stone: []core.BlockPos{bp(0, 71, 1)},
		extra: []placedBlock{{bp(0, 71, 0), "sculk_vein"}, {bp(0, 70, 0), "grass_block"}, {bp(0, 69, 0), "tnt"}}},
}

func newTestWorld(t *testing.T, stone []core.BlockPos, extra []placedBlock) *world.World {
	t.Helper()
	partial := world.NewPartialChunkStorage(8)
	storage := world.NewDefaultChunkStorage()
	for _, p := range stone {
		partial.Set(p.ChunkPos(), world.NewChunk(), storage)
	}
	for _, e := range extra {
		partial.Set(e.pos.ChunkPos(), world.NewChunk(), storage)
	}
	for _, p := range stone {
		storage.SetBlockState(p, block.Default(registry.BlockKindStone))
	}
	for _, e := range extra {
		storage.SetBlockState(e.pos, parityState(t, e.state))
	}
	t.Cleanup(func() { _ = partial })
	return world.NewWorldWithChunks(world.NewWorldName("minecraft:overworld"), storage, nil)
}

// TestSimulationWorldsHavePaths searches the worlds of azalea's simulation
// tests with their options; following the paths needs a simulated client.
func TestSimulationWorldsHavePaths(t *testing.T) {
	for _, sim := range simulationTestWorlds {
		t.Run(sim.name, func(t *testing.T) {
			w := newTestWorld(t, sim.stone, sim.extra)
			opts := NewOpts()
			opts.AllowMining = sim.mining
			opts.MinTimeout = TimeoutNodes(1_000_000)
			opts.MaxTimeout = TimeoutNodes(5_000_000)
			var menu *inventory.Menu
			if sim.mining {
				menu = inventory.NewPlayerMenu()
			}
			var gotoID atomic.Uint64
			event := CalculatePath(CalculatePathCtx{
				Start: sim.start, Goal: BlockPosGoal{sim.end}, World: w, GotoID: &gotoID,
				Mining: NewMiningCache(menu), Opts: opts,
			})
			if event == nil || event.IsPartial || len(event.Path) == 0 {
				t.Fatalf("no complete path: %+v", event)
			}
			if last := event.Path[len(event.Path)-1].Target; last != sim.end {
				t.Errorf("path ends at %v, want %v", last, sim.end)
			}
		})
	}
}

func TestWeightedNodeOrder(t *testing.T) {
	for _, c := range []struct {
		a, b weightedNode
		want int
	}{
		{weightedNode{}, weightedNode{}, 0},
		// a higher f orders below a lower f
		{weightedNode{f: 1}, weightedNode{f: 0}, -1},
		// with equal f, a higher g orders above
		{weightedNode{g: 1}, weightedNode{}, 1},
	} {
		if got := compareNodes(c.a, c.b); got != c.want {
			t.Errorf("compareNodes(%+v, %+v) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestFallNBlocksCost(t *testing.T) {
	for i := range 4 {
		a, b := FallNBlocksCost[i], distanceToTicks(float32(i))
		if math.Abs(float64(a-b)) >= 0.1 {
			t.Errorf("%v != %v", a, b)
		}
	}
}

func singleChunkWorld(t *testing.T, stone ...core.BlockPos) *world.World {
	t.Helper()
	partial := world.NewPartialChunkStorage(8)
	storage := world.NewDefaultChunkStorage()
	partial.Set(core.ChunkPos{}, world.NewChunk(), storage)
	for _, p := range stone {
		partial.SetBlockState(p, block.Default(registry.BlockKindStone), storage)
	}
	t.Cleanup(func() { _ = partial })
	return world.NewWorldWithChunks(world.NewWorldName("minecraft:overworld"), storage, nil)
}

func TestIsPassableAndSolid(t *testing.T) {
	ctx := NewCachedWorld(singleChunkWorld(t, bp(0, 0, 0)), core.BlockPos{})
	defer ctx.Release()
	stone, air := bp(0, 0, 0), bp(0, 1, 0)
	if ctx.isBlockPosPassable(stone) || !ctx.isBlockPosPassable(air) {
		t.Error("stone is passable or air is not")
	}
	if !ctx.isBlockPosSolid(stone) || ctx.isBlockPosSolid(air) {
		t.Error("stone is not solid or air is")
	}
}

func TestIsStandable(t *testing.T) {
	ctx := NewCachedWorld(singleChunkWorld(t, bp(0, 0, 0)), core.BlockPos{})
	defer ctx.Release()
	standable := func(p core.BlockPos) bool { return ctx.IsStandable(RelBlockPosFromOrigin(core.BlockPos{}, p)) }
	if !standable(bp(0, 1, 0)) {
		t.Error("cannot stand on stone")
	}
	if standable(bp(0, 0, 0)) {
		t.Error("can stand in stone")
	}
	if standable(bp(0, 2, 0)) {
		t.Error("can stand on air")
	}
}

func TestCannotReachBlockThroughWallWhenYIsNegative(t *testing.T) {
	const y = -8
	w := singleChunkWorld(t,
		bp(1, y, 0), bp(1, y+1, 0),
		bp(0, y, 1), bp(0, y+1, 1),
		bp(1, y, 1),
	)
	if CanReachBlock(w, bp(0, y, 0), bp(1, y, 1)) {
		t.Error("reached a block through a wall")
	}
}

func TestPointLineDistance(t *testing.T) {
	start, end := core.Vec3{}, core.Vec3{X: 10}
	for _, c := range []struct {
		point core.Vec3
		want  float64
	}{
		{core.Vec3{X: 5, Z: 3}, 3},
		{core.Vec3{X: -4, Z: 3}, 5},
		{core.Vec3{X: 13, Z: 4}, 5},
	} {
		if got := PointLineDistance3D(c.point, start, end); got != c.want {
			t.Errorf("distance from %v = %v, want %v", c.point, got, c.want)
		}
	}
	if got := PointLineDistance1D(5, 7, 2); got != 0 {
		t.Errorf("inside = %v", got)
	}
	if got := PointLineDistance1D(9, 7, 2); got != 2 {
		t.Errorf("above = %v", got)
	}
	if got := PointLineDistance1D(-1, 7, 2); got != 3 {
		t.Errorf("below = %v", got)
	}
}

// fakeBot stands still unless a test moves it, and records what the
// pathfinder asks of it.
type fakeBot struct {
	w       *world.World
	pos     core.Vec3
	ph      physics.Physics
	menu    *inventory.Menu
	walk    physics.WalkDirection
	sprint  physics.SprintDirection
	jumps   int
	crouch  bool
	slot    uint8
	mining  []core.BlockPos
	lookAts []core.Vec3
}

func newFakeBot(w *world.World, at core.BlockPos) *fakeBot {
	b := &fakeBot{w: w, pos: at.CenterBottom(), menu: inventory.NewPlayerMenu()}
	b.ph.OnGround = true
	return b
}

func (b *fakeBot) Position() core.Vec3              { return b.pos }
func (b *fakeBot) Physics() *physics.Physics        { return &b.ph }
func (b *fakeBot) World() *world.World              { return b.w }
func (b *fakeBot) Menu() *inventory.Menu            { return b.menu }
func (b *fakeBot) Mining() (core.BlockPos, bool)    { return core.BlockPos{}, false }
func (b *fakeBot) LookAt(p core.Vec3)               { b.lookAts = append(b.lookAts, p) }
func (b *fakeBot) Walk(d physics.WalkDirection)     { b.walk = d }
func (b *fakeBot) Sprint(d physics.SprintDirection) { b.sprint = d }
func (b *fakeBot) Jump()                            { b.jumps++ }
func (b *fakeBot) SetCrouching(c bool)              { b.crouch = c }
func (b *fakeBot) SetSelectedHotbarSlot(s uint8)    { b.slot = s }
func (b *fakeBot) StartMining(p core.BlockPos)      { b.mining = append(b.mining, p) }

// frame is azalea's app update: the frame systems, then a game tick.
func frame(p *Pathfinder, bot Bot) {
	p.Update(bot)
	p.Tick(bot)
}

// pathfinderWithRecalculationPending has a goal in the air over a floor, so
// it has no path and writes a recalculation every tick. It runs until one
// is waiting to be handled: calculating, but no search running.
func pathfinderWithRecalculationPending(t *testing.T) (*Pathfinder, *fakeBot) {
	t.Helper()
	w := singleChunkWorld(t, bp(0, 70, 0), bp(1, 70, 0))
	bot := newFakeBot(w, bp(0, 71, 0))
	p := New()
	opts := NewOpts()
	opts.AllowMining = false
	opts.MinTimeout = TimeoutNodes(1_000_000)
	opts.MaxTimeout = TimeoutNodes(5_000_000)
	p.GotoWithOpts(BlockPosGoal{bp(0, 90, 0)}, opts)
	deadline := time.Now().Add(10 * time.Second)
	for {
		frame(p, bot)
		p.mu.Lock()
		pending := p.goal != nil && p.isCalculating && p.compute == nil
		p.mu.Unlock()
		if pending {
			return p, bot
		}
		if time.Now().After(deadline) {
			t.Fatal("no recalculation was written")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestAStopIsNotUndoneByAPendingRecalculation(t *testing.T) {
	p, bot := pathfinderWithRecalculationPending(t)
	p.Stop(true)
	frame(p, bot)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.goal != nil {
		t.Error("the recalculation handled after the stop set the goal again")
	}
	if p.isCalculating {
		t.Error("still calculating")
	}
	if p.compute != nil {
		t.Error("still searching")
	}
}

func TestAGotoAfterAStopInTheSameFrameStillRuns(t *testing.T) {
	p, bot := pathfinderWithRecalculationPending(t)
	p.Stop(true)
	p.Goto(BlockPosGoal{bp(1, 71, 0)})
	frame(p, bot)
	goal, ok := p.Goal()
	if !ok {
		t.Fatal("the goto after the stop did not set its goal")
	}
	if !goal.Success(bp(1, 71, 0)) {
		t.Error("the goal is not the goto's")
	}
}

func TestStopWithoutPathClearsGoal(t *testing.T) {
	p, bot := pathfinderWithRecalculationPending(t)
	if p.IsExecutingPath() {
		t.Skip("the search left a path")
	}
	p.Stop(false)
	frame(p, bot)
	if !p.IsGotoTargetReached() {
		t.Error("a stop without a path left the goal or the calculation")
	}
}

func flatWorld(t *testing.T, radius int32) *world.World {
	t.Helper()
	partial := world.NewPartialChunkStorage(8)
	storage := world.NewDefaultChunkStorage()
	for x := -1 - radius>>4; x <= radius>>4; x++ {
		for z := -1 - radius>>4; z <= radius>>4; z++ {
			partial.Set(core.ChunkPos{X: x, Z: z}, world.NewChunk(), storage)
		}
	}
	for x := -radius; x <= radius; x++ {
		for z := -radius; z <= radius; z++ {
			storage.SetBlockState(bp(x, 63, z), block.Default(registry.BlockKindStone))
		}
	}
	t.Cleanup(func() { _ = partial })
	return world.NewWorldWithChunks(world.NewWorldName("minecraft:overworld"), storage, nil)
}

// TestFollowPathReachesGoal drives the frame and tick systems with a bot
// that is moved straight to each node it walks to.
func TestFollowPathReachesGoal(t *testing.T) {
	w := flatWorld(t, 20)
	bot := newFakeBot(w, bp(0, 64, 0))
	p := New()
	var found []*PathFoundEvent
	p.OnPathFound = func(e *PathFoundEvent) { found = append(found, e) }
	goal := BlockPosGoal{bp(12, 64, -7)}
	p.Goto(goal)
	// the goto is handled on the next frame
	frame(p, bot)
	deadline := time.Now().Add(10 * time.Second)
	visited := 0
	for !p.IsGotoTargetReached() {
		if time.Now().After(deadline) {
			t.Fatal("goal not reached")
		}
		frame(p, bot)
		if e, ok := p.Executing(); ok && len(e.Path) > 0 {
			bot.pos = e.Path[0].Target.CenterBottom()
			visited++
		}
		time.Sleep(time.Millisecond)
	}
	if PlayerPosToBlockPos(bot.pos) != goal.Pos {
		t.Errorf("stopped at %v", bot.pos)
	}
	if len(found) == 0 || found[0].IsPartial {
		t.Errorf("found %d paths", len(found))
	}
	if visited == 0 || bot.walk != physics.WalkNone || len(bot.lookAts) == 0 {
		t.Errorf("visited %d nodes, walk %v, %d looks", visited, bot.walk, len(bot.lookAts))
	}
	if p.IsExecutingPath() {
		t.Error("still executing a path")
	}
}

// TestAlreadyAtGoal is a goto that is done before it starts.
func TestAlreadyAtGoal(t *testing.T) {
	w := flatWorld(t, 4)
	bot := newFakeBot(w, bp(0, 64, 0))
	p := New()
	p.Goto(BlockPosGoal{bp(0, 64, 0)})
	p.Update(bot)
	if !p.IsGotoTargetReached() || p.IsCalculatingPath() {
		t.Error("a goto to where the bot stands started a calculation")
	}
}

// TestWorldChangeStopsPath clears the path and stops on the next frame
// when the bot's world changes.
func TestWorldChangeStopsPath(t *testing.T) {
	w := flatWorld(t, 20)
	bot := newFakeBot(w, bp(0, 64, 0))
	p := New()
	p.Goto(BlockPosGoal{bp(15, 64, 0)})
	deadline := time.Now().Add(10 * time.Second)
	for !p.IsExecutingPath() {
		if time.Now().After(deadline) {
			t.Fatal("no path")
		}
		p.Update(bot)
		time.Sleep(time.Millisecond)
	}
	bot.w = flatWorld(t, 4)
	p.Update(bot)
	if e, ok := p.Executing(); ok && len(e.Path) != 0 {
		t.Fatalf("path not cleared: %d edges", len(e.Path))
	}
	p.Update(bot)
	if p.IsExecutingPath() {
		t.Error("still executing after the stop")
	}
	if _, ok := p.Goal(); ok {
		t.Error("goal kept after the stop")
	}
}

func TestWalkCostsMatchBlockPricing(t *testing.T) {
	// Feet and head in one section, straddling two sections, outside the
	// loaded chunk, and below the world. Include an offset search origin.
	origin := bp(3, 0, 4)
	w := singleChunkWorld(t, bp(0, 0, 0), bp(1, 15, 0), bp(2, 16, 0), bp(3, 17, 0))
	walk := NewCachedWorld(w, origin)
	defer walk.Release()
	reference := NewCachedWorld(w, origin)
	defer reference.Release()
	mining := NewMiningCache(nil)
	for x := int32(-1); x <= 4; x++ {
		for _, y := range []int32{-65, -64, -1, 0, 1, 14, 15, 16, 17, 18, 319, 320} {
			pos := RelBlockPosFromOrigin(origin, bp(x, y, 0))
			foot := reference.uncachedCostForBreakingBlock(pos, mining)
			head := reference.uncachedCostForBreakingBlock(pos.Up(1), mining)
			if got := walk.CostForBreakingBlock(pos, mining); got != foot {
				t.Errorf("at %v break cost %v, want %v", pos, got, foot)
			}
			if got := walk.CostForPassing(pos, mining); got != foot+head {
				t.Errorf("at %v passage cost %v, want %v", pos, got, foot+head)
			}
			fits := reference.IsBlockPassable(pos) && reference.IsBlockPassable(pos.Up(1))
			if got := walk.IsPassable(pos); got != fits {
				t.Errorf("at %v passable %v, want %v", pos, got, fits)
			}
		}
	}
}

func TestFallDistanceAcrossSections(t *testing.T) {
	w := NewCachedWorld(singleChunkWorld(t, bp(1, -20, 2), bp(2, 15, 2)), bp(1, 0, 2))
	defer w.Release()
	for _, x := range []int16{-2, 0, 1, 2, 15} {
		for _, y := range []int32{-65, -64, -63, -20, -19, -16, 0, 15, 16, 17, 33, 320, 321} {
			pos := RelBlockPos{X: x, Y: y}
			want := uint32(0)
			for p := pos.Down(1); w.IsBlockPassable(p); p = p.Down(1) {
				want++
				if p.Y <= w.minY {
					want = math.MaxUint32
					break
				}
			}
			if got := w.fallDistance(pos, 4); min(got, 4) != min(want, 4) {
				t.Fatalf("bounded fall from %v got %d, full distance %d", pos, got, want)
			}
			if got := w.FallDistance(pos); got != want {
				t.Fatalf("from %v got %d, want %d", pos, got, want)
			}
		}
	}
}

func TestSectionClassesMatchPalette(t *testing.T) {
	for _, count := range []int{1, 16, 17, 33, 65, 129, 257} {
		chunk := world.NewChunk()
		states := &chunk.Sections[4].States
		for i := range sectionBlocks {
			states.Set(i, block.State(i%count))
		}
		storage := world.NewDefaultChunkStorage()
		partial := world.NewPartialChunkStorage(8)
		partial.Set(core.ChunkPos{}, chunk, storage)
		t.Cleanup(func() { _ = partial })
		w := NewCachedWorld(world.NewWorldWithChunks(world.NewWorldName("minecraft:overworld"), storage, nil), core.BlockPos{})
		section := w.section(core.BlockPos{})
		var raw sectionStates
		decodeStates(states, &raw)
		for i, got := range raw {
			if want := uint16(states.Get(i)); got != want {
				t.Fatalf("%d states, cell %d decoded %d, want %d", count, i, got, want)
			}
		}
		for i, got := range section.cells {
			if want := classOf(states.Get(i)); got != want {
				t.Fatalf("%d states, cell %d got %d, want %d", count, i, got, want)
			}
		}
		w.Release()
	}
}

func TestNodeIndexAliasesAndReset(t *testing.T) {
	var index nodeIndex
	for round := range 2 {
		want := make(map[RelBlockPos]uint32)
		for x := -32; x < 32; x++ {
			for z := -16; z < 16; z++ {
				for _, y := range []int32{math.MinInt32, -129, -1, 0, 7, 8, 128, math.MaxInt32} {
					p := RelBlockPos{X: int16(8 * x), Y: y, Z: int16(8 * z)}
					id, ok := index.relax(p, noParent, 1)
					if !ok {
						t.Fatalf("round %d stale node at %v", round, p)
					}
					want[p] = id
				}
			}
		}
		for p, id := range want {
			if _, ok := index.relax(p, 123, 1); ok {
				t.Fatalf("equal cost replaced parent for %v", p)
			}
			got, ok := index.relax(p, 123, 0)
			entry, pos := index.at(id)
			if !ok || entry.cameFrom != 123 || pos != p || got != id {
				t.Fatalf("round %d lookup %v returned %d at %v, want %d", round, p, got, pos, id)
			}
		}
		index.reset()
	}
}

func TestSharedPassage(t *testing.T) {
	mining := NewMiningCache(parityMenu(nil))
	b := sectionClasses{loaded: true, hasPrice: true, common: 5}
	b.cells[0] = classPriced
	if _, ok := b.sharedPassage(0, mining); ok {
		t.Fatal("head has not been priced")
	}
	b.cells[256] = classPriced
	if _, ok := b.sharedPassage(0, NewMiningCache(nil)); ok {
		t.Fatal("walking cannot use a mining price")
	}
	if cost, ok := b.sharedPassage(0, mining); !ok || cost != 10 {
		t.Fatalf("expected two shared prices, got %v %t", cost, ok)
	}
	b.costs = &sectionCosts{0: 5, 256: 7}
	if _, ok := b.sharedPassage(0, mining); ok {
		t.Fatal("ignored different prices")
	}
	if got := (&CachedWorld{}).passage(&b, 0, RelBlockPos{}, mining); got != 12 {
		t.Fatalf("mixed passage cost %v", got)
	}
}

func TestSectionMiningCosts(t *testing.T) {
	origin := bp(3, 0, 4)
	game := singleChunkWorld(t, bp(0, 0, 0), bp(1, 14, 0), bp(1, 15, 0), bp(1, 16, 0), bp(2, 17, 0))
	for _, hotbar := range stateClassMenus {
		view, ref := NewCachedWorld(game, origin), NewCachedWorld(game, origin)
		cache := NewMiningCache(parityMenu(hotbar))
		for range 2 {
			for x := int32(-1); x <= 3; x++ {
				for _, y := range []int32{-65, -64, -1, 0, 1, 13, 14, 15, 16, 17, 18, 319, 320} {
					p := RelBlockPosFromOrigin(origin, bp(x, y, 0))
					want := ref.uncachedCostForBreakingBlock(p, cache) + ref.uncachedCostForBreakingBlock(p.Up(1), cache)
					if got := view.CostForPassing(p, cache); got != want {
						t.Fatalf("passing %v cost %v, want %v", p, got, want)
					}
					if !ref.IsBlockStandable(p.Down(1)) {
						want = inf32
					}
					if got := view.CostForStanding(p, cache); got != want {
						t.Fatalf("standing %v cost %v, want %v", p, got, want)
					}
				}
			}
		}
		view.Release()
		ref.Release()
	}
}

func (w *CachedWorld) uncachedCostForBreakingBlock(rel RelBlockPos, mining *MiningCache) float32 {
	if w.IsBlockPassable(rel) {
		return 0
	}
	return w.nonPassableCost(rel, mining)
}

func TestPricePageBudget(t *testing.T) {
	game := singleChunkWorld(t, bp(1, 0, 1), bp(1, 16, 1), bp(1, 32, 1))
	for _, y := range []int32{0, 16, 32} {
		game.SetBlockState(bp(2, y, 1), block.Default(registry.BlockKindBedrock))
	}
	w := NewCachedWorld(game, core.BlockPos{})
	defer w.Release()
	limit := w.keepCosts
	w.keepCosts = 1
	defer func() { w.keepCosts = limit }()
	cache := NewMiningCache(parityMenu(nil))
	for _, y := range []int32{0, 16, 32} {
		w.CostForBreakingBlock(RelBlockPos{X: 1, Y: y, Z: 1}, cache)
	}
	if w.prices.used != 0 {
		t.Fatal("allocated a price page for a single cost")
	}
	for range 2 {
		for _, y := range []int32{0, 16, 32} {
			for _, x := range []int16{2, 1} {
				p := RelBlockPos{X: x, Y: y, Z: 1}
				if got, want := w.CostForBreakingBlock(p, cache), w.uncachedCostForBreakingBlock(p, cache); got != want {
					t.Fatalf("price of %v is %v, want %v", p, got, want)
				}
			}
		}
	}
	if w.prices.used != 2 {
		t.Fatalf("used %d pages with limit 2", w.prices.used)
	}
}

func TestChunkCacheCollisionAndReuse(t *testing.T) {
	storage := world.NewDefaultChunkStorage()
	partial := world.NewPartialChunkStorage(maxViewDistance)
	near, far := bp(0, -16, 0), bp(-16*maxViewDistance, -16, 0)
	stone := block.Default(registry.BlockKindStone)
	for _, p := range []core.BlockPos{near, far} {
		partial.Set(p.ChunkPos(), world.NewChunk(), storage)
		storage.SetBlockState(p, stone)
	}
	t.Cleanup(func() { _ = partial })
	game := world.NewWorldWithChunks(world.NewWorldName("minecraft:overworld"), storage, nil)
	w := NewCachedWorld(game, core.BlockPos{})
	defer w.Release()
	if !w.isBlockPosSolid(near) || w.blockStateAt(near) != stone {
		t.Fatal("near block missing")
	}
	first, index := w.withSection(SmallChunkSectionPosOf(near))
	states := w.states(first, index)
	if w.blockStateAt(far) != 0 || w.blockStateAt(far) != stone {
		t.Fatal("only the first lookup of the colliding chunk should miss")
	}
	if again, i := w.withSection(SmallChunkSectionPosOf(near)); again != first || w.states(again, i) != states {
		t.Fatal("original chunk lost during cache migration")
	}
	w.reset()
	if first.chunk != nil || len(w.unbounded) != 0 || w.refs.used != 0 {
		t.Fatal("retained a live chunk after reset")
	}
	w.world = singleChunkWorld(t)
	w.minY = w.world.MinY()
	if w.isBlockPosSolid(near) || w.blockStateAt(near) != 0 {
		t.Fatal("reused old classifications or states")
	}
}

func TestSuccessorBuffers(t *testing.T) {
	game := singleChunkWorld(t)
	w := NewCachedWorld(game, core.BlockPos{})
	defer w.Release()
	mining := NewMiningCache(nil)
	move := &Move{Name: "step"}
	add := func(ctx *MovesCtx, p RelBlockPos) { ctx.push(p, move, 1) }
	first := newSuccessorsCaller(w, mining, add)
	second := newSuccessorsCaller(w, mining, add)
	p := RelBlockPos{X: 1}
	saved := CallSuccessorsFn(w, mining, add, p)
	a := first.call(p)
	second.call(p.East(1))
	if a[0].Target != p {
		t.Fatal("callers share edges")
	}
	first.call(p.West(1))
	w.reset()
	if w.caller.ctx.World != nil || w.caller.ctx.Mining != nil || w.caller.fn != nil || w.caller.ctx.Edges != nil || w.edges != [16]Edge{} {
		t.Fatal("retained search data")
	}
	if len(saved) != 1 || saved[0] != (Edge{p, move, 1}) {
		t.Fatal("one-shot result changed after reuse")
	}
}

func TestChunkSlotsReset(t *testing.T) {
	storage := world.NewDefaultChunkStorage()
	partial := world.NewPartialChunkStorage(maxViewDistance)
	game := world.NewWorldWithChunks(world.NewWorldName("minecraft:overworld"), storage, nil)
	t.Cleanup(func() { _ = partial })
	w := NewCachedWorld(game, core.BlockPos{})
	defer w.Release()
	for _, p := range []core.BlockPos{bp(-1, 0, -1), bp(0, 0, -17), bp(-97, 0, 1), bp(143, 0, 96)} {
		partial.Set(p.ChunkPos(), world.NewChunk(), storage)
		if ref, _ := w.withSection(SmallChunkSectionPosOf(p)); ref == nil || ref.pos != p.ChunkPos() {
			t.Fatalf("missing chunk at %v", p)
		}
	}
	w.reset()
	for slot, ref := range w.bounded {
		if ref != nil {
			t.Fatalf("slot %d still contains %v", slot, ref.pos)
		}
	}
}

func TestMissingSectionAfterReuse(t *testing.T) {
	game := singleChunkWorld(t, bp(1, 0, 1))
	w := NewCachedWorld(game, core.BlockPos{})
	defer w.Release()
	b := w.section(bp(1, 0, 1))
	b.hasPrice = true
	b.common = 9
	b.cells[0] |= classPriced
	w.reset()
	w.world = game
	missing := w.section(bp(32, 0, 32))
	if missing != b || missing.loaded || missing.hasPrice || missing.common != 0 || missing.cells != [sectionBlocks]uint8{} {
		t.Fatal("missing section retained classification or pricing")
	}
}

func TestSectionPoolLimit(t *testing.T) {
	var p sectionPool[int]
	for i := range maxPooledSections + 1 {
		*p.take() = i
	}
	p.reset(maxPooledSections)
	if len(p.items) != maxPooledSections || p.used != 0 {
		t.Fatal("wrong retained page count")
	}
	for i := range maxPooledSections {
		if *p.take() != i {
			t.Fatalf("page %d lost or aliased", i)
		}
	}
}

func TestSearchNodePosition(t *testing.T) {
	for _, p := range []RelBlockPos{
		{X: math.MinInt16, Y: math.MaxInt32, Z: math.MaxInt16},
		{X: math.MaxInt16, Y: math.MinInt32, Z: math.MinInt16},
		{X: -12, Y: -65, Z: 78},
	} {
		var index nodeIndex
		id, _ := index.relax(p, noParent, 1)
		if _, got := index.at(id); got != p {
			t.Fatalf("tile returned %v for %v", got, p)
		}
		id, _ = index.relaxOverflow(p.Pack(), noParent, 1)
		if _, got := index.at(id); got != p {
			t.Fatalf("unpacked %v as %v", p, got)
		}
	}
}

// The floor mask lets a forward move rule out a descent and a jump.
func TestStandableFloorStopsFall(t *testing.T) {
	for state, flags := range stateClasses() {
		if flags&classStandable != 0 && flags&(classWater|classPassable) != 0 {
			t.Fatalf("standable state %d permits descent", state)
		}
	}
}

func TestMiningToolTieOrder(t *testing.T) {
	menu := inventory.NewPlayerMenu()
	start := menu.HotbarSlotsRange().Start
	pick := item.One(registry.ItemKindDiamondPickaxe)
	worn := pick.WithComponent(item.Damage{Amount: 1})
	stone := block.Default(registry.BlockKindStone)
	check := func(want int) {
		t.Helper()
		if best := BestToolInHotbarForBlock(stone, menu); best.Index != want {
			t.Fatalf("picked slot %d, want %d", best.Index, want)
		}
	}
	check(0)
	menu.Slots[start+8] = worn
	check(8)
	menu.Slots[start] = worn
	check(0)
	menu.Slots[start+5] = pick
	check(5)
}

func TestMiningCacheOverflow(t *testing.T) {
	menu := parityMenu(stateClassMenus[1])
	c := NewMiningCache(menu)
	for range 2 {
		for _, k := range []registry.BlockKind{registry.BlockKindStone, registry.BlockKindWater, registry.BlockKindDirt, registry.BlockKindSand, registry.BlockKindObsidian, registry.BlockKindBedrock} {
			state := block.Default(k)
			want := 1/BestToolInHotbarForBlock(state, menu).PercentagePerTick + BlockBreakAdditionalPenalty
			if got := c.CostFor(state); math.Float32bits(got) != math.Float32bits(want) {
				t.Fatalf("state %d costs %f, want %f", state, got, want)
			}
		}
	}
}

func TestLargeSearchReuse(t *testing.T) {
	var st searchState
	for y := range 16 {
		for x := range 64 {
			for z := range 129 {
				p := RelBlockPos{X: int16(x), Y: int32(y), Z: int16(z)}
				st.index.relax(p, noParent, 0)
			}
		}
	}
	if st.index.count <= maxPooledNodes {
		t.Fatal("expected large search")
	}
	for i := range len(st.index.first.tiles) + pooledBlocks*tilesPerBlock + 1 {
		st.index.relax(RelBlockPos{X: int16(i % 16 * 8), Z: int16((i / 16) % 16 * 8), Y: int32(32 + i/256*8)}, noParent, 0)
	}
	if len(st.index.blocks) <= pooledBlocks {
		t.Fatal("expected surplus blocks")
	}
	st.open.push(weightedNode{})
	st.open.pop()
	for i := range 10000 {
		st.open.push(weightedNode{f: 1, index: uint32(i)})
		st.open.push(weightedNode{f: -1, index: uint32(i)})
	}
	st.reset()
	if st.index.count != 0 || len(st.index.blocks) != pooledBlocks || st.index.extra != nil || st.index.overflow != nil {
		t.Fatal("large search storage was not trimmed")
	}
	if st.open.binary.data != nil {
		t.Fatal("retained large binary heap")
	}
	for _, b := range st.open.radix.buckets {
		if cap(b) >= 10000 {
			t.Fatal("retained large radix bucket")
		}
	}
	if _, ok := st.open.pop(); ok {
		t.Fatal("open set survived reset")
	}
	if _, ok := st.index.relax(RelBlockPos{}, noParent, 0); !ok {
		t.Fatal("stale node")
	}
}

// Reference expansion using ordinary per-position reads.
func referenceMoves(ctx *MovesCtx, p RelBlockPos) {
	sides := moveSides{inWater: ctx.World.IsBlockWater(p)}
	forwardMove(ctx, p, &sides)
	ascendMove(ctx, p, &sides)
	descendMove(ctx, p, &sides)
	diagonalMove(ctx, p, &sides)
	downwardMove(ctx, p, &sides)
	ParkourMove(ctx, p)
	UncommonMove(ctx, p)
}

func TestOpenFloorMoves(t *testing.T) {
	stone := block.Default(registry.BlockKindStone)
	for _, y := range []int32{0, 1, 2, 13, 14, 15} {
		game := singleChunkWorld(t)
		for x := int32(0); x < 16; x++ {
			for z := int32(0); z < 16; z++ {
				game.SetBlockState(bp(x, y-1, z), stone)
			}
		}
		// Visit each obstruction from all eight directions, leaving
		// open ground next to the section boundaries as well.
		game.SetBlockState(bp(4, y-1, 4), 0)
		game.SetBlockState(bp(10, y, 4), stone)
		game.SetBlockState(bp(4, y+1, 10), stone)
		game.SetBlockState(bp(10, y, 10), block.Default(registry.BlockKindWater))
		w, ref := NewCachedWorld(game, bp(8, 0, 8)), NewCachedWorld(game, bp(8, 0, 8))
		got, want := MovesCtx{World: w, Mining: NewMiningCache(nil)}, MovesCtx{World: ref, Mining: NewMiningCache(nil)}
		for x := int32(0); x < 16; x++ {
			for z := int32(0); z < 16; z++ {
				p := RelBlockPosFromOrigin(w.origin, bp(x, y, z))
				got.Edges, want.Edges = got.Edges[:0], want.Edges[:0]
				DefaultMove(&got, p)
				referenceMoves(&want, p)
				if !slices.Equal(got.Edges, want.Edges) {
					t.Fatalf("open floor at %v: got %v, want %v", p, got.Edges, want.Edges)
				}
			}
		}
		w.Release()
		ref.Release()
	}
}

func TestSuccessorSectionEdges(t *testing.T) {
	// Compare shared section reads with ordinary per-position lookups.
	game := singleChunkWorld(t)
	for y := int32(-2); y < 19; y++ {
		for x := int32(0); x < 16; x++ {
			for z := int32(0); z < 16; z++ {
				if parityNoise(x, y, z, 37)%3 == 0 {
					game.SetBlockState(bp(x, y, z), block.Default(registry.BlockKindStone))
				}
			}
		}
	}
	for _, origin := range []core.BlockPos{{}, bp(-32760, 0, 32775)} {
		cached, ref := NewCachedWorld(game, origin), NewCachedWorld(game, origin)
		for _, menu := range []*inventory.Menu{nil, parityMenu(nil)} {
			got := MovesCtx{World: cached, Mining: NewMiningCache(menu)}
			want := MovesCtx{World: ref, Mining: NewMiningCache(menu)}
			for y := int32(0); y < 16; y++ {
				for x := int32(0); x < 16; x++ {
					for z := int32(0); z < 16; z++ {
						p := RelBlockPosFromOrigin(origin, bp(x, y, z))
						got.Edges, want.Edges = got.Edges[:0], want.Edges[:0]
						DefaultMove(&got, p)
						referenceMoves(&want, p)
						if !slices.Equal(got.Edges, want.Edges) {
							t.Fatalf("origin %v, pos %v, mining %v: got %v, want %v", origin, p, menu != nil, got.Edges, want.Edges)
						}
					}
				}
			}
		}
		cached.Release()
		ref.Release()
	}
}

func TestPathThroughAliasedTiles(t *testing.T) {
	// The middle position maps to the start's slot. Reaching it
	// through a cheaper edge must also update its parent in overflow.
	start := RelBlockPos{X: -1, Y: -2, Z: 7}
	middle := start.Up(256)
	via, end := start.East(1), middle.North(1)
	if tileSlot(start) != tileSlot(middle) {
		t.Fatal("expected a tile collision")
	}
	path := AStar(start, func(RelBlockPos) float32 { return 0 }, func(p RelBlockPos) []Edge {
		switch p {
		case start:
			return []Edge{{Target: middle, Cost: 10}, {Target: via, Cost: 1}}
		case via:
			return []Edge{{Target: middle, Cost: 1}}
		case middle:
			return []Edge{{Target: end, Cost: 1}}
		}
		return nil
	}, func(p RelBlockPos) bool { return p == end }, TimeoutNodes(100), TimeoutNodes(100))
	if path.IsPartial || path.Cost != 3 || len(path.Movements) != 3 {
		t.Fatalf("unexpected path %+v", path)
	}
	for i, want := range []RelBlockPos{via, middle, end} {
		if path.Movements[i].Target != want {
			t.Fatalf("step %d got %v, want %v", i, path.Movements[i].Target, want)
		}
	}
}

func TestTileLayersAndReuse(t *testing.T) {
	var m nodeIndex
	for round := range 2 {
		var ids []uint32
		var positions []RelBlockPos
		for tile := range 600 {
			for y := range 8 {
				// Touch the same horizontal cell on all eight planes,
				// changing their allocation order after reset.
				p := RelBlockPos{X: int16((tile%16)*8 + 3), Z: int16((tile/16%16)*8 + 6), Y: int32(tile/256*8 + (y+round)%8 - 16)}
				id, ok := m.relax(p, noParent, float32(len(ids)))
				if !ok {
					t.Fatalf("stale cell in round %d at %v", round, p)
				}
				positions = append(positions, p)
				ids = append(ids, id)
			}
		}
		if m.used != 600 || m.layers != len(ids) || len(m.pages) <= pooledPages {
			t.Fatal("unexpected tile storage")
		}
		for i, id := range ids {
			node, pos := m.at(id)
			if pos != positions[i] || node.g != float32(i) {
				t.Fatalf("aliased layer for %v", positions[i])
			}
		}
		m.reset()
		if m.layers != 0 || len(m.pages) != pooledPages {
			t.Fatal("surplus layers survived reset")
		}
	}
}

func TestFlatTileUsesOneLayer(t *testing.T) {
	var m nodeIndex
	for i := range 64 {
		m.relax(RelBlockPos{X: int16(i % 8), Y: -3, Z: int16(i / 8)}, noParent, 0)
	}
	if m.layers != 1 || len(m.pages) != 0 || len(m.blocks) != 0 {
		t.Fatal("flat tile grew beyond one layer")
	}
}

func TestClassRows(t *testing.T) {
	var palette [256]uint8
	for i := range 16 {
		palette[i] = uint8(i*9 + 1)
	}
	var words [sectionBlocks / 16]uint64
	for i := range words {
		words[i] = uint64(i/3) * 0x9e3779b97f4a7c15
	}
	// Repeated runs, including one that ends exactly at the boundary.
	for i := range 41 {
		words[i+7] = words[6]
	}
	for i := range 8 {
		words[len(words)-1-i] = 0
	}
	var cells [sectionBlocks]uint8
	decodeRows(words[:], &palette, &cells)
	for i, got := range cells {
		if want := palette[words[i/16]>>(4*(i%16))&15]; got != want {
			t.Fatalf("cell %d got %d, want %d", i, got, want)
		}
	}
}

func TestWaterDiagonalClearance(t *testing.T) {
	for _, y := range []int32{3, 15} {
		for _, blocked := range []bool{false, true} {
			game := singleChunkWorld(t)
			for x := int32(6); x <= 8; x++ {
				for z := int32(6); z <= 8; z++ {
					game.SetBlockState(bp(x, y, z), block.Default(registry.BlockKindWater))
				}
			}
			if blocked {
				game.SetBlockState(bp(7, y+1, 6), block.Default(registry.BlockKindStone))
			}
			for _, menu := range []*inventory.Menu{nil, parityMenu(nil)} {
				w := NewCachedWorld(game, bp(7, y, 7))
				edges := CallSuccessorsFn(w, NewMiningCache(menu), BasicMove, RelBlockPos{Y: y})
				w.Release()
				var diagonals int
				for _, edge := range edges {
					if edge.Move == MoveDiagonal {
						if blocked && edge.Target.Z < 0 {
							t.Fatalf("cut through blocked corner at y=%d", y)
						}
						diagonals++
					}
				}
				if blocked && diagonals != 2 || !blocked && diagonals != 4 {
					t.Fatalf("y=%d blocked=%v diagonals=%d", y, blocked, diagonals)
				}
			}
		}
	}
}

func TestAliasBeforeLayerAllocation(t *testing.T) {
	var index nodeIndex
	base := RelBlockPos{X: -17, Y: -8, Z: 19}
	index.relax(base, noParent, 0)
	same := base.Up(3)
	alias := same.Up(256)
	if tileSlot(same) != tileSlot(alias) {
		t.Fatal("expected collision")
	}
	for _, first := range []RelBlockPos{alias, same} {
		index.reset()
		index.relax(base, noParent, 0)
		index.relax(first, noParent, 10)
		ids := [2]uint32{}
		for i, p := range []RelBlockPos{alias, same} {
			id, ok := index.relax(p, 123, float32(i+1))
			if !ok {
				t.Fatalf("missed improvement for %v", p)
			}
			ids[i] = id
		}
		for i, p := range []RelBlockPos{alias, same} {
			node, got := index.at(ids[i])
			if got != p || node.g != float32(i+1) || node.cameFrom != 123 {
				t.Fatalf("alias corrupted %v: got %v %+v", p, got, node)
			}
		}
	}
}

func TestShortFallAndLanding(t *testing.T) {
	for _, y := range []int32{0, 1, 8, 13, 14, 15} {
		game := singleChunkWorld(t)
		for mask := range 128 {
			x, z := int32(mask%16), int32(mask/16)
			for bit := range 7 {
				if mask&(1<<bit) != 0 {
					game.SetBlockState(bp(x, y-4+int32(bit), z), block.Default(registry.BlockKindStone))
				}
			}
		}
		w := NewCachedWorld(game, bp(3, 0, 5))

		for mask := range 128 {
			p := RelBlockPosFromOrigin(w.origin, bp(int32(mask%16), y, int32(mask/16)))
			if got, want := w.fallDistance(p, 4), min(w.FallDistance(p), 4); got != want {
				t.Fatalf("y=%d column %07b fall %d, want %d", y, mask, got, want)
			}
			for _, drop := range []bool{false, true} {
				got, found := w.parkourLanding(p, drop)
				var want int32
				ok := false
				for dy := int32(1); dy >= -1; dy-- {
					if (dy >= 0 || drop) && w.IsStandable(p.Up(dy)) {
						want, ok = dy, true
						break
					}
				}
				if got != want || found != ok {
					t.Fatalf("y=%d column %07b drop %t: got %d %t, want %d %t", y, mask, drop, got, found, want, ok)
				}
			}
		}
		w.Release()
	}
}

func TestMiningHazardsUseRawSnapshot(t *testing.T) {
	p := RelBlockPos{X: 6, Y: 5, Z: 8}
	start := core.BlockPos{}
	game := singleChunkWorld(t, p.Apply(start))
	w := NewCachedWorld(game, start)
	defer w.Release()
	cache := NewMiningCache(parityMenu(nil))
	if cost := w.CostForBreakingBlock(p, cache); cost != cache.CostFor(block.Default(registry.BlockKindStone)) {
		t.Fatalf("clean section cost %v", cost)
	}
	w.reset()
	w.world, w.minY = game, game.MinY()
	// A live update between the class and state reads must still make
	// the nearby stone unsafe, even when reusing a formerly dry chunk.
	if !w.IsBlockSolid(p) {
		t.Fatal("missing stone")
	}
	game.SetBlockState(p.East(1).Apply(start), block.Default(registry.BlockKindWater))
	if got := w.CostForBreakingBlock(p, cache); got != inf32 {
		t.Fatalf("missed water after reset: %v", got)
	}
	for _, y := range []int32{5, 15} {
		base := RelBlockPos{X: 8, Y: y, Z: 8}
		game := singleChunkWorld(t, base.Apply(start))
		game.SetBlockState(base.Up(1).Apply(start), block.Default(registry.BlockKindSand))
		w := NewCachedWorld(game, start)
		got := w.CostForBreakingBlock(base, cache)
		want := cache.CostFor(block.Default(registry.BlockKindStone)) + cache.CostFor(block.Default(registry.BlockKindSand))
		w.Release()
		if got != want {
			t.Fatalf("falling block at y=%d: got %v want %v", y, got, want)
		}
	}
}

func TestSwimSuccessors(t *testing.T) {
	for _, y := range []int32{0, 1, 2, 7, 13, 14, 15} {
		game := singleChunkWorld(t)
		for x := int32(0); x < 16; x++ {
			for z := int32(0); z < 16; z++ {
				for h := y - 1; h <= y; h++ {
					game.SetBlockState(bp(x, h, z), block.Default(registry.BlockKindWater))
				}
			}
		}
		// Compare the open surface, a bank, a low ceiling and a hole
		// under the water. Include both sides of the section boundary.
		stone := block.Default(registry.BlockKindStone)
		game.SetBlockState(bp(4, y, 5), stone)
		game.SetBlockState(bp(9, y+1, 6), stone)
		game.SetBlockState(bp(5, y-1, 9), 0)
		for _, menu := range []*inventory.Menu{nil, parityMenu(nil)} {
			w, ref := NewCachedWorld(game, bp(7, 0, 7)), NewCachedWorld(game, bp(7, 0, 7))
			got, want := MovesCtx{World: w, Mining: NewMiningCache(menu)}, MovesCtx{World: ref, Mining: NewMiningCache(menu)}
			for x := int32(0); x < 16; x++ {
				for z := int32(0); z < 16; z++ {
					p := RelBlockPosFromOrigin(w.origin, bp(x, y, z))
					got.Edges, want.Edges = got.Edges[:0], want.Edges[:0]
					DefaultMove(&got, p)
					referenceMoves(&want, p)
					if !slices.Equal(got.Edges, want.Edges) {
						t.Fatalf("swimming at %v mining %t: got %v want %v", p, menu != nil, got.Edges, want.Edges)
					}
				}
			}
			w.Release()
			ref.Release()
		}
	}
}
