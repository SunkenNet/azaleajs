package pathfinder

import (
	"bufio"
	"compress/gzip"
	"fmt"
	"math"
	"os"
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/registry"
)

// stateClassMenus are the hotbars testdata/state_classes.txt.gz was dumped
// with, after the class bits of every state.
var stateClassMenus = [][]registry.ItemKind{
	nil,
	{registry.ItemKindDiamondPickaxe},
	{registry.ItemKindWoodenPickaxe, registry.ItemKindStoneShovel, registry.ItemKindIronAxe, registry.ItemKindShears},
}

func stateClassLine(state block.State, caches []*MiningCache) string {
	bits := 0
	for i, set := range []bool{
		IsBlockStatePassable(state),
		IsBlockStateSolid(state),
		IsBlockStateStandable(state),
		IsBlockStateWater(state),
		caches[0].IsLiquid(state),
		caches[0].IsFallingBlock(state),
		IsWaterlogged(state),
	} {
		if set {
			bits |= 1 << i
		}
	}
	line := fmt.Sprint(bits)
	for _, c := range caches {
		line += fmt.Sprintf(" %x", math.Float32bits(c.CostFor(state)))
	}
	return line
}

// TestStateClassesMatchAzalea compares the class bits and mining cost of
// every block state with azalea's.
func TestStateClassesMatchAzalea(t *testing.T) {
	f, err := os.Open("testdata/state_classes.txt.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	caches := make([]*MiningCache, len(stateClassMenus))
	for i, hotbar := range stateClassMenus {
		caches[i] = NewMiningCache(parityMenu(hotbar))
	}
	scanner := bufio.NewScanner(gz)
	state := block.State(0)
	failures := 0
	for ; scanner.Scan(); state++ {
		if got := stateClassLine(state, caches); got != scanner.Text() {
			t.Errorf("%v: got %q, azalea %q", state, got, scanner.Text())
			if failures++; failures > 20 {
				t.FailNow()
			}
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if state != block.StateCount {
		t.Errorf("azalea has %d states, Go %d", state, block.StateCount)
	}
}

func TestSectionTableFindsWhatItHolds(t *testing.T) {
	var table sectionTable
	for round := range 2 {
		held := map[SmallChunkSectionPos]*sectionBitsets{}
		for x := range int16(40) {
			for z := range int16(30) {
				sp := SmallChunkSectionPos{X: x*16 - 300, Y: int32(z%24) - 4, Z: z * 16}
				if table.get(sp) != nil {
					t.Fatalf("round %d: %v found before it was put", round, sp)
				}
				b := &sectionBitsets{pos: sp}
				table.put(b)
				held[sp] = b
			}
		}
		for sp, b := range held {
			if table.get(sp) != b {
				t.Fatalf("round %d: %v not found", round, sp)
			}
		}
		if table.get(SmallChunkSectionPos{X: 1, Y: 2, Z: 3}) != nil {
			t.Fatal("found a section never put")
		}
		table.reset()
		for sp := range held {
			if table.get(sp) != nil {
				t.Fatalf("round %d: %v still there after reset", round, sp)
			}
		}
	}
}
