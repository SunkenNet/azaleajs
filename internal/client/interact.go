package client

import (
	"math"

	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/inventory"
	"azaleajs/internal/item"
	"azaleajs/internal/physics"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
	"azaleajs/internal/registry/data"
	"azaleajs/internal/world"
)

// pickInput is what a pick starts from, as of one update.
type pickInput struct {
	look                    core.LookDirection
	eye                     core.Vec3
	box                     core.AABB
	entityRange, blockRange float64
}

// updateHitResult is update_hit_result_component. An update runs for every
// batch of packets, but only mining, using an item and HitResult read what is
// looked at, so this only records where the ray starts; lookingAt casts it.
func (c *Client) updateHitResult() {
	if !c.hasEntity {
		return
	}
	b := c.body
	c.nextPick = pickInput{
		look:        b.Look,
		eye:         b.Position.Up(float64(b.Dimensions.EyeHeight)),
		box:         b.Physics.BoundingBox,
		entityRange: b.Attributes.EntityInteractionRange.Calculate(),
		blockRange:  b.Attributes.BlockInteractionRange.Calculate(),
	}
	c.pickPending = true
}

// lookingAt is the hit result of the last update, nil before the first.
func (c *Client) lookingAt() *HitResult {
	if c.pickPending {
		c.pickPending = false
		p := &c.nextPick
		hit := c.pick(p.look, p.eye, p.box, p.entityRange, p.blockRange)
		c.hitResult = &hit
	}
	return c.hitResult
}

// pick is azalea's pick: the nearer of the block and entity looked at,
// within range.
func (c *Client) pick(look core.LookDirection, eye core.Vec3, box core.AABB, entityRange, blockRange float64) HitResult {
	maxRange := math.Max(entityRange, blockRange)
	maxRangeSquared := maxRange * maxRange
	blockHit := pickBlock(c.holder.Shared, look, eye, maxRange)
	blockDistSquared := blockHit.Location.DistanceSquaredTo(eye)
	if !blockHit.Miss {
		maxRangeSquared = blockDistSquared
		maxRange = math.Sqrt(blockDistSquared)
	}
	view := entity.ViewVector(look)
	end := eye.Add(view.Scale(maxRange))
	area := box.ExpandTowards(view.Scale(maxRange)).InflateAll(1)
	if e, ok := c.pickEntity(eye, end, maxRangeSquared, area); ok && e.Location.DistanceSquaredTo(eye) < blockDistSquared {
		return filterHitResult(HitResult{Entity: &e}, eye, entityRange)
	}
	return filterHitResult(HitResult{Block: blockHit}, eye, blockRange)
}

func filterHitResult(h HitResult, eye core.Vec3, r float64) HitResult {
	loc := h.Location()
	if !loc.CloserThan(eye, r) {
		return HitResult{Block: core.MissedBlockHit(loc, core.Nearest(loc.Sub(eye)))}
	}
	return h
}

func pickBlock(w *world.World, look core.LookDirection, eye core.Vec3, r float64) core.BlockHitResult {
	end := eye.Add(entity.ViewVector(look).Scale(r))
	return physics.Clip(w, physics.ClipContext{From: eye, To: end, BlockShape: physics.ShapeOutline, FluidPick: physics.FluidPickNone})
}

// pickable is MaybePickableEntityQuery and is_pickable.
func pickable(e *entity.Entity) bool {
	m := e.Metadata
	if a, ok := m.(interface {
		AsArmorStand() *entity.ArmorStandMetadata
	}); ok {
		return !a.AsArmorStand().ArmorStandMarker
	}
	if a, ok := m.(interface {
		AsAbstractArrow() *entity.AbstractArrowMetadata
	}); ok {
		return !a.AsAbstractArrow().InGround
	}
	switch e.Kind {
	case registry.EntityKindEndCrystal, registry.EntityKindInteraction, registry.EntityKindShulkerBullet:
		return true
	case registry.EntityKindTnt, registry.EntityKindFallingBlock:
		return !e.Dead
	}
	if _, ok := m.(interface {
		AsAbstractMinecart() *entity.AbstractMinecartMetadata
	}); ok {
		return !e.Dead
	}
	if _, ok := m.(interface {
		AsAbstractBoat() *entity.AbstractBoatMetadata
	}); ok {
		return !e.Dead
	}
	if _, ok := entity.LivingOf(m); ok {
		return !e.Dead
	}
	return false
}

func (c *Client) pickEntity(eye, end core.Vec3, rangeSquared float64, area core.AABB) (EntityHitResult, bool) {
	picked := rangeSquared
	var result EntityHitResult
	found := false
	c.forEntitiesNear(area, func(h world.Entity, e *entity.Entity) {
		box := e.Physics.BoundingBox
		if h == c.viewer.Self || !area.Intersects(box) || !pickable(e) {
			return
		}
		clip, clipped := box.Clip(eye, end)
		if box.Contains(eye) {
			if picked >= 0 {
				loc := eye
				if clipped {
					loc = clip
				}
				result, found = EntityHitResult{Location: loc, Entity: h}, true
				picked = 0
			}
		} else if clipped {
			d := eye.DistanceSquaredTo(clip)
			if d < picked || picked == 0 {
				result, found = EntityHitResult{Location: clip, Entity: h}, true
				picked = d
			}
		}
	})
	return result, found
}

// handleStartUseItemQueued is handle_start_use_item_queued.
func (c *Client) handleStartUseItemQueued() {
	q := c.startUseItem
	if q == nil {
		return
	}
	looked := c.lookingAt()
	if looked == nil {
		return
	}
	c.startUseItem = nil
	if c.mining != nil {
		c.log.Warn("got a start use item event for a client that was mining")
	}
	hit := *looked
	if q.forceBlock != nil {
		if hit.Entity != nil || hit.Block.BlockPos != *q.forceBlock {
			hit = HitResult{Block: core.BlockHitResult{Location: q.forceBlock.Center(), Direction: core.Up, BlockPos: *q.forceBlock}}
		}
	}
	if hit.Entity != nil {
		loc := hit.Entity.Location
		c.entityInteract(hit.Entity.Entity, &loc)
		return
	}
	seq := c.joined.prediction.StartPredicting()
	if hit.Block.Miss {
		c.sendGame(&game.ServerboundUseItem{Hand: q.hand, Seq: seq, XRot: c.body.Look.XRot, YRot: c.body.Look.YRot})
		return
	}
	r := hit.Block
	c.sendGame(&game.ServerboundUseItemOn{Hand: q.hand, Seq: seq, BlockHit: game.BlockHit{
		BlockPos: r.BlockPos, Direction: r.Direction, Location: r.Location, Inside: r.Inside, WorldBorder: r.WorldBorder,
	}})
}

// entityInteract is handle_entity_interact: the interact packet goes twice,
// as the vanilla client sends it when the first doesn't consume the action.
func (c *Client) entityInteract(target world.Entity, location *core.Vec3) {
	if c.joined == nil {
		return
	}
	id, ok := c.joined.ids.GetByEntity(target)
	if !ok {
		c.log.Warn("tried to interact with an entity that isn't known by the client")
		return
	}
	var loc core.Vec3
	if location != nil {
		loc = *location
	} else if hit := c.lookingAt(); hit != nil && hit.Entity != nil && hit.Entity.Entity == target {
		loc = hit.Entity.Location
	} else if !c.store.View(target, func(e *entity.Entity) { loc = e.Position }) {
		return
	}
	p := &game.ServerboundInteract{
		EntityID:             id,
		Hand:                 game.InteractionHandMainHand,
		Location:             core.LpVec3FromVec3(loc),
		UsingSecondaryAction: c.body.Player.Movement.TryingToCrouch,
	}
	c.sendGame(p)
	c.sendGame(p)
}

func (c *Client) attackSpeed() float64 { return c.body.Attributes.AttackSpeed.Calculate() }

func attackStrengthDelay(attackSpeed float64) float32 { return float32(1 / attackSpeed * 20) }

func attackStrengthScale(ticksSinceLastAttack uint32, attackSpeed float64, inTicks float32) float32 {
	s := (float32(ticksSinceLastAttack) + inTicks) / attackStrengthDelay(attackSpeed)
	return min(max(s, 0), 1)
}

// handleAttackQueued is handle_attack_queued.
func (c *Client) handleAttackQueued() {
	target := c.attackQueued
	if target == nil {
		return
	}
	c.attackQueued = nil
	id, ok := c.joined.ids.GetByEntity(*target)
	if !ok {
		c.log.Warn("tried to attack an entity which isn't in our entity id index")
		return
	}
	c.sendGame(&game.ServerboundAttack{EntityID: id})
	c.swingArm()
	if c.gameMode == core.Spectator {
		return
	}
	c.joined.ticksSinceLastAttack = 0
	c.body.Physics.Velocity = c.body.Physics.Velocity.Multiply(0.6, 1, 0.6)
	c.body.Player.Sprinting = false
}

// ensureHasSentCarriedItem is ensure_has_sent_carried_item.
func (c *Client) ensureHasSentCarriedItem() {
	slot := c.joined.inventory.SelectedHotbarSlot
	if c.lastSentHotbar != nil {
		if *c.lastSentHotbar == slot {
			return
		}
		c.sendGame(&game.ServerboundSetCarriedItem{Slot: uint16(slot)})
	}
	c.lastSentHotbar = &slot
}

// collectEquipmentChanges is collect_equipment_changes and
// handle_equipment_changes.
func (c *Client) collectEquipmentChanges() {
	if c.lastEquipment == nil {
		c.lastEquipment = map[item.EquipmentSlot]item.ItemStack{}
		return
	}
	inv := c.joined.inventory
	for _, slot := range item.EquipmentSlots {
		current, _ := inv.Equipment(slot)
		last := c.lastEquipment[slot]
		if current.Equal(last) {
			// The server sends an item again without a change. From now on it is compared with this one, which is told to be the
			// same at a glance: this runs every tick.
			if last.IsPresent() {
				c.lastEquipment[slot] = current
			}
			continue
		}
		if last.IsPresent() {
			for _, m := range c.itemAttributeModifiers(slot, last) {
				c.setAttributeModifier(m.attribute, m.modifier, true)
			}
			delete(c.lastEquipment, slot)
		}
		if current.IsPresent() {
			for _, m := range c.itemAttributeModifiers(slot, current) {
				c.setAttributeModifier(m.attribute, m.modifier, false)
			}
			c.lastEquipment[slot] = current
		}
	}
}

type attributeModifierFor struct {
	attribute registry.Attribute
	modifier  item.AttributeModifier
}

// itemAttributeModifiers is collect_attribute_modifiers_from_item.
func (c *Client) itemAttributeModifiers(slot item.EquipmentSlot, s item.ItemStack) []attributeModifierFor {
	var out []attributeModifierFor
	if mods, ok := item.GetComponent[item.AttributeModifiers](s); ok {
		for _, m := range mods.Modifiers {
			out = append(out, attributeModifierFor{m.Attribute, m.Modifier})
		}
	}
	enchants, ok := item.GetComponent[item.Enchantments](s)
	if !ok || len(enchants.Levels) == 0 {
		return out
	}
	regs := c.holder.Shared.Registries()
	for _, l := range enchants.Levels {
		_, def, ok := regs.EnchantmentData(l.Enchantment)
		if !ok {
			c.log.Warn("equipment has an enchantment that isn't in the registry")
			continue
		}
		effects, _ := data.EffectsOf[data.AttributeEffects](def.Effects, registry.EnchantmentEffectComponentKindAttributes)
		for _, e := range effects {
			out = append(out, attributeModifierFor{e.Attribute, item.AttributeModifier{
				ID:        core.NewIdentifier(e.ID.String() + "/" + slot.String()),
				Amount:    float64(e.Amount.Calculate(l.Level)),
				Operation: e.Operation,
			}})
		}
	}
	return out
}

// containerClick is handle_container_click_event.
func (c *Client) containerClick(windowID int32, op inventory.ClickOperation) {
	if c.joined == nil {
		return
	}
	inv := c.joined.inventory
	if inv.ID != windowID {
		c.log.Error("tried to click a container that isn't open; the click won't be sent", "id", windowID, "open", inv.ID)
		return
	}
	if c.worldName == nil {
		return
	}
	old := inv.Menu().Contents()
	inv.SimulateClick(op, c.joined.abilities)
	next := inv.Menu().Contents()
	regs := c.holder.Shared.Registries()
	var changed []buf.Pair[uint16, item.HashedStack]
	for i, o := range old {
		if i < len(next) && !o.Equal(next[i]) {
			h, err := item.HashedStackFromItemStack(next[i], regs)
			if err != nil {
				c.log.Warn("couldn't hash an item stack", "err", err)
			}
			changed = append(changed, buf.Pair[uint16, item.HashedStack]{Key: uint16(i), Value: h})
		}
	}
	carried, err := item.HashedStackFromItemStack(inv.Carried, regs)
	if err != nil {
		c.log.Warn("couldn't hash an item stack", "err", err)
	}
	slotNum := int16(-999)
	if n, ok := op.SlotNum(); ok {
		slotNum = int16(n)
	}
	c.sendGame(&game.ServerboundContainerClick{
		ContainerID:  windowID,
		StateID:      inv.StateID,
		SlotNum:      slotNum,
		ButtonNum:    op.ButtonNum(),
		ClickType:    op.ClickType(),
		ChangedSlots: changed,
		CarriedItem:  carried,
	})
}

// closeContainer is handle_container_close_event.
func (c *Client) closeContainer(id int32) {
	if c.joined == nil {
		return
	}
	if id != c.joined.inventory.ID {
		c.log.Warn("tried to close a container that isn't open", "id", id, "open", c.joined.inventory.ID)
		return
	}
	c.sendGame(&game.ServerboundContainerClose{ContainerID: id})
	c.clientsideCloseContainer()
}
