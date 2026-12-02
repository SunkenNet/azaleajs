// Smelting in a furnace (or a blast furnace or smoker when the recipe is theirs), as a player does it: input in the top
// slot, fuel below, the output shift-clicked out as it cooks. The furnace is the nearest within 24 blocks, else one
// placed from the inventory.
//   import { smelt } from 'azaleajs:skills';
//   await smelt(player, 'iron_ingot', 3);       // from raw_iron, with whatever fuel it carries
//
// It waits by the furnace (counted in game ticks, so a slow server gets the time it needs); `wait: false` leaves the
// items cooking and resolves at once, and `takeOutput` fetches them later.

import { registry } from 'azaleajs:registry';
import { counts, countOf, currentMenu, slotsWith, moveItems, waitUntil, stationNear, openAt, failed, QUICK_MOVE } from 'azaleajs:skills/common';

// How long each fuel burns, in ticks (vanilla's FuelValues; an item smelts in 200); `#name` is an item tag.
export const FUEL_TICKS = [
  ['coal_block', 16000],
  ['coal', 1600],
  ['charcoal', 1600],
  ['blaze_rod', 2400],
  ['dried_kelp_block', 4001],
  ['#planks', 300],
  ['#logs_that_burn', 300],
  ['#wooden_slabs', 150],
  ['stick', 100],
  ['#saplings', 100],
  ['bamboo', 50],
];

// Fuel kinds the furnace takes, best first: [[kind, ticks]].
export function fuels() {
  const out = [];
  for (const [name, ticks] of FUEL_TICKS) {
    const kinds = name.startsWith('#') ? registry().tag(name.slice(1)) ?? [] : [name];
    for (const kind of kinds) {
      out.push([kind, ticks]);
    }
  }
  return out;
}

// The menu's slots in a furnace, blast furnace or smoker.
const INPUT = 0;
const FUEL = 1;
const OUTPUT = 2;

const STATIONS = { smelting: 'furnace', blasting: 'blast_furnace', smoking: 'smoker' };

// The cooking recipe for `item` whose input the player has (furnace recipes first unless `station` says), or the
// first one with what it lacks.
export function chooseCooking(item, have, station = null) {
  const recipes = (registry().recipesFor(item) ?? [])
    .filter((recipe) => recipe.type in STATIONS && (station === null || recipe.station === station))
    .sort((a, b) => (a.station === 'furnace' ? 0 : 1) - (b.station === 'furnace' ? 0 : 1));
  for (const recipe of recipes) {
    const input = recipe.ingredients[0].find((kind) => (have.get(kind) ?? 0) > 0);
    if (input) {
      return { recipe, input };
    }
  }
  return recipes.length > 0 ? { recipe: recipes[0], input: null } : null;
}

// Smelts `count` of `item` (the output: 'iron_ingot'). Options: `input` (which item to put in), `fuel` (which to burn),
// `furnace` (its position), `station` ('furnace', 'blast_furnace', 'smoker'), `maxDistance` to look for one (24), `place`
// (true), `wait` (true).
// Resolves { ok, made, reason?, missing? }.
export async function smelt(player, item, count = 1, options = {}) {
  const client = player.client;
  const kind = String(item).replace(/^minecraft:/, '');
  const chosen = chooseCooking(kind, counts(player), options.station ?? null);
  if (chosen === null) {
    return failed('no recipe', { made: 0 });
  }
  const { recipe } = chosen;
  const input = options.input ?? chosen.input;
  if (!input || countOf(player, input) === 0) {
    return failed('missing ingredients', { made: 0, recipe: recipe.id, missing: [{ items: recipe.ingredients[0], count }] });
  }
  const amount = Math.min(count, countOf(player, input));
  const burn = fuels().filter(([fuel]) => fuel !== input && (!options.fuel || fuel === options.fuel));
  const fuel = burn.find(([fuel]) => countOf(player, fuel) > 0);
  if (!fuel) {
    return failed('no fuel', { made: 0, recipe: recipe.id, missing: [{ items: burn.map(([kind]) => kind), count: 1 }] });
  }
  const position = await stationNear(player, recipe.station, { at: options.furnace, place: options.place ?? true, avoid: options.avoid ?? null,
    maxDistance: options.maxDistance ?? 24 });
  if (position === null) {
    return failed('no ' + recipe.station, { made: 0, recipe: recipe.id, missing: [{ items: [recipe.station], count: 1 }] });
  }
  const menu = await openAt(player, position);
  if (menu === null || menu.kind !== recipe.station) {
    return failed('could not open the ' + recipe.station, { made: 0, recipe: recipe.id, station: position });
  }
  const before = countOf(player, kind);
  try {
    // Whatever was cooked or left in it before comes out first.
    for (const slot of [OUTPUT, INPUT]) {
      if (currentMenu(client).slots[slot] && currentMenu(client).slots[slot].kind !== input) {
        await client.containerClick(slot, 0, QUICK_MOVE);
      }
    }
    const loaded = await fill(client, input, INPUT, amount);
    const [fuelKind, ticks] = fuel;
    const already = currentMenu(client).slots[FUEL]?.kind === fuelKind ? currentMenu(client).slots[FUEL].count : 0;
    const fuelNeeded = Math.max(0, Math.ceil((loaded * recipe.cookingTime) / ticks) - already);
    await fill(client, fuelKind, FUEL, fuelNeeded);
    if (options.wait === false) {
      return { ok: true, made: 0, cooking: loaded, furnace: position, recipe: recipe.id };
    }
    await collect(client, kind, loaded, recipe.cookingTime);
  } finally {
    if (options.wait !== false && client.openedContainer()) {
      client.closeContainer();
    }
  }
  await client.waitTicks(2);
  const made = Math.max(0, countOf(player, kind) - before);
  return made >= amount ? { ok: true, made, furnace: position, recipe: recipe.id } : failed('made fewer', { made, furnace: position, recipe: recipe.id });
}

// Puts `count` of `kind` from the player's stacks into `slot`; resolves how many went in.
async function fill(client, kind, slot, count) {
  let moved = 0;
  while (moved < count) {
    const [source] = slotsWith(currentMenu(client), kind);
    if (source === undefined) {
      break;
    }
    const step = await moveItems(client, source, slot, count - moved);
    if (step === 0) {
      break;
    }
    moved += step;
  }
  return moved;
}

// Shift-clicks the output as it cooks until `count` came out, or the fire went out with nothing left to cook, or
// twice the cooking time passed.
async function collect(client, kind, count, cookingTime) {
  let taken = 0;
  const limit = Math.ceil(count * cookingTime * 2) + 100;
  for (let waited = 0; waited < limit && taken < count && client.isAlive() && client.openedContainer(); waited += 10) {
    const menu = currentMenu(client);
    const output = menu.slots[OUTPUT];
    if (output && output.kind === kind) {
      taken += output.count;
      await client.containerClick(OUTPUT, 0, QUICK_MOVE);
      await waitUntil(client, () => !currentMenu(client).slots[OUTPUT], 10);
      continue;
    }
    // Nothing in, nothing cooking: done (the input ran out or was not smeltable).
    if (!menu.slots[INPUT] && !output) {
      break;
    }
    await client.waitTicks(10);
  }
  return taken;
}

// Takes whatever is cooked out of the furnace at `position` (after a smelt with `wait: false`). Resolves
// { ok, taken }.
export async function takeOutput(player, position) {
  const client = player.client;
  const menu = await openAt(player, position);
  if (menu === null) {
    return failed('could not open it', { taken: 0 });
  }
  const output = menu.slots[OUTPUT];
  const taken = output ? output.count : 0;
  if (output) {
    await client.containerClick(OUTPUT, 0, QUICK_MOVE);
    await waitUntil(client, () => !currentMenu(client).slots[OUTPUT], 10);
  }
  client.closeContainer();
  return { ok: true, taken, item: output?.kind ?? null };
}
