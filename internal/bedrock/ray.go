package bedrock

import (
	"fmt"
	"math"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

type hitResult struct {
	block protocol.BlockPos
	point vec
	face  int32
}

var faces = [...]string{"down", "up", "north", "south", "west", "east"}

// The protocol numbers the sides of a block differently from this renderer.
var faceOfSide = [6]int32{sideWest: 4, sideEast: 5, sideDown: 0, sideUp: 1, sideNorth: 2, sideSouth: 3}

// pick finds the first block between two points that a player can point at.
func (s *session) pick(from, to vec) *hitResult {
	ray := to.Sub(from)
	length := ray.Len()
	if length == 0 || math.IsNaN(float64(length)) || math.IsInf(float64(length), 0) {
		return nil
	}
	var out *hitResult
	walk(from, ray, min(1, 64/length), worldBottom, worldTop, func(x, y, z int, enter, leave float32, side int) bool {
		id := s.block(x, y, z)
		if id == 0 {
			return false
		}
		local := vec{from[0] - float32(x), from[1] - float32(y), from[2] - float32(z)}
		best := float32(math.MaxFloat32)
		for _, b := range s.model(id).selection {
			near, far, hit := hitBox([3]float32{float32(b.Min[0]), float32(b.Min[1]), float32(b.Min[2])},
				[3]float32{float32(b.Max[0]), float32(b.Max[1]), float32(b.Max[2])}, local, ray)
			if near >= far || far <= 0 || near > min(1, 64/length) || near >= best {
				continue
			}
			if near <= 0 {
				if b == unitBox {
					continue
				}
				near = 0
			}
			best = near
			out = &hitResult{protocol.BlockPos{int32(x), int32(y), int32(z)}, from.Add(ray.Mul(near)), faceOfSide[hit]}
		}
		return out != nil
	})
	return out
}

func (s *session) raycast(from, to vec) object {
	hit := s.pick(from, to)
	if hit == nil {
		return nil
	}
	p := hit.block
	block := s.blockAt(vec{float32(p[0]), float32(p[1]), float32(p[2])})
	if block != nil {
		block["face"] = faces[hit.face]
		block["intersect"] = object{"x": hit.point[0], "y": hit.point[1], "z": hit.point[2]}
	}
	return block
}

func (s *session) visible(from, to vec) bool {
	ray := to.Sub(from)
	length := ray.Len()
	if length <= .1 {
		return true
	}
	return length <= 64 && s.pick(from, to.Sub(ray.Mul(.1/length))) == nil
}

func (s *session) blockAt(p vec) object {
	x, y, z := floor(p[0]), floor(p[1]), floor(p[2])
	if y < worldBottom || y >= worldTop || s.columns[protocol.ChunkPos{int32(x >> 4), int32(z >> 4)}] == nil {
		return nil
	}
	id := s.block(x, y, z)
	name := s.names[id]
	m := s.model(id)
	liquid := m.liquid != ""
	shape := "empty"
	if len(m.collision) > 0 {
		shape = "block"
	}
	state := s.stateOf(id)
	out := object{"position": object{"x": x, "y": y, "z": z}, "name": name, "stateId": id, "boundingBox": shape,
		"fullCube": len(m.collision) == 1 && m.collision[0] == unitBox, "liquid": liquid}
	if len(state.props) > 0 {
		out["properties"] = state.props
	}
	if state.custom != nil {
		out["custom"] = true
	}
	if extra := s.at(x, y, z, 1); extra != 0 {
		out["extra"] = s.names[extra]
	}
	if data := s.blockEntity(protocol.BlockPos{int32(x), int32(y), int32(z)}); data != nil {
		out["entity"] = nbtString(data["id"])
	}
	if b := biomeName(s.biomeAt(x, y, z), s.registry.biomes); b != "unknown" {
		out["biome"] = shortName(b)
	}
	return out
}

// The shared JS API orders indices by Y, Z, X. Bedrock stores them as X, Z, Y.
func (t *terrain) exportColumn(x, z int32) (object, error) {
	col := t.columns[protocol.ChunkPos{x, z}]
	if col == nil {
		return nil, fmt.Errorf("column not loaded")
	}
	sections := []object{}
	for i, sub := range col.sub {
		if sub == nil {
			continue
		}
		lookup := map[uint16]uint16{}
		palette := []string{}
		indices := make([]uint16, len(sub))
		for j, id := range sub {
			idx, exists := lookup[id]
			if !exists {
				idx = uint16(len(palette))
				lookup[id] = idx
				palette = append(palette, fullName(t.names[id]))
			}
			indices[(j&15)<<8|j&240|j>>8] = idx
		}
		if len(palette) == 1 && palette[0] == "minecraft:air" {
			continue
		}
		sections = append(sections, object{"y": i*16 + worldBottom, "palette": palette, "indices": indices})
	}
	return object{"x": x, "z": z, "sections": sections}, nil
}
