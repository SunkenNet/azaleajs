package mesh

import (
	"fmt"
	"image"
	"math"
	"path/filepath"
	"sync"

	"azaleajs/internal/assets"
)

type BlockAssets struct {
	Models  *assets.Assets
	Atlas   Atlas
	Grass   *image.NRGBA
	Foliage *image.NRGBA

	bakeOnce sync.Once
	baked    *bakedTable
}

func LoadBlockAssets(minecraftDir string, maxTexture uint32) (*BlockAssets, error) {
	models, err := assets.LoadAssets(minecraftDir)
	if err != nil {
		return nil, err
	}
	atlas, err := StitchSprites(models.BlockTextures, maxTexture, maxTexture)
	if err != nil {
		return nil, fmt.Errorf("stitching sprites: %w", err)
	}
	texturesRoot := filepath.Join(minecraftDir, "textures")
	return &BlockAssets{
		Models:  models,
		Atlas:   atlas,
		Grass:   loadColormap(texturesRoot, "colormap/grass.png"),
		Foliage: loadColormap(texturesRoot, "colormap/foliage.png"),
	}, nil
}

func loadColormap(texturesRoot, relative string) *image.NRGBA {
	img, err := assets.OpenRGBA(filepath.Join(texturesRoot, relative))
	if err != nil {
		return nil
	}
	return img
}

func (a *BlockAssets) SampleGrass(temperature, downfall float64) ([3]float32, bool) {
	return sampleColormap(a.Grass, temperature, downfall)
}

func (a *BlockAssets) SampleFoliage(temperature, downfall float64) ([3]float32, bool) {
	return sampleColormap(a.Foliage, temperature, downfall)
}

// clamp01 keeps NaN, as min and max do.
func clamp01[T float32 | float64](v T) T { return min(max(v, 0), 1) }

// saturatingU32 is Rust's `as u32` from a float: NaN and negatives become 0.
func saturatingU32(v float64) uint32 {
	switch {
	case !(v > 0):
		return 0
	case v >= math.MaxUint32:
		return math.MaxUint32
	}
	return uint32(v)
}

func sampleColormap(colormap *image.NRGBA, temperature, downfall float64) ([3]float32, bool) {
	if colormap == nil {
		return [3]float32{}, false
	}
	bounds := colormap.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width == 0 || height == 0 {
		return [3]float32{}, false
	}
	temp := clamp01(temperature)
	rain := clamp01(downfall)
	adjusted := rain * temp
	x := min(saturatingU32((1-temp)*float64(width-1)), uint32(width-1))
	y := min(saturatingU32((1-adjusted)*float64(height-1)), uint32(height-1))
	at := colormap.PixOffset(bounds.Min.X+int(x), bounds.Min.Y+int(y))
	pixel := colormap.Pix[at : at+3]
	return [3]float32{float32(pixel[0]) / 255, float32(pixel[1]) / 255, float32(pixel[2]) / 255}, true
}
