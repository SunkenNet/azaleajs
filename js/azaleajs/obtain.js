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

// --- what the game data says of an item and a block ---------------------------------------------------------------
//
// One plan asks for the same few hundreds of times, so each is worked out once. What was asked for while there was no
// game data is not kept: it may come yet.

const sourceFacts = new Map();
const toolFacts = new Map();
const dropFacts = new Map();

// Where an item can come from, whatever the world is like: { recipes: [{ recipe, crafted, crafting, smelting }] (the
// last two its names in `without` and `failed`), madeOf (what its crafting recipes take, any of it), blocks (natural
// ones that drop it), mobs, uses (usesFor) }.
function factsOf(item) {
  let facts = sourceFacts.get(item);
  if (facts !== undefined) {
    return facts;
  }
  let recipes = [];
  let sources = null;
  try {
    recipes = registry().recipesFor(item) ?? [];
    sources = registry().sourcesOf(item);
  } catch {
    // no game data
  }
  const usable = recipes.filter((recipe) => CRAFTING.has(recipe.type) || COOKING.has(recipe.type));
  const crafts = usable.filter((recipe) => CRAFTING.has(recipe.type));
  facts = {
    recipes: usable.map((recipe) => ({ recipe, crafted: CRAFTING.has(recipe.type), crafting: 'craft:' + recipe.id, smelting: 'smelt:' + recipe.id })),
    madeOf: [...new Set(crafts.flatMap((recipe) => recipe.needs.flatMap((need) => need.items)))],
    // Natural blocks only: a table or furnace in sight is someone's (or its own at home), not a source to dig up.
    blocks: (sources?.blocks ?? []).filter(isNatural),
    mobs: (sources?.entities ?? []).filter((mob) => !ELSEWHERE_MOBS.has(mob) && !NOT_PREY.has(mob) && huntable(mob)),
    uses: usesFor(item),
  };
  if (sources !== null) {
    sourceFacts.set(item, facts);
  }
  return facts;
}

// The tools a block drops with, from what `mining` says: { needed (or the hand does), correct (as the data lists them),
// weakest (the one to make first, null when none is needed) }, or null for no such block.
function toolsFor(block) {
  let facts = toolFacts.get(block);
  if (facts === undefined) {
    const mining = registry().mining(block);
    facts = null;
    if (mining !== null) {
      const correct = mining.tools.filter((tool) => tool.correct).map((tool) => tool.item);
      let weakest = null;
      if (mining.requiresTool) {
        const material = TOOL_ORDER.find((name) => correct.some((item) => item.startsWith(name + '_')));
        weakest = (material ? correct.find((item) => item.startsWith(material + '_')) : correct[0]) ?? null;
      }
      facts = { needed: mining.requiresTool, correct, weakest };
    }
    toolFacts.set(block, facts);
  }
  return facts;
}

// The weakest correct tool kind (item name) for a block, or null when the hand does.
function weakestTool(block) {
  return toolsFor(block)?.weakest ?? null;
}

// The first correct tool for a block that `have` holds, or null.
function correctHeld(block, have) {
  for (const tool of toolsFor(block)?.correct ?? []) {
    if ((have.get(tool) ?? 0) > 0) {
      return tool;
    }
  }
  return null;
}

// How many of `item` a block broken with `tool` (null is the hand) gives on average, or undefined when it never does.
// Throws when there is no game data.
function dropsEach(block, tool, item) {
  const key = tool === null ? block : block + ' ' + tool;
  let each = dropFacts.get(key);
  if (each === undefined) {
    each = new Map();
    for (const drop of registry().dropsOf(block, tool)) {
      if (!each.has(drop.item)) {
        each.set(drop.item, expected(drop));
      }
    }
    dropFacts.set(key, each);
  }
  return each.get(item);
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

// --- the search ----------------------------------------------------------------------------------------------------
//
// The cheapest plan is found by trying every way, and there are thousands even for a bed: a need has kinds, each kind
// recipes, each of those needs. Two things keep that small. A way is only followed while it can still cost less than
// the best one known (`limit`; no way costs less than nothing), and ways that need nothing else are looked at first,
// as their cost is a bound for the others at once. And what a way takes from what is left is noted in a journal and put
// back, where a copy of everything carried for each way was most of the work.

// Costs are sums taken in different orders: a limit is given this much room, and the sums themselves decide.
const ROOM = 1e-6;

// The plan (a node, see the module comment) for `count` of `item`. Counts the stations it plans into world.stations,
// so that a second plan for the same world can use them. With a `limit` (above 0): only a plan that costs less.
export function planObtain(item, count, world, limit = Infinity) {
  const search = { world, left: new Map(world.have), path: new Set(), journal: [] };
  return plan(search, String(item).replace(/^minecraft:/, ''), count, 0, limit);
}

// Sets what is left of an item.
function leave(search, item, count) {
  search.journal.push(item, search.left.get(item));
  search.left.set(item, count);
}

// Puts back what was left when the journal was `noted` long.
function undo(search, noted) {
  const { journal, left } = search;
  while (journal.length > noted) {
    const count = journal.pop();
    const item = journal.pop();
    if (count === undefined) {
      left.delete(item);
    } else {
      left.set(item, count);
    }
  }
}

// What changed since then, for redo after an undo: [item, count, item, count, ...].
function changesSince(search, noted) {
  const { journal, left } = search;
  const changes = [];
  for (let index = noted; index < journal.length; index += 2) {
    changes.push(journal[index], left.get(journal[index]));
  }
  return changes;
}

function redo(search, changes) {
  for (let index = 0; index < changes.length; index += 2) {
    if (search.left.get(changes[index]) !== changes[index + 1]) {
      leave(search, changes[index], changes[index + 1]);
    }
  }
}

function plan(search, item, count, depth, limit) {
  const { world, left, path } = search;
  const held = left.get(item) ?? 0;
  if (held >= count) {
    leave(search, item, held - count);
    return { item, count, how: 'have', cost: 0, children: [] };
  }
  const short = count - held;
  if (held > 0) {
    leave(search, item, 0);
  }
  if (depth >= world.maxDepth || path.has(item)) {
    return { item, count: short, how: 'none', cost: Infinity, children: [], reason: depth >= world.maxDepth ? 'too deep' : 'cycle' };
  }
  path.add(item);
  const noted = search.journal.length;
  const stations = world.stations;
  const ways = waysTo(search, item, short, depth, limit);
  let best = null;
  let bestAt = 0;
  let changes = null;
  let planned = stations;
  let within = limit;
  for (const way of ways.sort(easiestFirst)) {
    if (way.cost > within) {
      continue;
    }
    const node = way.needs === null ? way.node : way.needs(within + ROOM);
    // Of two that cost the same it is the first in the list of sources.
    if (node !== null && Number.isFinite(node.cost) && (node.cost < within || (best !== null && node.cost === within && way.at < bestAt))) {
      best = node;
      bestAt = way.at;
      changes = changesSince(search, noted);
      planned = world.stations;
      within = node.cost;
    }
    undo(search, noted);
    world.stations = stations;
  }
  path.delete(item);
  if (best === null) {
    return { item, count: short, how: 'none', cost: Infinity, children: [], reason: ways.length === 0 ? 'no source' : 'no way' };
  }
  // The chosen way's view of what is left becomes the plan's.
  redo(search, changes);
  world.stations = planned;
  return best;
}

function easiestFirst(a, b) {
  return (a.needs === null ? 0 : 1) - (b.needs === null ? 0 : 1) || a.cost - b.cost || a.at - b.at;
}

// The ways to come by an item: [{ at (its place in the list), cost, node, needs }]. One that needs nothing else is its
// node; of any other `cost` is what it costs at the least and needs(limit) works out the rest: its node, or null when
// it cannot be done for less than `limit`.
function waysTo(search, item, short, depth, limit) {
  const { world, left } = search;
  const { recipes, blocks, mobs, uses } = factsOf(item);
  const ways = [];
  const done = (node) => ways.push({ at: ways.length, cost: node?.cost ?? Infinity, node, needs: null });
  const needing = (cost, needs) => ways.push({ at: ways.length, cost, node: null, needs });
  // A known chest.
  for (const chest of world.chests) {
    const inChest = chest.items.get(item) ?? 0;
    if (inChest > 0 && !world.without.has('withdraw:' + item)) {
      done({ item, count: Math.min(short, inChest), how: 'withdraw', chest: chest.position, cost: 10 + penalty(world, 'withdraw:' + item), children: [] });
      break;
    }
  }
  for (const { recipe, crafted, crafting, smelting } of recipes) {
    if (world.without.has(crafting) || world.without.has(smelting)) {
      continue;
    }
    if (crafted) {
      const times = Math.ceil(short / recipe.result.count);
      const cost = 3 + times * 0.5 + penalty(world, crafting);
      needing(cost, (within) => craftWay(search, item, short, recipe, times, cost, depth, within));
    } else {
      const cost = 10 + short * 6 + penalty(world, smelting);
      needing(cost, (within) => smeltWay(search, item, short, recipe, cost, depth, within));
    }
  }
  const minable = world.without.size === 0 ? blocks : blocks.filter((block) => !world.without.has('mine:' + block));
  if (minable.length > 0) {
    // Whether a block is in sight is asked of the world, so not for what costs too much however near it is.
    const source = limit > MINE_LEAST ? easiestBlock(item, short, minable, world, left) : null;
    if (source === null || source.tool === null) {
      done(source && mineNode(item, short, minable, source, source.cost, []));
    } else {
      needing(source.cost, (within) => mineWay(search, item, short, minable, source, depth, within));
    }
  }
  const prey = world.without.size === 0 ? mobs : mobs.filter((mob) => !world.without.has('hunt:' + mob));
  if (prey.length > 0) {
    done(huntNode(item, short, prey, world));
  }
  // What a player gets by using things: crops, fishing, an item on a block or a mob, a trade, a wait.
  if (uses !== null || world.offers.length > 0) {
    useWays(search, item, short, uses ?? NO_USES, depth, done, needing);
  }
  return ways;
}

// One alternative of a need: the one it holds most of, else the first few tried and the cheapest kept.
function needOf(search, items, count, depth, limit) {
  const { left } = search;
  let most = null;
  for (const kind of items) {
    const held = left.get(kind) ?? 0;
    if (held >= count && (most === null || held > left.get(most))) {
      most = kind;
    }
  }
  if (most !== null) {
    return plan(search, most, count, depth + 1, limit);
  }
  // Partly held: that kind first; then a kind made straight from something it holds (dark oak planks when it felled
  // a dark oak, not oak planks from oak it has yet to find). Else the first three (oak before the rest, as the data
  // lists them).
  const holds = (kind) => (left.get(kind) ?? 0) > 0;
  const tries = new Set(items.filter(holds));
  let fromHeld = 0;
  for (let index = 0; index < items.length && fromHeld < 2; index++) {
    if (!holds(items[index]) && factsOf(items[index]).madeOf.some(holds)) {
      tries.add(items[index]);
      fromHeld++;
    }
  }
  items.slice(0, 3).forEach((kind) => tries.add(kind));
  const kinds = [...tries].slice(0, 5);
  const noted = search.journal.length;
  let best = null;
  let changes = [];
  for (const [index, kind] of kinds.entries()) {
    // The stations a kind plans count for the next ones too, taken or not, so each is followed to its end; but for the
    // last, when none before it will do.
    const last = index === kinds.length - 1 && (best === null || best.cost >= limit);
    const node = plan(search, kind, count, depth + 1, last ? limit : Infinity);
    if (best === null || node.cost < best.cost) {
      best = node;
      changes = changesSince(search, noted);
    }
    undo(search, noted);
  }
  redo(search, changes);
  return best;
}

function craftWay(search, item, short, recipe, times, least, depth, limit) {
  const { world, left } = search;
  const children = [];
  let cost = least;
  for (const need of recipe.needs) {
    const node = needOf(search, need.items, need.count * times, depth, limit - cost);
    if (node === null || (cost += node.cost) >= limit) {
      return null;
    }
    children.push(node);
  }
  if (recipe.station === 'crafting_table' && !world.stations.crafting_table) {
    const table = plan(search, 'crafting_table', 1, depth + 1, limit - cost);
    if ((cost += table.cost) >= limit) {
      return null;
    }
    // The table, once there, serves every later craft of the plan.
    children.push(table);
    world.stations = { ...world.stations, crafting_table: 'planned' };
  }
  // What the craft makes beyond the need is there for the next one.
  const made = times * recipe.result.count;
  if (made > short) {
    leave(search, item, (left.get(item) ?? 0) + made - short);
  }
  return { item, count: short, how: 'craft', recipe: recipe.id, station: recipe.station, times, cost, children };
}

function smeltWay(search, item, short, recipe, least, depth, limit) {
  const { world, left } = search;
  const children = [];
  let cost = least;
  const input = needOf(search, recipe.ingredients[0], short, depth, limit - cost);
  if (input === null || (cost += input.cost) >= limit) {
    return null;
  }
  children.push(input);
  // Fuel: what it holds that burns, else coal or planks (one plank smelts 1.5 items).
  const fuelHeld = ['coal', 'charcoal', 'coal_block'].find((kind) => (left.get(kind) ?? 0) > 0)
    ?? heldKind(left, (kind, count) => count >= Math.ceil(short / 1.5) && /_planks$|_log$|_wood$/.test(kind));
  if (fuelHeld !== null) {
    const amount = /coal/.test(fuelHeld) ? Math.ceil(short / 8) : Math.ceil(short / 1.5);
    children.push(plan(search, fuelHeld, Math.min(amount, left.get(fuelHeld)), depth + 1, limit - cost));
  } else {
    // Coal, else planks of whatever wood it holds (needOf tries the kinds made from what it carries first).
    const fuel = needOf(search, burnables(), Math.ceil(short / 1.5), depth, limit - cost);
    if (fuel === null || (cost += fuel.cost) >= limit) {
      return null;
    }
    children.push(fuel);
  }
  const station = recipe.station ?? 'furnace';
  if (!world.stations[station]) {
    const furnace = plan(search, station, 1, depth + 1, limit - cost);
    if ((cost += furnace.cost) >= limit) {
      return null;
    }
    children.push(furnace);
    world.stations = { ...world.stations, [station]: 'planned' };
  }
  return { item, count: short, how: 'smelt', recipe: recipe.id, station, cost, children };
}

// The first kind it holds that `accepts` takes, or null.
function heldKind(left, accepts) {
  for (const [kind, count] of left) {
    if (count > 0 && accepts(kind, count)) {
      return kind;
    }
  }
  return null;
}

// What mining costs when the block is right there and one does (underground a block of the rock is ten nearer).
const MINE_LEAST = 9;

// The block that gives an item for the least, its tool aside: { block, tool (to be made first, or null), count, cost },
// or null when none gives it.
function easiestBlock(item, short, blocks, world, left) {
  let best = null;
  for (const block of blocks) {
    const tools = toolsFor(block);
    const held = correctHeld(block, left);
    let tool = tools === null || !tools.needed || held !== null ? null : tools.weakest;
    let each;
    try {
      each = dropsEach(block, tool ?? held, item);
    } catch {
      continue;
    }
    if (each === undefined) {
      // Some blocks give an item only to shears (vines, seagrass, a cobweb's block, leaves).
      try {
        each = dropsEach(block, 'shears', item);
      } catch {
        each = undefined;
      }
      tool = each === undefined ? tool : 'shears';
    }
    if (each === undefined || each <= 0) {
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
  return best;
}

function mineNode(item, short, blocks, source, cost, children) {
  // Every block kind it could mine for the item with the tools it will have (stone or deepslate iron alike).
  const kinds = blocks.filter((block) => block === source.block || weakestTool(block) === weakestTool(source.block));
  return { item, count: short, how: 'mine', block: source.block, blocks: kinds, tool: source.tool, cost, children };
}

// Mining with a tool to be made first.
function mineWay(search, item, short, blocks, source, depth, limit) {
  const tool = plan(search, source.tool, 1, depth + 1, limit - source.cost);
  const cost = source.cost + tool.cost;
  if (cost >= limit) {
    return null;
  }
  // The tool stays: whatever needs it next has it too.
  leave(search, source.tool, (search.left.get(source.tool) ?? 0) + 1);
  return mineNode(item, short, blocks, source, cost, [tool]);
}

function huntNode(item, short, mobs, world) {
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
  return best && { item, count: short, how: 'hunt', mob: best.mob, mobs, kills: best.kills, cost: best.cost, children: [] };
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

// What of the uses above gives an item, or null for none: { weathering, crop, chance (per catch on a rod), block, powder
// (the concrete's), liquid, mob, laid }.
function usesFor(item) {
  const powder = CONCRETE.test(item) ? item + '_powder' : null;
  const uses = {
    weathering: weatheringOf(item),
    crop: CROP_OF[item] ?? null,
    chance: fishingLoot().get(item) ?? 0,
    block: blockUseOf(item),
    powder: powder !== null && registry().item(powder) !== null ? powder : null,
    liquid: LIQUID_USES.find((entry) => entry.item === item) ?? null,
    mob: MOB_USES.find((entry) => entry.item === item) ?? null,
    laid: LAID[item] ?? null,
  };
  return Object.values(uses).some(Boolean) ? uses : null;
}

const NO_USES = { weathering: null, crop: null, chance: 0, block: null, powder: null, liquid: null, mob: null, laid: null };
const isPickaxe = (kind) => /_pickaxe$/.test(kind);
const isAxe = (kind) => /_axe$/.test(kind);

// The ways to an item by its uses and by a trade, for waysTo (whose done and needing take them).
function useWays(search, item, short, uses, depth, done, needing) {
  const { world } = search;
  const { weathering, crop, chance, block: blockUse, powder, liquid, mob: mobUse, laid } = uses;
  const key = (how) => how + ':' + item;
  const allowed = (how) => !world.without.has(key(how));
  if (weathering && allowed('weather')) {
    const least = 400 * weathering.stage;
    needing(least, (within) => {
      const from = plan(search, weathering.from, short, depth + 1, within - least);
      const node = { item, count: short, how: 'weather', from: weathering.from, stage: weathering.stage, cost: from.cost + least, children: [from] };
      return withTool(search, node, depth, within, isPickaxe, 'wooden_pickaxe');
    });
  }
  if (crop && allowed('harvest') && (world.cropsReady ? world.cropsReady(crop) : 0) > 0) {
    done({ item, count: short, how: 'harvest', block: crop, cost: 8 + short * 3 + penalty(world, key('harvest')), children: [] });
  }
  if (chance > 0 && allowed('fish')) {
    const cost = (world.seen('water') ? 20 : 60) + Math.ceil(short / chance) * 20 + penalty(world, key('fish'));
    needing(cost, (within) => withTool(search, { item, count: short, how: 'fish', tool: 'fishing_rod', cost }, depth, within));
  }
  if (blockUse && allowed('use')) {
    const { use, blocks } = blockUse;
    const becomes = blockUse.becomes ?? null;
    const accepts = use === '#axes' ? isAxe : null;
    const tool = use === '#axes' ? 'wooden_axe' : use;
    const searching = blocks.reduce((best, block) => Math.min(best, isNatural(block) ? searchCost(block) : Infinity), Infinity);
    const base = blocks.some((block) => world.seen(block)) ? 12 : Math.max(searching, blockUse.ready ? 150 : 0);
    if (Number.isFinite(base)) {
      const cost = base + (blockUse.extra ?? 0) + Math.ceil(short / (blockUse.yields ?? 1)) * 6 + penalty(world, key('use'));
      needing(cost, (within) => withTool(search, { item, count: short, how: 'use', use, blocks, becomes, ready: blockUse.ready ?? null, cost },
        depth, within, accepts, tool));
    } else if (!blockUse.ready) {
      // A block the land does not have (bamboo planks' block): made, put down, then used.
      const least = 10 + short * 8 + penalty(world, key('use'));
      needing(least, (within) => {
        const block = plan(search, blocks[0], short, depth + 1, within - least);
        const node = { item, count: short, how: 'use', use, blocks, becomes, place: blocks[0], cost: block.cost + least, children: [block] };
        return withTool(search, node, depth, within, accepts, tool);
      });
    }
  }
  if (powder && allowed('set')) {
    const least = 20 + short * 5;
    needing(least, (within) => {
      const from = plan(search, powder, short, depth + 1, within - least);
      return withTool(search, { item, count: short, how: 'set', from: powder, cost: from.cost + least, children: [from] }, depth, within,
        isPickaxe, 'wooden_pickaxe');
    });
  }
  if (liquid && allowed('fill')) {
    const cost = (world.seen(liquid.liquid) ? 8 : liquid.liquid === 'lava' ? 120 : 40) + short * 4 + penalty(world, key('fill'));
    needing(cost, (within) => withTool(search, { item, count: short, how: 'fill', use: liquid.use, liquid: liquid.liquid, cost }, depth, within,
      null, liquid.use, true));
  }
  if (mobUse && allowed('use')) {
    const seen = mobUse.mobs.some((mob) => world.mobsSeen.has(mob));
    const cost = (seen ? 15 : 70) + short * 8 + penalty(world, key('use'));
    needing(cost, (within) => withTool(search, { item, count: short, how: 'use', use: mobUse.use, mobs: mobUse.mobs, cost }, depth, within,
      null, mobUse.use, true));
  }
  if (laid && allowed('wait')) {
    const seen = laid.some((mob) => world.mobsSeen.has(mob));
    done({ item, count: short, how: 'wait', mobs: laid, cost: (seen ? 90 : 160) + short * 40 + penalty(world, key('wait')), children: [] });
  }
  const offer = allowed('trade') ? world.offers?.find((entry) => entry.result?.item === item && !entry.outOfStock) : undefined;
  if (offer) {
    const times = Math.ceil(short / Math.max(1, offer.result.count));
    const least = 25 + times * 3 + penalty(world, key('trade'));
    needing(least, (within) => {
      const children = [];
      let cost = least;
      for (const price of [offer.costA, offer.costB].filter(Boolean)) {
        const paid = plan(search, price.item, price.count * times, depth + 1, within - cost);
        if ((cost += paid.cost) >= within) {
          return null;
        }
        children.push(paid);
      }
      return { item, count: short, how: 'trade', merchant: offer.merchant, offer: offer.index, position: offer.position, times, cost, children };
    });
  }
}

// A use node with the tool it needs as a child (made first, kept after), or null when that makes it cost `limit` or
// more. `accepts` takes any carried kind as the tool (any axe); `consumed`: the tool is used up (a bucket becomes a
// water bucket).
function withTool(search, node, depth, limit, accepts = null, tool = node.tool ?? node.use, consumed = false) {
  const children = node.children ?? [];
  let cost = node.cost;
  if (cost >= limit) {
    return null;
  }
  const held = accepts === null ? null : heldKind(search.left, accepts);
  if (held !== null) {
    node.tool = held;
  } else if (tool) {
    const made = plan(search, tool, consumed ? node.count : 1, depth + 1, limit - cost);
    if ((cost += made.cost) >= limit) {
      return null;
    }
    if (!consumed) {
      leave(search, tool, (search.left.get(tool) ?? 0) + 1);
    }
    children.push(made);
    node.tool = tool;
  }
  return { ...node, cost, children };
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
function usableFrom(item, uses, has) {
  const { weathering, crop, chance, block, powder, liquid, mob, laid } = uses;
  // A village's fields grow them; a field of its own from a seed it has.
  if (crop && (VILLAGE_CROPS.has(crop) || Object.entries(CROP_OF).some(([seed, grown]) => grown === crop && seed !== item && has(seed)))) {
    return true;
  }
  if (chance > 0 && has('fishing_rod')) {
    return true;
  }
  if (block && block.blocks.some((name) => isNatural(name) || (!block.ready && has(name)))
    && (block.use === '#axes' ? has('wooden_axe') || has('stone_axe') : has(block.use))) {
    return true;
  }
  if (((weathering && has(weathering.from)) || (powder && has(powder))) && has('wooden_pickaxe')) {
    return true;
  }
  return Boolean((liquid && has(liquid.use)) || (mob && has(mob.use)) || laid);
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
      const { recipes, blocks, mobs, uses } = factsOf(item);
      const ok = mobs.length > 0
        || blocks.some((block) => weakestTool(block) === null || has(weakestTool(block)))
        || (uses !== null && usableFrom(item, uses, has))
        || recipes.some(({ recipe, crafted }) => (crafted
          ? recipe.needs.every((need) => need.items.some(has)) && (recipe.station !== 'crafting_table' || has('crafting_table'))
          : recipe.ingredients[0].some(has) && has(recipe.station ?? 'furnace') && fuel()));
      if (ok) {
        out.add(item);
        changed = true;
      }
    }
  }
  reachable = out;
  return out;
}
