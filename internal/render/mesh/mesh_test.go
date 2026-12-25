package mesh

import (
	"testing"
	"unsafe"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/world"
)

func TestBlockVertexLayout(t *testing.T) {
	var v BlockVertex
	if unsafe.Sizeof(v) != 36 || unsafe.Offsetof(v.AO) != 12 || unsafe.Offsetof(v.UV) != 16 || unsafe.Offsetof(v.Tint) != 24 {
		t.Fatalf("size %d, offsets %d %d %d", unsafe.Sizeof(v), unsafe.Offsetof(v.AO), unsafe.Offsetof(v.UV), unsafe.Offsetof(v.Tint))
	}
}

func TestFaceCounts(t *testing.T) {
	a := loadTestAssets(t)
	cases := []struct {
		name   string
		blocks map[core.BlockPos]bool
		want   int
	}{
		{"one block", map[core.BlockPos]bool{{X: 5, Y: 5, Z: 5}: true}, 6},
		{"two adjacent", map[core.BlockPos]bool{{X: 5, Y: 5, Z: 5}: true, {X: 6, Y: 5, Z: 5}: true}, 10},
		{"two diagonal", map[core.BlockPos]bool{{X: 5, Y: 5, Z: 5}: true, {X: 6, Y: 6, Z: 5}: true}, 12},
	}
	cube := map[core.BlockPos]bool{}
	for x := int32(3); x < 5; x++ {
		for y := int32(3); y < 5; y++ {
			for z := int32(3); z < 5; z++ {
				cube[core.BlockPos{X: x, Y: y, Z: z}] = true
			}
		}
	}
	cases = append(cases, struct {
		name   string
		blocks map[core.BlockPos]bool
		want   int
	}{"2x2x2 cube", cube, 24})
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newTestWorld()
			for pos := range c.blocks {
				setBlocks(t, w, stone, pos)
			}
			mesh := meshAt(t, w, a, core.ChunkSectionPos{}, nil)
			if got := quads(t, mesh.Blocks); got != c.want {
				t.Errorf("%d quads, want %d", got, c.want)
			}
			if quads(t, mesh.Water) != 0 {
				t.Error("water quads")
			}
			if mesh.Blocks.Section != (core.ChunkSectionPos{}) || mesh.Water.Section != (core.ChunkSectionPos{}) {
				t.Error("section position")
			}
		})
	}
}

func TestNonOccludingNeighbourKeepsFace(t *testing.T) {
	a := loadTestAssets(t)
	for _, neighbour := range []struct {
		name  string
		state block.State
	}{{"glass", glass}, {"leaves", oakLeaves}} {
		t.Run(neighbour.name, func(t *testing.T) {
			w := newTestWorld()
			setBlocks(t, w, stone, core.BlockPos{X: 5, Y: 5, Z: 5})
			setBlocks(t, w, neighbour.state, core.BlockPos{X: 6, Y: 5, Z: 5})
			if got := quads(t, meshAt(t, w, a, core.ChunkSectionPos{}, nil).Blocks); got != 11 {
				t.Errorf("%d quads, want 6 stone + 5 %s", got, neighbour.name)
			}
		})
	}
	if CanOcclude(glass) || CanOcclude(oakLeaves) || CanOcclude(water) || CanOcclude(0) || !CanOcclude(stone) {
		t.Error("CanOcclude")
	}
}

func TestCullingAcrossChunksAndSections(t *testing.T) {
	a := loadTestAssets(t)

	w := newTestWorld()
	setBlocks(t, w, stone, core.BlockPos{X: 15, Y: 15, Z: 0}, core.BlockPos{X: 16, Y: 15, Z: 0}, core.BlockPos{X: 15, Y: 16, Z: 0},
		core.BlockPos{X: 15, Y: 15, Z: -1})
	if got := quads(t, meshAt(t, w, a, core.ChunkSectionPos{}, nil).Blocks); got != 3 {
		t.Errorf("%d quads, want 3 (east, up and north culled by neighbours outside the section)", got)
	}

	alone := newTestWorld(core.ChunkPos{})
	setBlocks(t, alone, stone, core.BlockPos{X: 15, Y: 5, Z: 0})
	if got := quads(t, meshAt(t, alone, a, core.ChunkSectionPos{}, nil).Blocks); got != 6 {
		t.Errorf("%d quads, want 6: an unloaded neighbour is air", got)
	}

	if _, ok := BuildLocalSection(alone, core.ChunkSectionPos{X: 3, Z: 3}); ok {
		t.Error("built a section of an unloaded chunk")
	}

	top := newTestWorld()
	setBlocks(t, top, stone, core.BlockPos{X: 5, Y: testHeight - 1, Z: 5})
	local, _ := BuildLocalSection(top, core.ChunkSectionPos{Y: testHeight/16 - 1})
	if _, present := local.Block(6, 17, 6); present {
		t.Error("block above the world is present")
	}
	if state, present := local.Block(6, 16, 6); !present || state != stone {
		t.Error("top block missing")
	}
	if got := quads(t, MeshSection(local, nil, a).Blocks); got != 6 {
		t.Errorf("%d quads at the world top", got)
	}
}

func TestPositionsAndUVs(t *testing.T) {
	a := loadTestAssets(t)
	w := newTestWorld(core.ChunkPos{X: -1, Z: -1})
	setBlocks(t, w, stone, core.BlockPos{X: -3, Y: 20, Z: -7})
	mesh := meshAt(t, w, a, core.ChunkSectionPos{X: -1, Y: 1, Z: -1}, nil)
	if quads(t, mesh.Blocks) != 6 {
		t.Fatal("quads")
	}
	up := mesh.Blocks.Vertices[:4]
	want := [4][3]float32{{-3, 21, -7}, {-3, 21, -6}, {-2, 21, -6}, {-2, 21, -7}}
	for i, v := range up {
		if v.Position != want[i] {
			t.Errorf("vertex %d at %v, want %v", i, v.Position, want[i])
		}
		if v.Tint != white || v.AO != 3 {
			t.Errorf("vertex %d tint %v ao %v", i, v.Tint, v.AO)
		}
	}
	sprite := a.Atlas.Sprites["block/stone"]
	aw, ah := float32(a.Atlas.Width), float32(a.Atlas.Height)
	u0, v0 := (float32(sprite.X)+0.5)/aw, (float32(sprite.Y)+0.5)/ah
	u1, v1 := (float32(sprite.X)+float32(sprite.Width)-0.5)/aw, (float32(sprite.Y)+float32(sprite.Height)-0.5)/ah
	wantUV := [4][2]float32{{u0, v0}, {u0, v1}, {u1, v1}, {u1, v0}}
	for i, v := range up {
		if v.UV != wantUV[i] {
			t.Errorf("uv %d %v, want %v", i, v.UV, wantUV[i])
		}
	}
	if idx := mesh.Blocks.Indices[:6]; idx[0] != 0 || idx[1] != 1 || idx[2] != 2 || idx[3] != 0 || idx[4] != 2 || idx[5] != 3 {
		t.Errorf("indices %v", idx)
	}
}

func TestAmbientOcclusion(t *testing.T) {
	a := loadTestAssets(t)
	w := newTestWorld()
	setBlocks(t, w, stone, core.BlockPos{X: 5, Y: 5, Z: 5}, core.BlockPos{X: 6, Y: 6, Z: 5})
	up := meshAt(t, w, a, core.ChunkSectionPos{}, nil).Blocks.Vertices[:4]
	if got := [4]float32{up[0].AO, up[1].AO, up[2].AO, up[3].AO}; got != [4]float32{3, 3, 2, 2} {
		t.Errorf("one side: %v", got)
	}

	setBlocks(t, w, stone, core.BlockPos{X: 5, Y: 6, Z: 4})
	up = meshAt(t, w, a, core.ChunkSectionPos{}, nil).Blocks.Vertices[:4]
	if got := [4]float32{up[0].AO, up[1].AO, up[2].AO, up[3].AO}; got != [4]float32{2, 3, 2, 0} {
		t.Errorf("both sides: %v", got)
	}

	setBlocks(t, w, glass, core.BlockPos{X: 4, Y: 6, Z: 6})
	up = meshAt(t, w, a, core.ChunkSectionPos{}, nil).Blocks.Vertices[:4]
	if up[1].AO != 2 {
		t.Errorf("glass corner is full collision and darkens: %v", up[1].AO)
	}

	flat := newTestWorld()
	setBlocks(t, flat, dirt, core.BlockPos{X: 5, Y: 5, Z: 5})
	setBlocks(t, flat, stone, core.BlockPos{X: 6, Y: 6, Z: 5}, core.BlockPos{X: 5, Y: 6, Z: 4})
	for i, v := range meshAt(t, flat, a, core.ChunkSectionPos{}, nil).Blocks.Vertices[:4] {
		if v.AO != 3 {
			t.Errorf("model without ambient occlusion: vertex %d ao %v", i, v.AO)
		}
	}
}

func TestLeavesTint(t *testing.T) {
	a := loadTestAssets(t)
	w := newTestWorld()
	setBlocks(t, w, oakLeaves, core.BlockPos{X: 5, Y: 5, Z: 5})
	biomes := []BiomeElement{{Temperature: 0.5, Downfall: 1, WaterColor: 0x3f76e4}}
	tint := meshAt(t, w, a, core.ChunkSectionPos{}, biomes).Blocks.Vertices[0].Tint
	if want := [3]float32{127.0 / 255, 127.0 / 255, 9.0 / 255}; tint != want {
		t.Errorf("foliage colormap tint %v, want %v", tint, want)
	}

	foliage := int32(0x123456)
	biomes[0].FoliageColor = &foliage
	tint = meshAt(t, w, a, core.ChunkSectionPos{}, biomes).Blocks.Vertices[0].Tint
	if want := [3]float32{0x12 / 255.0, 0x34 / 255.0, 0x56 / 255.0}; tint != want {
		t.Errorf("biome foliage tint %v, want %v", tint, want)
	}

	tint = meshAt(t, w, a, core.ChunkSectionPos{}, nil).Blocks.Vertices[0].Tint
	if tint != [3]float32{0.2, 0.6, 0.2} {
		t.Errorf("unknown biome tint %v", tint)
	}
}

func TestWaterSurface(t *testing.T) {
	a := loadTestAssets(t)
	biomes := []BiomeElement{{Temperature: 0.8, Downfall: 0.4, WaterColor: 0x3f76e4}}

	w := newTestWorld()
	setBlocks(t, w, water, core.BlockPos{X: 5, Y: 5, Z: 5})
	mesh := meshAt(t, w, a, core.ChunkSectionPos{}, biomes)
	if quads(t, mesh.Blocks) != 0 || quads(t, mesh.Water) != 6 {
		t.Fatalf("single source: %d block, %d water quads", quads(t, mesh.Blocks), quads(t, mesh.Water))
	}
	for _, v := range mesh.Water.Vertices[:4] {
		if v.Position[1] != 6 {
			t.Errorf("source top at %v", v.Position)
		}
		if v.Tint != intColorToRGB(0x3f76e4) {
			t.Errorf("tint %v", v.Tint)
		}
	}
	still := quadUVs(a.Atlas.Sprites["block/water_still"], a.Atlas.Width, a.Atlas.Height)
	flow := quadUVs(a.Atlas.Sprites["block/water_flow"], a.Atlas.Width, a.Atlas.Height)
	if mesh.Water.Vertices[0].UV != still[0] || mesh.Water.Vertices[8].UV != flow[0] {
		t.Error("water uvs")
	}

	pool := newTestWorld()
	setBlocks(t, pool, water, core.BlockPos{X: 5, Y: 5, Z: 5}, core.BlockPos{X: 6, Y: 5, Z: 5})
	setBlocks(t, pool, stone, core.BlockPos{X: 5, Y: 4, Z: 5})
	mesh = meshAt(t, pool, a, core.ChunkSectionPos{}, biomes)
	if got := quads(t, mesh.Water); got != 10 {
		t.Errorf("pool: %d water quads, want 2 tops, 2 bottoms and 6 sides", got)
	}
	if got := quads(t, mesh.Blocks); got != 6 {
		t.Errorf("pool: %d block quads", got)
	}

	flowing := newTestWorld()
	setBlocks(t, flowing, waterLevel(t, 4), core.BlockPos{X: 5, Y: 5, Z: 5})
	mesh = meshAt(t, flowing, a, core.ChunkSectionPos{}, biomes)
	corner := float32(5) + averageHeights(0.5, 1, 1)
	for i, v := range mesh.Water.Vertices[:4] {
		if v.Position[1] != corner {
			t.Errorf("flowing top vertex %d at %v, want y %v", i, v.Position, corner)
		}
	}
	if got := mesh.Water.Vertices[9].Position[1]; got != 5.5 {
		t.Errorf("flowing side height %v, want 5.5", got)
	}

	top := newTestWorld()
	setBlocks(t, top, water, core.BlockPos{X: 5, Y: testHeight - 1, Z: 5})
	mesh = meshAt(t, top, a, core.ChunkSectionPos{Y: testHeight/16 - 1}, biomes)
	if got := quads(t, mesh.Water); got != 5 {
		t.Errorf("water under the world top: %d quads, want no top (absent counts as water)", got)
	}

	edge := newTestWorld(core.ChunkPos{})
	setBlocks(t, edge, water, core.BlockPos{X: 15, Y: 5, Z: 5})
	if got := quads(t, meshAt(t, edge, a, core.ChunkSectionPos{}, biomes).Water); got != 5 {
		t.Errorf("water at an unloaded chunk edge: %d quads, want no side there", got)
	}
}

func TestAverageHeights(t *testing.T) {
	if got := averageHeights(1, 1, 1); got != 1 {
		t.Error(got)
	}
	if got, want := averageHeights(0.5, 0.25, 1), float32(0.5+0.25+10)/12; got != want {
		t.Errorf("%v, want %v", got, want)
	}
	if got := averageHeights(-1, -1, -1); got != 0 {
		t.Error(got)
	}
}

func TestBuildLocalSectionCopiesBiomes(t *testing.T) {
	w := newTestWorld()
	w.Chunks.Get(core.ChunkPos{}).Write(func(c *world.Chunk) {
		c.Sections[1].SetBiome(core.ChunkSectionBlockPos{X: 1, Y: 12, Z: 3}, 7)
	})
	local, ok := BuildLocalSection(w, core.ChunkSectionPos{Y: 1})
	if !ok || local.Biome(1, 12, 3) != 7 || local.Biome(0, 0, 0) != 0 {
		t.Error("biomes")
	}
	if local.Pos != (core.ChunkSectionPos{Y: 1}) {
		t.Error("pos")
	}
	if _, present := local.Block(0, 0, 0); !present {
		t.Error("corner neighbour missing")
	}
}
