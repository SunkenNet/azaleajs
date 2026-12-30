package client

import (
	"context"
	"maps"
	"math"
	"slices"

	"azaleajs/internal/auth"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/inventory"
	"azaleajs/internal/item"
	"azaleajs/internal/physics"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry/data"
	"azaleajs/internal/world"
)

// message writes to the messages the next frame's Update reads, as
// azalea's write_message does.
func (c *Client) message(fn func(m *frameMessages)) {
	c.mu.Lock()
	fn(&c.msgs)
	c.mu.Unlock()
	c.signal()
}

// locked is fn's answer under the client's lock.
func locked[T any](c *Client, fn func() T) T {
	c.mu.Lock()
	defer c.mu.Unlock()
	return fn()
}

// ifJoined is fn's answer under the client's lock, or false before the
// client joined.
func ifJoined[T any](c *Client, fn func(j *joinedState) T) (T, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.joined == nil {
		var zero T
		return zero, false
	}
	return fn(c.joined), true
}

func (c *Client) sendChat(content string, kind chatKind) {
	c.message(func(m *frameMessages) { m.sendChat = append(m.sendChat, sendChatRequest{content, kind}) })
}

// Chat sends a chat message, or a command when it starts with "/".
func (c *Client) Chat(content string) { c.sendChat(content, chatKindAuto) }

// WriteChatPacket sends a chat message as it is, even one starting with
// "/".
func (c *Client) WriteChatPacket(message string) { c.sendChat(message, chatKindMessage) }

// WriteCommandPacket sends a command, without its leading "/".
func (c *Client) WriteCommandPacket(command string) { c.sendChat(command, chatKindCommand) }

// WritePacket sends a game packet.
func (c *Client) WritePacket(p game.ServerboundPacket) {
	c.queue(func() { c.sendGame(p) })
}

// Walk starts walking in a direction, or stops with WalkNone.
func (c *Client) Walk(d physics.WalkDirection) {
	c.queue(func() { c.body.Walk(d) })
}

// Sprint starts sprinting in a direction.
func (c *Client) Sprint(d physics.SprintDirection) {
	c.queue(func() { c.body.Sprint(d) })
}

// Jump jumps once.
func (c *Client) Jump() { c.queue(c.jumpOnce) }

func (c *Client) jumpOnce() {
	if c.hasEntity {
		c.body.Jumping = true
		c.jumpingOnce = true
	}
}

// LookAt turns the client to look at a position.
func (c *Client) LookAt(pos core.Vec3) {
	c.queue(func() { c.lookAt(pos) })
}

func (c *Client) lookAt(pos core.Vec3) {
	if c.hasEntity {
		eye := c.body.Position.Up(float64(c.body.Dimensions.EyeHeight))
		c.body.Look = c.body.Look.Update(DirectionLookingAt(eye, pos))
	}
}

// DirectionLookingAt is the direction from current that looks at target.
func DirectionLookingAt(current, target core.Vec3) core.LookDirection {
	d := target.Sub(current)
	yRot := (math.Pi - math.Atan2(-d.X, -d.Z)) * (180 / math.Pi)
	ground := math.Sqrt(d.X*d.X + d.Z*d.Z)
	xRot := math.Atan2(d.Y, ground) * -(180 / math.Pi)
	return core.NewLookDirection(float32(yRot), float32(xRot))
}

// SetJumping holds or releases the jump key.
func (c *Client) SetJumping(jumping bool) { c.withLock(func() { c.body.Jumping = jumping }) }

// Jumping reports the jump key held.
func (c *Client) Jumping() bool { return locked(c, func() bool { return c.body.Jumping }) }

// SetCrouching holds or releases the sneak key.
func (c *Client) SetCrouching(crouching bool) { c.withLock(func() { c.body.SetCrouching(crouching) }) }

// Crouching reports the sneak key held.
func (c *Client) Crouching() bool {
	return locked(c, func() bool { return c.body.Player.Movement.TryingToCrouch })
}

// SetDirection turns the client.
func (c *Client) SetDirection(yRot, xRot float32) {
	c.withLock(func() { c.body.Look = c.body.Look.Update(core.NewLookDirection(yRot, xRot)) })
}

// Direction is where the client looks.
func (c *Client) Direction() core.LookDirection {
	return locked(c, func() core.LookDirection { return c.body.Look })
}

// MovementState is the keys the client holds.
func (c *Client) MovementState() physics.MovementState {
	return locked(c, func() physics.MovementState { return c.body.Player.Movement })
}

// Attack attacks an entity in the next tick.
func (c *Client) Attack(target world.Entity) {
	c.message(func(m *frameMessages) { m.attacks = append(m.attacks, target) })
}

// HitResult is what the client looks at, as of the last update.
func (c *Client) HitResult() (HitResult, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	hit := c.lookingAt()
	if hit == nil {
		return HitResult{}, false
	}
	return *hit, true
}

// BlockInteract right-clicks a block, even one not looked at.
func (c *Client) BlockInteract(pos core.BlockPos) {
	c.message(func(m *frameMessages) {
		m.startUseItem = append(m.startUseItem, useItemQueued{hand: game.InteractionHandMainHand, forceBlock: &pos})
	})
}

// EntityInteract right-clicks an entity.
func (c *Client) EntityInteract(target world.Entity) {
	c.withLock(func() { c.entityInteract(target, nil) })
}

// StartUseItem right-clicks with the held item at what is looked at.
func (c *Client) StartUseItem() {
	c.message(func(m *frameMessages) {
		m.startUseItem = append(m.startUseItem, useItemQueued{hand: game.InteractionHandMainHand})
	})
}

func cloneMenu(m *inventory.Menu) *inventory.Menu {
	if m == nil {
		return nil
	}
	out := *m
	out.Slots = slices.Clone(m.Slots)
	return &out
}

// Menu is a copy of the open menu: the container's, or the inventory's.
func (c *Client) Menu() (*inventory.Menu, bool) {
	return ifJoined(c, func(j *joinedState) *inventory.Menu { return cloneMenu(j.inventory.Menu()) })
}

// InventoryMenu is a copy of the player's own inventory menu.
func (c *Client) InventoryMenu() (*inventory.Menu, bool) {
	return ifJoined(c, func(j *joinedState) *inventory.Menu { return cloneMenu(j.inventory.InventoryMenu) })
}

// ViewInventory runs fn with the client's inventory, which it must not keep
// or change.
func (c *Client) ViewInventory(fn func(*inventory.Inventory)) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.joined == nil {
		return false
	}
	fn(c.joined.inventory)
	return true
}

// SelectedHotbarSlot is the selected hotbar slot, 0 to 8.
func (c *Client) SelectedHotbarSlot() (uint8, bool) {
	return ifJoined(c, func(j *joinedState) uint8 { return j.inventory.SelectedHotbarSlot })
}

// SetSelectedHotbarSlot selects a hotbar slot; the server is told in the
// next tick. It panics for a slot past 8, as azalea does.
func (c *Client) SetSelectedHotbarSlot(slot uint8) {
	if slot >= 9 {
		panic("hotbar slot index must be in the range 0..=8")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.joined != nil {
		c.joined.inventory.SelectedHotbarSlot = slot
	}
}

// HeldItem is the item in the selected hotbar slot.
func (c *Client) HeldItem() (item.ItemStack, bool) {
	return ifJoined(c, func(j *joinedState) item.ItemStack { return j.inventory.HeldItem() })
}

// ContainerClick clicks in the open container and tells the server.
func (c *Client) ContainerClick(windowID int32, op inventory.ClickOperation) {
	c.withLock(func() { c.containerClick(windowID, op) })
	c.flushLater()
}

// CloseContainer closes the open container.
func (c *Client) CloseContainer(windowID int32) {
	c.withLock(func() { c.closeContainer(windowID) })
	c.flushLater()
}

// SwingArm swings the main hand.
func (c *Client) SwingArm() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.joined != nil {
		c.swingArm()
	}
}

// StartMining starts mining a block, even one not looked at.
func (c *Client) StartMining(pos core.BlockPos) { c.StartMiningBlock(pos, true) }

// StopMining stops mining.
func (c *Client) StopMining() {
	c.message(func(m *frameMessages) { m.stopMining++ })
}

// IsMining reports a block being mined.
func (c *Client) IsMining() bool { return locked(c, func() bool { return c.mining != nil }) }

// MiningTarget is the block being mined.
func (c *Client) MiningTarget() (Mining, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.mining == nil {
		return Mining{}, false
	}
	return *c.mining, true
}

// LeftClickMine holds or releases the attack key, mining what is looked at.
func (c *Client) LeftClickMine(enabled bool) { c.withLock(func() { c.leftClickMine = enabled }) }

// Mine mines a block and waits until mining stopped.
func (c *Client) Mine(ctx context.Context, pos core.BlockPos) error {
	c.StartMining(pos)
	if err := c.WaitUpdates(ctx, 1); err != nil {
		return err
	}
	for c.IsMining() {
		if err := c.WaitTicks(ctx, 1); err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) wait(ctx context.Context, n int, ticks bool) error {
	for range n {
		ch := make(chan struct{})
		c.mu.Lock()
		if ticks {
			c.tickWaiters = append(c.tickWaiters, ch)
		} else {
			c.updateWaiters = append(c.updateWaiters, ch)
		}
		c.mu.Unlock()
		if !ticks {
			c.signal()
		}
		select {
		case <-ch:
		case <-c.done:
			return ErrClosed
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// WaitTicks waits for n game ticks.
func (c *Client) WaitTicks(ctx context.Context, n int) error { return c.wait(ctx, n, true) }

// WaitUpdates waits for n frames.
func (c *Client) WaitUpdates(ctx context.Context, n int) error { return c.wait(ctx, n, false) }

// State is the connection's protocol state.
func (c *Client) State() packetid.State { return locked(c, func() packetid.State { return c.state }) }

// LoggedIn reports the login packet received.
func (c *Client) LoggedIn() bool { return locked(c, func() bool { return c.worldName != nil }) }

// Joined reports the client in the play state.
func (c *Client) Joined() bool { return locked(c, func() bool { return c.joined != nil }) }

// Username is the account's username.
func (c *Client) Username() string { return c.account.Username() }

// UUID is the player's UUID: the one the server gave, once logged in.
func (c *Client) UUID() core.UUID { return c.Profile().UUID }

// Profile is the game profile the server gave at login.
func (c *Client) Profile() auth.GameProfile {
	return locked(c, func() auth.GameProfile { return c.profile })
}

// ServerUsername is the name the server gave the player.
func (c *Client) ServerUsername() string { return c.Profile().Name }

// TabList is a copy of the player list.
func (c *Client) TabList() map[core.UUID]PlayerInfo {
	tabList, _ := ifJoined(c, func(j *joinedState) map[core.UUID]PlayerInfo { return maps.Clone(j.tabList) })
	return tabList
}

// ViewTabList runs fn with the players in the tab list, which it must not
// change or keep, and with a number that is another one after every change
// of who is in it, and for every client. The client is locked meanwhile, so
// fn may view entities but not ask the client for anything.
func (c *Client) ViewTabList(fn func(players map[core.UUID]PlayerInfo, version uint64)) {
	c.withLock(func() {
		if c.joined == nil {
			fn(nil, 0)
			return
		}
		fn(c.joined.tabList, c.joined.tabVersion)
	})
}

// PlayerUUIDByUsername finds a player in the tab list.
func (c *Client) PlayerUUIDByUsername(username string) (core.UUID, bool) {
	for id, info := range c.TabList() {
		if info.Profile.Name == username {
			return id, true
		}
	}
	return core.UUID{}, false
}

// Entity is the client's own entity, once logged in.
func (c *Client) Entity() (world.Entity, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.hasEntity {
		return world.NoEntity, false
	}
	return c.viewer.Self, true
}

// MinecraftID is the server's id for the client's entity.
func (c *Client) MinecraftID() (core.MinecraftEntityID, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.minecraftID, c.hasID
}

// SelfView is what a client knows of itself at one moment. What it points
// to belongs to the client: ViewState's fn must not keep it.
type SelfView struct {
	Body        *physics.Body
	Entity      *entity.Entity
	WorldName   *world.WorldName // nil when unknown
	Experience  *Experience      // nil before the client joined
	HeldSlot    uint8            // the selected hotbar slot, once joined
	MinecraftID core.MinecraftEntityID
	HasID       bool
	GameMode    core.GameMode
	HasGameMode bool
}

// ViewState runs fn with the client's own state, or returns false when it
// has no entity.
func (c *Client) ViewState(fn func(SelfView)) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.hasEntity {
		return false
	}
	view := SelfView{
		Body:        c.body,
		WorldName:   c.worldName,
		MinecraftID: c.minecraftID,
		HasID:       c.hasID,
		GameMode:    c.gameMode,
		HasGameMode: c.hasGameMode,
	}
	if c.joined != nil {
		view.Experience = &c.joined.experience
		view.HeldSlot = c.joined.inventory.SelectedHotbarSlot
	}
	c.selfView(func(e *entity.Entity) {
		view.Entity = e
		fn(view)
	})
	return true
}

// ViewSelf runs fn with the client's own entity, which it must not keep.
func (c *Client) ViewSelf(fn func(*entity.Entity)) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.hasEntity {
		return false
	}
	c.selfView(fn)
	return true
}

// ViewBody runs fn with the client's physics state, which it must not keep.
func (c *Client) ViewBody(fn func(*physics.Body)) { c.withLock(func() { fn(c.body) }) }

// ViewEntity runs fn with an entity the client can see.
func (c *Client) ViewEntity(h world.Entity, fn func(*entity.Entity)) bool {
	return c.store.View(h, fn)
}

// Store is the entity store the client shares with its swarm.
func (c *Client) Store() *entity.Store { return c.store }

// EntityByMinecraftID finds an entity by the server's id for it, as this
// client knows it.
func (c *Client) EntityByMinecraftID(id core.MinecraftEntityID) (world.Entity, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.joined == nil {
		return world.NoEntity, false
	}
	return c.joined.ids.Get(id)
}

// Position is the client's position.
func (c *Client) Position() core.Vec3 { return locked(c, func() core.Vec3 { return c.body.Position }) }

// EyePosition is where the client looks from.
func (c *Client) EyePosition() core.Vec3 {
	return locked(c, func() core.Vec3 { return c.body.Position.Up(float64(c.body.Dimensions.EyeHeight)) })
}

// Health is the player's health.
func (c *Client) Health() (float32, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var h float32
	var ok bool
	c.selfView(func(e *entity.Entity) { h, ok = e.Health() })
	return h, ok
}

// Hunger is the player's food and saturation.
func (c *Client) Hunger() (physics.Hunger, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.body.Player.Hunger == nil {
		return physics.Hunger{}, false
	}
	return *c.body.Player.Hunger, true
}

// Experience is the player's experience.
func (c *Client) Experience() (Experience, bool) {
	return ifJoined(c, func(j *joinedState) Experience { return j.experience })
}

// GameMode is the player's game mode.
func (c *Client) GameMode() (core.GameMode, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gameMode, c.hasGameMode
}

// Dead reports the player dead.
func (c *Client) Dead() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	var dead bool
	c.selfView(func(e *entity.Entity) { dead = e.Dead })
	return dead
}

// TicksConnected counts the game ticks since the login packet.
func (c *Client) TicksConnected() uint64 { return locked(c, func() uint64 { return c.ticksConnected }) }

// World is the world the client is in.
func (c *Client) World() *world.World {
	return locked(c, func() *world.World { return c.holder.Shared })
}

// WorldName is the name of the world the client is in, once logged in.
func (c *Client) WorldName() (world.WorldName, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.worldName == nil {
		return world.WorldName{}, false
	}
	return *c.worldName, true
}

// ViewPartialWorld runs fn with the part of the world the client loaded.
func (c *Client) ViewPartialWorld(fn func(*world.PartialWorld)) {
	c.withLock(func() { fn(c.holder.Partial) })
}

// WithRegistryHolder runs fn with the registries the server sent.
func (c *Client) WithRegistryHolder(fn func(*data.RegistryHolder)) {
	fn(c.World().Registries())
}

// PredictionSeq starts predicting a block change and returns its sequence
// number, as BlockStatePredictionHandler::start_predicting.
func (c *Client) PredictionSeq() (uint32, bool) {
	return ifJoined(c, func(j *joinedState) uint32 { return j.prediction.StartPredicting() })
}

// InConfig reports the client in the configuration state.
func (c *Client) InConfig() bool { return locked(c, func() bool { return c.inConfig }) }
