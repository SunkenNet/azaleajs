package engine

import (
	"errors"
	"sync"
	"time"

	"azaleajs/internal/block"
	"azaleajs/internal/buf"
	"azaleajs/internal/client"
	"azaleajs/internal/core"
	"azaleajs/internal/js"
	"azaleajs/internal/nbt"
	"azaleajs/internal/protocol/conn"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/protocol/packets/config"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
	"azaleajs/internal/registry/data"
	"azaleajs/internal/world"
)

// Simulated bots have no server, for tests: clientbound packets are injected and every packet a bot sends is
// recorded. Unlike client/simtest they live in the real engine (its swarm, tick loop, event conversion and ops), so a
// test drives the whole path a script sees.

// SentLog is every packet each simulated bot sent, in order, by state.
type SentLog struct {
	mu     sync.Mutex
	game   map[js.BotID][]game.ServerboundPacket
	config map[js.BotID][]config.ServerboundPacket
}

func newSentLog() *SentLog {
	return &SentLog{game: map[js.BotID][]game.ServerboundPacket{}, config: map[js.BotID][]config.ServerboundPacket{}}
}

func (l *SentLog) record(id js.BotID, state packetid.State, p common.Packet) {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch state {
	case packetid.Play:
		if packet, ok := p.(game.ServerboundPacket); ok {
			l.game[id] = append(l.game[id], packet)
		}
	case packetid.Configuration:
		if packet, ok := p.(config.ServerboundPacket); ok {
			l.config[id] = append(l.config[id], packet)
		}
	}
}

// SimulatedBot is a simulated bot's handle for a test.
type SimulatedBot struct {
	ID     js.BotID
	Client *client.Client
	sent   *SentLog
}

// Receive hands the bot a clientbound packet as if the server sent it, in the bot's current protocol state.
func (b *SimulatedBot) Receive(p common.Packet) error {
	payload, err := common.Marshal(p)
	if err != nil {
		return errors.New("could not encode the packet: " + err.Error())
	}
	b.Client.InjectPacket(conn.Packet{ID: p.ID(), Payload: payload})
	return nil
}

// TakeSent is the packets the bot sent in the game so far, which it forgets.
func (b *SimulatedBot) TakeSent() []game.ServerboundPacket {
	b.sent.mu.Lock()
	defer b.sent.mu.Unlock()
	out := b.sent.game[b.ID]
	delete(b.sent.game, b.ID)
	return out
}

func takeMatching[P any](mu *sync.Mutex, log map[js.BotID][]P, id js.BotID, matches func(P) bool) (P, bool) {
	mu.Lock()
	defer mu.Unlock()
	list := log[id]
	for index, packet := range list {
		if matches(packet) {
			log[id] = append(list[:index:index], list[index+1:]...)
			return packet, true
		}
	}
	var zero P
	return zero, false
}

// WaitSent waits until a packet the bot sent in the game matches, up to timeout, and takes it.
func (b *SimulatedBot) WaitSent(timeout time.Duration, matches func(game.ServerboundPacket) bool) (game.ServerboundPacket, bool) {
	until := time.Now().Add(timeout)
	for time.Now().Before(until) {
		if packet, ok := takeMatching(&b.sent.mu, b.sent.game, b.ID, matches); ok {
			return packet, true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return nil, false
}

// WaitSentConfig waits until a packet the bot sent in the configuration state matches, up to timeout, and takes it.
func (b *SimulatedBot) WaitSentConfig(timeout time.Duration, matches func(config.ServerboundPacket) bool) (config.ServerboundPacket, bool) {
	until := time.Now().Add(timeout)
	for time.Now().Before(until) {
		if packet, ok := takeMatching(&b.sent.mu, b.sent.config, b.ID, matches); ok {
			return packet, true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return nil, false
}

// WithWorld runs fn against the bot's world (to build terrain for a test).
func (b *SimulatedBot) WithWorld(fn func(*world.World)) error {
	w, err := worldOf(b.Client)
	if err != nil {
		return err
	}
	fn(w)
	return nil
}

func dimensionTypeNBT(minY int32, height uint32) nbt.Compound {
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

func emptyChunk(pos core.ChunkPos, sectionCount int) *game.ClientboundLevelChunkWithLight {
	var w buf.Writer
	for range sectionCount {
		section := world.NewSection()
		section.Write(&w)
	}
	return &game.ClientboundLevelChunkWithLight{X: pos.X, Z: pos.Z, ChunkData: game.ClientboundLevelChunkPacketData{Buffer: w.B}}
}

func floorDiv(a, b int32) int32 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

// JoinWorld is the configuration and login a server sends: registries, finish configuration, then the login into
// the overworld, a 3x3 of air chunks round the bot with a stone floor at y = 63, and its position.
func (b *SimulatedBot) JoinWorld(x, z int32) error {
	pause := func() { time.Sleep(120 * time.Millisecond) }
	if err := b.Receive(&config.ClientboundRegistryData{
		RegistryID: core.NewIdentifier("world_clock"),
		Entries:    []config.RegistryDataEntry{{Key: core.NewIdentifier("overworld"), Value: nbt.Compound{}}},
	}); err != nil {
		return err
	}
	pause()
	if err := b.Receive(&config.ClientboundRegistryData{
		RegistryID: core.NewIdentifier("dimension_type"),
		Entries:    []config.RegistryDataEntry{{Key: core.NewIdentifier("overworld"), Value: dimensionTypeNBT(-64, 384)}},
	}); err != nil {
		return err
	}
	pause()
	if err := b.Receive(&config.ClientboundFinishConfiguration{}); err != nil {
		return err
	}
	pause()
	pause()
	var dimensionType uint32
	found := false
	b.Client.WithRegistryHolder(func(registries *data.RegistryHolder) {
		if registries != nil {
			dimensionType, found = registries.IdentifierToProtocolID("dimension_type", core.NewIdentifier("minecraft:overworld"))
		}
	})
	if !found {
		return errors.New("the overworld dimension type was not registered")
	}
	if err := b.Receive(&game.ClientboundLogin{
		MaxPlayers:         20,
		ChunkRadius:        8,
		SimulationDistance: 8,
		ShowDeathScreen:    true,
		Common: common.CommonPlayerSpawnInfo{
			DimensionType: data.DimensionKind(dimensionType),
			Dimension:     core.NewIdentifier("minecraft:overworld"),
			GameType:      core.Survival,
			SeaLevel:      63,
		},
	}); err != nil {
		return err
	}
	pause()
	chunkX, chunkZ := floorDiv(x, 16), floorDiv(z, 16)
	if err := b.Receive(&game.ClientboundSetChunkCacheCenter{X: chunkX, Z: chunkZ}); err != nil {
		return err
	}
	for dx := int32(-1); dx <= 1; dx++ {
		for dz := int32(-1); dz <= 1; dz++ {
			if err := b.Receive(emptyChunk(core.ChunkPos{X: chunkX + dx, Z: chunkZ + dz}, (384+64)/16)); err != nil {
				return err
			}
		}
	}
	pause()
	stone := block.Default(registry.BlockKindStone)
	for floorX := x - 12; floorX <= x+12; floorX++ {
		for floorZ := z - 12; floorZ <= z+12; floorZ++ {
			if err := b.Receive(&game.ClientboundBlockUpdate{Pos: core.BlockPos{X: floorX, Y: 63, Z: floorZ}, BlockState: stone}); err != nil {
				return err
			}
		}
	}
	if err := b.Receive(&game.ClientboundPlayerPosition{
		TeleportID: 1,
		Change:     core.PositionMoveRotation{Pos: core.Vec3{X: float64(x) + 0.5, Y: 64, Z: float64(z) + 0.5}},
	}); err != nil {
		return err
	}
	pause()
	return nil
}
