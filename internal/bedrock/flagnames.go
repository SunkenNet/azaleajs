package bedrock

// The names of an entity's flags by bit. The first 64 are in one value of its
// metadata, the next 64 in another.
var flagNames = [...]string{
	"on_fire", "sneaking", "riding", "sprinting", "using_item", "invisible", "tempted", "in_love", "saddled",
	"powered", "ignited", "baby", "converting", "critical", "show_name", "always_show_name", "no_ai", "silent",
	"wall_climbing", "climb", "swim", "fly", "walk", "resting", "sitting", "angry", "interested", "charged",
	"tamed", "orphaned", "leashed", "sheared", "gliding", "elder", "moving", "breathing", "chested",
	"stackable", "show_bottom", "standing", "shaking", "idling", "casting", "charging", "keyboard_controlled",
	"power_jump", "dash", "lingering", "has_collision", "has_gravity", "fire_immune", "dancing", "enchanted",
	"return_trident", "container_private", "transforming", "damage_nearby_mobs", "swimming", "bribed",
	"pregnant", "laying_egg", "passenger_can_pick", "transition_sitting", "eating", "laying_down", "sneezing",
	"trusting", "rolling", "scared", "in_scaffolding", "over_scaffolding", "descend_through_block", "blocking",
	"transition_blocking", "blocked_using_shield", "blocked_using_damaged_shield", "sleeping", "wants_to_wake",
	"trade_interest", "door_breaker", "breaking_obstruction", "door_opener", "captain", "stunned", "roaring",
	"delayed_attack", "avoiding_mobs", "avoiding_block", "facing_target_to_range_attack",
	"hidden_when_invisible", "in_ui", "stalking", "emoting", "celebrating", "admiring", "celebrating_special",
	"out_of_control", "ram_attack", "playing_dead", "in_ascending_block", "over_descending_block", "croaking",
	"digest_mob", "jump_goal", "emerging", "sniffing", "digging", "sonic_boom", "has_dash_timeout",
	"push_towards_closest_space", "scenting", "rising", "feeling_happy", "searching", "crawling", "timer_flag1",
	"timer_flag2", "timer_flag3", "body_rotation_blocked", "render_when_invisible",
	"body_rotation_axis_aligned", "collidable", "wasd_air_controlled", "does_server_auth_only_dismount",
	"body_rotation_always_follows_head", "can_use_vertical_movement_action", "rotation_locked_to_vehicle",
	"uses_legacy_friction",
}
