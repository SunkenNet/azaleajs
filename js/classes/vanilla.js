// The class rules for vanilla (see azaleajs:classes for what a rule is). Specific rules first: an entry's class and
// tier come from the first rule that gives one, its flags from every rule that matches. Copy this file into a
// --scripts folder's classes/ to change it, or add a file there with rules of your own (same id replaces, `before`
// puts a new rule ahead of a bundled one).
//
// Tiers here are judgement, written down once: a hostile's tier is its danger to an unarmoured player (damage, reach,
// health, how it fights, 0 to 15); a friendly mob's is what it is worth (food, wool, a mount, trades).

const HOSTILE_TIERS = {
  silverfish: 2, endermite: 2, slime: 3, zombie: 4, husk: 4, zombie_villager: 4, frostbite: 5, spider: 4, magma_cube: 4, drowned: 5,
  cave_spider: 5, phantom: 5, skeleton: 6, stray: 6, bogged: 6, parched: 6, witch: 6, guardian: 6, shulker: 6, vex: 6,
  pillager: 6, creaking: 6, zombie_nautilus: 4, blaze: 7, ghast: 7, breeze: 7, hoglin: 7, zoglin: 7, creeper: 8,
  wither_skeleton: 8, vindicator: 8, illusioner: 8, evoker: 9, piglin_brute: 9, ravager: 10, giant: 10,
};
const NEUTRAL_TIERS = {
  bee: 2, llama: 2, trader_llama: 2, goat: 2, dolphin: 2, sulfur_cube: 2, panda: 3, wolf: 4, polar_bear: 5, piglin: 5,
  zombified_piglin: 6, enderman: 7, iron_golem: 9,
};
const BOSS_TIERS = { elder_guardian: 10, warden: 14, wither: 15, ender_dragon: 15 };
const FRIENDLY_TIERS = {
  villager: 6, mooshroom: 5, cow: 4, sheep: 4, pig: 3, chicken: 3, horse: 3, donkey: 3, mule: 3, camel: 3, sniffer: 3,
  happy_ghast: 3, rabbit: 2, cat: 2, ocelot: 2, turtle: 2, axolotl: 2, armadillo: 2, strider: 2, nautilus: 2, allay: 2,
  wandering_trader: 4, fox: 1, parrot: 1, frog: 1, snow_golem: 1, copper_golem: 1, cod: 1, salmon: 1, tropical_fish: 1,
  pufferfish: 1, squid: 1, glow_squid: 1, skeleton_horse: 2, zombie_horse: 2, camel_husk: 2, tadpole: 0, bat: 0,
};

// A material's tier for gear (the first match in its name).
const MATERIAL_TIERS = [['netherite', 6], ['diamond', 5], ['iron', 4], ['chainmail', 3], ['copper', 3], ['turtle', 4],
  ['stone', 2], ['golden', 2], ['wooden', 1], ['leather', 1]];

function materialTier(entry) {
  for (const [material, tier] of MATERIAL_TIERS) {
    if (entry.name.startsWith(material + '_')) {
      return tier;
    }
  }
  return 1;
}

const LIGHT_LEVELS = {
  torch: 14, wall_torch: 14, soul_torch: 10, soul_wall_torch: 10, redstone_torch: 7, redstone_wall_torch: 7,
  copper_torch: 14, copper_wall_torch: 14, lantern: 15, soul_lantern: 10, glowstone: 15, sea_lantern: 15,
  shroomlight: 15, jack_o_lantern: 15, end_rod: 14, conduit: 15, glow_lichen: 7, crying_obsidian: 10,
  ochre_froglight: 15, verdant_froglight: 15, pearlescent_froglight: 15, beacon: 15, redstone_lamp: 0,
  sea_pickle: 6, amethyst_cluster: 5, magma_block: 3,
};

const RESOURCE_TAGS = [['logs', 1], ['coal_ores', 2], ['copper_ores', 3], ['iron_ores', 4], ['redstone_ores', 4],
  ['gold_ores', 5], ['lapis_ores', 5], ['emerald_ores', 7], ['diamond_ores', 8]];

const FOOD_EXTRA = ['golden_apple', 'enchanted_golden_apple', 'poisonous_potato', 'rotten_flesh', 'spider_eye',
  'pufferfish', 'beetroot_soup', 'cake'];

export const rules = [
  // --- entities -----------------------------------------------------------------------------------------------
  { id: 'entity.player', kind: 'entity', names: ['player'], class: 'player', tier: 6 },
  { id: 'entity.boss', kind: 'entity', tiers: BOSS_TIERS, class: 'boss' },
  { id: 'entity.hostile', kind: 'entity', tiers: HOSTILE_TIERS, class: 'hostile' },
  { id: 'entity.neutral', kind: 'entity', tiers: NEUTRAL_TIERS, class: 'neutral' },
  { id: 'entity.friendly', kind: 'entity', tiers: FRIENDLY_TIERS, class: 'friendly' },
  { id: 'entity.drop', kind: 'entity', names: ['item', 'experience_orb'], class: 'drop' },
  { id: 'entity.projectile', kind: 'entity', class: 'projectile',
    names: ['arrow', 'spectral_arrow', 'trident', 'snowball', 'egg', 'ender_pearl', 'eye_of_ender', 'fireball',
      'small_fireball', 'dragon_fireball', 'wither_skull', 'llama_spit', 'shulker_bullet', 'wind_charge',
      'breeze_wind_charge', 'firework_rocket', 'fishing_bobber', 'experience_bottle', 'splash_potion',
      'lingering_potion', 'potion', 'evoker_fangs'] },
  { id: 'entity.projectile.tag', kind: 'entity', tag: ['arrows', 'impact_projectiles'], class: 'projectile' },
  { id: 'entity.vehicle', kind: 'entity', class: 'vehicle', match: (entry) => /(_boat|_raft|minecart)$/.test(entry.name) },
  { id: 'entity.explosive', kind: 'entity', names: ['tnt', 'tnt_minecart', 'end_crystal'], class: 'other', flags: ['explodes'] },
  { id: 'entity.object', kind: 'entity', category: 'object', class: 'other' },
  { id: 'entity.fixtures', kind: 'entity', names: ['cushion', 'mannequin'], class: 'other' },

  // Flags.
  { id: 'entity.ranged', kind: 'entity', flags: ['ranged'],
    names: ['skeleton', 'stray', 'bogged', 'parched', 'frostbite', 'pillager', 'witch', 'blaze', 'ghast', 'guardian', 'elder_guardian',
      'shulker', 'evoker', 'illusioner', 'llama', 'trader_llama', 'breeze', 'drowned', 'wither', 'ender_dragon', 'snow_golem'] },
  { id: 'entity.explodes', kind: 'entity', names: ['creeper', 'ghast', 'wither'], flags: ['explodes'] },
  { id: 'entity.flies', kind: 'entity', flags: ['flies'],
    names: ['phantom', 'blaze', 'ghast', 'vex', 'bee', 'bat', 'parrot', 'allay', 'wither', 'ender_dragon', 'happy_ghast', 'breeze'] },
  { id: 'entity.swims', kind: 'entity', tag: 'aquatic', flags: ['swims'] },
  { id: 'entity.swims.more', kind: 'entity', names: ['drowned', 'zombie_nautilus', 'nautilus', 'axolotl', 'frog'], flags: ['swims'] },
  { id: 'entity.undead', kind: 'entity', tag: 'undead', flags: ['undead'] },
  { id: 'entity.undead.more', kind: 'entity', names: ['zoglin', 'skeleton_horse', 'zombie_horse', 'camel_husk', 'zombie_nautilus'], flags: ['undead'] },
  { id: 'entity.look', kind: 'entity', names: ['enderman'], flags: ['lookProvoked'] },
  { id: 'entity.breeds', kind: 'entity', flags: ['breeds'],
    names: ['cow', 'mooshroom', 'sheep', 'pig', 'chicken', 'rabbit', 'horse', 'donkey', 'camel', 'llama', 'trader_llama',
      'goat', 'cat', 'ocelot', 'wolf', 'fox', 'panda', 'turtle', 'bee', 'frog', 'axolotl', 'armadillo', 'sniffer',
      'strider', 'hoglin', 'parrot', 'nautilus', 'happy_ghast'] },
  { id: 'entity.trades', kind: 'entity', names: ['villager', 'wandering_trader', 'piglin'], flags: ['trades'] },

  // --- blocks -------------------------------------------------------------------------------------------------
  { id: 'block.air', kind: 'block', names: ['air', 'cave_air', 'void_air'], class: 'air' },
  { id: 'block.lava', kind: 'block', names: ['lava'], class: 'hazard', tier: 9, flags: ['glows'] },
  { id: 'block.fire', kind: 'block', tag: 'fire', class: 'hazard', tier: 6, flags: ['glows'] },
  { id: 'block.campfire', kind: 'block', tag: 'campfires', class: 'hazard', tier: 5, flags: ['glows'] },
  { id: 'block.hazard', kind: 'block', class: 'hazard',
    tiers: { magma_block: 3, powder_snow: 2, wither_rose: 2, cactus: 1, sweet_berry_bush: 1, cobweb: 1, pointed_dripstone: 1 } },
  { id: 'block.water', kind: 'block', names: ['water', 'bubble_column'], class: 'liquid' },
  { id: 'block.portal', kind: 'block', class: 'portal', tiers: { nether_portal: 6, end_portal: 9, end_gateway: 9, end_portal_frame: 7 } },
  { id: 'block.spawner', kind: 'block', class: 'spawner', tiers: { spawner: 6, trial_spawner: 7, vault: 6, ominous_vault: 8 } },
  { id: 'block.bed', kind: 'block', tag: 'beds', class: 'bed', tier: 3 },
  { id: 'block.container', kind: 'block', class: 'container',
    tiers: { chest: 2, trapped_chest: 2, barrel: 2, ender_chest: 5, hopper: 1, dispenser: 1, dropper: 1, decorated_pot: 1,
      chiseled_bookshelf: 1, crafter: 2, shelf: 1 } },
  { id: 'block.container.tags', kind: 'block', tag: ['shulker_boxes', 'copper_chests', 'wooden_shelves'], class: 'container', tier: 3 },
  { id: 'block.workstation', kind: 'block', class: 'workstation',
    tiers: { crafting_table: 1, furnace: 2, smoker: 2, blast_furnace: 3, stonecutter: 2, loom: 2, cartography_table: 2,
      fletching_table: 2, smithing_table: 4, grindstone: 3, lectern: 3, composter: 1, brewing_stand: 5, enchanting_table: 6,
      beacon: 9, respawn_anchor: 7, lodestone: 4, bell: 2 } },
  { id: 'block.workstation.tags', kind: 'block', tag: ['anvil', 'cauldrons'], class: 'workstation', tier: 3 },
  { id: 'block.light', kind: 'block', class: 'light', tiers: LIGHT_LEVELS },
  { id: 'block.light.tags', kind: 'block', tag: ['lanterns', 'candles', 'candle_cakes'], class: 'light', tier: 3 },
  { id: 'block.resource.ores', kind: 'block', class: 'resource', tier: (entry) => RESOURCE_TAGS.find(([tag]) => entry.tags(tag))?.[1] ?? 2,
    match: (entry) => RESOURCE_TAGS.some(([tag]) => entry.tags(tag)) },
  { id: 'block.resource', kind: 'block', class: 'resource',
    tiers: { ancient_debris: 9, nether_quartz_ore: 3, nether_gold_ore: 3, gilded_blackstone: 5, obsidian: 4,
      amethyst_block: 3, budding_amethyst: 4, small_amethyst_bud: 2, medium_amethyst_bud: 2, large_amethyst_bud: 3,
      clay: 2, raw_iron_block: 6, raw_gold_block: 6, raw_copper_block: 5, bee_nest: 3, beehive: 3, suspicious_sand: 3,
      suspicious_gravel: 3, sculk_catalyst: 4, sculk_shrieker: 4, sculk_sensor: 2, calibrated_sculk_sensor: 3 } },
  { id: 'block.logs', kind: 'block', tag: ['crimson_stems', 'warped_stems', 'bamboo_blocks'], class: 'resource', tier: 1 },
  { id: 'block.crop', kind: 'block', tag: 'crops', class: 'crop', tier: 2 },
  { id: 'block.crop.more', kind: 'block', class: 'crop',
    tiers: { melon: 3, pumpkin: 3, sugar_cane: 2, cocoa: 2, nether_wart: 3, bamboo: 1, cave_vines: 2, cave_vines_plant: 2,
      melon_stem: 1, pumpkin_stem: 1, attached_melon_stem: 1, attached_pumpkin_stem: 1, kelp: 1, kelp_plant: 1,
      chorus_flower: 3, chorus_plant: 2, brown_mushroom: 1, red_mushroom: 1 } },
  { id: 'block.door', kind: 'block', tag: ['doors', 'trapdoors', 'fence_gates'], class: 'door', tier: 1 },
  { id: 'block.climbable', kind: 'block', tag: 'climbable', class: 'climbable', tier: 1 },
  { id: 'block.redstone', kind: 'block', class: 'redstone',
    match: (entry) => entry.tags('buttons') || entry.tags('pressure_plates') || entry.tags('rails')
      || /^(redstone_wire|repeater|comparator|lever|observer|piston|sticky_piston|piston_head|moving_piston|target|daylight_detector|tripwire|tripwire_hook|note_block|redstone_block|tnt|lightning_rod|jukebox|trial_spawner_never)$/.test(entry.name)
      || entry.tags('lightning_rods'),
    tier: 1 },
  { id: 'block.plant', kind: 'block', tag: ['replaceable', 'flowers', 'saplings', 'small_flowers', 'coral_plants', 'wall_corals', 'corals'], class: 'plant' },
  // Whatever is left: solid ground and building blocks are filler, the rest (no collision box) are plants and
  // decorations a body passes through.
  { id: 'block.filler', kind: 'block', class: 'filler', match: (entry) => entry.block.boundingBox === 'block' },
  { id: 'block.passable', kind: 'block', class: 'plant', match: (entry) => entry.block.boundingBox !== 'block' },

  // Flags.
  { id: 'block.solid', kind: 'block', flags: ['solid'], match: (entry) => entry.block.boundingBox === 'block' && entry.name !== 'powder_snow' },
  { id: 'block.falls', kind: 'block', flags: ['falls'],
    match: (entry) => entry.tags('sand') || entry.tags('concrete_powders') || entry.tags('anvil')
      || ['gravel', 'suspicious_sand', 'suspicious_gravel', 'dragon_egg', 'pointed_dripstone', 'scaffolding'].includes(entry.name) },
  { id: 'block.replaceable', kind: 'block', tag: 'replaceable', flags: ['replaceable'] },
  { id: 'block.burns', kind: 'block', flags: ['burns'],
    tag: ['logs_that_burn', 'planks', 'leaves', 'wool', 'wool_carpets', 'wooden_slabs', 'wooden_stairs', 'wooden_fences',
      'wooden_doors', 'wooden_trapdoors', 'wooden_pressure_plates', 'wooden_buttons', 'fence_gates'] },
  { id: 'block.silk', kind: 'block', flags: ['silk'],
    match: (entry) => /(^|_)glass(_pane)?$/.test(entry.name) || /^(ice|packed_ice|blue_ice|ender_chest|turtle_egg|bee_nest|beehive|budding_amethyst|sculk|sculk_vein|sculk_catalyst|sculk_shrieker|sculk_sensor|glowstone|sea_lantern|bookshelf|chiseled_bookshelf)$/.test(entry.name)
      || entry.tags('coral_blocks') || entry.tags('leaves') },
  { id: 'block.glows', kind: 'block', flags: ['glows'], names: ['furnace', 'smoker', 'blast_furnace', 'respawn_anchor', 'redstone_ore', 'deepslate_redstone_ore'] },
  { id: 'block.tool.stone', kind: 'block', tag: 'needs_stone_tool', toolTier: 1 },
  { id: 'block.tool.iron', kind: 'block', tag: 'needs_iron_tool', toolTier: 2 },
  { id: 'block.tool.diamond', kind: 'block', tag: 'needs_diamond_tool', toolTier: 3 },

  // --- items --------------------------------------------------------------------------------------------------
  { id: 'item.weapon', kind: 'item', tag: ['swords', 'spears'], class: 'weapon', tier: materialTier },
  { id: 'item.weapon.more', kind: 'item', class: 'weapon', tiers: { bow: 3, crossbow: 4, trident: 6, mace: 6 } },
  { id: 'item.tool', kind: 'item', tag: ['pickaxes', 'axes', 'shovels', 'hoes'], class: 'tool', tier: materialTier },
  { id: 'item.tool.more', kind: 'item', class: 'tool', tiers: { shears: 3, flint_and_steel: 2, fishing_rod: 1, brush: 2 } },
  { id: 'item.armour', kind: 'item', tag: ['head_armor', 'chest_armor', 'leg_armor', 'foot_armor'], class: 'armour', tier: materialTier },
  { id: 'item.armour.more', kind: 'item', class: 'armour',
    tiers: { shield: 3, turtle_helmet: 4, leather_horse_armor: 1, iron_horse_armor: 4, golden_horse_armor: 2, diamond_horse_armor: 5,
      wolf_armor: 3 } },
  { id: 'item.food', kind: 'item', class: 'food', match: (entry) => entry.food !== null || FOOD_EXTRA.includes(entry.name),
    tier: (entry) => entry.food?.foodPoints ?? 2 },
  { id: 'item.ammo', kind: 'item', class: 'ammo',
    match: (entry) => entry.tags('arrows') || ['snowball', 'egg', 'brown_egg', 'blue_egg', 'wind_charge', 'fire_charge', 'firework_rocket'].includes(entry.name),
    tier: 1 },
  { id: 'item.potion', kind: 'item', class: 'potion',
    tiers: { potion: 3, splash_potion: 4, lingering_potion: 5, experience_bottle: 3, ominous_bottle: 6, honey_bottle: 1 } },
  { id: 'item.fuel', kind: 'item', class: 'fuel', tiers: { coal: 2, charcoal: 2, blaze_rod: 5, lava_bucket: 6, coal_block: 4, dried_kelp_block: 2 } },
  { id: 'item.treasure', kind: 'item', class: 'treasure',
    tiers: { diamond: 8, emerald: 6, netherite_ingot: 12, netherite_scrap: 10, nether_star: 15, totem_of_undying: 12,
      enchanted_book: 7, heart_of_the_sea: 10, nautilus_shell: 5, dragon_egg: 15, dragon_breath: 9, echo_shard: 9,
      disc_fragment_5: 6, heavy_core: 12, trial_key: 6, ominous_trial_key: 8, elytra: 13, shulker_shell: 9, ghast_tear: 7,
      wither_skeleton_skull: 10, sniffer_egg: 8, golden_horse_armor: 5 } },
  { id: 'item.treasure.patterns', kind: 'item', class: 'treasure', tier: 7,
    match: (entry) => /^music_disc_|_smithing_template$|_pottery_sherd$|_banner_pattern$/.test(entry.name) },
  { id: 'item.utility', kind: 'item', class: 'utility', tier: 2,
    match: (entry) => /bucket$|_on_a_stick$|spawn_egg$/.test(entry.name) || entry.tags('bundles') || entry.tags('harnesses') || entry.tags('compasses')
      || ['clock', 'map', 'filled_map', 'spyglass', 'lead', 'name_tag', 'saddle', 'ender_pearl', 'ender_eye', 'bone_meal',
        'book', 'writable_book', 'written_book', 'knowledge_book', 'goat_horn', 'firework_star', 'glass_bottle',
        'armor_stand', 'item_frame', 'glow_item_frame', 'painting', 'debug_stick', 'command_block_minecart', 'end_crystal',
        'minecart', 'chest_minecart', 'furnace_minecart', 'hopper_minecart', 'tnt_minecart', 'wind_charge'].includes(entry.name)
      || entry.tags('boats') || entry.tags('chest_boats') },
  { id: 'item.block', kind: 'item', class: 'block', match: (entry) => entry.block !== null, tier: 0 },
  { id: 'item.material', kind: 'item', class: 'material',
    tiers: { stick: 0, flint: 1, string: 1, leather: 2, feather: 1, bone: 1, gunpowder: 3, iron_ingot: 4, iron_nugget: 2,
      raw_iron: 3, copper_ingot: 3, raw_copper: 2, gold_ingot: 5, raw_gold: 4, gold_nugget: 2, redstone: 3, lapis_lazuli: 4,
      quartz: 3, blaze_powder: 5, ender_pearl: 6, slime_ball: 3, amethyst_shard: 4, prismarine_shard: 4, phantom_membrane: 5,
      rabbit_hide: 2, ink_sac: 1, glow_ink_sac: 2, breeze_rod: 6, armadillo_scute: 4, turtle_scute: 5, resin_clump: 2 } },
  // Everything else made in a recipe or dropped (dyes, nuggets, pieces) is material.
  { id: 'item.material.rest', kind: 'item', class: 'material', match: (entry) => entry.name !== 'air', tier: 0 },
  { id: 'item.air', kind: 'item', names: ['air'], class: 'other' },

  // Flags.
  { id: 'item.stackable', kind: 'item', flags: ['stackable'], match: (entry) => entry.item.stackSize > 1 },
  { id: 'item.enchantable', kind: 'item', flags: ['enchantable'],
    tag: ['enchantable/durability', 'enchantable/armor', 'enchantable/weapon', 'enchantable/mining', 'enchantable/bow',
      'enchantable/crossbow', 'enchantable/trident', 'enchantable/fishing', 'enchantable/mace', 'enchantable/equippable'] },
  { id: 'item.consumable', kind: 'item', flags: ['consumable'],
    match: (entry) => entry.food !== null || FOOD_EXTRA.includes(entry.name) || /potion$|^honey_bottle$|^milk_bucket$|^ominous_bottle$/.test(entry.name) },
  { id: 'item.placeable', kind: 'item', flags: ['placeable'], match: (entry) => entry.block !== null && entry.name !== 'air' },
  { id: 'item.fuel.flag', kind: 'item', flags: ['fuel'],
    match: (entry) => entry.tags('logs_that_burn') || entry.tags('planks') || entry.tags('wooden_slabs') || entry.tags('saplings') || entry.tags('coals')
      || ['coal_block', 'blaze_rod', 'stick', 'bamboo', 'dried_kelp_block', 'lava_bucket'].includes(entry.name) },
];
