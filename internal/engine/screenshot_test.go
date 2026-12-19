package engine

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"azaleajs/internal/assets"
	"azaleajs/internal/block"
	"azaleajs/internal/client/simtest"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

func stoneFloor() *world.ChunkStorage {
	chunks := world.NewDefaultChunkStorage()
	chunks.Upsert(core.ChunkPos{}, world.NewChunk())
	stone := block.Default(registry.BlockKindStone)
	for x := int32(0); x < 16; x++ {
		for z := int32(0); z < 16; z++ {
			chunks.SetBlockState(core.BlockPos{X: x, Y: 63, Z: z}, stone)
		}
	}
	return chunks
}

func centrePixel(t *testing.T, shot Shot) color.RGBA {
	t.Helper()
	decoded, err := png.Decode(bytes.NewReader(shot.PNG))
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Bounds() != image.Rect(0, 0, 3, 3) {
		t.Fatalf("bounds %v", decoded.Bounds())
	}
	r, g, b, a := decoded.At(1, 1).RGBA()
	return color.RGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: uint8(a >> 8)}
}

func fogged(base [3]float32, shade float32, distance, reach float64) color.RGBA {
	ratio := distance / reach
	fog := float32(min(ratio*ratio, 1))
	var out [3]uint8
	for i := range 3 {
		out[i] = toByte((float32(base[i]*shade*(1-fog)) + float32(skyColour[i]*fog)) * 255)
	}
	return color.RGBA{R: out[0], G: out[1], B: out[2], A: 255}
}

func TestScreenshotDrawsFlatColoursWithoutTextures(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	SetTextureSources(missing, "")
	defer SetTextureSources("", "")
	sim := simtest.NewPlayerSimulation(stoneFloor(), core.Vec3{X: 0.5, Y: 64, Z: 0.5})
	sim.SetDirection(0, 90)
	shot, err := Screenshot(sim.Client, 3, 3, 70, 32)
	if err != nil {
		t.Fatal(err)
	}
	// The operating system's own words: "No such file or directory (os error 2)" here, other text on Windows.
	models := missing + string(filepath.Separator) + "models/block"
	_, notFound := os.ReadDir(models)
	want := "flat colours: no block textures (loading assets from " + missing + ": reading " + models + ": " +
		assets.IOError(notFound).Error() + ")"
	if shot.Textured || shot.Note == nil || *shot.Note != want || len(shot.Packs) != 0 {
		t.Fatalf("textured %v, note %v, packs %v", shot.Textured, shot.Note, shot.Packs)
	}
	eye := sim.EyePosition()
	stone, _ := colourOf("stone")
	if got, want := centrePixel(t, shot), fogged(stone, 1, eye.Y-65+1, 32); got != want {
		t.Errorf("centre %v, want %v", got, want)
	}
}

func TestScreenshotDrawsTexturedBlocksAndEntityBoxes(t *testing.T) {
	SetTextureSources(syntheticAssets(t), "")
	defer SetTextureSources("", "")
	sim := simtest.NewPlayerSimulation(stoneFloor(), core.Vec3{X: 0.5, Y: 64, Z: 0.5})
	sim.SetDirection(0, 90)
	shot, err := Screenshot(sim.Client, 3, 3, 70, 32)
	if err != nil {
		t.Fatal(err)
	}
	if !shot.Textured || shot.Note != nil {
		t.Fatalf("textured %v, note %v", shot.Textured, *shot.Note)
	}
	eye := sim.EyePosition()
	grey := float32(128) / 255
	distance := (16 - (eye.Y-63)*16) / -16
	if got, want := centrePixel(t, shot), fogged([3]float32{grey, grey, grey}, 1, distance, 32); got != want {
		t.Errorf("stone centre %v, want %v", got, want)
	}

	worldName, ok := sim.WorldName()
	if !ok {
		t.Fatal("no world name")
	}
	zombie := entity.New(core.UUID{}, 1000, core.Vec3{X: 0.5, Y: 64, Z: 3.5}, registry.EntityKindZombie, worldName)
	sim.Store().Insert(zombie)
	sim.SetDirection(0, 0)
	shot, err = Screenshot(sim.Client, 3, 3, 70, 32)
	if err != nil {
		t.Fatal(err)
	}
	face := 3.5 - float64(zombie.Dimensions.Width)/2
	if got, want := centrePixel(t, shot), fogged(entityColour("zombie"), 0.68, face-eye.Z, 32); got != want {
		t.Errorf("zombie centre %v, want %v", got, want)
	}
}
