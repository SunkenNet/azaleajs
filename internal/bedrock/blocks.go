package bedrock

import (
	"encoding/json"
	"fmt"
	"image"
	"strings"
)

// Pack block textures resolve through blocks.json and terrain_texture.json,
// both merged across packs. Terrain is drawn one colour per block, so a
// texture contributes the mean of its opaque pixels and a flipbook the mean
// of the frame showing at the current tick.

type flipbook struct {
	texture string
	ticks   uint64
	frames  []int
	blend   bool
}

type blockTextures struct {
	blocks map[string]string
	// sides has the alias of each side, where a block names them.
	sides     map[string][6]string
	terrain   map[string]string
	flipbooks map[string]*flipbook
	means     map[string][]uint32
	// paths has every variation of an alias, in the order of the block's states.
	paths  map[string][]string
	mips   map[*image.NRGBA]*mipTexture
	frames map[*image.NRGBA][]*image.NRGBA
	mixed  map[mixKey]*mipTexture
}

type mixKey struct {
	a, b *image.NRGBA
	part int
}

func newBlockTextures() blockTextures {
	return blockTextures{blocks: map[string]string{}, terrain: map[string]string{}, flipbooks: map[string]*flipbook{}, means: map[string][]uint32{},
		sides: map[string][6]string{}, paths: map[string][]string{}, mips: map[*image.NRGBA]*mipTexture{}, frames: map[*image.NRGBA][]*image.NRGBA{}, mixed: map[mixKey]*mipTexture{}}
}

func blockKey(name string) string {
	return strings.TrimPrefix(strings.ToLower(name), "minecraft:")
}

// The game's blocks.json still has some blocks by older names.
var olderNames = map[string]string{"grass_block": "grass", "sea_lantern": "sealantern", "trip_wire": "tripwire", "invisible_bedrock": "invisiblebedrock", "iron_chain": "chain",
	"moving_block": "movingblock", "piston_arm_collision": "pistonarmcollision", "sticky_piston_arm_collision": "stickypistonarmcollision", "underwater_torch": "torch",
	"underwater_tnt": "tnt", "colored_torch_red": "torch", "colored_torch_green": "torch", "colored_torch_blue": "torch", "colored_torch_purple": "torch", "hard_glass": "glass",
	"hard_glass_pane": "glass_pane"}

// key is the name by which the packs know a block.
func (t *blockTextures) key(name string) string {
	key := blockKey(name)
	if t.blocks[key] != "" {
		return key
	}
	if older := olderNames[key]; older != "" && t.blocks[older] != "" {
		return older
	}
	if plain, ok := strings.CutPrefix(key, "hard_"); ok && t.blocks[plain] != "" {
		return plain
	}
	return key
}

func (a *assets) parseBlocks(data []byte) error {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(stripComments(data), &doc); err != nil {
		return err
	}
	for name, raw := range doc {
		if name == "format_version" {
			continue
		}
		var def struct {
			Textures json.RawMessage `json:"textures"`
		}
		if err := json.Unmarshal(raw, &def); err != nil {
			return fmt.Errorf("block %s: %w", name, err)
		}
		if len(def.Textures) == 0 {
			continue
		}
		var alias string
		if json.Unmarshal(def.Textures, &alias) != nil {
			var faces map[string]string
			if err := json.Unmarshal(def.Textures, &faces); err != nil {
				return fmt.Errorf("block %s: textures must be an alias or a map of faces", name)
			}
			a.blockTex.sides[blockKey(name)] = sideAliases(faces)
			// Terrain shows mostly walls at walking height.
			for _, face := range []string{"side", "north", "south", "east", "west", "up", "down"} {
				if alias = faces[face]; alias != "" {
					break
				}
			}
		}
		if alias != "" {
			a.blockTex.blocks[blockKey(name)] = alias
		}
	}
	return nil
}

func (a *assets) parseTerrainTextures(data []byte) error {
	var doc struct {
		TextureData map[string]struct {
			Textures json.RawMessage `json:"textures"`
		} `json:"texture_data"`
	}
	if err := json.Unmarshal(stripComments(data), &doc); err != nil {
		return err
	}
	for alias, def := range doc.TextureData {
		path, err := terrainPath(def.Textures)
		if err != nil {
			return fmt.Errorf("texture %s: %w", alias, err)
		}
		a.blockTex.terrain[alias] = path
		if paths, err := texturePaths(def.Textures); err == nil {
			a.blockTex.paths[alias] = paths
		}
	}
	return nil
}

// A terrain texture is a path, an object with a path or weighted variations,
// or a list of those per block state; the first entry stands for the block.
func terrainPath(raw json.RawMessage) (string, error) {
	var path string
	if json.Unmarshal(raw, &path) == nil {
		return path, nil
	}
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) == nil {
		if len(list) == 0 {
			return "", fmt.Errorf("empty texture list")
		}
		return terrainPath(list[0])
	}
	var obj struct {
		Path       string            `json:"path"`
		Variations []json.RawMessage `json:"variations"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return "", fmt.Errorf("textures must be a path, an object or a list")
	}
	if obj.Path != "" {
		return obj.Path, nil
	}
	if len(obj.Variations) > 0 {
		return terrainPath(obj.Variations[0])
	}
	return "", fmt.Errorf("texture has no path")
}

func (a *assets) parseFlipbooks(data []byte) error {
	var list []struct {
		Texture string `json:"flipbook_texture"`
		Tile    string `json:"atlas_tile"`
		Ticks   *int   `json:"ticks_per_frame"`
		Frames  []int  `json:"frames"`
		Blend   *bool  `json:"blend_frames"`
	}
	if err := json.Unmarshal(stripComments(data), &list); err != nil {
		return err
	}
	for i, f := range list {
		if f.Texture == "" || f.Tile == "" {
			return fmt.Errorf("flipbook %d needs flipbook_texture and atlas_tile", i)
		}
		fb := &flipbook{texture: f.Texture, ticks: 1, frames: f.Frames, blend: f.Blend == nil || *f.Blend}
		if f.Ticks != nil {
			if *f.Ticks < 1 {
				return fmt.Errorf("flipbook %s: ticks_per_frame must be positive", f.Tile)
			}
			fb.ticks = uint64(*f.Ticks)
		}
		for _, k := range f.Frames {
			if k < 0 {
				return fmt.Errorf("flipbook %s: negative frame %d", f.Tile, k)
			}
		}
		a.blockTex.flipbooks[f.Tile] = fb
	}
	return nil
}

// frameMeans splits a texture into square frames stacked top to bottom and
// returns each frame's mean opaque colour, 0 for a frame with none.
func frameMeans(im *image.NRGBA) []uint32 {
	w, h := im.Rect.Dx(), im.Rect.Dy()
	if w == 0 || h == 0 {
		return nil
	}
	n := max(1, h/w)
	side := h / n
	means := make([]uint32, n)
	for f := range n {
		var r, g, b, count int
		for y := f * side; y < (f+1)*side; y++ {
			for x := range w {
				p := im.Pix[y*im.Stride+x*4:]
				if p[3] < 128 {
					continue
				}
				r, g, b, count = r+int(p[0]), g+int(p[1]), b+int(p[2]), count+1
			}
		}
		if count > 0 {
			// 0 means air to the terrain caster.
			means[f] = max(1, uint32(r/count)<<16|uint32(g/count)<<8|uint32(b/count))
		}
	}
	return means
}

func (a *assets) frameMeans(path string) []uint32 {
	if m, ok := a.blockTex.means[path]; ok {
		return m
	}
	im, err := a.texture(path)
	if err != nil {
		a.problem("block texture %s: %v", path, err)
		a.blockTex.means[path] = nil
		return nil
	}
	m := frameMeans(im)
	a.blockTex.means[path] = m
	return m
}

func mixColor(a, b uint32, t float64) uint32 {
	var out uint32
	for shift := 0; shift <= 16; shift += 8 {
		x, y := float64(a>>shift&255), float64(b>>shift&255)
		out |= uint32(x+(y-x)*t+.5) << shift
	}
	return max(1, out)
}

// blockColor is the pack colour of a block at a tick, if a pack textures it.
func (a *assets) blockColor(name string, tick uint64) (uint32, bool) {
	if a == nil {
		return 0, false
	}
	alias, ok := a.blockTex.blocks[a.blockTex.key(name)]
	if !ok {
		return 0, false
	}
	if fb, ok := a.blockTex.flipbooks[alias]; ok {
		means := a.frameMeans(fb.texture)
		frames := fb.frames
		if len(frames) == 0 {
			frames = make([]int, len(means))
			for i := range frames {
				frames[i] = i
			}
		}
		if len(means) == 0 || len(frames) == 0 {
			return 0, false
		}
		step := tick / fb.ticks
		at := func(i uint64) uint32 { return means[frames[i%uint64(len(frames))]%len(means)] }
		c := at(step)
		if fb.blend && fb.ticks > 1 {
			c = mixColor(c, at(step+1), float64(tick%fb.ticks)/float64(fb.ticks))
		}
		return c, c != 0
	}
	path, ok := a.blockTex.terrain[alias]
	if !ok {
		return 0, false
	}
	means := a.frameMeans(path)
	if len(means) == 0 || means[0] == 0 {
		return 0, false
	}
	return means[0], true
}

func sideAliases(faces map[string]string) [6]string {
	var out [6]string
	for side, name := range sideNames {
		out[side] = faces[name]
		if out[side] == "" && side != sideUp && side != sideDown {
			out[side] = faces["side"]
		}
		if out[side] == "" {
			out[side] = faces["*"]
		}
	}
	return out
}

// blockFace is the texture of one side of a block of the game, from the packs'
// blocks.json, with how its clear pixels are drawn.
func (a *assets) blockFace(name string, side int, tick uint64) (*mipTexture, paintMode, bool) {
	if a == nil {
		return nil, paintOpaque, false
	}
	key := a.blockTex.key(name)
	alias := a.blockTex.blocks[key]
	if sides, ok := a.blockTex.sides[key]; ok && sides[side] != "" {
		alias = sides[side]
	}
	if alias == "" {
		return nil, paintOpaque, false
	}
	tex, animated := a.terrainTexture(alias, tick)
	if tex == nil {
		return nil, paintOpaque, false
	}
	return tex, modeOf(tex.levels[0], name), animated
}

// modeOf reads from a texture how it is meant: packs say nothing of it.
func modeOf(im *image.NRGBA, name string) paintMode {
	clear, part := 0, 0
	for o := 3; o < len(im.Pix); o += 4 {
		switch v := im.Pix[o]; {
		case v == 0:
			clear++
		case v < 250:
			part++
		}
	}
	switch {
	case strings.Contains(name, "grass_block") || strings.Contains(name, "leaves") && clear == 0:
		return paintOpaque
	case part > clear && part > 0:
		return paintBlend
	case clear > 0:
		return paintCutout
	}
	return paintOpaque
}

// terrainTexture is the texture of a name of terrain_texture.json at a tick, and
// whether it is animated.
func (a *assets) terrainTexture(alias string, tick uint64) (*mipTexture, bool) {
	if a == nil || alias == "" {
		return nil, false
	}
	fb := a.blockTex.flipbooks[alias]
	path, ok := a.blockTex.terrain[alias]
	if fb != nil {
		path, ok = fb.texture, true
	}
	if !ok {
		return nil, false
	}
	im, err := a.texture(path)
	if err != nil {
		a.problem("block texture %s: %v", alias, err)
		return nil, false
	}
	if fb == nil {
		return a.mips(im), false
	}
	frames := a.stack(im)
	order := fb.frames
	at := func(step uint64) *image.NRGBA {
		if len(order) > 0 {
			return frames[order[step%uint64(len(order))]%len(frames)]
		}
		return frames[step%uint64(len(frames))]
	}
	step := tick / fb.ticks
	now := at(step)
	if !fb.blend || fb.ticks < 2 || tick%fb.ticks == 0 {
		return a.mips(now), true
	}
	// Frames fade into each other in at most eight steps.
	part := int(tick % fb.ticks * 8 / fb.ticks)
	key := mixKey{now, at(step + 1), part}
	if m := a.blockTex.mixed[key]; m != nil {
		return m, true
	}
	if len(a.blockTex.mixed) > 2048 {
		clear(a.blockTex.mixed)
	}
	out := image.NewNRGBA(now.Rect)
	for o := range out.Pix {
		out.Pix[o] = uint8((int(key.a.Pix[o])*(8-part) + int(key.b.Pix[o])*part) / 8)
	}
	a.blockTex.mixed[key] = newMips(out)
	return a.blockTex.mixed[key], true
}

func (a *assets) mips(im *image.NRGBA) *mipTexture {
	m := a.blockTex.mips[im]
	if m == nil {
		m = newMips(im)
		a.blockTex.mips[im] = m
	}
	return m
}

// stack splits a texture into its square frames, top to bottom.
func (a *assets) stack(im *image.NRGBA) []*image.NRGBA {
	if f := a.blockTex.frames[im]; f != nil {
		return f
	}
	w, h := im.Rect.Dx(), im.Rect.Dy()
	n := max(1, h/w)
	side := h / n
	out := make([]*image.NRGBA, n)
	for i := range out {
		out[i] = image.NewNRGBA(image.Rect(0, 0, w, side))
		for y := range side {
			o := im.PixOffset(im.Rect.Min.X, im.Rect.Min.Y+i*side+y)
			copy(out[i].Pix[y*out[i].Stride:], im.Pix[o:o+4*w])
		}
	}
	a.blockTex.frames[im] = out
	return out
}

// blockColors gives each palette entry its colour. Pack textures recolour
// blocks that already draw, never change which blocks are solid.
func (s *session) blockColors() []uint32 {
	colors := make([]uint32, len(s.names))
	for i, name := range s.names {
		colors[i] = materialColor(name)
		if colors[i] == 0 {
			continue
		}
		if c, ok := s.assets.blockColor(name, s.tick); ok {
			colors[i] = c
		}
	}
	return colors
}
