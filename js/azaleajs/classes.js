// Classes and tiers: what every entity type, block and item is to a player, boiled down to one packed 16-bit record:
//
//   bits 0-3  class   entity: friendly, neutral, hostile, boss, player, drop, projectile, vehicle, other
//                     block:  air, filler, resource, hazard, liquid, container, workstation, crop, bed, portal, door,
//                             climbable, redstone, spawner, light, plant
//                     item:   tool, weapon, armour, food, block, material, fuel, potion, ammo, utility, treasure
//   bits 4-7  tier    0-15: danger for hostile and neutral mobs, worth for friendly ones; worth for a resource block,
//                     harm for a hazard, light for a light; material for gear (wood 1 ... netherite 6), nutrition for
//                     food, rarity for the rest
//   bits 8-15 flags   entity: ranged, explodes, flies, swims, undead, lookProvoked, breeds, trades
//                     block:  solid, falls, replaceable, burns, silk, glows, and the tool tier needed in bits 14-15
//                             (0 any, 1 stone, 2 iron, 3 diamond)
//                     item:   stackable, enchantable, consumable, placeable, fuel
//
// Senses, memory, reactions and goals read these, never a type's name: a reaction for "hostile, ranged, tier >= 4"
// covers skeleton, stray, bogged and pillager with one rule, and a new version's mob lands in a class from its tags.
//
// The records come from rules, which are data: every module under js/classes/ (bundled: vanilla.js) and under each
// --scripts folder's classes/ exports `rules`, an ordered list. A rule with the id of an earlier one replaces it where
// it stood; a new one goes after them, or before the rule named by its `before`. Each entry (entity type, block,
// item) is matched against the list in order: its class and tier come from the first rule that matches and gives one,
// its flags from every rule that matches. A rule matches by any of:
//
//   names: ['zombie', ...]     category: 'hostile' (an entity's category)     tag: 'logs' or ['logs', ...] (its own
//   registry's tags)           pattern: /_ore$/                               match: (entry) => boolean
//   tiers: { zombie: 4, ... }  (matches the names listed and gives each its tier)
//
// and gives `class`, `tier` (a number or (entry) => number) and `flags` (names). `kind` is 'entity', 'block' or 'item'.
// An entry no rule gives a class is `unclassified` (a test keeps that list empty for the bundled rules).
//
// The table is built once per process: the first runtime to need it builds it from the rules and hands it to the
// engine (azaleajs_engine::classes), which spreads the block records over every block state for the world scan; the
// other runtimes read it back from there.
//   import { classes } from 'azaleajs:classes';
//   const table = await classes();
//   table.entity('creeper')   // { class: 'hostile', tier: 8, flags: ['explodes'] }

import { native } from 'azaleajs:runtime';
import { registry } from 'azaleajs:registry';

export const KINDS = {
  entity: {
    classes: ['other', 'friendly', 'neutral', 'hostile', 'boss', 'player', 'drop', 'projectile', 'vehicle'],
    flags: ['ranged', 'explodes', 'flies', 'swims', 'undead', 'lookProvoked', 'breeds', 'trades'],
    tagRegistry: 'entity_type',
  },
  block: {
    classes: ['air', 'filler', 'resource', 'hazard', 'liquid', 'container', 'workstation', 'crop', 'bed', 'portal', 'door',
      'climbable', 'redstone', 'spawner', 'light', 'plant'],
    flags: ['solid', 'falls', 'replaceable', 'burns', 'silk', 'glows'],
    tagRegistry: 'block',
  },
  item: {
    classes: ['other', 'tool', 'weapon', 'armour', 'food', 'block', 'material', 'fuel', 'potion', 'ammo', 'utility', 'treasure'],
    flags: ['stackable', 'enchantable', 'consumable', 'placeable', 'fuel'],
    tagRegistry: 'item',
  },
};

// Class numbers by name, per kind: CLASS.entity.hostile === 3.
export const CLASS = {};
// Flag bits (already shifted into the record) by name, per kind: FLAG.entity.explodes === 1 << 9.
export const FLAG = {};
for (const kind of Object.keys(KINDS)) {
  CLASS[kind] = Object.fromEntries(KINDS[kind].classes.map((name, index) => [name, index]));
  FLAG[kind] = Object.fromEntries(KINDS[kind].flags.map((name, index) => [name, 1 << (8 + index)]));
}
// A block's tool tier needed: bits 14-15.
export const TOOL_TIER_SHIFT = 14;

export function pack(classIndex, tier, flagBits) {
  return (classIndex & 0xf) | ((Math.max(0, Math.min(15, tier | 0)) & 0xf) << 4) | (flagBits & 0xff00);
}

export function classOf(record) {
  return record & 0xf;
}

export function tierOf(record) {
  return (record >> 4) & 0xf;
}

export function toolTierOf(record) {
  return (record >> TOOL_TIER_SHIFT) & 0x3;
}

// The record as { class, tier, flags } names, for reading and tests.
export function describe(kind, record) {
  const flags = [];
  for (const name of KINDS[kind].flags) {
    if (record & FLAG[kind][name]) {
      flags.push(name);
    }
  }
  const out = { class: KINDS[kind].classes[classOf(record)], tier: tierOf(record), flags };
  if (kind === 'block') {
    out.toolTier = toolTierOf(record);
  }
  return out;
}

// --- the rules ---------------------------------------------------------------------------------------------------

const MODULE_FILE = /\.(mjs|js|ts|mts)$/;

function scriptFiles(folder) {
  const out = [];
  let entries;
  try {
    entries = JSON.parse(native.listDir(folder));
  } catch {
    return out;
  }
  entries.sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
  for (const entry of entries) {
    if (entry.name.startsWith('.') || entry.name === 'node_modules') {
      continue;
    }
    const path = folder + '/' + entry.name;
    if (entry.dir) {
      out.push(...scriptFiles(path));
    } else if (MODULE_FILE.test(entry.name) && !entry.name.endsWith('.d.ts')) {
      out.push(path);
    }
  }
  return out;
}

// Puts `incoming` rules into `list`: an id already there is replaced in place, a new one goes before its `before` (an
// id) or at the end.
export function mergeRules(list, incoming) {
  for (const rule of incoming) {
    if (!rule || typeof rule.id !== 'string' || !KINDS[rule.kind]) {
      throw new Error('a class rule needs an id and a kind (entity, block or item): ' + JSON.stringify(rule));
    }
    const at = list.findIndex((existing) => existing.id === rule.id);
    if (at >= 0) {
      list[at] = rule;
      continue;
    }
    const before = rule.before ? list.findIndex((existing) => existing.id === rule.before) : -1;
    if (before >= 0) {
      list.splice(before, 0, rule);
    } else {
      list.push(rule);
    }
  }
  return list;
}

// The rules in force: the bundled js/classes/ modules, then each --scripts folder's classes/.
export async function loadRules() {
  const list = [];
  for (const path of JSON.parse(native.bundled('classes'))) {
    const exports = await import('azaleajs:' + path);
    mergeRules(list, exports.rules ?? []);
  }
  for (const dir of JSON.parse(native.scriptDirs())) {
    for (const file of scriptFiles(dir.replace(/\/+$/, '') + '/classes')) {
      const exports = await import(file);
      mergeRules(list, exports.rules ?? []);
    }
  }
  return list;
}

// --- building the table ------------------------------------------------------------------------------------------

function tagSets(kind) {
  const cache = new Map();
  const registryName = KINDS[kind].tagRegistry;
  return (name) => {
    let set = cache.get(name);
    if (set === undefined) {
      let members = null;
      try {
        members = registry().tag(name, registryName);
      } catch {
        // No game data (no server jar): tag rules match nothing.
      }
      set = new Set(members ?? []);
      cache.set(name, set);
    }
    return set;
  };
}

function compile(rule, tags) {
  const tests = [];
  if (rule.names) {
    const names = new Set(rule.names);
    tests.push((entry) => names.has(entry.name));
  }
  if (rule.tiers) {
    tests.push((entry) => Object.hasOwn(rule.tiers, entry.name));
  }
  if (rule.category) {
    const categories = new Set([].concat(rule.category));
    tests.push((entry) => categories.has(entry.category));
  }
  if (rule.tag) {
    const names = [].concat(rule.tag);
    tests.push((entry) => names.some((name) => tags(name).has(entry.name)));
  }
  if (rule.pattern) {
    const pattern = rule.pattern instanceof RegExp ? rule.pattern : new RegExp(rule.pattern);
    tests.push((entry) => pattern.test(entry.name));
  }
  if (typeof rule.match === 'function') {
    tests.push(rule.match);
  }
  // A rule with several conditions needs them all; one with none matches nothing.
  const matches = (entry) => tests.length > 0 && tests.every((test) => test(entry));
  let flags = 0;
  for (const name of rule.flags ?? []) {
    const bit = FLAG[rule.kind][name];
    if (bit === undefined) {
      throw new Error('class rule ' + rule.id + ': no ' + rule.kind + ' flag ' + name);
    }
    flags |= bit;
  }
  let classIndex = null;
  if (rule.class !== undefined) {
    classIndex = CLASS[rule.kind][rule.class];
    if (classIndex === undefined) {
      throw new Error('class rule ' + rule.id + ': no ' + rule.kind + ' class ' + rule.class);
    }
  }
  const tier = (entry) => {
    if (rule.tiers && Object.hasOwn(rule.tiers, entry.name)) {
      return rule.tiers[entry.name];
    }
    if (typeof rule.tier === 'function') {
      return rule.tier(entry);
    }
    return rule.tier ?? null;
  };
  const toolTier = typeof rule.toolTier === 'number' ? rule.toolTier : null;
  return { id: rule.id, matches, classIndex, tier, flags, toolTier, hasTier: rule.tier !== undefined || rule.tiers !== undefined };
}

// What a rule sees of each entry: { kind, name, id, category (entities), block (the registry's block), item, food,
// tags: (name) => whether the entry is in that tag of its own registry }.
function entries(kind) {
  const data = registry();
  const tags = tagSets(kind);
  if (kind === 'entity') {
    return data.entities.map((entity) => ({ kind, name: entity.name, id: entity.id, category: entity.category, tags: (name) => tags(name).has(entity.name) }));
  }
  if (kind === 'block') {
    return data.blocks.map((block) => ({ kind, name: block.name, id: block.id, block, tags: (name) => tags(name).has(block.name) }));
  }
  return data.items.map((item) => ({ kind, name: item.name, id: item.id, item, food: data.food(item.name), block: data.block(item.name),
    tags: (name) => tags(name).has(item.name) }));
}

// The records of one kind from the rules: { records: Uint16Array by registry id, unclassified: [names], ruleOf: Map
// name -> the id of the rule that gave the class }.
export function buildKind(kind, rules) {
  const tags = tagSets(kind);
  const compiled = rules.filter((rule) => rule.kind === kind).map((rule) => compile(rule, tags));
  const list = entries(kind);
  const size = list.reduce((max, entry) => Math.max(max, entry.id + 1), 0);
  const records = new Uint16Array(size);
  const unclassified = [];
  const ruleOf = new Map();
  for (const entry of list) {
    let classIndex = null;
    let tier = null;
    let flags = 0;
    let toolTier = 0;
    for (const rule of compiled) {
      if (!rule.matches(entry)) {
        continue;
      }
      flags |= rule.flags;
      if (rule.toolTier !== null) {
        toolTier = Math.max(toolTier, rule.toolTier);
      }
      if (classIndex === null && rule.classIndex !== null) {
        classIndex = rule.classIndex;
        ruleOf.set(entry.name, rule.id);
      }
      if (tier === null && rule.hasTier) {
        tier = rule.tier(entry);
      }
    }
    if (classIndex === null) {
      unclassified.push(entry.name);
      classIndex = 0;
    }
    records[entry.id] = pack(classIndex, tier ?? 0, flags | (toolTier << TOOL_TIER_SHIFT));
  }
  return { records, unclassified, ruleOf };
}

// --- the table a runtime reads ----------------------------------------------------------------------------------

class ClassTable {
  constructor(records, generation, unclassified = null) {
    this.records = records;
    this.generation = generation;
    this.unclassified = unclassified;
    const data = registry();
    this.ids = {
      entity: new Map(data.entities.map((entry) => [entry.name, entry.id])),
      block: new Map(data.blocks.map((entry) => [entry.name, entry.id])),
      item: new Map(data.items.map((entry) => [entry.name, entry.id])),
    };
  }

  // The packed record of a name ('creeper', 'minecraft:iron_ore'), 0 when there is no such entry.
  record(kind, name) {
    const ids = this.ids[kind];
    const id = ids.get(name) ?? ids.get(String(name).replace(/^minecraft:/, ''));
    return id === undefined ? 0 : this.records[kind][id];
  }

  entityRecord(name) {
    return this.record('entity', name);
  }

  blockRecord(name) {
    return this.record('block', name);
  }

  itemRecord(name) {
    return this.record('item', name);
  }

  entity(name) {
    return describe('entity', this.entityRecord(name));
  }

  block(name) {
    return describe('block', this.blockRecord(name));
  }

  item(name) {
    return describe('item', this.itemRecord(name));
  }

  // Every name of a kind in a class (and tier range [low, high] when given): what a class goal picks a member from.
  members(kind, className, tier = null) {
    const classIndex = CLASS[kind][className];
    const [low, high] = tier === null ? [0, 15] : Array.isArray(tier) ? tier : [tier, tier];
    const out = [];
    for (const [name, id] of this.ids[kind]) {
      const record = this.records[kind][id];
      if (classOf(record) === classIndex && tierOf(record) >= low && tierOf(record) <= high) {
        out.push(name);
      }
    }
    return out.sort();
  }
}

let table = null;
let building = null;

// The table, built (or read from the engine, where another runtime put it) the first time it is asked for.
export async function classes() {
  if (table !== null) {
    return table;
  }
  if (building === null) {
    building = (async () => {
      const shared = JSON.parse(native.classTableGet());
      if (shared !== null) {
        table = new ClassTable({ entity: Uint16Array.from(shared.entities), block: Uint16Array.from(shared.blocks),
          item: Uint16Array.from(shared.items) }, shared.generation);
        return table;
      }
      return rebuild();
    })();
  }
  return building;
}

// Builds the table from the rules now (a changed rule file, a test) and hands it to the engine.
export async function rebuild(rules = null) {
  const list = rules ?? (await loadRules());
  const built = {};
  const unclassified = {};
  for (const kind of Object.keys(KINDS)) {
    const result = buildKind(kind, list);
    built[kind] = result.records;
    unclassified[kind] = result.unclassified;
  }
  const generation = native.classTableSet(JSON.stringify({ entities: [...built.entity], blocks: [...built.block], items: [...built.item] }));
  table = new ClassTable(built, generation, unclassified);
  building = Promise.resolve(table);
  return table;
}

// The table when it is ready, else null (and its build started): for code that cannot wait (a perception).
export function classesNow() {
  if (table === null && building === null) {
    classes().catch(() => {});
  }
  return table;
}

// Forgets the table this runtime holds (a reload of the rule files).
export function forgetClasses() {
  table = null;
  building = null;
}
