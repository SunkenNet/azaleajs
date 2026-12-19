package client

import (
	"context"
	"crypto/rand"
	"strings"
	"time"

	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/item"
	"azaleajs/internal/physics"
	"azaleajs/internal/protocol/packets/config"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/protocol/packets/login"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

func newUUIDv4() core.UUID {
	var id core.UUID
	rand.Read(id[:])
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	return id
}

// update is azalea's Update schedule, after the packets of the frame have
// been handled.
func (c *Client) update() {
	c.pf.Update(pathBot{c})
	actions := c.actions
	c.actions = nil
	for _, a := range actions {
		a()
	}
	c.handleChunks()
	c.applyBlockUpdates()
	if c.hasEntity {
		physics.Update(c.env(), c.body)
	}
	c.deathEventOn0Health()
	c.handleAttackEvents()
	c.autoRespawn()
	c.performRespawn()
	c.updateAttributesForGameMode()
	c.handleStartUseItemEvents()
	c.updateHitResult()
	c.handleMiningEvents()
	c.requestCertsIfNeeded()
	c.handleSendChat()
	c.acceptResourcePacks()
	c.replyToCustomQueries()
	c.listeners()
	c.pushSelf()
}

func (c *Client) handleChunks() {
	m := &c.msgs
	if c.joined != nil {
		for range m.chunkBatchStarts {
			c.joined.chunkBatch.startTime = time.Now()
		}
	}
	for _, p := range m.chunks {
		pos := core.ChunkPos{X: p.X, Z: p.Z}
		heightmaps := make([]world.HeightmapData, len(p.ChunkData.Heightmaps))
		for i, h := range p.ChunkData.Heightmaps {
			heightmaps[i] = world.HeightmapData{Kind: h.Kind, Data: h.Data}
		}
		d := world.ChunkData{Heightmaps: heightmaps, Buffer: p.ChunkData.Buffer}
		storage := c.holder.Shared.Chunks
		if err := c.holder.Partial.Chunks.ReceiveChunk(pos, d, storage, c.biomeStrategy()); err != nil {
			c.log.Error("couldn't set chunk data", "pos", pos, "height", storage.Height(), "err", err)
		}
		c.emit(ReceiveChunkEvent{Pos: pos})
	}
	if c.joined != nil {
		for _, size := range m.chunkBatchFinishes {
			c.joined.chunkBatch.batchFinished(size)
			c.sendGame(&game.ServerboundChunkBatchReceived{DesiredChunksPerTick: c.joined.chunkBatch.desiredChunksPerTick()})
		}
	}
}

func (c *Client) biomeStrategy() world.Strategy {
	regs := c.holder.Shared.Registries()
	if r, ok := regs.Extra[core.MinecraftID("worldgen/biome")]; ok && r != nil {
		return world.BiomeStrategy(r.Len())
	}
	return world.BiomeStrategy(0)
}

func (c *Client) applyBlockUpdates() {
	if c.joined == nil {
		return
	}
	for _, u := range c.joined.queuedUpdates {
		if !c.joined.prediction.updateKnownServerState(u.pos, u.state) {
			c.holder.Shared.SetBlockState(u.pos, u.state)
		}
	}
	c.joined.queuedUpdates = nil
}

func (c *Client) deathEventOn0Health() {
	if !c.msgs.healthChanged {
		return
	}
	var health float32
	var ok bool
	c.selfView(func(e *entity.Entity) { health, ok = e.Health() })
	if ok && health == 0 {
		c.msgs.deaths = append(c.msgs.deaths, nil)
	}
}

func (c *Client) handleAttackEvents() {
	for _, target := range c.msgs.attacks {
		c.attackQueued = &target
	}
}

func (c *Client) autoRespawn() {
	if c.opts.DisableAutoRespawn {
		return
	}
	c.msgs.respawns += len(c.msgs.deaths)
}

func (c *Client) performRespawn() {
	for range c.msgs.respawns {
		c.sendGame(&game.ServerboundClientCommand{Action: game.ClientCommandActionPerformRespawn})
	}
}

func (c *Client) updateAttributesForGameMode() {
	if !c.gameModeChanged || !c.hasEntity {
		return
	}
	c.gameModeChanged = false
	creative := c.gameMode == core.Creative
	c.setAttributeModifier(registry.AttributeBlockInteractionRange, entity.CreativeBlockInteractionRangeModifier(), !creative)
	c.setAttributeModifier(registry.AttributeEntityInteractionRange, entity.CreativeEntityInteractionRangeModifier(), !creative)
}

func (c *Client) handleStartUseItemEvents() {
	for _, e := range c.msgs.startUseItem {
		c.startUseItem = &e
	}
}

func (c *Client) handleMiningEvents() {
	for _, e := range c.msgs.startMining {
		c.handleStartMiningBlockEvent(e)
	}
	for range c.msgs.stopMining {
		c.handleStopMiningBlockEvent()
	}
}

func (c *Client) handleSendChat() {
	for _, e := range c.msgs.sendChat {
		content, command := e.content, e.kind == chatKindCommand
		if e.kind == chatKindAuto {
			content, command = strings.CutPrefix(e.content, "/")
		}
		c.sendChatKind(content, command)
	}
}

// requestCertsIfNeeded is azalea's chat signing: an authenticated client
// in game fetches its profile key pair and sends the server a chat session.
func (c *Client) requestCertsIfNeeded() {
	if c.joined == nil || !c.authenticated || c.certsPending {
		return
	}
	certs := c.account.Certs()
	refresh := certs == nil || c.signing == nil || time.Now().After(certs.ExpiresAt)
	if !refresh || c.account.AccessToken() == "" || time.Now().Before(c.certsRetryAt) {
		return
	}
	c.certsPending = true
	go func() {
		got, err := c.account.fetchCertificates(context.Background())
		c.queue(func() {
			c.certsPending = false
			if err != nil {
				c.log.Error("error requesting certs, retrying in an hour", "err", err)
				c.certsRetryAt = time.Now().Add(time.Hour)
				return
			}
			c.account.SetCerts(&got)
			if c.joined == nil {
				return
			}
			session := newUUIDv4()
			c.sendGame(&game.ServerboundChatSessionUpdate{ChatSession: game.RemoteChatSessionData{
				SessionID: session,
				ProfilePublicKey: game.ProfilePublicKeyData{
					ExpiresAt:    uint64(got.ExpiresAt.UnixMilli()),
					Key:          got.PublicKeyDER,
					KeySignature: got.SignatureV2,
				},
			}})
			c.signing = &chatSigningSession{sessionID: session}
		})
	}()
}

func (c *Client) acceptResourcePacks() {
	for _, e := range c.msgs.resourcePacks {
		c.emit(e)
		if c.opts.DisableAcceptResourcePacks {
			continue
		}
		if c.inConfig {
			c.sendConfig(&config.ServerboundResourcePack{UUID: e.UUID, Action: config.ResourcePackActionAccepted})
			c.sendConfig(&config.ServerboundResourcePack{UUID: e.UUID, Action: config.ResourcePackActionSuccessfullyLoaded})
		} else {
			c.sendGame(&game.ServerboundResourcePack{UUID: e.UUID, Action: game.ResourcePackActionAccepted})
			c.sendGame(&game.ServerboundResourcePack{UUID: e.UUID, Action: game.ResourcePackActionSuccessfullyLoaded})
		}
	}
}

func (c *Client) replyToCustomQueries() {
	for _, id := range c.msgs.customQueries {
		c.sendLogin(&login.ServerboundCustomQueryAnswer{TransactionID: id})
	}
}

// listeners are the azalea crate's event listeners.
func (c *Client) listeners() {
	if c.loginAdded {
		c.loginAdded = false
		c.sentSpawn = false
		c.emit(LoginEvent{})
	}
	if c.inLoadedAdded {
		c.inLoadedAdded = false
		if !c.sentSpawn {
			c.sentSpawn = true
			c.emit(SpawnEvent{})
		}
	}
	for _, e := range c.msgs.packetEvents {
		c.emit(e)
	}
	for _, p := range c.msgs.chats {
		c.emit(ChatEvent{Packet: p})
	}
	for _, p := range c.msgs.deaths {
		c.emit(DeathEvent{Packet: p})
	}
	var dead bool
	c.selfView(func(e *entity.Entity) { dead = e.Dead })
	if dead && !c.wasDead {
		c.emit(DeathEvent{})
	}
	c.wasDead = dead
}

// postUpdate is azalea's PostUpdate: disconnecting.
func (c *Client) postUpdate() {
	reqs := c.msgs.disconnects
	if c.dead && !c.disconnectedNow && len(reqs) == 0 {
		reqs = append(reqs, disconnectRequest{})
	}
	for _, r := range reqs {
		c.disconnectNow(r.reason)
	}
	c.msgs = frameMessages{}
}

// disconnectNow is remove_components_from_disconnected_players.
func (c *Client) disconnectNow(reason chat.FormattedText) {
	if reason != nil {
		c.log.Info("disconnected", "reason", plain(reason))
	} else {
		c.log.Info("disconnected")
	}
	c.emit(DisconnectEvent{Reason: reason})
	if c.disconnectedNow {
		return
	}
	c.disconnectedNow = true
	c.removeJoined()
	c.removeEntityBundle()
	c.resetWorldHolder()
	c.inConfig = false
	c.body.InLoadedChunk = false
	c.body.ClientLoaded = false
	c.signing = nil
	c.authenticated = false
	c.hasTicks = false
	c.ticksConnected = 0
	c.selfUpdate(func(e *entity.Entity) {
		e.Metadata = entity.NewMetadata(e.Kind)
		e.Dead = false
	})
	c.closeConn()
}

// gameTick is azalea's GameTick schedule in its system order.
func (c *Client) gameTick() {
	env := c.env()
	b := c.body
	if c.hasEntity {
		was := b.InLoadedChunk
		c.sendPhysics(physics.LoadedStage(env, b))
		if !was && b.InLoadedChunk {
			c.inLoadedAdded = true
		}
		c.updateFluidOnEyes()
	}
	if c.hasTicks && c.worldName != nil {
		c.ticksConnected++
	}
	if c.joined != nil && c.hasEntity {
		c.updateMiningComponent()
		c.handleAutoMine()
		c.handleMiningQueued()
		c.ensureHasSentCarriedItem()
		c.decrementMineDelay()
		c.continueMiningBlock()
		c.handleStartUseItemQueued()
		c.collectEquipmentChanges()
	} else if c.joined != nil {
		c.ensureHasSentCarriedItem()
	}
	if c.joined != nil {
		c.joined.ticksSinceLastAttack++
	}
	if c.hasEntity {
		c.updateCanGlide()
		c.sendPhysics(physics.MovementStage(env, b))
	}
	c.pf.Tick(pathBot{c})
	if c.worldName != nil {
		c.emit(TickEvent{})
	}
	if c.hasEntity && c.jumpingOnce && b.Jumping {
		c.jumpingOnce = false
		b.Jumping = false
	}
	if c.joined != nil && c.hasEntity {
		c.joined.attackStrengthScale = attackStrengthScale(c.joined.ticksSinceLastAttack, c.attackSpeed(), 0.5)
		c.handleAttackQueued()
	}
	if c.hasEntity {
		c.sendPhysics(physics.PoseStage(env, b))
	}
	if c.worldName != nil && c.joined != nil {
		c.sendGame(&game.ServerboundClientTickEnd{})
	}
	c.pushSelf()
}

// updateFluidOnEyes is update_fluid_on_eyes for the client's own body.
func (c *Client) updateFluidOnEyes() {
	b := c.body
	eyeY := b.Position.Y + float64(b.Dimensions.EyeHeight) - 0.1111111119389534
	pos := b.Position.WithY(eyeY).BlockPos()
	fluid, _ := c.holder.Shared.GetFluidState(pos)
	cutoff := float64(float32(pos.Y) + float32(fluid.Amount)/9)
	if cutoff > eyeY {
		c.fluidOnEyes = entity.FluidKindOf(fluid.Kind)
	} else {
		c.fluidOnEyes = entity.FluidEmpty
	}
}

func (c *Client) sendPhysics(packets []physics.Packet) {
	for _, p := range packets {
		switch p := p.(type) {
		case physics.PlayerLoadedPacket:
			c.sendGame(&game.ServerboundPlayerLoaded{})
		case physics.PlayerInputPacket:
			in := p.Input
			c.sendGame(&game.ServerboundPlayerInput{Forward: in.Forward, Backward: in.Backward, Left: in.Left, Right: in.Right, Jump: in.Jump, Shift: in.Shift, Sprint: in.Sprint})
		case physics.PlayerCommandPacket:
			action := game.PlayerCommandActionStartSprinting
			switch p.Action {
			case physics.StopSprinting:
				action = game.PlayerCommandActionStopSprinting
			case physics.StartFallFlying:
				action = game.PlayerCommandActionStartFallFlying
			}
			c.sendGame(&game.ServerboundPlayerCommand{EntityID: c.minecraftID, Action: action})
		case physics.MovePlayerPacket:
			switch p.Kind {
			case physics.MovePosRot:
				c.sendGame(&game.ServerboundMovePlayerPosRot{Pos: p.Pos, LookDirection: p.Look, Flags: p.Flags})
			case physics.MovePos:
				c.sendGame(&game.ServerboundMovePlayerPos{Pos: p.Pos, Flags: p.Flags})
			case physics.MoveRot:
				c.sendGame(&game.ServerboundMovePlayerRot{LookDirection: p.Look, Flags: p.Flags})
			case physics.MoveStatusOnly:
				c.sendGame(&game.ServerboundMovePlayerStatusOnly{Flags: p.Flags})
			}
		}
	}
}

// updateCanGlide is the equipment half of can_start_fall_flying
// (LivingEntity.canGlide), which physics reads as Player.CanGlide.
func (c *Client) updateCanGlide() {
	p := c.body.Player
	if p == nil {
		return
	}
	p.CanGlide = false
	if c.joined == nil {
		return
	}
	for _, slot := range item.EquipmentSlots {
		stack, ok := c.joined.inventory.Equipment(slot)
		if !ok || stack.IsEmpty() {
			continue
		}
		if _, ok := item.GetComponent[item.Glider](stack); !ok {
			continue
		}
		if eq, ok := item.GetComponent[item.Equippable](stack); !ok || eq.Slot != slot {
			continue
		}
		if nextDamageWillBreak(stack) {
			continue
		}
		p.CanGlide = true
		return
	}
}

// nextDamageWillBreak is ItemStack.nextDamageWillBreak.
func nextDamageWillBreak(s item.ItemStack) bool {
	maxDamage, ok := item.GetComponent[item.MaxDamage](s)
	if !ok {
		return false
	}
	damage, ok := item.GetComponent[item.Damage](s)
	if !ok {
		return false
	}
	if _, ok := item.GetComponent[item.Unbreakable](s); ok {
		return false
	}
	return damage.Amount >= maxDamage.Amount-1
}
