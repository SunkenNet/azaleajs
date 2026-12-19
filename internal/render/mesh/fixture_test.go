package mesh

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

func writeFile(t testing.TB, root, rel, text string) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writePNG(t testing.TB, root, rel string, img image.Image) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, img); err != nil {
		t.Fatal(err)
	}
}

func solidImage(w, h int, c color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func twoFrameImage() *image.NRGBA {
	img := solidImage(16, 32, color.NRGBA{R: 255, A: 255})
	for y := 16; y < 32; y++ {
		for x := range 16 {
			img.SetNRGBA(x, y, color.NRGBA{B: 255, A: 255})
		}
	}
	return img
}

func gradientImage(blue uint8) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	for y := range 256 {
		for x := range 256 {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: blue, A: 255})
		}
	}
	return img
}

const cubeModel = `{"textures": {"particle": "#all"}, "elements": [{"from": [0, 0, 0], "to": [16, 16, 16], "faces": {
	"down":  {"texture": "#all", "cullface": "down", "tintindex": TINT},
	"up":    {"texture": "#all", "cullface": "up", "tintindex": TINT},
	"north": {"texture": "#all", "cullface": "north", "tintindex": TINT},
	"south": {"texture": "#all", "cullface": "south", "tintindex": TINT},
	"west":  {"texture": "#all", "cullface": "west", "tintindex": TINT},
	"east":  {"texture": "#all", "cullface": "east", "tintindex": TINT}}}]}`

func writeTestAssets(t testing.TB) string {
	t.Helper()
	root := t.TempDir()
	writeFile(t, root, "atlases/blocks.json", `{"sources": [{"type": "directory", "source": "block", "prefix": "block/"}]}`)
	for name, c := range map[string]color.NRGBA{
		"stone":      {R: 128, G: 128, B: 128, A: 255},
		"glass":      {R: 200, G: 230, B: 255, A: 64},
		"oak_leaves": {G: 160, A: 255},
		"dirt":       {R: 120, G: 80, B: 40, A: 255},
	} {
		writePNG(t, root, "textures/block/"+name+".png", solidImage(16, 16, c))
	}
	writePNG(t, root, "textures/block/water_still.png", twoFrameImage())
	writeFile(t, root, "textures/block/water_still.png.mcmeta", `{"animation": {"frametime": 2}}`)
	writePNG(t, root, "textures/block/water_flow.png", solidImage(32, 32, color.NRGBA{B: 200, A: 255}))
	writePNG(t, root, "textures/colormap/grass.png", gradientImage(7))
	writePNG(t, root, "textures/colormap/foliage.png", gradientImage(9))

	writeFile(t, root, "models/block/cube_all.json", strings.ReplaceAll(cubeModel, "TINT", "-1"))
	writeFile(t, root, "models/block/leaves.json", strings.ReplaceAll(cubeModel, "TINT", "0"))
	writeFile(t, root, "models/block/stone.json", `{"parent": "minecraft:block/cube_all", "textures": {"all": "minecraft:block/stone"}}`)
	writeFile(t, root, "models/block/glass.json", `{"parent": "block/cube_all", "textures": {"all": "block/glass"}}`)
	writeFile(t, root, "models/block/dirt.json", `{"parent": "block/cube_all", "ambientocclusion": false, "textures": {"all": "block/dirt"}}`)
	writeFile(t, root, "models/block/oak_leaves.json", `{"parent": "block/leaves", "textures": {"all": "block/oak_leaves"}}`)
	writeFile(t, root, "models/block/water.json", `{"textures": {"particle": "block/water_still"}}`)
	for _, name := range []string{"stone", "glass", "dirt", "oak_leaves", "water"} {
		writeFile(t, root, "blockstates/"+name+".json", `{"variants": {"": {"model": "minecraft:block/`+name+`"}}}`)
	}
	return root
}

func loadTestAssets(t *testing.T) *BlockAssets {
	t.Helper()
	a, err := LoadBlockAssets(writeTestAssets(t), 256)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

var (
	stone     = block.Default(registry.BlockKindStone)
	glass     = block.Default(registry.BlockKindGlass)
	dirt      = block.Default(registry.BlockKindDirt)
	oakLeaves = block.Default(registry.BlockKindOakLeaves)
	water     = block.Default(registry.BlockKindWater)
)

func waterLevel(t *testing.T, level int) block.State {
	t.Helper()
	p, ok := block.PropertyOf(registry.BlockKindWater, "level")
	if !ok {
		t.Fatal("water has no level")
	}
	state, ok := water.WithInt(p, level)
	if !ok {
		t.Fatalf("level %d", level)
	}
	return state
}

const testMinY, testHeight = 0, 64

func newTestWorld(chunks ...core.ChunkPos) *world.World {
	w := world.NewWorld(world.NewWorldName("minecraft:overworld"), testHeight, testMinY, nil)
	if len(chunks) == 0 {
		for x := int32(-1); x <= 1; x++ {
			for z := int32(-1); z <= 1; z++ {
				chunks = append(chunks, core.ChunkPos{X: x, Z: z})
			}
		}
	}
	for _, pos := range chunks {
		w.Chunks.Upsert(pos, world.NewChunkWithSections(testHeight/16))
	}
	return w
}

func setBlocks(t *testing.T, w *world.World, state block.State, positions ...core.BlockPos) {
	t.Helper()
	for _, pos := range positions {
		if _, ok := w.Chunks.SetBlockState(pos, state); !ok {
			t.Fatalf("set %v", pos)
		}
	}
}

func meshAt(t *testing.T, w *world.World, a *BlockAssets, spos core.ChunkSectionPos, biomes []BiomeElement) MeshResult {
	t.Helper()
	local, ok := BuildLocalSection(w, spos)
	if !ok {
		t.Fatalf("section %v not loaded", spos)
	}
	return MeshSection(local, biomes, a)
}

func quads(t *testing.T, data MeshData) int {
	t.Helper()
	if len(data.Vertices)%4 != 0 || len(data.Indices) != len(data.Vertices)/4*6 {
		t.Fatalf("%d vertices, %d indices", len(data.Vertices), len(data.Indices))
	}
	return len(data.Vertices) / 4
}
