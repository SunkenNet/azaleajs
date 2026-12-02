// Goals: what a bot wants, one facet of vanilla each. An archetype only says how likely each is (azaleajs:pursuit);
// a goal says how to get there, from whatever the bot has, with whatever is round it.
//
//   export class MineStone extends Goal {
//     static id = 'mine_stone';
//     static facet = 'mining';
//     static description = 'mines stone with a pickaxe';
//     static defaults = { count: 16 };                       // its parameters ({ goal: 'mine_stone', params: {...} })
//     static advancement = 'story/mine_stone';              // evidence it was reached (optional)
//     static covers(data) { return { advancement: ['story/mine_stone'] }; }   // what the catalogue counts it for
//     done(ctx) { return ctx.count('cobblestone') >= this.params.count; }
//     async run(ctx) { return this.obtain(ctx, 'cobblestone', this.params.count); }
//   }
//
// Goals live in js/goals/<facet>/*.js and each --scripts folder's goals/ (azaleajs:load's loadGoals: a later file with
// the same id wins), so one can be left out, changed or added by copying a file. A goal's `run` is written to resume:
// it is stopped whenever a reaction or a tactic needs the bot (ctx.stopping turns true), and run again later with its
// needs looked at afresh, since the reaction may have eaten the food it was carrying.
//
// The built-in way to get any item is `obtain(ctx, item, count)` (the need-tree of azaleajs:obtain): recipes, drops,
// smelting, mobs and known chests, cheapest first, one step at a time, planned again after each step.

import { planObtain, worldFor, nextStep, describePlan } from 'azaleajs:obtain';
import { craft, smelt, mineAndCollect, withdraw, store, collectDrops, digStairs, digUp, tunnel, exposed, chase, pickPrey, approach,
  equipBestTool, harvest, mature, fish, useOnBlock, useOnEntity, fillFrom, liquidSource, trade, placeAt } from 'azaleajs:skills';
import { counts } from 'azaleajs:skills/common';
import { registry } from 'azaleajs:registry';
import { classesNow, classOf, tierOf, CLASS, FLAG } from 'azaleajs:classes';
import { Vec3 } from 'azaleajs:vec3';
import { sleep } from 'azaleajs:player';
import { recognise } from 'azaleajs:landmarks';
import { gearTier } from 'azaleajs:tactics';

const FAILURE_MILLIS = 5 * 60 * 1000;
const STEP_RETRIES = 3;
const MAX_FAILED_STEPS = 8;
// The same step this many times running, each done but the plan no nearer, is no headway.
const MAX_REPEATS = 12;
// A mob that got away is let be this long.
const ESCAPED_MILLIS = 60 * 1000;
// How far it looks for blocks a mine step needs beyond the step's own 32 (loaded ground only), how many spots of
// each kind it remembers, how far from home it roams before it heads back, and the turns an explore leg tries.
const SEEK_DISTANCE = 96;
const HOME_RADIUS = 16;
const STATION_AWAY = 8;
// Logs' worth of wood it takes down a mine.
const PROVISION_LOGS = 8;
// A pickaxe with fewer uses left than this gets a spare made before the next dig.
const SPARE_AT_USES_LEFT = 20;
const BAD_STATIONS_KEPT = 16;
const SIGHTINGS_KEPT = 6;
const ROAM = 320;
const TURNS = [0, Math.PI / 4, -Math.PI / 4, Math.PI / 2, -Math.PI / 2, (3 * Math.PI) / 4, (-3 * Math.PI) / 4, Math.PI];
const FAILED_STEP_PAUSE_MILLIS = 1000;
// Where each ore is commonest (1.18+ generation): a staircase goes there to look for it.
const ORE_DEPTHS = { coal: 48, iron: 16, copper: 48, gold: -16, redstone: -40, lapis: 0, diamond: -54, emerald: 100 };
const UNDERGROUND = /(^|_)(stone|deepslate|granite|diorite|andesite|tuff|calcite|ore)$|^cobblestone$/;

export class Goal {
  static id = 'goal';
  static facet = 'none';
  static description = 'does nothing; extend it';
  static defaults = {};
  // An advancement id ('story/smelt_iron') or list that shows the goal was reached, when there is one.
  static advancement = null;
  // Story goals run in order of `stage` (0 is no stage): one is only reachable once every goal of a lower stage in the
  // same Pursuit is done.
  static stage = 0;

  // What the goal stands for in the catalogue (azaleajs:catalogue): { facet: [entries] }, e.g. { advancement:
  // ['story/mine_stone'], mob: ['zombie'] }. `data` is { registry, classes }.
  static covers(data) {
    return {};
  }

  // A class goal turns class parameters into one member (hunt({ class: 'hostile' }) -> a zombie): here, the params
  // as given.
  static choose(params, ctx) {
    return params;
  }

  constructor(params = {}) {
    this.params = { ...this.constructor.defaults, ...params };
    this.state = {};
  }

  get id() {
    return this.constructor.id;
  }

  // 'obtain:iron_pickaxe': the goal and its main parameter, for counters and logs.
  get label() {
    const main = this.params.item ?? this.params.tier ?? this.params.mob ?? this.params.kind ?? null;
    return this.id + (main !== null && main !== undefined ? ':' + (Array.isArray(main) ? main.join('-') : main) : '');
  }

  // What it needs first: [{ item, count }], checked again every time it runs.
  needs(ctx) {
    return [];
  }

  // Whether it is reached (then Pursuit picks another).
  done(ctx) {
    return false;
  }

  // How possible it is now, 0 to 1 (0: not now; a sleep goal by day).
  reachability(ctx) {
    return 1;
  }

  // How much what the bot perceives raises it: a multiplier from 1 up (a village in sight raises trading).
  opportunity(perception, ctx) {
    return 1;
  }

  // Works toward it until it is done, fails, or ctx.stopping. Resolves { ok, reason?, missing?, tools? }.
  async run(ctx) {
    for (const need of this.needs(ctx)) {
      const result = await obtain(ctx, need.item, need.count);
      if (!result.ok) {
        return result;
      }
    }
    return { ok: this.done(ctx) };
  }
}

// --- what goals do with a context --------------------------------------------------------------------------------

// How many of an item the bot carries.
export function carried(ctx, item) {
  return counts(ctx.player).get(String(item).replace(/^minecraft:/, '')) ?? 0;
}

// The best item of a class it carries ('tool', 'weapon', 'food') with its tier, or null; `kind` filters names
// ('pickaxe').
export function bestCarried(ctx, className, kind = null) {
  const table = classesNow();
  if (table === null) {
    return null;
  }
  let best = null;
  for (const [item] of counts(ctx.player)) {
    const record = table.itemRecord(item);
    if (classOf(record) !== CLASS.item[className] || (kind && !item.endsWith(kind))) {
      continue;
    }
    if (best === null || tierOf(record) > best.tier) {
      best = { item, tier: tierOf(record) };
    }
  }
  return best;
}

// The planner's view of the world from the bot's: what it carries, which blocks it can see (cached for this plan),
// the stations near it, the mobs in sight, its chests, its failures.
export function plannerWorld(ctx) {
  const player = ctx.player;
  const seenCache = new Map();
  const seen = (block) => {
    let answer = seenCache.get(block);
    if (answer === undefined) {
      answer = false;
      try {
        const found = player.client.world().findBlocks([block], { maxDistance: 32, count: 8 });
        answer = found.length > 0 && exposed(player, found).some(Boolean);
      } catch {
        answer = false;
      }
      seenCache.set(block, answer);
    }
    return answer;
  };
  const stations = {};
  const avoid = ctx.progress.badStations ?? new Set();
  // Away from home only a station at hand counts: one twenty blocks off is up a staircase or across a stream, and a
  // table is one log (it makes its own and carries it on).
  const reach = nearHome(ctx) ? 24 : STATION_AWAY;
  for (const station of ['crafting_table', 'furnace']) {
    try {
      const found = player.client.world().findBlocks([station], { maxDistance: reach, count: 8 });
      if (found.some((position) => !avoid.has(position.x + ',' + position.y + ',' + position.z))) {
        stations[station] = 'near';
      }
    } catch {
      // not in a world
    }
  }
  const mobsSeen = new Set();
  const perception = ctx.archetype.perception;
  for (const list of perception ? [perception.animals, perception.hostiles] : []) {
    for (const memory of list) {
      if (memory.entity) {
        mobsSeen.add(memory.entity.kind);
      }
    }
  }
  const chests = (ctx.progress.chests ?? []).map((chest) => ({ position: chest.position, items: new Map(Object.entries(chest.items ?? {})) }));
  const here = player.position();
  const surface = ctx.progress.home?.y ?? 64;
  const underground = Boolean(perception && perception.sky === false && here.y < surface - 8);
  const readyCache = new Map();
  const cropsReady = (block) => {
    let ready = readyCache.get(block);
    if (ready === undefined) {
      ready = grownCrops(player, block).length;
      readyCache.set(block, ready);
    }
    return ready;
  };
  return worldFor({ have: counts(player), seen, stations, mobsSeen, chests, failed: ctx.progress.failures, without: ctx.without ?? new Set(),
    underground, cropsReady, offers: knownOffers(ctx) });
}

// Gets `count` of `item` (counting what it carries): plans, does the first step, plans again, until it has them, a
// step fails STEP_RETRIES times running, or ctx.stopping. Resolves { ok, reason?, plan? }.
export async function obtain(ctx, item, count = 1, options = {}) {
  try {
    return await obtainSteps(ctx, String(item).replace(/^minecraft:/, ''), count, options);
  } finally {
    // A table it put down on the way goes back in its pack.
    await retrieveTable(ctx);
  }
}

async function obtainSteps(ctx, item, count, { maxSteps = 60 } = {}) {
  let repeatKey = null;
  let repeats = 0;
  let lastKey = null;
  let failures = 0;
  let failed = 0;
  for (let steps = 0; steps < maxSteps; steps++) {
    if (carried(ctx, item) >= count) {
      return { ok: true };
    }
    if (ctx.stopping) {
      return { ok: false, reason: 'stopped' };
    }
    const plan = planObtain(item, count, plannerWorld(ctx));
    const step = nextStep(plan);
    if (step === null) {
      return { ok: carried(ctx, item) >= count };
    }
    if (!Number.isFinite(step.cost)) {
      ctx.log('no way to ' + item + ': ' + describePlan(plan).join(' / '));
      return { ok: false, reason: 'no way', item: step.item, plan: describePlan(plan) };
    }
    const key = step.how + ':' + (step.recipe ?? step.block ?? step.mob ?? step.item);
    ctx.current = key;
    ctx.log('step ' + key + ' x' + step.count);
    const result = await doStep(ctx, step);
    if (ctx.stopping) {
      return { ok: false, reason: 'stopped' };
    }
    if (result.ok) {
      ctx.count('step.' + step.how);
      failures = key === lastKey ? failures : 0;
      lastKey = null;
      // The same step over and over with the plan no nearer (a tunnel that finds no ore, wood that is not the kind
      // the plan wants): that way is off the table for a while, and after a few of those the goal is put aside.
      repeats = key === repeatKey ? repeats + 1 : 1;
      repeatKey = key;
      if (repeats >= MAX_REPEATS) {
        ctx.progress.failures.set(key, Date.now() + FAILURE_MILLIS);
        ctx.count('step-no-headway.' + step.how);
        return { ok: false, reason: 'no headway at ' + key };
      }
      continue;
    }
    ctx.count('step-failed.' + step.how);
    ctx.log(key + ' failed: ' + (result.reason ?? '?'));
    failures = key === lastKey ? failures + 1 : 1;
    lastKey = key;
    if (failures >= STEP_RETRIES || result.reason === 'no recipe') {
      // That source is off the table for a while: the next plan takes another.
      ctx.progress.failures.set(key, Date.now() + FAILURE_MILLIS);
      failures = 0;
    }
    // A plan that keeps failing is given up (the goal is put aside for a while), not retried in a tight loop.
    if (++failed >= MAX_FAILED_STEPS) {
      return { ok: false, reason: 'stuck at ' + key + ': ' + (result.reason ?? '?') };
    }
    await sleep(FAILED_STEP_PAUSE_MILLIS);
  }
  return { ok: carried(ctx, item) >= count, reason: 'too many steps' };
}

// Does one step of a plan. Resolves { ok, reason? }.
export async function doStep(ctx, step) {
  const player = ctx.player;
  const stopping = () => ctx.stopping;
  switch (step.how) {
    case 'craft': {
      const before = carried(ctx, step.item);
      const atHome = nearHome(ctx);
      // Away from home a table at hand, else its own goes down beside it: a table twenty blocks off may be across a
      // stream or up a cliff. At home, the home table.
      const reach = atHome ? 24 : STATION_AWAY;
      let result = await craft(player, step.item, step.count, { recipe: step.recipe, avoid: badStations(ctx), maxDistance: reach });
      if (result.reason === 'no crafting table' && reach < 24 && carried(ctx, 'crafting_table') === 0) {
        // None at hand and none in its pack (the plan counted on one): one a little further off, then.
        result = await craft(player, step.item, step.count, { recipe: step.recipe, avoid: badStations(ctx), maxDistance: 24, place: false });
      }
      if (result.reason === 'no crafting table' && carried(ctx, 'crafting_table') > 0 && (await openGround(ctx))) {
        // Its own table and nowhere here to put it: a few steps onto open ground, and again.
        result = await craft(player, step.item, step.count, { recipe: step.recipe, avoid: badStations(ctx), maxDistance: STATION_AWAY });
      }
      const known = ctx.progress.stations.crafting_table;
      const usable = known && !badStations(ctx).has(known.x + ',' + known.y + ',' + known.z);
      if (result.reason === 'no crafting table' && usable && player.distanceTo(known) < 96) {
        // Nowhere to put one down here (a staircase, a ledge): back to the table it knows.
        await player.goto(known, 3, 60000);
        result = await craft(player, step.item, step.count, { recipe: step.recipe, avoid: badStations(ctx) });
      }
      if (!result.ok && /crafting table/.test(result.reason ?? '')) {
        const here = player.position();
        ctx.log('table: ' + result.reason + (result.table ? ' at ' + [result.table.x, result.table.y, result.table.z].join(',') : '')
          + ' from ' + [here.x, here.y, here.z].map(Math.floor).join(',') + ', carrying ' + carried(ctx, 'crafting_table'));
      }
      if (!result.ok && result.reason === 'could not open the crafting table' && result.table) {
        // A table it could not open (out of reach) is not used again: the next plan makes or places another.
        markBad(ctx, result.table);
      }
      if (result.placed && result.table) {
        if (atHome) {
          // The home table stays: the base.
          ctx.progress.stations.crafting_table = { x: result.table.x, y: result.table.y, z: result.table.z };
        } else {
          // Lent: picked up again when this obtain is done (a player carries its table).
          ctx.progress.lentTable = { x: result.table.x, y: result.table.y, z: result.table.z };
        }
      }
      if (atHome) {
        ctx.noteStations();
      }
      return result.ok || carried(ctx, step.item) > before ? { ok: true } : result;
    }
    case 'smelt': {
      const near = nearHome(ctx) ? 24 : STATION_AWAY;
      let result = await smelt(player, step.item, step.count, { avoid: badStations(ctx), maxDistance: near });
      const station = step.station ?? 'furnace';
      if (result.reason === 'no ' + station && carried(ctx, station) > 0 && (await openGround(ctx))) {
        // Nowhere here to put its furnace down: a few steps onto open ground, and again.
        result = await smelt(player, step.item, step.count, { avoid: badStations(ctx), maxDistance: near });
      }
      if (nearHome(ctx)) {
        ctx.noteStations();
      }
      if (!result.ok && result.station) {
        markBad(ctx, result.station);
      }
      return result.ok || result.made > 0 ? { ok: true } : result;
    }
    case 'mine':
      return mineStep(ctx, step, stopping);
    case 'hunt':
      return huntStep(ctx, step);
    case 'harvest':
      return harvestStep(ctx, step);
    case 'fish': {
      const result = await fish(player, { catches: Math.min(step.count, 4), timeoutMillis: 150000, stopping });
      if (result.ok || Object.keys(result.caught ?? {}).length > 0) {
        ctx.count('fished');
        return { ok: true };
      }
      if (result.reason === 'no open water near') {
        return explore(ctx, { purpose: 'water' });
      }
      return result;
    }
    case 'use':
      return step.mobs ? useOnMobStep(ctx, step) : useOnBlockStep(ctx, step);
    case 'fill': {
      const result = await fillFrom(player, step.liquid, step.tool ?? step.use, { maxDistance: 32 });
      if (result.ok) {
        return result;
      }
      if (result.reason === 'no ' + step.liquid + ' near') {
        const sought = await seek(ctx, [step.liquid], step.liquid);
        return sought.ok ? sought : explore(ctx, { purpose: step.liquid });
      }
      return result;
    }
    case 'set':
      return setStep(ctx, step);
    case 'weather':
      return weatherStep(ctx, step);
    case 'wait':
      return waitStep(ctx, step);
    case 'trade':
      return tradeStep(ctx, step);
    case 'withdraw': {
      const result = await withdraw(player, step.chest, { [step.item]: step.count });
      noteChest(ctx, step.chest, result.moved, -1);
      if ((result.moved?.[step.item] ?? 0) === 0) {
        // Not there after all (taken, or the record was wrong): the record forgets it.
        noteChest(ctx, step.chest, { [step.item]: Infinity }, -1);
      }
      return result;
    }
    default:
      return { ok: false, reason: step.reason ?? 'no way' };
  }
}

// --- the steps of the use sources (azaleajs:obtain's usesOf) -------------------------------------------------------

// Grown crops of a block within 32 blocks: [positions].
export function grownCrops(player, block, maxDistance = 32) {
  try {
    return player.client.world().findBlocks([block], { maxDistance, count: 32 }).filter((position) => mature(player.blockAt(position)));
  } catch {
    return [];
  }
}

// The trades it has seen (ctx.progress.trades, by merchant), as offers the planner can use.
function knownOffers(ctx) {
  const out = [];
  for (const merchant of ctx.progress.trades ?? []) {
    merchant.offers.forEach((offer, index) => {
      if (offer.result && !offer.outOfStock) {
        out.push({ ...offer, merchant: merchant.id, index, position: merchant.position });
      }
    });
  }
  return out;
}

// Remembers a merchant's offers (the last few merchants).
export function noteOffers(ctx, merchant, offers) {
  const trades = ctx.progress.trades ?? (ctx.progress.trades = []);
  const known = trades.findIndex((entry) => entry.id === merchant.id);
  if (known >= 0) {
    trades.splice(known, 1);
  }
  trades.push({ id: merchant.id, kind: merchant.kind, position: { x: merchant.position.x, y: merchant.position.y, z: merchant.position.z },
    offers: offers.map((offer) => ({ costA: offer.costA, costB: offer.costB, result: offer.result, outOfStock: offer.outOfStock })), at: Date.now() });
  if (trades.length > 6) {
    trades.shift();
  }
}

async function harvestStep(ctx, step) {
  const player = ctx.player;
  const target = carried(ctx, step.item) + step.count;
  let harvested = 0;
  for (const position of grownCrops(player, step.block).slice(0, 12)) {
    if (ctx.stopping || carried(ctx, step.item) >= target) {
      break;
    }
    const result = await harvest(player, position, { replant: true });
    if (result.ok) {
      harvested++;
    }
  }
  if (harvested > 0) {
    ctx.count('harvested');
    return { ok: true };
  }
  return { ok: false, reason: 'nothing grown to harvest' };
}

// The tool a use step holds: the kind it names, or what it carries of the kind (any axe).
function toolFor(ctx, step) {
  if (step.use === '#axes') {
    return bestCarried(ctx, 'tool', '_axe')?.item ?? step.tool;
  }
  return step.tool ?? step.use;
}

function readyBlock(block, ready) {
  if (!ready) {
    return true;
  }
  return Object.entries(ready).every(([key, value]) => String(block?.properties?.[key]) === value);
}

async function useOnBlockStep(ctx, step) {
  const player = ctx.player;
  const tool = toolFor(ctx, step);
  if (step.place && carried(ctx, step.place) > 0) {
    // A block it made: down beside it, then used.
    const { putDown } = await import('azaleajs:skills/place');
    await putDown(player, step.place);
  }
  let spots = [];
  try {
    const found = player.client.world().findBlocks(step.blocks, { maxDistance: 32, count: 16 });
    const open = exposed(player, found);
    spots = found.filter((position, index) => open[index] && readyBlock(player.blockAt(position), step.ready));
  } catch {
    spots = [];
  }
  const before = carried(ctx, step.item);
  for (const position of spots.slice(0, 4)) {
    if (ctx.stopping) {
      return { ok: false, reason: 'stopped' };
    }
    const used = await useOnBlock(player, position, tool, { expect: step.becomes ? (block) => block.kind === step.becomes : null });
    if (!used.ok) {
      continue;
    }
    if (step.becomes) {
      const block = player.blockAt(position);
      if (block && block.kind === step.becomes) {
        await equipBestTool(player, block);
        if (await player.dig(block)) {
          await collectDrops(player, new Vec3(position.x + 0.5, position.y + 0.5, position.z + 0.5), { radius: 4, timeoutMillis: 4000 });
        }
      }
    } else {
      await collectDrops(player, new Vec3(position.x + 0.5, position.y + 0.5, position.z + 0.5), { radius: 4, timeoutMillis: 4000 });
    }
    if (carried(ctx, step.item) > before) {
      ctx.count('used.' + step.item);
      return { ok: true };
    }
  }
  if (spots.length > 0) {
    return { ok: false, reason: 'the ' + step.blocks[0] + ' gave nothing' };
  }
  const sought = await seek(ctx, step.blocks, step.blocks[0]);
  return sought.ok || sought.reason === 'stopped' ? sought : explore(ctx, { purpose: step.blocks[0] });
}

async function useOnMobStep(ctx, step) {
  const player = ctx.player;
  const kinds = new Set(step.mobs);
  const tool = toolFor(ctx, step);
  const before = carried(ctx, step.item);
  for (let tries = 0; tries < 3 && !ctx.stopping; tries++) {
    const mob = preyFor(ctx, (entity) => kinds.has(entity.kind) && !entity.baby, 40);
    if (mob === null) {
      return explore(ctx, { purpose: 'mobs' });
    }
    const result = await useOnEntity(player, mob, tool, { expect: () => carried(ctx, step.item) > before });
    if (result.ok) {
      ctx.count('used.' + step.item);
      return { ok: true };
    }
    escaped(ctx).set(mob.id, Date.now() + ESCAPED_MILLIS);
  }
  return { ok: false, reason: 'could not use the ' + tool };
}

// Concrete powder set in water: put into a water source, it turns to concrete, which a pickaxe takes.
async function setStep(ctx, step) {
  const player = ctx.player;
  const water = liquidSource(player, 'water', 32);
  if (water === null) {
    const sought = await seek(ctx, ['water'], 'water');
    return sought.ok ? sought : explore(ctx, { purpose: 'water' });
  }
  if (!(await approach(player, water, 20000))) {
    return { ok: false, reason: 'out of reach of the water' };
  }
  const placed = await placeAt(player, water, { kind: step.from, replaceLiquid: true });
  if (!placed.ok) {
    return placed;
  }
  await player.client.waitTicks(4);
  const block = player.blockAt(water);
  if (!block || !block.kind.endsWith('_concrete')) {
    return { ok: false, reason: 'it did not set' };
  }
  await equipBestTool(player, block);
  if (!(await player.dig(block))) {
    return { ok: false, reason: 'could not dig it out' };
  }
  await collectDrops(player, new Vec3(water.x + 0.5, water.y + 0.5, water.z + 0.5), { radius: 4, timeoutMillis: 4000 });
  return { ok: true };
}

// Copper weathering: a block put down near home (ctx.progress.weathering, a few), dug up once it reached the stage
// wanted. A stage takes about an hour of loaded ground: the step fails ('weathering') until then, and the plan is
// tried again later.
async function weatherStep(ctx, step) {
  const player = ctx.player;
  const list = ctx.progress.weathering ?? (ctx.progress.weathering = []);
  for (const entry of list) {
    if (player.distanceTo(entry.position) > 64) {
      continue;
    }
    const block = player.blockAt(entry.position);
    if (block && block.kind === step.item) {
      if (!(await approach(player, entry.position, 30000))) {
        continue;
      }
      await equipBestTool(player, block);
      if (await player.dig(block)) {
        await collectDrops(player, new Vec3(entry.position.x + 0.5, entry.position.y + 0.5, entry.position.z + 0.5), { radius: 4, timeoutMillis: 4000 });
        list.splice(list.indexOf(entry), 1);
        ctx.count('weathered');
        return { ok: true };
      }
    }
  }
  if (!list.some((entry) => entry.from === step.from) && carried(ctx, step.from) > 0) {
    if (ctx.progress.home && player.distanceTo(ctx.progress.home) > 16) {
      await player.goto(ctx.progress.home, 4, 90000);
    }
    const { putDown } = await import('azaleajs:skills/place');
    const at = await putDown(player, step.from);
    if (at !== null) {
      list.push({ from: step.from, position: { x: at.x, y: at.y, z: at.z }, at: Date.now() });
      if (list.length > 4) {
        list.shift();
      }
      ctx.count('weathering');
    }
  }
  return { ok: false, reason: 'weathering' };
}

// Waits by the mobs that lay the item (a chicken an egg) and picks it up.
async function waitStep(ctx, step) {
  const player = ctx.player;
  const kinds = new Set(step.mobs);
  const mob = player.nearestEntity((entity) => kinds.has(entity.kind), 40);
  if (mob === null) {
    return explore(ctx, { purpose: 'mobs' });
  }
  await player.goto(mob.position, 3, 20000);
  const before = carried(ctx, step.item);
  const until = Date.now() + 90000;
  while (Date.now() < until && !ctx.stopping && carried(ctx, step.item) === before) {
    const laid = player.nearestEntity((entity) => entity.kind === 'item' && entity.item?.kind === step.item, 12);
    if (laid) {
      await player.goto(laid.position, 1, 8000);
    }
    await sleep(2000);
  }
  return carried(ctx, step.item) > before ? { ok: true } : { ok: false, reason: 'none laid' };
}

async function tradeStep(ctx, step) {
  const player = ctx.player;
  let merchant = player.client.entity(step.merchant);
  if (merchant === null && step.position) {
    await player.goto(new Vec3(step.position.x, step.position.y, step.position.z), 4, 60000);
    merchant = player.client.entity(step.merchant);
  }
  if (merchant === null) {
    // Gone (dead, out of range): its offers are forgotten.
    ctx.progress.trades = (ctx.progress.trades ?? []).filter((entry) => entry.id !== step.merchant);
    return { ok: false, reason: 'the merchant is gone' };
  }
  const result = await trade(player, merchant, (offer) => offer.result?.item === step.item, { times: step.times ?? 1 });
  if (result.offers) {
    noteOffers(ctx, merchant, result.offers);
  }
  if (result.ok) {
    ctx.count('traded');
    ctx.count('evidence.trade.' + merchant.kind);
  }
  return result;
}

// A few steps onto open ground (to put a station down where there was no room). Resolves whether it went.
async function openGround(ctx) {
  const player = ctx.player;
  const here = player.position();
  for (let look = 0; look < 8; look++) {
    const angle = (look * Math.PI) / 4 + ctx.random() * 0.5;
    const ground = player.groundNear(new Vec3(here.x + Math.cos(angle) * 5, here.y, here.z + Math.sin(angle) * 5), 4);
    if (ground !== null && (await player.goto(ground, 1, 10000)) === 'arrived') {
      return true;
    }
  }
  return false;
}

// Stations ('x,y,z') that would not open for it.
function badStations(ctx) {
  ctx.progress.badStations = ctx.progress.badStations ?? new Set();
  return ctx.progress.badStations;
}

// A station it could not use; the oldest of BAD_STATIONS_KEPT goes.
function markBad(ctx, at) {
  const bad = badStations(ctx);
  bad.add(at.x + ',' + at.y + ',' + at.z);
  if (bad.size > BAD_STATIONS_KEPT) {
    bad.delete(bad.values().next().value);
  }
}

// Whether the bot is at its base (within HOME_RADIUS of home, on its level).
export function nearHome(ctx) {
  const home = ctx.progress.home;
  if (!home) {
    return false;
  }
  // Down a staircase under home is not at home: the home table is up there.
  const here = ctx.player.position();
  return ctx.player.distanceTo(home) < HOME_RADIUS && Math.abs(here.y - home.y) < 6;
}

// Picks up the table it put down away from home (an axe or a hand, the drop walked onto), when it is still there and
// near. Nothing while a reaction wants the bot.
export async function retrieveTable(ctx) {
  const lent = ctx.progress.lentTable;
  if (!lent || ctx.stopping || !ctx.player.alive) {
    return;
  }
  ctx.progress.lentTable = null;
  const player = ctx.player;
  const block = player.blockAt(lent);
  if (!block || block.kind !== 'crafting_table' || player.distanceTo(lent) > 8) {
    return;
  }
  if (!(await approach(player, lent, 8000))) {
    return;
  }
  await equipBestTool(player, block);
  if (await player.dig(block)) {
    await collectDrops(player, new Vec3(lent.x + 0.5, lent.y + 0.5, lent.z + 0.5), { radius: 4, timeoutMillis: 4000 });
    ctx.count('table-carried');
  }
}

// Mining for an item: blocks of the kinds it can see first; when there are none, a staircase down toward where they
// are common (underground blocks), else the nearest it knows of further off (seen from here, or remembered), else a
// walk to look. Wood is any log: every plank does for a table, sticks and wooden tools, so a bot in a birch wood does
// not go looking for oak.
async function mineStep(ctx, step, stopping) {
  const player = ctx.player;
  // A full pack picks nothing up: what it digs would lie where it fell.
  await makeRoom(ctx);
  const logs = isLog(step.block) ? naturalLogs() : null;
  const kinds = logs ?? step.blocks;
  // A player fells a few logs and digs a stack of stone at once, not one per craft.
  const count = Math.max(step.count, batchOf(step.block) - carried(ctx, step.item));
  const underground = kinds.some((block) => UNDERGROUND.test(block));
  const pickaxe = bestCarried(ctx, 'tool', 'pickaxe');
  // Ore it sees in the rock: the walk to it may dig through what is in the way, as a player digs to an ore.
  const result = await mineAndCollect(player, kinds, count, { item: logs ? null : step.item, maxDistance: 32, stopping,
    timeoutMillis: 90000, exposedOnly: true, allowMining: underground && pickaxe !== null });
  if (result.ok || result.gained > 0) {
    return { ok: true };
  }
  if (result.reason === 'needs a tool' || result.reason === 'stopped') {
    return result;
  }
  if (underground && pickaxe !== null) {
    await provisions(ctx);
    const ore = Object.keys(ORE_DEPTHS).find((name) => step.block.includes(name + '_ore'));
    const here = player.position();
    const toY = ore ? ORE_DEPTHS[ore] : Math.floor(here.y) - 6;
    // Blocks the mining just gave up on (out of reach) are no find.
    const given = new Set(result.skipped ?? []);
    const found = () => {
      try {
        const near = player.client.world().findBlocks(kinds, { maxDistance: 6, count: 4 }).filter((spot) => !given.has(spot.toString()));
        return near.length > 0 && exposed(player, near).some(Boolean);
      } catch {
        return false;
      }
    };
    ctx.count('dig');
    const down = Math.floor(here.y) > toY + 1;
    // Without iron gear a cave its dig breaks into is sealed and passed by (the dark is where the deaths were), not
    // walked into.
    const closed = gearTier(player) < 4;
    let dug = null;
    // A cave sealed, the dig goes on another way (a few times).
    for (let seals = 0; seals < 3; seals++) {
      dug = down ? await digStairs(player, { toY, steps: 24, until: found, stopping, closed })
        : await tunnel(player, { length: 24, until: found, stopping, closed });
      if (dug.reason !== 'opening' || !dug.cell || ctx.stopping) {
        break;
      }
      await placeAt(player, dug.cell);
      await placeAt(player, { x: dug.cell.x, y: dug.cell.y + 1, z: dug.cell.z });
      ctx.count('cave-sealed');
    }
    if (dug.reason === 'opening') {
      return { ok: true };
    }
    const now = player.position();
    ctx.log((down ? 'stairs' : 'tunnel') + ' for ' + step.block + ': ' + dug.steps + ' steps, ' + dug.dug + ' dug, from y '
      + Math.floor(here.y) + ' to ' + Math.floor(now.y) + ', ' + now.distanceTo(here).toFixed(0) + ' on' + (dug.found ? ', found' : '')
      + (dug.reason ? ' (' + dug.reason + ')' : ''));
    // Progress is getting somewhere: a dig that left it where it was (water or lava every way) is a failure, so the
    // step is given up and another way tried.
    if (now.distanceTo(here) < 2 && !dug.found) {
      if (dug.reason === 'hazard' || dug.reason === 'no floor') {
        // Water or lava round every way down from here (a shore, a cave lake): somewhere else to start from.
        await explore(ctx, { purpose: 'dry ground' });
      }
      return { ok: false, reason: 'dig: ' + (dug.reason ?? 'got nowhere') };
    }
    return dug.ok || dug.dug > 0 ? { ok: true } : { ok: false, reason: 'dig: ' + dug.reason };
  }
  const sought = await seek(ctx, kinds, logs ? 'logs' : step.block);
  if (sought.ok || sought.reason === 'stopped') {
    return sought;
  }
  return explore(ctx, { purpose: logs ? 'logs' : step.block });
}

// What a player takes down a mine: wood (fuel for the furnace down there, sticks for a new pickaxe; felled now, while
// trees are at hand) and a pickaxe that will not break halfway (a spare made when the one it has is nearly worn out).
async function provisions(ctx) {
  const player = ctx.player;
  const have = counts(player);
  let wood = 0;
  for (const [item, count] of have) {
    wood += /_log$/.test(item) ? count : /_planks$/.test(item) ? count / 4 : item === 'stick' ? count / 8 : 0;
  }
  const perception = ctx.archetype.perceive();
  // Enough for a table, sticks for a new pickaxe and the furnace's fuel for a few ingots down there (a walk back up
  // for a log is most of an hour's iron).
  if (wood < PROVISION_LOGS && perception && perception.sky) {
    const result = await mineAndCollect(player, naturalLogs(), PROVISION_LOGS + 1 - Math.floor(wood), { maxDistance: 24, timeoutMillis: 60000,
      exposedOnly: true, stopping: () => ctx.stopping });
    if (result.gained > 0) {
      ctx.count('provisions.wood');
    }
  }
  let worn = null;
  let pickaxes = 0;
  try {
    for (const item of player.client.inventory().playerItems()) {
      if (item.kind.endsWith('_pickaxe')) {
        pickaxes++;
        if (item.maxDamage && item.maxDamage - item.damage < SPARE_AT_USES_LEFT) {
          worn = item.kind;
        }
      }
    }
  } catch {
    return;
  }
  if (worn !== null && pickaxes === 1 && !ctx.stopping) {
    // The same kind if it can, else stone (cobblestone it has in plenty down there).
    const spare = await obtain(ctx, worn, 2, { maxSteps: 8 });
    if (!spare.ok && worn !== 'stone_pickaxe') {
      await obtain(ctx, 'stone_pickaxe', 1 + carried(ctx, 'stone_pickaxe'), { maxSteps: 8 });
    }
    ctx.count('provisions.pickaxe');
  }
}

// What digging turns up that a player throws out when the pack is full: these beyond `keep` of each (cobblestone and
// dirt build shelters and bridges: a stack of cobblestone stays).
const JUNK = /^(cobbled_deepslate|granite|diorite|andesite|tuff|gravel|dirt|netherrack|calcite|dripstone_block|pointed_dripstone|cobblestone|flint|rotten_flesh|poisonous_potato|sand|red_sand|sandstone|clay_ball|mud|moss_block|basalt|blackstone|smooth_basalt|deepslate|stone|wheat_seeds|beetroot_seeds|stick)$/;
const KEEP = { cobblestone: 64, dirt: 16, stick: 16, wheat_seeds: 16 };
const FREE_SLOTS_WANTED = 3;

// Free slots in the player's own inventory (its 36 slots).
export function freeSlots(ctx) {
  try {
    const menu = ctx.client.inventory();
    let free = 0;
    for (let slot = 9; slot < 45; slot++) {
      if (!menu.slots[slot]) {
        free++;
      }
    }
    return free;
  } catch {
    return 36;
  }
}

// Makes room in a full pack: the home chest takes the surplus when it is at hand, else the junk beyond what is kept is
// thrown out. Resolves how many stacks went.
export async function makeRoom(ctx, { wanted = FREE_SLOTS_WANTED } = {}) {
  if (freeSlots(ctx) >= wanted || ctx.stopping) {
    return 0;
  }
  const player = ctx.player;
  const chest = homeChest(ctx);
  if (chest && player.distanceTo(chest.position) < 24) {
    const stored = await stashSurplus(ctx);
    if (freeSlots(ctx) >= wanted) {
      return stored;
    }
  }
  let thrown = 0;
  const have = counts(player);
  const kinds = [...have.keys()].filter((kind) => JUNK.test(kind)).sort((a, b) => (KEEP[a] ?? 0) - (KEEP[b] ?? 0));
  for (const kind of kinds) {
    if (freeSlots(ctx) >= wanted + 1 || ctx.stopping) {
      break;
    }
    const surplus = (have.get(kind) ?? 0) - (KEEP[kind] ?? 0);
    if (surplus <= 0) {
      continue;
    }
    if (player.client.openedContainer()) {
      player.client.closeContainer();
    }
    let left = surplus;
    while (left > 0 && (await player.drop(kind, left))) {
      const now = carried(ctx, kind);
      const went = (have.get(kind) ?? 0) - now;
      if (went <= 0) {
        break;
      }
      left = surplus - went;
      thrown++;
      await player.client.waitTicks(1);
    }
  }
  if (thrown > 0) {
    ctx.count('threw-junk');
  }
  return thrown;
}

// --- the home chest -----------------------------------------------------------------------------------------------
//
// A chest at home ({ position, items: { kind: count }, home: true } in ctx.progress.chests, the record kept from what
// went in and out): the surplus goes in (stashSurplus), what a respawned bot needs comes out (restock), and the
// need-tree takes from it like any known chest (a `withdraw` step).

// What a player keeps on it, by kind (a pattern) and how many; everything else is surplus when it is home.
const KIT = [
  [/_(pickaxe|axe|shovel|sword|hoe|spear)$/, 2], [/_(helmet|chestplate|leggings|boots)$|^shield$|^bow$|^crossbow$|^fishing_rod$|^shears$|^flint_and_steel$|^bucket$|^water_bucket$/, 1],
  [/^(cobblestone|cobbled_deepslate)$/, 64], [/^dirt$/, 16], [/^torch$/, 32], [/^(coal|charcoal)$/, 32], [/_log$/, 16], [/_planks$/, 16],
  [/^stick$/, 16], [/^crafting_table$|^furnace$/, 1], [/^(raw_iron|iron_ingot|raw_copper|raw_gold|gold_ingot)$/, 64], [/^arrow$/, 64],
  [/^(wheat_seeds|bone_meal)$/, 32], [/_bed$/, 1], [/^(string|leather|feather)$/, 16],
];
const FOOD_KEPT = 16;

function keepOf(kind) {
  for (const [pattern, keep] of KIT) {
    if (pattern.test(kind)) {
      return keep;
    }
  }
  try {
    if (registry().food(kind) !== null) {
      return FOOD_KEPT;
    }
  } catch {
    // no registry
  }
  return 0;
}

export function homeChest(ctx) {
  return (ctx.progress.chests ?? []).find((chest) => chest.home) ?? null;
}

// Notes what moved in or out of a known chest (`sign` +1 in, -1 out).
export function noteChest(ctx, position, moved, sign) {
  const chest = (ctx.progress.chests ?? []).find((known) => known.position.x === position.x && known.position.y === position.y
    && known.position.z === position.z);
  if (!chest) {
    return;
  }
  chest.items = chest.items ?? {};
  for (const [kind, count] of Object.entries(moved ?? {})) {
    const now = (chest.items[kind] ?? 0) + sign * count;
    if (now > 0) {
      chest.items[kind] = now;
    } else {
      delete chest.items[kind];
    }
  }
}

// Puts what it carries beyond its kit into the home chest (walking there). Resolves how many kinds went in.
export async function stashSurplus(ctx) {
  const chest = homeChest(ctx);
  if (!chest || ctx.stopping) {
    return 0;
  }
  const want = {};
  for (const [kind, count] of counts(ctx.player)) {
    const surplus = count - keepOf(kind);
    if (surplus > 0) {
      want[kind] = surplus;
    }
  }
  if (Object.keys(want).length === 0) {
    return 0;
  }
  const result = await store(ctx.player, chest.position, want);
  if (result.reason === 'could not open it' && ctx.player.blockAt(chest.position)?.kind !== 'chest') {
    // Gone (a creeper, another player): the base goal makes another.
    ctx.progress.chests = ctx.progress.chests.filter((known) => known !== chest);
    return 0;
  }
  noteChest(ctx, chest.position, result.moved, 1);
  const kinds = Object.values(result.moved ?? {}).filter((count) => count > 0).length;
  if (kinds > 0) {
    ctx.count('stashed');
  }
  return kinds;
}

// After a death (an empty pack): the tools, weapon, armour, food and blocks the home chest holds, back into the pack.
export async function restock(ctx) {
  const chest = homeChest(ctx);
  if (!chest || ctx.stopping) {
    return { ok: false, reason: 'no home chest' };
  }
  const have = counts(ctx.player);
  const want = {};
  for (const [kind, count] of Object.entries(chest.items ?? {})) {
    const keep = keepOf(kind);
    const short = Math.min(count, keep - (have.get(kind) ?? 0));
    if (short > 0) {
      want[kind] = short;
    }
  }
  if (Object.keys(want).length === 0) {
    return { ok: true, moved: {} };
  }
  const result = await withdraw(ctx.player, chest.position, want);
  noteChest(ctx, chest.position, result.moved, -1);
  ctx.count('restocked');
  return { ok: Object.values(result.moved ?? {}).some((count) => count > 0), moved: result.moved };
}

let logBlocks = null;

// The logs trees grow (not stripped, not bark blocks, not the nether's stems).
export function naturalLogs() {
  if (logBlocks === null) {
    let members = [];
    try {
      members = registry().tag('logs', 'block') ?? [];
    } catch {
      members = [];
    }
    logBlocks = members.filter((name) => name.endsWith('_log') && !name.startsWith('stripped_'));
    if (logBlocks.length === 0) {
      logBlocks = ['oak_log', 'spruce_log', 'birch_log', 'jungle_log', 'acacia_log', 'dark_oak_log'];
    }
  }
  return logBlocks;
}

export function isLog(block) {
  return typeof block === 'string' && /_(log|wood)$/.test(block) && !/^(crimson|warped)_/.test(block);
}

// Blocks of these kinds further off than the mine step looks: the nearest it can see within `SEEK_DISTANCE` (loaded
// ground), else one it remembers seeing (`ctx.progress.sightings`, a few per kind); a walk to it. Resolves { ok }.
async function seek(ctx, kinds, group) {
  const player = ctx.player;
  let found = [];
  try {
    found = player.client.world().findBlocks(kinds, { maxDistance: SEEK_DISTANCE, count: 24 });
  } catch {
    found = [];
  }
  const open = exposed(player, found.slice(0, 12));
  const visible = found.slice(0, 12).filter((_, index) => open[index]);
  for (const spot of visible.slice(0, 3)) {
    remember(ctx, group, spot);
  }
  const here = player.position();
  const known = (ctx.progress.sightings?.[group] ?? [])
    .filter((spot) => Math.hypot(spot.x - here.x, spot.z - here.z) > 6)
    .sort((a, b) => Math.hypot(a.x - here.x, a.z - here.z) - Math.hypot(b.x - here.x, b.z - here.z));
  const targets = [...visible, ...known].slice(0, 3);
  for (const spot of targets) {
    if (ctx.stopping) {
      return { ok: false, reason: 'stopped' };
    }
    ctx.count('seek');
    const outcome = await player.goto(new Vec3(spot.x + 0.5, spot.y, spot.z + 0.5), 4, 60000);
    // Near it on its own level: a tree straight over a tunnel is no nearer than one a field away.
    if (outcome === 'arrived' || (player.distanceTo(spot) < 12 && Math.abs(player.position().y - spot.y) < 4)) {
      return { ok: true };
    }
    forgetSighting(ctx, group, spot);
  }
  return { ok: false, reason: 'none known' };
}

// Remembers where blocks of a group were seen: a few per group, the nearest to home kept.
export function remember(ctx, group, spot) {
  const sightings = ctx.progress.sightings ?? (ctx.progress.sightings = {});
  const list = sightings[group] ?? (sightings[group] = []);
  if (list.some((known) => Math.abs(known.x - spot.x) + Math.abs(known.z - spot.z) < 6)) {
    return;
  }
  list.push({ x: spot.x, y: spot.y, z: spot.z });
  if (list.length > SIGHTINGS_KEPT) {
    const home = ctx.progress.home ?? ctx.player.position();
    list.sort((a, b) => Math.hypot(a.x - home.x, a.z - home.z) - Math.hypot(b.x - home.x, b.z - home.z));
    list.length = SIGHTINGS_KEPT;
  }
}

function forgetSighting(ctx, group, spot) {
  const list = ctx.progress.sightings?.[group];
  if (list) {
    const index = list.findIndex((known) => known.x === spot.x && known.y === spot.y && known.z === spot.z);
    if (index >= 0) {
      list.splice(index, 1);
    }
  }
}

// Where the next leg goes: on along the heading it last kept (a bot on a treeless plain walks on until it finds a
// wood, not round in circles), turning when the way is sea or blocked; back toward home once it is `ROAM` blocks off.
// A spot of dry ground when that column is loaded (a player heads for land it can see); up to eight headings looked at.
function exploreTarget(ctx) {
  const player = ctx.player;
  const here = player.position();
  const home = ctx.progress.home ?? here;
  let heading = ctx.progress.heading ?? ctx.random() * Math.PI * 2;
  if (Math.hypot(here.x - home.x, here.z - home.z) > ROAM) {
    heading = Math.atan2(home.z - here.z, home.x - here.x);
  }
  let first = null;
  for (const turn of TURNS) {
    const angle = heading + turn + (ctx.random() - 0.5) * 0.4;
    const distance = 36 + ctx.random() * 20;
    const x = here.x + Math.cos(angle) * distance;
    const z = here.z + Math.sin(angle) * distance;
    first = first ?? { x, z, distance, angle, ground: null };
    const ground = player.groundNear(new Vec3(x, here.y, z), 24);
    if (ground !== null) {
      return { x, z, distance, angle, ground };
    }
  }
  return first;
}

// How many of a block's drops it gathers in one go: logs and the common ores (coal to iron and gold: the rest of the
// vein, for the sword after the pickaxe) 6, ground and stone 16, the rest what is asked.
function batchOf(block) {
  const table = classesNow();
  const record = table ? table.blockRecord(block) : 0;
  if (classOf(record) === CLASS.block.resource && tierOf(record) <= 5) {
    return 6;
  }
  if (classOf(record) === CLASS.block.filler) {
    return 16;
  }
  return 0;
}

// A walk to look for things further off: a leg of 36 to 56 blocks on its heading (exploreTarget). Logs seen from where
// it ends are remembered. `purpose` names what it looks for, for the counters (`explore.<purpose>`).
export async function explore(ctx, { purpose = 'any' } = {}) {
  const player = ctx.player;
  let outcome = null;
  const start = player.position();
  // A leg that gets nowhere (sea, a cliff, a wood too thick) is given up and another direction tried, three at most.
  for (let attempt = 0; attempt < 3 && !ctx.stopping; attempt++) {
    const target = exploreTarget(ctx);
    const { x, z, distance } = target;
    ctx.count('explore');
    ctx.count('explore.' + purpose);
    outcome = target.ground ? await player.goto(target.ground, 3, 45000) : await player.gotoXZ(x, z, 3, 45000);
    const near = player.distanceTo(new Vec3(x, player.position().y, z)) < distance / 2;
    // Somewhere new is what a leg is for: most of the way there, or a good way off from where it set out.
    if (outcome === 'arrived' || near || player.position().distanceTo(start) >= 16) {
      ctx.progress.heading = target.angle;
      noteTrees(ctx);
      noteBiome(ctx);
      try {
        recognise(ctx);
      } catch {
        // not in a world
      }
      return { ok: true };
    }
    // That way is no good: turn.
    ctx.progress.heading = target.angle + Math.PI / 2 + ctx.random() * Math.PI;
    if (outcome === 'stopped' || outcome === 'timeout') {
      break;
    }
  }
  if ((outcome === 'no path' || outcome === 'stalled' || ctx.progress.trapped) && !ctx.stopping) {
    return escape(ctx, outcome);
  }
  return { ok: false, reason: 'explore: ' + outcome };
}

// Shut in (no way anywhere: a pit it dug itself into, a shaft, a cave, a ring of water): the way a player gets out.
// Under no sky and below sea level it digs a staircase up to the sky; else a walk that may dig through what is in the
// way, then a few steps of staircase up.
export async function escape(ctx, outcome = 'no path') {
  const player = ctx.player;
  ctx.progress.trapped = false;
  const perception = ctx.archetype.perceive();
  const here = player.position();
  if (perception && perception.sky === false && here.y < 60) {
    ctx.count('dig-out');
    // Without the pickaxe the rock wants (it broke) it digs all the same, slowly: up is the only way out.
    const out = await digUp(player, { toY: Math.floor(here.y) + 24, steps: 24, until: () => ctx.archetype.perceive().sky === true,
      stopping: () => ctx.stopping, force: true });
    return { ok: out.ok, reason: out.ok ? undefined : 'dig out: ' + out.reason };
  }
  ctx.count('escape');
  const angle = ctx.random() * Math.PI * 2;
  const target = new Vec3(here.x + Math.cos(angle) * 12, here.y, here.z + Math.sin(angle) * 12);
  if (await approach(player, target, 20000, { allowMining: true })) {
    return { ok: true };
  }
  if (player.position().distanceTo(here) >= 4) {
    return { ok: true };
  }
  const up = await digUp(player, { toY: Math.floor(here.y) + 3, steps: 4, stopping: () => ctx.stopping, force: true });
  return up.ok || up.steps > 0 ? { ok: true } : { ok: false, reason: 'explore: ' + outcome + ', shut in: ' + up.reason };
}

// The biome it stands in, the first time it is in it: remembered (ctx.progress.biomes) and counted as the evidence
// of the biome facet.
export function noteBiome(ctx) {
  let biome = null;
  try {
    biome = ctx.client.biome();
  } catch {
    biome = null;
  }
  if (!biome) {
    return null;
  }
  const seen = ctx.progress.biomes ?? (ctx.progress.biomes = new Set());
  if (seen.size === 0) {
    const dimension = String(ctx.client.dimension?.() ?? 'overworld').replace(/^minecraft:/, '');
    ctx.count('evidence.dimension.' + dimension);
  }
  if (!seen.has(biome)) {
    seen.add(biome);
    ctx.count('evidence.biome.' + biome);
    ctx.shared?.increment('biome.' + biome);
  }
  return biome;
}

// Trees in sight from here, remembered for when it needs wood.
function noteTrees(ctx) {
  try {
    const player = ctx.player;
    const found = player.client.world().findBlocks(naturalLogs(), { maxDistance: 48, count: 6 });
    const open = exposed(player, found);
    for (let index = 0; index < found.length; index++) {
      if (open[index]) {
        remember(ctx, 'logs', found[index]);
      }
    }
  } catch {
    // not in a world
  }
}

// Hunting for drops: the nearest mob of the kinds (one it sees, else one it finds by walking), fought with the best
// weapon until it dies, and its drops picked up.
async function huntStep(ctx, step) {
  const kinds = new Set(step.mobs ?? [step.mob]);
  const result = await huntDown(ctx, (entity) => kinds.has(entity.kind), { kills: Math.min(3, step.kills ?? 1), maxDistance: 40 });
  if (result.ok || result.reason !== 'none in sight') {
    return result;
  }
  return explore(ctx, { purpose: 'mobs', kinds });
}

// Fights an entity until it dies, gets away or `timeoutMillis` passes (the chase skill: run it down, hit with the
// swing charged); picks up what it drops. Resolves { ok, reason? }; one that got away is not gone after again for a
// while (`ctx.progress.escaped`), so the next pick is another.
export async function fight(ctx, target, { timeoutMillis = 25000 } = {}) {
  const player = ctx.player;
  if (neverHit(target)) {
    // A villager, a trader or a golem: a player does not hit them (the village's golem answers for them).
    return { ok: false, reason: 'not to be hit' };
  }
  const weapon = bestCarried(ctx, 'weapon') ?? bestCarried(ctx, 'tool', 'axe');
  if (weapon !== null && player.heldItem() !== weapon.item) {
    await player.client.equip(weapon.item);
  }
  const result = await chase(player, target, { timeoutMillis, stopping: () => ctx.stopping });
  ctx.log('chase ' + target.kind + ': ' + (result.ok ? 'killed' : result.reason) + ' after ' + result.hits + ' hits, '
    + player.distanceTo(result.position).toFixed(1) + ' away');
  if (!result.ok) {
    if (result.reason !== 'stopped' && result.reason !== 'died') {
      escaped(ctx).set(target.id, Date.now() + ESCAPED_MILLIS);
      ctx.count('chase-failed.' + result.reason.replace(/ /g, '-'));
    }
    return { ok: false, reason: result.reason };
  }
  ctx.count('kills');
  ctx.shared.increment('killed.' + target.kind);
  await collectDrops(player, result.position, { radius: 5, timeoutMillis: 5000 });
  return { ok: true };
}

// Whether an entity is one a player never hits: a trader (by its class flag) or a golem.
export function neverHit(entity) {
  if (!entity || /_golem$/.test(entity.kind)) {
    return Boolean(entity);
  }
  const table = classesNow();
  return table !== null && (table.entityRecord(entity.kind) & FLAG.entity.trades) !== 0 && entity.kind !== 'piglin';
}

// Mobs that got away lately: entity id -> until (millis), a few at most.
function escaped(ctx) {
  const map = ctx.progress.escaped ?? (ctx.progress.escaped = new Map());
  const now = Date.now();
  for (const [id, until] of map) {
    if (until < now || map.size > 16) {
      map.delete(id);
    }
  }
  return map;
}

// The mob to go for among those `accepts` takes: calm ones near and on its level first, none that got away lately.
export function preyFor(ctx, accepts, maxDistance = 32) {
  const away = escaped(ctx);
  return pickPrey(ctx.player, (entity) => !away.has(entity.id) && accepts(entity), maxDistance);
}

// Hunts `accepts` mobs until `kills` died or `tries` chases failed: the next prey after each (the herd stands round
// the one that was hit). Resolves { ok, kills, reason? }.
export async function huntDown(ctx, accepts, { kills = 1, tries = 3, maxDistance = 32 } = {}) {
  let got = 0;
  let failures = 0;
  let reason = 'none in sight';
  while (got < kills && failures < tries && !ctx.stopping && ctx.player.alive) {
    const prey = preyFor(ctx, accepts, maxDistance);
    if (prey === null) {
      reason = 'none in sight';
      break;
    }
    const result = await fight(ctx, prey);
    if (result.ok) {
      got++;
      continue;
    }
    reason = result.reason;
    if (result.reason === 'stopped' || result.reason === 'died') {
      break;
    }
    failures++;
  }
  return { ok: got > 0, kills: got, reason: got > 0 ? undefined : reason };
}

// What getting these items ([[item, count]]) costs from here by the need-tree (what it carries counts), Infinity when
// one has no way: a class goal's way to take up a member it can do now.
export function needsCost(ctx, needs) {
  const world = plannerWorld(ctx);
  let total = 0;
  for (const [item, count] of needs) {
    const plan = planObtain(item, count, world);
    if (!Number.isFinite(plan.cost)) {
      return Infinity;
    }
    total += plan.cost;
  }
  return total;
}

// The catalogue's view of what `obtain` reaches: whether an item has a plan from nothing in the overworld (natural
// blocks, overworld mobs, recipes), within the planner's depth.
export function obtainable(item) {
  const plan = planObtain(item, 1, worldFor({ have: new Map() }));
  return Number.isFinite(plan.cost);
}

// What an advancement's criteria ask for, when every criterion it needs is an inventory_changed with plain items or
// item tags: [[item alternatives] per requirement], else null.
export function advancementItems(advancement) {
  const out = [];
  for (const requirement of advancement.requirements ?? []) {
    const alternatives = [];
    for (const name of requirement) {
      if (advancement.criteria[name] !== 'inventory_changed') {
        return null;
      }
      const predicates = advancement.conditions?.[name]?.items ?? [];
      if (predicates.length !== 1) {
        return null;
      }
      const items = [].concat(predicates[0].items ?? []);
      if (items.length === 0 || Object.keys(predicates[0]).some((key) => key !== 'items')) {
        return null;
      }
      for (const entry of items) {
        const name = String(entry).replace(/^minecraft:/, '');
        if (name.startsWith('#')) {
          alternatives.push(...(registry().tag(name.slice(1), 'item') ?? []));
        } else {
          alternatives.push(name.replace(/^minecraft:/, ''));
        }
      }
    }
    out.push(alternatives.map((name) => name.replace(/^minecraft:/, '')));
  }
  return out.length > 0 ? out : null;
}
