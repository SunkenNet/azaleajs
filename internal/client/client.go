package client

import (
	"context"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"azaleajs/internal/auth"
	"azaleajs/internal/block"
	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/inventory"
	"azaleajs/internal/item"
	"azaleajs/internal/pathfinder"
	"azaleajs/internal/physics"
	"azaleajs/internal/protocol/conn"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/protocol/packets/config"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/protocol/packets/login"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

const (
	// ProtocolVersion and VersionName are the Minecraft version azalea
	// speaks.
	ProtocolVersion = 779
	VersionName     = "26.4.1"
)

// Options configure a client.
type Options struct {
	Account *Account
	// Address is the host:port dialed.
	Address string
	// ServerHost and ServerPort are what the handshake names; empty and zero
	// take them from Address.
	ServerHost string
	ServerPort uint16
	// Dial opens the connection; nil dials TCP with conn.Dial.
	Dial func(ctx context.Context, address string) (net.Conn, error)
	// ClientInformation is sent during configuration; nil is vanilla's
	// default.
	ClientInformation *common.ClientInformation
	// Handler gets every event, one at a time and in order, on the goroutine
	// that ran the frame that produced it. It must not block for long.
	Handler func(*Client, Event)
	Logger  *slog.Logger
	// Worlds, Store and TabList are shared between the clients of a swarm;
	// nil gives the client its own.
	Worlds  *world.Worlds
	Store   *entity.Store
	TabList *TabListResource
	// DisableAutoRespawn and DisableAcceptResourcePacks turn off those
	// plugins of azalea's DefaultBotPlugins.
	DisableAutoRespawn         bool
	DisableAcceptResourcePacks bool
	// PacketEvents produces a PacketEvent for every play-state packet.
	PacketEvents bool
	// EmitSent produces a SentPacketEvent for every packet sent.
	EmitSent bool
	// OnSend sees every packet as it is sent, under the client's lock; it
	// must not call the client.
	OnSend func(state packetid.State, p common.Packet)
	// AuthClient is used for online-mode joins; nil makes one.
	AuthClient *auth.Client
	// ReconnectDelay is azalea's AutoReconnectDelay: how long after a
	// disconnect or failed connection the client joins again. Zero never
	// reconnects.
	ReconnectDelay time.Duration
	// ticks, when set, drives the client's game ticks instead of its own
	// ticker.
	ticks *tickSource
}

// HitResult is what the client is looking at: a block (possibly a miss) or,
// when Entity is set, an entity.
type HitResult struct {
	Block  core.BlockHitResult
	Entity *EntityHitResult
}

type EntityHitResult struct {
	Location core.Vec3
	Entity   world.Entity
}

func (h HitResult) Location() core.Vec3 {
	if h.Entity != nil {
		return h.Entity.Location
	}
	return h.Block.Location
}

// Miss reports a block hit result that hit nothing.
func (h HitResult) Miss() bool { return h.Entity == nil && h.Block.Miss }

// BlockHit is the block looked at, if the result is a block that was hit.
func (h HitResult) BlockHit() (core.BlockHitResult, bool) {
	if h.Entity != nil || h.Block.Miss {
		return core.BlockHitResult{}, false
	}
	return h.Block, true
}

// Mining is azalea's Mining component: the block being mined.
type Mining struct {
	Pos   core.BlockPos
	Dir   core.Direction
	Force bool
}

type miningQueued struct {
	pos   core.BlockPos
	dir   core.Direction
	force bool
}

type useItemQueued struct {
	hand       game.InteractionHand
	forceBlock *core.BlockPos
}

type chunkBatchInfo struct {
	startTime        time.Time
	aggregatedPerChk time.Duration
	oldSamplesWeight uint32
}

func (b *chunkBatchInfo) batchFinished(size uint32) {
	if size == 0 {
		return
	}
	perChunk := time.Since(b.startTime) / time.Duration(size)
	clamped := min(max(perChunk, b.aggregatedPerChk/3), b.aggregatedPerChk*3)
	b.aggregatedPerChk = (b.aggregatedPerChk*time.Duration(b.oldSamplesWeight) + clamped) / time.Duration(b.oldSamplesWeight+1)
	b.oldSamplesWeight = min(49, b.oldSamplesWeight+1)
}

func (b *chunkBatchInfo) desiredChunksPerTick() float32 {
	return float32(7000000.0 / float64(b.aggregatedPerChk.Nanoseconds()))
}

type blockUpdate struct {
	pos   core.BlockPos
	state block.State
}

// joinedState is azalea's JoinedClientBundle: what a client has from the
// end of configuration until it reconfigures or disconnects.
type joinedState struct {
	inventory       *inventory.Inventory
	tabList         map[core.UUID]PlayerInfo
	tabVersion      uint64
	prediction      BlockStatePredictionHandler
	queuedUpdates   []blockUpdate
	abilities       entity.PlayerAbilities
	permissionLevel uint8
	chunkBatch      chunkBatchInfo
	experience      Experience
	cookies         map[core.Identifier][]byte
	ids             *entity.IDIndex
	shown           shown

	mineDelay    uint32
	mineProgress float32
	mineTicks    float32
	minePos      *core.BlockPos
	mineItem     item.ItemStack

	ticksSinceLastAttack uint32
	attackStrengthScale  float32
}

// tabVersions numbers the states of every client's tab list (ViewTabList).
var tabVersions atomic.Uint64

func newJoinedState() *joinedState {
	return &joinedState{
		inventory:  inventory.NewInventory(),
		tabList:    map[core.UUID]PlayerInfo{},
		tabVersion: tabVersions.Add(1),
		chunkBatch: chunkBatchInfo{startTime: time.Now(), aggregatedPerChk: 2 * time.Millisecond, oldSamplesWeight: 1},
		cookies:    map[core.Identifier][]byte{},
		ids:        entity.NewIDIndex(),
		shown:      newShown(),
	}
}

type inboxItem struct {
	packet  conn.Packet
	err     error
	fatal   bool
	session uint64
}

// frameMessages are azalea's messages: written while handling packets or
// running systems, read by the Update systems of the same frame.
type frameMessages struct {
	chunkBatchStarts   int
	chunks             []*game.ClientboundLevelChunkWithLight
	chunkBatchFinishes []uint32
	chats              []ChatPacket
	deaths             []*game.ClientboundPlayerCombatKill
	resourcePacks      []ResourcePackEvent
	disconnects        []disconnectRequest
	customQueries      []uint32
	startMining        []startMiningRequest
	stopMining         int
	attacks            []world.Entity
	startUseItem       []useItemQueued
	respawns           int
	sendChat           []sendChatRequest
	packetEvents       []PacketEvent
	healthChanged      bool
}

type disconnectRequest struct {
	reason chat.FormattedText
}

type startMiningRequest struct {
	pos   core.BlockPos
	force bool
}

type sendChatRequest struct {
	content string
	kind    chatKind
}

type chatKind uint8

const (
	chatKindAuto chatKind = iota
	chatKindMessage
	chatKindCommand
)

// Client is one bot: azalea's Client and the entity behind it.
type Client struct {
	mu   sync.Mutex
	opts Options
	log  *slog.Logger

	account *Account
	worlds  *world.Worlds
	store   *entity.Store
	tabRes  *TabListResource

	state      packetid.State
	inConfig   bool
	tagRefs    tagRefs
	conn       *conn.Conn
	out        *outbox
	inboxMu    sync.Mutex
	inbox      []inboxItem
	done       chan struct{}
	stopOnce   sync.Once
	ticks      *tickSource
	cancel     context.CancelFunc
	closed     bool
	session    uint64
	ended      chan struct{}
	ownTicks   bool
	closedCh   chan struct{}
	connecting bool
	dead       bool

	manual   bool         // frames run only with RunFrame
	wanted   atomic.Bool  // there is something for a frame
	pending  atomic.Int32 // game ticks that are due
	framing  atomic.Bool  // a goroutine is running a frame
	finished atomic.Bool  // the next frame is the last
	over     bool         // the last frame has run; belongs to the one framing

	profile       auth.GameProfile
	clientInfo    common.ClientInformation
	authenticated bool
	signing       *chatSigningSession
	certsPending  bool

	holder      WorldHolder
	worldName   *world.WorldName
	minecraftID core.MinecraftEntityID
	hasID       bool
	viewer      entity.Viewer
	detached    *entity.Entity
	body        *physics.Body
	hasEntity   bool
	fluidOnEyes entity.FluidKind

	gameMode         core.GameMode
	hasGameMode      bool
	gameModeChanged  bool
	previousGameMode core.OptionalGameMode
	ticksConnected   uint64
	hasTicks         bool
	sentSpawn        bool
	inLoadedAdded    bool
	loginAdded       bool
	wasDead          bool
	certsRetryAt     time.Time

	joined          *joinedState
	hitResult       *HitResult // read it through lookingAt
	nextPick        pickInput
	pickPending     bool
	lastSentHotbar  *uint8
	lastEquipment   map[item.EquipmentSlot]item.ItemStack
	leftClickMine   bool
	jumpingOnce     bool
	startUseItem    *useItemQueued
	attackQueued    *world.Entity
	miningQueued    *miningQueued
	mining          *Mining
	disconnectedNow bool

	actions []func()
	msgs    frameMessages
	events  []Event

	tickWaiters   []chan struct{}
	updateWaiters []chan struct{}

	pf *pathfinder.Pathfinder
}

func newClient(opts Options) *Client {
	if opts.Account == nil {
		opts.Account = OfflineAccount("azalea")
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Worlds == nil {
		opts.Worlds = world.NewWorlds()
	}
	if opts.Store == nil {
		opts.Store = entity.NewStore()
	}
	if opts.TabList == nil {
		opts.TabList = NewTabListResource()
	}
	info := common.DefaultClientInformation()
	if opts.ClientInformation != nil {
		info = *opts.ClientInformation
	}
	c := &Client{
		opts:       opts,
		log:        opts.Logger.With("bot", opts.Account.Username()),
		account:    opts.Account,
		worlds:     opts.Worlds,
		store:      opts.Store,
		tabRes:     opts.TabList,
		state:      packetid.Handshake,
		done:       make(chan struct{}),
		ticks:      opts.ticks,
		clientInfo: info,
		profile:    auth.GameProfile{UUID: opts.Account.UUID(), Name: opts.Account.Username()},
		body:       physics.NewPlayer(core.Vec3{}),
		pf:         pathfinder.New(),
	}
	c.holder = WorldHolder{
		Shared:  world.NewWorld(world.WorldName{}, 384, -64, nil),
		Partial: world.NewPartialWorld(8, world.NoEntity),
	}
	c.detached = entity.New(c.profile.UUID, 0, core.Vec3{}, registry.EntityKindPlayer, world.WorldName{})
	c.emit(InitEvent{})
	return c
}

// Account is the account the client joined with.
func (c *Client) Account() *Account { return c.account }

// Logger is the client's logger.
func (c *Client) Logger() *slog.Logger { return c.log }

// Done is closed when the client stops for good.
func (c *Client) Done() <-chan struct{} { return c.done }

func (c *Client) emit(e Event) { c.events = append(c.events, e) }

// pushInbox queues packets for the next frame.
func (c *Client) pushInbox(items ...inboxItem) {
	c.inboxMu.Lock()
	c.inbox = append(c.inbox, items...)
	c.inboxMu.Unlock()
}

func (c *Client) drainInbox() []inboxItem {
	c.inboxMu.Lock()
	items := c.inbox
	c.inbox = nil
	c.inboxMu.Unlock()
	return items
}

// queue runs fn in the next frame's Update, as azalea's messages are read.
func (c *Client) queue(fn func()) {
	c.mu.Lock()
	c.actions = append(c.actions, fn)
	c.mu.Unlock()
	c.signal()
}

// frame is one app update (packets, Update, PostUpdate) followed by ticks
// game ticks, as azalea's tick_app does. What it sent is in the outbox it
// returns, for the caller to flush.
func (c *Client) frame(ticks int) *outbox {
	c.mu.Lock()
	out := c.out
	for _, it := range c.drainInbox() {
		c.handleInbox(it)
	}
	c.update()
	c.postUpdate()
	for range ticks {
		c.gameTick()
	}
	events := c.events
	c.events = nil
	waiters := c.updateWaiters
	c.updateWaiters = nil
	var tickWaiters []chan struct{}
	if ticks > 0 {
		tickWaiters = c.tickWaiters
		c.tickWaiters = nil
	}
	c.mu.Unlock()
	for _, w := range waiters {
		close(w)
	}
	for _, w := range tickWaiters {
		close(w)
	}
	if h := c.opts.Handler; h != nil {
		for _, e := range events {
			h(c, e)
		}
	}
	return out
}

func (c *Client) handleInbox(it inboxItem) {
	if it.session != c.session {
		return
	}
	if it.err != nil {
		if it.fatal {
			if conn.IsStreamError(it.err) {
				c.log.Error("stream error, the connection will end", "err", it.err)
				c.emit(PacketReadErrorEvent{State: c.state, Stream: true, Err: it.err})
			}
			c.dead = true
			return
		}
		c.log.Warn("couldn't read a packet id", "err", it.err)
		c.emit(PacketReadErrorEvent{State: c.state, Err: it.err})
		return
	}
	switch c.state {
	case packetid.Configuration:
		p, err := decodeLenient(config.NewClientbound, packetid.Configuration, it.packet.ID, it.packet.Payload)
		if err != nil {
			c.packetError(it.packet.ID, err)
			return
		}
		c.handleConfig(p)
	case packetid.Play:
		p, err := decodeLenient(game.NewClientbound, packetid.Play, it.packet.ID, it.packet.Payload)
		if c.opts.PacketEvents {
			c.msgs.packetEvents = append(c.msgs.packetEvents, PacketEvent{ID: it.packet.ID, Payload: it.packet.Payload, Packet: p})
		}
		if err != nil {
			c.packetError(it.packet.ID, err)
			return
		}
		c.handleGame(p)
	case packetid.Login:
		p, err := decodeLenient(login.NewClientbound, packetid.Login, it.packet.ID, it.packet.Payload)
		if err != nil {
			c.packetError(it.packet.ID, err)
			return
		}
		c.handleLoginPacket(p)
	default:
		c.log.Warn("packet in an unexpected state", "state", c.state, "id", it.packet.ID)
	}
}

func (c *Client) packetError(id int32, err error) {
	c.log.Error("failed to read packet, skipping it", "state", c.state, "id", id, "err", err)
	c.emit(PacketReadErrorEvent{State: c.state, ID: id, Err: err})
}

func (c *Client) setState(s packetid.State) {
	if c.state == s {
		return
	}
	c.state = s
	c.emit(StateEvent{State: s})
}

func (c *Client) write(state packetid.State, p common.Packet) {
	payload, err := common.Marshal(p)
	if err != nil {
		c.log.Error("failed to encode packet", "packet", p, "err", err)
		return
	}
	if c.out != nil {
		c.out.push(conn.Packet{ID: p.ID(), Payload: payload}.AppendRaw(nil))
	}
	if c.opts.OnSend != nil {
		c.opts.OnSend(state, p)
	}
	if c.opts.EmitSent {
		c.emit(SentPacketEvent{State: state, Packet: p})
	}
}

// sendGame is SendGamePacketEvent: dropped unless the client is in game.
func (c *Client) sendGame(p game.ServerboundPacket) {
	if c.joined == nil {
		c.log.Error("tried to send a game packet while not in game state", "packet", p)
		return
	}
	c.write(packetid.Play, p)
}

// sendConfig is SendConfigPacketEvent: dropped unless the client is
// configuring.
func (c *Client) sendConfig(p config.ServerboundPacket) {
	if !c.inConfig {
		c.log.Error("tried to send a config packet while not in config state", "packet", p)
		return
	}
	c.write(packetid.Configuration, p)
}

func (c *Client) sendLogin(p login.ServerboundPacket) { c.write(packetid.Login, p) }

func (c *Client) env() physics.Env {
	env := physics.Env{World: c.holder.Shared}
	if c.store.AnyCollidable() {
		env.Colliders = c.colliders
	}
	return env
}

// colliders is azalea's get_entity_collisions: boats and shulkers near the
// moving body.
func (c *Client) colliders(area core.AABB) []core.AABB {
	var out []core.AABB
	c.forEntitiesNear(area, func(h world.Entity, e *entity.Entity) {
		if h == c.viewer.Self || !e.Collidable() {
			return
		}
		if area.Intersects(e.Physics.BoundingBox) {
			out = append(out, e.Physics.BoundingBox)
		}
	})
	return out
}

// forEntitiesNear is for_entities_in_chunks_colliding_with: every entity in
// the chunks that area, widened by two blocks, touches.
func (c *Client) forEntitiesNear(area core.AABB, fn func(world.Entity, *entity.Entity)) {
	w := c.holder.Shared
	minChunk := area.Min.Sub(core.Vec3{X: 2, Y: 4, Z: 2}).ChunkPos()
	maxChunk := area.Max.Add(core.Vec3{X: 2, Z: 2}).ChunkPos()
	for x := minChunk.X; x <= maxChunk.X; x++ {
		for z := minChunk.Z; z <= maxChunk.Z; z++ {
			w.ForEachEntityInChunk(core.ChunkPos{X: x, Z: z}, func(h world.Entity) {
				c.store.View(h, func(e *entity.Entity) { fn(h, e) })
			})
		}
	}
}

// selfUpdate runs fn on the client's own entity record: the stored one
// once logged in, the detached one before.
func (c *Client) selfUpdate(fn func(*entity.Entity)) {
	if c.viewer.Self != world.NoEntity && c.store.Update(c.viewer.Self, fn) {
		return
	}
	fn(c.detached)
}

func (c *Client) selfView(fn func(*entity.Entity)) {
	if c.viewer.Self != world.NoEntity && c.store.View(c.viewer.Self, fn) {
		return
	}
	fn(c.detached)
}

// pushSelf copies the body, which the client's systems move, into its
// stored entity, which other clients and queries read.
func (c *Client) pushSelf() {
	if !c.hasEntity || c.viewer.Self == world.NoEntity {
		return
	}
	b := c.body
	c.store.Update(c.viewer.Self, func(e *entity.Entity) {
		codec := e.Physics.VecDeltaCodec
		e.Physics = entity.Physics{
			Velocity:                 b.Physics.Velocity,
			VecDeltaCodec:            codec,
			OldPosition:              b.Physics.OldPosition,
			XAcceleration:            b.Physics.XAcceleration,
			YAcceleration:            b.Physics.YAcceleration,
			ZAcceleration:            b.Physics.ZAcceleration,
			OnGround:                 b.Physics.OnGround,
			LastOnGround:             b.Physics.LastOnGround,
			NoJumpDelay:              b.Physics.NoJumpDelay,
			BoundingBox:              b.Physics.BoundingBox,
			HasImpulse:               b.Physics.HasImpulse,
			HorizontalCollision:      b.Physics.HorizontalCollision,
			MinorHorizontalCollision: b.Physics.MinorHorizontalCollision,
			VerticalCollision:        b.Physics.VerticalCollision,
			WaterFluidHeight:         b.Physics.WaterFluidHeight,
			LavaFluidHeight:          b.Physics.LavaFluidHeight,
			WasTouchingWater:         b.Physics.WasTouchingWater,
			FallDistance:             b.Physics.FallDistance,
			RemainingFireTicks:       b.Physics.RemainingFireTicks,
		}
		e.Position = b.Position
		e.UpdateChunkPos(c.holder.Shared)
		e.LastSentPosition = b.LastSentPosition
		e.Look = b.Look
		e.Dimensions = entity.Dimensions{Width: b.Dimensions.Width, Height: b.Dimensions.Height, EyeHeight: b.Dimensions.EyeHeight, Fixed: b.Dimensions.Fixed}
		e.Jumping = b.Jumping
		e.OnClimbable = b.OnClimbable
		e.InLoadedChunk = b.InLoadedChunk
		e.FluidOnEyes = c.fluidOnEyes
		if p := b.Player; p != nil {
			e.Crouching = p.Crouching
			e.Metadata.AsEntity().Pose = p.Pose
		}
	})
}

// pullSelf takes what a packet changed on the stored entity back into the
// body.
func (c *Client) pullSelf() {
	if !c.hasEntity || c.viewer.Self == world.NoEntity {
		return
	}
	b := c.body
	c.store.View(c.viewer.Self, func(e *entity.Entity) {
		b.Position = e.Position
		b.Look = e.Look
		b.Physics.Velocity = e.Physics.Velocity
		b.Physics.OldPosition = e.Physics.OldPosition
		b.Physics.OnGround = e.Physics.OnGround
		b.Physics.LastOnGround = e.Physics.LastOnGround
		b.Physics.BoundingBox = e.Physics.BoundingBox
	})
}

// updateEntity applies a packet's change to an entity the client knows by
// id, going through its own entity record when the id is its own.
func (c *Client) updateEntity(id core.MinecraftEntityID, fn func(*entity.Entity)) bool {
	if c.viewer.World == nil || c.joined == nil {
		return false
	}
	self := c.hasID && id == c.minecraftID && c.hasEntity
	if self {
		c.pushSelf()
	}
	applied := c.viewer.Update(id, fn)
	if self && applied {
		c.pullSelf()
	}
	return applied
}

// setAttributeModifier puts a modifier on one of the client's attributes,
// on the stored entity and on the body, or takes it off when remove is set.
func (c *Client) setAttributeModifier(attr registry.Attribute, m item.AttributeModifier, remove bool) {
	c.selfUpdate(func(e *entity.Entity) {
		inst, ok := e.Attributes.Get(attr)
		if !ok {
			return
		}
		if remove {
			inst.Remove(m.ID)
		} else {
			inst.Remove(m.ID)
			inst.Insert(m)
		}
	})
	if inst, ok := c.body.Attributes.Get(attr); ok {
		pm := physics.AttributeModifier{ID: m.ID.String(), Amount: m.Amount, Operation: m.Operation}
		inst.Remove(pm.ID)
		if !remove {
			inst.Insert(pm)
		}
	}
}

func (c *Client) heldItem() item.ItemStack {
	if c.joined == nil {
		return item.ItemStack{}
	}
	return c.joined.inventory.HeldItem()
}
