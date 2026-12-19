package engine

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"azaleajs/internal/assets"
	"azaleajs/internal/block"
	"azaleajs/internal/core"
)

const (
	tintGrass   uint32 = 0x7cbd6b
	tintFoliage uint32 = 0x59ae30
	tintWater   uint32 = 0x3f76e4
)

var constantTints = [4]struct {
	name   string
	colour uint32
}{{"birch_leaves", 0x80a755}, {"spruce_leaves", 0x619961}, {"lily_pad", 0x208030}, {"redstone_wire", 0xb02010}}

type preparedFace struct {
	texture  *blockTexture
	uv       [4]float32
	rotation int32
	tint     *[3]float32
}

type preparedElement struct {
	from     [3]float64
	to       [3]float64
	rotation *elementRotation
	faces    [6]*preparedFace
	shade    bool
}

type elementRotation struct {
	origin [3]float64
	angles [3]float64
}

type preparedModel struct {
	xTurns   uint32
	yTurns   uint32
	elements []preparedElement
}

type blockTexture struct {
	image       *image.NRGBA
	frameWidth  uint32
	frameHeight uint32
}

func clampInt64(v, lo, hi int64) int64 {
	return min(max(v, lo), hi)
}

func floorToInt64(v float32) int64 {
	f := math.Floor(float64(v))
	switch {
	case f != f:
		return 0
	case f >= math.MaxInt64:
		return math.MaxInt64
	case f <= math.MinInt64:
		return math.MinInt64
	}
	return int64(f)
}

func (t *blockTexture) sample(u, v float32) [4]float32 {
	width, height := int64(t.frameWidth), int64(t.frameHeight)
	x := clampInt64(floorToInt64(u/16*float32(t.frameWidth)), 0, width-1)
	y := clampInt64(floorToInt64(v/16*float32(t.frameHeight)), 0, height-1)
	pixel := t.image.NRGBAAt(int(x), int(y))
	return [4]float32{float32(pixel.R) / 255, float32(pixel.G) / 255, float32(pixel.B) / 255, float32(pixel.A) / 255}
}

type Hit struct {
	Distance   float64
	Colour     [3]float32
	NormalAxis int
	NormalSign float64
	Shade      bool
}

type BlockTextures struct {
	assets   *assets.Assets
	textures map[string]*blockTexture
	mu       sync.Mutex
	models   map[block.State][]preparedModel
	Packs    []string
}

func rgb(colour uint32) [3]float32 {
	return [3]float32{
		float32((colour>>16)&0xff) / 255,
		float32((colour>>8)&0xff) / 255,
		float32(colour&0xff) / 255,
	}
}

func tintFor(name string) [3]float32 {
	for _, tint := range constantTints {
		if name == tint.name {
			return rgb(tint.colour)
		}
	}
	switch {
	case strings.Contains(name, "water") || name == "bubble_column":
		return rgb(tintWater)
	case strings.Contains(name, "leaves") || name == "vine" || strings.Contains(name, "stem"):
		return rgb(tintFoliage)
	}
	return rgb(tintGrass)
}

func joinFile(folder, name string) string {
	if folder == "" || os.IsPathSeparator(folder[len(folder)-1]) {
		return folder + name
	}
	return folder + string(filepath.Separator) + name
}

func isDirectory(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func ResourcePacks(folder string) []string {
	var packs []string
	if entries, err := os.ReadDir(folder); err == nil {
		var zips []string
		for _, entry := range entries {
			path := joinFile(folder, entry.Name())
			if filepath.Ext(entry.Name()) == ".zip" && entry.Name() != ".zip" {
				zips = append(zips, path)
			}
		}
		sort.Strings(zips)
		packs = append(packs, zips...)
	}
	if isDirectory(joinFile(folder, "assets")) {
		packs = append(packs, folder)
	}
	return packs
}

type namedImage struct {
	name  string
	image *image.NRGBA
}

const packTexturePrefix = "assets/minecraft/textures/"

func packTextures(pack string) ([]namedImage, error) {
	var out []namedImage
	if isDirectory(pack) {
		root := joinFile(pack, packTexturePrefix)
		stack := []string{root}
		for len(stack) > 0 {
			folder := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			entries, _ := os.ReadDir(folder)
			for _, entry := range entries {
				path := joinFile(folder, entry.Name())
				if isDirectory(path) {
					stack = append(stack, path)
					continue
				}
				if filepath.Ext(entry.Name()) != ".png" || entry.Name() == ".png" {
					continue
				}
				rel := strings.TrimPrefix(strings.TrimPrefix(path, root), string(filepath.Separator))
				name := strings.ReplaceAll(strings.TrimSuffix(rel, ".png"), "\\", "/")
				decoded, err := assets.OpenRGBA(path)
				if err != nil {
					return nil, fmt.Errorf("reading %s: %w", path, err)
				}
				out = append(out, namedImage{name: name, image: decoded})
			}
		}
		return out, nil
	}
	file, err := os.Open(pack)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", pack, assets.IOError(err))
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", pack, assets.IOError(err))
	}
	archive, err := zip.NewReader(file, info.Size())
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", pack, err)
	}
	for _, entry := range archive.File {
		rest, ok := strings.CutPrefix(entry.Name, packTexturePrefix)
		if !ok {
			continue
		}
		rest, ok = strings.CutSuffix(rest, ".png")
		if !ok {
			continue
		}
		reader, err := entry.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			return nil, err
		}
		if decoded, err := assets.DecodeRGBA(bytes.NewReader(data)); err == nil {
			out = append(out, namedImage{name: rest, image: decoded})
		}
	}
	return out, nil
}

func LoadBlockTextures(assetsDir string, packs []string) (*BlockTextures, error) {
	dir := assetsDir
	if isDirectory(joinFile(assetsDir, "minecraft/blockstates")) {
		dir = joinFile(assetsDir, "minecraft")
	}
	loaded, err := assets.LoadAssets(dir)
	if err != nil {
		return nil, fmt.Errorf("loading assets from %s: %w", dir, err)
	}
	textures := make(map[string]*blockTexture, len(loaded.BlockTextures))
	for name, entry := range loaded.BlockTextures {
		width, height := entry.Size()
		textures[name] = &blockTexture{image: entry.Data, frameWidth: width, frameHeight: height}
	}
	var used []string
	for _, pack := range packs {
		found, err := packTextures(pack)
		if err != nil {
			return nil, err
		}
		if len(found) == 0 {
			continue
		}
		for _, named := range found {
			bounds := named.image.Bounds()
			width, height := uint32(bounds.Dx()), uint32(bounds.Dy())
			// An animated strip keeps its square frames.
			textures[named.name] = &blockTexture{image: named.image, frameWidth: width, frameHeight: min(width, height)}
		}
		used = append(used, pack)
	}
	return &BlockTextures{assets: loaded, textures: textures, models: map[block.State][]preparedModel{}, Packs: used}, nil
}

func (b *BlockTextures) texture(model *assets.BlockModel, reference string) *blockTexture {
	name, ok := model.ResolveTexture(reference)
	if !ok {
		return nil
	}
	return b.textures[strings.TrimPrefix(name, "minecraft:")]
}

func remEuclid(v, m int32) int32 {
	r := v % m
	if r < 0 {
		r += m
	}
	return r
}

func (b *BlockTextures) prepare(state block.State) []preparedModel {
	b.mu.Lock()
	found, ok := b.models[state]
	b.mu.Unlock()
	if ok {
		return found
	}
	name := state.Block().Name()
	tint := tintFor(name)
	models := []preparedModel{}
	for _, variant := range b.assets.VariantDescs(state) {
		model := variant.Model
		face := func(face *assets.Face, defaultUV [4]float32) *preparedFace {
			if face == nil {
				return nil
			}
			prepared := &preparedFace{texture: b.texture(model, face.Texture), uv: defaultUV, rotation: remEuclid(face.Rotation, 360)}
			if face.UV != nil {
				prepared.uv = *face.UV
			}
			if face.TintIndex >= 0 {
				prepared.tint = &tint
			}
			return prepared
		}
		elements := make([]preparedElement, 0, len(model.Elements))
		for i := range model.Elements {
			elements = append(elements, prepareElement(&model.Elements[i], face))
		}
		// A block the game draws in code (water, lava, chests, signs) has no elements: a full box with its particle
		// texture.
		if len(elements) == 0 {
			if particle := b.texture(model, "#particle"); particle != nil {
				var tinted *[3]float32
				if strings.Contains(name, "water") {
					tinted = &tint
				}
				var faces [6]*preparedFace
				for i := range faces {
					faces[i] = &preparedFace{texture: particle, uv: [4]float32{0, 0, 16, 16}, tint: tinted}
				}
				elements = append(elements, preparedElement{to: [3]float64{16, 16, 16}, faces: faces, shade: true})
			}
		}
		models = append(models, preparedModel{
			xTurns:   uint32(remEuclid(variant.XRotation, 360) / 90),
			yTurns:   uint32(remEuclid(variant.YRotation, 360) / 90),
			elements: elements,
		})
	}
	b.mu.Lock()
	b.models[state] = models
	b.mu.Unlock()
	return models
}

func (b *BlockTextures) HasModel(state block.State) bool {
	for _, model := range b.prepare(state) {
		if len(model.elements) > 0 {
			return true
		}
	}
	return false
}

func modelSpace(point [3]float64, isPoint bool, xTurns, yTurns uint32) [3]float64 {
	centre := 0.0
	if isPoint {
		centre = 8
	}
	p := [3]float64{point[0] - centre, point[1] - centre, point[2] - centre}
	for range yTurns {
		p = [3]float64{p[2], p[1], -p[0]}
	}
	for range xTurns {
		p = [3]float64{p[0], -p[2], p[1]}
	}
	return [3]float64{p[0] + centre, p[1] + centre, p[2] + centre}
}

func (b *BlockTextures) Hit(state block.State, cell [3]int32, origin, direction [3]float64) (Hit, bool) {
	models := b.prepare(state)
	var best Hit
	found := false
	for _, model := range models {
		local := [3]float64{
			(origin[0] - float64(cell[0])) * 16,
			(origin[1] - float64(cell[1])) * 16,
			(origin[2] - float64(cell[2])) * 16,
		}
		rayOrigin := modelSpace(local, true, model.xTurns, model.yTurns)
		rayDirection := modelSpace([3]float64{direction[0] * 16, direction[1] * 16, direction[2] * 16}, false, model.xTurns, model.yTurns)
		for i := range model.elements {
			element := &model.elements[i]
			o, d := rayOrigin, rayDirection
			if element.rotation != nil {
				o, d = element.rotation.undoPoint(rayOrigin), element.rotation.undoVector(rayDirection)
			}
			t, faceIndex, point, ok := intersect(o, d, element)
			if !ok {
				continue
			}
			if found && best.Distance <= t {
				continue
			}
			face := element.faces[faceIndex]
			if face == nil || face.texture == nil {
				continue
			}
			u, v := faceUV(faceIndex, point, element, face)
			texel := face.texture.sample(u, v)
			if texel[3] < 0.5 {
				continue
			}
			tint := [3]float32{1, 1, 1}
			if face.tint != nil {
				tint = *face.tint
			}
			axis, sign := worldNormal(faceIndex, model.xTurns, model.yTurns)
			best = Hit{
				Distance:   t,
				Colour:     [3]float32{texel[0] * tint[0], texel[1] * tint[1], texel[2] * tint[2]},
				NormalAxis: axis,
				NormalSign: sign,
				Shade:      element.shade,
			}
			found = true
		}
	}
	return best, found
}

// The products are converted before they are summed so that Go cannot fuse them into one rounding (Rust never does).
func (r *elementRotation) undoVector(v [3]float64) [3]float64 {
	p := v
	ax, ay, az := r.angles[0], r.angles[1], r.angles[2]
	if az != 0 {
		s, c := math.Sin(az), math.Cos(az)
		p = [3]float64{float64(p[0]*c) + float64(p[1]*s), -float64(p[0]*s) + float64(p[1]*c), p[2]}
	}
	if ay != 0 {
		s, c := math.Sin(ay), math.Cos(ay)
		p = [3]float64{float64(p[0]*c) - float64(p[2]*s), p[1], float64(p[0]*s) + float64(p[2]*c)}
	}
	if ax != 0 {
		s, c := math.Sin(ax), math.Cos(ax)
		p = [3]float64{p[0], float64(p[1]*c) + float64(p[2]*s), -float64(p[1]*s) + float64(p[2]*c)}
	}
	return p
}

func (r *elementRotation) undoPoint(point [3]float64) [3]float64 {
	o := r.origin
	v := r.undoVector([3]float64{point[0] - o[0], point[1] - o[1], point[2] - o[2]})
	return [3]float64{v[0] + o[0], v[1] + o[1], v[2] + o[2]}
}

func prepareElement(cube *assets.Cube, face func(*assets.Face, [4]float32) *preparedFace) preparedElement {
	from := [3]float64{float64(cube.From[0]), float64(cube.From[1]), float64(cube.From[2])}
	to := [3]float64{float64(cube.To[0]), float64(cube.To[1]), float64(cube.To[2])}
	fx, fy, fz := cube.From[0], cube.From[1], cube.From[2]
	tx, ty, tz := cube.To[0], cube.To[1], cube.To[2]
	// Vanilla's default UVs (FaceBakery.defaultFaceUV).
	faces := [6]*preparedFace{
		face(cube.Faces.Down, [4]float32{fx, 16 - tz, tx, 16 - fz}),
		face(cube.Faces.Up, [4]float32{fx, fz, tx, tz}),
		face(cube.Faces.North, [4]float32{16 - tx, 16 - ty, 16 - fx, 16 - fy}),
		face(cube.Faces.South, [4]float32{fx, 16 - ty, tx, 16 - fy}),
		face(cube.Faces.West, [4]float32{fz, 16 - ty, tz, 16 - fy}),
		face(cube.Faces.East, [4]float32{16 - tz, 16 - ty, 16 - fz, 16 - fy}),
	}
	var rotation *elementRotation
	if cube.Rotation != nil {
		r := cube.Rotation
		var angles [3]float64
		if r.Axis != nil && r.Angle != nil {
			angles[int(*r.Axis)] = core.ToRadians(float64(*r.Angle))
		} else {
			for i, angle := range [3]*float32{r.X, r.Y, r.Z} {
				if angle != nil {
					angles[i] = core.ToRadians(float64(*angle))
				} else {
					angles[i] = core.ToRadians(0)
				}
			}
		}
		rotation = &elementRotation{
			origin: [3]float64{float64(r.Origin[0]), float64(r.Origin[1]), float64(r.Origin[2])},
			angles: angles,
		}
	}
	return preparedElement{from: from, to: to, rotation: rotation, faces: faces, shade: cube.Shade}
}

func intersect(o, d [3]float64, element *preparedElement) (float64, int, [3]float64, bool) {
	near := math.Inf(-1)
	far := math.Inf(1)
	face := 0
	for axis := range 3 {
		lo, hi := math.Min(element.from[axis], element.to[axis]), math.Max(element.from[axis], element.to[axis])
		if math.Abs(d[axis]) < 1e-12 {
			if o[axis] < lo || o[axis] > hi {
				return 0, 0, [3]float64{}, false
			}
			continue
		}
		t1 := (lo - o[axis]) / d[axis]
		t2 := (hi - o[axis]) / d[axis]
		entering := axis * 2
		if t1 > t2 {
			t1, t2 = t2, t1
			entering++
		}
		if t1 > near {
			near = t1
			face = entering
		}
		far = math.Min(far, t2)
		if near > far+1e-9 {
			return 0, 0, [3]float64{}, false
		}
	}
	if near < 0 {
		return 0, 0, [3]float64{}, false
	}
	var index int
	switch face {
	case 2:
		index = 0
	case 3:
		index = 1
	case 4:
		index = 2
	case 5:
		index = 3
	case 0:
		index = 4
	default:
		index = 5
	}
	point := [3]float64{o[0] + float64(d[0]*near), o[1] + float64(d[1]*near), o[2] + float64(d[2]*near)}
	return near, index, point, true
}

func faceUV(faceIndex int, p [3]float64, element *preparedElement, face *preparedFace) (float32, float32) {
	span := func(axis int, value float64) float64 {
		lo, hi := math.Min(element.from[axis], element.to[axis]), math.Max(element.from[axis], element.to[axis])
		if hi-lo < 1e-9 {
			return 0.5
		}
		return math.Min(math.Max((value-lo)/(hi-lo), 0), 1)
	}
	x, y, z := span(0, p[0]), span(1, p[1]), span(2, p[2])
	var fu, fv float64
	switch faceIndex {
	case 0:
		fu, fv = x, 1-z
	case 1:
		fu, fv = x, z
	case 2:
		fu, fv = 1-x, 1-y
	case 3:
		fu, fv = x, 1-y
	case 4:
		fu, fv = z, 1-y
	default:
		fu, fv = 1-z, 1-y
	}
	switch face.rotation {
	case 90:
		fu, fv = fv, 1-fu
	case 180:
		fu, fv = 1-fu, 1-fv
	case 270:
		fu, fv = 1-fv, fu
	}
	u1, v1, u2, v2 := face.uv[0], face.uv[1], face.uv[2], face.uv[3]
	return u1 + float32((u2-u1)*float32(fu)), v1 + float32((v2-v1)*float32(fv))
}

func worldNormal(faceIndex int, xTurns, yTurns uint32) (int, float64) {
	var n [3]float64
	switch faceIndex {
	case 0:
		n = [3]float64{0, -1, 0}
	case 1:
		n = [3]float64{0, 1, 0}
	case 2:
		n = [3]float64{0, 0, -1}
	case 3:
		n = [3]float64{0, 0, 1}
	case 4:
		n = [3]float64{-1, 0, 0}
	default:
		n = [3]float64{1, 0, 0}
	}
	for range xTurns {
		n = [3]float64{n[0], n[2], -n[1]}
	}
	for range yTurns {
		n = [3]float64{-n[2], n[1], n[0]}
	}
	axis := 0
	for candidate := 1; candidate < 3; candidate++ {
		if math.Abs(n[candidate]) >= math.Abs(n[axis]) {
			axis = candidate
		}
	}
	return axis, math.Copysign(1, n[axis])
}

var (
	textureSourcesMu sync.Mutex
	textureAssets    string
	texturePacks     string
	texturesLoaded   bool
	texturesShared   *BlockTextures
	texturesError    string
)

func SetTextureSources(assetsDir, packs string) {
	textureSourcesMu.Lock()
	defer textureSourcesMu.Unlock()
	textureAssets, texturePacks = assetsDir, packs
	texturesLoaded, texturesShared, texturesError = false, nil, ""
}

func SharedBlockTextures() (*BlockTextures, string, bool) {
	textureSourcesMu.Lock()
	defer textureSourcesMu.Unlock()
	if !texturesLoaded {
		texturesShared, texturesError = loadSharedTextures(textureAssets, texturePacks)
		texturesLoaded = true
	}
	return texturesShared, texturesError, texturesShared != nil
}

func loadSharedTextures(assetsDir, packsFolder string) (*BlockTextures, string) {
	dir := assetsDir
	if dir == "" {
		fetched, err := assets.Fetch(assets.MCVersion, assets.DefaultAssetsRoot())
		if err != nil {
			return nil, err.Error()
		}
		dir = fetched
	}
	var packs []string
	if packsFolder != "" {
		packs = ResourcePacks(packsFolder)
	}
	textures, err := LoadBlockTextures(dir, packs)
	if err != nil {
		return nil, err.Error()
	}
	return textures, ""
}
