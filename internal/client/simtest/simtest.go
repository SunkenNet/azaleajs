// Package simtest runs clients without a server, as azalea's test
// simulations do: Simulation is azalea-client's test_utils simulation, fed
// clientbound packets, and PlayerSimulation is the pathfinder's, a player
// moving in a fixed world.
package simtest

import (
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"

	"azaleajs/internal/auth"
	"azaleajs/internal/block"
	"azaleajs/internal/buf"
	"azaleajs/internal/client"
	"azaleajs/internal/core"
	"azaleajs/internal/inventory"
	"azaleajs/internal/nbt"
	"azaleajs/internal/physics"
	"azaleajs/internal/protocol/conn"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/protocol/packets/config"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
	"azaleajs/internal/registry/data"
	"azaleajs/internal/world"
)

// UUID is the u128 n as a UUID, as Uuid::from_u128.
func UUID(n uint64) core.UUID {
	var u core.UUID
	for i := range 8 {
		u[15-i] = byte(n >> (8 * i))
	}
	return u
}

// QuietLogger discards everything.
func QuietLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// Simulation is a client with no server: packets are injected and frames
// run by hand.
type Simulation struct {
	Client *client.Client

	mu       sync.Mutex
	watchers []*SentPackets
	events   []client.Event
}

// New starts a simulation in the configuration state, or, for Play, with
// the default registries received and configuration finished.
func New(state packetid.State) *Simulation {
	return NewWithOptions(state, client.Options{})
}

// NewWithOptions is New with options for the client; Handler, OnSend and
// Account are the simulation's own.
func NewWithOptions(state packetid.State, opts client.Options) *Simulation {
	s := &Simulation{}
	if opts.Logger == nil {
		opts.Logger = QuietLogger()
	}
	opts.Account = client.OfflineAccount("azalea")
	opts.OnSend = s.onSend
	opts.Handler = func(_ *client.Client, e client.Event) {
		s.mu.Lock()
		s.events = append(s.events, e)
		s.mu.Unlock()
	}
	s.Client = client.NewManual(opts, packetid.Configuration)
	s.Tick()
	s.Client.SetProfile(auth.GameProfile{UUID: UUID(1234), Name: "azalea"})
	s.Tick()
	switch state {
	case packetid.Configuration:
	case packetid.Play:
		ReceiveDefaultRegistries(s)
		s.ReceivePacket(&config.ClientboundFinishConfiguration{})
		s.Tick()
	default:
		panic(fmt.Sprintf("unsupported state %v", state))
	}
	return s
}

func (s *Simulation) onSend(state packetid.State, p common.Packet) {
	if state != packetid.Play {
		return
	}
	gp, ok := p.(game.ServerboundPacket)
	if !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.watchers {
		w.push(gp)
	}
}

// ReceivePacket injects a clientbound packet; it is handled in the next
// frame.
func (s *Simulation) ReceivePacket(p common.Packet) {
	payload, err := common.Marshal(p)
	if err != nil {
		panic(err)
	}
	s.Client.InjectPacket(conn.Packet{ID: p.ID(), Payload: payload})
}

// Tick runs a frame and a game tick.
func (s *Simulation) Tick() { s.Client.RunFrame(1) }

// Update runs a frame without a game tick.
func (s *Simulation) Update() { s.Client.RunFrame(0) }

// Disconnect writes a disconnect message.
func (s *Simulation) Disconnect() { s.Client.Disconnect() }

// Events takes the events emitted so far.
func (s *Simulation) Events() []client.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.events
	s.events = nil
	return out
}

// MinecraftEntityID is the client's entity id.
func (s *Simulation) MinecraftEntityID() core.MinecraftEntityID {
	id, ok := s.Client.MinecraftID()
	if !ok {
		panic("the client has no entity id")
	}
	return id
}

// World is the client's world.
func (s *Simulation) World() *world.World { return s.Client.World() }

// GetBlockState is a block in the client's world.
func (s *Simulation) GetBlockState(pos core.BlockPos) (block.State, bool) {
	return s.World().GetBlockState(pos)
}

// HasChunk reports a chunk loaded in the client's world.
func (s *Simulation) HasChunk(pos core.ChunkPos) bool {
	return s.World().Chunks.Get(pos) != nil
}

// WithRegistryHolder runs fn with the client's registries.
func (s *Simulation) WithRegistryHolder(fn func(*data.RegistryHolder)) {
	s.Client.WithRegistryHolder(fn)
}

// SentPackets records the game packets the client sends from its creation
// on.
type SentPackets struct {
	mu   sync.Mutex
	list []game.ServerboundPacket
}

// NewSentPackets starts recording a simulation's sent game packets.
func NewSentPackets(s *Simulation) *SentPackets {
	p := &SentPackets{}
	s.mu.Lock()
	s.watchers = append(s.watchers, p)
	s.mu.Unlock()
	return p
}

func (p *SentPackets) push(pk game.ServerboundPacket) {
	p.mu.Lock()
	p.list = append(p.list, pk)
	p.mu.Unlock()
}

// Clear forgets the packets recorded.
func (p *SentPackets) Clear() {
	p.mu.Lock()
	p.list = nil
	p.mu.Unlock()
}

// Next takes the oldest packet recorded.
func (p *SentPackets) Next() (game.ServerboundPacket, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.list) == 0 {
		return nil, false
	}
	out := p.list[0]
	p.list = p.list[1:]
	return out, true
}

// Peek is the oldest packet recorded.
func (p *SentPackets) Peek() (game.ServerboundPacket, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.list) == 0 {
		return nil, false
	}
	return p.list[0], true
}

// Expect takes the next packet and fails unless check accepts it.
func (p *SentPackets) Expect(t testing.TB, expected string, check func(game.ServerboundPacket) bool) game.ServerboundPacket {
	t.Helper()
	pk, ok := p.Next()
	if !ok {
		t.Fatalf("expected %s, got nothing", expected)
	}
	if !check(pk) {
		t.Fatalf("expected %s, got %T %+v", expected, pk, pk)
	}
	return pk
}

// ExpectType takes the next packet and fails unless it is a T.
func ExpectType[T game.ServerboundPacket](t testing.TB, p *SentPackets) T {
	t.Helper()
	var zero T
	pk := p.Expect(t, fmt.Sprintf("%T", zero), func(pk game.ServerboundPacket) bool {
		_, ok := pk.(T)
		return ok
	})
	return pk.(T)
}

// ExpectTickEnd takes the next packet, which must be ClientTickEnd.
func (p *SentPackets) ExpectTickEnd(t testing.TB) {
	t.Helper()
	ExpectType[*game.ServerboundClientTickEnd](t, p)
}

// ExpectPong takes the next packet, which must be a pong with this id.
func (p *SentPackets) ExpectPong(t testing.TB, id uint32) {
	t.Helper()
	p.Expect(t, fmt.Sprintf("Pong { id: %d }", id), func(pk game.ServerboundPacket) bool {
		pong, ok := pk.(*game.ServerboundPong)
		return ok && pong.PingID == id
	})
}

// ExpectEmpty fails if a packet was recorded.
func (p *SentPackets) ExpectEmpty(t testing.TB) {
	t.Helper()
	if pk, ok := p.Next(); ok {
		t.Fatalf("expected no packet, got %T %+v", pk, pk)
	}
}

// MaybeExpect takes the next packet if check accepts it.
func (p *SentPackets) MaybeExpect(check func(game.ServerboundPacket) bool) {
	if pk, ok := p.Peek(); ok && check(pk) {
		p.Next()
	}
}

func dimensionKind(s *Simulation, key string) data.DimensionKind {
	var id uint32
	var ok bool
	s.WithRegistryHolder(func(r *data.RegistryHolder) {
		id, ok = r.IdentifierToProtocolID("dimension_type", core.NewIdentifier(key))
	})
	if !ok {
		panic("no dimension type " + key)
	}
	return data.DimensionKind(id)
}

func spawnInfo(s *Simulation, dimensionType string, dimension core.Identifier) common.CommonPlayerSpawnInfo {
	return common.CommonPlayerSpawnInfo{
		DimensionType: dimensionKind(s, dimensionType),
		Dimension:     dimension,
		GameType:      core.Survival,
		SeaLevel:      63,
	}
}

// DefaultLoginPacket logs in to minecraft:overworld.
func DefaultLoginPacket(s *Simulation) *game.ClientboundLogin {
	return MakeBasicLoginPacket(s, "minecraft:overworld", core.NewIdentifier("minecraft:overworld"))
}

// MakeBasicLoginPacket logs in to a dimension of a dimension type.
func MakeBasicLoginPacket(s *Simulation, dimensionType string, dimension core.Identifier) *game.ClientboundLogin {
	return &game.ClientboundLogin{
		EntityID:           0,
		MaxPlayers:         20,
		ChunkRadius:        8,
		SimulationDistance: 8,
		ShowDeathScreen:    true,
		Common:             spawnInfo(s, dimensionType, dimension),
	}
}

// MakeBasicRespawnPacket respawns in a dimension of a dimension type.
func MakeBasicRespawnPacket(s *Simulation, dimensionType string, dimension core.Identifier) *game.ClientboundRespawn {
	return &game.ClientboundRespawn{Common: spawnInfo(s, dimensionType, dimension)}
}

// MakeBasicEmptyChunk is a chunk of empty sections.
func MakeBasicEmptyChunk(pos core.ChunkPos, sectionCount int) *game.ClientboundLevelChunkWithLight {
	var w buf.Writer
	for range sectionCount {
		s := world.NewSection()
		s.Write(&w)
	}
	return &game.ClientboundLevelChunkWithLight{
		X: pos.X,
		Z: pos.Z,
		ChunkData: game.ClientboundLevelChunkPacketData{
			Buffer: w.B,
		},
	}
}

// MakeBasicAddEntity spawns an entity.
func MakeBasicAddEntity(kind registry.EntityKind, id int32, pos core.Vec3) *game.ClientboundAddEntity {
	return &game.ClientboundAddEntity{
		EntityID:   core.MinecraftEntityID(id),
		UUID:       UUID(1234),
		EntityType: kind,
		Position:   pos,
	}
}

// DimensionSpec is a dimension type for the registries a simulation
// receives.
type DimensionSpec struct {
	Name   string
	MinY   int32
	Height uint32
}

// DefaultDimensions are the dimension types of azalea's default test
// registries.
var DefaultDimensions = []DimensionSpec{
	{"azalea:fake_dimension", 123, 456},
	{"overworld", -64, 384},
	{"the_nether", 0, 256},
}

// ReceiveDefaultRegistries sends the world clock and the default dimension
// types.
func ReceiveDefaultRegistries(s *Simulation) {
	ReceiveDefaultRegistriesWithDimensions(s, DefaultDimensions)
}

// DimensionTypeNBT is a dimension type element with the given range and
// otherwise default values.
func DimensionTypeNBT(minY int32, height uint32) nbt.Compound {
	return nbt.Compound{
		{Name: "has_skylight", Value: nbt.Byte(0)},
		{Name: "has_ceiling", Value: nbt.Byte(0)},
		{Name: "has_ender_dragon_fight", Value: nbt.Byte(0)},
		{Name: "coordinate_scale", Value: nbt.Double(0)},
		{Name: "min_y", Value: nbt.Int(minY)},
		{Name: "height", Value: nbt.Int(int32(height))},
		{Name: "logical_height", Value: nbt.Int(0)},
		{Name: "infiniburn", Value: nbt.List{ElementID: nbt.StringID}},
		{Name: "ambient_light", Value: nbt.Float(0)},
		{Name: "monster_spawn_light_level", Value: nbt.Int(0)},
		{Name: "monster_spawn_block_light_limit", Value: nbt.Int(0)},
	}
}

// ReceiveDefaultRegistriesWithDimensions sends the world clock and the
// given dimension types.
func ReceiveDefaultRegistriesWithDimensions(s *Simulation, dims []DimensionSpec) {
	s.ReceivePacket(&config.ClientboundRegistryData{
		RegistryID: core.NewIdentifier("world_clock"),
		Entries:    []config.RegistryDataEntry{{Key: core.NewIdentifier("overworld"), Value: nbt.Compound{}}},
	})
	s.Update()
	entries := make([]config.RegistryDataEntry, len(dims))
	for i, d := range dims {
		entries[i] = config.RegistryDataEntry{Key: core.NewIdentifier(d.Name), Value: DimensionTypeNBT(d.MinY, d.Height)}
	}
	s.ReceivePacket(&config.ClientboundRegistryData{RegistryID: core.NewIdentifier("dimension_type"), Entries: entries})
	s.Update()
}

// SimulationWorldName is the world of a PlayerSimulation.
var SimulationWorldName = world.NewWorldName("azalea:simulation")

// PlayerSimulation is azalea's pathfinder Simulation: one player in a
// world of fixed chunks, ticked by hand. It has the methods the
// pathfinder's Bot needs.
type PlayerSimulation struct {
	*client.Client
	world *world.World
	opts  client.Options
}

// NewPlayerSimulation puts a player at pos in a world of the given chunks.
func NewPlayerSimulation(chunks *world.ChunkStorage, pos core.Vec3) *PlayerSimulation {
	return NewPlayerSimulationWithOptions(chunks, pos, client.Options{})
}

// NewPlayerSimulationWithOptions is NewPlayerSimulation with client
// options.
func NewPlayerSimulationWithOptions(chunks *world.ChunkStorage, pos core.Vec3, opts client.Options) *PlayerSimulation {
	if opts.Logger == nil {
		opts.Logger = QuietLogger()
	}
	w := world.NewWorldWithChunks(SimulationWorldName, chunks, nil)
	return &PlayerSimulation{Client: client.NewSimulated(opts, w, pos), world: w, opts: opts}
}

// Reset replaces the player with a new one at pos.
func (s *PlayerSimulation) Reset(pos core.Vec3) {
	s.Client = client.NewSimulated(s.opts, s.world, pos)
}

// Tick runs the Update schedule and then GameTick.
func (s *PlayerSimulation) Tick() { s.RunFrame(1) }

// Physics is a copy of the player's physics state, as the pathfinder's Bot
// reads it.
func (s *PlayerSimulation) Physics() *physics.Physics {
	p := s.Client.Physics()
	return &p
}

// Menu is the player's inventory menu.
func (s *PlayerSimulation) Menu() *inventory.Menu {
	m, _ := s.InventoryMenu()
	return m
}

// Mining is the block being mined.
func (s *PlayerSimulation) Mining() (core.BlockPos, bool) {
	m, ok := s.MiningTarget()
	return m.Pos, ok
}

// IsMining reports a block being mined, as the simulation's MineBlockPos.
func (s *PlayerSimulation) IsMining() bool {
	_, ok := s.MineBlockPos()
	return ok
}
