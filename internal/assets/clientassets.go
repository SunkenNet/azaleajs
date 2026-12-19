package assets

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"azaleajs/internal/block"
)

type VariantDesc struct {
	Model     *BlockModel
	XRotation int32
	YRotation int32
	UVLock    bool
}

// Assets is the part of the Rust crate's Assets the CPU screenshot reads: every block state's models and the block
// textures. The atlas stitching, colormaps and entity models only the GPU renderer used are not loaded.
type Assets struct {
	Path               string
	blockStateToModels [][]VariantDesc
	BlockTextures      map[string]TextureEntry
}

func (a *Assets) VariantDescs(state block.State) []VariantDesc {
	if int(state) >= len(a.blockStateToModels) {
		return nil
	}
	return a.blockStateToModels[state]
}

func (a *Assets) GetPath(id string) string {
	return joinPath(a.Path, id)
}

// parseJSONFiles parses every .json file in dir, keyed by prefix and the file's stem.
func parseJSONFiles[T any](dir, prefix string, parse func([]byte) (T, error)) (map[string]T, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", dir, IOError(err))
	}
	parsed := make(map[string]T, len(entries))
	for _, entry := range entries {
		path := joinPath(dir, entry.Name())
		if !isFile(path) || filepath.Ext(path) != ".json" {
			continue
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return nil, IOError(err)
		}
		value, err := parse(text)
		if err != nil {
			return nil, fmt.Errorf("parsing %s: %w", path, err)
		}
		parsed[prefix+strings.TrimSuffix(entry.Name(), filepath.Ext(path))] = value
	}
	return parsed, nil
}

func LoadAssets(path string) (*Assets, error) {
	rawModels, err := parseJSONFiles(joinPath(path, "models/block"), "block/", ParseRawBlockModel)
	if err != nil {
		return nil, err
	}
	models := make(map[string]*BlockModel, len(rawModels))
	for name, raw := range rawModels {
		resolved := ResolveBlockModel(raw, rawModels)
		models[name] = &resolved
	}

	definitions, err := parseJSONFiles(joinPath(path, "blockstates"), "", ParseBlockRenderState)
	if err != nil {
		return nil, err
	}

	describe := func(desc RawVariantDesc) (VariantDesc, error) {
		name := strings.TrimPrefix(desc.Model, "minecraft:")
		model, ok := models[name]
		if !ok {
			return VariantDesc{}, fmt.Errorf("no block model %s", name)
		}
		return VariantDesc{Model: model, XRotation: desc.XRotation, YRotation: desc.YRotation, UVLock: desc.UVLock}, nil
	}
	stateModels := make([][]VariantDesc, block.StateCount)
	for id := range stateModels {
		state := block.State(id)
		definition, ok := definitions[state.Block().Name()]
		if !ok {
			continue
		}
		var descs []RawVariantDesc
		if definition.IsMultipart {
			for _, c := range definition.Multipart {
				if (c.When == nil || c.When.Matches(state)) && len(c.Apply) > 0 {
					descs = append(descs, c.Apply[0])
				}
			}
		} else if variant, ok := chooseVariant(definition.Variants, state); ok && len(variant) > 0 {
			descs = variant[:1]
		}
		for _, desc := range descs {
			described, err := describe(desc)
			if err != nil {
				return nil, err
			}
			stateModels[id] = append(stateModels[id], described)
		}
	}

	atlasPath := joinPath(path, "atlases/blocks.json")
	atlasText, err := os.ReadFile(atlasPath)
	if err != nil {
		return nil, fmt.Errorf("missing %s: %w", atlasPath, IOError(err))
	}
	atlas, err := ParseSpriteAtlas(atlasText)
	if err != nil {
		return nil, fmt.Errorf("invalid atlases/blocks.json: %w", err)
	}
	textures, err := BuildAtlas(joinPath(path, "textures"), atlas)
	if err != nil {
		return nil, fmt.Errorf("building atlas entries: %w", err)
	}
	return &Assets{Path: path, blockStateToModels: stateModels, BlockTextures: textures}, nil
}

func chooseVariant(variants []NamedVariant, state block.State) (RawVariant, bool) {
	if len(variants) == 0 {
		return nil, false
	}
	for _, named := range variants {
		if named.States == "" || variantMatches(named.States, state) {
			return named.Variant, true
		}
	}
	return variants[0].Variant, true
}

func variantMatches(states string, state block.State) bool {
	for _, pair := range strings.Split(states, ",") {
		name, value, ok := strings.Cut(pair, "=")
		if !ok {
			return false
		}
		actual, found := StateProperty(state, name)
		if !found || actual != value {
			return false
		}
	}
	return true
}
