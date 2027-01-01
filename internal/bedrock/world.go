package bedrock

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"math"
	"strings"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

const eyeHeight = 1.62

type section [4096]uint16

// A column has the blocks of each section, what fills the same space (the
// water in a fence), the biomes, and the data of chests, signs and the like.
type column struct {
	sub    [worldSections]*section
	extra  [worldSections]*section
	biomes [worldSections]*section
	// A biome section that is one biome all over.
	biome    [worldSections]uint16
	entities map[protocol.BlockPos]map[string]any
}

func (c *column) empty() bool {
	for _, sub := range c.sub {
		if sub != nil {
			return false
		}
	}
	return true
}

type terrain struct {
	columns map[protocol.ChunkPos]*column
	hashed  bool
	// Every distinct state gets a small number. names are short, states full.
	names      []string
	states     []blockState
	networkIDs []uint32
	palette    map[uint32]uint16
	registered *blockPalette
	dirty      map[[3]int32]bool
	// version counts changes, for what is derived from the blocks.
	version uint64
	models  []*blockModel
	light   *lightMap
}

func newTerrain(hashed bool) terrain {
	return terrain{columns: map[protocol.ChunkPos]*column{}, hashed: hashed, names: []string{"air"}, states: []blockState{{name: "minecraft:air"}},
		networkIDs: []uint32{0}, palette: map[uint32]uint16{}}
}

func (t *terrain) material(raw uint32) uint16 {
	if id, ok := t.palette[raw]; ok {
		return id
	}
	state, ok := t.registered.state(raw, t.hashed)
	if !ok {
		state.name = "unknown"
	}
	name := strings.TrimPrefix(state.name, "minecraft:")
	// Preserve distinct runtime states of the same block for use-item packets.
	var id uint16
	if name != "air" && len(t.names) < 1<<16 {
		id = uint16(len(t.names))
		t.names = append(t.names, name)
		for len(t.states) < len(t.names)-1 {
			t.states = append(t.states, blockState{})
		}
		t.states = append(t.states, state)
		for len(t.networkIDs) < len(t.names)-1 {
			t.networkIDs = append(t.networkIDs, 0)
		}
		t.networkIDs = append(t.networkIDs, raw)
	}
	if len(t.palette) < 1<<20 {
		t.palette[raw] = id
	}
	return id
}

// state is what a small number stands for. Replays only know the names.
func (t *terrain) stateOf(id uint16) blockState {
	if int(id) < len(t.states) && t.states[id].name != "" {
		return t.states[id]
	}
	if int(id) < len(t.names) {
		return blockState{name: t.names[id]}
	}
	return blockState{name: "air"}
}

func (t *terrain) networkID(id uint16) uint32 {
	if int(id) < len(t.networkIDs) {
		return t.networkIDs[id]
	}
	return 0
}

// paletted reads one storage of a section: words that index a palette. Entries
// never span two words. A nil section is all of the first palette entry, and
// copied tells that the storage is the one before it again.
func paletted(b *bytes.Buffer, entry func(int32) uint16) (blocks *section, first uint16, copied bool, err error) {
	v, err := b.ReadByte()
	if err != nil {
		return nil, 0, false, err
	}
	bits := int(v >> 1)
	if bits == 0x7f {
		return nil, 0, true, nil
	}
	if bits > 16 || v&1 == 0 {
		return nil, 0, false, fmt.Errorf("unsupported network palette %d", v)
	}
	count := int32(1)
	var words []byte
	per := 0
	if bits > 0 {
		per = 32 / bits
		size := 4 * ((4096 + per - 1) / per)
		words = b.Next(size)
		if len(words) != size {
			return nil, 0, false, io.ErrUnexpectedEOF
		}
		if err = protocol.Varint32(b, &count); err != nil || count < 1 || count > 4096 {
			return nil, 0, false, fmt.Errorf("bad palette length %d", count)
		}
	}
	palette := make([]uint16, count)
	for i := range palette {
		var raw int32
		if err = protocol.Varint32(b, &raw); err != nil {
			return nil, 0, false, err
		}
		palette[i] = entry(raw)
	}
	if count == 1 && bits == 0 {
		return nil, palette[0], false, nil
	}
	blocks = new(section)
	for i := range blocks {
		n := int(binary.LittleEndian.Uint32(words[i/per*4:])>>(i%per*bits)) & ((1 << bits) - 1)
		if n >= len(palette) {
			return nil, 0, false, fmt.Errorf("palette index out of range")
		}
		blocks[i] = palette[n]
	}
	return blocks, palette[0], false, nil
}

func filled(id uint16) *section {
	if id == 0 {
		return nil
	}
	s := new(section)
	for i := range s {
		s[i] = id
	}
	return s
}

func (t *terrain) decode(b *bytes.Buffer, y int) (int, *section, error) {
	y, layers, err := t.decodeLayers(b, y)
	return y, layers[0], err
}

// decodeLayers reads a section's layers. The second holds what the first
// stands in, such as water.
func (t *terrain) decodeLayers(b *bytes.Buffer, y int) (int, [2]*section, error) {
	var out [2]*section
	header := b.Next(1)
	if len(header) != 1 {
		return 0, out, io.ErrUnexpectedEOF
	}
	layers := 1
	switch header[0] {
	case 1:
	case 8, 9:
		n, err := b.ReadByte()
		if err != nil {
			return 0, out, err
		}
		layers = int(n)
		if header[0] == 9 {
			v, err := b.ReadByte()
			if err != nil {
				return 0, out, err
			}
			y = int(int8(v))
		}
	default:
		return 0, out, fmt.Errorf("unknown subchunk version %d", header[0])
	}
	for layer := range layers {
		blocks, first, copied, err := paletted(b, func(raw int32) uint16 { return t.material(uint32(raw)) })
		if err != nil {
			return 0, out, err
		}
		if copied {
			return 0, out, fmt.Errorf("a block layer without blocks")
		}
		if layer >= len(out) {
			continue
		}
		if blocks == nil {
			blocks = filled(first)
		}
		out[layer] = blocks
	}
	return y, out, nil
}

func sectionIndex(y int) int { return y - worldBottom>>4 }

// sectionRange are the sections that a dimension has.
func (s *session) sectionRange() (int, int) {
	d := s.registry.dimension(s.data.Dimension)
	return d.Min >> 4, d.Max >> 4
}

func (t *terrain) touch(x int32, i int, z int32) {
	t.version++
	if t.dirty != nil {
		t.dirty[[3]int32{x, int32(i), z}] = true
	}
}

const maxColumns = 1 << 14

func (s *session) column(p *packet.LevelChunk) error {
	if p.Dimension != s.data.Dimension {
		return nil
	}
	if len(s.columns) == 0 {
		log.Printf("first column %v count=%d limit=%v", p.Position, p.SubChunkCount, p.SubChunkLimit)
	}
	if p.CacheEnabled {
		s.problem("the server sends chunks by their hash, and this client has said that it keeps none")
		return nil
	}
	col := new(column)
	if _, known := s.columns[p.Position]; !known && len(s.columns) >= maxColumns {
		return nil
	}
	s.columns[p.Position] = col
	for i := range col.sub {
		s.touch(p.Position[0], i, p.Position[1])
	}
	low, high := s.sectionRange()
	b := bytes.NewBuffer(p.RawPayload)
	count := min(int(p.SubChunkCount), worldSections)
	for i := 0; i < count; i++ {
		y, layers, err := s.decodeLayers(b, low+i)
		if err != nil {
			s.problem("chunk %v: %v", p.Position, err)
			return nil
		}
		if k := sectionIndex(y); k >= 0 && k < worldSections {
			col.sub[k], col.extra[k] = layers[0], layers[1]
		}
	}
	if err := s.columnTail(col, b, low, high); err != nil {
		s.problem("chunk %v: %v", p.Position, err)
	}
	if limit, ok := p.SubChunkLimit.Value(); ok {
		req := &packet.SubChunkRequest{Dimension: p.Dimension, Position: protocol.SubChunkPos{p.Position[0], 0, p.Position[1]}}
		for y := low + count; y < high && (limit < 0 || y-low <= int(limit)); y++ {
			req.Offsets = append(req.Offsets, protocol.SubChunkOffset{0, int8(y), 0})
		}
		if len(req.Offsets) > 0 {
			return s.send(req)
		}
	}
	return nil
}

// columnTail reads what follows the blocks: the biomes of each section, a count
// of border blocks, and the block entities.
func (s *session) columnTail(col *column, b *bytes.Buffer, low, high int) error {
	if b.Len() == 0 {
		return nil
	}
	var last *section
	var one uint16
	for y := low; y < high; y++ {
		if b.Len() == 0 {
			return nil
		}
		biomes, first, copied, err := paletted(b, func(raw int32) uint16 { return uint16(raw) })
		if err != nil {
			return fmt.Errorf("biomes: %w", err)
		}
		if !copied {
			last, one = biomes, first
		}
		if k := sectionIndex(y); k >= 0 && k < worldSections {
			col.biomes[k], col.biome[k] = last, one
		}
	}
	if b.Len() > 0 {
		borders, _ := b.ReadByte()
		b.Next(int(borders))
	}
	s.readBlockEntities(col, b)
	return nil
}

func (s *session) sections(p *packet.SubChunk) error {
	if p.Dimension != s.data.Dimension {
		return nil
	}
	for _, e := range p.SubChunkEntries {
		x, y, z := p.Position[0]+int32(e.Offset[0]), int(p.Position[1])+int(e.Offset[1]), p.Position[2]+int32(e.Offset[2])
		col := s.columns[protocol.ChunkPos{x, z}]
		k := sectionIndex(y)
		if col == nil || k < 0 || k >= worldSections {
			continue
		}
		s.touch(x, k, z)
		if e.Result == protocol.SubChunkResultSuccessAllAir {
			col.sub[k], col.extra[k] = nil, nil
			continue
		}
		if payload, ok := e.RawPayload.Value(); ok && e.Result == protocol.SubChunkResultSuccess {
			b := bytes.NewBuffer(payload)
			_, layers, err := s.decodeLayers(b, y)
			if err != nil {
				s.problem("section %d,%d,%d: %v", x, y, z, err)
				continue
			}
			col.sub[k], col.extra[k] = layers[0], layers[1]
			s.readBlockEntities(col, b)
		}
	}
	return nil
}

func blockIndex(x, y, z int) int { return (x&15)<<8 | (z&15)<<4 | y&15 }

func (t *terrain) update(p protocol.BlockPos, raw uint32) { t.updateLayer(p, raw, 0) }

func (t *terrain) updateLayer(p protocol.BlockPos, raw uint32, layer int) {
	x, y, z := p[0], int(p[1]), p[2]
	col := t.columns[protocol.ChunkPos{x >> 4, z >> 4}]
	if col == nil || y < worldBottom || y >= worldTop || layer > 1 {
		return
	}
	i := (y - worldBottom) >> 4
	t.touch(x>>4, i, z>>4)
	sub := &col.sub[i]
	if layer == 1 {
		sub = &col.extra[i]
	}
	if *sub == nil {
		*sub = new(section)
	}
	id := t.material(raw)
	if layer == 0 && (*sub)[blockIndex(int(x), y, int(z))] != id {
		t.forgetEntity(col, p, id)
	}
	(*sub)[blockIndex(int(x), y, int(z))] = id
}

func (t *terrain) at(x, y, z, layer int) uint16 {
	if y < worldBottom || y >= worldTop {
		return 0
	}
	col := t.columns[protocol.ChunkPos{int32(x >> 4), int32(z >> 4)}]
	if col == nil {
		return 0
	}
	sub := col.sub[(y-worldBottom)>>4]
	if layer == 1 {
		sub = col.extra[(y-worldBottom)>>4]
	}
	if sub == nil {
		return 0
	}
	return sub[blockIndex(x, y, z)]
}

func (t *terrain) block(x, y, z int) uint16 { return t.at(x, y, z, 0) }

// liquidAt is the liquid in a block, by itself or around another block.
func (t *terrain) liquidAt(x, y, z int) string {
	for layer := range 2 {
		switch name := t.names[t.at(x, y, z, layer)]; name {
		case "water", "flowing_water":
			return "water"
		case "lava", "flowing_lava":
			return "lava"
		}
	}
	return ""
}

func (s *session) biomeAt(x, y, z int) int {
	col := s.columns[protocol.ChunkPos{int32(x >> 4), int32(z >> 4)}]
	if col == nil {
		return -1
	}
	d := s.registry.dimension(s.data.Dimension)
	k := (max(d.Min, min(d.Max-1, y)) - worldBottom) >> 4
	if sub := col.biomes[k]; sub != nil {
		return int(sub[blockIndex(x, y, z)])
	}
	return int(col.biome[k])
}

func floor(n float32) int { return int(math.Floor(float64(n))) }

func (s *session) loaded() bool {
	// A new BDS player starts at the sentinel height 32768 until the spawn teleport.
	if s.pos[1] > worldTop+eyeHeight || s.pos[1] < worldBottom {
		return false
	}
	col := s.columns[protocol.ChunkPos{int32(floor(s.pos[0]) >> 4), int32(floor(s.pos[2]) >> 4)}]
	return col != nil && !col.empty()
}

// clearWorld forgets a dimension that the player left.
func (s *session) clearWorld() {
	if s.dirty != nil {
		for pos, col := range s.columns {
			for i := range col.sub {
				s.dirty[[3]int32{pos[0], int32(i), pos[1]}] = true
			}
		}
	}
	clear(s.columns)
	clear(s.actors)
	s.links = nil
	s.version++
	s.light = nil
	s.effects.clear()
	s.screen.cracks = nil
}

// publish drops the columns that the server no longer keeps up to date.
func (s *session) publish(p *packet.NetworkChunkPublisherUpdate) {
	s.publisher = object{"position": p.Position, "radius": p.Radius}
	reach := int64(min(p.Radius, 1<<20)>>4) + 2
	cx, cz := int64(p.Position[0]>>4), int64(p.Position[2]>>4)
	for pos, col := range s.columns {
		dx, dz := int64(pos[0])-cx, int64(pos[1])-cz
		if max(dx, -dx) <= reach && max(dz, -dz) <= reach {
			continue
		}
		for i := range col.sub {
			if col.sub[i] != nil {
				s.touch(pos[0], i, pos[1])
			}
		}
		delete(s.columns, pos)
	}
}

func (s *session) receiveWorld(pk packet.Packet) (bool, error) {
	switch p := pk.(type) {
	case *packet.LevelChunk:
		return true, s.column(p)
	case *packet.SubChunk:
		return true, s.sections(p)
	case *packet.UpdateSubChunkBlocks:
		for _, b := range p.Blocks {
			s.update(b.BlockPos, b.BlockRuntimeID)
			s.transition(int64(b.SyncedUpdateEntityUniqueID), uint64(b.SyncedUpdateType))
		}
		for _, b := range p.Extra {
			s.updateLayer(b.BlockPos, b.BlockRuntimeID, 1)
		}
	case *packet.UpdateBlock:
		s.updateLayer(p.Position, p.NewBlockRuntimeID, int(min(p.Layer, 2)))
	case *packet.UpdateBlockSynced:
		s.updateLayer(p.Position, p.NewBlockRuntimeID, int(min(p.Layer, 2)))
		s.transition(int64(p.EntityUniqueID), p.TransitionType)
	case *packet.BlockActorData:
		s.setBlockEntity(p.Position, p.NBTData)
	case *packet.BlockEvent:
		s.blockEvent(p)
	case *packet.NetworkChunkPublisherUpdate:
		s.publish(p)
	case *packet.ChunkRadiusUpdated:
		s.data.ChunkRadius = p.ChunkRadius
	case *packet.TickingAreasLoadStatus:
		s.note("TickingAreasLoadStatus", object{"waiting": p.Preload})
	case *packet.SetSpawnPosition:
		s.data.WorldSpawn = p.SpawnPosition
		s.note("SetSpawnPosition", object{"type": p.SpawnType, "position": p.Position, "dimension": p.Dimension, "spawn": p.SpawnPosition})
	case *packet.SetDifficulty:
		s.data.Difficulty = int32(p.Difficulty)
	case *packet.SetDefaultGameType:
		s.data.WorldGameMode = p.GameType
	case *packet.CurrentStructureFeature:
		s.structure = clip(p.CurrentFeature, 256)
	default:
		return false, nil
	}
	return true, nil
}

// transition hides a falling block that has become a block again.
func (s *session) transition(unique int64, kind uint64) {
	if kind != packet.EntityToBlockTransition {
		return
	}
	if a := s.byUnique(unique); a != nil {
		a.landed = true
	}
}

func (s *session) worldState() object {
	d := s.registry.dimension(s.data.Dimension)
	x, y, z := floor(s.pos[0]), floor(s.pos[1]), floor(s.pos[2])
	return object{"name": clip(s.data.WorldName, 1024), "dimension": s.data.Dimension, "dimension_name": d.Name, "min_y": d.Min, "max_y": d.Max,
		"biome": strings.TrimPrefix(biomeName(s.biomeAt(x, y, z), s.registry.biomes), "minecraft:"), "difficulty": s.data.Difficulty,
		"default_game_mode": gameModeName(s.data.WorldGameMode), "spawn": s.data.WorldSpawn, "structure": s.structure, "publisher": s.publisher,
		"columns": len(s.columns), "block_entities": s.countBlockEntities(), "rules": s.registry.rules, "hashed_block_ids": s.hashed}
}
