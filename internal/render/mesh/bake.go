package mesh

import (
	"azaleajs/internal/assets"
	"azaleajs/internal/block"
)

type direction uint8

const (
	dirUp direction = iota
	dirDown
	dirSouth
	dirNorth
	dirEast
	dirWest
)

const noCull = -1

var faceOffsets = [6][4][3]int{
	dirUp:    {{0, 1, 0}, {0, 1, 1}, {1, 1, 1}, {1, 1, 0}},
	dirDown:  {{0, 0, 0}, {1, 0, 0}, {1, 0, 1}, {0, 0, 1}},
	dirSouth: {{0, 0, 1}, {1, 0, 1}, {1, 1, 1}, {0, 1, 1}},
	dirNorth: {{0, 0, 0}, {0, 1, 0}, {1, 1, 0}, {1, 0, 0}},
	dirEast:  {{1, 0, 0}, {1, 1, 0}, {1, 1, 1}, {1, 0, 1}},
	dirWest:  {{0, 0, 0}, {0, 0, 1}, {0, 1, 1}, {0, 1, 0}},
}

var dirNormals = [6][3]int{
	dirUp:    {0, 1, 0},
	dirDown:  {0, -1, 0},
	dirSouth: {0, 0, 1},
	dirNorth: {0, 0, -1},
	dirEast:  {1, 0, 0},
	dirWest:  {-1, 0, 0},
}

var cullfaces = map[string]direction{"up": dirUp, "down": dirDown, "north": dirNorth, "south": dirSouth, "east": dirEast, "west": dirWest}

func parseCullface(name *string) int8 {
	if name != nil {
		if dir, ok := cullfaces[*name]; ok {
			return int8(dir)
		}
	}
	return noCull
}

func faceFor(element *assets.Cube, dir direction) *assets.Face {
	f := &element.Faces
	return [...]*assets.Face{dirUp: f.Up, dirDown: f.Down, dirSouth: f.South, dirNorth: f.North, dirEast: f.East, dirWest: f.West}[dir]
}

type uvCorner struct{ uIndex, vIndex int8 }

var faceUVCorners = [6][4]uvCorner{
	dirUp:    {{0, 1}, {0, 3}, {2, 3}, {2, 1}},
	dirDown:  {{0, 3}, {2, 3}, {2, 1}, {0, 1}},
	dirNorth: {{2, 3}, {2, 1}, {0, 1}, {0, 3}},
	dirSouth: {{0, 3}, {2, 3}, {2, 1}, {0, 1}},
	dirEast:  {{2, 3}, {2, 1}, {0, 1}, {0, 3}},
	dirWest:  {{0, 3}, {2, 3}, {2, 1}, {0, 1}},
}

var defaultFaceUVs = [6][4][2]float32{
	dirUp:    {{0, 0}, {0, 1}, {1, 1}, {1, 0}},
	dirDown:  {{0, 1}, {1, 1}, {1, 0}, {0, 0}},
	dirNorth: {{1, 1}, {1, 0}, {0, 0}, {0, 1}},
	dirSouth: {{0, 1}, {1, 1}, {1, 0}, {0, 0}},
	dirEast:  {{1, 1}, {1, 0}, {0, 0}, {0, 1}},
	dirWest:  {{0, 1}, {1, 1}, {1, 0}, {0, 0}},
}

func generateUV(dir direction, uv *[4]float32) [4][2]float32 {
	if uv == nil {
		return defaultFaceUVs[dir]
	}
	var out [4][2]float32
	for i, corner := range faceUVCorners[dir] {
		out[i] = [2]float32{uv[corner.uIndex] / 16, uv[corner.vIndex] / 16}
	}
	return out
}

func remapUVToAtlas(uv [2]float32, sprite PlacedSprite, atlasWidth, atlasHeight uint32) [2]float32 {
	aw, ah := float32(atlasWidth), float32(atlasHeight)
	u0 := (float32(sprite.X) + 0.5) / aw
	v0 := (float32(sprite.Y) + 0.5) / ah
	u1 := (float32(sprite.X) + float32(sprite.Width) - 0.5) / aw
	v1 := (float32(sprite.Y) + float32(sprite.Height) - 0.5) / ah
	tu := min(max(uv[0], 0), 1)
	tv := min(max(uv[1], 0), 1)
	return [2]float32{u0 + float32((u1-u0)*tu), v0 + float32((v1-v0)*tv)}
}

func quadUVs(sprite PlacedSprite, atlasWidth, atlasHeight uint32) [4][2]float32 {
	aw, ah := float32(atlasWidth), float32(atlasHeight)
	u0 := float32(sprite.X) / aw
	v0 := float32(sprite.Y) / ah
	u1 := float32(sprite.X+sprite.Width) / aw
	v1 := float32(sprite.Y+sprite.Height) / ah
	return [4][2]float32{{u0, v1}, {u1, v1}, {u1, v0}, {u0, v0}}
}

type bakedQuad struct {
	dir       direction
	cull      int8
	tintIndex int32
	corners   [4][3]float32
	uvs       [4][2]float32
}

type bakedModel struct {
	ambientOcclusion bool
	quads            []bakedQuad
}

// bakedTable is every block state's models with textures resolved and UVs placed in the atlas, so meshing a face
// does no string or map work. A face whose sprite is not in the atlas is left out, as mesh_block skips it.
type bakedTable struct {
	states     [][]*bakedModel
	waterStill PlacedSprite
	waterFlow  PlacedSprite
	hasWater   bool
}

func (a *BlockAssets) bakedModels() *bakedTable {
	a.bakeOnce.Do(func() { a.baked = a.bake() })
	return a.baked
}

func (a *BlockAssets) bake() *bakedTable {
	table := &bakedTable{states: make([][]*bakedModel, block.StateCount)}
	still, hasStill := a.Atlas.Sprites["block/water_still"]
	flow, hasFlow := a.Atlas.Sprites["block/water_flow"]
	table.waterStill, table.waterFlow, table.hasWater = still, flow, hasStill && hasFlow
	if a.Models == nil {
		return table
	}
	models := map[*assets.BlockModel]*bakedModel{}
	for id := range table.states {
		descs := a.Models.VariantDescs(block.State(id))
		if len(descs) == 0 {
			continue
		}
		baked := make([]*bakedModel, len(descs))
		for i, desc := range descs {
			model, ok := models[desc.Model]
			if !ok {
				model = a.bakeModel(desc.Model)
				models[desc.Model] = model
			}
			baked[i] = model
		}
		table.states[id] = baked
	}
	return table
}

func (a *BlockAssets) bakeModel(model *assets.BlockModel) *bakedModel {
	baked := &bakedModel{ambientOcclusion: model.AmbientOcclusion}
	for e := range model.Elements {
		element := &model.Elements[e]
		for dir := dirUp; dir <= dirWest; dir++ {
			face := faceFor(element, dir)
			if face == nil {
				continue
			}
			name, ok := model.ResolveTexture(face.Texture)
			if !ok {
				name = "empty"
			}
			sprite, ok := a.Atlas.Sprites[name]
			if !ok {
				continue
			}
			quad := bakedQuad{dir: dir, cull: parseCullface(face.Cullface), tintIndex: face.TintIndex}
			uvs := generateUV(dir, face.UV)
			for i, offset := range faceOffsets[dir] {
				for axis := range 3 {
					if offset[axis] == 0 {
						quad.corners[i][axis] = element.From[axis] / 16
					} else {
						quad.corners[i][axis] = element.To[axis] / 16
					}
				}
				quad.uvs[i] = remapUVToAtlas(uvs[i], sprite, a.Atlas.Width, a.Atlas.Height)
			}
			baked.quads = append(baked.quads, quad)
		}
	}
	return baked
}
