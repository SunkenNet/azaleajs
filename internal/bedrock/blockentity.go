package bedrock

import (
	"bytes"
	"cmp"
	"slices"
	"strings"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// The data of blocks that have more than a state: signs, chests, heads.

const maxColumnEntities = 1 << 13

func (s *session) readBlockEntities(col *column, b *bytes.Buffer) {
	for b.Len() > 0 {
		m, err := decodeNBT(b)
		if err != nil {
			s.problem("block entities: %v", err)
			return
		}
		pos := protocol.BlockPos{int32(nbtInt(m["x"], 0)), int32(nbtInt(m["y"], 0)), int32(nbtInt(m["z"], 0))}
		col.setEntity(pos, m)
	}
}

func (c *column) setEntity(pos protocol.BlockPos, data map[string]any) {
	if c.entities == nil {
		c.entities = map[protocol.BlockPos]map[string]any{}
	}
	if _, known := c.entities[pos]; known || len(c.entities) < maxColumnEntities {
		c.entities[pos] = data
	}
}

func (s *session) setBlockEntity(pos protocol.BlockPos, data map[string]any) {
	col := s.columns[protocol.ChunkPos{pos[0] >> 4, pos[2] >> 4}]
	if col == nil {
		return
	}
	col.setEntity(pos, data)
	s.version++
}

// forgetEntity drops the data of a block that another block replaces. A new
// state of the same block keeps it.
func (t *terrain) forgetEntity(col *column, pos protocol.BlockPos, next uint16) {
	if _, ok := col.entities[pos]; ok && t.names[t.block(int(pos[0]), int(pos[1]), int(pos[2]))] != t.names[next] {
		delete(col.entities, pos)
	}
}

func (s *session) blockEntity(pos protocol.BlockPos) map[string]any {
	col := s.columns[protocol.ChunkPos{pos[0] >> 4, pos[2] >> 4}]
	if col == nil {
		return nil
	}
	return col.entities[pos]
}

func (s *session) countBlockEntities() int {
	n := 0
	for _, col := range s.columns {
		n += len(col.entities)
	}
	return n
}

type blockEntityRow struct {
	pos  protocol.BlockPos
	data map[string]any
}

// nearBlockEntities lists block entities of a kind (any without one), nearest first.
func (s *session) nearBlockEntities(kind string, reach float32, limit int) []blockEntityRow {
	var rows []blockEntityRow
	eye, _, _ := s.eye()
	for _, col := range s.columns {
		for pos, data := range col.entities {
			if kind != "" && !strings.EqualFold(nbtString(data["id"]), kind) {
				continue
			}
			if blockCenter(pos).Sub(eye).Len() <= reach {
				rows = append(rows, blockEntityRow{pos, data})
			}
		}
	}
	slices.SortFunc(rows, func(a, b blockEntityRow) int {
		return cmp.Or(cmp.Compare(blockCenter(a.pos).Sub(eye).Len(), blockCenter(b.pos).Sub(eye).Len()),
			cmp.Compare(a.pos[1], b.pos[1]), cmp.Compare(a.pos[0], b.pos[0]), cmp.Compare(a.pos[2], b.pos[2]))
	})
	return rows[:min(len(rows), limit)]
}

func blockCenter(p protocol.BlockPos) vec {
	return vec{float32(p[0]) + .5, float32(p[1]) + .5, float32(p[2]) + .5}
}

func (s *session) blockEntityView(pos protocol.BlockPos, data map[string]any) object {
	out := object{"position": pos, "id": nbtString(data["id"]), "data": plainNBT(data)}
	if front, back, ok := signTexts(data); ok {
		out["sign"] = object{"front": front.Text, "back": back.Text, "waxed": nbtBool(data["IsWaxed"], false)}
	}
	if open, ok := s.openBlocks[pos]; ok {
		out["open"] = open
	}
	return out
}

type signText struct {
	Text  string
	Color uint32
	Glow  bool
}

// Signs hold a text for each side. Worlds from before that have only one.
func signTexts(data map[string]any) (front, back signText, ok bool) {
	read := func(m map[string]any) signText {
		return signText{clip(nbtString(m["Text"]), 1024), uint32(nbtInt(m["SignTextColor"], -0x1000000)), nbtBool(m["IgnoreLighting"], false)}
	}
	if f := nbtMap(data["FrontText"]); f != nil {
		return read(f), read(nbtMap(data["BackText"])), true
	}
	if _, has := data["Text"]; has && strings.Contains(strings.ToLower(nbtString(data["id"])), "sign") {
		return read(data), signText{}, true
	}
	return signText{}, signText{}, false
}

const maxOpenBlocks = 1 << 12

// Chests and their like open and close with an event of the block.
func (s *session) blockEvent(p *packet.BlockEvent) {
	if p.EventType != packet.BlockEventChangeChestState {
		s.note("BlockEvent", object{"position": p.Position, "type": p.EventType, "data": p.EventData})
		return
	}
	if p.EventData == 0 {
		delete(s.openBlocks, p.Position)
		return
	}
	if s.openBlocks == nil {
		s.openBlocks = map[protocol.BlockPos]int32{}
	}
	if len(s.openBlocks) < maxOpenBlocks {
		s.openBlocks[p.Position] = p.EventData
	}
}
