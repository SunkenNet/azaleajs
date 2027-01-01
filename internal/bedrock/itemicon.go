package bedrock

import (
	"maps"
	"path"
	"slices"
	"strings"
)

// The game's items are not always called like their entry in item_texture.json.
// Most of them have the same words in another order, or a picture with their
// name. These are the others.
var iconNames = map[string]string{"beef": "beef_raw", "chicken": "chicken_raw", "porkchop": "porkchop_raw", "mutton": "mutton_raw", "book": "book_normal", "bow": "bow_standby",
	"crossbow": "crossbow_standby", "minecart": "minecart_normal", "glass_bottle": "potion_bottle_empty", "potion": "potion_bottle_drinkable", "splash_potion": "potion_bottle_splash",
	"lingering_potion": "potion_bottle_lingering", "empty_map": "map_empty", "filled_map": "map_filled", "redstone": "redstone_dust", "sugar_cane": "reeds", "compass": "compass_item",
	"clock": "clock_item", "melon_slice": "melon", "glistering_melon_slice": "melon_speckled", "popped_chorus_fruit": "chorus_fruit_popped", "slime_ball": "slimeball", "cod": "fish",
	"cooked_cod": "cooked_fish", "tropical_fish": "clownfish", "firework_rocket": "fireworks", "firework_star": "fireworks_charge", "totem_of_undying": "totem", "fire_charge": "fireball",
	"poisonous_potato": "potato_poisonous", "oak_sign": "sign", "bone_meal": "dye_powder_white", "cocoa_beans": "dye_powder_brown", "ink_sac": "dye_powder_black",
	"lapis_lazuli": "dye_powder_blue", "glow_ink_sac": "dye_powder_glow", "nether_brick": "netherbrick", "lodestone_compass": "lodestonecompass_item", "turtle_scute": "turtle_shell_piece",
	"wooden_sword": "wood_sword", "map": "map_empty", "sign": "sign", "milk_bucket": "bucket_milk", "dragon_breath": "dragon_breath", "cushion": "cushion"}

// words puts the words of a name in order, so that raw_beef and beef_raw are one.
func words(name string) string {
	list := strings.Split(name, "_")
	slices.Sort(list)
	return strings.Join(list, "_")
}

// iconAlias finds the entry for an item of the game, or gives an empty name.
func (a *assets) iconAlias(name string) string {
	if a.icons == nil {
		a.icons = map[string]string{}
		add := func(name, alias string) {
			if _, known := a.icons[words(name)]; !known {
				a.icons[words(name)] = alias
			}
		}
		all := slices.Sorted(maps.Keys(a.itemTex))
		for _, alias := range all {
			add(alias, alias)
		}
		for _, alias := range all {
			for i, p := range a.itemTex[alias] {
				file, own := strings.TrimSuffix(path.Base(strings.ToLower(p)), "_new"), alias
				if i > 0 {
					// One of several pictures gets an entry of its own.
					own = "picture " + file
					a.itemTex[own] = []string{p}
				}
				add(file, own)
			}
		}
	}
	name = strings.NewReplacer("wooden_", "wood_", "golden_", "gold_", "music_disc_", "record_").Replace(cmpOr(iconNames[name], name))
	dye := "dye_powder_" + strings.TrimSuffix(name, "_dye")
	for _, try := range []string{name, strings.Replace(name, "gold_", "golden_", 1), strings.Replace(name, "dark_oak", "darkoak", 1), name + "_item", dye, strings.Replace(dye, "light_gray", "silver", 1)} {
		if alias, ok := a.icons[words(try)]; ok {
			return alias
		}
	}
	return ""
}
