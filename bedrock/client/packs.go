package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/sandertv/gophertunnel/minecraft/resource"
)

// A layer is one pack's files keyed by lower-case slash path from the pack root.
type layer struct {
	name  string
	files map[string][]byte
}

const (
	maxPackFile  = 4 << 20
	maxPackTotal = 96 << 20
)

func readZipLayer(name string, r io.ReaderAt, size int64) (layer, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return layer{}, err
	}
	// Some packs are zipped with a top-level folder. The manifest marks the root.
	root := ""
	for _, f := range z.File {
		if strings.EqualFold(path.Base(f.Name), "manifest.json") && (root == "" || len(f.Name) < len(root)+len("manifest.json")) {
			root = strings.TrimSuffix(f.Name, path.Base(f.Name))
		}
	}
	l := layer{name: name, files: map[string][]byte{}}
	total := 0
	for _, f := range z.File {
		if f.FileInfo().IsDir() || !strings.HasPrefix(f.Name, root) || f.UncompressedSize64 > maxPackFile {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(rc, maxPackFile))
		rc.Close()
		if err != nil {
			continue
		}
		if total += len(b); total > maxPackTotal {
			return l, fmt.Errorf("%s: pack larger than %d bytes", name, maxPackTotal)
		}
		l.files[strings.ToLower(strings.TrimPrefix(f.Name, root))] = b
	}
	return l, nil
}

func readDirLayer(dir string) (layer, error) {
	l := layer{name: filepath.Base(dir), files: map[string][]byte{}}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		b, err := os.ReadFile(p)
		if err != nil || len(b) > maxPackFile {
			return err
		}
		l.files[strings.ToLower(filepath.ToSlash(rel))] = b
		return nil
	})
	return l, err
}

// Packs arrive in stack order: index 0 is the top of the stack, as in
// world_resource_packs.json, and wins both file paths and identifiers.
func networkLayers(packs []*resource.Pack, order map[string]int) []layer {
	sorted := slices.Clone(packs)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, okA := order[sorted[i].UUID().String()]
		b, okB := order[sorted[j].UUID().String()]
		if !okA || !okB {
			return okA
		}
		return a < b
	})
	var layers []layer
	for _, p := range sorted {
		l, err := readZipLayer(p.Name(), p, int64(p.Len()))
		if err != nil {
			log.Print(err)
		}
		if l.files != nil {
			layers = append(layers, l)
		}
	}
	return layers
}

type clientEntity struct {
	id         string
	materials  map[string]string
	textures   map[string]string
	geometry   map[string]string
	animations map[string]string
	particles  map[string]string
	sounds     map[string]string
	initialize []*molang
	preAnimate []*molang
	animate    []weighted
	scale      *molang
	renderers  []weighted
	pack       string
}

type weighted struct {
	name   string
	weight *molang
}

type renderController struct {
	id         string
	geometry   *molang
	textures   []*molang
	materials  []pattern
	visibility []pattern
	arrays     map[string][]*molang
	color      *[4]*molang
	overlay    *[4]*molang
	hurt, fire *[4]*molang
	noHurt     bool
	uvOffset   [2]*molang
	uvScale    [2]*molang
}

type pattern struct {
	glob string
	expr *molang
}

type assets struct {
	files       map[string][]byte
	origin      map[string]string
	rank        map[string]int
	entities    map[string]*clientEntity
	geometries  map[string]*geometry
	animations  map[string]*animation
	controllers map[string]*animController
	renderers   map[string]*renderController
	sounds      map[string]*soundDefinition
	images      map[string]*image.NRGBA
	blockTex    blockTextures
	pcm         map[string]pcmResult
	problems    []string
}

func (a *assets) problem(format string, args ...any) {
	if len(a.problems) < 256 {
		a.problems = append(a.problems, fmt.Sprintf(format, args...))
	}
}

func loadAssets(layers []layer) *assets {
	a := &assets{files: map[string][]byte{}, origin: map[string]string{}, entities: map[string]*clientEntity{},
		geometries: map[string]*geometry{}, animations: map[string]*animation{}, controllers: map[string]*animController{},
		renderers: map[string]*renderController{}, images: map[string]*image.NRGBA{}, sounds: map[string]*soundDefinition{}, blockTex: newBlockTextures()}
	// Lowest precedence first, so a higher pack replaces both its files and
	// any definitions with the same identifier.
	owner := map[string]int{}
	a.rank = owner
	for i := len(layers) - 1; i >= 0; i-- {
		for name, b := range layers[i].files {
			a.files[name] = b
			a.origin[name] = layers[i].name
			owner[name] = i
		}
	}
	for i := len(layers) - 1; i >= 0; i-- {
		names := make([]string, 0, len(layers[i].files))
		for name := range layers[i].files {
			// Block and terrain texture lists merge across packs.
			if (owner[name] == i || mergedFile(name)) && strings.HasSuffix(name, ".json") {
				names = append(names, name)
			}
		}
		sort.Strings(names)
		for _, name := range names {
			a.parse(name, layers[i].files[name])
		}
	}
	return a
}

func mergedFile(name string) bool {
	return name == "blocks.json" || name == "textures/terrain_texture.json" || name == "textures/flipbook_textures.json"
}

func (a *assets) parse(name string, data []byte) {
	var err error
	switch dir, _, _ := strings.Cut(name, "/"); dir {
	case "entity":
		err = a.parseEntity(name, data)
	case "models":
		err = a.parseGeometry(data)
	case "animations":
		err = a.parseAnimations(data)
	case "animation_controllers":
		err = a.parseControllers(data)
	case "render_controllers":
		err = a.parseRenderers(data)
	case "blocks.json":
		err = a.parseBlocks(data)
	case "textures":
		switch name {
		case "textures/terrain_texture.json":
			err = a.parseTerrainTextures(data)
		case "textures/flipbook_textures.json":
			err = a.parseFlipbooks(data)
		default:
			return
		}
	case "sounds":
		if name == "sounds/sound_definitions.json" {
			err = a.parseSounds(name, data)
		}
	default:
		return
	}
	if err != nil {
		a.problem("%s: %v", name, err)
	}
}

// Bedrock pack JSON allows comments. Strip them outside strings.
func stripComments(b []byte) []byte {
	out := make([]byte, 0, len(b))
	inString := false
	for i := 0; i < len(b); i++ {
		c := b[i]
		if inString {
			out = append(out, c)
			if c == '\\' && i+1 < len(b) {
				i++
				out = append(out, b[i])
			} else if c == '"' {
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
		} else if c == '/' && i+1 < len(b) && b[i+1] == '/' {
			for i < len(b) && b[i] != '\n' {
				i++
			}
			continue
		} else if c == '/' && i+1 < len(b) && b[i+1] == '*' {
			end := bytes.Index(b[i+2:], []byte("*/"))
			if end < 0 {
				break
			}
			i += end + 3
			continue
		}
		out = append(out, c)
	}
	return out
}

func decodeJSON(data []byte, v any) error {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	return json.Unmarshal(stripComments(data), v)
}

// A MoLang field may be a number, boolean or string.
func compileField(raw json.RawMessage) (*molang, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var m molang
	if err := m.UnmarshalJSON(raw); err != nil {
		return nil, err
	}
	return &m, nil
}

func lowerKeys(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[strings.ToLower(k)] = v
	}
	return out
}

// Entries are a name or a one-key object of name to condition.
func parseWeighted(raw []json.RawMessage) ([]weighted, error) {
	var list []weighted
	for _, r := range raw {
		var name string
		if json.Unmarshal(r, &name) == nil {
			list = append(list, weighted{name: name})
			continue
		}
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(r, &obj); err != nil {
			return nil, err
		}
		for k, v := range obj {
			m, err := compileField(v)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", k, err)
			}
			list = append(list, weighted{name: k, weight: m})
		}
	}
	return list, nil
}

func compileList(raw []json.RawMessage) ([]*molang, error) {
	var list []*molang
	for _, r := range raw {
		m, err := compileField(r)
		if err != nil {
			return nil, err
		}
		list = append(list, m)
	}
	return list, nil
}

func (a *assets) parseEntity(name string, data []byte) error {
	var file struct {
		Entity *struct {
			Description struct {
				Identifier string
				Materials  map[string]string
				Textures   map[string]string
				Geometry   map[string]string
				Animations map[string]string
				Particles  map[string]string `json:"particle_effects"`
				Sounds     map[string]string `json:"sound_effects"`
				Scripts    struct {
					Initialize   []json.RawMessage
					PreAnimation []json.RawMessage `json:"pre_animation"`
					Animate      []json.RawMessage
					Scale        json.RawMessage
				}
				RenderControllers []json.RawMessage `json:"render_controllers"`
			}
		} `json:"minecraft:client_entity"`
	}
	if err := decodeJSON(data, &file); err != nil {
		return err
	}
	if file.Entity == nil {
		return nil
	}
	d := file.Entity.Description
	if d.Identifier == "" {
		return fmt.Errorf("client entity without identifier")
	}
	e := &clientEntity{id: d.Identifier, materials: lowerKeys(d.Materials), textures: lowerKeys(d.Textures),
		geometry: lowerKeys(d.Geometry), animations: lowerKeys(d.Animations), particles: lowerKeys(d.Particles),
		sounds: lowerKeys(d.Sounds), pack: a.origin[name]}
	var err error
	if e.initialize, err = compileList(d.Scripts.Initialize); err != nil {
		return fmt.Errorf("initialize: %w", err)
	}
	if e.preAnimate, err = compileList(d.Scripts.PreAnimation); err != nil {
		return fmt.Errorf("pre_animation: %w", err)
	}
	if e.animate, err = parseWeighted(d.Scripts.Animate); err != nil {
		return fmt.Errorf("animate: %w", err)
	}
	if e.scale, err = compileField(d.Scripts.Scale); err != nil {
		return fmt.Errorf("scale: %w", err)
	}
	if e.renderers, err = parseWeighted(d.RenderControllers); err != nil {
		return fmt.Errorf("render_controllers: %w", err)
	}
	a.entities[e.id] = e
	return nil
}

func (a *assets) parseRenderers(data []byte) error {
	var file struct {
		RenderControllers map[string]struct {
			Geometry       json.RawMessage
			Textures       []json.RawMessage
			Materials      []map[string]json.RawMessage
			PartVisibility []map[string]json.RawMessage `json:"part_visibility"`
			Arrays         map[string]map[string][]json.RawMessage
			Color          map[string]json.RawMessage
			OverlayColor   map[string]json.RawMessage `json:"overlay_color"`
			IsHurtColor    map[string]json.RawMessage `json:"is_hurt_color"`
			OnFireColor    map[string]json.RawMessage `json:"on_fire_color"`
			UVAnim         *struct {
				Offset, Scale []json.RawMessage
			} `json:"uv_anim"`
		} `json:"render_controllers"`
	}
	if err := decodeJSON(data, &file); err != nil {
		return err
	}
	for id, def := range file.RenderControllers {
		r := &renderController{id: id, arrays: map[string][]*molang{}}
		var err error
		if r.geometry, err = compileField(def.Geometry); err != nil {
			return fmt.Errorf("%s geometry: %w", id, err)
		}
		if r.textures, err = compileList(def.Textures); err != nil {
			return fmt.Errorf("%s textures: %w", id, err)
		}
		for kind, list := range map[string]*[]pattern{"materials": &r.materials, "part_visibility": &r.visibility} {
			source := def.Materials
			if kind == "part_visibility" {
				source = def.PartVisibility
			}
			for _, entry := range source {
				for glob, raw := range entry {
					m, err := compileField(raw)
					if err != nil {
						return fmt.Errorf("%s %s: %w", id, kind, err)
					}
					*list = append(*list, pattern{strings.ToLower(glob), m})
				}
			}
		}
		for _, arrays := range def.Arrays {
			for name, items := range arrays {
				compiled, err := compileList(items)
				if err != nil {
					return fmt.Errorf("%s %s: %w", id, name, err)
				}
				r.arrays[strings.TrimPrefix(strings.ToLower(name), "array.")] = compiled
			}
		}
		if r.color, err = parseColor(def.Color); err != nil {
			return fmt.Errorf("%s color: %w", id, err)
		}
		if r.overlay, err = parseColor(def.OverlayColor); err != nil {
			return fmt.Errorf("%s overlay_color: %w", id, err)
		}
		r.noHurt = def.IsHurtColor != nil && len(def.IsHurtColor) == 0
		if r.hurt, err = parseColor(def.IsHurtColor); err != nil {
			return fmt.Errorf("%s is_hurt_color: %w", id, err)
		}
		if r.fire, err = parseColor(def.OnFireColor); err != nil {
			return fmt.Errorf("%s on_fire_color: %w", id, err)
		}
		if anim := def.UVAnim; anim != nil {
			for target, source := range map[*[2]*molang][]json.RawMessage{&r.uvOffset: anim.Offset, &r.uvScale: anim.Scale} {
				if source == nil {
					continue
				}
				list, err := compileList(source)
				if err != nil || len(list) != 2 {
					return fmt.Errorf("%s uv_anim: expected two values (%v)", id, err)
				}
				*target = [2]*molang{list[0], list[1]}
			}
		}
		a.renderers[id] = r
	}
	return nil
}

// A tint is four channel expressions; a missing channel is 1.
func parseColor(raw map[string]json.RawMessage) (*[4]*molang, error) {
	if raw == nil {
		return nil, nil
	}
	var out [4]*molang
	for i, channel := range []string{"r", "g", "b", "a"} {
		out[i] = mustMolang("1")
		if v, ok := raw[channel]; ok {
			m, err := compileField(v)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", channel, err)
			}
			out[i] = m
		}
	}
	return &out, nil
}

func (a *assets) texture(ref string) (*image.NRGBA, error) {
	key := strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(ref, ".png"), ".tga"))
	if im, ok := a.images[key]; ok {
		if im == nil {
			return nil, fmt.Errorf("texture %s unavailable", ref)
		}
		return im, nil
	}
	a.images[key] = nil
	file, ok := a.textureFile(key)
	if !ok {
		return nil, fmt.Errorf("texture %s not found", ref)
	}
	data := a.files[file]
	if strings.HasSuffix(file, ".tga") {
		im, err := decodeTGA(data)
		if err != nil {
			return nil, fmt.Errorf("texture %s: %w", ref, err)
		}
		a.images[key] = im
		return im, nil
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("texture %s: %w", ref, err)
	}
	if cfg.Width > 2048 || cfg.Height > 2048 {
		return nil, fmt.Errorf("texture %s larger than 2048 pixels", ref)
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("texture %s: %w", ref, err)
	}
	im, ok := decoded.(*image.NRGBA)
	if !ok {
		im = image.NewNRGBA(decoded.Bounds())
		draw.Draw(im, im.Bounds(), decoded, decoded.Bounds().Min, draw.Src)
	}
	a.images[key] = im
	return im, nil
}

// The highest pack that has the texture wins whatever its format; within
// one pack PNG is preferred to TGA.
func (a *assets) textureFile(key string) (string, bool) {
	best, found := "", false
	for _, ext := range []string{".png", ".tga"} {
		name := key + ext
		if _, ok := a.files[name]; ok && (!found || a.rank[name] < a.rank[best]) {
			best, found = name, true
		}
	}
	return best, found
}

func globMatch(glob, name string) bool {
	if glob == "*" {
		return true
	}
	if prefix, ok := strings.CutSuffix(glob, "*"); ok {
		return strings.HasPrefix(name, prefix)
	}
	return glob == name
}

// A sound event's files from sound_definitions.json. The headless client has
// no audio output, so a fired sound resolves to the file the game would play.
type soundDefinition struct {
	category         string
	files            []soundFile
	minDist, maxDist float64
}

type soundFile struct {
	name          string
	volume, pitch float64
	weight        int
	present       bool
}

func (a *assets) parseSounds(name string, data []byte) error {
	var file struct {
		Definitions map[string]json.RawMessage `json:"sound_definitions"`
	}
	if err := decodeJSON(data, &file); err != nil {
		return err
	}
	defs := file.Definitions
	if defs == nil {
		// Older packs put the definitions at the top level.
		if err := decodeJSON(data, &defs); err != nil {
			return err
		}
		delete(defs, "format_version")
	}
	for event, raw := range defs {
		var def struct {
			Category    string
			Sounds      []json.RawMessage
			MinDistance *float64 `json:"min_distance"`
			MaxDistance *float64 `json:"max_distance"`
		}
		if err := json.Unmarshal(raw, &def); err != nil {
			return fmt.Errorf("%s: %w", event, err)
		}
		d := &soundDefinition{category: def.Category, maxDist: defaultMaxDst}
		if def.MinDistance != nil {
			d.minDist = *def.MinDistance
		}
		if def.MaxDistance != nil {
			d.maxDist = *def.MaxDistance
		}
		if d.minDist < 0 || d.maxDist <= d.minDist {
			return fmt.Errorf("%s: expected 0 <= min_distance < max_distance", event)
		}
		for _, s := range def.Sounds {
			sf := soundFile{volume: 1, pitch: 1, weight: 1}
			if json.Unmarshal(s, &sf.name) != nil {
				var detail struct {
					Name          string
					Volume, Pitch *float64
					Weight        *int
				}
				if err := json.Unmarshal(s, &detail); err != nil || detail.Name == "" {
					return fmt.Errorf("%s: expected a sound name", event)
				}
				sf.name = detail.Name
				if detail.Volume != nil {
					sf.volume = *detail.Volume
				}
				if detail.Pitch != nil {
					sf.pitch = *detail.Pitch
				}
				if detail.Weight != nil {
					sf.weight = max(0, *detail.Weight)
				}
			}
			name := strings.ToLower(sf.name)
			for _, ext := range []string{".ogg", ".fsb", ".wav"} {
				if _, ok := a.files[name+ext]; ok {
					sf.present = true
				}
			}
			d.files = append(d.files, sf)
		}
		a.sounds[strings.ToLower(event)] = d
	}
	return nil
}
