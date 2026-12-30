package client

import (
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/inventory"
	"azaleajs/internal/physics"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/protocol/packets/config"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

// handleGame is azalea's game packet handler.
func (c *Client) handleGame(p game.ClientboundPacket) {
	if c.joined != nil {
		if fault := c.joined.shown.see(p); fault != "" {
			c.fail(fault)
			return
		}
	}
	switch p := p.(type) {
	case *game.ClientboundLogin:
		c.handleLogin(p)
	case *game.ClientboundChunkBatchStart:
		c.msgs.chunkBatchStarts++
	case *game.ClientboundChunkBatchFinished:
		c.msgs.chunkBatchFinishes = append(c.msgs.chunkBatchFinishes, p.BatchSize)
	case *game.ClientboundPlayerAbilities:
		if c.joined != nil {
			c.joined.abilities = entity.PlayerAbilities{
				Invulnerable: p.Flags.Invulnerable,
				Flying:       p.Flags.Flying,
				CanFly:       p.Flags.CanFly,
				InstantBreak: p.Flags.InstantBreak,
				FlyingSpeed:  p.FlyingSpeed,
				WalkingSpeed: p.WalkingSpeed,
			}
			c.body.Player.Flying = p.Flags.Flying
		}
	case *game.ClientboundDisconnect:
		c.log.Warn("got disconnect packet", "reason", plain(p.Reason))
		c.msgs.disconnects = append(c.msgs.disconnects, disconnectRequest{reason: p.Reason})
	case *game.ClientboundPlayerPosition:
		c.handlePlayerPosition(p)
	case *game.ClientboundPlayerInfoUpdate:
		c.handlePlayerInfoUpdate(p)
	case *game.ClientboundPlayerInfoRemove:
		if c.joined == nil {
			return
		}
		for _, id := range p.ProfileIds {
			if info, ok := c.joined.tabList[id]; ok {
				delete(c.joined.tabList, id)
				c.joined.tabVersion = tabVersions.Add(1)
				c.emit(RemovePlayerEvent{Info: info})
			}
			c.tabRes.remove(id)
		}
	case *game.ClientboundSetChunkCacheCenter:
		c.holder.Partial.Chunks.UpdateViewCenter(core.ChunkPos{X: p.X, Z: p.Z})
	case *game.ClientboundLevelChunkWithLight:
		c.msgs.chunks = append(c.msgs.chunks, p)
	case *game.ClientboundAddEntity:
		c.handleAddEntity(p)
	case *game.ClientboundSetEntityData:
		c.handleSetEntityData(p)
	case *game.ClientboundSetEntityMotion:
		c.updateEntity(p.EntityID, func(e *entity.Entity) { e.Physics.Velocity = p.Delta.Vec3() })
	case *game.ClientboundSetHealth:
		c.selfUpdate(func(e *entity.Entity) {
			if l, ok := entity.LivingOf(e.Metadata); ok {
				l.Health = p.Health
			}
			e.UpdateDead()
		})
		c.msgs.healthChanged = true
		if c.body.Player.Hunger != nil {
			c.body.Player.Hunger.Food = p.Food
			c.body.Player.Hunger.Saturation = p.Saturation
		}
	case *game.ClientboundSetExperience:
		if c.joined != nil {
			c.joined.experience = Experience{Progress: p.ExperienceProgress, Level: p.ExperienceLevel, Total: p.TotalExperience}
		}
	case *game.ClientboundTeleportEntity:
		c.updateEntity(p.EntityID, func(e *entity.Entity) { e.Teleport(p.Change, p.Relative, c.holder.Shared) })
	case *game.ClientboundMoveEntityPos:
		c.moveEntity(p.EntityID, p.Delta, nil, p.Properties.OnGround())
	case *game.ClientboundMoveEntityPosRot:
		look := p.LookDirection.LookDirection()
		c.moveEntity(p.EntityID, p.Delta, &look, p.Properties.OnGround())
	case *game.ClientboundMoveEntityRot:
		look := p.LookDirection.LookDirection()
		c.moveEntity(p.EntityID, nil, &look, p.OnGround)
	case *game.ClientboundKeepAlive:
		c.emit(KeepAliveEvent{ID: p.KeepAliveID})
		c.sendGame(&game.ServerboundKeepAlive{KeepAliveID: p.KeepAliveID})
	case *game.ClientboundRemoveEntities:
		if c.joined != nil && c.viewer.World != nil {
			c.viewer.RemoveEntities(p.EntityIds...)
		}
	case *game.ClientboundPlayerChat:
		c.msgs.chats = append(c.msgs.chats, ChatPacket{Player: p})
	case *game.ClientboundSystemChat:
		c.msgs.chats = append(c.msgs.chats, ChatPacket{System: p})
	case *game.ClientboundDisguisedChat:
		c.msgs.chats = append(c.msgs.chats, ChatPacket{Disguised: p})
	case *game.ClientboundBlockUpdate:
		if c.joined != nil {
			c.joined.queuedUpdates = append(c.joined.queuedUpdates, blockUpdate{p.Pos, p.BlockState})
		}
	case *game.ClientboundSectionBlocksUpdate:
		if c.joined != nil {
			for _, s := range p.States {
				c.joined.queuedUpdates = append(c.joined.queuedUpdates, blockUpdate{p.SectionPos.Block(s.Pos), s.State})
			}
		}
	case *game.ClientboundGameEvent:
		if p.Event == game.EventTypeChangeGameMode {
			if mode, ok := core.GameModeFromID(uint8(p.Param)); ok {
				c.setGameMode(mode)
			}
		}
	case *game.ClientboundUpdateMobEffect:
		c.handleUpdateMobEffect(p)
	case *game.ClientboundRemoveMobEffect:
		c.handleRemoveMobEffect(p)
	case *game.ClientboundBlockChangedAck:
		if c.joined != nil {
			c.joined.prediction.endPredictionUpTo(p.Seq, c.holder.Shared)
		}
	case *game.ClientboundContainerSetContent:
		c.handleContainerSetContent(p)
	case *game.ClientboundContainerSetSlot:
		c.handleContainerSetSlot(p)
	case *game.ClientboundContainerClose:
		c.clientsideCloseContainer()
	case *game.ClientboundAddEntityMotion:
		if c.hasID && c.minecraftID == p.EntityID && c.hasEntity {
			c.body.ApplyKnockback(physics.AddVelocity{Velocity: p.Impulse.Vec3()})
		}
	case *game.ClientboundForgetLevelChunk:
		c.holder.Partial.Chunks.Unload(p.Pos)
	case *game.ClientboundOpenScreen:
		c.handleOpenScreen(p)
	case *game.ClientboundPing:
		c.sendGame(&game.ServerboundPong{PingID: p.PingID})
	case *game.ClientboundPlayerCombatKill:
		if c.hasID && c.minecraftID == p.PlayerID {
			var dead bool
			c.selfView(func(e *entity.Entity) { dead = e.Dead })
			if !dead {
				c.selfUpdate(func(e *entity.Entity) { e.Dead = true })
				c.msgs.deaths = append(c.msgs.deaths, p)
			}
		}
	case *game.ClientboundResourcePackPush:
		c.msgs.resourcePacks = append(c.msgs.resourcePacks, ResourcePackEvent{UUID: p.UUID, URL: p.URL, Hash: p.Hash, Required: p.Required, Prompt: p.Prompt})
	case *game.ClientboundRespawn:
		c.handleRespawn(p)
	case *game.ClientboundStartConfiguration:
		c.handleStartConfiguration()
	case *game.ClientboundEntityPositionSync:
		c.updateEntity(p.EntityID, func(e *entity.Entity) {
			e.SyncPosition(positionPathEnd(p.Position), p.LookDirection, p.OnGround, c.holder.Shared)
		})
	case *game.ClientboundCookieRequest:
		c.requestCookie(p.Key)
	case *game.ClientboundStoreCookie:
		c.storeCookie(p.Key, p.Payload)
	case *game.ClientboundSetHeldSlot:
		if c.joined != nil && p.Slot <= 8 {
			c.joined.inventory.SelectedHotbarSlot = uint8(p.Slot)
		}
	}
}

func positionPathEnd(p game.PositionPath) core.Vec3 {
	switch p := p.(type) {
	case game.PositionPathLinear:
		return p.Value
	case game.PositionPathStepped:
		if len(p.Value) > 0 {
			return p.Value[len(p.Value)-1].Pos
		}
	}
	return core.Vec3{}
}

func (c *Client) moveEntity(id core.MinecraftEntityID, delta game.VecDelta, look *core.LookDirection, onGround bool) {
	c.updateEntity(id, func(e *entity.Entity) {
		if delta != nil {
			next := positionPathEnd(game.DecodeVecDelta(delta, e.Physics.VecDeltaCodec))
			e.Physics.VecDeltaCodec.SetBase(next)
			if next != e.Position {
				e.SetPosition(next, c.holder.Shared)
			}
		}
		if look != nil {
			e.Look = *look
		}
		e.Physics.SetOnGround(onGround)
	})
}

// enterWorld is the part of login and respawn that moves the client into a
// world: the shared world by that name, a new partial world, and a new
// entity record for itself. The previous world's entities are unloaded.
func (c *Client) enterWorld(name world.WorldName, height uint32, minY int32, extendRegistries bool) {
	clientRegs := c.holder.Shared.Registries()
	shared, err := c.worlds.GetOrInsert(name, height, minY, clientRegs)
	if err != nil {
		c.log.Warn("world already exists with another height", "err", err)
	}
	c.leaveWorld()
	if extendRegistries {
		next := shared.Registries().Clone()
		next.Extend(clientRegs.Clone())
		shared.SetRegistries(next)
	}
	c.holder = WorldHolder{
		Shared:  shared,
		Partial: world.NewPartialWorld(world.CalculateChunkStorageRange(uint32(c.clientInfo.ViewDistance)), world.NoEntity),
		owned:   true,
	}
}

// leaveWorld unloads every entity the client sees, takes its own entity
// record out of the world and gives up its share of the world and chunks.
func (c *Client) leaveWorld() {
	c.leaveEntities()
	c.releaseHolder()
}

func (c *Client) leaveEntities() {
	if c.viewer.World != nil {
		c.viewer.Leave()
	}
	c.removeSelf()
}

func (c *Client) releaseHolder() {
	c.holder.Partial.Reset()
	if c.holder.owned {
		c.worlds.Release(c.holder.Shared)
	}
	c.viewer = entity.Viewer{}
}

// removeSelf takes the client's own entity record out of the store, keeping
// it as the detached record.
func (c *Client) removeSelf() {
	if c.viewer.Self == world.NoEntity {
		return
	}
	self := c.viewer.Self
	if e, ok := c.store.Remove(self); ok {
		if c.viewer.World != nil {
			c.viewer.World.RemoveEntity(self, e.MinecraftID, e.ChunkPos)
		}
		if c.viewer.IDs != nil {
			c.viewer.IDs.RemoveByEntity(self)
		}
		e.Handle = world.NoEntity
		e.Local = false
		c.detached = e
	}
	c.viewer.Self = world.NoEntity
}

// insertEntityBundle is azalea inserting an EntityBundle for the client:
// its entity record starts over at the origin, keeping its metadata.
func (c *Client) insertEntityBundle(id core.MinecraftEntityID, name world.WorldName) {
	old := c.detached
	e := entity.New(c.profile.UUID, id, core.Vec3{}, registry.EntityKindPlayer, name)
	e.Metadata = old.Metadata
	e.Dead = old.Dead
	c.viewer = entity.Viewer{Store: c.store, World: c.holder.Shared, Partial: c.holder.Partial, IDs: c.joined.ids}
	c.viewer.AddLocal(e)

	b := c.body
	b.Position = core.Vec3{}
	b.LastSentPosition = core.Vec3{}
	b.Dimensions = physics.DimensionsOf(registry.EntityKindPlayer)
	b.Physics = physics.NewPhysics(b.Dimensions, core.Vec3{})
	b.Look = core.LookDirection{}
	b.Attributes = physics.NewAttributes()
	b.Effects = map[registry.MobEffect]int32{}
	b.Jumping = false
	b.OnClimbable = false
	b.Player.Crouching = false
	c.fluidOnEyes = entity.FluidEmpty
	if !c.hasID {
		c.loginAdded = true
	}
	c.minecraftID = id
	c.hasID = true
	c.hasEntity = true
	wn := name
	c.worldName = &wn
}

func (c *Client) handleLogin(p *game.ClientboundLogin) {
	if c.joined == nil {
		c.log.Error("got login packet before finishing configuration")
		return
	}
	name, ok := c.enterDimension("login", p.Common, true)
	if !ok {
		return
	}
	c.insertEntityBundle(p.EntityID, name)
	c.ticksConnected = 0
	c.hasTicks = true
}

func (c *Client) handleRespawn(p *game.ClientboundRespawn) {
	if c.joined == nil || !c.hasID {
		c.log.Warn("got respawn packet but the client isn't in a world")
		return
	}
	name, ok := c.enterDimension("respawn", p.Common, false)
	if !ok {
		return
	}
	c.insertEntityBundle(c.minecraftID, name)
	c.selfUpdate(func(e *entity.Entity) { e.Dead = false })
	c.body.ClientLoaded = false
}

// enterDimension names the world of a login or respawn packet and enters it
// with the dimension type the packet names.
func (c *Client) enterDimension(packet string, info common.CommonPlayerSpawnInfo, extendRegistries bool) (world.WorldName, bool) {
	name := world.WorldName{Identifier: info.Dimension}
	wn := name
	c.worldName = &wn
	_, dim, ok := c.holder.Shared.Registries().DimensionTypeElement(info.DimensionType)
	if !ok {
		c.log.Error(packet+" packet names a dimension type the registries lack", "dimension_type", info.DimensionType)
		return name, false
	}
	c.enterWorld(name, dim.Height, dim.MinY, extendRegistries)
	c.setGameMode(info.GameType)
	c.previousGameMode = info.PreviousGameType
	return name, true
}

func (c *Client) setGameMode(mode core.GameMode) {
	c.gameMode = mode
	c.hasGameMode = true
	c.gameModeChanged = true
	c.body.Player.GameMode = mode
}

func (c *Client) handleStartConfiguration() {
	c.setState(packetid.Configuration)
	c.sendGame(&game.ServerboundConfigurationAcknowledged{})
	c.inConfig = true
	c.removeJoined()
	c.removeEntityBundle()
	c.resetWorldHolder()
}

// removeJoined drops the JoinedClientBundle.
func (c *Client) removeJoined() {
	c.joined = nil
	c.body.Player.Hunger = nil
	c.body.Player.LastSentLook = nil
}

// removeEntityBundle drops the EntityBundle, including WorldName and the
// entity id.
func (c *Client) removeEntityBundle() {
	c.leaveEntities()
	c.hasEntity = false
	c.hasID = false
	c.worldName = nil
	c.mining = nil
	c.miningQueued = nil
	c.hitResult = nil
	c.pickPending = false
}

// resetWorldHolder is WorldHolder::reset: a private world keeping the
// registries.
func (c *Client) resetWorldHolder() {
	regs := c.holder.Shared.Registries().Clone()
	c.releaseHolder()
	c.holder = WorldHolder{
		Shared:  world.NewWorld(world.WorldName{}, 384, -64, regs),
		Partial: world.NewPartialWorld(8, world.NoEntity),
	}
}

func (c *Client) handlePlayerPosition(p *game.ClientboundPlayerPosition) {
	if !c.hasEntity {
		return
	}
	b := c.body
	b.Position, b.Look, b.Physics.Velocity = p.Relative.Apply(p.Change, b.Position, b.Look, b.Physics.Velocity)
	b.Physics.OldPosition = b.Position
	c.sendGame(&game.ServerboundAcceptTeleportation{TeleportID: p.TeleportID, Position: b.Position, Direction: b.Look})
	c.pushSelf()
}

func (c *Client) handlePlayerInfoUpdate(p *game.ClientboundPlayerInfoUpdate) {
	if c.joined == nil {
		return
	}
	for _, u := range p.Entries {
		id := u.Profile.UUID
		if p.Actions.AddPlayer {
			info := PlayerInfo{Profile: u.Profile, UUID: id, GameMode: u.GameMode, Latency: u.Latency, DisplayName: u.DisplayName}
			if before, ok := c.joined.tabList[id]; !ok || before.Profile.Name != info.Profile.Name {
				c.joined.tabVersion = tabVersions.Add(1)
			}
			c.joined.tabList[id] = info
			c.tabRes.insert(info)
			c.emit(AddPlayerEvent{Info: info})
			continue
		}
		info, ok := c.joined.tabList[id]
		if !ok {
			c.log.Debug("ignoring player info update for unknown player", "uuid", id)
			continue
		}
		if p.Actions.UpdateGameMode {
			info.GameMode = u.GameMode
		}
		if p.Actions.UpdateLatency {
			info.Latency = u.Latency
		}
		if p.Actions.UpdateDisplayName {
			info.DisplayName = u.DisplayName
		}
		c.joined.tabList[id] = info
		c.tabRes.insert(info)
		c.emit(UpdatePlayerEvent{Info: info})
	}
}

func (c *Client) handleAddEntity(p *game.ClientboundAddEntity) {
	if c.worldName == nil || c.joined == nil || c.viewer.World == nil {
		c.log.Warn("got add entity packet but we haven't gotten a login packet yet")
		return
	}
	c.viewer.AddEntity(entity.Spawn{ID: p.EntityID, UUID: p.UUID, Kind: p.EntityType, Position: p.Position})
}

func (c *Client) handleSetEntityData(p *game.ClientboundSetEntityData) {
	if c.joined == nil || c.viewer.World == nil {
		return
	}
	if _, ok := c.joined.ids.Get(p.EntityID); !ok {
		c.log.Debug("entity data for an unknown entity", "id", p.EntityID)
		return
	}
	self := c.hasID && p.EntityID == c.minecraftID
	var err error
	c.updateEntity(p.EntityID, func(e *entity.Entity) {
		var before float32
		if self {
			before, _ = e.Health()
		}
		err = e.ApplyMetadata(p.PackedItems)
		if self {
			if after, _ := e.Health(); after != before {
				c.msgs.healthChanged = true
			}
		}
	})
	if err != nil {
		c.log.Warn("entity metadata", "id", p.EntityID, "err", err)
		if fault := c.joined.shown.misfit(p.EntityID, self, p.PackedItems); fault != "" {
			c.fail(fault)
			return
		}
	}
	if self && c.hasEntity {
		c.selfView(func(e *entity.Entity) {
			if c.body.Player != nil {
				c.body.Player.Pose = e.Pose()
			}
		})
	}
}

func (c *Client) handleUpdateMobEffect(p *game.ClientboundUpdateMobEffect) {
	applied := c.updateEntity(p.EntityID, func(e *entity.Entity) { e.AddEffect(p.MobEffect, p.Data) })
	if applied && c.hasID && p.EntityID == c.minecraftID {
		c.body.Effects[p.MobEffect] = p.Data.Amplifier
		if attr, template, ok := entity.AttributeModifierForEffect(p.MobEffect); ok {
			m := template.Create(p.Data.Amplifier)
			if inst, ok := c.body.Attributes.Get(attr); ok {
				pm := physics.AttributeModifier{ID: m.ID.String(), Amount: m.Amount, Operation: m.Operation}
				inst.Insert(pm)
			}
		}
	}
}

func (c *Client) handleRemoveMobEffect(p *game.ClientboundRemoveMobEffect) {
	applied := c.updateEntity(p.EntityID, func(e *entity.Entity) { e.RemoveEffects(p.Effect) })
	if applied && c.hasID && p.EntityID == c.minecraftID {
		delete(c.body.Effects, p.Effect)
		if attr, template, ok := entity.AttributeModifierForEffect(p.Effect); ok {
			if inst, ok := c.body.Attributes.Get(attr); ok {
				inst.Remove(template.Create(0).ID.String())
			}
		}
	}
}

func (c *Client) handleContainerSetContent(p *game.ClientboundContainerSetContent) {
	if c.joined == nil {
		return
	}
	inv := c.joined.inventory
	if p.ContainerID == 0 {
		for i, s := range p.Items {
			inv.InventoryMenu.SetSlot(i, s)
		}
		return
	}
	if p.ContainerID != inv.ID {
		c.log.Warn("set container content for a container that isn't open", "id", p.ContainerID, "open", inv.ID)
		return
	}
	menu := inv.Menu()
	for i, s := range p.Items {
		menu.SetSlot(i, s)
	}
}

func (c *Client) handleContainerSetSlot(p *game.ClientboundContainerSetSlot) {
	if c.joined == nil {
		return
	}
	inv := c.joined.inventory
	slot := int(p.Slot)
	switch {
	case p.ContainerID == -1:
		inv.Carried = p.ItemStack
	case p.ContainerID == -2:
		inv.InventoryMenu.SetSlot(slot, p.ItemStack)
	case p.ContainerID == 0 && inventory.PlayerHotbarSlots.Contains(slot):
		inv.InventoryMenu.SetSlot(slot, p.ItemStack)
	case p.ContainerID == inv.ID:
		if inv.Menu().SetSlot(slot, p.ItemStack) {
			inv.StateID = p.StateID
		}
	}
}

// clientsideCloseContainer is ClientsideCloseContainerEvent: the open
// container's player slots go back into the inventory.
func (c *Client) clientsideCloseContainer() {
	if c.joined == nil {
		return
	}
	inv := c.joined.inventory
	if menu := inv.ContainerMenu; menu != nil {
		r := menu.PlayerSlotsRange()
		start := inv.InventoryMenu.PlayerSlotsRange().Start
		for i := 0; i < r.Len(); i++ {
			s, _ := menu.Slot(r.Start + i)
			inv.InventoryMenu.SetSlot(start+i, s)
		}
		inv.ContainerMenu = nil
	}
	inv.ID = 0
	inv.ContainerMenuTitle = nil
}

func (c *Client) handleOpenScreen(p *game.ClientboundOpenScreen) {
	if c.joined == nil {
		return
	}
	menu, err := inventory.MenuFromKind(p.MenuType)
	if err != nil {
		c.log.Warn("unknown menu kind", "kind", p.MenuType, "err", err)
		return
	}
	inv := c.joined.inventory
	inv.ID = p.ContainerID
	inv.ContainerMenu = menu
	inv.ContainerMenuTitle = p.Title
}

func (c *Client) requestCookie(key core.Identifier) {
	var payload *[]byte
	if c.joined != nil {
		if v, ok := c.joined.cookies[key]; ok {
			b := append([]byte(nil), v...)
			payload = &b
		}
	}
	switch {
	case c.joined != nil:
		c.sendGame(&game.ServerboundCookieResponse{Key: key, Payload: payload})
	case c.inConfig:
		c.sendConfig(&config.ServerboundCookieResponse{Key: key, Payload: payload})
	default:
		c.log.Warn("got a cookie request in an unknown state")
	}
}

func (c *Client) storeCookie(key core.Identifier, payload []byte) {
	if c.joined == nil {
		c.log.Warn("got a cookie to store before joining")
		return
	}
	c.joined.cookies[key] = append([]byte(nil), payload...)
}
