package mesh

import (
	"os"
	"path/filepath"
	"testing"

	"azaleajs/internal/core"
)

func vanillaAssetsDir(t testing.TB) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	matches, _ := filepath.Glob(filepath.Join(home, ".cache", "azaleajs", "assets", "*", "minecraft"))
	for _, dir := range matches {
		if _, err := os.Stat(filepath.Join(dir, "atlases", "blocks.json")); err == nil {
			return dir
		}
	}
	t.Skip("no extracted client assets under ~/.cache/azaleajs/assets")
	return ""
}

func TestVanillaAssets(t *testing.T) {
	a, err := LoadBlockAssets(vanillaAssetsDir(t), 4096)
	if err != nil {
		t.Fatal(err)
	}
	if a.Grass == nil || a.Foliage == nil {
		t.Error("colormaps")
	}
	w := newTestWorld()
	setBlocks(t, w, stone, core.BlockPos{X: 5, Y: 5, Z: 5})
	setBlocks(t, w, glass, core.BlockPos{X: 6, Y: 5, Z: 5})
	setBlocks(t, w, water, core.BlockPos{X: 9, Y: 5, Z: 9})
	mesh := meshAt(t, w, a, core.ChunkSectionPos{}, nil)
	if got := quads(t, mesh.Blocks); got != 11 {
		t.Errorf("%d block quads, want 6 stone + 5 glass", got)
	}
	if got := quads(t, mesh.Water); got != 6 {
		t.Errorf("%d water quads", got)
	}
}

func BenchmarkMeshSection(b *testing.B) {
	a, err := LoadBlockAssets(writeTestAssets(b), 256)
	if err != nil {
		b.Fatal(err)
	}
	local := NewLocalSection(core.ChunkSectionPos{X: 3, Y: 2, Z: -4})
	for x := range localSide {
		for y := range localSide {
			for z := range localSide {
				switch {
				case y < 8:
					local.SetBlock(x, y, z, stone)
				case y < 10:
					local.SetBlock(x, y, z, water)
				case y < 14 && (x+z)%3 == 0:
					local.SetBlock(x, y, z, oakLeaves)
				case y < 14 && (x*z)%5 == 0:
					local.SetBlock(x, y, z, dirt)
				default:
					local.SetBlock(x, y, z, 0)
				}
			}
		}
	}
	biomes := []BiomeElement{plainsBiome()}
	b.ReportAllocs()
	for b.Loop() {
		MeshSection(local, biomes, a)
	}
}
