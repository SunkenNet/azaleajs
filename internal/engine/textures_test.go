package engine

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"azaleajs/internal/assets"
	"azaleajs/internal/block"
	"azaleajs/internal/registry"
)

func cachedAssets() (string, bool) {
	root := assets.DefaultAssetsRoot()
	if !assets.IsFetched(root, assets.MCVersion) {
		return "", false
	}
	return assets.VersionDir(root, assets.MCVersion), true
}

func down(t *testing.T, state block.State, textures *BlockTextures, x, z float64) Hit {
	t.Helper()
	hit, ok := textures.Hit(state, [3]int32{}, [3]float64{x, 3, z}, [3]float64{0, -1, 0})
	if !ok {
		t.Fatalf("no hit on %v at %v,%v", state, x, z)
	}
	return hit
}

func stairs(t *testing.T, facing string) block.State {
	t.Helper()
	first, count := block.States(registry.BlockKindOakStairs)
	for id := first; id < first+block.State(count); id++ {
		f, _ := assets.StateProperty(id, "facing")
		half, _ := assets.StateProperty(id, "half")
		shape, _ := assets.StateProperty(id, "shape")
		if f == facing && half == "bottom" && shape == "straight" {
			return id
		}
	}
	t.Fatalf("no oak stairs facing %s", facing)
	return 0
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestRaysSampleBlockTexturesAndResourcePacks(t *testing.T) {
	dir, ok := cachedAssets()
	if !ok {
		t.Skip("no client assets (azaleajs assets fetch)")
	}
	textures, err := LoadBlockTextures(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	stone := block.Default(registry.BlockKindStone)
	hit := down(t, stone, textures, 0.5, 0.5)
	if !near(hit.Distance, 2) {
		t.Errorf("stone distance %v", hit.Distance)
	}
	if hit.NormalAxis != 1 || hit.NormalSign != 1 {
		t.Errorf("stone normal %d %v", hit.NormalAxis, hit.NormalSign)
	}
	stonePNG, err := assets.OpenRGBA(filepath.Join(dir, "minecraft/textures/block/stone.png"))
	if err != nil {
		t.Fatal(err)
	}
	pixel := stonePNG.NRGBAAt(8, 8)
	got := [3]uint8{}
	for i, c := range hit.Colour {
		got[i] = uint8(math.Round(float64(c * 255)))
	}
	if got != [3]uint8{pixel.R, pixel.G, pixel.B} {
		t.Errorf("stone colour %v, texel %v", got, pixel)
	}

	grass := down(t, block.Default(registry.BlockKindGrassBlock), textures, 0.5, 0.5)
	if !(grass.Colour[1] > grass.Colour[0] && grass.Colour[1] > grass.Colour[2]) {
		t.Errorf("not tinted green: %v", grass.Colour)
	}

	plant := block.Default(registry.BlockKindShortGrass)
	hits := 0
	for i := range 16 {
		if _, ok := textures.Hit(plant, [3]int32{}, [3]float64{float64(i)/16 + 0.03, 0.5, -1}, [3]float64{0, 0, 1}); ok {
			hits++
		}
	}
	if hits == 0 || hits == 16 {
		t.Errorf("%d of 16 rays met the plant", hits)
	}

	east := stairs(t, "east")
	if d := down(t, east, textures, 0.25, 0.5).Distance; !near(d, 2.5) {
		t.Errorf("east stairs west half %v", d)
	}
	if d := down(t, east, textures, 0.75, 0.5).Distance; !near(d, 2) {
		t.Errorf("east stairs east half %v", d)
	}
	south := stairs(t, "south")
	if d := down(t, south, textures, 0.5, 0.75).Distance; !near(d, 2) {
		t.Errorf("y 90 turns the step south: %v", d)
	}
	if d := down(t, south, textures, 0.5, 0.25).Distance; !near(d, 2.5) {
		t.Errorf("south stairs north half %v", d)
	}

	pack := filepath.Join(t.TempDir(), "test-resource-pack")
	folder := filepath.Join(pack, "assets/minecraft/textures/block")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	red := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			red.SetNRGBA(x, y, color.NRGBA{R: 255, A: 255})
		}
	}
	file, err := os.Create(filepath.Join(folder, "stone.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, red); err != nil {
		t.Fatal(err)
	}
	file.Close()
	packs := ResourcePacks(pack)
	if !slices.Equal(packs, []string{pack}) {
		t.Fatalf("packs %v", packs)
	}
	packed, err := LoadBlockTextures(dir, packs)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(packed.Packs, packs) {
		t.Errorf("used packs %v", packed.Packs)
	}
	if colour := down(t, stone, packed, 0.5, 0.5).Colour; colour != [3]float32{1, 0, 0} {
		t.Errorf("packed stone %v", colour)
	}
}

func TestVariantTurnsCarryFaceNormals(t *testing.T) {
	cases := []struct {
		face, xTurns, yTurns int
		axis                 int
		sign                 float64
	}{
		{2, 1, 0, 1, -1},
		{5, 0, 1, 2, 1},
		{1, 0, 3, 1, 1},
	}
	for _, c := range cases {
		axis, sign := worldNormal(c.face, uint32(c.xTurns), uint32(c.yTurns))
		if axis != c.axis || sign != c.sign {
			t.Errorf("worldNormal(%d, %d, %d) = %d, %v; want %d, %v", c.face, c.xTurns, c.yTurns, axis, sign, c.axis, c.sign)
		}
	}
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func writePNG(t *testing.T, path string, width, height int, fill color.NRGBA) {
	t.Helper()
	picture := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			picture.SetNRGBA(x, y, fill)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, picture); err != nil {
		t.Fatal(err)
	}
}

func syntheticAssets(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	minecraft := filepath.Join(root, "minecraft")
	writeFile(t, filepath.Join(minecraft, "models/block/cube_all.json"), []byte(`{
		"textures": {"particle": "#all"},
		"elements": [{"from": [0, 0, 0], "to": [16, 16, 16], "faces": {
			"down": {"texture": "#all"}, "up": {"texture": "#all"}, "north": {"texture": "#all"},
			"south": {"texture": "#all"}, "west": {"texture": "#all"}, "east": {"texture": "#all"}}}]}`))
	writeFile(t, filepath.Join(minecraft, "models/block/stone.json"),
		[]byte(`{"parent": "minecraft:block/cube_all", "textures": {"all": "minecraft:block/stone"}}`))
	writeFile(t, filepath.Join(minecraft, "models/block/slab.json"), []byte(`{
		"textures": {"top": {"sprite": "block/stone"}},
		"elements": [{"from": [0, 0, 0], "to": [16, 8, 16], "faces": {
			"down": {"texture": "#top"}, "up": {"texture": "#top", "tintindex": 0}}}]}`))
	writeFile(t, filepath.Join(minecraft, "blockstates/stone.json"), []byte(`{"variants": {"": {"model": "block/stone"}}}`))
	writeFile(t, filepath.Join(minecraft, "blockstates/oak_slab.json"), []byte(`{"variants": {
		"type=bottom": [{"model": "block/slab"}, {"model": "block/stone"}],
		"type=top": {"model": "minecraft:block/slab", "x": 180},
		"type=double": {"model": "block/stone"}}}`))
	writeFile(t, filepath.Join(minecraft, "atlases/blocks.json"),
		[]byte(`{"sources": [{"type": "directory", "source": "block", "prefix": "block/"}]}`))
	writePNG(t, filepath.Join(minecraft, "textures/block/stone.png"), 16, 32, color.NRGBA{R: 128, G: 128, B: 128, A: 255})
	writeFile(t, filepath.Join(minecraft, "textures/block/stone.png.mcmeta"), []byte(`{"animation": {"frametime": 2}}`))
	return root
}

func slab(t *testing.T, kind string) block.State {
	t.Helper()
	first, count := block.States(registry.BlockKindOakSlab)
	for id := first; id < first+block.State(count); id++ {
		if value, _ := assets.StateProperty(id, "type"); value == kind {
			return id
		}
	}
	t.Fatalf("no %s oak slab", kind)
	return 0
}

func TestSyntheticAssetsDrawModelsVariantsAndTints(t *testing.T) {
	textures, err := LoadBlockTextures(syntheticAssets(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	stone := block.Default(registry.BlockKindStone)
	hit := down(t, stone, textures, 0.5, 0.5)
	grey := float32(128) / 255
	if !near(hit.Distance, 2) || hit.NormalAxis != 1 || hit.NormalSign != 1 || !hit.Shade || hit.Colour != [3]float32{grey, grey, grey} {
		t.Errorf("stone %+v", hit)
	}
	if !textures.HasModel(stone) || textures.HasModel(block.Default(registry.BlockKindDirt)) {
		t.Error("only stone and slabs have models")
	}

	bottom := down(t, slab(t, "bottom"), textures, 0.5, 0.5)
	tint := rgb(tintGrass)
	if !near(bottom.Distance, 2.5) || bottom.Colour != [3]float32{grey * tint[0], grey * tint[1], grey * tint[2]} {
		t.Errorf("bottom slab %+v", bottom)
	}
	top := down(t, slab(t, "top"), textures, 0.5, 0.5)
	if !near(top.Distance, 2) || top.NormalAxis != 1 || top.NormalSign != 1 || top.Colour != [3]float32{grey, grey, grey} {
		t.Errorf("top slab (x 180: its untinted down face up) %+v", top)
	}
	if _, ok := textures.Hit(slab(t, "bottom"), [3]int32{}, [3]float64{0.5, 0.75, -1}, [3]float64{0, 0, 1}); ok {
		t.Error("a ray over the bottom slab hit it")
	}
}

func TestResourcePacksListZipsByNameThenTheFolder(t *testing.T) {
	folder := t.TempDir()
	for _, name := range []string{"b.zip", "a.zip", "notes.txt", ".zip"} {
		writeFile(t, filepath.Join(folder, name), nil)
	}
	if packs := ResourcePacks(folder); !slices.Equal(packs, []string{filepath.Join(folder, "a.zip"), filepath.Join(folder, "b.zip")}) {
		t.Errorf("packs %v", packs)
	}
	if err := os.Mkdir(filepath.Join(folder, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if packs := ResourcePacks(folder); len(packs) != 3 || packs[2] != folder {
		t.Errorf("packs %v", packs)
	}
}
