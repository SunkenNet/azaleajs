package bedrock

import (
	"math"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Servers scale an entity to nothing when it only carries another or a name.
const noScale = 1e-6

type actor struct {
	ID          uint64         `json:"runtime_id"`
	Unique      string         `json:"unique_id"`
	Kind        string         `json:"type"`
	Name        string         `json:"name"`
	Position    vec            `json:"position"`
	Velocity    vec            `json:"velocity"`
	Yaw         float32        `json:"yaw"`
	Pitch       float32        `json:"pitch"`
	HeadYaw     float32        `json:"head_yaw"`
	OnGround    bool           `json:"on_ground"`
	Width       float32        `json:"width"`
	Height      float32        `json:"height"`
	CustomName  string         `json:"custom_name,omitempty"`
	Health      *float32       `json:"health,omitempty"`
	MaxHealth   *float32       `json:"max_health,omitempty"`
	Variant     int32          `json:"variant"`
	MarkVariant int32          `json:"mark_variant"`
	Skin        int32          `json:"skin_id"`
	Color       byte           `json:"color"`
	Color2      byte           `json:"color_2"`
	Properties  map[string]any `json:"properties,omitempty"`
	Model       *modelInfo     `json:"model,omitempty"`
	// Scale from the server's minecraft:scale component; zero means unset, and noScale that the server sent a zero.
	Scale     float32            `json:"scale,omitempty"`
	Flags     []string           `json:"flags"`
	NameTag   *nameTag           `json:"name_tag,omitempty"`
	Equipment map[string]object  `json:"equipment,omitempty"`
	Item      object             `json:"item,omitempty"`
	Painting  string             `json:"painting,omitempty"`
	Effects   []mobEffect        `json:"effects,omitempty"`
	Riding    string             `json:"riding,omitempty"`
	Riders    []string           `json:"passengers,omitempty"`
	Seat      *vec               `json:"seat,omitempty"`
	Played    []playedAnimation  `json:"played_animations,omitempty"`
	Events    []actorNotice      `json:"actor_events,omitempty"`
	Emote     string             `json:"emote,omitempty"`
	Attribute map[string]float32 `json:"attributes,omitempty"`
	Invisible bool               `json:"invisible"`
	InBlock   *protocol.BlockPos `json:"passenger_of_block,omitempty"`

	unique    int64
	uuid      uuid.UUID
	flags     int64
	flags2    int64
	meta      protocol.EntityMetadata
	hurtUntil uint64
	animator  *animator
	posed     *posedModel
	shown     vec
	shownYaw  float32
	targetYaw float32
	target    vec
	lerp      int
	placed    bool

	equipment  [7]protocol.ItemInstance
	stack      protocol.ItemStack
	painting   string
	direction  int32
	effects    map[int32]*mobEffect
	swing      uint64
	swingTicks uint64
	died       uint64
	born       uint64
	emoteUntil uint64
	takenBy    uint64
	takenAt    uint64
	landed     bool
	overrides  map[uint32]any
	block      *protocol.PassengerOfBlockData
	bodyYaw    float32
	bodySet    bool
	items      [7]*wornItem
	player     *playerLook
	// pose is how a person stands at this tick, for the model it is made for.
	pose       []boneTransform
	poseFor    *geometry
	permission byte
}

// The slots of an entity's equipment.
const (
	slotMainHand = iota
	slotOffHand
	slotHead
	slotChest
	slotLegs
	slotFeet
	slotBody
)

var equipmentNames = [7]string{"main_hand", "off_hand", "head", "chest", "legs", "feet", "body"}

type mobEffect struct {
	ID        int32  `json:"id"`
	Name      string `json:"name"`
	Amplifier int32  `json:"amplifier"`
	// Ticks left, -1 for an effect without an end.
	Ticks     int32 `json:"ticks"`
	Particles bool  `json:"particles"`
	Ambient   bool  `json:"ambient"`
	until     uint64
}

var effectNames = [...]string{"", "speed", "slowness", "haste", "mining_fatigue", "strength", "instant_health", "instant_damage",
	"jump_boost", "nausea", "regeneration", "resistance", "fire_resistance", "water_breathing", "invisibility", "blindness",
	"night_vision", "hunger", "weakness", "poison", "wither", "health_boost", "absorption", "saturation", "levitation",
	"fatal_poison", "conduit_power", "slow_falling", "bad_omen", "village_hero", "darkness", "trial_omen", "wind_charged", "weaving", "oozing",
	"infested", "raid_omen", "breath_of_the_nautilus"}

// What recently happened to an entity, for scripts that check an effect of the server.
type actorNotice struct {
	Event string `json:"event"`
	Data  int32  `json:"data"`
	Tick  uint64 `json:"tick"`
}

const (
	maxActors      = 1 << 14
	maxActorEvents = 16
	maxMetadata    = 512
)

func (a *actor) notice(event string, data int32, tick uint64) {
	if len(a.Events) == maxActorEvents {
		a.Events = a.Events[1:]
	}
	a.Events = append(slices.Clip(a.Events), actorNotice{event, data, tick})
}

func (a *actor) flag(bit int) bool {
	if bit >= 64 {
		return a.flags2&(1<<(bit-64)) != 0
	}
	return a.flags&(1<<bit) != 0
}

// Metadata updates are partial. Missing keys retain their previous values.
func (a *actor) metadata(m protocol.EntityMetadata) {
	if a.meta == nil {
		a.meta = protocol.EntityMetadata{}
	}
	for k, v := range m {
		if _, known := a.meta[k]; known || len(a.meta) < maxMetadata {
			a.meta[k] = v
		}
	}
	setMetadata(m, protocol.EntityDataKeyName, &a.CustomName)
	a.CustomName = clip(a.CustomName, 4096)
	for key, size := range map[uint32]*float32{protocol.EntityDataKeyWidth: &a.Width, protocol.EntityDataKeyHeight: &a.Height} {
		if v, ok := m[key].(float32); ok && v >= 0 && v <= 256 {
			*size = v
		}
	}
	if v, ok := m[protocol.EntityDataKeyScale].(float32); ok && v >= 0 && v <= 64 {
		a.Scale = max(v, noScale)
	}
	setMetadata(m, protocol.EntityDataKeyVariant, &a.Variant)
	setMetadata(m, protocol.EntityDataKeyMarkVariant, &a.MarkVariant)
	setMetadata(m, protocol.EntityDataKeySkinID, &a.Skin)
	setMetadata(m, protocol.EntityDataKeyColorIndex, &a.Color)
	setMetadata(m, protocol.EntityDataKeyColorTwoIndex, &a.Color2)
	setMetadata(m, protocol.EntityDataKeyFlags, &a.flags)
	setMetadata(m, protocol.EntityDataKeyFlagsTwo, &a.flags2)
}

func setMetadata[T any](m protocol.EntityMetadata, key uint32, dst *T) {
	if v, ok := m[key].(T); ok {
		*dst = v
	}
}

func (a *actor) setAttribute(name string, value, limit float32) {
	if math.IsNaN(float64(value)) {
		return
	}
	if a.Attribute == nil {
		a.Attribute = map[string]float32{}
	}
	name = clip(name, 128)
	if _, known := a.Attribute[name]; known || len(a.Attribute) < 64 {
		a.Attribute[name] = value
	}
	if name == "minecraft:health" {
		a.Health, a.MaxHealth = &value, &limit
	}
}

func (s *session) byUnique(id int64) *actor {
	if id == 0 && len(s.actors) == 0 {
		return nil
	}
	for _, a := range s.actors {
		if a.unique == id {
			return a
		}
	}
	return nil
}

func (s *session) addActor(a *actor) {
	if a.ID == s.data.EntityRuntimeID && a.ID != 0 {
		s.problem("an entity with the runtime id of the player")
		return
	}
	if _, known := s.actors[a.ID]; !known && len(s.actors) >= maxActors {
		s.problem("more than %d entities", maxActors)
		return
	}
	if s.actors == nil {
		s.actors = map[uint64]*actor{}
	}
	a.Position, a.Velocity = finiteVec(a.Position), finiteVec(a.Velocity)
	a.Unique, a.born = formatID(a.unique), s.tick
	s.actors[a.ID] = a
	for _, l := range s.links {
		s.link(l)
	}
}

func (s *session) removeActor(unique int64) {
	for id, a := range s.actors {
		if a.unique == unique {
			delete(s.actors, id)
		}
	}
	s.unlink(unique)
}

func (s *session) receiveActors(pk packet.Packet) (bool, error) {
	own := s.data.EntityRuntimeID
	switch p := pk.(type) {
	case *packet.AddActor:
		a := &actor{ID: p.EntityRuntimeID, unique: p.EntityUniqueID, Kind: clip(p.EntityType, 512),
			Position: p.Position, Velocity: p.Velocity, Pitch: p.Pitch, Yaw: p.Yaw, HeadYaw: p.HeadYaw, bodyYaw: p.BodyYaw, bodySet: true, Width: .6, Height: 1.8}
		a.metadata(p.EntityMetadata)
		a.properties(p.EntityProperties, s.propertyDefs[a.Kind])
		for _, attr := range p.Attributes {
			a.setAttribute(attr.Name, attr.Value, attr.Max)
		}
		s.addActor(a)
		s.addLinks(p.EntityLinks)
		if data, ok := p.PassengerOfBlock.Value(); ok {
			s.sitOnBlock(a, &data)
		}
	case *packet.AddPlayer:
		a := &actor{ID: p.EntityRuntimeID, unique: p.AbilityData.EntityUniqueID, uuid: p.UUID, Kind: "minecraft:player", Name: clip(p.Username, 256),
			Position: p.Position, Velocity: p.Velocity, Pitch: p.Pitch, Yaw: p.Yaw, HeadYaw: p.HeadYaw, Width: .6, Height: 1.8}
		a.metadata(p.EntityMetadata)
		a.properties(p.EntityProperties, s.propertyDefs[a.Kind])
		a.equipment[slotMainHand] = p.HeldItem
		if l := s.players[p.UUID]; l != nil {
			// A server may take the player off the list right after this.
			a.player = l.look
		}
		s.addActor(a)
		s.checkAbilities("AddPlayer", p.AbilityData, a.Name)
		s.addLinks(p.EntityLinks)
		if data, ok := p.PassengerOfBlock.Value(); ok {
			s.sitOnBlock(a, &data)
		}
	case *packet.AddItemActor:
		a := &actor{ID: p.EntityRuntimeID, unique: p.EntityUniqueID, Kind: "minecraft:item", Position: p.Position, Velocity: p.Velocity,
			Width: .25, Height: .25, stack: p.Item.Stack}
		a.metadata(p.EntityMetadata)
		s.addActor(a)
	case *packet.AddPainting:
		s.addActor(&actor{ID: p.EntityRuntimeID, unique: p.EntityUniqueID, Kind: "minecraft:painting", Position: p.Position,
			Yaw: float32(p.Direction&3) * 90, direction: p.Direction & 3, painting: clip(p.Title, 256), Painting: clip(p.Title, 256)})
	case *packet.SpawnExperienceOrb:
		s.note("SpawnExperienceOrb", object{"position": p.Position, "amount": p.ExperienceAmount})
		s.addOrb(p)
	case *packet.RemoveActor:
		s.removeActor(p.EntityUniqueID)
	case *packet.TakeItemActor:
		if a := s.actors[p.ItemEntityRuntimeID]; a != nil {
			a.takenBy, a.takenAt = p.TakerEntityRuntimeID, s.tick
		}
	case *packet.SetActorData:
		if p.EntityRuntimeID == own {
			s.self().metadata(p.EntityMetadata)
			s.self().properties(p.EntityProperties, s.propertyDefs["minecraft:player"])
		} else if a := s.actors[p.EntityRuntimeID]; a != nil {
			a.metadata(p.EntityMetadata)
			a.properties(p.EntityProperties, s.propertyDefs[a.Kind])
		}
	case *packet.SetActorMotion:
		if p.EntityRuntimeID == own {
			s.velocity = finiteVec(p.Velocity)
		} else if a := s.actors[p.EntityRuntimeID]; a != nil {
			a.Velocity = finiteVec(p.Velocity)
		}
	case *packet.MotionPredictionHints:
		if a := s.actors[p.EntityRuntimeID]; a != nil {
			a.Velocity, a.OnGround = finiteVec(p.Velocity), p.OnGround
		}
	case *packet.MovePlayer:
		s.movePlayer(p)
	case *packet.MoveActorAbsolute:
		if a := s.actors[p.EntityRuntimeID]; a != nil {
			a.Position, a.Pitch, a.Yaw, a.HeadYaw = finiteVec(p.Position).Sub(vec{0, a.moveOffset(), 0}), p.Rotation[0], p.Rotation[1], p.Rotation[2]
			a.OnGround = p.Flags&packet.MoveFlagOnGround != 0
			if p.Flags&packet.MoveFlagTeleport != 0 {
				a.placed = false
			}
		}
	case *packet.MoveActorDelta:
		s.moveDelta(p)
	case *packet.CorrectPlayerMovePrediction:
		if p.PredictionType == packet.PredictionTypePlayer {
			s.pos, s.velocity, s.ground = finiteVec(p.Position), finiteVec(p.Delta), p.OnGround
		}
		s.corrections++
	case *packet.ServerPlayerPostMovePosition:
		at := finiteVec(p.Position)
		s.serverPos = &at
	case *packet.UpdateAttributes:
		s.attributes(p)
	case *packet.MobEquipment:
		s.equip(p)
	case *packet.MobArmourEquipment:
		if a := s.actorOrSelf(p.EntityRuntimeID); a != nil {
			a.equipment[slotHead], a.equipment[slotChest], a.equipment[slotLegs], a.equipment[slotFeet], a.equipment[slotBody] =
				p.Helmet, p.Chestplate, p.Leggings, p.Boots, p.Body
		}
	case *packet.SetActorLink:
		s.addLinks([]protocol.EntityLink{p.EntityLink})
	case *packet.SetPassengerOfBlock:
		a := s.byUnique(p.PassengerUniqueID)
		if p.PassengerUniqueID == s.data.EntityUniqueID {
			a = s.self()
		}
		if a != nil {
			data, ok := p.Data.Value()
			if ok {
				s.sitOnBlock(a, &data)
			} else {
				s.sitOnBlock(a, nil)
			}
		}
	case *packet.Animate:
		s.animate(p)
	case *packet.AnimateEntity:
		s.animateEntity(p)
	case *packet.ActorEvent:
		s.actorEvent(p)
	case *packet.MobEffect:
		s.mobEffect(p)
	case *packet.Emote:
		if a := s.actorOrSelf(p.EntityRuntimeID); a != nil {
			a.Emote = clip(p.EmoteID, 128)
			a.emoteUntil = s.tick + uint64(max(20, min(p.EmoteLength, 1200)))
			a.notice("emote", int32(min(p.EmoteLength, math.MaxInt32)), s.tick)
		}
	case *packet.PlayerUpdateEntityOverrides:
		s.overrideProperty(p)
	case *packet.ChangeMobProperty:
		s.changeProperty(p)
	case *packet.PlayerList:
		s.playerList(p)
	case *packet.PlayerSkin:
		s.changeSkin(p)
	case *packet.MovementEffect:
		s.note("MovementEffect", object{"type": p.Type, "duration": p.Duration, "self": p.EntityRuntimeID == own})
	case *packet.SetLastHurtBy:
		s.note("SetLastHurtBy", object{"entity_type": p.EntityType})
	case *packet.PlayerLocation:
		s.screen.playerLocation(p)
	default:
		return false, nil
	}
	return true, nil
}

// self is the local player as an entity: what the server sets on it, for its
// own body, its hands and the queries of its animations.
func (s *session) self() *actor {
	if s.own == nil {
		s.own = &actor{ID: s.data.EntityRuntimeID, unique: s.data.EntityUniqueID, Kind: "minecraft:player", Width: .6, Height: 1.8}
		s.own.Unique = formatID(s.own.unique)
	}
	return s.own
}

func (s *session) actorOrSelf(id uint64) *actor {
	if id == s.data.EntityRuntimeID {
		return s.self()
	}
	return s.actors[id]
}

func (s *session) movePlayer(p *packet.MovePlayer) {
	if p.EntityRuntimeID == s.data.EntityRuntimeID {
		s.pos, s.yaw, s.pitch, s.ground = finiteVec(p.Position), p.Yaw, p.Pitch, p.OnGround
		s.velocity = vec{}
		if p.Mode == packet.MoveModeTeleport {
			s.teleport = true
			s.teleports++
		}
		return
	}
	a := s.actors[p.EntityRuntimeID]
	if a == nil {
		return
	}
	a.HeadYaw, a.Pitch, a.OnGround = p.HeadYaw, p.Pitch, p.OnGround
	a.Yaw = p.Yaw
	if p.Mode == packet.MoveModeRotation {
		return
	}
	a.Position = finiteVec(p.Position).Sub(vec{0, a.moveOffset(), 0})
	if p.Mode == packet.MoveModeTeleport || p.Mode == packet.MoveModeReset {
		a.placed = false
	}
}

// moveOffset is how high over its feet the packets that move an entity have its
// position. The packet that adds it has the feet themselves.
func (a *actor) moveOffset() float32 {
	switch a.Kind {
	case "minecraft:player":
		return eyeHeight
	case "minecraft:tnt", "minecraft:falling_block":
		return .49
	case "minecraft:item":
		return .125
	}
	return 0
}

func (s *session) moveDelta(p *packet.MoveActorDelta) {
	a := s.actors[p.EntityRuntimeID]
	if a == nil {
		return
	}
	for dst, v := range map[*float32]protocol.Optional[float32]{&a.Pitch: p.RotationX, &a.Yaw: p.RotationY, &a.HeadYaw: p.RotationYHead} {
		if f, ok := v.Value(); ok {
			*dst = float32(finite(float64(f)))
		}
	}
	for i, v := range []protocol.Optional[float32]{p.PositionX, p.PositionY, p.PositionZ} {
		if n, ok := v.Value(); ok {
			a.Position[i] = n
		}
	}
	a.Position = finiteVec(a.Position)
	if _, ok := p.PositionY.Value(); ok {
		a.Position[1] -= a.moveOffset()
	}
	a.OnGround = p.OnGround
	if p.ForceMove || p.ForceMoveLocalEntity {
		a.placed = false
	}
}

func (s *session) attributes(p *packet.UpdateAttributes) {
	a := s.actorOrSelf(p.EntityRuntimeID)
	if a == nil {
		return
	}
	for _, attr := range p.Attributes[:min(len(p.Attributes), 256)] {
		a.setAttribute(attr.Name, attr.Value, attr.Max)
		if p.EntityRuntimeID != s.data.EntityRuntimeID {
			continue
		}
		switch attr.Name {
		case "minecraft:health":
			s.setHealth(attr.Value)
		case "minecraft:player.hunger":
			s.food = attr.Value
		}
	}
}

func (s *session) equip(p *packet.MobEquipment) {
	a := s.actorOrSelf(p.EntityRuntimeID)
	if a == nil {
		return
	}
	slot := slotMainHand
	if p.WindowID == protocol.WindowIDOffHand {
		slot = slotOffHand
	}
	a.equipment[slot] = p.NewItem
	if p.HotBarSlot > 8 && (a == s.own || a.Kind == "minecraft:player") {
		s.assert("hotbar", "MobEquipment", "player "+a.Name+" ("+a.Unique+")", "hotbar slot %d is selected, and there are 0 to 8", p.HotBarSlot)
	}
	if a == s.own && slot == slotMainHand && p.HotBarSlot < 9 {
		s.held = int(p.HotBarSlot)
		if slots := s.inventory[protocol.WindowIDInventory]; s.held < len(slots) {
			slots[s.held] = p.NewItem
		}
	}
}

// heldStack is the stack in the local player's hand.
func (s *session) heldStack() protocol.ItemInstance {
	if slots := s.inventory[protocol.WindowIDInventory]; s.held < len(slots) {
		return slots[s.held]
	}
	return protocol.ItemInstance{}
}

const swingTicks = 6

func (s *session) animate(p *packet.Animate) {
	a := s.actorOrSelf(p.EntityRuntimeID)
	if a == nil {
		return
	}
	switch p.ActionType {
	case packet.AnimateActionSwingArm:
		a.swing, a.swingTicks = s.tick, swingTicks
		a.notice("swing", int32(p.SwingSource), s.tick)
	case packet.AnimateActionStopSleep:
		a.notice("wake", 0, s.tick)
	case packet.AnimateActionCriticalHit, packet.AnimateActionMagicCriticalHit:
		name := "critical_hit"
		if p.ActionType == packet.AnimateActionMagicCriticalHit {
			name = "magic_critical_hit"
		}
		a.notice(name, int32(finite(float64(p.Data))), s.tick)
		s.burst(name, a.Position.Add(vec{0, a.Height * .6, 0}), 0)
	}
}

// The events that a client shows by itself. The others are kept by number.
var actorEventNames = map[byte]string{
	packet.ActorEventJump: "jump", packet.ActorEventHurt: "hurt", packet.ActorEventDeath: "death", packet.ActorEventStartAttacking: "start_attacking",
	packet.ActorEventStopAttacking: "stop_attacking", packet.ActorEventTamingFailed: "taming_failed", packet.ActorEventTamingSucceeded: "taming_succeeded",
	packet.ActorEventShakeWetness: "shake_wetness", packet.ActorEventUseItem: "use_item", packet.ActorEventEatGrass: "eat_grass",
	packet.ActorEventFishhookBubble: "fishhook_bubble", packet.ActorEventFishhookFishPosition: "fishhook_fish_position",
	packet.ActorEventFishhookHookTime: "fishhook_hook_time", packet.ActorEventFishhookTease: "fishhook_tease", packet.ActorEventSquidFleeing: "squid_fleeing",
	packet.ActorEventZombieConverting: "zombie_converting", packet.ActorEventPlayAmbient: "play_ambient", packet.ActorEventSpawnAlive: "spawn_alive",
	packet.ActorEventStartOfferFlower: "start_offer_flower", packet.ActorEventStopOfferFlower: "stop_offer_flower", packet.ActorEventLoveHearts: "love_hearts",
	packet.ActorEventVillagerAngry: "villager_angry", packet.ActorEventVillagerHappy: "villager_happy", packet.ActorEventWitchHatMagic: "witch_hat_magic",
	packet.ActorEventFireworksExplode: "fireworks_explode", packet.ActorEventInLoveHearts: "in_love_hearts",
	packet.ActorEventSilverfishMergeAnimation: "silverfish_merge", packet.ActorEventGuardianAttackSound: "guardian_attack_sound",
	packet.ActorEventDrinkPotion: "drink_potion", packet.ActorEventThrowPotion: "throw_potion", packet.ActorEventCartWithPrimeTNT: "prime_tnt_cart",
	packet.ActorEventPrimeCreeper: "prime_creeper", packet.ActorEventAirSupply: "air_supply", packet.ActorEventAddPlayerLevels: "add_player_levels",
	packet.ActorEventGuardianMiningFatigue: "guardian_mining_fatigue", packet.ActorEventAgentSwingArm: "agent_swing_arm",
	packet.ActorEventDragonStartDeathAnim: "dragon_death", packet.ActorEventGroundDust: "ground_dust", packet.ActorEventShake: "shake",
	packet.ActorEventFeed: "feed", packet.ActorEventBabyEat: "baby_eat", packet.ActorEventInstantDeath: "instant_death",
	packet.ActorEventNotifyTrade: "notify_trade", packet.ActorEventLeashDestroyed: "leash_destroyed", packet.ActorEventCaravanUpdated: "caravan_updated",
	packet.ActorEventTalismanActivate: "talisman_activate", packet.ActorEventUpdateStructureFeature: "update_structure_feature",
	packet.ActorEventPlayerSpawnedMob: "player_spawned_mob", packet.ActorEventPuke: "puke", packet.ActorEventUpdateStackSize: "update_stack_size",
	packet.ActorEventStartSwimming: "start_swimming", packet.ActorEventBalloonPop: "balloon_pop", packet.ActorEventTreasureHunt: "treasure_hunt",
	packet.ActorEventSummonAgent: "summon_agent", packet.ActorEventFinishedChargingItem: "finished_charging_item",
	packet.ActorEventLandedOnGround: "landed_on_ground", packet.ActorEventActorGrowUp: "grow_up", packet.ActorEventVibrationDetected: "vibration_detected",
	packet.ActorEventDrinkMilk: "drink_milk", packet.ActorEventWetnessStop: "wetness_stop", packet.ActorEventKineticDamageDealt: "kinetic_damage_dealt",
	packet.ActorEventHurtWithoutReceivingDamage: "hurt_without_damage",
}

// The particles that a client adds to an event by itself.
var eventBursts = map[string]string{"love_hearts": "heart", "in_love_hearts": "heart", "taming_succeeded": "heart", "taming_failed": "smoke",
	"villager_happy": "happy", "villager_angry": "angry", "witch_hat_magic": "magic", "ground_dust": "smoke", "talisman_activate": "totem",
	"fireworks_explode": "firework", "death": "smoke"}

const deathTicks = 20

func (s *session) actorEvent(p *packet.ActorEvent) {
	a := s.actorOrSelf(p.EntityRuntimeID)
	if a == nil {
		return
	}
	name := actorEventNames[p.EventType]
	if name == "" {
		name = "event_" + formatNumber(float64(p.EventType))
	}
	a.notice(name, p.EventData, s.tick)
	switch p.EventType {
	case packet.ActorEventHurt, packet.ActorEventHurtWithoutReceivingDamage:
		a.hurtUntil = s.tick + hurtTicks
	case packet.ActorEventDeath, packet.ActorEventInstantDeath:
		a.died = s.tick
	case packet.ActorEventSpawnAlive:
		a.died = 0
	case packet.ActorEventStartAttacking, packet.ActorEventAgentSwingArm:
		a.swing, a.swingTicks = s.tick, swingTicks
	case packet.ActorEventUpdateStackSize:
		if p.EventData >= 0 {
			a.stack.Count = uint16(min(p.EventData, math.MaxUint16))
		}
	case packet.ActorEventTalismanActivate:
		if a == s.own {
			s.screen.totem(s.tick)
		}
	}
	if kind := eventBursts[name]; kind != "" {
		at := a.Position.Add(vec{0, a.Height * .7, 0})
		if a == s.own {
			at = s.pos
		}
		if set, ok := p.FireAtPosition.Value(); ok {
			at = finiteVec(set)
		}
		s.burst(kind, at, 0)
	}
}

func effectName(id int32) string {
	if id > 0 && int(id) < len(effectNames) {
		return effectNames[id]
	}
	return "effect_" + formatNumber(float64(id))
}

func (s *session) mobEffect(p *packet.MobEffect) {
	a := s.actorOrSelf(p.EntityRuntimeID)
	if a == nil {
		return
	}
	if p.Operation == packet.MobEffectRemove {
		delete(a.effects, p.EffectType)
		return
	}
	if a.effects == nil {
		a.effects = map[int32]*mobEffect{}
	}
	if len(a.effects) < 64 {
		a.effects[p.EffectType] = &mobEffect{ID: p.EffectType, Name: effectName(p.EffectType), Amplifier: p.Amplifier, Ticks: p.Duration,
			Particles: p.Particles, Ambient: p.Ambient, until: s.tick + uint64(max(0, p.Duration))}
	}
}

func (a *actor) effect(id int32, tick uint64) *mobEffect {
	if e := a.effects[id]; e != nil && (e.Ticks < 0 || tick < e.until) {
		return e
	}
	return nil
}

func (a *actor) activeEffects(tick uint64) []mobEffect {
	var out []mobEffect
	for id, e := range a.effects {
		if e.Ticks >= 0 && tick >= e.until {
			delete(a.effects, id)
			continue
		}
		left := *e
		if e.Ticks >= 0 {
			left.Ticks = int32(e.until - tick)
		}
		out = append(out, left)
	}
	slices.SortFunc(out, func(a, b mobEffect) int { return int(a.ID) - int(b.ID) })
	return out
}

// Overrides replace a property on this client only, until they are removed.
func (s *session) overrideProperty(p *packet.PlayerUpdateEntityOverrides) {
	a := s.byUnique(p.EntityUniqueID)
	if p.EntityUniqueID == s.data.EntityUniqueID {
		a = s.self()
	}
	if a == nil {
		return
	}
	switch p.Type {
	case packet.PlayerUpdateEntityOverridesTypeClearAll:
		a.overrides = nil
	case packet.PlayerUpdateEntityOverridesTypeRemove:
		delete(a.overrides, p.PropertyIndex)
	default:
		if a.overrides == nil {
			a.overrides = map[uint32]any{}
		}
		if len(a.overrides) >= 1024 {
			return
		}
		if p.Type == packet.PlayerUpdateEntityOverridesTypeInt {
			a.overrides[p.PropertyIndex] = p.IntValue
		} else {
			a.overrides[p.PropertyIndex] = p.FloatValue
		}
	}
}

func (s *session) changeProperty(p *packet.ChangeMobProperty) {
	a := s.byUnique(p.EntityUniqueID)
	if a == nil {
		return
	}
	name := strings.ToLower(clip(p.Property, 256))
	kind := int32(-1)
	for _, d := range s.propertyDefs[a.Kind] {
		if d.name == name {
			kind = d.kind
		}
	}
	var v any
	switch {
	case kind == 2 || kind < 0 && p.BoolValue:
		v = p.BoolValue
	case kind == 3 || kind < 0 && p.StringValue != "":
		v = clip(p.StringValue, 256)
	case kind == 1 || kind < 0 && p.FloatValue != 0:
		v = finite(float64(p.FloatValue))
	default:
		v = float64(p.IntValue)
	}
	if a.Properties == nil {
		a.Properties = map[string]any{}
	}
	if _, known := a.Properties[name]; known || len(a.Properties) < 1024 {
		a.Properties[name] = v
	}
}
