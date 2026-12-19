package mesh

import (
	"errors"
	"image"
	"image/color"
	"math/rand/v2"
	"reflect"
	"strconv"
	"testing"

	"azaleajs/internal/assets"
)

func randomTextures(seed uint64, count int) map[string]assets.TextureEntry {
	rng := rand.New(rand.NewPCG(seed, 1))
	sizes := []int{8, 16, 16, 16, 32, 64}
	textures := map[string]assets.TextureEntry{}
	for i := range count {
		w, h := sizes[rng.IntN(len(sizes))], sizes[rng.IntN(len(sizes))]
		textures["sprite_"+strconv.Itoa(i)] = assets.TextureEntry{Data: image.NewNRGBA(image.Rect(0, 0, w, h))}
	}
	return textures
}

func TestStitchPacksWithoutOverlap(t *testing.T) {
	textures := randomTextures(7, 120)
	atlas, err := StitchSprites(textures, 512, 512)
	if err != nil {
		t.Fatal(err)
	}
	if len(atlas.Sprites) != len(textures) {
		t.Fatalf("%d sprites placed of %d", len(atlas.Sprites), len(textures))
	}
	var right, bottom uint32
	placed := make([]PlacedSprite, 0, len(atlas.Sprites))
	for name, sprite := range atlas.Sprites {
		w, h := textures[name].Size()
		if sprite.Width != w || sprite.Height != h {
			t.Errorf("%s placed %dx%d, is %dx%d", name, sprite.Width, sprite.Height, w, h)
		}
		if sprite.X+sprite.Width > atlas.Width || sprite.Y+sprite.Height > atlas.Height {
			t.Errorf("%s at %+v outside %dx%d", name, sprite, atlas.Width, atlas.Height)
		}
		right, bottom = max(right, sprite.X+sprite.Width), max(bottom, sprite.Y+sprite.Height)
		placed = append(placed, sprite)
	}
	if atlas.Width != right || atlas.Height != bottom || atlas.Width > 512 || atlas.Height > 512 {
		t.Errorf("atlas %dx%d, used %dx%d", atlas.Width, atlas.Height, right, bottom)
	}
	for i, a := range placed {
		for _, b := range placed[i+1:] {
			if a.X < b.X+b.Width && b.X < a.X+a.Width && a.Y < b.Y+b.Height && b.Y < a.Y+a.Height {
				t.Fatalf("%+v overlaps %+v", a, b)
			}
		}
	}
}

func TestStitchIsDeterministic(t *testing.T) {
	first, err := StitchSprites(randomTextures(3, 80), 256, 512)
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		again, err := StitchSprites(randomTextures(3, 80), 256, 512)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(first, again) {
			t.Fatal("stitching the same textures twice differs")
		}
	}
}

func TestStitchLayout(t *testing.T) {
	sized := func(w, h int) assets.TextureEntry {
		return assets.TextureEntry{Data: image.NewNRGBA(image.Rect(0, 0, w, h))}
	}
	atlas, err := StitchSprites(map[string]assets.TextureEntry{"b": sized(16, 16), "a": sized(16, 16), "big": sized(32, 16)}, 64, 64)
	if err != nil {
		t.Fatal(err)
	}
	want := Atlas{Width: 64, Height: 16, Sprites: map[string]PlacedSprite{
		"big": {0, 0, 32, 16}, "a": {32, 0, 16, 16}, "b": {48, 0, 16, 16},
	}}
	if !reflect.DeepEqual(atlas, want) {
		t.Errorf("%+v, want %+v", atlas, want)
	}

	empty, err := StitchSprites(nil, 64, 64)
	if err != nil || empty.Width != 0 || empty.Height != 0 || len(empty.Sprites) != 0 {
		t.Errorf("empty %+v %v", empty, err)
	}
}

func TestStitchCannotFit(t *testing.T) {
	sized := func(w, h int) assets.TextureEntry {
		return assets.TextureEntry{Data: image.NewNRGBA(image.Rect(0, 0, w, h))}
	}
	for name, textures := range map[string]map[string]assets.TextureEntry{
		"too large": {"x": sized(33, 8)},
		"too many":  {"a": sized(16, 16), "b": sized(16, 16), "c": sized(16, 16), "d": sized(16, 16), "e": sized(16, 16)},
		"empty":     {"z": sized(0, 16)},
	} {
		_, err := StitchSprites(textures, 32, 32)
		var stitch *StitchError
		if !errors.As(err, &stitch) || err.Error() != "Cannot fit sprites into atlas of size 32x32" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestInitialAtlasImageAndAnimation(t *testing.T) {
	flat := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for i := range flat.Pix {
		flat.Pix[i] = 0x55
	}
	textures := map[string]assets.TextureEntry{
		"block/water": {Data: twoFrameImage(), Animation: &assets.Animation{}},
		"block/flat":  {Data: flat},
	}
	atlas, err := StitchSprites(textures, 64, 64)
	if err != nil {
		t.Fatal(err)
	}
	water := atlas.Sprites["block/water"]
	if water.Width != 16 || water.Height != 16 {
		t.Fatalf("animated sprite is one frame: %+v", water)
	}
	img := InitialAtlasImage(atlas, textures)
	if img.Bounds() != image.Rect(0, 0, int(atlas.Width), int(atlas.Height)) {
		t.Fatalf("bounds %v", img.Bounds())
	}
	if got := img.NRGBAAt(int(water.X)+15, int(water.Y)+15); got != (color.NRGBA{R: 255, A: 255}) {
		t.Errorf("first frame pixel %v", got)
	}
	flatAt := atlas.Sprites["block/flat"]
	if got := img.NRGBAAt(int(flatAt.X), int(flatAt.Y)); got != (color.NRGBA{0x55, 0x55, 0x55, 0x55}) {
		t.Errorf("static pixel %v", got)
	}

	m := NewAnimationManager(textures, atlas)
	frames := m.TakeDirty()
	if len(frames) != 1 || frames[0].Name != "block/water" || frames[0].Sprite != water || frames[0].Width != 16 ||
		frames[0].Height != 16 || len(frames[0].Pixels) != 16*16*4 {
		t.Fatalf("initial frames %+v", frames)
	}
	if frames[0].Pixels[0] != 255 || frames[0].Pixels[2] != 0 {
		t.Errorf("frame 0 pixel %v", frames[0].Pixels[:4])
	}
	if len(m.TakeDirty()) != 0 {
		t.Error("taken frames stay dirty")
	}
	m.Tick()
	frames = m.TakeDirty()
	if len(frames) != 1 || frames[0].Pixels[0] != 0 || frames[0].Pixels[2] != 255 || frames[0].Pixels[len(frames[0].Pixels)-2] != 255 {
		t.Fatalf("frame 1 %+v", frames)
	}
	m.Tick()
	if frames = m.TakeDirty(); len(frames) != 1 || frames[0].Pixels[0] != 255 {
		t.Error("animation does not wrap to frame 0")
	}
}

func TestLoadBlockAssets(t *testing.T) {
	a := loadTestAssets(t)
	for _, name := range []string{"block/stone", "block/glass", "block/dirt", "block/oak_leaves", "block/water_still", "block/water_flow"} {
		if _, ok := a.Atlas.Sprites[name]; !ok {
			t.Errorf("%s not in the atlas", name)
		}
	}
	if a.Grass == nil || a.Foliage == nil {
		t.Fatal("colormaps not loaded")
	}
	if got, ok := a.SampleGrass(0.5, 1); !ok || got != [3]float32{127.0 / 255, 127.0 / 255, 7.0 / 255} {
		t.Errorf("grass %v %v", got, ok)
	}
	if got, ok := a.SampleFoliage(1, 1); !ok || got != [3]float32{0, 0, 9.0 / 255} {
		t.Errorf("foliage hot and wet %v %v", got, ok)
	}
	if got, ok := a.SampleFoliage(-3, 7); !ok || got != [3]float32{1, 1, 9.0 / 255} {
		t.Errorf("foliage clamped %v %v", got, ok)
	}
	if _, ok := (&BlockAssets{}).SampleGrass(0.5, 0.5); ok {
		t.Error("sampled a missing colormap")
	}
	if a.NewAnimationManager() == nil || len(a.NewAnimationManager().TakeDirty()) != 1 {
		t.Error("water_still is animated")
	}
	if _, err := LoadBlockAssets(writeTestAssets(t), 16); err == nil || err.Error() != "stitching sprites: Cannot fit sprites into atlas of size 16x16" {
		t.Errorf("small atlas: %v", err)
	}
}
