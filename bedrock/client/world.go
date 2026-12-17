package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"math"
	"strings"

	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

const eyeHeight = 1.62

type section [4096]uint16
type column [24]*section
type terrain struct {
	columns    map[protocol.ChunkPos]*column
	hashed     bool
	names      []string
	networkIDs []uint32
	palette    map[uint32]uint16
	dirty      map[[3]int32]bool
}

func newTerrain(hashed bool) terrain {
	return terrain{columns: map[protocol.ChunkPos]*column{}, hashed: hashed, names: []string{"air"}, networkIDs: []uint32{0}, palette: map[uint32]uint16{}}
}
func (t *terrain) material(raw uint32) uint16 {
	if id, ok := t.palette[raw]; ok {
		return id
	}
	br := world.DefaultBlockRegistry
	rid, ok := raw, true
	if t.hashed {
		rid, ok = br.HashToRuntimeID(raw)
	}
	name := "unknown"
	if ok {
		if n, _, found := br.RuntimeIDToState(rid); found {
			name = strings.TrimPrefix(n, "minecraft:")
		}
	}
	// Preserve distinct runtime states of the same block for use-item packets.
	var id uint16
	if name != "air" && len(t.names) < 1<<16 {
		id = uint16(len(t.names))
		t.names = append(t.names, name)
		t.networkIDs = append(t.networkIDs, raw)
	}
	t.palette[raw] = id
	return id
}

// Network palettes use little-endian words. Entries never span two words.
// Consume secondary layers too, even though the renderer only draws layer zero.
func (t *terrain) decode(b *bytes.Buffer, y int) (int, *section, error) {
	header := b.Next(2)
	if len(header) != 2 {
		return 0, nil, io.ErrUnexpectedEOF
	}
	switch header[0] {
	case 9:
		v, e := b.ReadByte()
		if e != nil {
			return 0, nil, e
		}
		y = int(int8(v))
	case 8:
	default:
		return 0, nil, fmt.Errorf("unknown subchunk version %d", header[0])
	}
	var blocks *section
	for layer := 0; layer < int(header[1]); layer++ {
		v, err := b.ReadByte()
		if err != nil {
			return 0, nil, err
		}
		bits := int(v >> 1)
		if bits > 16 || v&1 == 0 {
			return 0, nil, fmt.Errorf("unsupported network palette %d", v)
		}
		count := int32(1)
		var words []byte
		per := 0
		if bits > 0 {
			per = 32 / bits
			size := 4 * ((4096 + per - 1) / per)
			words = b.Next(size)
			if len(words) != size {
				return 0, nil, io.ErrUnexpectedEOF
			}
			if err = protocol.Varint32(b, &count); err != nil || count < 1 || count > 4096 {
				return 0, nil, fmt.Errorf("bad palette length %d", count)
			}
		}
		palette := make([]uint16, count)
		for i := range palette {
			var raw int32
			if err = protocol.Varint32(b, &raw); err != nil {
				return 0, nil, err
			}
			palette[i] = t.material(uint32(raw))
		}
		if layer > 0 || count == 1 && palette[0] == 0 {
			continue
		}
		blocks = new(section)
		for i := range blocks {
			n := 0
			if bits != 0 {
				n = int(binary.LittleEndian.Uint32(words[i/per*4:])>>(i%per*bits)) & ((1 << bits) - 1)
			}
			if n >= len(palette) {
				return 0, nil, fmt.Errorf("palette index out of range")
			}
			blocks[i] = palette[n]
		}
	}
	return y, blocks, nil
}
func (s *session) column(p *packet.LevelChunk) error {
	if p.Dimension != s.data.Dimension {
		return nil
	}
	if len(s.columns) == 0 {
		log.Printf("first column %v count=%d limit=%v", p.Position, p.SubChunkCount, p.SubChunkLimit)
	}
	col := new(column)
	s.columns[p.Position] = col
	if s.dirty != nil {
		for i := range col {
			s.dirty[[3]int32{p.Position[0], int32(i), p.Position[1]}] = true
		}
	}
	minY := -4
	if p.Dimension != 0 {
		minY = 0
	}
	b := bytes.NewBuffer(p.RawPayload)
	for i := 0; i < int(p.SubChunkCount); i++ {
		y, blocks, err := s.decode(b, minY+i)
		if err != nil {
			return err
		}
		if y >= -4 && y < 20 {
			col[y+4] = blocks
		}
	}
	if limit, ok := p.SubChunkLimit.Value(); ok {
		req := &packet.SubChunkRequest{Dimension: p.Dimension, Position: protocol.SubChunkPos{p.Position[0], 0, p.Position[1]}}
		for y := minY + int(p.SubChunkCount); y < 20 && (limit < 0 || y <= int(limit)); y++ {
			req.Offsets = append(req.Offsets, protocol.SubChunkOffset{0, int8(y), 0})
		}
		if len(req.Offsets) > 0 {
			return s.c.WritePacket(req)
		}
	}
	return nil
}
func (s *session) sections(p *packet.SubChunk) error {
	if p.Dimension != s.data.Dimension {
		return nil
	}
	for _, e := range p.SubChunkEntries {
		x, y, z := p.Position[0]+int32(e.Offset[0]), p.Position[1]+int32(e.Offset[1]), p.Position[2]+int32(e.Offset[2])
		col := s.columns[protocol.ChunkPos{x, z}]
		if col == nil || y < -4 || y >= 20 {
			continue
		}
		if s.dirty != nil {
			s.dirty[[3]int32{x, y + 4, z}] = true
		}
		if e.Result == protocol.SubChunkResultSuccessAllAir {
			col[y+4] = nil
			continue
		}
		if payload, ok := e.RawPayload.Value(); ok && e.Result == protocol.SubChunkResultSuccess {
			_, blocks, err := s.decode(bytes.NewBuffer(payload), int(y))
			if err != nil {
				return err
			}
			col[y+4] = blocks
		}
	}
	return nil
}
func (t *terrain) update(p protocol.BlockPos, raw uint32) {
	x, y, z := p[0], p[1], p[2]
	col := t.columns[protocol.ChunkPos{x >> 4, z >> 4}]
	if col == nil || y < -64 || y >= 320 {
		return
	}
	i := (y + 64) >> 4
	if t.dirty != nil {
		t.dirty[[3]int32{x >> 4, i, z >> 4}] = true
	}
	if col[i] == nil {
		col[i] = new(section)
	}
	col[i][(x&15)<<8|(z&15)<<4|y&15] = t.material(raw)
}
func (t *terrain) block(x, y, z int) uint16 {
	if y < -64 || y >= 320 {
		return 0
	}
	col := t.columns[protocol.ChunkPos{int32(x >> 4), int32(z >> 4)}]
	if col == nil {
		return 0
	}
	sub := col[(y+64)>>4]
	if sub == nil {
		return 0
	}
	return sub[(x&15)<<8|(z&15)<<4|y&15]
}
func floor(n float32) int { return int(math.Floor(float64(n))) }
func (s *session) loaded() bool {
	// A new BDS player starts at the sentinel height 32768 until the spawn teleport.
	if s.pos[1] > 320+eyeHeight || s.pos[1] < -64 {
		return false
	}
	col := s.columns[protocol.ChunkPos{int32(floor(s.pos[0]) >> 4), int32(floor(s.pos[2]) >> 4)}]
	if col == nil {
		return false
	}
	for _, sub := range col {
		if sub != nil {
			return true
		}
	}
	return false
}
func (s *session) collides(p vec) bool {
	for x := floor(p[0] - .299); x <= floor(p[0]+.299); x++ {
		for z := floor(p[2] - .299); z <= floor(p[2]+.299); z++ {
			for y := floor(p[1] - eyeHeight + .001); y <= floor(p[1]+.179); y++ {
				switch s.names[s.block(x, y, z)] {
				case "air", "water", "flowing_water", "short_grass", "tall_grass", "snow_layer", "fern":
				default:
					return true
				}
			}
		}
	}
	return false
}
func (s *session) step() error {
	s.tick++
	s.expire(s.tick)
	s.animateActors()
	s.audio.tick()
	if s.tracer != nil {
		s.tracer.record(s)
	}
	flags := protocol.NewInputFlags(packet.InputFlagCount)
	if s.teleport {
		flags.Set(packet.InputFlagHandledTeleport)
		s.teleport = false
	}
	speed := float32(.215)
	if s.sprint {
		speed = .28
		flags.Set(packet.InputFlagSprinting)
	}
	if s.sneak {
		speed = .065
		flags.Set(packet.InputFlagSneaking)
	}
	if s.forward > 0 {
		flags.Set(packet.InputFlagUp)
	} else if s.forward < 0 {
		flags.Set(packet.InputFlagDown)
	}
	if s.strafe > 0 {
		flags.Set(packet.InputFlagRight)
	} else if s.strafe < 0 {
		flags.Set(packet.InputFlagLeft)
	}
	move := mgl32.Vec2{-s.strafe, s.forward}
	if move.Len() > 1 {
		move = move.Normalize()
	}
	sn, cs := math.Sincos(float64(s.yaw) * math.Pi / 180)
	s.velocity[0] = speed * (move[0]*float32(cs) - move[1]*float32(sn))
	s.velocity[2] = speed * (move[1]*float32(cs) + move[0]*float32(sn))
	if s.jump || s.tap {
		flags.Set(packet.InputFlagJumping)
		if s.ground {
			s.velocity[1] = .42
			flags.Set(packet.InputFlagStartJumping)
		}
	}
	s.tap = false
	if s.loaded() {
		s.ground = false
		for _, i := range []int{1, 0, 2} {
			delta := s.velocity[i]
			steps := int(math.Abs(float64(delta))/.05) + 1
			for range steps {
				next := s.pos
				next[i] += delta / float32(steps)
				if s.collides(next) {
					if i == 1 {
						s.ground = delta < 0
						flags.Set(packet.InputFlagVerticalCollision)
					} else {
						flags.Set(packet.InputFlagHorizontalCollision)
					}
					s.velocity[i] = 0
					break
				}
				s.pos = next
			}
		}
		s.velocity[1] = max(-3.92, (s.velocity[1]-.08)*.98)
	}
	return s.c.WritePacket(&packet.PlayerAuthInput{Tick: s.tick, Position: s.pos, Delta: s.velocity, Pitch: s.pitch, Yaw: s.yaw, HeadYaw: s.yaw, InputMode: packet.InputModeMouse, InteractionModel: packet.InteractionModelCrosshair, InputData: flags, MoveVector: move, AnalogueMoveVector: move, RawMoveVector: move})
}

func (t *terrain) blockAt(p vec) object {
	x, y, z := floor(p[0]), floor(p[1]), floor(p[2])
	if y < -64 || y >= 320 || t.columns[protocol.ChunkPos{int32(x >> 4), int32(z >> 4)}] == nil {
		return nil
	}
	id := t.block(x, y, z)
	name := t.names[id]
	liquid := name == "water" || name == "flowing_water" || name == "lava" || name == "flowing_lava"
	solid := materialColor(name) != 0 && !liquid
	shape := "empty"
	if solid {
		shape = "block"
	}
	return object{"position": object{"x": x, "y": y, "z": z}, "name": name, "stateId": id, "boundingBox": shape, "fullCube": solid, "liquid": liquid}
}

type hitResult struct {
	block protocol.BlockPos
	point vec
	face  int32
}

var faces = [...]string{"down", "up", "north", "south", "west", "east"}

func (s *session) pick(from, to vec) *hitResult {
	ray := to.Sub(from)
	if ray.Len() == 0 {
		return nil
	}
	colors := make([]uint32, len(s.names))
	for i, n := range s.names {
		colors[i] = materialColor(n)
	}
	t, c, axis := s.cast(from, ray, colors, min(1, 64/ray.Len()), 320)
	if c == 0 {
		return nil
	}
	hit := from.Add(ray.Mul(t))
	inside := hit
	face := [3]int32{4, 0, 2}[axis]
	inside[axis] += .001
	if ray[axis] < 0 {
		inside[axis] -= .002
		face++
	}
	return &hitResult{protocol.BlockPos{int32(floor(inside[0])), int32(floor(inside[1])), int32(floor(inside[2]))}, hit, face}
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

// Use a point on the nearest face of the actor in the player's line of sight.
// The actor may have moved or despawned since the last script snapshot.
func (s *session) interact(id uint64) (bool, error) {
	a := s.actors[id]
	if a == nil || a.Height <= 0 || a.Width <= 0 {
		return false, nil
	}
	d := s.pos.Sub(a.Position)
	half := a.Width / 2
	point := vec{max(-half, min(d[0], half)), max(0, min(d[1], a.Height)), max(-half, min(d[2], half))}
	if d.Sub(point).Len() > 5 || !s.visible(s.pos, a.Position.Add(point)) {
		return false, nil
	}
	use := &protocol.UseItemOnEntityTransactionData{
		TargetEntityRuntimeID: id, ActionType: protocol.UseItemOnEntityActionInteract,
		HotBarSlot: int32(s.held), HeldItem: s.inventory[0][s.held], Position: s.pos, ClickedPosition: point,
	}
	err := s.c.WritePacket(&packet.InventoryTransaction{TransactionData: use})
	return err == nil, err
}

func (s *session) click() error {
	sy, cy := math.Sincos(float64(s.yaw) * math.Pi / 180)
	sp, cp := math.Sincos(float64(s.pitch) * math.Pi / 180)
	direction := vec{float32(-sy * cp), float32(-sp), float32(cy * cp)}
	use := &protocol.UseItemTransactionData{
		ActionType: protocol.UseItemActionClickAir, TriggerType: protocol.TriggerTypePlayerInput,
		Position: s.pos, HotBarSlot: int32(s.held), HeldItem: s.inventory[0][s.held], BlockFace: -1,
	}
	if hit := s.pick(s.pos, s.pos.Add(direction.Mul(5))); hit != nil {
		p := hit.block
		use.BlockPosition = p
		use.BlockFace = hit.face
		use.BlockRuntimeID = s.networkIDs[s.block(int(p[0]), int(p[1]), int(p[2]))]
		use.ClickedPosition = hit.point.Sub(vec{float32(p[0]), float32(p[1]), float32(p[2])})
		use.ActionType = protocol.UseItemActionClickBlock
	}
	return s.c.WritePacket(&packet.InventoryTransaction{TransactionData: use})
}

func (s *session) visible(from, to vec) bool {
	ray := to.Sub(from)
	length := ray.Len()
	if length <= .1 {
		return true
	}
	return length <= 64 && s.pick(from, to.Sub(ray.Mul(.1/length))) == nil
}

// The shared JS API orders indices by Y, Z, X. Bedrock stores them as X, Z, Y.
func (t *terrain) exportColumn(x, z int32) (object, error) {
	col := t.columns[protocol.ChunkPos{x, z}]
	if col == nil {
		return nil, fmt.Errorf("column not loaded")
	}
	sections := []object{}
	for i, sub := range col {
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
				palette = append(palette, "minecraft:"+t.names[id])
			}
			indices[(j&15)<<8|j&240|j>>8] = idx
		}
		if len(palette) == 1 && palette[0] == "minecraft:air" {
			continue
		}
		sections = append(sections, object{"y": i*16 - 64, "palette": palette, "indices": indices})
	}
	return object{"x": x, "z": z, "sections": sections}, nil
}
