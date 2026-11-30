//! Names and categories the scripts use: an entity's category (`player`, `hostile`, `animal`, ...), foods.

/// Strips `minecraft:` from a registry name.
pub fn short_name(name: &str) -> &str {
    name.strip_prefix("minecraft:").unwrap_or(name)
}

const HOSTILE: &[&str] = &[
    "zombie",
    "zombie_villager",
    "husk",
    "drowned",
    "skeleton",
    "stray",
    "bogged",
    "wither_skeleton",
    "creeper",
    "spider",
    "cave_spider",
    "enderman",
    "endermite",
    "silverfish",
    "witch",
    "slime",
    "magma_cube",
    "phantom",
    "blaze",
    "ghast",
    "guardian",
    "elder_guardian",
    "shulker",
    "vex",
    "vindicator",
    "evoker",
    "pillager",
    "ravager",
    "illusioner",
    "hoglin",
    "zoglin",
    "piglin_brute",
    "warden",
    "breeze",
    "creaking",
    "wither",
    "ender_dragon",
    "zombified_piglin",
    "piglin",
    "parched",
];

const ANIMAL: &[&str] = &[
    "cow",
    "pig",
    "sheep",
    "chicken",
    "rabbit",
    "horse",
    "donkey",
    "mule",
    "llama",
    "trader_llama",
    "goat",
    "camel",
    "camel_husk",
    "cat",
    "ocelot",
    "wolf",
    "fox",
    "panda",
    "polar_bear",
    "turtle",
    "bee",
    "frog",
    "armadillo",
    "sniffer",
    "strider",
    "mooshroom",
    "parrot",
    "axolotl",
    "happy_ghast",
    "nautilus",
    "zombie_nautilus",
];

const WATER: &[&str] = &["cod", "salmon", "tropical_fish", "pufferfish", "squid", "glow_squid", "dolphin", "tadpole"];

const AMBIENT: &[&str] = &["bat"];

const PASSIVE_NPC: &[&str] =
    &["villager", "wandering_trader", "iron_golem", "snow_golem", "allay", "copper_golem", "mannequin"];

const OBJECTS: &[&str] = &[
    "item",
    "experience_orb",
    "arrow",
    "spectral_arrow",
    "trident",
    "snowball",
    "egg",
    "ender_pearl",
    "fireball",
    "small_fireball",
    "wither_skull",
    "falling_block",
    "tnt",
    "boat",
    "chest_boat",
    "minecart",
    "armor_stand",
    "item_frame",
    "glow_item_frame",
    "painting",
    "interaction",
    "block_display",
    "item_display",
    "text_display",
    "marker",
    "area_effect_cloud",
    "lightning_bolt",
    "fishing_bobber",
    "potion",
    "experience_bottle",
    "firework_rocket",
    "leash_knot",
    "evoker_fangs",
    "eye_of_ender",
    "llama_spit",
    "shulker_bullet",
    "dragon_fireball",
    "wind_charge",
    "breeze_wind_charge",
    "end_crystal",
    "ominous_item_spawner",
];

pub fn is_hostile(name: &str) -> bool {
    HOSTILE.contains(&short_name(name))
}

/// What an entity is to a player, from its registry name: `player`, `hostile`, `animal`, `water_creature`, `ambient`,
/// `passive` (villagers and friends), `object` (items, boats, minecarts...) or `mob`.
pub fn entity_category(name: &str) -> &'static str {
    let short = short_name(name);
    if short == "player" {
        return "player";
    }
    if HOSTILE.contains(&short) {
        return "hostile";
    }
    if ANIMAL.contains(&short) {
        return "animal";
    }
    if WATER.contains(&short) {
        return "water_creature";
    }
    if AMBIENT.contains(&short) {
        return "ambient";
    }
    if PASSIVE_NPC.contains(&short) {
        return "passive";
    }
    if OBJECTS.contains(&short) || short.ends_with("_boat") || short.ends_with("_raft") || short.contains("minecart") {
        return "object";
    }
    "mob"
}

const FOODS: &[(&str, u32)] = &[
    ("apple", 4),
    ("baked_potato", 5),
    ("beef", 3),
    ("beetroot", 1),
    ("beetroot_soup", 6),
    ("bread", 5),
    ("carrot", 3),
    ("chicken", 2),
    ("chorus_fruit", 4),
    ("cod", 2),
    ("cooked_beef", 8),
    ("cooked_chicken", 6),
    ("cooked_cod", 5),
    ("cooked_mutton", 6),
    ("cooked_porkchop", 8),
    ("cooked_rabbit", 5),
    ("cooked_salmon", 6),
    ("cookie", 2),
    ("dried_kelp", 1),
    ("enchanted_golden_apple", 4),
    ("glow_berries", 2),
    ("golden_apple", 4),
    ("golden_carrot", 6),
    ("honey_bottle", 6),
    ("melon_slice", 2),
    ("mushroom_stew", 6),
    ("mutton", 2),
    ("porkchop", 3),
    ("potato", 1),
    ("pumpkin_pie", 8),
    ("rabbit", 3),
    ("rabbit_stew", 10),
    ("salmon", 2),
    ("suspicious_stew", 6),
    ("sweet_berries", 2),
    ("tropical_fish", 1),
];

/// The food points an item restores, or `None` when it is not food.
pub fn food_points(item_name: &str) -> Option<u32> {
    let short = short_name(item_name);
    for (name, points) in FOODS {
        if *name == short {
            return Some(*points);
        }
    }
    None
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn categories() {
        assert_eq!(entity_category("minecraft:zombie"), "hostile");
        assert_eq!(entity_category("cow"), "animal");
        assert_eq!(entity_category("minecraft:player"), "player");
        assert_eq!(entity_category("item"), "object");
        assert_eq!(food_points("minecraft:bread"), Some(5));
        assert_eq!(food_points("stone"), None);
    }
}
