// Package entitymodel is the CPU side of the entity renderer: entity models
// baked into one vertex buffer, the smoothed position and walk animation of
// every drawn entity, and each frame's per-part matrices and draw list.
package entitymodel

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
)

type Vertex struct {
	Pos         [3]float32
	TransformID uint32
	UV          [2]float32
}

type Transform struct {
	Pivot    mgl32.Vec3 `json:"pivot"`
	Rotation mgl32.Vec3 `json:"rotation"`
	Scale    mgl32.Vec3 `json:"scale"`
}

// The rotation is Z * Y * X, like vanilla ModelPart's Quaternionf.rotationZYX.
func (t Transform) Mat4() mgl32.Mat4 {
	rotation := mat4FromQuat(quatFromEulerZYX(t.Rotation[2], t.Rotation[1], t.Rotation[0]))
	return mgl32.Translate3D(t.Pivot[0], t.Pivot[1], t.Pivot[2]).
		Mul4(rotation).
		Mul4(mgl32.Scale3D(t.Scale[0], t.Scale[1], t.Scale[2]))
}

type Part struct {
	ID       int
	Children map[string]*Part
}

type Model struct {
	Root              *Part
	DefaultTransforms []Transform
	Vertices          []Vertex
}

type layerDefinition struct {
	TextureSize [2]int32 `json:"texture_size"`
	partDefinition
}

type partDefinition struct {
	Cubes     []cubeDefinition          `json:"cubes"`
	Transform Transform                 `json:"transform"`
	Children  map[string]partDefinition `json:"children"`
}

type cubeDefinition struct {
	Origin       [3]float32 `json:"origin"`
	Dimensions   [3]float32 `json:"dimensions"`
	Grow         [3]float32 `json:"grow"`
	Mirror       bool       `json:"mirror"`
	TexCoord     [2]float32 `json:"tex_coord"`
	TexScale     [2]float32 `json:"tex_scale"`
	VisibleFaces [6]bool    `json:"visible_faces"`
}

func Builtin() map[string]*Model {
	models := map[string]*Model{}
	for name, layer := range builtinLayers() {
		models[name] = fromLayer(layer)
	}
	return models
}

func Load(minecraftDir string) (map[string]*Model, error) {
	layers := map[string]layerDefinition{}
	if data, err := os.ReadFile(filepath.Join(minecraftDir, "entity_models.json")); err == nil {
		if err := json.Unmarshal(data, &layers); err != nil {
			return nil, fmt.Errorf("invalid entity_models.json: %w", err)
		}
		if layers == nil {
			layers = map[string]layerDefinition{}
		}
	}
	for name, layer := range builtinLayers() {
		if _, ok := layers[name]; !ok {
			layers[name] = layer
		}
	}
	models := make(map[string]*Model, len(layers))
	for name, layer := range layers {
		models[name] = fromLayer(layer)
	}
	return models, nil
}

func fromLayer(layer layerDefinition) *Model {
	model := &Model{}
	textureSize := [2]float32{float32(layer.TextureSize[0]), float32(layer.TextureSize[1])}
	model.Root = model.addPart(layer.partDefinition, textureSize)
	return model
}

// Children go in name order so part IDs and vertex order are stable (Rust
// walks a HashMap).
func (m *Model) addPart(def partDefinition, textureSize [2]float32) *Part {
	id := len(m.DefaultTransforms)
	m.DefaultTransforms = append(m.DefaultTransforms, def.Transform)
	for _, cube := range def.Cubes {
		m.Vertices = bakeCube(m.Vertices, cube, textureSize, uint32(id))
	}
	part := &Part{ID: id, Children: make(map[string]*Part, len(def.Children))}
	for _, name := range slices.Sorted(maps.Keys(def.Children)) {
		part.Children[name] = m.addPart(def.Children[name], textureSize)
	}
	return part
}

func bakeCube(out []Vertex, cube cubeDefinition, textureSize [2]float32, transformID uint32) []Vertex {
	minX, minY, minZ := cube.Origin[0], cube.Origin[1], cube.Origin[2]
	width, height, depth := cube.Dimensions[0], cube.Dimensions[1], cube.Dimensions[2]
	maxX, maxY, maxZ := minX+width, minY+height, minZ+depth

	minX -= cube.Grow[0]
	minY -= cube.Grow[1]
	minZ -= cube.Grow[2]
	maxX += cube.Grow[0]
	maxY += cube.Grow[1]
	maxZ += cube.Grow[2]

	if cube.Mirror {
		minX, maxX = maxX, minX
	}

	t0 := [3]float32{minX, minY, minZ}
	t1 := [3]float32{maxX, minY, minZ}
	t2 := [3]float32{maxX, maxY, minZ}
	t3 := [3]float32{minX, maxY, minZ}
	l0 := [3]float32{minX, minY, maxZ}
	l1 := [3]float32{maxX, minY, maxZ}
	l2 := [3]float32{maxX, maxY, maxZ}
	l3 := [3]float32{minX, maxY, maxZ}

	texX, texY := cube.TexCoord[0], cube.TexCoord[1]
	u0 := texX
	u1 := texX + depth
	u2 := texX + depth + width
	u22 := texX + depth + width + width
	u3 := texX + depth + width + depth
	u4 := texX + depth + width + depth + width
	v0 := texY
	v1 := texY + depth
	v2 := texY + depth + height

	scaleX := textureSize[0] * cube.TexScale[0]
	scaleY := textureSize[1] * cube.TexScale[1]

	polygon := func(points [4][3]float32, u0, v0, u1, v1 float32) {
		uvs := [4][2]float32{
			{u1 / scaleX, v0 / scaleY},
			{u0 / scaleX, v0 / scaleY},
			{u0 / scaleX, v1 / scaleY},
			{u1 / scaleX, v1 / scaleY},
		}
		if cube.Mirror {
			slices.Reverse(points[:])
			slices.Reverse(uvs[:])
		}
		for _, i := range [6]int{0, 1, 2, 0, 2, 3} {
			out = append(out, Vertex{Pos: points[i], TransformID: transformID, UV: uvs[i]})
		}
	}

	if cube.VisibleFaces[0] {
		polygon([4][3]float32{l1, l0, t0, t1}, u1, v0, u2, v1)
	}
	if cube.VisibleFaces[1] {
		polygon([4][3]float32{t2, t3, l3, l2}, u2, v1, u22, v0)
	}
	if cube.VisibleFaces[4] {
		polygon([4][3]float32{t0, l0, l3, t3}, u0, v1, u1, v2)
	}
	if cube.VisibleFaces[2] {
		polygon([4][3]float32{t1, t0, t3, t2}, u1, v1, u2, v2)
	}
	if cube.VisibleFaces[5] {
		polygon([4][3]float32{l1, t1, t2, l2}, u2, v1, u3, v2)
	}
	if cube.VisibleFaces[3] {
		polygon([4][3]float32{l0, l1, l2, l3}, u3, v1, u4, v2)
	}
	return out
}
