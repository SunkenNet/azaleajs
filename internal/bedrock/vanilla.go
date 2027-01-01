package bedrock

import (
	"archive/zip"
	"errors"
	"fmt"
	"image"
	"io"
	"io/fs"
	"log"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// The game's own resource pack lies under the packs of the server when the user
// names a copy of it. Nothing of it is part of this program. Its files are read
// when something asks for them, as it is large.
type vanillaPack struct {
	path string
	// root is the folder of the pack inside of what the user named.
	root  string
	names map[string]string
	files fs.FS
	// parsed are the definitions of the pack, by the files that the server's
	// packs replace.
	mu     sync.Mutex
	parsed map[string]*assets
}

// A pack has this file at its root, whatever is around it.
const vanillaMark = "blocks.json"

var vanillaPacks struct {
	sync.Mutex
	open map[string]*vanillaPack
}

// openVanilla opens a folder or a zip with a vanilla resource pack, once for
// everyone in this process.
func openVanilla(name string) (*vanillaPack, error) {
	if name == "" {
		return nil, nil
	}
	full, err := filepath.Abs(name)
	if err != nil {
		return nil, err
	}
	vanillaPacks.Lock()
	defer vanillaPacks.Unlock()
	if v := vanillaPacks.open[full]; v != nil {
		return v, nil
	}
	v, err := readVanilla(full)
	if err != nil {
		return nil, fmt.Errorf("the vanilla pack %s: %w", name, err)
	}
	if vanillaPacks.open == nil {
		vanillaPacks.open = map[string]*vanillaPack{}
	}
	vanillaPacks.open[full] = v
	return v, nil
}

const maxVanillaFiles = 1 << 17

func readVanilla(full string) (*vanillaPack, error) {
	info, err := os.Stat(full)
	if err != nil {
		return nil, err
	}
	v := &vanillaPack{path: full, names: map[string]string{}, parsed: map[string]*assets{}}
	var all []string
	if info.IsDir() {
		v.files = os.DirFS(full)
		// The pack is the folder itself, or one right below it.
		roots := []string{"."}
		if below, err := os.ReadDir(full); err == nil {
			for _, e := range below {
				if e.IsDir() {
					roots = append(roots, e.Name())
				}
			}
		}
		at := slices.IndexFunc(roots, func(r string) bool {
			_, err := fs.Stat(v.files, path.Join(r, vanillaMark))
			return err == nil
		})
		if at < 0 {
			return nil, errors.New("no " + vanillaMark + " in it, so it is no resource pack of the game")
		}
		v.root = roots[at]
		err = fs.WalkDir(v.files, v.root, func(name string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && len(all) < maxVanillaFiles {
				all = append(all, name)
			}
			return err
		})
		if err != nil {
			return nil, err
		}
	} else {
		z, err := zip.OpenReader(full)
		if err != nil {
			return nil, err
		}
		v.files = z
		mark := ""
		for _, f := range z.File {
			if path.Base(f.Name) == vanillaMark && (mark == "" || len(f.Name) < len(mark)) {
				mark = f.Name
			}
		}
		if mark == "" {
			z.Close()
			return nil, errors.New("no " + vanillaMark + " in it, so it is no resource pack of the game")
		}
		v.root = path.Dir(mark)
		for _, f := range z.File[:min(len(z.File), maxVanillaFiles)] {
			if v.root == "." || strings.HasPrefix(f.Name, v.root+"/") {
				all = append(all, f.Name)
			}
		}
	}
	for _, name := range all {
		short := name
		if v.root != "." {
			short = strings.TrimPrefix(name, v.root+"/")
		}
		v.names[strings.ToLower(short)] = name
	}
	return v, nil
}

func (v *vanillaPack) has(name string) bool {
	if v == nil {
		return false
	}
	_, ok := v.names[name]
	return ok
}

func (v *vanillaPack) read(name string) []byte {
	if v == nil {
		return nil
	}
	real, ok := v.names[name]
	if !ok {
		return nil
	}
	f, err := v.files.Open(real)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 4*maxPackFile))
	if err != nil {
		return nil
	}
	return b
}

// below lists the files of a folder.
func (v *vanillaPack) below(folder string) []string {
	if v == nil {
		return nil
	}
	var out []string
	for name := range v.names {
		if strings.HasPrefix(name, folder) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// What the client reads of a pack when it starts. Files of these folders that a
// higher pack has too are not read at all.
var definitionFolders = []string{"animation_controllers/", "animations/", "attachables/", "biomes/", "entity/", "fogs/", "models/", "particles/", "render_controllers/"}

func definitionFile(name string) bool {
	return strings.HasSuffix(name, ".json") && slices.ContainsFunc(definitionFolders, func(f string) bool { return strings.HasPrefix(name, f) })
}

// definitions are those of the vanilla pack without the files that the packs
// above replace. Sessions share them, so nothing may change one.
func (v *vanillaPack) definitions(above []layer) *assets {
	var replaced []string
	for _, l := range above {
		for name := range l.files {
			if v.has(name) && definitionFile(name) {
				replaced = append(replaced, name)
			}
		}
	}
	slices.Sort(replaced)
	replaced = slices.Compact(replaced)
	key := strings.Join(replaced, "\n")
	v.mu.Lock()
	defer v.mu.Unlock()
	if a := v.parsed[key]; a != nil {
		return a
	}
	a := emptyAssets()
	a.vanilla = v
	var names []string
	for name := range v.names {
		if _, gone := slices.BinarySearch(replaced, name); definitionFile(name) && !gone || mergedFiles[name] {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	a.parseLanguage(v.read(languageFile))
	a.effects = effects{programs: map[string]*effect{}, broken: map[string]string{}}
	for _, name := range names {
		if data := v.read(name); strings.HasPrefix(name, "particles/") {
			a.effects.load(name, data, a.problem)
		} else {
			a.parse(name, data)
		}
	}
	if err := a.buildBased(); err != nil {
		a.problem("%v", err)
	}
	for _, an := range a.animations {
		an.boneNames()
	}
	log.Printf("the vanilla pack has %d client entities, %d geometries, %d animations, %d particle effects, %d blocks; %d files or parts of it cannot be read here",
		len(a.entities), len(a.geometries), len(a.animations), len(a.effects.programs), len(a.blockTex.blocks), len(a.problems))
	if len(v.parsed) < 8 {
		v.parsed[key] = a
	}
	return a
}

// over is a copy that more packs can be read into.
func (a *assets) over() *assets {
	b := *a
	b.entities, b.geometries, b.animations, b.controllers = maps.Clone(a.entities), maps.Clone(a.geometries), maps.Clone(a.animations), maps.Clone(a.controllers)
	b.oldModels = maps.Clone(a.oldModels)
	b.renderers, b.sounds, b.attachables, b.fogs = maps.Clone(a.renderers), maps.Clone(a.sounds), maps.Clone(a.attachables), maps.Clone(a.fogs)
	b.biomes, b.itemTex, b.soundEvents, b.lang = maps.Clone(a.biomes), maps.Clone(a.itemTex), maps.Clone(a.soundEvents), maps.Clone(a.lang)
	for name, look := range b.biomes {
		own := *look
		b.biomes[name] = &own
	}
	t := newBlockTextures()
	maps.Copy(t.blocks, a.blockTex.blocks)
	maps.Copy(t.sides, a.blockTex.sides)
	maps.Copy(t.terrain, a.blockTex.terrain)
	maps.Copy(t.flipbooks, a.blockTex.flipbooks)
	maps.Copy(t.paths, a.blockTex.paths)
	b.blockTex = t
	for item, list := range b.attachables {
		b.attachables[item] = slices.Clip(list)
	}
	b.files, b.origin, b.rank = map[string][]byte{}, map[string]string{}, map[string]int{}
	b.pixels, b.dyes = 0, nil
	b.images, b.pcm, b.unread = map[string]*image.NRGBA{}, nil, map[string]error{}
	b.fonts, b.signs, b.texts, b.extruded = map[int]*image.NRGBA{}, map[signKey]sign{}, map[textKey]textPicture{}, map[*image.NRGBA][]extrusion{}
	b.uiTextures, b.icons = map[string]*uiTexture{}, nil
	// What cannot be read of the game's own pack is no fault of the server.
	b.packs, b.problems = map[string]bool{}, nil
	return &b
}

// CheckVanilla tells whether a folder or zip has the game's resource pack. An
// empty name is none at all.
func CheckVanilla(name string) error {
	_, err := openVanilla(name)
	return err
}
