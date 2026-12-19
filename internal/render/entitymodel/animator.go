package entitymodel

import (
	"fmt"
	"hash/fnv"
	"strings"

	"azaleajs/internal/registry"
	"azaleajs/internal/world"

	"github.com/go-gl/mathgl/mgl32"
)

const MaxTransforms = 16384

type Textures interface {
	Texture(assetPath string) (uint32, bool)
	Solid(key string, width, height uint32, rgba []byte) uint32
}

type Instance struct {
	Handle        world.Entity
	Kind          registry.EntityKind
	Pos           [3]float64
	Yaw, Pitch    float32
	Width, Height float32
}

type Draw struct{ VertexOffset, VertexCount, TransformOffset, Texture uint32 }

type Frame struct {
	Transforms []mgl32.Mat4
	Draws      []Draw
}

type animState struct {
	pos     mgl32.Vec3
	limbPos float32
	limbAmp float32
}

type solidTexture struct {
	key    string
	pixels []byte
}

type Animator struct {
	states map[world.Entity]*animState
	solids map[[3]uint8]solidTexture
}

func NewAnimator() *Animator {
	return &Animator{states: map[world.Entity]*animState{}, solids: map[[3]uint8]solidTexture{}}
}

// The most transforms one entity may need: Rust reserves this much before
// drawing an entity rather than counting the model's parts.
const entityTransformReserve = 32

var pathColor = [3]uint8{255, 214, 0}

var faceShade = [6]float32{0.5, 1.0, 0.8, 0.8, 0.6, 0.6}

type humanoidSkin struct {
	model   string
	texture string
	scale   float32
}

func humanoidModel(kind registry.EntityKind) (humanoidSkin, bool) {
	switch kind {
	case registry.EntityKindPlayer:
		return humanoidSkin{ModelPlayer, "textures/entity/player/wide/steve.png", 0.9375}, true
	case registry.EntityKindZombie:
		return humanoidSkin{ModelZombie, "textures/entity/zombie/zombie.png", 1.0}, true
	case registry.EntityKindHusk:
		return humanoidSkin{ModelZombie, "textures/entity/zombie/husk.png", 1.0625}, true
	case registry.EntityKindDrowned:
		return humanoidSkin{ModelZombie, "textures/entity/zombie/drowned.png", 1.0}, true
	default:
		return humanoidSkin{}, false
	}
}

func (a *Animator) Frame(models map[string]*Model, buffer VertexBuffer, instances []Instance, path [][3]float64, dt float32, textures Textures) Frame {
	var frame Frame

	smoothing := 1 - exp32(-dt*20)
	live := make(map[world.Entity]struct{}, len(instances))
	for _, instance := range instances {
		live[instance.Handle] = struct{}{}
	}
	for handle := range a.states {
		if _, ok := live[handle]; !ok {
			delete(a.states, handle)
		}
	}

	for _, instance := range instances {
		pos, limbPos, limbAmp := a.advance(instance, dt, smoothing)

		if len(frame.Transforms)+entityTransformReserve > MaxTransforms {
			break
		}
		if a.drawHumanoid(&frame, models, buffer, instance, pos, limbPos, limbAmp, textures) {
			continue
		}

		texture := a.shadedTexture(textures, kindColor(instance.Kind))
		frame.Draws = append(frame.Draws, Draw{
			VertexOffset:    buffer.Box.Offset,
			VertexCount:     buffer.Box.Count,
			TransformOffset: uint32(len(frame.Transforms)),
			Texture:         texture,
		})
		frame.Transforms = append(frame.Transforms, mgl32.Translate3D(pos[0], pos[1], pos[2]).
			Mul4(mgl32.HomogRotate3DY(-toRadians(instance.Yaw))).
			Mul4(mgl32.Scale3D(instance.Width, instance.Height, instance.Width)))
	}

	if len(path) > 0 {
		a.drawPath(&frame, buffer.Box, path, textures)
	}
	return frame
}

func (a *Animator) advance(instance Instance, dt, smoothing float32) (mgl32.Vec3, float32, float32) {
	target := mgl32.Vec3{float32(instance.Pos[0]), float32(instance.Pos[1]), float32(instance.Pos[2])}
	state, ok := a.states[instance.Handle]
	if !ok {
		state = &animState{pos: target}
		a.states[instance.Handle] = state
	}
	previous := state.pos
	if distanceSquared(state.pos, target) > 64 {
		state.pos = target
	} else {
		state.pos = lerp3(state.pos, target, smoothing)
	}

	// vanilla-ish limb swing from horizontal speed in blocks per tick
	dx, dz := state.pos[0]-previous[0], state.pos[2]-previous[2]
	moved := sqrt32(dx*dx + dz*dz)
	var speed float32
	if dt > 0 {
		speed = moved / (dt * 20)
	}
	targetAmp := min(speed*4, 1)
	state.limbAmp += (targetAmp - state.limbAmp) * (1 - exp32(-dt*8))
	state.limbPos += state.limbAmp * dt * 20
	return state.pos, state.limbPos, state.limbAmp
}

func (a *Animator) drawHumanoid(frame *Frame, models map[string]*Model, buffer VertexBuffer, instance Instance, pos mgl32.Vec3, limbPos, limbAmp float32, textures Textures) bool {
	skin, ok := humanoidModel(instance.Kind)
	if !ok {
		return false
	}
	model, ok := models[skin.model]
	if !ok {
		return false
	}
	vertices, ok := buffer.Models[skin.model]
	if !ok {
		return false
	}
	parts, ok := newHumanoidParts(model)
	if !ok || len(frame.Transforms)+len(model.DefaultTransforms) > MaxTransforms {
		return false
	}
	texture, ok := textures.Texture(skin.texture)
	if !ok {
		return false
	}

	state := newBipedState()
	state.pitch = instance.Pitch
	state.limbSwing = limbPos
	state.limbAmplitude = limbAmp
	transforms := newModelTransforms(model)
	parts.setAngles(transforms, &state)

	// LivingEntityRenderer: translate, rotate 180 - bodyYaw, flip, scale,
	// then shift the model so its feet are at y = 0
	world := mgl32.Translate3D(pos[0], pos[1], pos[2]).
		Mul4(mgl32.HomogRotate3DY(toRadians(180 - instance.Yaw))).
		Mul4(mgl32.Scale3D(-skin.scale, -skin.scale, skin.scale)).
		Mul4(mgl32.Translate3D(0, -1.501, 0)).
		Mul4(mgl32.Scale3D(1.0/16, 1.0/16, 1.0/16))

	offset := uint32(len(frame.Transforms))
	frame.Transforms = transforms.appendMatrices(frame.Transforms, model, world)
	frame.Draws = append(frame.Draws, Draw{
		VertexOffset:    vertices.Offset,
		VertexCount:     vertices.Count,
		TransformOffset: offset,
		Texture:         texture,
	})
	return true
}

func (a *Animator) drawPath(frame *Frame, box Range, path [][3]float64, textures Textures) {
	texture := a.shadedTexture(textures, pathColor)
	points := make([]mgl32.Vec3, len(path))
	for i, p := range path {
		points[i] = mgl32.Vec3{float32(p[0]), float32(p[1]) + 0.05, float32(p[2])}
	}
	push := func(m mgl32.Mat4) {
		frame.Draws = append(frame.Draws, Draw{
			VertexOffset:    box.Offset,
			VertexCount:     box.Count,
			TransformOffset: uint32(len(frame.Transforms)),
			Texture:         texture,
		})
		frame.Transforms = append(frame.Transforms, m)
	}
	up := mgl32.Vec3{0, 1, 0}
	for i, point := range points {
		if len(frame.Transforms)+2 > MaxTransforms {
			break
		}
		push(mgl32.Translate3D(point[0], point[1]-0.1, point[2]).Mul4(mgl32.Scale3D(0.2, 0.2, 0.2)))
		if i+1 >= len(points) {
			continue
		}
		d := points[i+1].Sub(point)
		length := length3(d)
		if length > 1e-4 {
			rotation := quatFromRotationArc(up, mgl32.Vec3{d[0] / length, d[1] / length, d[2] / length})
			push(scaleRotationTranslation(mgl32.Vec3{0.06, length, 0.06}, rotation, point))
		}
	}
}

// A 6x1 texture with one shade of color per box face; its key and pixels
// are kept so a frame does not rebuild them for every box.
func (a *Animator) shadedTexture(textures Textures, color [3]uint8) uint32 {
	solid, ok := a.solids[color]
	if !ok {
		solid.key = fmt.Sprintf("azaleajs:solid/%02x%02x%02x", color[0], color[1], color[2])
		solid.pixels = make([]byte, 0, 6*4)
		for _, shade := range faceShade {
			for _, c := range color {
				solid.pixels = append(solid.pixels, uint8(float32(c)*shade))
			}
			solid.pixels = append(solid.pixels, 255)
		}
		a.solids[color] = solid
	}
	return textures.Solid(solid.key, 6, 1, solid.pixels)
}

// A stable colour per entity kind, hashed from Rust's Debug name of the kind
// (the PascalCase variant, "ZombieVillager") so both ports agree.
func kindColor(kind registry.EntityKind) [3]uint8 {
	hash := fnv.New32a()
	hash.Write([]byte(kindDebugName(kind)))
	h := hash.Sum32()

	hue := float32(h % 360)
	s, v := float32(0.65), float32(0.9)
	c := v * s
	x := c * (1 - abs32(mod32(hue/60, 2)-1))
	var r, g, b float32
	switch uint32(hue / 60) {
	case 0:
		r, g, b = c, x, 0
	case 1:
		r, g, b = x, c, 0
	case 2:
		r, g, b = 0, c, x
	case 3:
		r, g, b = 0, x, c
	case 4:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	m := v - c
	return [3]uint8{uint8((r + m) * 255), uint8((g + m) * 255), uint8((b + m) * 255)}
}

func kindDebugName(kind registry.EntityKind) string {
	var name strings.Builder
	for word := range strings.SplitSeq(strings.TrimPrefix(kind.Name(), "minecraft:"), "_") {
		if word == "" {
			continue
		}
		name.WriteString(strings.ToUpper(word[:1]))
		name.WriteString(word[1:])
	}
	return name.String()
}

func abs32(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}
