package entity

import (
	"maps"
	"slices"
	"sync"
	"sync/atomic"

	"azaleajs/internal/core"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

const storeShards = 32

type storeShard struct {
	mu       sync.RWMutex
	entities map[world.Entity]*Entity
}

// Store holds every entity the bots of a process know, by handle, in place
// of azalea's ECS world. Bots on different goroutines share it: each entity
// is read and changed under its shard's lock through View and Update, and
// the UUID index is shared as azalea's EntityUuidIndex resource is.
type Store struct {
	next atomic.Uint64
	// solid counts the stored entities that others collide with, so the
	// movement of every bot need not look for them where there are none.
	solid  atomic.Int64
	shards [storeShards]storeShard
	uuids  UUIDIndex
}

func NewStore() *Store {
	s := &Store{uuids: UUIDIndex{byUUID: map[core.UUID]world.Entity{}}}
	for i := range s.shards {
		s.shards[i].entities = map[world.Entity]*Entity{}
	}
	return s
}

func (s *Store) shard(h world.Entity) *storeShard { return &s.shards[uint64(h)%storeShards] }

// Insert gives e a new handle and stores it.
func (s *Store) Insert(e *Entity) world.Entity {
	h := world.Entity(s.next.Add(1))
	e.Handle = h
	sh := s.shard(h)
	sh.mu.Lock()
	sh.entities[h] = e
	sh.mu.Unlock()
	if e.Collidable() {
		s.solid.Add(1)
	}
	return h
}

// View runs fn on the entity under a read lock; fn must not change it or
// keep it.
func (s *Store) View(h world.Entity, fn func(*Entity)) bool {
	sh := s.shard(h)
	sh.mu.RLock()
	defer sh.mu.RUnlock()
	e, ok := sh.entities[h]
	if ok {
		fn(e)
	}
	return ok
}

// Update runs fn on the entity under a write lock; fn must not keep it.
func (s *Store) Update(h world.Entity, fn func(*Entity)) bool {
	sh := s.shard(h)
	sh.mu.Lock()
	defer sh.mu.Unlock()
	e, ok := sh.entities[h]
	if ok {
		fn(e)
	}
	return ok
}

// Has reports whether the store holds the entity.
func (s *Store) Has(h world.Entity) bool { return s.View(h, func(*Entity) {}) }

// Remove takes the entity out of the store and the UUID index.
func (s *Store) Remove(h world.Entity) (*Entity, bool) {
	sh := s.shard(h)
	sh.mu.Lock()
	e, ok := sh.entities[h]
	delete(sh.entities, h)
	sh.mu.Unlock()
	if ok {
		if e.Collidable() {
			s.solid.Add(-1)
		}
		s.uuids.removeIf(e.UUID, h)
	}
	return e, ok
}

// AnyCollidable reports whether the store holds a boat or a shulker.
func (s *Store) AnyCollidable() bool { return s.solid.Load() > 0 }

// Collidable reports whether other entities collide with this one: boats and
// shulkers. It depends on the kind alone, which never changes.
func (e *Entity) Collidable() bool {
	if e.Kind == registry.EntityKindShulker {
		return true
	}
	_, boat := e.Metadata.(interface {
		AsAbstractBoat() *AbstractBoatMetadata
	})
	return boat
}

// Len is the number of entities stored.
func (s *Store) Len() int {
	n := 0
	for i := range s.shards {
		sh := &s.shards[i]
		sh.mu.RLock()
		n += len(sh.entities)
		sh.mu.RUnlock()
	}
	return n
}

// Each runs fn on every entity, a shard at a time under its read lock,
// until fn returns false.
func (s *Store) Each(fn func(*Entity) bool) {
	for i := range s.shards {
		sh := &s.shards[i]
		sh.mu.RLock()
		for _, e := range sh.entities {
			if !fn(e) {
				sh.mu.RUnlock()
				return
			}
		}
		sh.mu.RUnlock()
	}
}

// UUIDs is the store's UUID index.
func (s *Store) UUIDs() *UUIDIndex { return &s.uuids }

// UUIDIndex is azalea's EntityUuidIndex: entities by UUID, shared by every
// bot.
type UUIDIndex struct {
	mu     sync.RWMutex
	byUUID map[core.UUID]world.Entity
}

func (x *UUIDIndex) Get(id core.UUID) (world.Entity, bool) {
	x.mu.RLock()
	defer x.mu.RUnlock()
	e, ok := x.byUUID[id]
	return e, ok
}

func (x *UUIDIndex) Contains(id core.UUID) bool {
	_, ok := x.Get(id)
	return ok
}

func (x *UUIDIndex) Insert(id core.UUID, e world.Entity) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.byUUID == nil {
		x.byUUID = map[core.UUID]world.Entity{}
	}
	x.byUUID[id] = e
}

func (x *UUIDIndex) Remove(id core.UUID) (world.Entity, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	e, ok := x.byUUID[id]
	delete(x.byUUID, id)
	return e, ok
}

func (x *UUIDIndex) removeIf(id core.UUID, e world.Entity) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.byUUID[id] == e {
		delete(x.byUUID, id)
	}
}

// IDIndex is azalea's EntityIdIndex: one bot's map between the server's
// entity ids and entities. Servers may give an entity a different id for
// each player, so each bot keeps its own. It belongs to the bot's
// goroutine.
type IDIndex struct {
	byID     map[core.MinecraftEntityID]world.Entity
	byEntity map[world.Entity]core.MinecraftEntityID
}

func NewIDIndex() *IDIndex {
	return &IDIndex{byID: map[core.MinecraftEntityID]world.Entity{}, byEntity: map[world.Entity]core.MinecraftEntityID{}}
}

func (x *IDIndex) Get(id core.MinecraftEntityID) (world.Entity, bool) {
	e, ok := x.byID[id]
	return e, ok
}

func (x *IDIndex) GetByEntity(e world.Entity) (core.MinecraftEntityID, bool) {
	id, ok := x.byEntity[e]
	return id, ok
}

func (x *IDIndex) Contains(id core.MinecraftEntityID) bool {
	_, ok := x.byID[id]
	return ok
}

func (x *IDIndex) ContainsEntity(e world.Entity) bool {
	_, ok := x.byEntity[e]
	return ok
}

// Insert maps id and e to each other, dropping what either mapped to before.
func (x *IDIndex) Insert(id core.MinecraftEntityID, e world.Entity) {
	if x.byID == nil {
		x.byID = map[core.MinecraftEntityID]world.Entity{}
		x.byEntity = map[world.Entity]core.MinecraftEntityID{}
	}
	if prev, ok := x.byID[id]; ok {
		delete(x.byEntity, prev)
	}
	if prev, ok := x.byEntity[e]; ok {
		delete(x.byID, prev)
	}
	x.byID[id] = e
	x.byEntity[e] = id
}

func (x *IDIndex) RemoveByID(id core.MinecraftEntityID) (world.Entity, bool) {
	e, ok := x.byID[id]
	if ok {
		delete(x.byID, id)
		delete(x.byEntity, e)
	}
	return e, ok
}

func (x *IDIndex) RemoveByEntity(e world.Entity) (core.MinecraftEntityID, bool) {
	id, ok := x.byEntity[e]
	if ok {
		delete(x.byEntity, e)
		delete(x.byID, id)
	}
	return id, ok
}

// Len is the number of entities the bot has indexed.
func (x *IDIndex) Len() int { return len(x.byID) }

// Viewer is one bot's view of the entities in a shared world: its own
// entity, its id index and its partial world's update counts (without a
// partial world, every update applies). Its methods
// are azalea-client's entity packet handlers, with patch 0013's counting
// (in world.World), so each update to an entity that several bots see lands
// once. A Viewer belongs to its bot's goroutine.
type Viewer struct {
	Store   *Store
	World   *world.World
	Partial *world.PartialWorld
	IDs     *IDIndex
	// Self is the bot's own entity, NoEntity before it has one.
	Self world.Entity
}

// Spawn is what an add_entity packet says about a new entity.
type Spawn struct {
	ID       core.MinecraftEntityID
	UUID     core.UUID
	Kind     registry.EntityKind
	Position core.Vec3
}

// AddEntity handles add_entity. An entity the world already has (another
// bot loaded it) gains this bot in LoadedBy, and this bot's update count
// starts in step with the world's. Otherwise a new entity is stored and
// indexed. The handle comes back with whether the entity is new.
func (v *Viewer) AddEntity(s Spawn) (world.Entity, bool) {
	if h, ok := v.World.EntityByID(s.ID); ok {
		found := v.Store.Update(h, func(e *Entity) {
			if e.LoadedBy == nil {
				e.LoadedBy = map[world.Entity]struct{}{}
			}
			e.LoadedBy[v.Self] = struct{}{}
		})
		if found {
			v.startCount(s.ID)
			if v.Partial != nil {
				v.World.StartInStep(&v.Partial.EntityInfos, h, s.ID)
			}
			v.IDs.Insert(s.ID, h)
			return h, false
		}
		v.World.RemoveEntityID(s.ID)
	}
	e := New(s.UUID, s.ID, s.Position, s.Kind, v.World.Name)
	e.LoadedBy[v.Self] = struct{}{}
	h := v.Store.Insert(e)
	v.startCount(s.ID)
	v.index(s.ID, h, &s.UUID, e.ChunkPos)
	return h, true
}

// startCount gives the bot a count of 0 for an entity it loads. In the
// patch a bot without a count takes itself to be in step, so when two bots
// load an entity before its first update, both apply that update; with a
// count of 0 only the first to get it does.
func (v *Viewer) startCount(id core.MinecraftEntityID) {
	if v.Partial == nil {
		return
	}
	if v.Partial.EntityInfos.UpdatesReceived == nil {
		v.Partial.EntityInfos.UpdatesReceived = map[core.MinecraftEntityID]uint32{}
	}
	v.Partial.EntityInfos.UpdatesReceived[id] = 0
}

// AddLocal stores a bot's own entity, which LoadedBy never unloads, and
// makes it the Viewer's Self.
func (v *Viewer) AddLocal(e *Entity) world.Entity {
	e.Local = true
	if e.LoadedBy == nil {
		e.LoadedBy = map[world.Entity]struct{}{}
	}
	h := v.Store.Insert(e)
	v.Self = h
	if v.Partial != nil {
		v.Partial.EntityInfos.OwnerEntity = h
	}
	v.index(e.MinecraftID, h, &e.UUID, e.ChunkPos)
	return h
}

// index is azalea's add_entity_to_indexes, plus the world's chunk index.
func (v *Viewer) index(id core.MinecraftEntityID, h world.Entity, uuid *core.UUID, chunk core.ChunkPos) {
	v.IDs.Insert(id, h)
	v.World.SetEntityID(id, h)
	if uuid != nil {
		v.Store.uuids.Insert(*uuid, h)
	}
	v.World.AddEntityToChunk(chunk, h)
}

// Entity is the entity the server knows by id, for this bot.
func (v *Viewer) Entity(id core.MinecraftEntityID) (world.Entity, bool) { return v.IDs.Get(id) }

// RemoveEntities handles remove_entities: this bot forgets its update
// counts and index entries for the entities and leaves their LoadedBy; an
// entity no bot has loaded any more leaves the world and the store.
func (v *Viewer) RemoveEntities(ids ...core.MinecraftEntityID) {
	for _, id := range ids {
		if v.Partial != nil {
			v.Partial.EntityInfos.Forget(id)
		}
		h, ok := v.IDs.RemoveByID(id)
		if !ok {
			continue
		}
		v.unload(h)
	}
}

// Leave unloads every entity this bot has loaded, as when it disconnects.
func (v *Viewer) Leave() {
	for _, h := range slices.Collect(maps.Keys(v.IDs.byEntity)) {
		if id, ok := v.IDs.RemoveByEntity(h); ok && v.Partial != nil {
			v.Partial.EntityInfos.Forget(id)
		}
		v.unload(h)
	}
}

// unload takes this bot out of the entity's LoadedBy and despawns the
// entity once that is empty (remove_despawned_entities_from_indexes).
func (v *Viewer) unload(h world.Entity) {
	var despawn bool
	var id core.MinecraftEntityID
	var chunk core.ChunkPos
	v.Store.Update(h, func(e *Entity) {
		delete(e.LoadedBy, v.Self)
		despawn = len(e.LoadedBy) == 0 && !e.Local
		id, chunk = e.MinecraftID, e.ChunkPos
	})
	if !despawn {
		return
	}
	v.World.RemoveEntity(h, id, chunk)
	v.Store.Remove(h)
}

// Update applies fn to the entity the server knows by id when this bot is
// the one to apply the shared update (azalea's should_apply_entity_update),
// and reports whether it did.
func (v *Viewer) Update(id core.MinecraftEntityID, fn func(*Entity)) bool {
	h, ok := v.IDs.Get(id)
	if !ok {
		return false
	}
	var local bool
	if !v.Store.View(h, func(e *Entity) { local = e.Local }) {
		return false
	}
	if v.Partial != nil && !v.World.ShouldApplyEntityUpdate(&v.Partial.EntityInfos, h, id, local) {
		return false
	}
	return v.Store.Update(h, fn)
}

// MoveEntity handles move_entity_pos, move_entity_pos_rot and
// move_entity_rot.
func (v *Viewer) MoveEntity(id core.MinecraftEntityID, delta *core.PositionDelta8, look *core.LookDirection, onGround bool) bool {
	return v.Update(id, func(e *Entity) { e.Move(delta, look, onGround, v.World) })
}

// TeleportEntity handles teleport_entity.
func (v *Viewer) TeleportEntity(id core.MinecraftEntityID, change core.PositionMoveRotation, relative core.RelativeMovements) bool {
	return v.Update(id, func(e *Entity) { e.Teleport(change, relative, v.World) })
}

// SyncEntityPosition handles entity_position_sync.
func (v *Viewer) SyncEntityPosition(id core.MinecraftEntityID, pos core.Vec3, look core.LookDirection, onGround bool) bool {
	return v.Update(id, func(e *Entity) { e.SyncPosition(pos, look, onGround, v.World) })
}

// SetEntityMotion handles set_entity_motion: the velocity becomes the
// packet's, as azalea's KnockbackData::Set.
func (v *Viewer) SetEntityMotion(id core.MinecraftEntityID, velocity core.Vec3) bool {
	return v.Update(id, func(e *Entity) { e.Physics.Velocity = velocity })
}

// SetEntityData handles set_entity_data. The error is the first item of the
// wrong type, which azalea logs as a warning.
func (v *Viewer) SetEntityData(id core.MinecraftEntityID, items MetadataItems) (bool, error) {
	var err error
	applied := v.Update(id, func(e *Entity) { err = e.ApplyMetadata(items) })
	return applied, err
}

// UpdateMobEffect handles update_mob_effect.
func (v *Viewer) UpdateMobEffect(id core.MinecraftEntityID, effect registry.MobEffect, d MobEffectData) bool {
	return v.Update(id, func(e *Entity) { e.AddEffect(effect, d) })
}

// RemoveMobEffect handles remove_mob_effect.
func (v *Viewer) RemoveMobEffect(id core.MinecraftEntityID, effect registry.MobEffect) bool {
	return v.Update(id, func(e *Entity) { e.RemoveEffects(effect) })
}
