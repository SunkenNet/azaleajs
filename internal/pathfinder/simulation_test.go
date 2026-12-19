package pathfinder_test

import (
	"runtime"
	"testing"
	"time"

	"azaleajs/internal/block"
	"azaleajs/internal/client/simtest"
	"azaleajs/internal/core"
	"azaleajs/internal/pathfinder"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

// These are azalea's pathfinder tests.rs: a simulated player follows the
// path found in a small world and must stand on the goal after a fixed
// number of ticks.

type placed struct {
	pos   core.BlockPos
	state block.State
}

type simulation struct {
	player     *simtest.PlayerSimulation
	pathfinder *pathfinder.Pathfinder
	partial    *world.PartialChunkStorage
}

func bp(x, y, z int32) core.BlockPos { return core.BlockPos{X: x, Y: y, Z: z} }

func setupSimulationWorld(start core.BlockPos, solid []core.BlockPos, extra []placed) *simulation {
	partial := world.NewPartialChunkStorage(8)
	chunks := world.NewDefaultChunkStorage()
	seen := map[core.ChunkPos]bool{}
	for _, p := range solid {
		seen[p.ChunkPos()] = true
	}
	for _, e := range extra {
		seen[e.pos.ChunkPos()] = true
	}
	for pos := range seen {
		partial.Set(pos, world.NewChunk(), chunks)
	}
	for _, p := range solid {
		chunks.SetBlockState(p, block.Default(registry.BlockKindStone))
	}
	for _, e := range extra {
		chunks.SetBlockState(e.pos, e.state)
	}
	return &simulation{
		player:     simtest.NewPlayerSimulation(chunks, start.CenterBottom()),
		pathfinder: pathfinder.New(),
		partial:    partial,
	}
}

func setupBlockPosGoalSimulation(start, end core.BlockPos, solid []core.BlockPos) *simulation {
	s := setupSimulationWorld(start, solid, nil)
	s.pathfinder.GotoWithOpts(pathfinder.BlockPosGoal{Pos: end}, pathfinder.Opts{
		SuccessorsFn:  pathfinder.DefaultMove,
		AllowMining:   false,
		RetryOnNoPath: true,
		MinTimeout:    pathfinder.TimeoutNodes(1_000_000),
		MaxTimeout:    pathfinder.TimeoutNodes(5_000_000),
	})
	return s
}

// tick is azalea's Simulation::tick: the Update schedule, where the
// pathfinder's frame systems run before the client's movement events, then
// GameTick, where its tick systems run after physics.
func (s *simulation) tick() {
	s.pathfinder.Update(s.player)
	s.player.Tick()
	s.pathfinder.Tick(s.player)
}

func (s *simulation) waitUntilBotStartsMoving() int {
	start := s.player.Position()
	deadline := time.Now().Add(5 * time.Second)
	ticks := 0
	for s.player.Position() == start && !s.player.IsMining() && time.Now().Before(deadline) {
		s.tick()
		ticks++
		runtime.Gosched()
	}
	return ticks
}

func assertSimulationReaches(t *testing.T, s *simulation, ticks int, end core.BlockPos) {
	t.Helper()
	waited := s.waitUntilBotStartsMoving()
	first := -1
	for i := 1; i <= ticks; i++ {
		s.tick()
		if first < 0 && s.player.Position().BlockPos() == end {
			first = i
		}
	}
	runtime.KeepAlive(s.partial)
	got := s.player.Position().BlockPos()
	t.Logf("started moving after %d ticks, first at the goal after %d of %d ticks", waited, first, ticks)
	if got != end {
		t.Fatalf("ended at %v (%v), want %v", got, s.player.Position(), end)
	}
}

type simulationCase struct {
	name       string
	start, end core.BlockPos
	solid      []core.BlockPos
	ticks      int
}

var simulationCases = []simulationCase{
	{"simple_forward", bp(0, 71, 0), bp(0, 71, 1), []core.BlockPos{bp(0, 70, 0), bp(0, 70, 1)}, 20},
	{"double_diagonal_with_walls", bp(0, 71, 0), bp(2, 71, 2), []core.BlockPos{bp(0, 70, 0), bp(1, 70, 1), bp(2, 70, 2), bp(1, 72, 0), bp(2, 72, 1)}, 30},
	{"jump_with_sideways_momentum", bp(0, 71, 3), bp(5, 76, 0), []core.BlockPos{bp(0, 70, 3), bp(0, 70, 2), bp(0, 70, 1), bp(0, 70, 0), bp(1, 71, 0), bp(2, 72, 0), bp(3, 73, 0), bp(4, 74, 0), bp(5, 75, 0)}, 120},
	{"parkour_2_block_gap", bp(0, 71, 0), bp(0, 71, 3), []core.BlockPos{bp(0, 70, 0), bp(0, 70, 3)}, 40},
	{"descend_and_parkour_2_block_gap", bp(0, 71, 0), bp(3, 67, 4), []core.BlockPos{bp(0, 70, 0), bp(0, 69, 1), bp(0, 68, 2), bp(0, 67, 3), bp(0, 66, 4), bp(3, 66, 4)}, 100},
	{"small_descend_and_parkour_2_block_gap", bp(0, 71, 0), bp(0, 70, 5), []core.BlockPos{bp(0, 70, 0), bp(0, 70, 1), bp(0, 69, 2), bp(0, 69, 5)}, 40},
	{"quickly_descend", bp(0, 71, 0), bp(0, 68, 3), []core.BlockPos{bp(0, 70, 0), bp(0, 69, 1), bp(0, 68, 2), bp(0, 67, 3)}, 60},
	{"2_gap_ascend_thrice", bp(0, 71, 0), bp(3, 74, 0), []core.BlockPos{bp(0, 70, 0), bp(0, 71, 3), bp(3, 72, 3), bp(3, 73, 0)}, 60},
	{"consecutive_3_gap_parkour", bp(0, 71, 0), bp(4, 71, 12), []core.BlockPos{bp(0, 70, 0), bp(0, 70, 4), bp(0, 70, 8), bp(0, 70, 12), bp(4, 70, 12)}, 80},
	{"jumps_with_more_sideways_momentum", bp(0, 71, 0), bp(4, 74, 9), []core.BlockPos{bp(0, 70, 0), bp(0, 70, 1), bp(0, 70, 2), bp(0, 71, 3), bp(0, 72, 6), bp(0, 73, 9), bp(2, 73, 9), bp(4, 73, 9)}, 80},
}

func TestSimpleForward(t *testing.T) { runSimulationCase(t, "simple_forward", false) }

func TestDoubleDiagonalWithWalls(t *testing.T) {
	runSimulationCase(t, "double_diagonal_with_walls", false)
}

func TestJumpWithSidewaysMomentum(t *testing.T) {
	runSimulationCase(t, "jump_with_sideways_momentum", false)
}

func TestParkour2BlockGap(t *testing.T) { runSimulationCase(t, "parkour_2_block_gap", false) }

func TestDescendAndParkour2BlockGap(t *testing.T) {
	runSimulationCase(t, "descend_and_parkour_2_block_gap", false)
}

func TestSmallDescendAndParkour2BlockGap(t *testing.T) {
	runSimulationCase(t, "small_descend_and_parkour_2_block_gap", false)
}

func TestQuicklyDescend(t *testing.T) { runSimulationCase(t, "quickly_descend", false) }

func Test2GapAscendThrice(t *testing.T) { runSimulationCase(t, "2_gap_ascend_thrice", false) }

func TestConsecutive3GapParkour(t *testing.T) {
	runSimulationCase(t, "consecutive_3_gap_parkour", false)
}

func TestJumpsWithMoreSidewaysMomentum(t *testing.T) {
	runSimulationCase(t, "jumps_with_more_sideways_momentum", false)
}

func TestMineThroughNonCollidingBlock(t *testing.T) {
	testMineThroughNonCollidingBlock(t, false)
}

func testMineThroughNonCollidingBlock(t *testing.T, simulationExecution bool) {
	s := setupSimulationWorld(bp(0, 72, 1), []core.BlockPos{bp(0, 71, 1)}, []placed{
		{bp(0, 71, 0), block.Default(registry.BlockKindSculkVein)},
		{bp(0, 70, 0), block.Default(registry.BlockKindGrassBlock)},
		// tnt breaks instantly, so mining the block below by mistake would show
		{bp(0, 69, 0), block.Default(registry.BlockKindTnt)},
	})
	s.pathfinder.SetSimulationExecution(simulationExecution)
	opts := pathfinder.NewOpts()
	opts.MinTimeout = pathfinder.TimeoutNodes(1_000_000)
	opts.MaxTimeout = pathfinder.TimeoutNodes(5_000_000)
	s.pathfinder.GotoWithOpts(pathfinder.BlockPosGoal{Pos: bp(0, 70, 0)}, opts)
	assertSimulationReaches(t, s, 200, bp(0, 70, 0))
}

// simulationWithARecalculationPending has a goal in the air over a floor,
// so there is no path and every game tick writes a recalculation. It ticks
// until one waits to be handled: calculating, but no search running.
func simulationWithARecalculationPending(t *testing.T) *simulation {
	t.Helper()
	s := setupBlockPosGoalSimulation(bp(0, 71, 0), bp(0, 90, 0), []core.BlockPos{bp(0, 70, 0), bp(1, 70, 0)})
	deadline := time.Now().Add(10 * time.Second)
	for {
		s.tick()
		_, hasGoal := s.pathfinder.Goal()
		if hasGoal && s.pathfinder.IsCalculatingPath() && !s.pathfinder.Computing() {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatal("no recalculation was written")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestAStopIsNotUndoneByAPendingRecalculationInASimulation(t *testing.T) {
	s := simulationWithARecalculationPending(t)
	s.pathfinder.Stop(true)
	s.tick()
	if _, ok := s.pathfinder.Goal(); ok {
		t.Error("the recalculation handled after the stop set the goal again")
	}
	if s.pathfinder.IsCalculatingPath() {
		t.Error("still calculating")
	}
	if s.pathfinder.Computing() {
		t.Error("still searching")
	}
}

func TestAGotoAfterAStopInTheSameFrameStillRunsInASimulation(t *testing.T) {
	s := simulationWithARecalculationPending(t)
	s.pathfinder.Stop(true)
	s.pathfinder.Goto(pathfinder.BlockPosGoal{Pos: bp(1, 71, 0)})
	s.tick()
	goal, ok := s.pathfinder.Goal()
	if !ok {
		t.Fatal("the goto after the stop did not set its goal")
	}
	if !goal.Success(bp(1, 71, 0)) {
		t.Error("the goal is not the goto's")
	}
	// patch 0009: the goto's search survives the stop, so the walk arrives
	assertSimulationReaches(t, s, 40, bp(1, 71, 0))
}

// A goal the bot can get no closer to is searched again after 2, 4, 8, 16
// and then 20 ticks rather than every tick, and a new goal at once.
func TestAnUnreachableGoalIsSearchedAgainWithBackoff(t *testing.T) {
	s := setupBlockPosGoalSimulation(bp(0, 71, 0), bp(0, 90, 0), []core.BlockPos{bp(0, 70, 0), bp(1, 70, 0)})
	searches := 0
	s.pathfinder.OnPathFound = func(*pathfinder.PathFoundEvent) { searches++ }
	for range 60 {
		for deadline := time.Now().Add(5 * time.Second); s.pathfinder.Computing() && time.Now().Before(deadline); {
			s.pathfinder.Update(s.player)
			time.Sleep(time.Millisecond)
		}
		s.tick()
	}
	s.pathfinder.OnPathFound = nil
	// retried every tick it would be ~60
	if searches < 3 || searches > 10 {
		t.Errorf("%d searches of an unreachable goal in 60 ticks", searches)
	}
	if _, ok := s.pathfinder.Goal(); !ok {
		t.Fatal("the goal was dropped")
	}

	s.pathfinder.Goto(pathfinder.BlockPosGoal{Pos: bp(1, 71, 0)})
	assertSimulationReaches(t, s, 40, bp(1, 71, 0))
}

// TestSimulationExecution runs the same worlds with the simulation
// execution engine. azalea has no tests for it, so the tick budgets are
// those of the default engine.
func TestSimulationExecution(t *testing.T) {
	for _, c := range simulationCases {
		t.Run(c.name, func(t *testing.T) { runSimulationCase(t, c.name, true) })
	}
	t.Run("mine_through_non_colliding_block", func(t *testing.T) { testMineThroughNonCollidingBlock(t, true) })
}

func runSimulationCase(t *testing.T, name string, simulationExecution bool) {
	t.Helper()
	for _, c := range simulationCases {
		if c.name == name {
			s := setupBlockPosGoalSimulation(c.start, c.end, c.solid)
			s.pathfinder.SetSimulationExecution(simulationExecution)
			assertSimulationReaches(t, s, c.ticks, c.end)
			return
		}
	}
	t.Fatalf("no simulation case %q", name)
}
