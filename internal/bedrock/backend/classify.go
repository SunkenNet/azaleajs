package backend

import (
	"slices"
	"strings"
)

// Why: the same short_name and entity_category as the Java engine's classifier, which the Bedrock
// bridge shares with the Java engine; the data reports do not classify entities this way.

func shortName(name string) string {
	return strings.TrimPrefix(name, "minecraft:")
}

var (
	hostile = []string{"zombie", "zombie_villager", "husk", "drowned", "skeleton", "stray", "bogged", "wither_skeleton",
		"creeper", "spider", "cave_spider", "enderman", "endermite", "silverfish", "witch", "slime", "magma_cube",
		"phantom", "blaze", "ghast", "guardian", "elder_guardian", "shulker", "vex", "vindicator", "evoker", "pillager",
		"ravager", "illusioner", "hoglin", "zoglin", "piglin_brute", "warden", "breeze", "creaking", "wither",
		"ender_dragon", "zombified_piglin", "piglin", "parched"}
	animal = []string{"cow", "pig", "sheep", "chicken", "rabbit", "horse", "donkey", "mule", "llama", "trader_llama",
		"goat", "camel", "camel_husk", "cat", "ocelot", "wolf", "fox", "panda", "polar_bear", "turtle", "bee", "frog",
		"armadillo", "sniffer", "strider", "mooshroom", "parrot", "axolotl", "happy_ghast", "nautilus",
		"zombie_nautilus"}
	water      = []string{"cod", "salmon", "tropical_fish", "pufferfish", "squid", "glow_squid", "dolphin", "tadpole"}
	ambient    = []string{"bat"}
	passiveNPC = []string{"villager", "wandering_trader", "iron_golem", "snow_golem", "allay", "copper_golem",
		"mannequin"}
	objects = []string{"item", "experience_orb", "arrow", "spectral_arrow", "trident", "snowball", "egg",
		"ender_pearl", "fireball", "small_fireball", "wither_skull", "falling_block", "tnt", "boat", "chest_boat",
		"minecart", "armor_stand", "item_frame", "glow_item_frame", "painting", "interaction", "block_display",
		"item_display", "text_display", "marker", "area_effect_cloud", "lightning_bolt", "fishing_bobber", "potion",
		"experience_bottle", "firework_rocket", "leash_knot", "evoker_fangs", "eye_of_ender", "llama_spit",
		"shulker_bullet", "dragon_fireball", "wind_charge", "breeze_wind_charge", "end_crystal",
		"ominous_item_spawner"}
)

// entityCategory is what an entity is to a player: player, hostile, animal, water_creature, ambient, passive,
// object or mob.
func entityCategory(name string) string {
	short := shortName(name)
	switch {
	case short == "player":
		return "player"
	case slices.Contains(hostile, short):
		return "hostile"
	case slices.Contains(animal, short):
		return "animal"
	case slices.Contains(water, short):
		return "water_creature"
	case slices.Contains(ambient, short):
		return "ambient"
	case slices.Contains(passiveNPC, short):
		return "passive"
	case slices.Contains(objects, short) || strings.HasSuffix(short, "_boat") || strings.HasSuffix(short, "_raft") ||
		strings.Contains(short, "minecart"):
		return "object"
	}
	return "mob"
}
