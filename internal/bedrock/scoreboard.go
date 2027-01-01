package bedrock

import (
	"cmp"
	"slices"
	"strings"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Objectives are shown in slots of the screen. Their entries may come before
// the objective does.
type scoreboards struct {
	slots  map[string]*objective
	scores map[string]map[int64]*score
	names  map[int64]int64
	count  int
}

type objective struct {
	name, display, criteria string
	descending              bool
}

type score struct {
	value  int32
	kind   byte
	unique int64
	text   string
	order  uint64
}

const (
	maxObjectives = 256
	maxScores     = 1 << 14
	sidebarLines  = 15
)

func (b *scoreboards) display(p *packet.SetDisplayObjective, title string) {
	if b.slots == nil {
		b.slots = map[string]*objective{}
	}
	slot := strings.ToLower(clip(p.DisplaySlot, 64))
	if p.ObjectiveName == "" {
		delete(b.slots, slot)
		return
	}
	if len(b.slots) < 16 || b.slots[slot] != nil {
		b.slots[slot] = &objective{clip(p.ObjectiveName, 512), title, clip(p.CriteriaName, 256), p.SortOrder == packet.ScoreboardSortOrderDescending}
	}
}

func (b *scoreboards) remove(name string) {
	for slot, o := range b.slots {
		if o.name == name {
			delete(b.slots, slot)
		}
	}
	b.count -= len(b.scores[name])
	delete(b.scores, name)
}

func (b *scoreboards) update(entries []protocol.ScoreboardEntry) {
	if b.scores == nil {
		b.scores = map[string]map[int64]*score{}
	}
	for _, e := range entries {
		name := clip(e.ObjectiveName, 512)
		if e.IdentityType == protocol.ScoreboardIdentityRemove {
			for objective, list := range b.scores {
				if _, ok := list[e.EntryID]; ok && (name == "" || name == objective) {
					delete(list, e.EntryID)
					b.count--
				}
			}
			continue
		}
		list := b.scores[name]
		if list == nil {
			if len(b.scores) >= maxObjectives {
				continue
			}
			list = map[int64]*score{}
			b.scores[name] = list
		}
		row := list[e.EntryID]
		if row == nil {
			if b.count >= maxScores {
				continue
			}
			b.count++
			row = &score{order: uint64(b.count)}
			list[e.EntryID] = row
		}
		row.value, row.kind, row.unique, row.text = e.Score, e.IdentityType, e.EntityUniqueID, clip(e.DisplayName, 1024)
	}
}

func (b *scoreboards) identify(p *packet.SetScoreboardIdentity) {
	if b.names == nil {
		b.names = map[int64]int64{}
	}
	for _, e := range p.Entries {
		unique, ok := e.EntityUniqueID.Value()
		if p.ActionType == packet.ScoreboardIdentityActionClear || !ok {
			delete(b.names, e.EntryID)
		} else if len(b.names) < maxScores {
			b.names[e.EntryID] = unique
		}
	}
}

// playerName finds a player by the number that the server gives it.
func (s *session) playerName(unique int64) string {
	if unique == s.data.EntityUniqueID {
		return s.ownName()
	}
	if a := s.byUnique(unique); a != nil {
		return a.Name
	}
	return ""
}

// scoreName is how an entry is shown: a text, or the name of a player or entity.
func (s *session) scoreName(id int64, r *score) string {
	if r.kind == protocol.ScoreboardIdentityFakePlayer && r.text != "" {
		return s.readText(r.text)
	}
	unique := r.unique
	if u, ok := s.screen.board.names[id]; ok {
		unique = u
	}
	if unique == s.data.EntityUniqueID && unique != 0 {
		if name := s.ownName(); name != "" {
			return name
		}
	}
	for _, p := range s.players {
		if p.unique == unique {
			return p.name
		}
	}
	if a := s.byUnique(unique); a != nil {
		if a.Name != "" {
			return a.Name
		}
		if a.CustomName != "" {
			return a.CustomName
		}
		return a.Kind
	}
	return "entity " + formatID(unique)
}

type scoreLine struct {
	Name  string `json:"name"`
	Score int32  `json:"score"`
	Kind  string `json:"kind"`
}

func (s *session) scoreLines(o *objective, limit int) []scoreLine {
	type row struct {
		id int64
		*score
	}
	var rows []row
	for id, r := range s.screen.board.scores[o.name] {
		rows = append(rows, row{id, r})
	}
	slices.SortFunc(rows, func(a, b row) int {
		order := cmp.Compare(a.value, b.value)
		if o.descending {
			order = -order
		}
		return cmp.Or(order, cmp.Compare(a.order, b.order), cmp.Compare(a.id, b.id))
	})
	out := []scoreLine{}
	for _, r := range rows[:min(len(rows), limit)] {
		out = append(out, scoreLine{s.scoreName(r.id, r.score), r.value, [...]string{"remove", "player", "entity", "text"}[r.kind&3]})
	}
	return out
}

func (s *session) scoreboardState() object {
	out := object{}
	for slot, o := range s.screen.board.slots {
		out[slot] = object{"objective": o.name, "title": o.display, "criteria": o.criteria,
			"order": [...]string{"ascending", "descending"}[boolInt(o.descending)], "lines": s.scoreLines(o, 256)}
	}
	return out
}
