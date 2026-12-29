// azalea's registries for the one version this client speaks: blocks, items, foods and entities by name; which tools
// mine a block; and the server jar's game data: recipes, drops (loot tables), tags, advancements, biome and structure ids.
//   import { registry } from 'azaleajs:registry';
//   registry().block('stone').hardness; registry().item('bread').stackSize; registry().food('bread').foodPoints
//   registry().recipesFor('crafting_table'); registry().dropsOf('iron_ore', 'stone_pickaxe'); registry().tag('logs')
//
// The game data is read from the server jar the first time a script asks for it (fetched and cached in
// ~/.cache/azaleajs when it is not there yet; offline after that); the registries and `mining` need no jar. Answers are
// kept per runtime, so asking again costs nothing.

import { native } from 'azaleajs:runtime';

let cached = null;

function withoutNamespace(name) {
  const text = String(name);
  return text.includes(':') || text.startsWith('#') ? text.replace(/^#/, '').replace(/^minecraft:/, '') : text;
}

// One answer per question, kept for the runtime's life (the data never changes within a process). The first argument
// is a name: 'minecraft:stone' and 'stone' are one question.
function memo(compute) {
  const answers = new Map();
  return (name, ...rest) => {
    const key = typeof name === 'string' ? withoutNamespace(name) : name;
    const id = rest.length === 0 ? key : JSON.stringify([key, ...rest]);
    if (!answers.has(id)) {
      answers.set(id, compute(key, ...rest));
    }
    return answers.get(id);
  };
}

function gameData(what, args = {}) {
  return JSON.parse(native.gameData(what, JSON.stringify(args)));
}

function build() {
  const raw = JSON.parse(native.registry());
  const index = (list) => new Map(list.map((entry) => [entry.name, entry]));
  const blocks = index(raw.blocks);
  const items = index(raw.items);
  const foods = index(raw.foods);
  const entities = index(raw.entities);
  const blockById = new Map(raw.blocks.map((block) => [block.id, block]));
  const tag = memo((name, registryName) => gameData('tag', { name: withoutNamespace(name), registry: registryName }));
  const advancements = memo((all) => gameData('advancements', { all }));
  return {
    // The Minecraft version and protocol number.
    version: raw.version,
    protocol: raw.protocol,
    blocks: raw.blocks,
    items: raw.items,
    foods: raw.foods,
    entities: raw.entities,
    block: (name) => blocks.get(withoutNamespace(name)) ?? null,
    blockById: (id) => blockById.get(id) ?? null,
    item: (name) => items.get(withoutNamespace(name)) ?? null,
    food: (name) => foods.get(withoutNamespace(name)) ?? null,
    entity: (name) => entities.get(withoutNamespace(name)) ?? null,

    // Which tools mine a block, from vanilla's tool components: { block, hardness, requiresTool, handTicks,
    // tools: [{ item, speed, correct, ticks }] } (correct tools first, then fastest), or null for no such block.
    mining: memo((block) => JSON.parse(native.mining(withoutNamespace(block)))),

    // --- the server jar's game data -------------------------------------------------------------------------------

    // The recipes that make an item: { id, type, station, result: { item, count }, ingredients, needs, ... }.
    // `station` is 'inventory' (the 2x2 grid), 'crafting_table', 'furnace', 'blast_furnace', 'smoker', 'campfire',
    // 'stonecutter' or 'smithing_table'; `needs` totals the ingredients ([{ items: [alternatives], count }]).
    recipesFor: memo((item) => gameData('recipesFor', { item: withoutNamespace(item) })),
    // Every recipe with a fixed result, as { id, type, result }.
    recipes: () => gameData('recipes'),
    recipe: memo((id) => gameData('recipe', { id: withoutNamespace(id) })),
    // What breaking the block with `tool` (an item name; null is the hand) drops: [{ item, min, max, chance }]. Nothing
    // when the block needs a correct tool and this is not one. Read for an unenchanted tool (silkTouch: true for Silk
    // Touch), no Fortune, a fully grown crop.
    dropsOf: memo((block, tool = null, options = {}) => gameData('dropsOf', { block: withoutNamespace(block), tool: tool === null ? null : withoutNamespace(tool), silkTouch: Boolean(options.silkTouch) })),
    // What killing the mob drops (killed by a player unless `killedByPlayer: false`), no Looting.
    entityDrops: memo((entity, options = {}) => gameData('entityDrops', { entity: withoutNamespace(entity), killedByPlayer: options.killedByPlayer ?? true })),
    // Any loot table by its path ('chests/simple_dungeon', 'gameplay/fishing'), read the same way.
    lootOf: memo((table) => gameData('lootOf', { table: withoutNamespace(table) })),
    // Where an item comes from: { recipes: [ids], blocks: [blocks that drop it with a correct tool], entities: [mobs] }.
    sourcesOf: memo((item) => gameData('sourcesOf', { item: withoutNamespace(item) })),
    // A tag's members ('planks', '#minecraft:logs'), nested tags expanded, or null. `registryName` is 'item' (default),
    // 'block', 'entity_type', 'fluid', 'worldgen/biome'...
    tag: (name, registryName = 'item') => tag(name, registryName),
    // Whether `name` is in the tag.
    inTag: (name, tagName, registryName = 'item') => (tag(tagName, registryName) ?? []).includes(withoutNamespace(name)),
    tags: memo((registryName = 'item') => gameData('tags', { registry: registryName })),
    // The advancements a player sees (with a title), as { id, parent, title, description, icon, frame, hidden,
    // criteria: { name: trigger }, requirements }; `all: true` adds the hidden recipe unlocks.
    advancements: (options = {}) => advancements(Boolean(options.all)),
    advancement: memo((id) => gameData('advancement', { id: withoutNamespace(id) })),
    biomes: memo(() => gameData('biomes')),
    structures: memo(() => gameData('structures')),
    // An English text by its translation key ('block.minecraft.bed.no_sleep'), or null.
    translate: memo((key) => gameData('translate', { key })),
  };
}

export function registry() {
  if (cached === null) {
    cached = build();
  }
  return cached;
}

export default registry;
