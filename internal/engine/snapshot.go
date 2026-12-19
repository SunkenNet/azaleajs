package engine

import (
	"math"
	"slices"
	"strconv"

	"azaleajs/internal/client"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/physics"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

const (
	TraitBaby       uint8 = 1
	TraitSheared    uint8 = 2
	TraitTame       uint8 = 4
	TraitBiting     uint8 = 8
	TraitConverting uint8 = 16
)

// entityRange is how far `entities` looks when the script gives no limit: the server's entity tracking range is at
// most this.
const entityRange = 128.0

func optionalFloat32(value float32, ok bool) jsonv.Value {
	if !ok {
		return nil
	}
	return f32JSON(value)
}

// BotStateJSON is a bot's own state as the `state` op reports it, or nil when it is not in a world.
func BotStateJSON(c *client.Client) jsonv.Value {
	if _, ok := c.Entity(); !ok {
		return nil
	}
	var body physics.Body
	c.ViewBody(func(b *physics.Body) { body = *b })
	air := int64(20)
	onFire := false
	var effects entity.ActiveEffects
	c.ViewSelf(func(e *entity.Entity) {
		air = int64(e.Metadata.AsEntity().AirSupply / 15)
		onFire = e.Metadata.AsEntity().OnFire
		if len(e.Effects) > 0 {
			effects = make(entity.ActiveEffects, len(e.Effects))
			for effect, data := range e.Effects {
				effects[effect] = data
			}
		}
	})
	health, hasHealth := c.Health()
	hunger, hasHunger := c.Hunger()
	var food, saturation, experience jsonv.Value
	if hasHunger {
		food = jsonv.Uint(uint64(hunger.Food))
		saturation = f32JSON(hunger.Saturation)
	}
	if xp, ok := c.Experience(); ok {
		experience = jsonv.Obj("level", jsonv.Uint(uint64(xp.Level)), "points", jsonv.Uint(uint64(xp.Total)), "progress", f32JSON(xp.Progress))
	}
	var entityID, dimension, heldSlot, gameMode jsonv.Value
	if id, ok := c.MinecraftID(); ok {
		entityID = jsonv.Int(int64(id))
	}
	if name, ok := c.WorldName(); ok {
		dimension = name.String()
	}
	if slot, ok := c.SelectedHotbarSlot(); ok {
		heldSlot = jsonv.Uint(uint64(slot))
	}
	if mode, ok := c.GameMode(); ok {
		gameMode = mode.Name()
	}
	state := jsonv.Obj(
		"position", Vec3JSON(body.Position),
		"velocity", Vec3JSON(body.Physics.Velocity),
		"yRot", f32JSON(body.Look.YRot),
		"xRot", f32JSON(body.Look.XRot),
		"onGround", body.Physics.OnGround,
		"isInWater", body.Physics.WasTouchingWater,
		"isInLava", body.Physics.LavaFluidHeight > 0,
		"horizontalCollision", body.Physics.HorizontalCollision,
		"health", optionalFloat32(health, hasHealth),
		"food", food,
		"saturation", saturation,
		"oxygen", jsonv.Int(air),
		"experience", experience,
		"height", f32JSON(body.Dimensions.Height),
		"width", f32JSON(body.Dimensions.Width),
		"eyeHeight", f32JSON(body.Dimensions.EyeHeight),
		"entityId", entityID,
		"dimension", dimension,
		"heldSlot", heldSlot,
		"dead", c.Dead(),
		"gameMode", gameMode,
		"onFire", onFire,
		"fallDistance", jsonv.Float(body.Physics.FallDistance),
	)
	addEffects(state, effects)
	return state
}

// addEffects adds the bot's mob effects ([name, amplifier, ticks left]) when it has any. azalea keeps them in a
// HashMap, whose order is random; here they go in registry order.
func addEffects(state *jsonv.Object, effects entity.ActiveEffects) {
	if len(effects) == 0 {
		return
	}
	kinds := make([]registry.MobEffect, 0, len(effects))
	for effect := range effects {
		kinds = append(kinds, effect)
	}
	slices.Sort(kinds)
	list := make([]jsonv.Value, 0, len(kinds))
	for _, effect := range kinds {
		data := effects[effect]
		list = append(list, []jsonv.Value{ShortName(effect.String()), jsonv.Int(int64(data.Amplifier)), jsonv.Int(int64(data.Duration))})
	}
	state.Set("effects", list)
}

type entitySnapshot struct {
	handle      world.Entity
	minecraftID int32
	position    core.Vec3
	kind        registry.EntityKind
	uuid        core.UUID
	username    *string
	customName  *string
	velocity    core.Vec3
	onGround    bool
	yaw, pitch  float32
	height      float32
	width       float32
	health      float32
	hasHealth   bool
	item        jsonv.Value
	dead        bool
	isBot       bool
	traits      uint8
	owner       *core.UUID
	villager    *entity.VillagerData
}

func snapshotEntity(e *entity.Entity, players map[core.UUID]client.PlayerInfo) entitySnapshot {
	s := entitySnapshot{
		handle:      e.Handle,
		minecraftID: int32(e.MinecraftID),
		position:    e.Position,
		kind:        e.Kind,
		uuid:        e.UUID,
		velocity:    e.Physics.Velocity,
		onGround:    e.Physics.OnGround,
		yaw:         e.Look.YRot,
		pitch:       e.Look.XRot,
		height:      e.Dimensions.Height,
		width:       e.Dimensions.Width,
		dead:        e.Dead,
		isBot:       e.Local,
	}
	if e.Kind == registry.EntityKindPlayer {
		if info, ok := players[e.UUID]; ok {
			name := info.Profile.Name
			s.username = &name
		}
	}
	meta := e.Metadata
	if name := meta.AsEntity().CustomName; name != nil {
		text := TextOf(*name)
		s.customName = &text
	}
	s.health, s.hasHealth = e.Health()
	if m, ok := meta.(interface {
		AsItemEntity() *entity.ItemEntityMetadata
	}); ok {
		s.item = ItemJSON(0, m.AsItemEntity().ItemItem)
	}
	if m, ok := meta.(interface {
		AsAgeableMob() *entity.AgeableMobMetadata
	}); ok && m.AsAgeableMob().AbstractAgeableBaby {
		s.traits |= TraitBaby
	}
	if m, ok := meta.(interface{ AsSheep() *entity.SheepMetadata }); ok && m.AsSheep().SheepSheared {
		s.traits |= TraitSheared
	}
	if m, ok := meta.(interface {
		AsTamableAnimal() *entity.TamableAnimalMetadata
	}); ok {
		tamable := m.AsTamableAnimal()
		if tamable.Tame {
			s.traits |= TraitTame
		}
		s.owner = tamable.Owneruuid
	}
	if m, ok := meta.(interface {
		AsAbstractHorse() *entity.AbstractHorseMetadata
	}); ok && m.AsAbstractHorse().Tamed {
		s.traits |= TraitTame
	}
	if m, ok := meta.(interface {
		AsFishingHook() *entity.FishingHookMetadata
	}); ok && m.AsFishingHook().Biting {
		s.traits |= TraitBiting
	}
	if m, ok := meta.(interface {
		AsZombieVillager() *entity.ZombieVillagerMetadata
	}); ok && m.AsZombieVillager().Converting {
		s.traits |= TraitConverting
	}
	if m, ok := meta.(interface {
		AsVillager() *entity.VillagerMetadata
	}); ok {
		data := m.AsVillager().VillagerVillagerData
		s.villager = &data
	}
	return s
}

func (s entitySnapshot) json(distance float64) *jsonv.Object {
	var username, customName jsonv.Value
	if s.username != nil {
		username = *s.username
	}
	if s.customName != nil {
		customName = *s.customName
	}
	name := s.kind.String()
	out := jsonv.Obj(
		"id", jsonv.Int(int64(s.minecraftID)),
		"uuid", s.uuid.String(),
		"kind", ShortName(name),
		"category", EntityCategory(name),
		"username", username,
		"customName", customName,
		"position", Vec3JSON(s.position),
		"velocity", Vec3JSON(s.velocity),
		"onGround", s.onGround,
		"yRot", f32JSON(s.yaw),
		"xRot", f32JSON(s.pitch),
		"height", f32JSON(s.height),
		"width", f32JSON(s.width),
		"health", optionalFloat32(s.health, s.hasHealth),
		"item", s.item,
		"dead", s.dead,
		"isBot", s.isBot,
		"distance", jsonv.Float(distance),
	)
	if s.traits != 0 {
		out.Set("traits", jsonv.Uint(uint64(s.traits)))
	}
	if s.owner != nil {
		out.Set("owner", s.owner.String())
	}
	if s.villager != nil {
		out.Set("profession", ShortName(s.villager.Profession.String()))
		out.Set("level", jsonv.Uint(uint64(s.villager.Level)))
	}
	return out
}

// appendJSON appends jsonv.Marshal(s.json(distance)), written straight as text: worldEntities writes every entity
// of the world for every runtime every tick, and building each as values first was a large share of a crowded run.
func (s entitySnapshot) appendJSON(out []byte, distance float64) []byte {
	name := s.kind.String()
	out = append(out, `{"id":`...)
	out = strconv.AppendInt(out, int64(s.minecraftID), 10)
	out = append(out, `,"uuid":`...)
	out = jsonv.AppendString(out, s.uuid.String())
	out = append(out, `,"kind":`...)
	out = jsonv.AppendString(out, ShortName(name))
	out = append(out, `,"category":`...)
	out = jsonv.AppendString(out, EntityCategory(name))
	out = append(out, `,"username":`...)
	out = appendOptionalString(out, s.username)
	out = append(out, `,"customName":`...)
	out = appendOptionalString(out, s.customName)
	out = append(out, `,"position":`...)
	out = appendVec3(out, s.position)
	out = append(out, `,"velocity":`...)
	out = appendVec3(out, s.velocity)
	out = append(out, `,"onGround":`...)
	out = strconv.AppendBool(out, s.onGround)
	out = append(out, `,"yRot":`...)
	out = jsonv.AppendFloat(out, float64(s.yaw))
	out = append(out, `,"xRot":`...)
	out = jsonv.AppendFloat(out, float64(s.pitch))
	out = append(out, `,"height":`...)
	out = jsonv.AppendFloat(out, float64(s.height))
	out = append(out, `,"width":`...)
	out = jsonv.AppendFloat(out, float64(s.width))
	out = append(out, `,"health":`...)
	if s.hasHealth {
		out = jsonv.AppendFloat(out, float64(s.health))
	} else {
		out = append(out, "null"...)
	}
	out = append(out, `,"item":`...)
	out = append(out, jsonv.Marshal(s.item)...)
	out = append(out, `,"dead":`...)
	out = strconv.AppendBool(out, s.dead)
	out = append(out, `,"isBot":`...)
	out = strconv.AppendBool(out, s.isBot)
	out = append(out, `,"distance":`...)
	out = jsonv.AppendFloat(out, distance)
	if s.traits != 0 {
		out = append(out, `,"traits":`...)
		out = strconv.AppendUint(out, uint64(s.traits), 10)
	}
	if s.owner != nil {
		out = append(out, `,"owner":`...)
		out = jsonv.AppendString(out, s.owner.String())
	}
	if s.villager != nil {
		out = append(out, `,"profession":`...)
		out = jsonv.AppendString(out, ShortName(s.villager.Profession.String()))
		out = append(out, `,"level":`...)
		out = strconv.AppendUint(out, uint64(s.villager.Level), 10)
	}
	return append(out, '}')
}

func appendOptionalString(out []byte, text *string) []byte {
	if text == nil {
		return append(out, "null"...)
	}
	return jsonv.AppendString(out, *text)
}

func appendVec3(out []byte, v core.Vec3) []byte {
	out = append(out, `{"x":`...)
	out = jsonv.AppendFloat(out, v.X)
	out = append(out, `,"y":`...)
	out = jsonv.AppendFloat(out, v.Y)
	out = append(out, `,"z":`...)
	out = jsonv.AppendFloat(out, v.Z)
	return append(out, '}')
}

type botView struct {
	self     world.Entity
	position core.Vec3
	name     world.WorldName
	world    *world.World
	store    *entity.Store
	players  map[core.UUID]client.PlayerInfo
}

func viewOf(c *client.Client) (botView, bool) {
	self, ok := c.Entity()
	if !ok {
		return botView{}, false
	}
	name, ok := c.WorldName()
	if !ok {
		return botView{}, false
	}
	return botView{self: self, position: c.Position(), name: name, world: c.World(), store: c.Store(), players: c.TabList()}, true
}

func (v botView) snapshot(handle world.Entity) (entitySnapshot, bool) {
	var s entitySnapshot
	found := false
	v.store.View(handle, func(e *entity.Entity) {
		if e.WorldName != v.name {
			return
		}
		s = snapshotEntity(e, v.players)
		found = true
	})
	return s, found
}

// WorldEntitiesJSON is every entity of the bot's world (distance from the bot included), with the world's name and
// the tick.
func WorldEntitiesJSON(c *client.Client, tick uint64) jsonv.Value {
	v, ok := viewOf(c)
	if !ok {
		return jsonv.Obj("tick", jsonv.Uint(tick), "world", nil, "entities", []jsonv.Value{})
	}
	var handles []world.Entity
	v.store.Each(func(e *entity.Entity) bool {
		if e.WorldName == v.name {
			handles = append(handles, e.Handle)
		}
		return true
	})
	out := make([]byte, 0, 512*len(handles)+2)
	out = append(out, '[')
	for _, handle := range handles {
		if s, ok := v.snapshot(handle); ok {
			if len(out) > 1 {
				out = append(out, ',')
			}
			out = s.appendJSON(out, s.position.DistanceTo(v.position))
		}
	}
	out = append(out, ']')
	return jsonv.Obj("tick", jsonv.Uint(tick), "world", v.name.String(), "entities", jsonv.Raw(out))
}

// EntityJSON is one entity of the bot's world by its network id, with its distance, when it is within maxRange of the
// bot and not the bot itself; else nil.
func EntityJSON(c *client.Client, id int32, maxRange float64) jsonv.Value {
	v, ok := viewOf(c)
	if !ok {
		return nil
	}
	handle, ok := c.EntityByMinecraftID(core.MinecraftEntityID(id))
	if !ok || handle == v.self {
		return nil
	}
	s, ok := v.snapshot(handle)
	if !ok {
		return nil
	}
	distance := s.position.DistanceTo(v.position)
	if distance > maxRange {
		return nil
	}
	return s.json(distance)
}

// EntitiesJSON is the entities within maxRange of the bot (not the bot itself), each with its distance, from the
// world's per-chunk index around the bot.
func EntitiesJSON(c *client.Client, maxRange float64) jsonv.Value {
	v, ok := viewOf(c)
	if !ok {
		return []jsonv.Value{}
	}
	radius := saturatingI32(math.Ceil(maxRange / 16))
	centerX := floorI32(v.position.X / 16)
	centerZ := floorI32(v.position.Z / 16)
	out := []jsonv.Value{}
	for dx := -radius; dx <= radius; dx++ {
		for dz := -radius; dz <= radius; dz++ {
			for _, handle := range v.world.EntitiesInChunk(core.ChunkPos{X: centerX + dx, Z: centerZ + dz}) {
				if handle == v.self {
					continue
				}
				s, ok := v.snapshot(handle)
				if !ok {
					continue
				}
				distance := s.position.DistanceTo(v.position)
				if distance > maxRange {
					continue
				}
				out = append(out, s.json(distance))
			}
		}
	}
	return out
}
