package bedrock

import (
	"math"
	"slices"
	"strings"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// The queries of the format beyond those in molang.go.

// flagQueries read one flag of an entity.
var flagQueries = map[string]int{
	"is_sneaking": protocol.EntityDataFlagSneaking, "is_riding": protocol.EntityDataFlagRiding, "is_sprinting": protocol.EntityDataFlagSprinting,
	"is_using_item": protocol.EntityDataFlagUsingItem, "is_invisible": protocol.EntityDataFlagInvisible, "is_in_love": protocol.EntityDataFlagInLove,
	"is_saddled": protocol.EntityDataFlagSaddled, "is_powered": protocol.EntityDataFlagPowered, "is_ignited": protocol.EntityDataFlagIgnited,
	"is_baby": protocol.EntityDataFlagBaby, "is_critical": protocol.EntityDataFlagCritical, "is_silent": protocol.EntityDataFlagSilent,
	"is_wall_climbing": protocol.EntityDataFlagWallClimbing, "can_climb": protocol.EntityDataFlagClimb, "can_swim": protocol.EntityDataFlagSwim,
	"can_fly": protocol.EntityDataFlagFly, "can_walk": protocol.EntityDataFlagWalk, "is_resting": protocol.EntityDataFlagResting,
	"is_sitting": protocol.EntityDataFlagSitting, "is_angry": protocol.EntityDataFlagAngry, "is_interested": protocol.EntityDataFlagInterested,
	"is_charged": protocol.EntityDataFlagCharged, "is_tamed": protocol.EntityDataFlagTamed, "is_orphaned": protocol.EntityDataFlagOrphaned,
	"is_leashed": protocol.EntityDataFlagLeashed, "is_sheared": protocol.EntityDataFlagSheared, "is_gliding": protocol.EntityDataFlagGliding,
	"is_elder": protocol.EntityDataFlagElder, "is_breathing": protocol.EntityDataFlagBreathing, "is_chested": protocol.EntityDataFlagChested,
	"is_stackable": protocol.EntityDataFlagStackable, "show_bottom": protocol.EntityDataFlagShowBottom, "is_standing": protocol.EntityDataFlagStanding,
	"is_shaking": protocol.EntityDataFlagShaking, "is_idling": protocol.EntityDataFlagIdling, "is_casting": protocol.EntityDataFlagCasting,
	"is_charging": protocol.EntityDataFlagCharging, "can_power_jump": protocol.EntityDataFlagPowerJump, "can_dash": protocol.EntityDataFlagDash,
	"is_lingering": protocol.EntityDataFlagLingering, "has_collision": protocol.EntityDataFlagHasCollision, "has_gravity": protocol.EntityDataFlagHasGravity,
	"is_fire_immune": protocol.EntityDataFlagFireImmune, "is_dancing": protocol.EntityDataFlagDancing, "is_enchanted": protocol.EntityDataFlagEnchanted,
	"is_transforming": protocol.EntityDataFlagTransforming, "can_damage_nearby_mobs": protocol.EntityDataFlagDamageNearbyMobs,
	"is_swimming": protocol.EntityDataFlagSwimming, "is_bribed": protocol.EntityDataFlagBribed, "is_pregnant": protocol.EntityDataFlagPregnant,
	"is_laying_egg": protocol.EntityDataFlagLayingEgg, "is_eating": protocol.EntityDataFlagEating, "is_laying_down": protocol.EntityDataFlagLayingDown,
	"is_sneezing": protocol.EntityDataFlagSneezing, "is_rolling": protocol.EntityDataFlagRolling, "is_scared": protocol.EntityDataFlagScared,
	"blocking": protocol.EntityDataFlagBlocking, "is_sleeping": protocol.EntityDataFlagSleeping, "is_illager_captain": protocol.EntityDataFlagCaptain,
	"is_stunned": protocol.EntityDataFlagStunned, "is_roaring": protocol.EntityDataFlagRoaring, "is_delayed_attacking": protocol.EntityDataFlagDelayedAttack,
	"is_avoiding_mobs": protocol.EntityDataFlagAvoidingMobs, "is_avoiding_block": protocol.EntityDataFlagAvoidingBlock,
	"facing_target_to_range_attack": protocol.EntityDataFlagFacingTargetToRangeAttack, "is_in_ui": protocol.EntityDataFlagInUI,
	"is_stalking": protocol.EntityDataFlagStalking, "is_emoting": protocol.EntityDataFlagEmoting, "is_celebrating": protocol.EntityDataFlagCelebrating,
	"is_admiring": protocol.EntityDataFlagAdmiring, "is_celebrating_special": protocol.EntityDataFlagCelebratingSpecial,
	"out_of_control": protocol.EntityDataFlagOutOfControl, "is_ram_attacking": protocol.EntityDataFlagRamAttack, "is_playing_dead": protocol.EntityDataFlagPlayingDead,
	"is_croaking": protocol.EntityDataFlagCroaking, "is_eating_mob": protocol.EntityDataFlagDigestMob, "is_jump_goal_jumping": protocol.EntityDataFlagJumpGoal,
	"is_emerging": protocol.EntityDataFlagEmerging, "is_sniffing": protocol.EntityDataFlagSniffing, "is_digging": protocol.EntityDataFlagDigging,
	"is_sonic_boom": protocol.EntityDataFlagSonicBoom, "has_dash_cooldown": protocol.EntityDataFlagHasDashTimeout, "is_searching": protocol.EntityDataFlagSearching,
	"is_crawling": protocol.EntityDataFlagCrawling, "timer_flag_1": protocol.EntityDataFlagTimerFlag1, "timer_flag_2": protocol.EntityDataFlagTimerFlag2,
	"timer_flag_3": protocol.EntityDataFlagTimerFlag3, "is_onfire": protocol.EntityDataFlagOnFire,
	"is_scenting": protocol.EntityDataFlagScenting, "is_rising": protocol.EntityDataFlagRising, "is_feeling_happy": protocol.EntityDataFlagFeelingHappy,
}

// What this client does not work out. These read zero, and a model that uses
// one lists it under its problems.
var silentQueries = []string{"above_top_solid", "anger_level", "average_frame_time", "base_swing_duration", "block_face", "block_has_all_tags", "block_has_any_tag",
	"block_neighbor_has_all_tags", "block_neighbor_has_any_tag", "bone_orientation_matrix", "bone_orientation_trs", "cape_flap_amount", "cardinal_block_face_placed_on",
	"combine_entities", "current_squish_value", "dash_cooldown_progress", "debug_output", "entity_biome_has_all_tags", "entity_biome_has_any_tags", "eye_target_x_rotation",
	"eye_target_y_rotation", "fuse_time", "get_actor_info_id", "get_animation_frame", "get_level_seed_based_fraction", "get_locator_offset", "get_pack_setting",
	"get_root_locator_offset", "had_component_group", "has_all_biome_tags", "has_any_biome_tags", "has_any_family", "has_any_leashed_entity_of_type", "has_biome_tag",
	"head_roll_angle", "heartbeat_interval", "heartbeat_phase", "heightmap", "hurt_direction", "invulnerable_ticks", "is_attached_to_entity", "is_ghost", "is_grazing",
	"is_pack_setting_enabled", "is_pack_setting_selected", "is_shaking_wetness", "is_shield_powered", "kinetic_weapon_damage_duration",
	"kinetic_weapon_delay", "kinetic_weapon_dismount_duration", "kinetic_weapon_knockback_duration", "last_frame_time", "last_hit_by_player", "leashed_entity_count",
	"lie_amount", "life_span", "lod_index", "maximum_frame_time", "minimum_frame_time", "modified_swing_duration", "noise", "overlay_alpha", "previous_squish_value",
	"relative_block_has_all_tags", "relative_block_has_any_tag", "ride_body_x_rotation", "rider_body_x_rotation", "roll_counter", "server_memory_tier",
	"shake_angle", "shake_time", "shield_blocking_bob", "sit_amount", "sleep_rotation", "sneeze_counter", "spellcolor", "spellcolor.r", "spellcolor.g", "spellcolor.b", "spellcolor.a", "standing_scale", "swell_amount",
	"swelling_dir", "tail_angle", "texture_frame_index", "ticks_since_last_kinetic_weapon_hit", "time_since_last_vibration_detection", "touch_only_affects_hotbar",
	"unhappy_counter", "wing_flap_position", "wing_flap_speed", "yaw_speed", "get_relative_block_state"}

func init() {
	for name := range flagQueries {
		molangQueries[name] = 0
	}
	for _, name := range silentQueries {
		molangQueries[name] = -1
	}
	for name, arity := range map[string]int{
		"all": -1, "any": -1, "approx_eq": -1, "in_range": 3, "count": -1, "log": 1,
		"block_state": 1, "block_property": 1, "has_block_state": 1, "has_block_property": 1,
		"effect_emitter_count": 0, "effect_particle_count": 0, "total_emitter_count": 0, "total_particle_count": 0, "distance_from_camera": 0,
		"is_in_water": 0, "is_in_lava": 0, "is_in_water_or_rain": 0, "is_in_contact_with_water": 0, "head_is_in_water": 0,
		"surface_particle_color": -1, "surface_particle_texture_coordinate": -1, "surface_particle_texture_size": -1,
		"moon_phase": 0, "moon_brightness": 0, "camera_rotation": 1, "rotation_to_camera": 1, "camera_distance_range_lerp": 2,
		"client_max_render_distance": 0, "client_memory_tier": 0, "graphics_mode_is_any": -1, "last_input_mode_is_any": -1,
		"is_item_name_any": -1, "is_item_equipped": -1, "get_equipped_item_name": -1, "equipped_item_any_tag": -1, "equipped_item_all_tags": -1,
		"equipped_item_is_attachable": -1, "item_slot_to_bone_name": 1, "equipment_count": 0, "has_armor_slot": 1, "armor_material_slot": 1,
		"armor_color_slot": -1, "armor_texture_slot": 1, "armor_damage_slot": 1, "has_head_gear": 0, "is_selected_item": 0,
		"main_hand_item_use_duration": 0, "main_hand_item_max_duration": 0, "item_remaining_use_duration": -1, "item_is_charged": -1, "item_in_use_duration": 0, "item_max_use_duration": 0,
		"cooldown_time": -1, "cooldown_time_remaining": -1, "is_cooldown_category": -1, "max_durability": 0, "remaining_durability": 0,
		"all_tags": -1, "any_tag": -1, "is_attached": 0, "owner_identifier": 0, "is_owner_identifier_any": -1, "is_name_any": -1, "get_name": 0,
		"has_rider": 0, "has_player_rider": 0, "is_riding_any_entity_of_type": -1, "has_owner": 0, "has_target": 0, "has_cape": 0, "is_persona_or_premium_skin": 0,
		"is_local_player": 0, "is_spectator": 0, "is_on_screen": 0, "is_jumping": 0, "is_levitating": 0, "is_carrying_block": 0,
		"is_standing_on_ground": 0, "vertical_speed": 0, "modified_move_speed": 0, "movement_direction": 1, "walk_distance": 0,
		"body_x_rotation": 0, "head_x_rotation": -1, "ride_body_y_rotation": 0, "ride_head_x_rotation": 0, "ride_head_y_rotation": -1,
		"rider_body_y_rotation": 1, "rider_head_x_rotation": 1, "rider_head_y_rotation": -1, "cardinal_facing": 0, "cardinal_facing_2d": 0, "cardinal_player_facing": 0,
		"on_fire_time": 0, "death_ticks": 0, "player_level": 0, "model_scale": 0, "trade_tier": 0, "max_trade_tier": 0, "structural_integrity": 0,
		"bone_aabb": 1, "bone_origin": 1, "bone_rotation": 1, "get_default_bone_pivot": 2, "key_frame_lerp_time": 0, "swim_amount": 0,
		"entity_biome_has_any_identifier": -1, "scoreboard": 1,
	} {
		molangQueries[name] = arity
	}
}

func arg(args []value, i int) value {
	if i < len(args) {
		return args[i]
	}
	return value{}
}

// commonQuery answers the queries that only look at their arguments.
func commonQuery(name string, args []value) (value, bool) {
	switch name {
	case "all", "any":
		if len(args) < 2 {
			return value{}, true
		}
		for _, a := range args[1:] {
			if same := a.equal(args[0]); same == (name == "any") {
				return boolean(same), true
			}
		}
		return boolean(name == "all"), true
	case "approx_eq":
		for _, a := range args[min(1, len(args)):] {
			if math.Abs(a.n-args[0].n) > 1e-6 {
				return value{}, true
			}
		}
		return num(1), true
	case "in_range":
		return boolean(args[0].n >= args[1].n && args[0].n <= args[2].n), true
	case "count":
		n := 0
		for _, a := range args {
			if a.list != nil {
				n += len(a.list)
			} else {
				n++
			}
		}
		return num(float64(n)), true
	case "log":
		return arg(args, 0), true
	}
	return value{}, false
}

var itemSlots = map[string]int{"slot.weapon.mainhand": slotMainHand, "slot.weapon.offhand": slotOffHand, "slot.armor.head": slotHead, "slot.armor.chest": slotChest,
	"slot.armor.legs": slotLegs, "slot.armor.feet": slotFeet, "slot.armor.body": slotBody, "main_hand": slotMainHand, "off_hand": slotOffHand, "head": slotHead,
	"chest": slotChest, "legs": slotLegs, "feet": slotFeet, "body": slotBody}

// boneOfSlot is the bone that an item of a slot belongs to.
var boneOfSlot = [7]string{"rightitem", "leftitem", "head", "body", "leggings", "feet", "body"}

// slotStack reads the item of a slot by the names that commands use.
func (h *actorHost) slotStack(slot string, index int) (itemStack, bool) {
	s, a := h.a.s, h.a.actor
	if a == nil || s == nil {
		return itemStack{}, false
	}
	slot = strings.ToLower(slot)
	if a == s.own {
		slots := s.slots(protocol.WindowIDInventory)
		switch slot {
		case "slot.hotbar", "slot.inventory":
			if slot == "slot.inventory" {
				index += 9
			}
			if index < 0 || index >= len(slots) {
				return itemStack{}, true
			}
			return slots[index].Stack, true
		}
	}
	i, ok := itemSlots[slot]
	if !ok {
		return itemStack{}, false
	}
	return s.worn(a, i), true
}

// worn is what an entity has in one of its equipment slots.
func (s *session) worn(a *actor, slot int) itemStack {
	if a == s.own && slot == slotMainHand {
		return s.heldStack().Stack
	}
	if a == s.own && slot == slotOffHand {
		if slots := s.slots(protocol.WindowIDOffHand); len(slots) > 0 {
			return slots[0].Stack
		}
	}
	return a.equipment[slot].Stack
}

func handSlot(v value) int {
	if v.n == 1 || v.s == "off_hand" {
		return slotOffHand
	}
	return slotMainHand
}

func (h *actorHost) itemQuery(name string, args []value) (value, bool) {
	a, s := h.a.actor, h.a.s
	if a == nil || s == nil {
		return value{}, false
	}
	stackName := func(stack itemStack) string {
		if stack.Count == 0 {
			return ""
		}
		return s.itemName(stack.NetworkID)
	}
	tags := func(stack itemStack) []string {
		if d := s.registry.items[stackName(stack)]; d != nil {
			return d.Tags
		}
		return nil
	}
	hasTags := func(stack itemStack, want []value, all bool) value {
		have := tags(stack)
		for _, t := range want {
			if found := slices.Contains(have, t.s); found != all {
				return boolean(found)
			}
		}
		return boolean(all && len(want) > 0)
	}
	switch name {
	case "is_item_name_any":
		rest := args[min(1, len(args)):]
		index := 0
		if len(rest) > 0 && !rest[0].str {
			index, rest = int(rest[0].n), rest[1:]
		}
		stack, ok := h.slotStack(arg(args, 0).s, index)
		if !ok {
			h.m.problem("query.is_item_name_any: this client does not know slot %s of %s", clip(arg(args, 0).s, 64), h.m.entity.id)
			return value{}, true
		}
		have := stackName(stack)
		for _, want := range rest {
			if want.s == have || want.s != "" && shortName(want.s) == shortName(have) {
				return num(1), true
			}
		}
		return value{}, true
	case "is_item_equipped", "is_selected_item":
		return boolean(s.worn(a, handSlot(arg(args, 0))).Count > 0), true
	case "get_equipped_item_name":
		return text(shortName(stackName(s.worn(a, handSlot(arg(args, 0)))))), true
	case "equipped_item_any_tag", "equipped_item_all_tags":
		stack, _ := h.slotStack(arg(args, 0).s, 0)
		return hasTags(stack, args[min(1, len(args)):], name == "equipped_item_all_tags"), true
	case "item_is_charged":
		stack := h.m.item
		if !h.attached() || len(args) > 0 {
			stack = s.worn(a, handSlot(arg(args, 0)))
		}
		return boolean(stack.Count > 0 && stack.NBTData["chargedItem"] != nil), true
	case "all_tags", "any_tag":
		return hasTags(h.m.item, args, name == "all_tags"), true
	case "equipped_item_is_attachable":
		return boolean(s.assets != nil && s.assets.attachables[stackName(s.worn(a, handSlot(arg(args, 0))))] != nil), true
	case "item_slot_to_bone_name":
		if i, ok := itemSlots[strings.ToLower(args[0].s)]; ok {
			return text(boneOfSlot[i]), true
		}
		if args[0].s == "" {
			return text(boneOfSlot[max(0, min(len(boneOfSlot)-1, int(args[0].n)))]), true
		}
		return text(""), true
	case "equipment_count":
		n := 0
		for i := slotHead; i <= slotBody; i++ {
			n += boolInt(a.equipment[i].Stack.Count > 0)
		}
		return num(float64(n)), true
	case "has_head_gear":
		return boolean(a.equipment[slotHead].Stack.Count > 0), true
	case "has_armor_slot", "armor_material_slot", "armor_texture_slot", "armor_damage_slot":
		stack := a.equipment[max(slotHead, min(slotBody, slotHead+int(args[0].n)))].Stack
		switch name {
		case "has_armor_slot":
			return boolean(stack.Count > 0), true
		case "armor_damage_slot":
			return num(nbtFloat(stack.NBTData["Damage"], 0)), true
		}
		if stack.Count == 0 {
			return num(-1), true
		}
		for i, material := range []string{"leather", "chainmail", "iron", "diamond", "golden", "elytra", "turtle", "netherite"} {
			if strings.Contains(stackName(stack), material) {
				return num(float64(i)), true
			}
		}
		return value{}, true
	case "armor_color_slot":
		stack := a.equipment[max(slotHead, min(slotBody, slotHead+int(arg(args, 0).n)))].Stack
		undyed := 0xffffff
		if stack.Count > 0 && strings.Contains(stackName(stack), "leather") {
			undyed = 0xa06540
		}
		c := uint32(nbtInt(stack.NBTData["customColor"], undyed))
		if len(args) > 1 {
			return num(float64(c>>(16-8*min(3, uint(max(0, args[1].n))))&255) / 255), true
		}
		return num(float64(c & 0xffffff)), true
	case "main_hand_item_use_duration", "item_in_use_duration":
		return num(h.useSeconds()), true
	case "main_hand_item_max_duration", "item_max_use_duration":
		return num(h.useLength()), true
	case "item_remaining_use_duration":
		if !h.using() {
			return value{}, true
		}
		most := h.useLength()
		left := max(0, most-h.useSeconds())
		if scale := arg(args, 1).n; scale != 0 && most > 0 {
			return num(left / most * scale), true
		}
		return num(left), true
	case "max_durability", "remaining_durability":
		stack := h.m.item
		if stack.Count == 0 {
			stack = s.worn(a, slotMainHand)
		}
		d := s.registry.items[stackName(stack)]
		if d == nil {
			return value{}, true
		}
		if name == "max_durability" {
			return num(float64(d.Durability)), true
		}
		return num(float64(d.Durability) - nbtFloat(stack.NBTData["Damage"], 0)), true
	case "cooldown_time", "cooldown_time_remaining", "is_cooldown_category":
		if a != s.own {
			return value{}, true
		}
		if name == "is_cooldown_category" {
			stack, _ := h.slotStack(arg(args, 1).s, 0)
			if d := s.registry.items[stackName(stack)]; d != nil {
				return boolean(nbtString(nbtMap(d.Components["minecraft:cooldown"])["category"]) == args[0].s), true
			}
			return value{}, true
		}
		best := 0.0
		for category, c := range s.cooldowns {
			if want := arg(args, 0).s; want != "" && want != category {
				continue
			}
			t := float64(c.ticks)
			if name == "cooldown_time_remaining" {
				t = max(0, float64(c.start+c.ticks)-float64(s.tick))
			}
			best = max(best, t*tickSeconds)
		}
		return num(best), true
	}
	return value{}, false
}

func (h *actorHost) using() bool {
	if h.a.actor == h.a.s.own {
		return h.a.s.using
	}
	return h.a.actor.flag(protocol.EntityDataFlagUsingItem)
}

func (h *actorHost) useSeconds() float64 {
	if !h.using() {
		return 0
	}
	if h.a.actor == h.a.s.own {
		return float64(h.a.s.tick-h.a.s.useSince) * tickSeconds
	}
	return h.m.useTime
}

func (h *actorHost) useLength() float64 {
	stack := h.a.s.worn(h.a.actor, slotMainHand)
	if d := h.a.s.registry.items[h.a.s.itemName(stack.NetworkID)]; d != nil && d.UseSeconds > 0 {
		return d.UseSeconds
	}
	if stack.Count == 0 {
		return 0
	}
	return 1.6
}

// more answers what actorHost.query does not.
func (h *actorHost) more(name string, args []value) value {
	if v, ok := commonQuery(name, args); ok {
		return v
	}
	a, s := h.a.actor, h.a.s
	if bit, ok := flagQueries[name]; ok {
		return boolean(a != nil && a.flag(bit) || name == "is_sneaking" && s != nil && a == s.own && s.sneak)
	}
	if v, ok := h.itemQuery(name, args); ok {
		return v
	}
	if a == nil || s == nil {
		return value{}
	}
	eye, _, _ := s.eye()
	feet := h.a.position
	liquid := func(y float32) string { return s.liquidAt(floor(feet[0]), floor(feet[1]+y), floor(feet[2])) }
	riding := func() *actor {
		if l, ok := s.links[a.unique]; ok {
			return s.riderOf(l.RiddenEntityUniqueID)
		}
		return nil
	}
	rider := func(i value) *actor {
		if n := int(i.n); n >= 0 && n < len(a.Riders) {
			for _, other := range s.actors {
				if other.Unique == a.Riders[n] {
					return other
				}
			}
			if s.own != nil && s.own.Unique == a.Riders[n] {
				return s.own
			}
		}
		return nil
	}
	angle := func(of *actor, read func(*actor) float32) value {
		if of == nil {
			return value{}
		}
		return num(float64(read(of)))
	}
	switch name {
	case "is_attached":
		return boolean(h.attached())
	case "owner_identifier":
		return text(a.Kind)
	case "is_owner_identifier_any":
		return boolean(slices.ContainsFunc(args, func(v value) bool { return shortName(v.s) == shortName(a.Kind) }))
	case "is_name_any", "get_name":
		tag := cmpOr(a.CustomName, a.Name)
		if name == "get_name" {
			return text(tag)
		}
		return boolean(slices.ContainsFunc(args, func(v value) bool { return v.s == tag }))
	case "distance_from_camera":
		return num(float64(feet.Sub(eye).Len()))
	case "camera_distance_range_lerp":
		if args[0].n == args[1].n {
			return value{}
		}
		return num(max(0, min(1, (float64(feet.Sub(eye).Len())-args[0].n)/(args[1].n-args[0].n))))
	case "rotation_to_camera":
		yaw, pitch := aimAt(feet, eye)
		if args[0].n != 0 {
			return num(float64(yaw))
		}
		return num(float64(pitch))
	case "is_in_water":
		return boolean(liquid(.2) == "water")
	case "is_in_lava":
		return boolean(liquid(.2) == "lava")
	case "head_is_in_water":
		return boolean(liquid(a.Height*.85) == "water")
	case "is_in_water_or_rain", "is_in_contact_with_water":
		sky, _ := s.light.at(floor(feet[0]), floor(feet[1])+1, floor(feet[2]))
		return boolean(liquid(.2) == "water" || s.sky.rain > 0 && sky == 15 && s.light != nil)
	case "has_rider":
		return boolean(len(a.Riders) > 0)
	case "has_player_rider":
		for i := range a.Riders {
			if r := rider(num(float64(i))); r != nil && r.Kind == "minecraft:player" {
				return num(1)
			}
		}
		return value{}
	case "is_riding_any_entity_of_type":
		v := riding()
		return boolean(v != nil && slices.ContainsFunc(args, func(x value) bool { return shortName(x.s) == shortName(v.Kind) }))
	case "has_owner", "has_target":
		key := uint32(protocol.EntityDataKeyOwner)
		if name == "has_target" {
			key = protocol.EntityDataKeyTarget
		}
		id, _ := nbtNumber(a.meta[key])
		return boolean(id != 0 && id != -1)
	case "has_cape":
		return boolean(a.Kind == "minecraft:player" && s.looks(a).cape != nil)
	case "is_persona_or_premium_skin":
		return boolean(a.Kind == "minecraft:player" && s.looks(a).persona)
	case "is_local_player":
		return boolean(a == s.own)
	case "is_spectator":
		return boolean(a == s.own && s.data.PlayerGameMode == packet.GameTypeSpectator)
	case "is_on_screen":
		return num(1)
	case "is_jumping":
		return boolean(!a.OnGround && a.Velocity[1] > 0)
	case "is_levitating":
		return boolean(a.effect(packet.EffectLevitation, s.tick) != nil)
	case "is_carrying_block":
		id, _ := nbtNumber(a.meta[protocol.EntityDataKeyCarryBlockRuntimeID])
		return boolean(id != 0)
	case "vertical_speed":
		return num(h.m.rise)
	case "modified_move_speed":
		// The share of a full walk: 1 at 4.3 blocks a second.
		return num(min(1, h.m.speed/4.3))
	case "movement_direction", "position_delta":
		d := h.m.moved
		if name == "movement_direction" && d.Len() > 1e-6 {
			d = d.Normalize()
		}
		if axis := int(args[0].n); axis >= 0 && axis < 3 {
			return num(float64(d[axis]))
		}
		return value{}
	case "walk_distance":
		return num(h.m.distance)
	case "body_x_rotation":
		return value{}
	case "head_x_rotation", "target_x_rotation":
		return num(float64(a.Pitch))
	case "ride_body_y_rotation":
		return angle(riding(), func(v *actor) float32 { return v.Yaw })
	case "ride_head_y_rotation":
		return angle(riding(), func(v *actor) float32 { return v.HeadYaw })
	case "ride_head_x_rotation":
		return angle(riding(), func(v *actor) float32 { return v.Pitch })
	case "rider_body_y_rotation":
		return angle(rider(arg(args, 0)), func(v *actor) float32 { return v.Yaw })
	case "rider_head_y_rotation":
		return angle(rider(arg(args, 0)), func(v *actor) float32 { return v.HeadYaw })
	case "rider_head_x_rotation":
		return angle(rider(arg(args, 0)), func(v *actor) float32 { return v.Pitch })
	case "cardinal_facing", "cardinal_facing_2d", "cardinal_player_facing":
		pitch := float64(a.Pitch)
		if name != "cardinal_facing_2d" && math.Abs(pitch) > 45 {
			return num(float64(boolInt(pitch < 0)))
		}
		return num([4]float64{3, 4, 2, 5}[int(math.Round(wrapDegrees(float64(a.Yaw))/90))&3])
	case "on_fire_time":
		return num(h.m.burning)
	case "death_ticks":
		if a.died == 0 {
			return value{}
		}
		return num(float64(s.tick - a.died))
	case "player_level":
		return num(float64(a.Attribute["minecraft:player.level"]))
	case "model_scale":
		return num(a.scale())
	case "trade_tier", "max_trade_tier", "structural_integrity":
		key := map[string]uint32{"trade_tier": protocol.EntityDataKeyTradeTier, "max_trade_tier": protocol.EntityDataKeyMaxTradeTier,
			"structural_integrity": protocol.EntityDataKeyStructuralIntegrity}[name]
		return num(metaFloat(a.meta, key))
	case "swim_amount":
		return boolean(a.flag(protocol.EntityDataFlagSwimming))
	case "scoreboard":
		for id, r := range s.screen.board.scores[args[0].s] {
			if r.unique == a.unique && r.kind != protocol.ScoreboardIdentityFakePlayer || s.screen.board.names[id] == a.unique {
				return num(float64(r.value))
			}
		}
		return value{}
	case "entity_biome_has_any_identifier":
		here := shortName(biomeName(s.biomeAt(floor(feet[0]), floor(feet[1]), floor(feet[2])), s.registry.biomes))
		return boolean(slices.ContainsFunc(args, func(v value) bool { return shortName(v.s) == here }))
	case "bone_aabb", "bone_origin", "bone_rotation":
		return value{}
	case "get_default_bone_pivot":
		if h.geometry != nil {
			if i, ok := h.geometry.index[strings.ToLower(args[0].s)]; ok {
				if axis := int(args[1].n); axis >= 0 && axis < 3 {
					p := h.geometry.bones[i].pivot
					return num([3]float64{-p[0], p[1], p[2]}[axis])
				}
			}
		}
		return value{}
	}
	if v, ok := s.worldQuery(name, args); ok {
		return v
	}
	if slices.Contains(silentQueries, name) && h.m != nil {
		h.m.problem("query.%s is not worked out here and reads 0", name)
	}
	return value{}
}
