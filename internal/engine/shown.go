package engine

import (
	"maps"
	"strconv"
	"sync"

	"azaleajs/internal/client"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

// shownWorlds is what each script runtime was last told of the entities in its bots' worlds, so that it can be told
// only what changed since: the whole list as JSON, for every runtime every tick, was a large share of a crowded run.
type shownWorlds struct {
	mu sync.Mutex
	// version numbers the answers, across all worlds so that no two answers share a number.
	version uint64
	worlds  map[shownKey]*shownWorld
}

// forgottenAfter is how many answers a world goes unasked for before its memory may be dropped.
const forgottenAfter = 10_000

type shownKey struct {
	viewer uint64
	world  world.WorldName
}

type shownWorld struct {
	// asked is the version of the latest question, under the lock of shownWorlds; mu guards the rest.
	asked uint64

	mu       sync.Mutex
	version  uint64
	entities map[int32]*shownEntity
	// tabs is the tab list that the players' names were last taken from.
	tabs uint64
}

// shownEntity is an entity as last told, and the last version it was there in.
type shownEntity struct {
	version uint64
	// changes is the entity's own count then: most of a crowd stands still, and is passed over by it.
	changes uint64
	look    entityLook
	motion  entityMotion
}

// entityLook stands for all of an entity's JSON but its motion and distance: while it stays the same, so do they.
type entityLook struct {
	handle                world.Entity
	metadata              uint32
	name                  string
	named                 bool
	height, width, health float32
	dead                  bool
}

type entityMotion struct {
	position, velocity core.Vec3
	yaw, pitch         float32
	onGround           bool
}

// worldEntities answers the op: the entities of the bot's world (distance from the bot included), with the world's
// name and the tick. A runtime that names itself as `viewer` is told a version too. When it asks again with that as
// `since`, `entities` has only those that are new or look different, `moved` those that only moved (appendMoved) and
// `gone` the ids of those that left. The ids in `again` are told whether they changed or not.
func (s *shownWorlds) worldEntities(c *client.Client, tick uint64, args jsonv.Value) jsonv.Value {
	v, ok := viewOf(c)
	if !ok {
		return jsonv.Obj("tick", jsonv.Uint(tick), "world", nil, "entities", []jsonv.Value{})
	}
	answer := jsonv.Obj("tick", jsonv.Uint(tick), "world", v.name.String())
	viewer, ok := jsonv.AsU64(jsonv.Get(args, "viewer"))
	if !ok {
		told, _, _ := newShownWorld().update(v, 1)
		answer.Set("entities", jsonv.Raw(told))
		return answer
	}
	known, version := s.next(shownKey{viewer, v.name})
	known.mu.Lock()
	defer known.mu.Unlock()
	since, ok := jsonv.AsU64(jsonv.Get(args, "since"))
	whole := !ok || since != known.version
	if whole {
		clear(known.entities)
	} else {
		again, _ := jsonv.AsArray(jsonv.Get(args, "again"))
		for _, value := range again {
			if id, ok := asI64(value); ok {
				// Also when it was never told: the runtime may know it from elsewhere, and then hears that it left.
				known.entities[int32(id)] = &shownEntity{}
			}
		}
	}
	known.version = version
	told, moved, gone := known.update(v, version)
	answer.Set("version", jsonv.Uint(version))
	answer.Set("entities", jsonv.Raw(told))
	if !whole {
		answer.Set("moved", jsonv.Raw(moved))
		answer.Set("gone", jsonv.Raw(gone))
	}
	return answer
}

func newShownWorld() *shownWorld { return &shownWorld{entities: map[int32]*shownEntity{}} }

// next is the memory of a world and the version of the answer to come.
func (s *shownWorlds) next(key shownKey) (*shownWorld, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.version++
	known := s.worlds[key]
	if known == nil {
		maps.DeleteFunc(s.worlds, func(_ shownKey, old *shownWorld) bool { return s.version-old.asked > forgottenAfter })
		if s.worlds == nil {
			s.worlds = map[shownKey]*shownWorld{}
		}
		known = newShownWorld()
		s.worlds[key] = known
	}
	known.asked = s.version
	return known, s.version
}

// update takes in the world as it is now and returns what is news, each a JSON array.
func (w *shownWorld) update(v botView, version uint64) (told, moved, gone []byte) {
	told, moved, gone = []byte{'['}, []byte{'['}, []byte{'['}
	if len(w.entities) == 0 {
		told = append(make([]byte, 0, 640*v.store.Len()+2), '[')
	}
	there := 0
	// The tab list goes round the store: a client locks itself before the store.
	v.client.ViewTabList(func(players map[core.UUID]client.PlayerInfo, tabs uint64) {
		sameNames := tabs == w.tabs
		w.tabs = tabs
		v.store.Each(func(e *entity.Entity) bool {
			if e.WorldName != v.name {
				return true
			}
			id := int32(e.MinecraftID)
			known := w.entities[id]
			if known == nil {
				known = &shownEntity{}
				w.entities[id] = known
			}
			if known.version == version {
				// Servers of one world may use an id twice, as simulated bots do.
				return true
			}
			known.version = version
			there++
			if known.changes == e.Changes && known.look.handle == e.Handle && (sameNames || e.Kind != registry.EntityKindPlayer) {
				return true
			}
			known.changes = e.Changes
			look, motion := lookOf(e, players), motionOf(e)
			if look != known.look {
				s := snapshotEntity(e)
				if look.named {
					name := look.name
					s.username = &name
				}
				told = s.appendJSON(appendComma(told), s.position.DistanceTo(v.position))
			} else if motion != known.motion {
				moved = appendMoved(appendComma(moved), id, motion)
			}
			known.look, known.motion = look, motion
			return true
		})
	})
	if there < len(w.entities) {
		for id, known := range w.entities {
			if known.version != version {
				delete(w.entities, id)
				gone = strconv.AppendInt(appendComma(gone), int64(id), 10)
			}
		}
	}
	return append(told, ']'), append(moved, ']'), append(gone, ']')
}

func lookOf(e *entity.Entity, players map[core.UUID]client.PlayerInfo) entityLook {
	look := entityLook{handle: e.Handle, metadata: e.MetadataChanges, height: e.Dimensions.Height, width: e.Dimensions.Width, dead: e.Dead}
	look.health, _ = e.Health()
	if e.Kind == registry.EntityKindPlayer {
		info, ok := players[e.UUID]
		look.name, look.named = info.Profile.Name, ok
	}
	return look
}

func motionOf(e *entity.Entity) entityMotion {
	return entityMotion{position: e.Position, velocity: e.Physics.Velocity, yaw: e.Look.YRot, pitch: e.Look.XRot, onGround: e.Physics.OnGround}
}

// appendMoved appends the ten numbers that Entity.updateMotion in client.js reads: the id, position, velocity, yRot,
// xRot, and 1 on the ground or 0.
func appendMoved(out []byte, id int32, m entityMotion) []byte {
	out = strconv.AppendInt(out, int64(id), 10)
	for _, number := range [...]float64{m.position.X, m.position.Y, m.position.Z, m.velocity.X, m.velocity.Y, m.velocity.Z,
		float64(m.yaw), float64(m.pitch)} {
		out = jsonv.AppendFloat(append(out, ','), number)
	}
	if m.onGround {
		return append(out, ",1"...)
	}
	return append(out, ",0"...)
}

// appendComma goes before each item of a JSON array.
func appendComma(out []byte) []byte {
	if out[len(out)-1] == '[' {
		return out
	}
	return append(out, ',')
}
