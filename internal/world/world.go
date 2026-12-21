package world

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/registry/data"
)

// WorldName is a dimension's identifier. Bots that are in worlds of the same
// name share one World, trusting the server to name its worlds uniquely, as
// azalea does.
type WorldName struct{ core.Identifier }

func NewWorldName(name string) WorldName { return WorldName{core.NewIdentifier(name)} }

type Entity uint64

const NoEntity Entity = 0

// World is a dimension as every bot in it sees it together: the shared chunks
// and the indexes of the entities in them. Its parts carry their own locks,
// so bots on parallel goroutines use it directly.
type World struct {
	Name       WorldName
	Chunks     *ChunkStorage
	registries atomic.Pointer[data.RegistryHolder]

	entityMu        sync.RWMutex
	entitiesByChunk map[core.ChunkPos]*chunkEntities
	entityByID      map[core.MinecraftEntityID]Entity
	updatesReceived map[Entity]uint32
}

func NewWorld(name WorldName, height uint32, minY int32, registries *data.RegistryHolder) *World {
	return NewWorldWithChunks(name, NewChunkStorage(height, minY), registries)
}

func NewWorldWithChunks(name WorldName, chunks *ChunkStorage, registries *data.RegistryHolder) *World {
	w := &World{
		Name:            name,
		Chunks:          chunks,
		entitiesByChunk: map[core.ChunkPos]*chunkEntities{},
		entityByID:      map[core.MinecraftEntityID]Entity{},
		updatesReceived: map[Entity]uint32{},
	}
	if registries == nil {
		registries = &data.RegistryHolder{}
	}
	w.registries.Store(registries)
	return w
}

func (w *World) MinY() int32 { return w.Chunks.MinY() }

func (w *World) Height() uint32 { return w.Chunks.Height() }

func (w *World) Registries() *data.RegistryHolder { return w.registries.Load() }

func (w *World) SetRegistries(r *data.RegistryHolder) { w.registries.Store(r) }

func (w *World) GetBlockState(pos core.BlockPos) (block.State, bool) {
	return w.Chunks.GetBlockState(pos)
}

func (w *World) GetFluidState(pos core.BlockPos) (block.FluidState, bool) {
	return w.Chunks.GetFluidState(pos)
}

func (w *World) GetBiome(pos core.BlockPos) (data.Biome, bool) { return w.Chunks.GetBiome(pos) }

func (w *World) SetBlockState(pos core.BlockPos, state block.State) (block.State, bool) {
	return w.Chunks.SetBlockState(pos, state)
}

// EntityByID maps the server's entity id to an entity. Servers may give one
// entity different ids for different players, so a per-bot index is the
// safer choice where there is one.
func (w *World) EntityByID(id core.MinecraftEntityID) (Entity, bool) {
	w.entityMu.RLock()
	defer w.entityMu.RUnlock()
	e, ok := w.entityByID[id]
	return e, ok
}

func (w *World) SetEntityID(id core.MinecraftEntityID, e Entity) {
	w.entityMu.Lock()
	defer w.entityMu.Unlock()
	w.entityByID[id] = e
}

func (w *World) RemoveEntityID(id core.MinecraftEntityID) {
	w.entityMu.Lock()
	defer w.entityMu.Unlock()
	delete(w.entityByID, id)
}

// Entity order breaks ties when picking a target. Many packet batches can pass
// between membership changes, so sort once and publish an immutable snapshot.
type chunkEntities struct {
	members map[Entity]struct{}
	ordered []Entity
}

func (w *World) chunkSnapshot(pos core.ChunkPos) []Entity {
	w.entityMu.RLock()
	set := w.entitiesByChunk[pos]
	if set == nil {
		w.entityMu.RUnlock()
		return nil
	}
	snapshot := set.ordered
	w.entityMu.RUnlock()
	if snapshot != nil {
		return snapshot
	}

	w.entityMu.Lock()
	defer w.entityMu.Unlock()
	// The chunk may have emptied or been replaced between locks.
	set = w.entitiesByChunk[pos]
	if set == nil {
		return nil
	}
	if set.ordered == nil {
		set.ordered = make([]Entity, 0, len(set.members))
		for e := range set.members {
			set.ordered = append(set.ordered, e)
		}
		slices.Sort(set.ordered)
	}
	return set.ordered
}

func (w *World) EntitiesInChunk(pos core.ChunkPos) []Entity {
	return append([]Entity{}, w.chunkSnapshot(pos)...)
}

// ForEachEntityInChunk visits a stable snapshot without holding the world lock
// while the callback reads the entity store or changes chunk membership.
func (w *World) ForEachEntityInChunk(pos core.ChunkPos, visit func(Entity)) {
	for _, e := range w.chunkSnapshot(pos) {
		visit(e)
	}
}

func (w *World) AddEntityToChunk(pos core.ChunkPos, e Entity) {
	w.entityMu.Lock()
	defer w.entityMu.Unlock()
	w.addToChunk(pos, e)
}

func (w *World) addToChunk(pos core.ChunkPos, e Entity) {
	set := w.entitiesByChunk[pos]
	if set == nil {
		set = &chunkEntities{members: map[Entity]struct{}{}}
		w.entitiesByChunk[pos] = set
	}
	if _, ok := set.members[e]; !ok {
		set.members[e] = struct{}{}
		set.ordered = nil
	}
}

func (w *World) removeFromChunk(pos core.ChunkPos, e Entity) bool {
	set := w.entitiesByChunk[pos]
	if set == nil {
		return false
	}
	if _, ok := set.members[e]; !ok {
		return false
	}
	delete(set.members, e)
	set.ordered = nil
	if len(set.members) == 0 {
		delete(w.entitiesByChunk, pos)
	}
	return true
}

func (w *World) RemoveEntityFromChunk(pos core.ChunkPos, e Entity) bool {
	w.entityMu.Lock()
	defer w.entityMu.Unlock()
	return w.removeFromChunk(pos, e)
}

func (w *World) MoveEntity(e Entity, from, to core.ChunkPos) {
	if from == to {
		return
	}
	w.entityMu.Lock()
	defer w.entityMu.Unlock()
	w.removeFromChunk(from, e)
	w.addToChunk(to, e)
}

func (w *World) RemoveEntity(e Entity, id core.MinecraftEntityID, chunk core.ChunkPos) {
	w.entityMu.Lock()
	defer w.entityMu.Unlock()
	w.removeFromChunk(chunk, e)
	if w.entityByID[id] == e {
		delete(w.entityByID, id)
	}
	delete(w.updatesReceived, e)
}

func (w *World) UpdatesReceived(e Entity) (uint32, bool) {
	w.entityMu.RLock()
	defer w.entityMu.RUnlock()
	n, ok := w.updatesReceived[e]
	return n, ok
}

// ShouldApplyEntityUpdate decides whether this bot applies an update to e
// that every bot seeing e also gets, so the update lands once in the shared
// world (azalea-client's should_apply_entity_update with patch 0013). The
// bot that owns the partial world always updates itself, and no bot updates
// another bot's local entity. Otherwise a bot applies the update when its
// count is in step with the world's; a bot behind counts the update another
// bot applied, so it stays in step and takes over when that bot leaves.
func (w *World) ShouldApplyEntityUpdate(p *PartialEntityInfos, e Entity, id core.MinecraftEntityID, local bool) bool {
	if e == p.OwnerEntity && e != NoEntity {
		return true
	}
	if local {
		return false
	}
	w.entityMu.Lock()
	defer w.entityMu.Unlock()
	mine, known := p.UpdatesReceived[id]
	shared, seen := w.updatesReceived[e]
	if !seen {
		next := mine + 1
		p.setUpdates(id, next)
		w.updatesReceived[e] = next
		return true
	}
	if !known {
		mine = shared
	}
	if mine >= shared {
		p.setUpdates(id, mine+1)
		w.updatesReceived[e] = mine + 1
		return true
	}
	p.setUpdates(id, mine+1)
	return false
}

// StartInStep is for a bot that loads an entity another bot loaded first:
// its count starts at the world's, so it applies updates once the others stop
// getting them (patch 0013, add_entity).
func (w *World) StartInStep(p *PartialEntityInfos, e Entity, id core.MinecraftEntityID) {
	w.entityMu.RLock()
	shared, seen := w.updatesReceived[e]
	w.entityMu.RUnlock()
	if seen {
		p.setUpdates(id, shared)
	}
}

type PartialEntityInfos struct {
	UpdatesReceived map[core.MinecraftEntityID]uint32
	OwnerEntity     Entity
}

func NewPartialEntityInfos(owner Entity) PartialEntityInfos {
	return PartialEntityInfos{OwnerEntity: owner, UpdatesReceived: map[core.MinecraftEntityID]uint32{}}
}

func (p *PartialEntityInfos) setUpdates(id core.MinecraftEntityID, n uint32) {
	if p.UpdatesReceived == nil {
		p.UpdatesReceived = map[core.MinecraftEntityID]uint32{}
	}
	p.UpdatesReceived[id] = n
}

// Forget drops the count for an entity this bot unloaded, so it starts in
// step again if it loads it again (patch 0013, remove_entities).
func (p *PartialEntityInfos) Forget(id core.MinecraftEntityID) { delete(p.UpdatesReceived, id) }

type PartialWorld struct {
	Chunks      *PartialChunkStorage
	EntityInfos PartialEntityInfos
}

func NewPartialWorld(chunkRadius uint32, owner Entity) *PartialWorld {
	return &PartialWorld{
		Chunks:      NewPartialChunkStorage(chunkRadius),
		EntityInfos: NewPartialEntityInfos(owner),
	}
}

func (p *PartialWorld) Reset() { p.Chunks.Reset() }

type DimensionMismatchError struct {
	Name                   WorldName
	Height, ExistingHeight uint32
	MinY, ExistingMinY     int32
}

func (e *DimensionMismatchError) Error() string {
	return fmt.Sprintf("shared world %s: height %d and min_y %d differ from the existing %d and %d",
		e.Name, e.Height, e.MinY, e.ExistingHeight, e.ExistingMinY)
}

type worldRef struct {
	world *World
	refs  int
}

// Worlds is every world a bot in this process is in, by name. Like azalea's
// map of Weak worlds, a world goes when the last bot releases it.
type Worlds struct {
	mu     sync.Mutex
	worlds map[WorldName]*worldRef
}

func NewWorlds() *Worlds { return &Worlds{worlds: map[WorldName]*worldRef{}} }

func (c *Worlds) Get(name WorldName) *World {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ref := c.worlds[name]; ref != nil {
		return ref.world
	}
	return nil
}

func (c *Worlds) GetOrInsert(name WorldName, height uint32, minY int32, registries *data.RegistryHolder) (*World, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ref := c.worlds[name]; ref != nil {
		ref.refs++
		w := ref.world
		if w.Height() != height || w.MinY() != minY {
			return w, &DimensionMismatchError{
				Name: name, Height: height, ExistingHeight: w.Height(), MinY: minY, ExistingMinY: w.MinY(),
			}
		}
		return w, nil
	}
	if registries != nil {
		registries = registries.Clone()
	}
	w := NewWorld(name, height, minY, registries)
	c.worlds[name] = &worldRef{world: w, refs: 1}
	return w, nil
}

func (c *Worlds) Release(w *World) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ref := c.worlds[w.Name]
	if ref == nil || ref.world != w {
		return
	}
	ref.refs--
	if ref.refs <= 0 {
		delete(c.worlds, w.Name)
	}
}

func (c *Worlds) Names() []WorldName {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]WorldName, 0, len(c.worlds))
	for name := range c.worlds {
		out = append(out, name)
	}
	slices.SortFunc(out, func(a, b WorldName) int { return strings.Compare(a.String(), b.String()) })
	return out
}
