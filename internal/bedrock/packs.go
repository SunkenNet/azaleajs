package bedrock

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"io/fs"
	"log"
	"maps"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"azaleajs/internal/bedrock/jsonui"
	"github.com/sandertv/gophertunnel/minecraft/resource"
)

// A layer is one pack's files keyed by lower-case slash path from the pack root.
type layer struct {
	// id is the number that the pack gives itself.
	id    string
	name  string
	files map[string][]byte
	// problems say what of the pack could not be read.
	problems []string
}

// without notes a file that is left out.
func (l *layer) without(name, why string) {
	if len(l.problems) < 64 {
		l.problems = append(l.problems, l.name+": "+name+": "+why)
	}
}

// useSubPack lays the files of a folder below subpacks over the pack's own.
func (l *layer) useSubPack(folder string) {
	if folder == "" {
		return
	}
	prefix := "subpacks/" + strings.ToLower(folder) + "/"
	found := false
	for _, name := range slices.Sorted(maps.Keys(l.files)) {
		if rest, ok := strings.CutPrefix(name, prefix); ok {
			l.files[rest], found = l.files[name], true
		}
	}
	if !found {
		l.without(prefix, "the sub pack that the server chose is empty")
	}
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
		if f.FileInfo().IsDir() || !strings.HasPrefix(f.Name, root) {
			continue
		}
		if f.UncompressedSize64 > maxPackFile {
			l.without(f.Name, "larger than 4 MiB")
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
func networkLayers(packs []*resource.Pack, order map[string]int, subPacks map[string]string) []layer {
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
		if l.files == nil {
			continue
		}
		l.id = p.UUID().String()
		l.useSubPack(subPacks[p.UUID().String()])
		if p.Encrypted() {
			l.without("the whole pack", "it is encrypted, which this client does not undo")
		}
		layers = append(layers, l)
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
	stretch    [3]*molang
	renderers  []weighted
	pack       string
	// engine is the version of the game that the definition is made for.
	engine engineVersion
	// wears is whether it shows what it holds and wears, and bare leaves the
	// armour out of that.
	wears, bare bool
	litItems    bool
	// parentSetup is a script of an attachable that runs on who wears it.
	parentSetup *molang
}

type engineVersion [3]int

func (v engineVersion) String() string { return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) }

func (v engineVersion) newer(w engineVersion) bool { return slices.Compare(v[:], w[:]) > 0 }

// parseEngine reads "1.21.0" or [1, 21, 0].
func parseEngine(raw json.RawMessage) (v engineVersion) {
	var text string
	if json.Unmarshal(raw, &text) != nil {
		_ = json.Unmarshal(raw, &v)
		return v
	}
	for i, part := range strings.SplitN(text, ".", 4)[:min(3, strings.Count(text, ".")+1)] {
		v[i], _ = strconv.Atoi(part)
	}
	return v
}

// engineOf is the version of the game that a pack is made for.
func engineOf(l layer) engineVersion {
	var manifest struct {
		Header struct {
			Engine json.RawMessage `json:"min_engine_version"`
		}
	}
	_ = decodeJSON(l.files["manifest.json"], &manifest)
	return parseEngine(manifest.Header.Engine)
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
	// unlit models ignore the light of their place.
	unlit    bool
	uvOffset [2]*molang
	uvScale  [2]*molang
}

type pattern struct {
	glob string
	expr *molang
}

type assets struct {
	// vanilla is the game's own pack below all others, or nil.
	vanilla    *vanillaPack
	files      map[string][]byte
	origin     map[string]string
	rank       map[string]int
	entities   map[string]*clientEntity
	geometries map[string]*geometry
	// oldModels are those of the first format, and based the ones that wait for
	// the base that they name.
	oldModels   map[string]*oldModel
	based       []string
	animations  map[string]*animation
	controllers map[string]*animController
	renderers   map[string]*renderController
	sounds      map[string]*soundDefinition
	images      map[string]*image.NRGBA
	blockTex    blockTextures
	pcm         map[string]pcmResult
	attachables map[string][]*attachable
	fogs        map[string]fogDef
	biomes      map[string]*biomeLook
	itemTex     map[string][]string
	icons       map[string]string
	soundEvents map[string]eventSound
	lang        map[string]string
	fonts       map[int]*image.NRGBA
	signs       map[signKey]sign
	texts       map[textKey]textPicture
	uiTextures  map[string]*uiTexture
	// uiPacks are the packs with files of the interface, the top one first, and
	// ui is what they make with the game's own.
	uiPacks []jsonui.Pack
	ui      *jsonui.Library
	// extruded are pictures made into models.
	extruded map[*image.NRGBA][]extrusion
	dyes     map[dyedKey]*image.NRGBA
	// engine is the version that the top pack is made for.
	engine engineVersion
	// packs are the numbers and names of all packs.
	packs map[string]bool
	// effects are those of the vanilla pack.
	effects effects
	// pixels is the size of all images.
	pixels int
	// unread says why a texture cannot be had.
	unread   map[string]error
	problems []string
}

func (a *assets) problem(format string, args ...any) {
	if len(a.problems) < 256 {
		a.problems = append(a.problems, printable(clip(fmt.Sprintf(format, args...), 1024)))
	}
}

func emptyAssets() *assets {
	return &assets{files: map[string][]byte{}, origin: map[string]string{}, rank: map[string]int{}, entities: map[string]*clientEntity{},
		geometries: map[string]*geometry{}, animations: map[string]*animation{}, controllers: map[string]*animController{},
		renderers: map[string]*renderController{}, images: map[string]*image.NRGBA{}, sounds: map[string]*soundDefinition{}, blockTex: newBlockTextures(),
		attachables: map[string][]*attachable{}, fogs: map[string]fogDef{}, biomes: map[string]*biomeLook{}, itemTex: map[string][]string{},
		soundEvents: map[string]eventSound{}, lang: map[string]string{}, fonts: map[int]*image.NRGBA{}, signs: map[signKey]sign{}, texts: map[textKey]textPicture{}, uiTextures: map[string]*uiTexture{}, extruded: map[*image.NRGBA][]extrusion{},
		packs: map[string]bool{}, unread: map[string]error{}}
}

func loadAssets(layers []layer) *assets { return loadAssetsOver(nil, layers) }

// loadAssetsOver lays packs over the game's own, if there is a copy of it.
func loadAssetsOver(v *vanillaPack, layers []layer) *assets {
	a := emptyAssets()
	if v != nil {
		a = v.definitions(layers).over()
		a.packs["vanilla"] = true
	}
	for _, l := range layers {
		a.packs[strings.ToLower(l.id)], a.packs[strings.ToLower(l.name)] = true, true
	}
	delete(a.packs, "")
	if len(layers) > 0 {
		a.engine = engineOf(layers[0])
	}
	a.uiPacks = uiFiles(layers)
	// Lowest precedence first, so a higher pack replaces both its files and
	// any definitions with the same identifier.
	for i := len(layers) - 1; i >= 0; i-- {
		for name, b := range layers[i].files {
			a.files[name] = b
			a.origin[name] = layers[i].name
			a.rank[name] = i
		}
	}
	for i := len(layers) - 1; i >= 0; i-- {
		for _, p := range layers[i].problems {
			a.problem("%s", p)
		}
		for _, name := range slices.Sorted(maps.Keys(layers[i].files)) {
			if name == languageFile {
				a.parseLanguage(layers[i].files[name])
			}
			if (a.rank[name] == i || mergedFiles[name]) && strings.HasSuffix(name, ".json") {
				a.parse(name, layers[i].files[name])
			}
		}
	}
	if err := a.buildBased(); err != nil {
		a.problem("%v", err)
	}
	return a
}

// has tells whether any pack has a file, and read gives what the highest has.
func (a *assets) has(name string) bool {
	_, ok := a.files[name]
	return ok || a.vanilla.has(name)
}

func (a *assets) read(name string) []byte {
	if b, ok := a.files[name]; ok {
		return b
	}
	return a.vanilla.read(name)
}

// above is the place of a file's pack in the stack. The game's own is last.
func (a *assets) above(name string) int {
	if i, ok := a.rank[name]; ok {
		return i
	}
	return math.MaxInt
}

// The client speaks the language that it tells the server at login.
const languageFile = "texts/en_us.lang"

// These files merge across packs instead of replacing each other.
var mergedFiles = map[string]bool{"blocks.json": true, "textures/terrain_texture.json": true, "textures/flipbook_textures.json": true,
	"textures/item_texture.json": true, "sounds.json": true, "biomes_client.json": true, "sounds/sound_definitions.json": true}

// geometry finds a block's or entity's geometry by its identifier.
func (a *assets) geometry(id string) *geometry {
	if a == nil {
		return nil
	}
	if g := a.geometries[id]; g != nil {
		return g
	}
	id, _, _ = strings.Cut(id, ":geometry.full")
	return a.geometries[strings.TrimPrefix(id, "minecraft:")]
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
	case "attachables":
		err = a.parseAttachable(name, data)
	case "fogs":
		err = a.parseFog(data)
	case "biomes":
		err = a.parseClientBiome(data)
	case "biomes_client.json":
		err = a.parseBiomes(data)
	case "sounds.json":
		err = a.parseSoundEvents(data)
	case "blocks.json":
		err = a.parseBlocks(data)
	case "textures":
		switch name {
		case "textures/terrain_texture.json":
			err = a.parseTerrainTextures(data)
		case "textures/flipbook_textures.json":
			err = a.parseFlipbooks(data)
		case "textures/item_texture.json":
			err = a.parseItemTextures(data)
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

// eachField goes through an object in the order of its file.
func eachField(raw json.RawMessage, do func(name string, value json.RawMessage) error) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return fmt.Errorf("expected an object")
	}
	for d.More() {
		name, err := d.Token()
		if err != nil {
			return err
		}
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return err
		}
		if err := do(name.(string), value); err != nil {
			return err
		}
	}
	return nil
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

// compileList reads a list of strings, which are one script together: a block
// may open in one string and close in another.
func compileList(raw []json.RawMessage) ([]*molang, error) {
	var list []*molang
	var wrong error
	for _, r := range raw {
		m, err := compileField(r)
		if err != nil {
			wrong = err
			break
		}
		list = append(list, m)
	}
	if wrong == nil {
		return list, nil
	}
	var joined strings.Builder
	for _, r := range raw {
		var text string
		if json.Unmarshal(r, &text) != nil {
			return nil, wrong
		}
		joined.WriteString(text + "\n")
	}
	m, err := parseMolang(joined.String())
	if err != nil {
		return nil, wrong
	}
	return []*molang{m}, nil
}

func (a *assets) parseEntity(name string, data []byte) error {
	var file struct {
		Entity *struct {
			Description json.RawMessage
		} `json:"minecraft:client_entity"`
	}
	if err := decodeJSON(data, &file); err != nil {
		return err
	}
	if file.Entity == nil {
		return nil
	}
	e, err := a.readEntity(name, file.Entity.Description)
	if err != nil {
		return err
	}
	// Of two in one pack a client takes the one for the newer game.
	if old := a.entities[e.id]; old == nil || old.pack != e.pack || !old.engine.newer(e.engine) {
		a.entities[e.id] = e
	}
	return nil
}

// readEntity reads the description of a client entity or an attachable.
func (a *assets) readEntity(name string, raw json.RawMessage) (*clientEntity, error) {
	var d struct {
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
			ScaleX       json.RawMessage
			ScaleY       json.RawMessage
			ScaleZ       json.RawMessage
			ParentSetup  json.RawMessage `json:"parent_setup"`
		}
		Engine            json.RawMessage   `json:"min_engine_version"`
		Wears             bool              `json:"enable_attachables"`
		Bare              bool              `json:"hide_armor"`
		LitItems          bool              `json:"held_item_ignores_lighting"`
		RenderControllers []json.RawMessage `json:"render_controllers"`
		// Older files list their controllers by name, apart from the animations.
		Controllers []json.RawMessage `json:"animation_controllers"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, err
	}
	if d.Identifier == "" {
		return nil, fmt.Errorf("client entity without identifier")
	}
	e := &clientEntity{id: d.Identifier, materials: lowerKeys(d.Materials), textures: lowerKeys(d.Textures),
		geometry: lowerKeys(d.Geometry), animations: lowerKeys(d.Animations), particles: lowerKeys(d.Particles),
		sounds: lowerKeys(d.Sounds), pack: a.origin[name], engine: parseEngine(d.Engine), wears: d.Wears, bare: d.Bare, litItems: d.LitItems}
	if e.engine.newer(a.engine) && a.engine != (engineVersion{}) {
		return nil, fmt.Errorf("made for the game %v, which is newer than the top pack's %v, so a client leaves it out", e.engine, a.engine)
	}
	var err error
	if e.initialize, err = compileList(d.Scripts.Initialize); err != nil {
		return nil, fmt.Errorf("initialize: %w", err)
	}
	if e.preAnimate, err = compileList(d.Scripts.PreAnimation); err != nil {
		return nil, fmt.Errorf("pre_animation: %w", err)
	}
	if e.animate, err = parseWeighted(d.Scripts.Animate); err != nil {
		return nil, fmt.Errorf("animate: %w", err)
	}
	if e.scale, err = compileField(d.Scripts.Scale); err != nil {
		return nil, fmt.Errorf("scale: %w", err)
	}
	for i, raw := range []json.RawMessage{d.Scripts.ScaleX, d.Scripts.ScaleY, d.Scripts.ScaleZ} {
		if e.stretch[i], err = compileField(raw); err != nil {
			return nil, fmt.Errorf("scale%c: %w", 'x'+i, err)
		}
	}
	if e.parentSetup, err = compileField(d.Scripts.ParentSetup); err != nil {
		return nil, fmt.Errorf("parent_setup: %w", err)
	}
	if e.renderers, err = parseWeighted(d.RenderControllers); err != nil {
		return nil, fmt.Errorf("render_controllers: %w", err)
	}
	if len(e.animate) > 0 {
		// The newer way to say the same.
		d.Controllers = nil
	}
	for _, raw := range d.Controllers {
		var byName map[string]string
		var id string
		if json.Unmarshal(raw, &byName) != nil && json.Unmarshal(raw, &id) == nil {
			byName = map[string]string{id: id}
		}
		for _, alias := range sortedKeys(byName) {
			// These names may be those of animations too, which their states play.
			name := alias
			if _, taken := e.animations[strings.ToLower(alias)]; taken {
				name = "controller " + alias
			}
			e.animations[strings.ToLower(name)] = byName[alias]
			e.animate = append(e.animate, weighted{name: name})
		}
	}
	return e, nil
}

func (a *assets) parseRenderers(data []byte) error {
	var file struct {
		RenderControllers map[string]struct {
			Geometry       json.RawMessage
			Textures       []json.RawMessage
			Materials      []json.RawMessage
			PartVisibility []json.RawMessage `json:"part_visibility"`
			Arrays         map[string]map[string][]json.RawMessage
			Color          map[string]json.RawMessage
			OverlayColor   map[string]json.RawMessage `json:"overlay_color"`
			IsHurtColor    map[string]json.RawMessage `json:"is_hurt_color"`
			OnFireColor    map[string]json.RawMessage `json:"on_fire_color"`
			IgnoreLighting bool                       `json:"ignore_lighting"`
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
		for _, f := range []struct {
			kind   string
			source []json.RawMessage
			list   *[]pattern
		}{{"materials", def.Materials, &r.materials}, {"part_visibility", def.PartVisibility, &r.visibility}} {
			for _, entry := range f.source {
				// A later pattern wins, also within one entry.
				err := eachField(entry, func(glob string, raw json.RawMessage) error {
					m, err := compileField(raw)
					*f.list = append(*f.list, pattern{strings.ToLower(glob), m})
					return err
				})
				if err != nil {
					return fmt.Errorf("%s %s: %w", id, f.kind, err)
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
		for _, c := range []struct {
			kind   string
			source map[string]json.RawMessage
			tint   **[4]*molang
		}{{"color", def.Color, &r.color}, {"overlay_color", def.OverlayColor, &r.overlay},
			{"is_hurt_color", def.IsHurtColor, &r.hurt}, {"on_fire_color", def.OnFireColor, &r.fire}} {
			if *c.tint, err = parseColor(c.source); err != nil {
				return fmt.Errorf("%s %s: %w", id, c.kind, err)
			}
		}
		r.noHurt = def.IsHurtColor != nil && len(def.IsHurtColor) == 0
		r.unlit = def.IgnoreLighting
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
	if im := a.images[key]; im != nil {
		return im, nil
	}
	if err := a.unread[key]; err != nil {
		return nil, err
	}
	im, err := a.readTexture(key)
	if err != nil {
		err = fmt.Errorf("texture %s %w", clip(ref, 256), err)
		if len(a.unread) < 1<<12 {
			a.unread[key] = err
		}
		return nil, err
	}
	if a.pixels += len(im.Pix); a.pixels > maxTextureBytes {
		a.pixels -= len(im.Pix)
		return nil, errTooManyPixels
	}
	a.images[key] = im
	return im, nil
}

// A font's page has 256 pictures, so it may be larger.
const (
	maxTextureSide  = 2048
	maxFontSide     = 4096
	maxTextureBytes = 1 << 30
)

var errTooManyPixels = errors.New("does not fit: all textures in use may take 1 GiB")

func (a *assets) readTexture(key string) (*image.NRGBA, error) {
	file, ok := a.packFile(key, ".png", ".tga")
	if !ok {
		return nil, errors.New("not found")
	}
	data := a.read(file)
	if strings.HasSuffix(file, ".tga") {
		im, err := decodeTGA(data)
		if err != nil {
			return nil, fmt.Errorf("cannot be read: %w", err)
		}
		return im, nil
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("cannot be read: %w", err)
	}
	most := maxTextureSide
	if strings.HasPrefix(key, "font/") {
		most = maxFontSide
	}
	if cfg.Width > most || cfg.Height > most {
		return nil, fmt.Errorf("larger than %d pixels", most)
	}
	if a.pixels+4*cfg.Width*cfg.Height > maxTextureBytes {
		return nil, errTooManyPixels
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("cannot be read: %w", err)
	}
	im, ok := decoded.(*image.NRGBA)
	if !ok {
		im = image.NewNRGBA(decoded.Bounds())
		draw.Draw(im, im.Bounds(), decoded, decoded.Bounds().Min, draw.Src)
	}
	return im, nil
}

// The highest pack that has the file wins whatever its format; within one
// pack the earlier extension does (PNG before TGA, ogg before fsb before wav).
func (a *assets) packFile(key string, exts ...string) (string, bool) {
	best, found := "", false
	for _, ext := range exts {
		name := key + ext
		if a.has(name) && (!found || a.above(name) < a.above(best)) {
			best, found = name, true
		}
	}
	return best, found
}

func globMatch(glob, name string) bool {
	parts := strings.Split(glob, "*")
	name, ok := strings.CutPrefix(name, parts[0])
	if last := len(parts) - 1; ok && last > 0 {
		for _, part := range parts[1:last] {
			if _, name, ok = strings.Cut(name, part); !ok {
				return false
			}
		}
		return strings.HasSuffix(name, parts[last])
	}
	return ok && name == ""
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
	// One bad event is a problem of its own; the others still load, in the same order every run.
events:
	for _, event := range slices.Sorted(maps.Keys(defs)) {
		raw := defs[event]
		var def struct {
			Category    string
			Sounds      []json.RawMessage
			MinDistance *float64 `json:"min_distance"`
			MaxDistance *float64 `json:"max_distance"`
		}
		if err := json.Unmarshal(raw, &def); err != nil {
			a.problem("%s: %s: %v", name, event, err)
			continue
		}
		d := &soundDefinition{category: def.Category, maxDist: defaultMaxDst}
		if def.MinDistance != nil {
			d.minDist = *def.MinDistance
		}
		if def.MaxDistance != nil {
			d.maxDist = *def.MaxDistance
		}
		if def.MaxDistance == nil {
			d.maxDist = max(d.maxDist, 2*d.minDist)
		}
		if d.minDist < 0 || d.maxDist <= d.minDist {
			a.problem("%s: %s: expected 0 <= min_distance < max_distance", name, event)
			continue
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
					a.problem("%s: %s: expected a sound name", name, event)
					continue events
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
			_, sf.present = a.packFile(strings.ToLower(sf.name), soundExts...)
			d.files = append(d.files, sf)
		}
		a.sounds[strings.ToLower(event)] = d
	}
	return nil
}
