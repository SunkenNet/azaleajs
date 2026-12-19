package engine

import (
	"slices"
	"strings"
)

// ShortName strips `minecraft:` from a registry name.
func ShortName(name string) string {
	return strings.TrimPrefix(name, "minecraft:")
}

var hostileNames = []string{
	"zombie", "zombie_villager", "husk", "drowned", "skeleton", "stray", "bogged", "wither_skeleton", "creeper",
	"spider", "cave_spider", "enderman", "endermite", "silverfish", "witch", "slime", "magma_cube", "phantom", "blaze",
	"ghast", "guardian", "elder_guardian", "shulker", "vex", "vindicator", "evoker", "pillager", "ravager",
	"illusioner", "hoglin", "zoglin", "piglin_brute", "warden", "breeze", "creaking", "wither", "ender_dragon",
	"zombified_piglin", "piglin", "parched",
}

var animalNames = []string{
	"cow", "pig", "sheep", "chicken", "rabbit", "horse", "donkey", "mule", "llama", "trader_llama", "goat", "camel",
	"camel_husk", "cat", "ocelot", "wolf", "fox", "panda", "polar_bear", "turtle", "bee", "frog", "armadillo",
	"sniffer", "strider", "mooshroom", "parrot", "axolotl", "happy_ghast", "nautilus", "zombie_nautilus",
}

var waterNames = []string{"cod", "salmon", "tropical_fish", "pufferfish", "squid", "glow_squid", "dolphin", "tadpole"}

var ambientNames = []string{"bat"}

var passiveNames = []string{"villager", "wandering_trader", "iron_golem", "snow_golem", "allay", "copper_golem", "mannequin"}

var objectNames = []string{
	"item", "experience_orb", "arrow", "spectral_arrow", "trident", "snowball", "egg", "ender_pearl", "fireball",
	"small_fireball", "wither_skull", "falling_block", "tnt", "boat", "chest_boat", "minecart", "armor_stand",
	"item_frame", "glow_item_frame", "painting", "interaction", "block_display", "item_display", "text_display",
	"marker", "area_effect_cloud", "lightning_bolt", "fishing_bobber", "potion", "experience_bottle",
	"firework_rocket", "leash_knot", "evoker_fangs", "eye_of_ender", "llama_spit", "shulker_bullet",
	"dragon_fireball", "wind_charge", "breeze_wind_charge", "end_crystal", "ominous_item_spawner",
}

// EntityCategory is what an entity is to a player, from its registry name: `player`, `hostile`, `animal`,
// `water_creature`, `ambient`, `passive` (villagers and friends), `object` (items, boats, minecarts...) or `mob`.
func EntityCategory(name string) string {
	short := ShortName(name)
	switch {
	case short == "player":
		return "player"
	case slices.Contains(hostileNames, short):
		return "hostile"
	case slices.Contains(animalNames, short):
		return "animal"
	case slices.Contains(waterNames, short):
		return "water_creature"
	case slices.Contains(ambientNames, short):
		return "ambient"
	case slices.Contains(passiveNames, short):
		return "passive"
	case slices.Contains(objectNames, short) || strings.HasSuffix(short, "_boat") || strings.HasSuffix(short, "_raft") ||
		strings.Contains(short, "minecart"):
		return "object"
	}
	return "mob"
}

type foodEntry struct {
	name   string
	points uint32
}

var foods = []foodEntry{
	{"apple", 4}, {"baked_potato", 5}, {"beef", 3}, {"beetroot", 1}, {"beetroot_soup", 6}, {"bread", 5},
	{"carrot", 3}, {"chicken", 2}, {"chorus_fruit", 4}, {"cod", 2}, {"cooked_beef", 8}, {"cooked_chicken", 6},
	{"cooked_cod", 5}, {"cooked_mutton", 6}, {"cooked_porkchop", 8}, {"cooked_rabbit", 5}, {"cooked_salmon", 6},
	{"cookie", 2}, {"dried_kelp", 1}, {"enchanted_golden_apple", 4}, {"glow_berries", 2}, {"golden_apple", 4},
	{"golden_carrot", 6}, {"honey_bottle", 6}, {"melon_slice", 2}, {"mushroom_stew", 6}, {"mutton", 2},
	{"porkchop", 3}, {"potato", 1}, {"pumpkin_pie", 8}, {"rabbit", 3}, {"rabbit_stew", 10}, {"salmon", 2},
	{"suspicious_stew", 6}, {"sweet_berries", 2}, {"tropical_fish", 1},
}

// FoodPoints is the food points an item restores; false when it is not food.
func FoodPoints(itemName string) (uint32, bool) {
	short := ShortName(itemName)
	for _, food := range foods {
		if food.name == short {
			return food.points, true
		}
	}
	return 0, false
}
