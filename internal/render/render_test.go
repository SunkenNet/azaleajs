//go:build render

package render

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/registry"
	"azaleajs/internal/render/vk"
	"azaleajs/internal/world"
)

func testAssetsDir(t *testing.T) string {
	if dir := os.Getenv("AZALEAJS_ASSETS"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	versions, _ := filepath.Glob(filepath.Join(home, ".cache", "azaleajs", "assets", "*", "minecraft"))
	if len(versions) == 0 {
		t.Skip("no client assets (run `azaleajs assets fetch` or set AZALEAJS_ASSETS)")
	}
	sort.Strings(versions)
	return versions[len(versions)-1]
}

func fixtureWorld() *world.World {
	w := world.NewWorld(world.NewWorldName("minecraft:overworld"), 384, -64, nil)
	grass, dirt, stone := block.Default(registry.BlockKindGrassBlock), block.Default(registry.BlockKindDirt), block.Default(registry.BlockKindStone)
	water, log, leaves := block.Default(registry.BlockKindWater), block.Default(registry.BlockKindOakLog), block.Default(registry.BlockKindOakLeaves)
	for cx := int32(-3); cx <= 3; cx++ {
		for cz := int32(-3); cz <= 3; cz++ {
			w.Chunks.Upsert(core.ChunkPos{X: cx, Z: cz}, world.NewChunkWithSections(384/16))
		}
	}
	set := func(x, y, z int32, s block.State) { w.Chunks.SetBlockState(core.BlockPos{X: x, Y: y, Z: z}, s) }
	for x := int32(-48); x < 64; x++ {
		for z := int32(-48); z < 64; z++ {
			for y := int32(56); y < 60; y++ {
				set(x, y, z, stone)
			}
			set(x, 60, z, dirt)
			set(x, 61, z, dirt)
			set(x, 62, z, grass)
		}
	}
	for x := int32(4); x < 10; x++ {
		for z := int32(-6); z < 0; z++ {
			set(x, 62, z, water)
		}
	}
	for y := int32(63); y < 68; y++ {
		set(-4, y, 6, log)
	}
	for x := int32(-6); x <= -2; x++ {
		for z := int32(4); z <= 8; z++ {
			for y := int32(66); y < 69; y++ {
				if x != -4 || z != 6 || y > 67 {
					set(x, y, z, leaves)
				}
			}
		}
	}
	for y := int32(63); y < 66; y++ {
		set(3, y, 8, stone)
	}
	return w
}

// renderFixture draws the fixture world headless and returns the last frame.
func renderFixture(t *testing.T, width, height uint32, frames int) *image.NRGBA {
	t.Helper()
	assets := testAssetsDir(t)
	if err := vk.Load(); err != nil {
		t.Skipf("no Vulkan loader: %v", err)
	}
	r, err := newRenderer(nil, width, height, rendererArgs{assets: assets, timestamps: true})
	if err != nil {
		t.Fatalf("newRenderer: %v", err)
	}
	defer r.destroy()

	h := NewHandle(Options{}, nil, nil)
	w := fixtureWorld()
	updates := []worldUpdate{worldAdded{w}}
	for cx := int32(-3); cx <= 3; cx++ {
		for cz := int32(-3); cz <= 3; cz++ {
			updates = append(updates, chunkAdded{core.ChunkPos{X: cx, Z: cz}})
		}
	}
	h.push(updates...)
	scene := Scene{
		Bots:     []string{"bot"},
		Followed: &FollowedBot{Name: "bot", World: "minecraft:overworld", Pos: [3]float64{0.5, 63, 0.5}, EyeHeight: 1.62, Yaw: -30, Pitch: 15, Health: 20, HasHealth: true, Food: 20, HasFood: true},
		Entities: []EntitySnapshot{
			{Handle: 1, Kind: registry.EntityKindPlayer, Pos: [3]float64{0.5, 63, 0.5}, Yaw: -30, Width: 0.6, Height: 1.8, IsFollowed: true},
			{Handle: 2, Kind: registry.EntityKindPig, Pos: [3]float64{2.5, 63, 6.5}, Yaw: 90, Width: 0.9, Height: 0.9},
			{Handle: 3, Kind: registry.EntityKindHusk, Pos: [3]float64{-1.5, 63, 8.5}, Yaw: 180, Width: 0.6, Height: 1.95},
		},
	}
	hud := &HudInfo{Name: "bot", Archetype: "test", Step: "rendering", Health: 20, Food: 20, Path: [][3]float64{{0.5, 63, 0.5}, {2.5, 63, 3.5}, {2.5, 63, 5.5}}}
	var shot *image.NRGBA
	for i := 1; i <= frames; i++ {
		r.update(16*time.Millisecond, scene)
		img, err := r.drawFrame(h, scene, hud, i == frames)
		if err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
		if img != nil {
			shot = img
		}
	}
	if shot == nil {
		t.Fatal("no screenshot")
	}
	return shot
}

func TestHeadlessRenderIsNotOneColour(t *testing.T) {
	shot := renderFixture(t, 640, 360, 90)
	colours := map[[3]uint8]int{}
	for i := 0; i < len(shot.Pix); i += 4 {
		colours[[3]uint8{shot.Pix[i], shot.Pix[i+1], shot.Pix[i+2]}]++
	}
	if len(colours) < 50 {
		t.Fatalf("only %d colours", len(colours))
	}
	// the sky fills the top row, the ground the bottom one
	top, bottom := shot.NRGBAAt(630, 2), shot.NRGBAAt(630, 358)
	if top == bottom {
		t.Fatalf("sky and ground are both %v", top)
	}
	if out := os.Getenv("AZALEAJS_RENDER_TEST_PNG"); out != "" {
		file, err := os.Create(out)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if err := png.Encode(file, shot); err != nil {
			t.Fatal(err)
		}
	}
}
