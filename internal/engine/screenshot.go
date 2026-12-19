package engine

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"

	"azaleajs/internal/block"
	"azaleajs/internal/client"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
)

var skyColour = [3]float32{0.53, 0.71, 0.96}

type namedColour struct {
	name   string
	colour [3]float32
}

var exactColours = []namedColour{
	{"grass_block", [3]float32{0.36, 0.62, 0.23}},
	{"dirt", [3]float32{0.53, 0.38, 0.26}},
	{"coarse_dirt", [3]float32{0.47, 0.33, 0.23}},
	{"podzol", [3]float32{0.40, 0.28, 0.16}},
	{"sand", [3]float32{0.86, 0.81, 0.62}},
	{"red_sand", [3]float32{0.75, 0.40, 0.15}},
	{"gravel", [3]float32{0.52, 0.50, 0.49}},
	{"stone", [3]float32{0.49, 0.49, 0.49}},
	{"cobblestone", [3]float32{0.45, 0.45, 0.45}},
	{"deepslate", [3]float32{0.30, 0.30, 0.32}},
	{"bedrock", [3]float32{0.20, 0.20, 0.20}},
	{"water", [3]float32{0.20, 0.35, 0.80}},
	{"lava", [3]float32{0.90, 0.40, 0.05}},
	{"snow", [3]float32{0.95, 0.97, 0.98}},
	{"snow_block", [3]float32{0.95, 0.97, 0.98}},
	{"ice", [3]float32{0.60, 0.75, 0.95}},
	{"clay", [3]float32{0.62, 0.64, 0.70}},
	{"mud", [3]float32{0.24, 0.22, 0.24}},
	{"short_grass", [3]float32{0.40, 0.65, 0.25}},
	{"tall_grass", [3]float32{0.40, 0.65, 0.25}},
	{"fern", [3]float32{0.35, 0.60, 0.25}},
	{"glass", [3]float32{0.75, 0.85, 0.90}},
	{"obsidian", [3]float32{0.08, 0.06, 0.12}},
	{"netherrack", [3]float32{0.45, 0.17, 0.17}},
	{"end_stone", [3]float32{0.86, 0.87, 0.62}},
	{"andesite", [3]float32{0.53, 0.53, 0.53}},
	{"diorite", [3]float32{0.75, 0.75, 0.75}},
	{"granite", [3]float32{0.58, 0.41, 0.34}},
	{"tuff", [3]float32{0.42, 0.43, 0.39}},
	{"calcite", [3]float32{0.86, 0.87, 0.85}},
	{"terracotta", [3]float32{0.60, 0.37, 0.27}},
	{"moss_block", [3]float32{0.35, 0.43, 0.18}},
	{"vine", [3]float32{0.25, 0.50, 0.15}},
}

var partialColours = []namedColour{
	{"leaves", [3]float32{0.22, 0.50, 0.15}},
	{"log", [3]float32{0.42, 0.32, 0.20}},
	{"wood", [3]float32{0.42, 0.32, 0.20}},
	{"stem", [3]float32{0.45, 0.25, 0.35}},
	{"planks", [3]float32{0.66, 0.53, 0.33}},
	{"ore", [3]float32{0.55, 0.52, 0.47}},
	{"wool", [3]float32{0.85, 0.85, 0.85}},
	{"concrete", [3]float32{0.6, 0.6, 0.6}},
	{"brick", [3]float32{0.60, 0.33, 0.27}},
	{"flower", [3]float32{0.85, 0.30, 0.40}},
	{"tulip", [3]float32{0.90, 0.40, 0.30}},
	{"glass", [3]float32{0.75, 0.85, 0.90}},
	{"sandstone", [3]float32{0.85, 0.79, 0.58}},
	{"copper", [3]float32{0.75, 0.45, 0.30}},
	{"slab", [3]float32{0.55, 0.55, 0.55}},
	{"stairs", [3]float32{0.55, 0.55, 0.55}},
	{"wall", [3]float32{0.50, 0.50, 0.50}},
	{"fence", [3]float32{0.60, 0.48, 0.30}},
	{"door", [3]float32{0.60, 0.48, 0.30}},
	{"chest", [3]float32{0.65, 0.47, 0.20}},
	{"mushroom", [3]float32{0.75, 0.25, 0.20}},
}

func colourOf(name string) ([3]float32, bool) {
	for _, entry := range exactColours {
		if entry.name == name {
			return entry.colour, true
		}
	}
	for _, entry := range partialColours {
		if strings.Contains(name, entry.name) {
			return entry.colour, true
		}
	}
	return [3]float32{}, false
}

func hashedColour(name string) [3]float32 {
	hash := uint32(2_166_136_261)
	for i := 0; i < len(name); i++ {
		hash = (hash ^ uint32(name[i])) * 16_777_619
	}
	return [3]float32{
		0.35 + float32(float32(hash&0xff)/255*0.4),
		0.35 + float32(float32((hash>>8)&0xff)/255*0.4),
		0.35 + float32(float32((hash>>16)&0xff)/255*0.4),
	}
}

type entityBox struct {
	min, max core.Vec3
	colour   [3]float32
}

func rayBox(origin, direction, lo, hi core.Vec3) (float64, int, bool) {
	near := math.Inf(-1)
	far := math.Inf(1)
	axis := 0
	o := [3]float64{origin.X, origin.Y, origin.Z}
	d := [3]float64{direction.X, direction.Y, direction.Z}
	los := [3]float64{lo.X, lo.Y, lo.Z}
	his := [3]float64{hi.X, hi.Y, hi.Z}
	for index := range 3 {
		if math.Abs(d[index]) < 1e-12 {
			if o[index] < los[index] || o[index] > his[index] {
				return 0, 0, false
			}
			continue
		}
		t1 := (los[index] - o[index]) / d[index]
		t2 := (his[index] - o[index]) / d[index]
		if t1 > t2 {
			t1, t2 = t2, t1
		}
		if t1 > near {
			near = t1
			axis = index
		}
		far = math.Min(far, t2)
		if near > far {
			return 0, 0, false
		}
	}
	if near < 0 {
		return 0, 0, false
	}
	return near, axis, true
}

type Shot struct {
	PNG      []byte
	Textured bool
	Note     *string
	Packs    []string
}

type screenHit struct {
	distance float64
	// -1: a textured block, already shaded by its face.
	axis   int
	colour [3]float32
}

func toByte(v float32) uint8 {
	switch {
	case v != v || v <= 0:
		return 0
	case v >= 255:
		return 255
	}
	return uint8(v)
}

func entityColour(kind string) [3]float32 {
	switch EntityCategory(kind) {
	case "player":
		return [3]float32{0.20, 0.35, 0.85}
	case "hostile":
		return [3]float32{0.80, 0.15, 0.15}
	case "animal":
		return [3]float32{0.95, 0.75, 0.35}
	case "object":
		return [3]float32{0.85, 0.85, 0.30}
	}
	return [3]float32{0.70, 0.40, 0.80}
}

func Screenshot(c *client.Client, width, height uint32, fovDegrees, reach float64) (Shot, error) {
	textures, textureError, textured := SharedBlockTextures()
	me, ok := c.Entity()
	if !ok {
		return Shot{}, errors.New("Client is missing a required component: '(&azalea_entity::Position, &azalea_entity::dimensions::EntityDimensions)'")
	}
	eye := c.EyePosition()
	look := c.Direction()
	yaw := core.ToRadians(float64(look.YRot))
	pitch := core.ToRadians(float64(look.XRot))
	forward := core.Vec3{X: -math.Sin(yaw) * math.Cos(pitch), Y: -math.Sin(pitch), Z: math.Cos(yaw) * math.Cos(pitch)}
	right := core.Vec3{X: -math.Cos(yaw), Y: 0, Z: -math.Sin(yaw)}
	up := core.Vec3{
		X: float64(right.Y*forward.Z) - float64(right.Z*forward.Y),
		Y: float64(right.Z*forward.X) - float64(right.X*forward.Z),
		Z: float64(right.X*forward.Y) - float64(right.Y*forward.X),
	}
	up = core.Vec3{X: -up.X, Y: -up.Y, Z: -up.Z}

	var boxes []entityBox
	myWorld, hasWorld := c.WorldName()
	c.Store().Each(func(e *entity.Entity) bool {
		if e.Handle == me || !hasWorld || e.WorldName != myWorld || e.Position.DistanceTo(eye) > reach {
			return true
		}
		half := float64(e.Dimensions.Width) / 2
		boxes = append(boxes, entityBox{
			min:    core.Vec3{X: e.Position.X - half, Y: e.Position.Y, Z: e.Position.Z - half},
			max:    core.Vec3{X: e.Position.X + half, Y: e.Position.Y + float64(e.Dimensions.Height), Z: e.Position.Z + half},
			colour: entityColour(e.Kind.Name()),
		})
		return true
	})

	w := c.World()
	if w == nil {
		return Shot{}, errors.New("Client is missing a required component: 'azalea_client::local_player::WorldHolder'")
	}
	palette := map[block.State]*[3]float32{}
	colourFor := func(state block.State) *[3]float32 {
		if found, ok := palette[state]; ok {
			return found
		}
		var colour *[3]float32
		if !state.IsAir() {
			name := state.Block().Name()
			switch name {
			case "cave_air", "void_air", "light", "barrier", "structure_void":
			default:
				found, ok := colourOf(name)
				if !ok {
					found = hashedColour(name)
				}
				colour = &found
			}
		}
		palette[state] = colour
		return colour
	}

	aspect := float64(height) / float64(width)
	halfWidth := math.Tan(core.ToRadians(fovDegrees) / 2)
	halfHeight := halfWidth * aspect
	picture := image.NewRGBA(image.Rect(0, 0, int(width), int(height)))
	for py := range height {
		for px := range width {
			sx := ((float64(px)+0.5)/float64(width)*2 - 1) * halfWidth
			sy := (1 - (float64(py)+0.5)/float64(height)*2) * halfHeight
			direction := core.Vec3{
				X: forward.X + float64(right.X*sx) + float64(up.X*sy),
				Y: forward.Y + float64(right.Y*sx) + float64(up.Y*sy),
				Z: forward.Z + float64(right.Z*sx) + float64(up.Z*sy),
			}
			length := math.Sqrt(float64(direction.X*direction.X) + float64(direction.Y*direction.Y) + float64(direction.Z*direction.Z))
			direction = core.Vec3{X: direction.X / length, Y: direction.Y / length, Z: direction.Z / length}

			cell := [3]int32{floorI32(eye.X), floorI32(eye.Y), floorI32(eye.Z)}
			dir := [3]float64{direction.X, direction.Y, direction.Z}
			origin := [3]float64{eye.X, eye.Y, eye.Z}
			var step [3]int32
			next := [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}
			delta := [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}
			for axis := range 3 {
				switch {
				case dir[axis] > 0:
					step[axis] = 1
					next[axis] = ((float64(cell[axis]) + 1) - origin[axis]) / dir[axis]
					delta[axis] = 1 / dir[axis]
				case dir[axis] < 0:
					step[axis] = -1
					next[axis] = (origin[axis] - float64(cell[axis])) / -dir[axis]
					delta[axis] = 1 / -dir[axis]
				}
			}
			var hit *screenHit
			distance := 0.0
			faceAxis := 1
		march:
			for distance <= reach {
				state, loaded := w.GetBlockState(core.BlockPos{X: cell[0], Y: cell[1], Z: cell[2]})
				if loaded {
					if textured {
						if !state.IsAir() {
							if found, ok := textures.Hit(state, cell, origin, dir); ok {
								// Vanilla's face shading: top 1, bottom 0.5, north/south 0.8, east/west 0.6.
								var shade float32
								switch {
								case !found.Shade || (found.NormalAxis == 1 && found.NormalSign > 0):
									shade = 1
								case found.NormalAxis == 1:
									shade = 0.5
								case found.NormalAxis == 2:
									shade = 0.8
								default:
									shade = 0.6
								}
								hit = &screenHit{distance: found.Distance, axis: -1, colour: [3]float32{
									found.Colour[0] * shade, found.Colour[1] * shade, found.Colour[2] * shade,
								}}
								break march
							}
						}
					} else if colour := colourFor(state); colour != nil {
						hit = &screenHit{distance: distance, axis: faceAxis, colour: *colour}
						break march
					}
				}
				axis := 2
				if next[0] < next[1] && next[0] < next[2] {
					axis = 0
				} else if next[1] < next[2] {
					axis = 1
				}
				distance = next[axis]
				next[axis] += delta[axis]
				cell[axis] += step[axis]
				faceAxis = axis
			}
			for _, box := range boxes {
				if t, axis, ok := rayBox(eye, direction, box.min, box.max); ok && (hit == nil || t < hit.distance) {
					hit = &screenHit{distance: t, axis: axis, colour: box.colour}
				}
			}
			var colour [3]float32
			if hit != nil {
				var shade float32
				switch hit.axis {
				case -1:
					shade = 1
				case 1:
					shade = 0.55
					if direction.Y < 0 {
						shade = 1
					}
				case 0:
					shade = 0.8
				default:
					shade = 0.68
				}
				ratio := hit.distance / reach
				fog := float32(math.Min(ratio*ratio, 1))
				for i := range 3 {
					colour[i] = float32(hit.colour[i]*shade*(1-fog)) + float32(skyColour[i]*fog)
				}
			} else {
				horizon := min(float32(math.Max(direction.Y, 0)), 1)
				colour = [3]float32{
					skyColour[0] * (1 - float32(0.3*horizon)),
					skyColour[1] * (1 - float32(0.2*horizon)),
					skyColour[2],
				}
			}
			picture.SetRGBA(int(px), int(py), color.RGBA{R: toByte(colour[0] * 255), G: toByte(colour[1] * 255), B: toByte(colour[2] * 255), A: 0xff})
		}
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		return Shot{}, err
	}
	if textured {
		return Shot{PNG: encoded.Bytes(), Textured: true, Packs: append([]string(nil), textures.Packs...)}, nil
	}
	note := fmt.Sprintf("flat colours: no block textures (%s)", textureError)
	return Shot{PNG: encoded.Bytes(), Textured: false, Note: &note, Packs: []string{}}, nil
}
