package pathfinder

import (
	"bufio"
	"compress/gzip"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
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
// every block state with azalea's: its last results are of 26.3, numbered as
// 26.4.1 numbers the same states, so the blocks 26.4 added are not in them.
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
	failures, compared := 0, 0
	for ; scanner.Scan(); compared++ {
		number, want, _ := strings.Cut(scanner.Text(), " ")
		id, err := strconv.Atoi(number)
		if err != nil {
			t.Fatal(err)
		}
		state := block.State(id)
		if got := stateClassLine(state, caches); got != want {
			t.Errorf("%v: got %q, azalea %q", state, got, want)
			if failures++; failures > 20 {
				t.FailNow()
			}
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if compared != 35721 {
		t.Errorf("compared %d states", compared)
	}
}

func TestSectionTableFindsWhatItHolds(t *testing.T) {
	var table sectionTable
	for round := range 2 {
		held := map[SmallChunkSectionPos]*sectionClasses{}
		for x := range int16(40) {
			for z := range int16(30) {
				sp := SmallChunkSectionPos{X: x*16 - 300, Y: int32(z%24) - 4, Z: z * 16}
				if table.get(sp) != nil {
					t.Fatalf("round %d: %v found before it was put", round, sp)
				}
				b := &sectionClasses{pos: sp}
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
