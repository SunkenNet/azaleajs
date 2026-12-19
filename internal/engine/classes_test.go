package engine

import (
	"slices"
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/js"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

func TestRecordsPackClassTierAndFlags(t *testing.T) {
	record := uint16(2) | (7 << 4) | FlagSolid
	if ClassOf(record) != 2 {
		t.Errorf("class %d", ClassOf(record))
	}
	if TierOf(record) != 7 {
		t.Errorf("tier %d", TierOf(record))
	}
	if record&FlagSolid == 0 {
		t.Error("not solid")
	}
	params := ClampScanParams(js.ScanParams{Radius: 99, Down: 0, Up: 3, PerClass: 50, Rays: 1000, DarkRange: 0})
	if params.Radius != 16 || params.Down != 1 || params.PerClass != 8 || params.Rays != 96 || params.DarkRange != 1 {
		t.Errorf("clamped %+v", params)
	}
	if OutLen(3) != OutTop+16*15 {
		t.Errorf("out len %d", OutLen(3))
	}
}

func TestSetClassTableRejectsShortBlockRecords(t *testing.T) {
	_, err := SetClassTable(make([]uint16, 3), nil, nil)
	want := "the block records stop at 3 but block kind 3 exists"
	if err == nil || err.Error() != want {
		t.Fatalf("err %v, want %q", err, want)
	}
}

func TestScanSeesLavaBesideTheFeet(t *testing.T) {
	blocks := make([]uint16, registry.NumBlockKind)
	blocks[registry.BlockKindStone] = ClassFiller | FlagSolid
	blocks[registry.BlockKindLava] = ClassHazard | 9<<4
	before, _ := GetClassTable()
	// The table is process-wide: the scripts of later tests in this binary must not classify with this partial one.
	t.Cleanup(func() {
		classTableMu.Lock()
		classTable = before
		classTableMu.Unlock()
	})
	generation, err := SetClassTable(blocks, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	table, ok := GetClassTable()
	if !ok || table.Generation != generation || (before != nil && generation != before.Generation+1) {
		t.Fatalf("generation %d, table %v", generation, table)
	}

	w := world.NewWorld(world.NewWorldName("minecraft:overworld"), 384, -64, nil)
	w.Chunks.Upsert(core.ChunkPos{}, world.NewChunk())
	stone := block.Default(registry.BlockKindStone)
	for x := int32(0); x < 16; x++ {
		for z := int32(0); z < 16; z++ {
			w.SetBlockState(core.BlockPos{X: x, Y: 63, Z: z}, stone)
		}
	}
	w.SetBlockState(core.BlockPos{X: 9, Y: 64, Z: 8}, block.Default(registry.BlockKindLava))

	feet := core.BlockPos{X: 8, Y: 64, Z: 8}
	eyes := core.Vec3{X: 8.5, Y: 65.62, Z: 8.5}
	params := js.ScanParams{Radius: 4, Down: 2, Up: 2, PerClass: 2, Rays: 8, DarkRange: 8}
	var out []int32
	Scan(w, table, feet, eyes, params, &out)
	if len(out) != OutLen(2) {
		t.Fatalf("len %d", len(out))
	}
	checks := []struct {
		name string
		at   int
		want int32
	}{
		{"read", OutRead, 11 * 7 * 11},
		{"filler", OutCounts + int(ClassFiller), 81},
		{"hazard", OutCounts + int(ClassHazard), 1},
		{"hazards", OutHazards, HazardLavaClose | HazardLavaNear},
		{"sky", OutSky, 1},
		{"drop", OutDrop, 0},
		{"edges", OutEdges, 0},
		{"light", OutLightBlock, 0},
		{"top count", OutTopCount, 1},
	}
	for _, check := range checks {
		if out[check.at] != check.want {
			t.Errorf("%s: %d, want %d", check.name, out[check.at], check.want)
		}
	}
	if got := out[OutHazard : OutHazard+4]; !slices.Equal(got, []int32{9, 9, 64, 8}) {
		t.Errorf("nearest hazard %v", got)
	}
	if got := out[OutTop : OutTop+5]; !slices.Equal(got, []int32{int32(ClassHazard), 9, 9, 64, 8}) {
		t.Errorf("top %v", got)
	}
}
