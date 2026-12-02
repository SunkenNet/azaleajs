// The need-tree: how to come by `count` of an item from what the bot has and knows, the cheapest way first.
//
//   planObtain('iron_pickaxe', 1, world)
//     -> { item: 'iron_pickaxe', how: 'craft', cost, children: [
//          { item: 'iron_ingot', count: 3, how: 'smelt', children: [{ item: 'raw_iron', how: 'mine', tool: ...}, fuel, furnace] },
//          { item: 'stick', count: 2, how: 'craft', children: [...] }, { item: 'crafting_table', how: 'have' } ] }
//
// Sources, each costed in rough seconds of play: what it carries ('have'), a known chest ('withdraw'), a crafting
// recipe ('craft', with a table when the recipe needs one), a furnace recipe ('smelt': input, fuel and a furnace), a
// natural block that drops it ('mine': with the weakest tool that harvests it as a sub-need, cheap when such a block
// was seen, dear when it has to be found, dearer the rarer its tier), a mob that drops it ('hunt'). Items are taken from what it
// carries as the plan uses them, so two needs never count the same planks. The tree is depth-bounded (`maxDepth`) and
// an item already being planned higher up is not a source of itself. A source that failed lately costs more (the
// `failed` map), so the next plan tries another.
//
// Execution (azaleajs:goals' Obtain) takes the first node whose children are all in hand, does it, and plans again:
// there is no stored plan to go stale when a reaction eats the bread or a creeper takes the table.

import { registry } from 'azaleajs:registry';
import { classesNow, classOf, tierOf, CLASS, FLAG } from 'azaleajs:classes';

const CRAFTING = new Set(['crafting_shaped', 'crafting_shapeless', 'crafting_transmute']);
const COOKING = new Set(['smelting', 'smoking', 'blasting']);
// Mobs and blocks of the other dimensions: sources for the nether and end waves, not this one.
const ELSEWHERE_MOBS = new Set(['blaze', 'ghast', 'wither_skeleton', 'piglin', 'piglin_brute', 'hoglin', 'zoglin', 'strider',
  'magma_cube', 'zombified_piglin', 'shulker', 'endermite', 'ender_dragon', 'wither', 'warden', 'elder_guardian', 'guardian',
  'happy_ghast', 'giant', 'illusioner']);
// Mobs a need is never hunted from: the golems (players build them; a village's iron golem is a death for a bot
// with stone tools) and the traders. Their facets are for later waves' goals, not for an iron ingot or an emerald.
const NOT_PREY = new Set(['iron_golem', 'copper_golem', 'snow_golem', 'villager', 'wandering_trader']);
const ELSEWHERE_BLOCKS = ['netherrack', 'soul_sand', 'soul_soil', 'basalt', 'blackstone', 'nether_quartz_ore',
  'nether_gold_ore', 'ancient_debris', 'end_stone', 'crimson_nylium', 'warped_nylium', 'crimson_stem', 'warped_stem',
  'nether_wart_block', 'warped_wart_block', 'shroomlight', 'crimson_fungus', 'warped_fungus', 'crimson_roots', 'warped_roots',
  'weeping_vines', 'twisting_vines', 'nether_sprouts', 'glowstone'];
const OVERWORLD_TAGS = ['base_stone_overworld', 'dirt', 'sand', 'logs', 'leaves', 'flowers', 'small_flowers', 'ice', 'snow',
  'coal_ores', 'iron_ores', 'copper_ores', 'gold_ores', 'redstone_ores', 'lapis_ores', 'diamond_ores', 'emerald_ores', 'saplings',
  'replaceable'];
const OVERWORLD_BLOCKS = new Set(['gravel', 'clay', 'grass_block', 'sugar_cane', 'pumpkin', 'melon', 'cactus', 'vine',
  'lily_pad', 'seagrass', 'kelp', 'kelp_plant', 'sweet_berry_bush', 'brown_mushroom', 'red_mushroom', 'cobweb', 'obsidian',
  'bamboo', 'cocoa', 'mud', 'moss_block', 'dripstone_block', 'pointed_dripstone', 'calcite', 'tuff', 'amethyst_block',
  'amethyst_cluster', 'glow_lichen', 'snow_block', 'powder_snow', 'mycelium', 'podzol', 'packed_ice', 'blue_ice', 'bee_nest',
  'dead_bush', 'short_grass', 'tall_grass', 'fern', 'large_fern', 'cave_vines', 'big_dripleaf', 'small_dripleaf', 'azalea',
  'flowering_azalea', 'spore_blossom', 'hanging_roots', 'rooted_dirt', 'sculk', 'sculk_vein', 'pale_moss_block', 'cinnabar', 'sulfur',
  'potent_sulfur', 'sea_pickle', 'mangrove_roots']);
// What finding a block costs that only a structure or a biome has (a mineshaft's cobwebs, a jungle's cocoa).
const RARE_FINDS = { cobweb: 160, bee_nest: 150, melon: 120, pumpkin: 100, cocoa: 140, bamboo: 120, cactus: 100, sweet_berry_bush: 100,
  mangrove_roots: 160, sculk: 200, sculk_vein: 200, amethyst_cluster: 150, amethyst_block: 150, glow_lichen: 90, cinnabar: 180, sulfur: 180,
  potent_sulfur: 200, mud: 140, pale_moss_block: 180, spore_blossom: 200, big_dripleaf: 160, small_dripleaf: 160, cave_vines: 140,
  moss_block: 120, dripstone_block: 140, pointed_dripstone: 140, packed_ice: 160, blue_ice: 200, snow_block: 100, powder_snow: 140,
  mycelium: 200, podzol: 100, lily_pad: 90, sea_pickle: 120, kelp: 80, kelp_plant: 80, seagrass: 70 };
// Blocks that are round a bot down a mine, and ones that are up on the surface.
const UNDERGROUND_SOURCE = /_ore$|^(stone|deepslate|cobblestone|tuff|granite|diorite|andesite)$/;
const SURFACE_SOURCE = /_(log|leaves|sapling)$|^(sand|dirt|grass_block|short_grass|sugar_cane|pumpkin|melon)$/;
// The tool kinds a block may ask for, weakest correct first (the item names end in these).
const TOOL_ORDER = ['wooden', 'golden', 'stone', 'copper', 'iron', 'diamond', 'netherite'];

let natural = null;
const huntableKinds = new Map();

// The animals a player keeps or befriends rather than hunts (a cat for string, a horse for leather: no).
const PETS = new Set(['cat', 'wolf', 'parrot', 'horse', 'donkey', 'mule', 'llama', 'trader_llama', 'ocelot', 'fox', 'axolotl',
  'allay', 'camel', 'sniffer', 'frog', 'turtle', 'bee', 'panda', 'dolphin', 'armadillo', 'nautilus', 'skeleton_horse', 'zombie_horse']);

// Whether a player hunts a mob for its drops: any that fights, and the friendly ones that are not pets.
export function huntable(mob) {
  let answer = huntableKinds.get(mob);
  if (answer === undefined) {
    answer = !PETS.has(mob);
    huntableKinds.set(mob, answer);
  }
  return answer;
}
let burnableKinds = null;

// What a plan burns in a furnace: coal and charcoal, then every kind of planks.
export function burnables() {
  if (burnableKinds === null) {
    let planks = [];
    try {
      planks = registry().tag('planks', 'item') ?? [];
    } catch {
      planks = [];
    }
    burnableKinds = ['coal', 'charcoal', ...(planks.length > 0 ? planks : ['oak_planks', 'spruce_planks', 'birch_planks'])];
  }
  return burnableKinds;
}

// Whether a block is found in the overworld as it generates (a source to go and find), not only made by players.
export function isNatural(block) {
  if (natural === null) {
    natural = new Set(OVERWORLD_BLOCKS);
    for (const tag of OVERWORLD_TAGS) {
      let members = null;
      try {
        members = registry().tag(tag, 'block');
      } catch {
        members = null;
      }
      for (const member of members ?? []) {
        natural.add(member);
      }
    }
    for (const elsewhere of ELSEWHERE_BLOCKS) {
      natural.delete(elsewhere);
    }
    // Stripped logs and bark blocks are what players make of logs; trees grow logs.
    for (const name of [...natural]) {
      if (name.startsWith('stripped_') || /_(wood|hyphae)$/.test(name)) {
        natural.delete(name);
      }
    }
  }
  return natural.has(block);
}

// What finding one of these blocks costs when none has been seen: by its class and tier (rarer is dearer).
function searchCost(block) {
  const table = classesNow();
  const record = table ? table.blockRecord(block) : 0;
  const cls = classOf(record);
  const tier = tierOf(record);
  if (cls === CLASS.block.resource) {
    return tier <= 1 ? 30 : 20 + tier * tier * 4;
  }
  if (common === null) {
    common = new Set();
    for (const tag of ['base_stone_overworld', 'dirt', 'sand']) {
      try {
        for (const member of registry().tag(tag, 'block') ?? []) {
          common.add(member);
        }
      } catch {
        // no game data
      }
    }
    common.add('gravel');
    common.add('grass_block');
  }
  // Ground is everywhere (deepslate a long dig down); a plant or a block of one biome has to be found, and some only
  // in a structure or a biome a bot comes upon now and then.
  if (block.includes('deepslate')) {
    return 80;
  }
  if (RARE_FINDS[block] !== undefined) {
    return RARE_FINDS[block];
  }
  return common.has(block) ? 15 : 60;
}

let common = null;

function expected(drop) {
  return ((drop.min + drop.max) / 2) * (drop.chance ?? 1);
}

// The weakest correct tool kind (item name) for a block from what `mining` says, or null when the hand does.
function weakestTool(block) {
  const mining = registry().mining(block);
  if (mining === null || !mining.requiresTool) {
    return null;
  }
  const correct = mining.tools.filter((tool) => tool.correct).map((tool) => tool.item);
  for (const material of TOOL_ORDER) {
    const found = correct.find((item) => item.startsWith(material + '_'));
    if (found) {
      return found;
    }
  }
  return correct[0] ?? null;
}

// Whether `have` holds a tool the block drops with (or needs none).
function canHarvestWith(block, have) {
  const mining = registry().mining(block);
  if (mining === null) {
    return false;
  }
  if (!mining.requiresTool) {
    return true;
  }
  return mining.tools.some((tool) => tool.correct && (have.get(tool.item) ?? 0) > 0);
}

// What the planner knows of the world, with defaults: { have: Map, seen(block) -> bool, chests: [{ position, items:
// Map }], failed: Map key -> until (millis), mobsSeen: Set, maxDepth, stations: { crafting_table, furnace } (known
// placed stations), now }.
export function worldFor(input = {}) {
  return {
    have: input.have ?? new Map(),
    seen: input.seen ?? (() => false),
    chests: input.chests ?? [],
    failed: input.failed ?? new Map(),
    mobsSeen: input.mobsSeen ?? new Set(),
    maxDepth: input.maxDepth ?? 10,
    stations: input.stations ?? {},
    now: input.now ?? Date.now(),
    // Sources a plan may not use (a goal that already tried them): 'mine:iron_ore', 'hunt:cow', 'craft:<recipe id>'.
    without: input.without ?? new Set(),
    // The bot is down a mine (no sky, below the surface): what is up there costs the walk.
    underground: input.underground ?? false,
    // How many grown crops of a block it sees ((block) -> count), and the trades it knows of ([{ result, costA, costB,
    // merchant, index, position }]).
    cropsReady: input.cropsReady ?? null,
    offers: input.offers ?? [],
  };
}

function penalty(world, key) {
  const until = world.failed.get(key);
  return until !== undefined && until > world.now ? 400 : 0;
}

// The plan (a node, see the module comment) for `count` of `item`. `left` is what it still has to use (taken from
// as the plan goes); `path` the items being planned above.
export function planObtain(item, count, world, left = new Map(world.have), path = new Set(), depth = 0) {
  item = String(item).replace(/^minecraft:/, '');
  const held = left.get(item) ?? 0;
  if (held >= count) {
    left.set(item, held - count);
    return { item, count, how: 'have', cost: 0, children: [] };
  }
  const short = count - held;
  if (held > 0) {
    left.set(item, 0);
  }
  if (depth >= world.maxDepth || path.has(item)) {
    return { item, count: short, how: 'none', cost: Infinity, children: [], reason: depth >= world.maxDepth ? 'too deep' : 'cycle' };
  }
  path.add(item);
  const options = [];
  // A known chest.
  for (const chest of world.chests) {
    const inChest = chest.items.get(item) ?? 0;
    if (inChest > 0 && !world.without.has('withdraw:' + item)) {
      const cost = 10 + penalty(world, 'withdraw:' + item);
      const node = { item, count: Math.min(short, inChest), how: 'withdraw', chest: chest.position, cost, children: [] };
      options.push((trial) => ({ node, left: trial }));
      break;
    }
  }
  for (const recipe of recipesOf(item)) {
    if (world.without.has('craft:' + recipe.id) || world.without.has('smelt:' + recipe.id)) {
      continue;
    }
    if (CRAFTING.has(recipe.type)) {
      options.push((trial) => craftOption(item, short, recipe, world, trial, path, depth));
    } else if (COOKING.has(recipe.type)) {
      options.push((trial) => smeltOption(item, short, recipe, world, trial, path, depth));
    }
  }
  const sources = sourcesOf(item);
  // Natural blocks only: a table or furnace in sight is someone's (or its own at home), not a source to dig up.
  const blocks = sources.blocks.filter((block) => !world.without.has('mine:' + block) && isNatural(block));
  if (blocks.length > 0) {
    options.push((trial) => mineOption(item, short, blocks, world, trial, path, depth));
  }
  const mobs = sources.entities.filter((mob) => !ELSEWHERE_MOBS.has(mob) && !NOT_PREY.has(mob) && huntable(mob) && !world.without.has('hunt:' + mob));
  if (mobs.length > 0) {
    options.push((trial) => huntOption(item, short, mobs, world, trial));
  }
  // What a player gets by using things: crops, fishing, an item on a block or a mob, a trade, a wait.
  for (const option of usesOf(item, short, world, path, depth)) {
    options.push(option);
  }
  let best = null;
  const stations = { ...world.stations };
  for (const option of options) {
    const trial = new Map(left);
    world.stations = { ...stations };
    const result = option(trial);
    if (result === null || !Number.isFinite(result.node.cost)) {
      continue;
    }
    if (best === null || result.node.cost < best.node.cost) {
      best = result;
      best.stations = world.stations;
    }
  }
  world.stations = best ? best.stations : stations;
  path.delete(item);
  if (best === null) {
    return { item, count: short, how: 'none', cost: Infinity, children: [], reason: options.length === 0 ? 'no source' : 'no way' };
  }
  // The chosen option's view of what is left becomes the plan's.
  left.clear();
  for (const [key, value] of best.left) {
    left.set(key, value);
  }
  return best.node;
}

function recipesOf(item) {
  try {
    return registry().recipesFor(item) ?? [];
  } catch {
    return [];
  }
}

function sourcesOf(item) {
  try {
    return registry().sourcesOf(item) ?? { recipes: [], blocks: [], entities: [] };
  } catch {
    return { recipes: [], blocks: [], entities: [] };
  }
}

// One alternative of a need: the one it holds most of, else the first few tried and the cheapest kept.
function needOption(need, count, world, left, path, depth) {
  const held = need.items.filter((kind) => (left.get(kind) ?? 0) >= count).sort((a, b) => (left.get(b) ?? 0) - (left.get(a) ?? 0));
  if (held.length > 0) {
    return planObtain(held[0], count, world, left, path, depth + 1);
  }
  // Partly held: that kind first; then a kind made straight from something it holds (dark oak planks when it felled
  // a dark oak, not oak planks from oak it has yet to find). Else the first three (oak before the rest, as the data
  // lists them).
  const partly = need.items.filter((kind) => (left.get(kind) ?? 0) > 0);
  const fromHeld = need.items.filter((kind) => !partly.includes(kind) && madeFromHeld(kind, left)).slice(0, 2);
  const tries = [...new Set([...partly, ...fromHeld, ...need.items.slice(0, 3)])].slice(0, 5);
  let best = null;
  let bestLeft = null;
  for (const kind of tries) {
    const trial = new Map(left);
    const node = planObtain(kind, count, world, trial, path, depth + 1);
    if (best === null || node.cost < best.cost) {
      best = node;
      bestLeft = trial;
    }
  }
  if (bestLeft !== null) {
    left.clear();
    for (const [key, value] of bestLeft) {
      left.set(key, value);
    }
  }
  return best;
}

// Whether a crafting recipe of `kind` takes something `left` holds.
function madeFromHeld(kind, left) {
  for (const recipe of recipesOf(kind)) {
    if (CRAFTING.has(recipe.type) && recipe.needs.some((need) => need.items.some((item) => (left.get(item) ?? 0) > 0))) {
      return true;
    }
  }
  return false;
}

function craftOption(item, short, recipe, world, left, path, depth) {
  const times = Math.ceil(short / recipe.result.count);
  const children = [];
  let cost = 3 + times * 0.5 + penalty(world, 'craft:' + recipe.id);
  for (const need of recipe.needs) {
    const node = needOption(need, need.count * times, world, left, path, depth);
    if (node === null || !Number.isFinite(node.cost)) {
      return null;
    }
    children.push(node);
    cost += node.cost;
  }
  if (recipe.station === 'crafting_table' && !world.stations.crafting_table) {
    const table = planObtain('crafting_table', 1, world, left, path, depth + 1);
    if (!Number.isFinite(table.cost)) {
      return null;
    }
    // The table, once there, serves every later craft of the plan.
    children.push(table);
    cost += table.cost;
    world.stations.crafting_table = 'planned';
  }
  // What the craft makes beyond the need is there for the next one.
  const made = times * recipe.result.count;
  if (made > short) {
    left.set(item, (left.get(item) ?? 0) + made - short);
  }
  return { node: { item, count: short, how: 'craft', recipe: recipe.id, station: recipe.station, times, cost, children }, left };
}

function smeltOption(item, short, recipe, world, left, path, depth) {
  const children = [];
  const input = needOption({ items: recipe.ingredients[0], count: short }, short, world, left, path, depth);
  if (input === null || !Number.isFinite(input.cost)) {
    return null;
  }
  children.push(input);
  let cost = 10 + short * 6 + input.cost + penalty(world, 'smelt:' + recipe.id);
  // Fuel: what it holds that burns, else coal or planks (one plank smelts 1.5 items).
  const fuelHeld = ['coal', 'charcoal', 'coal_block'].find((kind) => (left.get(kind) ?? 0) > 0)
    ?? [...left.keys()].find((kind) => /_planks$|_log$|_wood$/.test(kind) && left.get(kind) >= Math.ceil(short / 1.5));
  if (fuelHeld) {
    const amount = /coal/.test(fuelHeld) ? Math.ceil(short / 8) : Math.ceil(short / 1.5);
    const node = planObtain(fuelHeld, Math.min(amount, left.get(fuelHeld)), world, left, path, depth + 1);
    children.push(node);
  } else {
    // Coal, else planks of whatever wood it holds (needOption tries the kinds made from what it carries first).
    const fuel = needOption({ items: burnables() }, Math.ceil(short / 1.5), world, left, path, depth);
    if (fuel === null || !Number.isFinite(fuel.cost)) {
      return null;
    }
    children.push(fuel);
    cost += fuel.cost;
  }
  const station = recipe.station ?? 'furnace';
  if (!world.stations[station]) {
    const furnace = planObtain(station, 1, world, left, path, depth + 1);
    if (!Number.isFinite(furnace.cost)) {
      return null;
    }
    children.push(furnace);
    cost += furnace.cost;
    world.stations[station] = 'planned';
  }
  return { node: { item, count: short, how: 'smelt', recipe: recipe.id, station, cost, children }, left };
}

function mineOption(item, short, blocks, world, left, path, depth) {
  let best = null;
  for (const block of blocks) {
    let tool = canHarvestWith(block, left) ? null : weakestTool(block);
    let drops;
    try {
      drops = registry().dropsOf(block, tool ?? bestCorrect(block, left));
    } catch {
      continue;
    }
    let drop = drops.find((entry) => entry.item === item);
    if (!drop) {
      // Some blocks give an item only to shears (vines, seagrass, a cobweb's block, leaves).
      try {
        drop = registry().dropsOf(block, 'shears').find((entry) => entry.item === item);
      } catch {
        drop = null;
      }
      tool = drop ? 'shears' : tool;
    }
    const each = drop ? expected(drop) : 0;
    if (each <= 0) {
      continue;
    }
    const count = Math.ceil(short / each);
    const seen = world.seen(block);
    // Down a mine, trees are a long walk up and back, and the ores are round it.
    const where = world.underground && !seen ? (UNDERGROUND_SOURCE.test(block) ? -10 : SURFACE_SOURCE.test(block) ? 60 : 0) : 0;
    const cost = (seen ? 10 : searchCost(block)) + where + count * 4 + penalty(world, 'mine:' + block);
    if (best === null || cost < best.cost) {
      best = { block, tool, count, cost };
    }
  }
  if (best === null) {
    return null;
  }
  const children = [];
  let cost = best.cost;
  if (best.tool !== null) {
    const toolNode = planObtain(best.tool, 1, world, left, path, depth + 1);
    if (!Number.isFinite(toolNode.cost)) {
      return null;
    }
    // The tool stays: whatever needs it next has it too.
    left.set(best.tool, (left.get(best.tool) ?? 0) + 1);
    children.push(toolNode);
    cost += toolNode.cost;
  }
  // Every block kind it could mine for the item with the tools it will have (stone or deepslate iron alike).
  const kinds = blocks.filter((block) => block === best.block || weakestTool(block) === weakestTool(best.block));
  return { node: { item, count: short, how: 'mine', block: best.block, blocks: kinds, tool: best.tool, cost, children }, left };
}

function bestCorrect(block, have) {
  const mining = registry().mining(block);
  if (mining === null) {
    return null;
  }
  const tool = mining.tools.find((candidate) => candidate.correct && (have.get(candidate.item) ?? 0) > 0);
  return tool ? tool.item : null;
}

function huntOption(item, short, mobs, world, left) {
  let best = null;
  for (const mob of mobs) {
    let drops;
    try {
      drops = registry().entityDrops(mob);
    } catch {
      continue;
    }
    const drop = drops.find((entry) => entry.item === item);
    const each = drop ? expected(drop) : 0;
    if (each <= 0) {
      continue;
    }
    const table = classesNow();
    const record = table ? table.entityRecord(mob) : 0;
    const cls = classOf(record);
    // Danger counts steeply: a zombie is a fight, an iron golem is a death.
    const fights = cls === CLASS.entity.hostile || cls === CLASS.entity.boss || cls === CLASS.entity.neutral;
    const danger = fights ? tierOf(record) * tierOf(record) * 4 : 0;
    // A fish or a squid is not run down on foot: a rod or a bucket is the way.
    const swims = (record & FLAG.entity.swims) !== 0 ? 80 : 0;
    const kills = Math.ceil(short / each);
    const cost = (world.mobsSeen.has(mob) ? 15 : 45) + danger + swims + kills * 10 + penalty(world, 'hunt:' + mob);
    if (best === null || cost < best.cost) {
      best = { mob, kills, cost };
    }
  }
  if (best === null) {
    return null;
  }
  return { node: { item, count: short, how: 'hunt', mob: best.mob, mobs, kills: best.kills, cost: best.cost, children: [] }, left };
}

// --- sources a player gets by using things ------------------------------------------------------------------------
//
// Not in the data (they are vanilla's code): a crop grown and harvested, a fish on a line, an item used on a block or a
// mob (shears on a hive, an axe on a log, a bucket on a cow), concrete powder set in water, an egg a chicken lays, a
// villager's trade. Each is a node like any other: its tool is a child the plan makes first.

// The crop blocks that give an item, and the seed that plants each (azaleajs:skills/farm's table, kept here so the
// planner does not load the skills).
const CROP_OF = { wheat: 'wheat', wheat_seeds: 'wheat', carrot: 'carrots', potato: 'potatoes', beetroot: 'beetroots',
  beetroot_seeds: 'beetroots', torchflower_seeds: 'torchflower_crop', pitcher_pod: 'pitcher_crop' };
const VILLAGE_CROPS = new Set(['wheat', 'carrots', 'potatoes', 'beetroots']);
// What fishing in open water brings up: the share of each table (unenchanted rod), then its entries' chances.
const FISHING = [['gameplay/fishing/fish', 0.85], ['gameplay/fishing/junk', 0.1], ['gameplay/fishing/treasure', 0.05]];
// An item used on a block: { use (the item, or '#axes'), blocks, becomes (the block it turns into, mined after), yields
// (items it gives per use), ready (block properties it must have) }.
const BLOCK_USES = [
  { item: 'honeycomb', use: 'shears', blocks: ['bee_nest', 'beehive'], yields: 3, ready: { honey_level: '5' } },
  { item: 'honey_bottle', use: 'glass_bottle', blocks: ['bee_nest', 'beehive'], yields: 1, ready: { honey_level: '5' } },
  { item: 'carved_pumpkin', use: 'shears', blocks: ['pumpkin'], becomes: 'carved_pumpkin' },
  { item: 'mud', use: 'potion', blocks: ['dirt', 'coarse_dirt', 'rooted_dirt'], becomes: 'mud' },
];
// An item used on a liquid it looks at.
const LIQUID_USES = [
  { item: 'water_bucket', use: 'bucket', liquid: 'water' },
  { item: 'lava_bucket', use: 'bucket', liquid: 'lava' },
  { item: 'potion', use: 'glass_bottle', liquid: 'water' },
];
// An item used on a mob.
const MOB_USES = [
  { item: 'milk_bucket', use: 'bucket', mobs: ['cow', 'mooshroom', 'goat'] },
  { item: 'armadillo_scute', use: 'brush', mobs: ['armadillo'] },
  { item: 'mushroom_stew', use: 'bowl', mobs: ['mooshroom'] },
  { item: 'cod_bucket', use: 'water_bucket', mobs: ['cod'] },
  { item: 'salmon_bucket', use: 'water_bucket', mobs: ['salmon'] },
  { item: 'tropical_fish_bucket', use: 'water_bucket', mobs: ['tropical_fish'] },
  { item: 'pufferfish_bucket', use: 'water_bucket', mobs: ['pufferfish'] },
  { item: 'axolotl_bucket', use: 'water_bucket', mobs: ['axolotl'] },
  { item: 'tadpole_bucket', use: 'water_bucket', mobs: ['tadpole'] },
];
// What a mob leaves lying about if a player waits near it.
const LAID = { egg: ['chicken'], brown_egg: ['chicken'], blue_egg: ['chicken'] };
const STRIPPED = /^stripped_(.+_(log|wood|stem|hyphae)|bamboo_block)$/;
// Copper left out in the world turns exposed, then weathered, then oxidized (about an hour a stage in loaded ground).
const WEATHERED = /^(exposed|weathered|oxidized)_(.+)$/;
const STAGES = ['', 'exposed_', 'weathered_', 'oxidized_'];
const CONCRETE = /^(.+)_concrete$/;

let fishingChances = null;

// Each item's chance per catch: Map item -> chance.
export function fishingLoot() {
  if (fishingChances === null) {
    fishingChances = new Map();
    for (const [table, share] of FISHING) {
      let entries = [];
      try {
        entries = registry().lootOf(table) ?? [];
      } catch {
        entries = [];
      }
      for (const entry of entries) {
        fishingChances.set(entry.item, (fishingChances.get(entry.item) ?? 0) + share * (entry.chance ?? 0));
      }
    }
  }
  return fishingChances;
}

// The block-use rule for an item, stripped logs and concrete included (they follow from the item's name).
function blockUseOf(item) {
  const rule = BLOCK_USES.find((entry) => entry.item === item);
  if (rule) {
    return rule;
  }
  const stripped = STRIPPED.exec(item);
  if (stripped && registry().block(item.replace(/^stripped_/, ''))) {
    // Dearer than felling: planks are never made the long way round.
    return { item, use: '#axes', blocks: [item.replace(/^stripped_/, '')], becomes: item, extra: 40 };
  }
  return null;
}

// What a weathered copper item weathers from: { from (the unweathered item), stage (1-3) }, or null.
export function weatheringOf(item) {
  const match = WEATHERED.exec(item);
  if (!match) {
    return null;
  }
  const base = match[2] === 'copper' ? 'copper_block' : match[2];
  try {
    return registry().item(base) && registry().block(base) ? { from: base, stage: STAGES.indexOf(match[1] + '_') } : null;
  } catch {
    return null;
  }
}

// The options for an item from the uses above; each a function of a trial `left` map, as planObtain's.
function usesOf(item, short, world, path, depth) {
  const out = [];
  const weathering = weatheringOf(item);
  if (weathering && !world.without.has('weather:' + item)) {
    out.push((trial) => {
      const from = planObtain(weathering.from, short, world, trial, path, depth + 1);
      if (!Number.isFinite(from.cost)) {
        return null;
      }
      const node = { item, count: short, how: 'weather', from: weathering.from, stage: weathering.stage, cost: from.cost + 400 * weathering.stage,
        children: [from] };
      return toolOption(node, world, trial, path, depth, (kind) => /_pickaxe$/.test(kind), 'wooden_pickaxe');
    });
  }
  const key = (how) => how + ':' + item;
  const crop = CROP_OF[item];
  if (crop && !world.without.has(key('harvest'))) {
    const ready = world.cropsReady ? world.cropsReady(crop) : 0;
    if (ready > 0) {
      out.push((trial) => ({ node: { item, count: short, how: 'harvest', block: crop, cost: 8 + short * 3 + penalty(world, key('harvest')), children: [] },
        left: trial }));
    }
  }
  const chance = fishingLoot().get(item) ?? 0;
  if (chance > 0 && !world.without.has(key('fish'))) {
    out.push((trial) => toolOption({ item, count: short, how: 'fish', tool: 'fishing_rod',
      cost: (world.seen('water') ? 20 : 60) + Math.ceil(short / chance) * 20 + penalty(world, key('fish')) }, world, trial, path, depth));
  }
  const blockUse = blockUseOf(item);
  if (blockUse && !world.without.has(key('use'))) {
    const seen = blockUse.blocks.some((block) => world.seen(block));
    const tool = blockUse.use === '#axes' ? 'wooden_axe' : blockUse.use;
    const anyAxe = blockUse.use === '#axes';
    const each = blockUse.yields ?? 1;
    const searching = blockUse.blocks.reduce((best, block) => Math.min(best, isNatural(block) ? searchCost(block) : Infinity), Infinity);
    const base = seen ? 12 : Math.max(searching, blockUse.ready ? 150 : 0);
    if (!Number.isFinite(base) && !blockUse.ready) {
      // A block the land does not have (bamboo planks' block): made, put down, then used.
      out.push((trial) => {
        const block = planObtain(blockUse.blocks[0], short, world, trial, path, depth + 1);
        if (!Number.isFinite(block.cost)) {
          return null;
        }
        const node = { item, count: short, how: 'use', use: blockUse.use, blocks: blockUse.blocks, becomes: blockUse.becomes ?? null, place: blockUse.blocks[0],
          cost: block.cost + 10 + short * 8 + penalty(world, key('use')), children: [block] };
        return toolOption(node, world, trial, path, depth, blockUse.use === '#axes' ? (kind) => /_axe$/.test(kind) : null, tool);
      });
    }
    if (Number.isFinite(base)) {
      out.push((trial) => toolOption({ item, count: short, how: 'use', use: blockUse.use, blocks: blockUse.blocks, becomes: blockUse.becomes ?? null,
        ready: blockUse.ready ?? null, cost: base + (blockUse.extra ?? 0) + Math.ceil(short / each) * 6 + penalty(world, key('use')) }, world, trial, path, depth,
      anyAxe ? (kind) => /_axe$/.test(kind) : null, tool));
    }
  }
  const concrete = CONCRETE.exec(item);
  if (concrete && registry().item(concrete[1] + '_concrete_powder') && !world.without.has(key('set'))) {
    out.push((trial) => {
      const powder = planObtain(concrete[1] + '_concrete_powder', short, world, trial, path, depth + 1);
      if (!Number.isFinite(powder.cost)) {
        return null;
      }
      const node = { item, count: short, how: 'set', from: concrete[1] + '_concrete_powder', cost: powder.cost + 20 + short * 5, children: [powder] };
      return toolOption(node, world, trial, path, depth, (kind) => /_pickaxe$/.test(kind), 'wooden_pickaxe');
    });
  }
  const liquid = LIQUID_USES.find((entry) => entry.item === item);
  if (liquid && !world.without.has(key('fill'))) {
    out.push((trial) => toolOption({ item, count: short, how: 'fill', use: liquid.use, liquid: liquid.liquid,
      cost: (world.seen(liquid.liquid) ? 8 : liquid.liquid === 'lava' ? 120 : 40) + short * 4 + penalty(world, key('fill')) }, world, trial, path, depth,
    null, liquid.use, true));
  }
  const mobUse = MOB_USES.find((entry) => entry.item === item);
  if (mobUse && !world.without.has(key('use'))) {
    const seen = mobUse.mobs.some((mob) => world.mobsSeen.has(mob));
    out.push((trial) => toolOption({ item, count: short, how: 'use', use: mobUse.use, mobs: mobUse.mobs,
      cost: (seen ? 15 : 70) + short * 8 + penalty(world, key('use')) }, world, trial, path, depth, null, mobUse.use, true));
  }
  if (LAID[item] && !world.without.has(key('wait'))) {
    const seen = LAID[item].some((mob) => world.mobsSeen.has(mob));
    out.push((trial) => ({ node: { item, count: short, how: 'wait', mobs: LAID[item], cost: (seen ? 90 : 160) + short * 40 + penalty(world, key('wait')),
      children: [] }, left: trial }));
  }
  for (const offer of world.offers ?? []) {
    if (offer.result?.item !== item || offer.outOfStock || world.without.has(key('trade'))) {
      continue;
    }
    out.push((trial) => {
      const times = Math.ceil(short / Math.max(1, offer.result.count));
      const children = [];
      let cost = 25 + times * 3 + penalty(world, key('trade'));
      for (const price of [offer.costA, offer.costB].filter(Boolean)) {
        const paid = planObtain(price.item, price.count * times, world, trial, path, depth + 1);
        if (!Number.isFinite(paid.cost)) {
          return null;
        }
        children.push(paid);
        cost += paid.cost;
      }
      return { node: { item, count: short, how: 'trade', merchant: offer.merchant, offer: offer.index, position: offer.position, times, cost, children },
        left: trial };
    });
    break;
  }
  return out;
}

// A use node with the tool it needs as a child (made first, kept after). `accepts` takes any carried kind as the tool
// (any axe); `consumed`: the tool is used up (a bucket becomes a water bucket).
function toolOption(node, world, left, path, depth, accepts = null, tool = node.tool ?? node.use, consumed = false) {
  const children = node.children ?? [];
  let cost = node.cost;
  const held = accepts ? [...left.keys()].find((kind) => accepts(kind) && (left.get(kind) ?? 0) > 0) : null;
  if (held) {
    node.tool = held;
  } else if (tool) {
    const amount = consumed ? node.count : 1;
    const toolNode = planObtain(tool, amount, world, left, path, depth + 1);
    if (!Number.isFinite(toolNode.cost)) {
      return null;
    }
    if (!consumed) {
      left.set(tool, (left.get(tool) ?? 0) + 1);
    }
    children.push(toolNode);
    cost += toolNode.cost;
    node.tool = tool;
  }
  return { node: { ...node, cost, children }, left };
}

// The first node to act on: depth first, the first whose children are all in hand. Null when the plan is done or
// cannot be done.
export function nextStep(node) {
  if (node.how === 'have') {
    return null;
  }
  if (!Number.isFinite(node.cost)) {
    return node;
  }
  for (const child of node.children) {
    const step = nextStep(child);
    if (step !== null) {
      return step;
    }
  }
  return node;
}

// A plan as one line per node, for logs and the MCP: '  craft iron_pickaxe x1 (cost 210)'.
export function describePlan(node, indent = '') {
  const source = node.block ? ' from ' + node.block : node.mob ? ' from ' + node.mob : '';
  const cost = Number.isFinite(node.cost) ? ' (cost ' + Math.round(node.cost) + ')' : ' (' + (node.reason ?? 'no way') + ')';
  const lines = [indent + node.how + ' ' + node.item + ' x' + node.count + source + cost];
  for (const child of node.children) {
    lines.push(...describePlan(child, indent + '  '));
  }
  return lines;
}

let reachable = null;

// Whether the uses above give an item from what `has` says is reachable: the tool and a natural block or an overworld
// mob to use it on.
function usableFrom(item, has) {
  const crop = CROP_OF[item];
  // A village's fields grow them; a field of its own from a seed it has.
  if (crop && (VILLAGE_CROPS.has(crop) || Object.entries(CROP_OF).some(([seed, block]) => block === crop && seed !== item && has(seed)))) {
    return true;
  }
  if ((fishingLoot().get(item) ?? 0) > 0 && has('fishing_rod')) {
    return true;
  }
  const blockUse = blockUseOf(item);
  if (blockUse && blockUse.blocks.some((block) => isNatural(block) || (!blockUse.ready && has(block)))
    && (blockUse.use === '#axes' ? has('wooden_axe') || has('stone_axe') : has(blockUse.use))) {
    return true;
  }
  const weathering = weatheringOf(item);
  if (weathering && has(weathering.from) && has('wooden_pickaxe')) {
    return true;
  }
  const concrete = CONCRETE.exec(item);
  if (concrete && has(concrete[1] + '_concrete_powder') && has('wooden_pickaxe')) {
    return true;
  }
  const liquid = LIQUID_USES.find((entry) => entry.item === item);
  if (liquid && has(liquid.use)) {
    return true;
  }
  const mobUse = MOB_USES.find((entry) => entry.item === item);
  if (mobUse && has(mobUse.use)) {
    return true;
  }
  return Boolean(LAID[item]);
}

// Every item the need-tree can come by from nothing in the overworld: a fixpoint over natural blocks (with a tool it
// can make), overworld mobs and recipes whose every need (and station, and fuel) it can make. What the catalogue
// counts Obtain for; one pass over the data, kept for the process.
export function reachableItems() {
  if (reachable !== null) {
    return reachable;
  }
  const data = registry();
  const items = data.items.map((item) => item.name).filter((name) => name !== 'air');
  const out = new Set();
  const has = (name) => out.has(name);
  const fuel = () => has('coal') || has('oak_planks') || has('charcoal');
  let changed = true;
  while (changed) {
    changed = false;
    for (const item of items) {
      if (out.has(item)) {
        continue;
      }
      const sources = sourcesOf(item);
      let ok = sources.entities.some((mob) => !ELSEWHERE_MOBS.has(mob) && !NOT_PREY.has(mob) && huntable(mob));
      ok = ok || sources.blocks.some((block) => {
        if (!isNatural(block)) {
          return false;
        }
        const tool = weakestTool(block);
        return tool === null || has(tool);
      });
      ok = ok || usableFrom(item, has);
      ok = ok || recipesOf(item).some((recipe) => {
        if (CRAFTING.has(recipe.type)) {
          return recipe.needs.every((need) => need.items.some(has)) && (recipe.station !== 'crafting_table' || has('crafting_table'));
        }
        if (COOKING.has(recipe.type)) {
          return recipe.ingredients[0].some(has) && has(recipe.station ?? 'furnace') && fuel();
        }
        return false;
      });
      if (ok) {
        out.add(item);
        changed = true;
      }
    }
  }
  reachable = out;
  return out;
}
