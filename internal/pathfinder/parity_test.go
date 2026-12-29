package pathfinder

import (
	"bufio"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/inventory"
	"azaleajs/internal/item"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

// The parity cases are written by TestWriteParityCases and read both here
// and by a Rust program that runs azalea's pathfinder on the same worlds;
// its output is testdata/parity_expected.jsonl.
const (
	parityCasesFile    = "testdata/parity_cases.txt"
	parityExpectedFile = "testdata/parity_expected.jsonl"
)

type parityWorld struct {
	w       *world.World
	partial *world.PartialChunkStorage
}

type parityCase struct {
	name       string
	world      string
	start      core.BlockPos
	mining     bool
	hotbar     []registry.ItemKind
	successors string
	minNodes   int
	maxNodes   int
	goal       []string
}

// parityNoise is a hash both sides compute with wrapping u32 arithmetic.
func parityNoise(x, y, z int32, seed uint32) uint32 {
	h := uint32(x)*0x8da6b343 ^ uint32(y)*0xd8163841 ^ uint32(z)*0xcb1ab31f ^ seed
	h ^= h >> 16
	h *= 0x7feb352d
	h ^= h >> 15
	h *= 0x846ca68b
	h ^= h >> 16
	return h
}

func atoi32(t testing.TB, s string) int32 {
	t.Helper()
	n, err := strconv.ParseInt(s, 10, 32)
	if err != nil {
		t.Fatal(err)
	}
	return int32(n)
}

func loadParityCases(t testing.TB) (map[string]*parityWorld, []parityCase) {
	t.Helper()
	f, err := os.Open(parityCasesFile)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	worlds := map[string]*parityWorld{}
	var cases []parityCase
	var name string
	var partial *world.PartialChunkStorage
	var storage *world.ChunkStorage
	finish := func() {
		if storage != nil {
			worlds[name] = &parityWorld{w: world.NewWorldWithChunks(world.NewWorldName("minecraft:overworld"), storage, nil), partial: partial}
			storage = nil
		}
	}
	box := func(tok []string) (lo, hi core.BlockPos) {
		lo = core.BlockPos{X: atoi32(t, tok[0]), Y: atoi32(t, tok[1]), Z: atoi32(t, tok[2])}
		hi = core.BlockPos{X: atoi32(t, tok[3]), Y: atoi32(t, tok[4]), Z: atoi32(t, tok[5])}
		return
	}

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1<<20), 1<<20)
	for scanner.Scan() {
		tok := strings.Fields(scanner.Text())
		if len(tok) == 0 || strings.HasPrefix(tok[0], "#") {
			continue
		}
		switch tok[0] {
		case "world":
			finish()
			name = tok[1]
			partial = world.NewPartialChunkStorage(uint32(atoi32(t, tok[4])))
			partial.UpdateViewCenter(core.ChunkPos{X: atoi32(t, tok[2]), Z: atoi32(t, tok[3])})
			storage = world.NewDefaultChunkStorage()
		case "chunks":
			for x := atoi32(t, tok[1]); x <= atoi32(t, tok[3]); x++ {
				for z := atoi32(t, tok[2]); z <= atoi32(t, tok[4]); z++ {
					partial.Set(core.ChunkPos{X: x, Z: z}, world.NewChunk(), storage)
				}
			}
		case "fill":
			lo, hi := box(tok[1:7])
			state := block.State(atoi32(t, tok[7]))
			for x := lo.X; x <= hi.X; x++ {
				for y := lo.Y; y <= hi.Y; y++ {
					for z := lo.Z; z <= hi.Z; z++ {
						storage.SetBlockState(core.BlockPos{X: x, Y: y, Z: z}, state)
					}
				}
			}
		case "noise":
			lo, hi := box(tok[1:7])
			state := block.State(atoi32(t, tok[7]))
			seed := uint32(atoi32(t, tok[8]))
			percent := uint32(atoi32(t, tok[9]))
			for x := lo.X; x <= hi.X; x++ {
				for y := lo.Y; y <= hi.Y; y++ {
					for z := lo.Z; z <= hi.Z; z++ {
						if parityNoise(x, y, z, seed)%100 < percent {
							storage.SetBlockState(core.BlockPos{X: x, Y: y, Z: z}, state)
						}
					}
				}
			}
		case "case":
			finish()
			c := parityCase{
				name:       tok[1],
				world:      tok[2],
				start:      core.BlockPos{X: atoi32(t, tok[3]), Y: atoi32(t, tok[4]), Z: atoi32(t, tok[5])},
				mining:     tok[6] == "1",
				successors: tok[8],
				minNodes:   int(atoi32(t, tok[9])),
				maxNodes:   int(atoi32(t, tok[10])),
				goal:       tok[11:],
			}
			if tok[7] != "-" {
				for _, id := range strings.Split(tok[7], ",") {
					c.hotbar = append(c.hotbar, registry.ItemKind(atoi32(t, id)))
				}
			}
			cases = append(cases, c)
		default:
			t.Fatalf("unknown line %q", tok[0])
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	finish()
	return worlds, cases
}

func parityGoal(t testing.TB, tok []string, w *world.World) Goal {
	t.Helper()
	float := func(s string, bits int) float64 {
		f, err := strconv.ParseFloat(s, bits)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	pos := func(i int) core.BlockPos {
		return core.BlockPos{X: atoi32(t, tok[i]), Y: atoi32(t, tok[i+1]), Z: atoi32(t, tok[i+2])}
	}
	switch tok[0] {
	case "block":
		return BlockPosGoal{pos(1)}
	case "xz":
		return XZGoal{X: atoi32(t, tok[1]), Z: atoi32(t, tok[2])}
	case "y":
		return YGoal{Y: atoi32(t, tok[1])}
	case "radius":
		return RadiusGoal{Pos: core.Vec3{X: float(tok[1], 64), Y: float(tok[2], 64), Z: float(tok[3], 64)}, Radius: float32(float(tok[4], 32))}
	case "reach":
		return NewReachBlockPosGoalWithDistance(pos(1), float(tok[4], 64), w)
	case "orblocks":
		var goals OrGoals
		for i := 1; i+2 < len(tok); i += 3 {
			goals = append(goals, BlockPosGoal{pos(i)})
		}
		return goals
	case "andxzy":
		return AndGoal{XZGoal{X: atoi32(t, tok[1]), Z: atoi32(t, tok[2])}, YGoal{Y: atoi32(t, tok[3])}}
	}
	t.Fatalf("unknown goal %q", tok[0])
	return nil
}

func paritySuccessors(t testing.TB, name string) SuccessorsFn {
	switch name {
	case "default":
		return DefaultMove
	case "basic":
		return BasicMove
	case "parkour":
		return ParkourMove
	}
	t.Fatalf("unknown successors %q", name)
	return nil
}

func parityMenu(hotbar []registry.ItemKind) *inventory.Menu {
	menu := inventory.NewPlayerMenu()
	start := menu.HotbarSlotsRange().Start
	for i, kind := range hotbar {
		menu.Slots[start+i] = item.One(kind)
	}
	return menu
}

type parityOutcome struct {
	partial bool
	cost    float32
	nodes   int
	path    []core.BlockPos
	elapsed time.Duration
}

func runParityAStar(t testing.TB, c parityCase, w *world.World, goal Goal) parityOutcome {
	origin := c.start
	cached := NewCachedWorld(w, origin)
	defer cached.Release()
	var mining *MiningCache
	if c.mining {
		mining = NewMiningCache(parityMenu(c.hotbar))
	} else {
		mining = NewMiningCache(nil)
	}
	caller := newSuccessorsCaller(cached, mining, paritySuccessors(t, c.successors))
	started := time.Now()
	path := AStar(
		OriginRelBlockPos(origin),
		func(n RelBlockPos) float32 { return goal.Heuristic(n.Apply(origin)) },
		caller.call,
		func(n RelBlockPos) bool { return goal.Success(n.Apply(origin)) },
		TimeoutNodes(c.minNodes),
		TimeoutNodes(c.maxNodes),
	)
	elapsed := time.Since(started)
	out := parityOutcome{partial: path.IsPartial, cost: path.Cost, nodes: path.NumNodes, elapsed: elapsed}
	for _, m := range path.Movements {
		out.path = append(out.path, m.Target.Apply(origin))
	}
	return out
}

type parityExpected struct {
	Name         string     `json:"name"`
	Partial      bool       `json:"partial"`
	Cost         uint32     `json:"cost"`
	Nodes        int        `json:"nodes"`
	Path         [][3]int32 `json:"path"`
	Edges        [][4]int64 `json:"edges"`
	EventPartial bool       `json:"event_partial"`
	EventNodes   int        `json:"event_nodes"`
}

type parityHeading struct {
	WalkOneBlock    uint32   `json:"walk_one_block"`
	SprintOneBlock  uint32   `json:"sprint_one_block"`
	WalkOffBlock    uint32   `json:"walk_off_block"`
	CenterAfterFall uint32   `json:"center_after_fall"`
	WalkOneInWater  uint32   `json:"walk_one_in_water"`
	JumpOneBlock    uint32   `json:"jump_one_block"`
	Fall1_25        uint32   `json:"fall_1_25"`
	Fall0_25        uint32   `json:"fall_0_25"`
	FallN           []uint32 `json:"fall_n"`
}

func loadParityExpected(t *testing.T) (parityHeading, map[string]parityExpected) {
	t.Helper()
	data, err := os.ReadFile(parityExpectedFile)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	var heading struct {
		Constants parityHeading `json:"constants"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &heading); err != nil {
		t.Fatal(err)
	}
	expected := map[string]parityExpected{}
	for _, line := range lines[1:] {
		var e parityExpected
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatal(err)
		}
		expected[e.Name] = e
	}
	return heading.Constants, expected
}

func TestParityConstants(t *testing.T) {
	want, _ := loadParityExpected(t)
	check := func(name string, got float32, want uint32) {
		if math.Float32bits(got) != want {
			t.Errorf("%s = %v (%#x), azalea %v (%#x)", name, got, math.Float32bits(got), math.Float32frombits(want), want)
		}
	}
	check("WalkOneBlockCost", WalkOneBlockCost, want.WalkOneBlock)
	check("SprintOneBlockCost", SprintOneBlockCost, want.SprintOneBlock)
	check("WalkOffBlockCost", WalkOffBlockCost, want.WalkOffBlock)
	check("CenterAfterFallCost", CenterAfterFallCost, want.CenterAfterFall)
	check("WalkOneInWaterCost", WalkOneInWaterCost, want.WalkOneInWater)
	check("JumpOneBlockCost", JumpOneBlockCost, want.JumpOneBlock)
	check("Fall1_25BlocksCost", Fall1_25BlocksCost, want.Fall1_25)
	check("Fall0_25BlocksCost", Fall0_25BlocksCost, want.Fall0_25)
	if len(want.FallN) != len(FallNBlocksCost) {
		t.Fatalf("fall table has %d entries, azalea %d", len(FallNBlocksCost), len(want.FallN))
	}
	for i, w := range want.FallN {
		check(fmt.Sprintf("FallNBlocksCost[%d]", i), FallNBlocksCost[i], w)
	}
}

// TestParity runs every case through AStar and CalculatePath and compares
// the cost, nodes, path and edge costs with azalea's. CalculatePath may open
// fewer nodes, as it stops at a dead end.
func TestParity(t *testing.T) {
	worlds, cases := loadParityCases(t)
	_, expected := loadParityExpected(t)
	if len(cases) < 30 {
		t.Fatalf("only %d parity cases", len(cases))
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			want, ok := expected[c.name]
			if !ok {
				t.Fatal("no expected output")
			}
			w := worlds[c.world].w
			goal := parityGoal(t, c.goal, w)
			got := runParityAStar(t, c, w, goal)
			if got.partial != want.Partial || math.Float32bits(got.cost) != want.Cost || got.nodes != want.Nodes {
				t.Errorf("partial %v cost %v (%#x) nodes %d, azalea partial %v cost %v (%#x) nodes %d",
					got.partial, got.cost, math.Float32bits(got.cost), got.nodes,
					want.Partial, math.Float32frombits(want.Cost), want.Cost, want.Nodes)
			}
			gotPath := make([][3]int32, len(got.path))
			for i, p := range got.path {
				gotPath[i] = [3]int32{p.X, p.Y, p.Z}
			}
			if !slices.Equal(gotPath, want.Path) {
				t.Errorf("path differs at %d: got %v, azalea %v", firstDifference(gotPath, want.Path), gotPath, want.Path)
			}

			var menu *inventory.Menu
			if c.mining {
				menu = parityMenu(c.hotbar)
			}
			opts := NewOpts()
			opts.AllowMining = c.mining
			opts.SuccessorsFn = paritySuccessors(t, c.successors)
			opts.MinTimeout = TimeoutNodes(c.minNodes)
			opts.MaxTimeout = TimeoutNodes(c.maxNodes)
			var gotoID atomic.Uint64
			event := CalculatePath(CalculatePathCtx{
				Start:  c.start,
				Goal:   goal,
				World:  w,
				GotoID: &gotoID,
				Mining: NewMiningCache(menu),
				Opts:   opts,
			})
			if event == nil {
				t.Fatal("no path event")
			}
			gotEdges := make([][4]int64, len(event.Path))
			for i, e := range event.Path {
				gotEdges[i] = [4]int64{int64(e.Target.X), int64(e.Target.Y), int64(e.Target.Z), int64(math.Float32bits(e.Cost))}
			}
			if !slices.Equal(gotEdges, want.Edges) {
				t.Errorf("edges differ at %d: got %v, azalea %v", firstDifference(gotEdges, want.Edges), gotEdges, want.Edges)
			}
			if event.IsPartial != want.EventPartial || event.NumNodes > want.EventNodes {
				t.Errorf("event partial %v nodes %d, azalea %v %d", event.IsPartial, event.NumNodes, want.EventPartial, want.EventNodes)
			}
		})
	}
}

func firstDifference[T comparable](a, b []T) int {
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return i
		}
	}
	return min(len(a), len(b))
}

// TestParityBench times the parity cases the way the Rust program's bench
// mode does, when PATHFINDER_BENCH is set.
func TestParityBench(t *testing.T) {
	if os.Getenv("PATHFINDER_BENCH") == "" {
		t.Skip("set PATHFINDER_BENCH to time the parity cases")
	}
	worlds, cases := loadParityCases(t)
	for _, c := range cases {
		if filter := os.Getenv("PATHFINDER_BENCH"); filter != "1" && !strings.HasPrefix(c.name, filter) {
			continue
		}
		w := worlds[c.world].w
		goal := parityGoal(t, c.goal, w)
		first := runParityAStar(t, c, w, goal)
		iterations := int(min(max(int64(300*time.Millisecond)/max(int64(first.elapsed), 1), 3), 2000))
		times := make([]int64, iterations)
		for i := range times {
			times[i] = int64(runParityAStar(t, c, w, goal).elapsed)
		}
		sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
		fmt.Printf("{\"name\":%q,\"nodes\":%d,\"median_ns\":%d,\"iterations\":%d}\n", c.name, first.nodes, times[len(times)/2], iterations)
	}
}

func parityState(t testing.TB, text string) block.State {
	t.Helper()
	s, ok := block.Parse(text)
	if !ok {
		t.Fatalf("unknown block state %q", text)
	}
	return s
}

// TestWriteParityCases writes the parity cases when PATHFINDER_WRITE_CASES
// is set.
func TestWriteParityCases(t *testing.T) {
	if os.Getenv("PATHFINDER_WRITE_CASES") == "" {
		t.Skip("set PATHFINDER_WRITE_CASES to rewrite " + parityCasesFile)
	}
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	id := func(text string) uint32 { return uint32(parityState(t, text)) }
	fill := func(x1, y1, z1, x2, y2, z2 int32, state string) {
		line("fill %d %d %d %d %d %d %d", x1, y1, z1, x2, y2, z2, id(state))
	}
	items := func(kinds ...registry.ItemKind) string {
		if len(kinds) == 0 {
			return "-"
		}
		ids := make([]string, len(kinds))
		for i, k := range kinds {
			ids[i] = strconv.Itoa(int(k))
		}
		return strings.Join(ids, ",")
	}
	pick := items(registry.ItemKindDiamondPickaxe)
	tools := items(registry.ItemKindWoodenPickaxe, registry.ItemKindStoneShovel, registry.ItemKindIronAxe)
	type caseSpec struct {
		name, world string
		start       core.BlockPos
		mining      bool
		hotbar      string
		successors  string
		minN, maxN  int
		goal        string
	}
	var specs []caseSpec
	add := func(name, w string, x, y, z int32, mining bool, hotbar, successors string, minN, maxN int, goal string) {
		specs = append(specs, caseSpec{name, w, core.BlockPos{X: x, Y: y, Z: z}, mining, hotbar, successors, minN, maxN, goal})
	}

	line("# generated by TestWriteParityCases")

	line("world flat 0 0 8")
	line("chunks -3 -3 2 2")
	fill(-48, 60, -48, 47, 62, 47, "dirt")
	fill(-48, 63, -48, 47, 63, 47, "grass_block[snowy=false]")
	fill(5, 64, -1, 5, 65, 3, "glass")
	fill(-10, 64, 8, 10, 66, 8, "stone")
	add("flat_line", "flat", 0, 64, 0, true, "-", "default", 50000, 50000, "block 20 64 0")
	add("flat_diagonal", "flat", 0, 64, 0, true, "-", "default", 50000, 50000, "block 17 64 -23")
	add("flat_xz", "flat", 0, 64, 0, true, "-", "default", 50000, 50000, "xz 30 25")
	add("flat_radius", "flat", 0, 64, 0, true, "-", "default", 50000, 50000, "radius 10.5 64 -12.5 2.5")
	add("flat_or", "flat", 0, 64, 0, false, "-", "default", 50000, 50000, "orblocks -20 64 5 15 64 15 3 64 -30")
	add("flat_behind_wall", "flat", 0, 64, 0, false, "-", "basic", 50000, 50000, "block 0 64 14")
	add("flat_unreachable_y", "flat", 0, 64, 0, false, "-", "default", 20000, 20000, "y 80")
	add("flat_andxzy", "flat", 0, 64, 0, false, "-", "default", 50000, 50000, "andxzy -15 -15 64")
	add("flat_reach", "flat", 0, 64, 0, false, "-", "default", 50000, 50000, "reach 0 66 8 4.5")

	line("world stairs 0 0 8")
	line("chunks -2 -2 1 1")
	fill(-20, 63, -12, 30, 63, 12, "stone")
	for i := int32(0); i < 8; i++ {
		fill(5+i, 64, -3, 5+i, 64+i, -1, "cobblestone")
	}
	fill(13, 64, -3, 18, 71, -1, "cobblestone")
	for i := int32(0); i < 5; i++ {
		fill(5+i, 64, 4, 5+i, 63+i, 4, "stone")
		fill(5+i, 64+i, 4, 5+i, 64+i, 4, "oak_stairs[facing=east,half=bottom,shape=straight,waterlogged=false]")
	}
	fill(10, 64, 4, 14, 68, 4, "stone")
	fill(0, 64, 8, 3, 64, 8, "smooth_stone_slab[type=bottom,waterlogged=false]")
	fill(4, 64, 8, 4, 64, 8, "stone")
	fill(5, 65, 8, 7, 65, 8, "smooth_stone_slab[type=bottom,waterlogged=false]")
	fill(-10, 64, -10, -8, 66, -8, "stone")
	add("stairs_up", "stairs", 0, 64, -2, false, "-", "default", 50000, 50000, "block 16 72 -2")
	add("stairs_down", "stairs", 16, 72, -2, false, "-", "default", 50000, 50000, "block 0 64 -2")
	add("stairs_blocks", "stairs", 2, 64, 4, false, "-", "default", 50000, 50000, "block 13 69 4")
	add("stairs_slabs", "stairs", -2, 64, 8, false, "-", "default", 50000, 50000, "block 7 66 8")
	add("stairs_pillar_top", "stairs", 0, 64, 0, true, pick, "default", 50000, 50000, "block -9 67 -9")
	add("stairs_jump_down", "stairs", 18, 72, -2, false, "-", "default", 50000, 50000, "block 25 64 -2")

	line("world parkour 0 0 8")
	line("chunks -2 -2 3 1")
	fill(-6, 63, -2, 0, 63, 2, "stone")
	fill(2, 63, -2, 4, 63, 2, "stone")
	fill(7, 63, -2, 9, 63, 2, "stone")
	fill(13, 63, -2, 16, 63, 2, "stone")
	fill(18, 64, -2, 20, 64, 2, "stone")
	fill(23, 62, -2, 26, 62, 2, "stone")
	fill(-6, 63, 6, 0, 63, 8, "stone")
	fill(3, 63, 6, 6, 63, 8, "stone")
	fill(1, 66, 6, 2, 66, 8, "stone")
	fill(-6, 63, 12, 0, 63, 12, "stone")
	fill(2, 63, 14, 4, 63, 14, "stone")
	add("parkour_one", "parkour", -3, 64, 0, false, "-", "default", 50000, 50000, "block 3 64 0")
	add("parkour_two", "parkour", 3, 64, 0, false, "-", "default", 50000, 50000, "block 8 64 0")
	add("parkour_three", "parkour", 8, 64, 0, false, "-", "default", 50000, 50000, "block 14 64 0")
	add("parkour_all", "parkour", -3, 64, 0, false, "-", "default", 50000, 50000, "block 25 63 0")
	add("parkour_only", "parkour", -3, 64, 0, false, "-", "parkour", 50000, 50000, "block 8 64 0")
	add("parkour_ceiling", "parkour", -3, 64, 7, false, "-", "default", 50000, 50000, "block 5 64 7")
	add("parkour_diagonal", "parkour", -1, 64, 12, false, "-", "default", 50000, 50000, "block 3 64 14")

	line("world water 0 0 8")
	line("chunks -2 -2 2 1")
	fill(-12, 40, -12, 32, 50, 12, "stone")
	fill(-12, 51, -12, 32, 55, 12, "stone")
	fill(0, 51, -10, 20, 55, 10, "water[level=0]")
	fill(8, 51, -2, 10, 52, 2, "stone")
	add("water_cross", "water", -5, 56, 0, false, "-", "default", 50000, 50000, "block 25 56 0")
	add("water_dive", "water", -5, 56, 0, false, "-", "default", 50000, 50000, "block 5 51 0")
	add("water_onto_rock", "water", -5, 56, 0, false, "-", "default", 50000, 50000, "block 9 53 0")
	add("water_out", "water", 10, 56, 5, false, "-", "default", 50000, 50000, "xz -8 5")
	add("water_mine_floor", "water", -5, 56, 0, true, pick, "default", 50000, 50000, "block 5 49 0")

	line("world mining 0 0 8")
	line("chunks -1 -1 3 0")
	fill(-5, 63, -3, 45, 63, 3, "stone")
	fill(-5, 64, -2, 45, 66, -2, "stone")
	fill(-5, 64, 2, 45, 66, 2, "stone")
	fill(-5, 67, -2, 45, 67, 2, "stone")
	fill(10, 64, -1, 10, 66, 1, "stone")
	fill(20, 64, -1, 20, 65, 1, "stone")
	fill(20, 66, -1, 20, 66, 1, "sand")
	fill(25, 64, -1, 25, 66, 1, "gravel")
	fill(30, 64, -1, 30, 66, 1, "stone")
	fill(31, 66, 0, 31, 66, 0, "lava[level=0]")
	fill(35, 64, -1, 35, 66, 1, "oak_planks")
	fill(38, 64, -1, 38, 66, 1, "obsidian")
	add("mine_pickaxe", "mining", 0, 64, 0, true, pick, "default", 50000, 50000, "block 34 64 0")
	add("mine_hand", "mining", 0, 64, 0, true, "-", "default", 50000, 50000, "block 34 64 0")
	add("mine_tools", "mining", 0, 64, 0, true, tools, "default", 50000, 50000, "block 37 64 0")
	add("mine_off", "mining", 0, 64, 0, false, "-", "default", 20000, 20000, "block 15 64 0")
	add("mine_obsidian", "mining", 36, 64, 0, true, pick, "default", 50000, 50000, "block 42 64 0")
	add("mine_down", "mining", 0, 64, 0, true, pick, "default", 50000, 50000, "y 60")

	line("world minebench 0 0 32")
	line("chunks -4 -4 3 3")
	fill(-64, -64, -64, 63, 319, 63, "stone")
	add("minebench", "minebench", -64, 4, -64, true, "-", "default", 1000000, 1000000, "block 0 4 0")

	line("world caves 0 0 8")
	line("chunks -3 -3 2 2")
	fill(-40, 39, -40, 39, 39, 39, "bedrock")
	fill(-40, 40, -40, 39, 80, 39, "stone")
	line("noise -40 40 -40 39 80 39 %d 1 45", id("air"))
	line("noise -40 40 -40 39 80 39 %d 2 3", id("coal_ore"))
	fill(-2, 60, -2, 2, 62, 2, "air")
	fill(-3, 59, -3, 3, 59, 3, "stone")
	add("caves_pickaxe", "caves", 0, 60, 0, true, pick, "default", 50000, 50000, "block 25 55 -20")
	add("caves_hand", "caves", 0, 60, 0, true, "-", "default", 50000, 50000, "block -20 66 18")
	add("caves_no_mining", "caves", 0, 60, 0, false, "-", "default", 50000, 50000, "block 20 58 20")
	add("caves_xz", "caves", 0, 60, 0, true, tools, "default", 50000, 50000, "xz -30 -30")
	add("caves_up", "caves", 0, 60, 0, true, pick, "default", 50000, 50000, "y 79")
	add("caves_partial", "caves", 0, 60, 0, false, "-", "default", 10000, 10000, "block 38 45 38")

	line("world hazards 0 0 8")
	line("chunks -2 -2 1 1")
	fill(-20, 63, -20, 20, 63, 20, "stone")
	fill(-3, 64, -3, 3, 65, 3, "cobweb")
	fill(5, 63, -6, 8, 63, 6, "lava[level=0]")
	fill(-8, 64, -10, 8, 64, -10, "oak_fence[east=false,north=false,south=false,waterlogged=false,west=false]")
	fill(-8, 63, 10, 8, 63, 12, "magma_block")
	fill(-12, 64, -4, -12, 66, 4, "glass")
	add("hazards_cobweb", "hazards", -6, 64, 0, false, "-", "default", 50000, 50000, "block 4 64 0")
	add("hazards_lava", "hazards", 3, 64, 0, false, "-", "default", 50000, 50000, "block 12 64 0")
	add("hazards_fence", "hazards", 0, 64, -14, false, "-", "default", 50000, 50000, "block 0 64 -6")
	add("hazards_magma", "hazards", 0, 64, 6, false, "-", "default", 50000, 50000, "block 0 64 15")
	add("hazards_glass_mine", "hazards", -15, 64, 0, true, pick, "default", 50000, 50000, "block -9 64 0")

	line("world corridor 20 0 25")
	line("chunks 0 0 40 0")
	fill(0, 63, 0, 655, 63, 15, "stone")
	add("corridor_long", "corridor", 2, 64, 8, false, "-", "default", 200000, 200000, "block 600 64 8")
	add("corridor_short", "corridor", 2, 64, 8, false, "-", "basic", 50000, 50000, "block 200 64 8")

	// the worlds of azalea's simulation tests, searched without simulating
	for _, sim := range simulationTestWorlds {
		line("world %s 0 0 8", sim.name)
		chunks := map[core.ChunkPos]bool{}
		for _, p := range sim.stone {
			chunks[p.ChunkPos()] = true
		}
		for _, e := range sim.extra {
			chunks[e.pos.ChunkPos()] = true
		}
		for _, c := range slices.SortedFunc(maps.Keys(chunks), func(a, b core.ChunkPos) int {
			return cmp.Or(cmp.Compare(a.X, b.X), cmp.Compare(a.Z, b.Z))
		}) {
			line("chunks %d %d %d %d", c.X, c.Z, c.X, c.Z)
		}
		for _, p := range sim.stone {
			fill(p.X, p.Y, p.Z, p.X, p.Y, p.Z, "stone")
		}
		for _, e := range sim.extra {
			fill(e.pos.X, e.pos.Y, e.pos.Z, e.pos.X, e.pos.Y, e.pos.Z, e.state)
		}
		add(sim.name, sim.name, sim.start.X, sim.start.Y, sim.start.Z, sim.mining, "-", "default", 1_000_000, 5_000_000,
			fmt.Sprintf("block %d %d %d", sim.end.X, sim.end.Y, sim.end.Z))
	}

	for _, s := range specs {
		line("case %s %s %d %d %d %s %s %s %d %d %s", s.name, s.world, s.start.X, s.start.Y, s.start.Z,
			map[bool]string{false: "0", true: "1"}[s.mining], s.hotbar, s.successors, s.minN, s.maxN, s.goal)
	}

	if err := os.MkdirAll(filepath.Dir(parityCasesFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(parityCasesFile, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkParity(b *testing.B) {
	worlds, cases := loadParityCases(b)
	for _, c := range cases {
		w := worlds[c.world].w
		goal := parityGoal(b, c.goal, w)
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			nodes := 0
			for b.Loop() {
				nodes += runParityAStar(b, c, w, goal).nodes
			}
			b.ReportMetric(float64(nodes)/b.Elapsed().Seconds()/1e6, "Mnodes/s")
		})
	}
}
