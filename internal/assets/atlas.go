package assets

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type SpriteSourceKind uint8

const (
	SourceDirectory SpriteSourceKind = iota
	SourceSingle
	SourceFilter
	SourceUnstitch
	SourcePalettedPermutations
)

type SpriteSource struct {
	Kind SpriteSourceKind

	Source string
	Prefix string

	Resource string
	Sprite   *string

	PatternNamespace *string
	PatternPath      *string

	Textures     []string
	Separator    string
	PaletteKey   string
	Permutations map[string]string
}

type SpriteAtlas struct {
	Sources []SpriteSource
}

func (s *SpriteSource) UnmarshalJSON(data []byte) error {
	var raw struct {
		Type     *string `json:"type"`
		Source   *string `json:"source"`
		Prefix   *string `json:"prefix"`
		Resource *string `json:"resource"`
		Sprite   *string `json:"sprite"`
		Pattern  *struct {
			Namespace *string `json:"namespace"`
			Path      *string `json:"path"`
		} `json:"pattern"`
		Textures     *[]string          `json:"textures"`
		Separator    *string            `json:"separator"`
		PaletteKey   *string            `json:"palette_key"`
		Permutations *map[string]string `json:"permutations"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw.Type == nil {
		return missingField("type")
	}
	switch strings.TrimPrefix(*raw.Type, "minecraft:") {
	case "directory":
		if raw.Source == nil {
			return missingField("source")
		}
		if raw.Prefix == nil {
			return missingField("prefix")
		}
		*s = SpriteSource{Kind: SourceDirectory, Source: *raw.Source, Prefix: *raw.Prefix}
	case "single":
		if raw.Resource == nil {
			return missingField("resource")
		}
		*s = SpriteSource{Kind: SourceSingle, Resource: *raw.Resource, Sprite: raw.Sprite}
	case "filter":
		if raw.Pattern == nil {
			return missingField("pattern")
		}
		*s = SpriteSource{Kind: SourceFilter, PatternNamespace: raw.Pattern.Namespace, PatternPath: raw.Pattern.Path}
	case "unstitch":
		if raw.Resource == nil {
			return missingField("resource")
		}
		*s = SpriteSource{Kind: SourceUnstitch, Resource: *raw.Resource}
	case "paletted_permutations":
		switch {
		case raw.Textures == nil:
			return missingField("textures")
		case raw.PaletteKey == nil:
			return missingField("palette_key")
		case raw.Permutations == nil:
			return missingField("permutations")
		}
		separator := "_"
		if raw.Separator != nil {
			separator = *raw.Separator
		}
		*s = SpriteSource{Kind: SourcePalettedPermutations, Textures: *raw.Textures, Separator: separator,
			PaletteKey: *raw.PaletteKey, Permutations: *raw.Permutations}
	default:
		return fmt.Errorf("unknown variant `%s`", *raw.Type)
	}
	return nil
}

func ParseSpriteAtlas(data []byte) (SpriteAtlas, error) {
	var raw struct {
		Sources *[]SpriteSource `json:"sources"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return SpriteAtlas{}, err
	}
	if raw.Sources == nil {
		return SpriteAtlas{}, missingField("sources")
	}
	return SpriteAtlas{Sources: *raw.Sources}, nil
}

// Animation is a texture's .mcmeta read as the Rust crate reads it: its top-level fields, so a vanilla mcmeta (whose
// fields sit under "animation") gives square frames.
type Animation struct {
	Width  *uint32
	Height *uint32
}

func (a Animation) Size(width, height uint32) (uint32, uint32) {
	side := min(width, height)
	frameWidth, frameHeight := side, side
	switch {
	case a.Width != nil:
		frameWidth = *a.Width
	case a.Height != nil:
		frameWidth = *a.Height
	}
	switch {
	case a.Height != nil:
		frameHeight = *a.Height
	case a.Width != nil:
		frameHeight = *a.Width
	}
	return frameWidth, frameHeight
}

type TextureEntry struct {
	Data      *image.NRGBA
	Animation *Animation
}

func (e TextureEntry) Size() (uint32, uint32) {
	bounds := e.Data.Bounds()
	width, height := uint32(bounds.Dx()), uint32(bounds.Dy())
	if e.Animation == nil {
		return width, height
	}
	return e.Animation.Size(width, height)
}

type atlasError struct {
	kind string
	err  error
}

func (e atlasError) Error() string { return e.kind + e.err.Error() }

func (e atlasError) Unwrap() error { return e.err }

func atlasIO(err error) error { return atlasError{"io: ", IOError(err)} }

func atlasImage(err error) error { return atlasError{"image: ", err} }

func atlasJSON(err error) error { return atlasError{"Serde json error: ", err} }

func stripNamespace(name string) string {
	if _, rest, ok := strings.Cut(name, ":"); ok {
		return rest
	}
	return name
}

func BuildAtlas(texturesRoot string, def SpriteAtlas) (map[string]TextureEntry, error) {
	textures := map[string]TextureEntry{}
	loadExisting := func(path string) (TextureEntry, error) {
		if !exists(path) {
			return TextureEntry{}, atlasError{"missing texture file: ", errors.New(path)}
		}
		return loadTextureEntry(path)
	}
	for _, source := range def.Sources {
		switch source.Kind {
		case SourceDirectory:
			dir := joinPath(texturesRoot, stripNamespace(source.Source))
			if info, err := os.Stat(dir); err != nil || !info.IsDir() {
				continue
			}
			err := visitPNGs(dir, func(path, rel string) error {
				entry, err := loadTextureEntry(path)
				if err != nil {
					return err
				}
				textures[source.Prefix+strings.ReplaceAll(rel, "\\", "/")] = entry
				return nil
			})
			if err != nil {
				return nil, err
			}
		case SourceSingle:
			resource := stripNamespace(source.Resource)
			name := resource
			if source.Sprite != nil {
				name = *source.Sprite
			}
			entry, err := loadExisting(joinPath(texturesRoot, resource+".png"))
			if err != nil {
				return nil, err
			}
			textures[name] = entry
		case SourceFilter:
			if source.PatternPath == nil {
				continue
			}
			pattern, err := regexp.Compile(*source.PatternPath)
			if err != nil {
				return nil, atlasError{"regex: ", err}
			}
			for name := range textures {
				if !pattern.MatchString(name) {
					delete(textures, name)
				}
			}
		case SourceUnstitch:
			return nil, errors.New("not yet implemented: unstitch is not used in minecraft, we dont need it for now")
		case SourcePalettedPermutations:
			for _, base := range source.Textures {
				base = stripNamespace(base)
				basePath := joinPath(texturesRoot, base+".png")
				entry, err := loadExisting(basePath)
				if err != nil {
					return nil, err
				}
				textures[base] = entry
				for key := range source.Permutations {
					entry, err := loadTextureEntry(basePath)
					if err != nil {
						return nil, err
					}
					textures[base+source.Separator+key] = entry
				}
			}
		}
	}
	return textures, nil
}

func loadTextureEntry(path string) (TextureEntry, error) {
	data, err := OpenRGBA(path)
	if err != nil {
		return TextureEntry{}, atlasImage(err)
	}
	mcmeta := strings.TrimSuffix(path, filepath.Ext(path)) + ".png.mcmeta"
	if !exists(mcmeta) {
		return TextureEntry{Data: data}, nil
	}
	text, err := os.ReadFile(mcmeta)
	if err != nil {
		return TextureEntry{}, atlasIO(err)
	}
	var raw struct {
		Width     *uint32          `json:"width"`
		Height    *uint32          `json:"height"`
		Frametime *uint32          `json:"frametime"`
		Frames    *json.RawMessage `json:"frames"`
	}
	if err := json.Unmarshal(text, &raw); err != nil {
		return TextureEntry{}, atlasJSON(err)
	}
	return TextureEntry{Data: data, Animation: &Animation{Width: raw.Width, Height: raw.Height}}, nil
}

func visitPNGs(dir string, visit func(path, rel string) error) error {
	var walk func(current string) error
	walk = func(current string) error {
		entries, err := os.ReadDir(current)
		if err != nil {
			return atlasIO(err)
		}
		for _, entry := range entries {
			path := joinPath(current, entry.Name())
			info, err := os.Stat(path)
			if err == nil && info.IsDir() {
				if err := walk(path); err != nil {
					return err
				}
				continue
			}
			if !strings.EqualFold(strings.TrimPrefix(filepath.Ext(path), "."), "png") {
				continue
			}
			rel := strings.TrimPrefix(strings.TrimPrefix(path, dir), string(filepath.Separator))
			rel = strings.TrimSuffix(rel, ".png")
			if err := visit(path, strings.ReplaceAll(rel, "\\", "/")); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(dir)
}

func OpenRGBA(path string) (*image.NRGBA, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, IOError(err)
	}
	defer file.Close()
	return DecodeRGBA(file)
}

func DecodeRGBA(reader io.Reader) (*image.NRGBA, error) {
	decoded, _, err := image.Decode(reader)
	if err != nil {
		return nil, err
	}
	return ToRGBA8(decoded), nil
}

func narrow16(value uint16) uint8 {
	return uint8((uint32(value) + 128) / 257)
}

// ToRGBA8 converts as the image crate's to_rgba8 does: straight (not premultiplied) alpha, 16-bit samples rounded.
func ToRGBA8(source image.Image) *image.NRGBA {
	if nrgba, ok := source.(*image.NRGBA); ok {
		return nrgba
	}
	bounds := source.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			var pixel color.NRGBA
			switch c := source.At(x, y).(type) {
			case color.NRGBA:
				pixel = c
			case color.Gray:
				pixel = color.NRGBA{R: c.Y, G: c.Y, B: c.Y, A: 0xff}
			case color.Gray16:
				gray := narrow16(c.Y)
				pixel = color.NRGBA{R: gray, G: gray, B: gray, A: 0xff}
			case color.NRGBA64:
				pixel = color.NRGBA{R: narrow16(c.R), G: narrow16(c.G), B: narrow16(c.B), A: narrow16(c.A)}
			case color.RGBA:
				if c.A == 0xff {
					pixel = color.NRGBA{R: c.R, G: c.G, B: c.B, A: c.A}
				} else {
					pixel = color.NRGBAModel.Convert(c).(color.NRGBA)
				}
			case color.RGBA64:
				if c.A == 0xffff {
					pixel = color.NRGBA{R: narrow16(c.R), G: narrow16(c.G), B: narrow16(c.B), A: 0xff}
				} else {
					wide := color.NRGBA64Model.Convert(c).(color.NRGBA64)
					pixel = color.NRGBA{R: narrow16(wide.R), G: narrow16(wide.G), B: narrow16(wide.B), A: narrow16(wide.A)}
				}
			default:
				wide := color.NRGBA64Model.Convert(c).(color.NRGBA64)
				pixel = color.NRGBA{R: narrow16(wide.R), G: narrow16(wide.G), B: narrow16(wide.B), A: narrow16(wide.A)}
			}
			out.SetNRGBA(x-bounds.Min.X, y-bounds.Min.Y, pixel)
		}
	}
	return out
}
