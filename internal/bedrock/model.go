package bedrock

import (
	"encoding/json"
	"fmt"
	"image"
	"math"
	"strings"

	"github.com/go-gl/mathgl/mgl64"
)

// Geometry is stored in Blockbench space: the file's X axis is mirrored, so
// positions and pivots negate X and rotations negate X and Y. Face names then
// match the axes directly and box UV follows the usual unfolding.
type geometry struct {
	id         string
	texW, texH float64
	bones      []*bone
	index      map[string]int
}

type bone struct {
	name, parent string
	parentIndex  int
	pivot        mgl64.Vec3
	rotation     mgl64.Vec3
	cubes        []cube
	polys        []poly
	locators     map[string]locator
	// binding names the bone of a holder that this one hangs on.
	binding *molang
}

type locator struct {
	offset, rotation mgl64.Vec3
}

// One poly_mesh face. Triangles repeat their last corner, which the
// rasteriser's fan skips as a zero-area triangle.
type poly struct {
	corners [4]mgl64.Vec3
	uv      [4][2]float64
	normal  mgl64.Vec3
}

type material uint8

const (
	materialOpaque material = iota
	materialCutout
	materialBlend
)

func materialOf(name string) material {
	name = strings.ToLower(name)
	switch {
	case strings.Contains(name, "blend") || seeThrough[name]:
		return materialBlend
	case strings.Contains(name, "alpha") || strings.Contains(name, "cutout"):
		return materialCutout
	case name == "" || maskedAlpha[name] || strings.HasPrefix(name, "entity"):
		return materialOpaque
	}
	// The others are materials of one mob each. Most have clear pixels.
	return materialCutout
}

// maskedAlpha are materials whose alpha says something else: which parts the
// wool's colour tints, or which glow.
var maskedAlpha = map[string]bool{"enderman": true, "phantom": true, "sheep": true, "spider": true}

var seeThrough = map[string]bool{"allay": true, "charged_creeper": true, "ghost": true, "phantom_invisible": true, "player_spectator": true, "slime_outer": true,
	"sulfur_cube_outer": true, "vex": true, "wither_boss_armor": true}

type faceUV struct {
	u, v, w, h float64
}

const (
	faceEast = iota
	faceWest
	faceUp
	faceDown
	faceSouth
	faceNorth
)

var faceNames = [6]string{"east", "west", "up", "down", "south", "north"}

type cube struct {
	from, to        mgl64.Vec3
	pivot, rotation mgl64.Vec3
	faces           [6]*faceUV
	// The material of each face, for blocks, and its texture's quarter turns.
	instances [6]string
	turns     [6]int
}

type rawCube struct {
	Origin   [3]float64
	Size     [3]float64
	Pivot    *[3]float64
	Rotation [3]float64
	Inflate  float64
	Mirror   *bool
	UV       json.RawMessage
}

type rawBone struct {
	Name     string
	Parent   string
	Pivot    [3]float64
	Rotation [3]float64
	Mirror   bool
	Inflate  float64
	Cubes    []rawCube
	PolyMesh *rawPolyMesh `json:"poly_mesh"`
	Locators map[string]json.RawMessage
	Binding  json.RawMessage
}

type rawPolyMesh struct {
	NormalizedUVs bool `json:"normalized_uvs"`
	Positions     [][3]float64
	Normals       [][3]float64
	UVs           [][2]float64 `json:"uvs"`
	Polys         json.RawMessage
}

const (
	maxPolyVertices = 1 << 16
	maxPolys        = 1 << 14
)

func flipPoint(p [3]float64) mgl64.Vec3  { return mgl64.Vec3{-p[0], p[1], p[2]} }
func flipAngles(r [3]float64) mgl64.Vec3 { return mgl64.Vec3{-r[0], -r[1], r[2]} }

func (a *assets) parseGeometry(data []byte) error {
	var modern struct {
		Geometry []struct {
			Description struct {
				Identifier    string
				TextureWidth  float64 `json:"texture_width"`
				TextureHeight float64 `json:"texture_height"`
			}
			Bones []rawBone
		} `json:"minecraft:geometry"`
	}
	if err := decodeJSON(data, &modern); err != nil {
		return err
	}
	if modern.Geometry != nil {
		for _, g := range modern.Geometry {
			geo, err := buildGeometry(g.Description.Identifier, g.Description.TextureWidth, g.Description.TextureHeight, g.Bones)
			if err != nil {
				return err
			}
			a.geometries[geo.id] = geo
		}
		return nil
	}
	var legacy map[string]json.RawMessage
	if err := decodeJSON(data, &legacy); err != nil {
		return err
	}
	for key, raw := range legacy {
		if !strings.HasPrefix(key, "geometry.") {
			continue
		}
		var g struct {
			TextureWidth  float64 `json:"texturewidth"`
			TextureHeight float64 `json:"textureheight"`
			Bones         []rawBone
		}
		if err := json.Unmarshal(raw, &g); err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
		id, _, _ := strings.Cut(key, ":")
		geo, err := buildGeometry(id, g.TextureWidth, g.TextureHeight, g.Bones)
		if err != nil {
			return err
		}
		a.geometries[geo.id] = geo
	}
	return nil
}

func buildGeometry(id string, w, h float64, raw []rawBone) (*geometry, error) {
	if id == "" {
		return nil, fmt.Errorf("geometry without identifier")
	}
	if w <= 0 {
		w = 64
	}
	if h <= 0 {
		h = 64
	}
	if len(raw) > 512 {
		return nil, fmt.Errorf("%s: too many bones", id)
	}
	g := &geometry{id: id, texW: w, texH: h, index: map[string]int{}}
	for _, rb := range raw {
		name := strings.ToLower(rb.Name)
		if name == "" {
			return nil, fmt.Errorf("%s: a bone without a name", id)
		}
		b := &bone{name: name, parent: strings.ToLower(rb.Parent), parentIndex: -1, pivot: flipPoint(rb.Pivot), rotation: flipAngles(rb.Rotation)}
		if len(rb.Binding) > 0 {
			binding, err := bindingOf(rb.Binding)
			if err != nil {
				return nil, fmt.Errorf("%s bone %s binding: %w", id, rb.Name, err)
			}
			b.binding = binding
		}
		for _, rc := range rb.Cubes {
			c, err := buildCube(rc, rb.Mirror, rb.Inflate)
			if err != nil {
				return nil, fmt.Errorf("%s bone %s: %w", id, rb.Name, err)
			}
			b.cubes = append(b.cubes, c)
		}
		if rb.PolyMesh != nil {
			polys, err := buildPolys(*rb.PolyMesh, w, h)
			if err != nil {
				return nil, fmt.Errorf("%s bone %s poly_mesh: %w", id, rb.Name, err)
			}
			b.polys = polys
		}
		if len(rb.Locators) > 0 {
			b.locators = map[string]locator{}
			for name, raw := range rb.Locators {
				l, err := parseLocator(raw)
				if err != nil {
					return nil, fmt.Errorf("%s locator %s: %w", id, name, err)
				}
				b.locators[strings.ToLower(name)] = l
			}
		}
		if b.parent == name {
			b.parent = ""
		}
		// Of two bones with one name the later one counts, as in the game's own zombie villager.
		if at, twice := g.index[name]; twice {
			g.bones[at] = b
			continue
		}
		g.index[name] = len(g.bones)
		g.bones = append(g.bones, b)
	}
	// Order parents before children so posing is a single pass.
	ordered := make([]*bone, 0, len(g.bones))
	placed := map[string]bool{}
	for len(ordered) < len(g.bones) {
		progress := false
		for _, b := range g.bones {
			if placed[b.name] {
				continue
			}
			if _, ok := g.index[b.parent]; b.parent != "" && ok && !placed[b.parent] {
				continue
			}
			placed[b.name] = true
			ordered = append(ordered, b)
			progress = true
		}
		if !progress {
			return nil, fmt.Errorf("%s: bone parents form a cycle", id)
		}
	}
	g.bones = ordered
	for i, b := range g.bones {
		g.index[b.name] = i
	}
	seen := map[string]bool{}
	for _, b := range g.bones {
		for locator := range b.locators {
			if _, clash := g.index[locator]; clash || seen[locator] {
				return nil, fmt.Errorf("%s: locator %s repeats a bone or locator name", id, locator)
			}
			seen[locator] = true
		}
	}
	for _, b := range g.bones {
		if p, ok := g.index[b.parent]; ok {
			b.parentIndex = p
		}
	}
	return g, nil
}

// A binding is an expression for a bone's name, or the name itself.
func bindingOf(raw json.RawMessage) (*molang, error) {
	var name string
	if json.Unmarshal(raw, &name) == nil && !strings.ContainsAny(name, ".('") {
		v := text(strings.ToLower(name))
		return &molang{source: name, run: func(*scope) value { return v }}, nil
	}
	return compileField(raw)
}

// A locator is an offset, or an object with an offset and a rotation that
// orients effects bound to it.
func parseLocator(raw json.RawMessage) (locator, error) {
	var offset [3]float64
	if json.Unmarshal(raw, &offset) == nil {
		return locator{offset: flipPoint(offset)}, nil
	}
	var detail struct {
		Offset   *[3]float64
		Rotation [3]float64
	}
	if err := json.Unmarshal(raw, &detail); err != nil || detail.Offset == nil {
		return locator{}, fmt.Errorf("expected an offset")
	}
	return locator{offset: flipPoint(*detail.Offset), rotation: flipAngles(detail.Rotation)}, nil
}

// Poly mesh positions share Blockbench space with cubes. Mojang documents no
// UV origin for poly meshes; unlike cube UVs, tools that author them for the
// game (mcblend, bridge.'s viewer) put V=0 at the texture's bottom edge.
func buildPolys(raw rawPolyMesh, texW, texH float64) ([]poly, error) {
	if len(raw.Positions) > maxPolyVertices || len(raw.Normals) > maxPolyVertices || len(raw.UVs) > maxPolyVertices {
		return nil, fmt.Errorf("too many vertices")
	}
	var faces [][][3]int
	var list string
	if json.Unmarshal(raw.Polys, &list) == nil {
		size := map[string]int{"tri_list": 3, "quad_list": 4}[list]
		if size == 0 {
			return nil, fmt.Errorf("unknown polys %q", list)
		}
		for i := 0; i+size <= len(raw.Positions); i += size {
			face := make([][3]int, size)
			for k := range face {
				face[k] = [3]int{i + k, i + k, i + k}
			}
			faces = append(faces, face)
		}
	} else if err := json.Unmarshal(raw.Polys, &faces); err != nil {
		return nil, fmt.Errorf("polys: %w", err)
	}
	if len(faces) > maxPolys {
		return nil, fmt.Errorf("too many polys")
	}
	scaleU, scaleV := 1.0, 1.0
	if raw.NormalizedUVs {
		scaleU, scaleV = texW, texH
	}
	out := make([]poly, 0, len(faces))
	for i, face := range faces {
		if len(face) != 3 && len(face) != 4 {
			return nil, fmt.Errorf("poly %d has %d vertices", i, len(face))
		}
		var p poly
		for k := range 4 {
			v := face[min(k, len(face)-1)]
			if v[0] < 0 || v[0] >= len(raw.Positions) || len(raw.Normals) > 0 && (v[1] < 0 || v[1] >= len(raw.Normals)) ||
				len(raw.UVs) > 0 && (v[2] < 0 || v[2] >= len(raw.UVs)) {
				return nil, fmt.Errorf("poly %d indexes past the vertex lists", i)
			}
			p.corners[k] = flipPoint(raw.Positions[v[0]])
			if len(raw.UVs) > 0 {
				uv := raw.UVs[v[2]]
				p.uv[k] = [2]float64{uv[0] * scaleU, texH - uv[1]*scaleV}
			}
			if len(raw.Normals) > 0 {
				p.normal = p.normal.Add(flipPoint(raw.Normals[v[1]]))
			}
		}
		out = append(out, p)
	}
	return out, nil
}

func buildCube(rc rawCube, boneMirror bool, boneInflate float64) (cube, error) {
	inflate := boneInflate
	if rc.Inflate != 0 {
		inflate = rc.Inflate
	}
	mirror := boneMirror
	if rc.Mirror != nil {
		mirror = *rc.Mirror
	}
	for _, s := range rc.Size {
		if s < 0 || s > 4096 {
			return cube{}, fmt.Errorf("cube size %v out of range", rc.Size)
		}
	}
	c := cube{rotation: flipAngles(rc.Rotation)}
	c.from = mgl64.Vec3{-(rc.Origin[0] + rc.Size[0]) - inflate, rc.Origin[1] - inflate, rc.Origin[2] - inflate}
	c.to = mgl64.Vec3{-rc.Origin[0] + inflate, rc.Origin[1] + rc.Size[1] + inflate, rc.Origin[2] + rc.Size[2] + inflate}
	if rc.Pivot != nil {
		c.pivot = flipPoint(*rc.Pivot)
	} else {
		c.pivot = c.from.Add(c.to).Mul(.5)
	}
	if len(rc.UV) == 0 {
		return c, nil
	}
	var box [2]float64
	if json.Unmarshal(rc.UV, &box) == nil {
		w, h, d := math.Floor(rc.Size[0]), math.Floor(rc.Size[1]), math.Floor(rc.Size[2])
		u, v := box[0], box[1]
		c.faces[faceEast] = &faceUV{u, v + d, d, h}
		c.faces[faceNorth] = &faceUV{u + d, v + d, w, h}
		c.faces[faceWest] = &faceUV{u + d + w, v + d, d, h}
		c.faces[faceSouth] = &faceUV{u + 2*d + w, v + d, w, h}
		c.faces[faceUp] = &faceUV{u + d, v, w, d}
		c.faces[faceDown] = &faceUV{u + d + w, v, w, d}
		if mirror {
			c.faces[faceEast], c.faces[faceWest] = c.faces[faceWest], c.faces[faceEast]
			for _, f := range c.faces {
				f.u, f.w = f.u+f.w, -f.w
			}
		}
		return c, nil
	}
	var faces map[string]struct {
		UV       [2]float64
		UVSize   *[2]float64 `json:"uv_size"`
		Instance string      `json:"material_instance"`
		Rotation float64     `json:"uv_rotation"`
	}
	if err := json.Unmarshal(rc.UV, &faces); err != nil {
		return c, fmt.Errorf("uv: %w", err)
	}
	for i, name := range faceNames {
		f, ok := faces[name]
		if !ok {
			continue
		}
		size := [2]float64{1, 1}
		if f.UVSize != nil {
			size = *f.UVSize
		}
		c.faces[i] = &faceUV{f.UV[0], f.UV[1], size[0], size[1]}
		c.instances[i], c.turns[i] = f.Instance, int(math.Round(finite(f.Rotation)/90))&3
	}
	return c, nil
}

// A face's corners, starting at its top-left texel with texture U along the
// first edge and V along the last, as seen from outside the cube.
func faceCorners(face int, lo, hi mgl64.Vec3) [4]mgl64.Vec3 {
	size := hi.Sub(lo)
	var corner, du, dv mgl64.Vec3
	switch face {
	case faceNorth:
		corner, du, dv = mgl64.Vec3{hi[0], hi[1], lo[2]}, mgl64.Vec3{-size[0], 0, 0}, mgl64.Vec3{0, -size[1], 0}
	case faceSouth:
		corner, du, dv = mgl64.Vec3{lo[0], hi[1], hi[2]}, mgl64.Vec3{size[0], 0, 0}, mgl64.Vec3{0, -size[1], 0}
	case faceEast:
		corner, du, dv = mgl64.Vec3{hi[0], hi[1], hi[2]}, mgl64.Vec3{0, 0, -size[2]}, mgl64.Vec3{0, -size[1], 0}
	case faceWest:
		corner, du, dv = mgl64.Vec3{lo[0], hi[1], lo[2]}, mgl64.Vec3{0, 0, size[2]}, mgl64.Vec3{0, -size[1], 0}
	case faceUp:
		corner, du, dv = mgl64.Vec3{hi[0], hi[1], hi[2]}, mgl64.Vec3{-size[0], 0, 0}, mgl64.Vec3{0, 0, -size[2]}
	default:
		corner, du, dv = mgl64.Vec3{hi[0], lo[1], lo[2]}, mgl64.Vec3{-size[0], 0, 0}, mgl64.Vec3{0, 0, size[2]}
	}
	return [4]mgl64.Vec3{corner, corner.Add(du), corner.Add(du).Add(dv), corner.Add(dv)}
}

// Euler angles in degrees, applied X then Y then Z.
func rotation(r mgl64.Vec3) mgl64.Mat4 {
	return mgl64.HomogRotate3DZ(r[2] * math.Pi / 180).
		Mul4(mgl64.HomogRotate3DY(r[1] * math.Pi / 180)).
		Mul4(mgl64.HomogRotate3DX(r[0] * math.Pi / 180))
}

func around(pivot mgl64.Vec3, m mgl64.Mat4) mgl64.Mat4 {
	return mgl64.Translate3D(pivot[0], pivot[1], pivot[2]).Mul4(m).Mul4(mgl64.Translate3D(-pivot[0], -pivot[1], -pivot[2]))
}

// Animated offsets for one bone, already in Blockbench space.
type boneTransform struct {
	rotation, position mgl64.Vec3
	scale              mgl64.Vec3
	hidden             bool
	// free turns against the entity instead of the parent bone.
	free bool
}

func identityPose(g *geometry) []boneTransform {
	pose := make([]boneTransform, len(g.bones))
	for i := range pose {
		pose[i].scale = mgl64.Vec3{1, 1, 1}
	}
	return pose
}

// Entity placement maps Blockbench space (front at -Z, 16 units a block) to
// the world: a half turn so the front faces the actor's yaw.
func entityMatrix(position vec, yaw, scale float64) mgl64.Mat4 {
	s := scale / 16
	return mgl64.Translate3D(float64(position[0]), float64(position[1]), float64(position[2])).
		Mul4(mgl64.HomogRotate3DY(-yaw * math.Pi / 180)).
		Mul4(mgl64.HomogRotate3DY(math.Pi)).
		Mul4(mgl64.Scale3D(s, s, s))
}

func (g *geometry) boneMatrices(pose []boneTransform) []mgl64.Mat4 {
	out := make([]mgl64.Mat4, len(g.bones))
	for i, b := range g.bones {
		parent := mgl64.Ident4()
		if b.parentIndex >= 0 {
			parent = out[b.parentIndex]
		}
		p := pose[i]
		if p.free {
			// Keep where the parent puts the pivot, and drop how it turns.
			at := parent.Mul4x1(b.pivot.Vec4(1)).Vec3()
			parent = mgl64.Translate3D(at[0]-b.pivot[0], at[1]-b.pivot[1], at[2]-b.pivot[2])
		}
		local := rotation(b.rotation.Add(p.rotation)).Mul4(mgl64.Scale3D(p.scale[0], p.scale[1], p.scale[2]))
		out[i] = parent.Mul4(mgl64.Translate3D(p.position[0], p.position[1], p.position[2])).Mul4(around(b.pivot, local))
	}
	return out
}

// A textured quad in world space, ready for the rasteriser.
type quad struct {
	corners [4]vec
	uv      [4][2]float32
	texture int
	shade   float32
	cutout  bool
	normal  vec
	blend   bool
	// color multiplies the texture when set. bright quads ignore the light.
	color  [4]float32
	bright bool
}

type posedModel struct {
	quads     []quad
	textures  []*image.NRGBA
	landmarks map[string]vec
	// The world direction of each locator's front (Blockbench -Z).
	facing map[string]vec
}

func transform(m mgl64.Mat4, p mgl64.Vec3) vec {
	q := m.Mul4x1(p.Vec4(1))
	return vec{float32(q[0]), float32(q[1]), float32(q[2])}
}

// Two fixed directional lights, as entity shading uses, plus ambient.
var lights = [2]mgl64.Vec3{mgl64.Vec3{.2, 1, -.7}.Normalize(), mgl64.Vec3{-.2, 1, .7}.Normalize()}

func shading(normal mgl64.Vec3, ambient float64) float32 {
	light := ambient
	for _, l := range lights {
		light += (1 - ambient) / 2 * max(0, normal.Dot(l)) * 1.25
	}
	return float32(min(1, light))
}

func (g *geometry) pose(world mgl64.Mat4, pose []boneTransform, tex int, im *image.NRGBA, materials []material, ambient float64) posedModel {
	return g.poseBones(world, g.boneMatrices(pose), pose, tex, im, materials, ambient)
}

func (g *geometry) poseBones(world mgl64.Mat4, bones []mgl64.Mat4, pose []boneTransform, tex int, im *image.NRGBA, materials []material, ambient float64) posedModel {
	out := posedModel{landmarks: map[string]vec{}, facing: map[string]vec{}}
	scaleU, scaleV := 1.0, 1.0
	if im != nil {
		scaleU, scaleV = float64(im.Rect.Dx())/g.texW, float64(im.Rect.Dy())/g.texH
	}
	hidden := make([]bool, len(g.bones))
	for i, b := range g.bones {
		hidden[i] = pose[i].hidden || b.parentIndex >= 0 && hidden[b.parentIndex]
		m := world.Mul4(bones[i])
		out.landmarks[b.name] = transform(m, b.pivot)
		for name, l := range b.locators {
			out.landmarks[name] = transform(m, l.offset)
			d := m.Mul4(rotation(l.rotation)).Mul4x1(mgl64.Vec4{0, 0, -1, 0}).Vec3().Normalize()
			out.facing[name] = vec{float32(d[0]), float32(d[1]), float32(d[2])}
		}
		if hidden[i] {
			continue
		}
		base := quad{texture: tex}
		if i < len(materials) {
			base.cutout, base.blend = materials[i] == materialCutout, materials[i] == materialBlend
		}
		for _, p := range b.polys {
			q := base
			for k := range 4 {
				q.corners[k] = transform(m, p.corners[k])
				q.uv[k] = [2]float32{float32(p.uv[k][0] * scaleU), float32(p.uv[k][1] * scaleV)}
			}
			geometric := q.corners[2].Sub(q.corners[0]).Cross(q.corners[1].Sub(q.corners[0]))
			if geometric.Len() == 0 {
				continue
			}
			n := mgl64.Vec3{float64(geometric[0]), float64(geometric[1]), float64(geometric[2])}.Normalize()
			if p.normal.Len() > 0 {
				d := m.Mul4x1(p.normal.Vec4(0)).Vec3()
				if d.Len() > 0 {
					n = d.Normalize()
				}
			}
			q.shade = shading(n, ambient)
			q.normal = vec{float32(n[0]), float32(n[1]), float32(n[2])}
			out.quads = append(out.quads, q)
		}
		for _, c := range b.cubes {
			cm := m.Mul4(around(c.pivot, rotation(c.rotation)))
			for face, f := range c.faces {
				if f == nil {
					continue
				}
				q := base
				for k, p := range faceCorners(face, c.from, c.to) {
					q.corners[k] = transform(cm, p)
				}
				q.uv = [4][2]float32{
					{float32(f.u * scaleU), float32(f.v * scaleV)},
					{float32((f.u + f.w) * scaleU), float32(f.v * scaleV)},
					{float32((f.u + f.w) * scaleU), float32((f.v + f.h) * scaleV)},
					{float32(f.u * scaleU), float32((f.v + f.h) * scaleV)},
				}
				if c.turns[face] != 0 {
					q.uv = turnUV(q.uv, c.turns[face])
				}
				e1, e2 := q.corners[1].Sub(q.corners[0]), q.corners[3].Sub(q.corners[0])
				n := e2.Cross(e1)
				if n.Len() == 0 {
					continue
				}
				q.shade = shading(mgl64.Vec3{float64(n[0]), float64(n[1]), float64(n[2])}.Normalize(), ambient)
				q.normal = n.Normalize()
				out.quads = append(out.quads, q)
			}
		}
	}
	return out
}

type camera struct {
	eye                  vec
	forward, right, up   vec
	focal, width, height float32
}

func newCamera(eye vec, yaw, pitch float32, w, h int, fov float64) camera {
	sy, cy := math.Sincos(float64(yaw) * math.Pi / 180)
	sp, cp := math.Sincos(float64(pitch) * math.Pi / 180)
	forward := vec{float32(-sy * cp), float32(-sp), float32(cy * cp)}
	right := vec{float32(-cy), 0, float32(-sy)}
	return camera{eye: eye, forward: forward, right: right, up: right.Cross(forward),
		focal: float32(float64(h) / 2 / math.Tan(fov*math.Pi/360)), width: float32(w), height: float32(h)}
}

// Camera space: x right, y up, z depth along the view axis.
func (c camera) view(p vec) vec {
	rel := p.Sub(c.eye)
	return vec{rel.Dot(c.right), rel.Dot(c.up), rel.Dot(c.forward)}
}

// Screen position of a camera-space point using the same pixel-centre
// convention as the terrain ray caster.
func (c camera) screen(v vec) (float32, float32) {
	return (c.width-1)/2 + v[0]*c.focal/v[2], (c.height-1)/2 - v[1]*c.focal/v[2]
}

const nearPlane = .05

func (g *geometry) String() string { return fmt.Sprintf("%s (%d bones)", g.id, len(g.bones)) }
