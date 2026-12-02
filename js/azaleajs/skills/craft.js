// Crafting with clicks, as a player does it: the 2x2 grid of the inventory, or a crafting table (the nearest within
// 24 blocks, else one placed from the inventory). Recipes come from the server jar (azaleajs:registry).
//   import { craft } from 'azaleajs:skills';
//   await craft(player, 'oak_planks', 8);       // { ok: true, made: 8 }
//   await craft(player, 'iron_pickaxe');        // { ok: false, reason: 'missing ingredients', missing: [...] }
//
// Each batch: the grid is filled by picking a stack up and right-clicking one item into each cell it goes in (as many
// times as crafts in the batch), the rest put back; once the server shows the result it is shift-clicked out, which
// crafts the whole batch. Not the recipe book (`PlaceRecipe`): that needs the server's recipe display ids.

import { registry } from 'azaleajs:registry';
import { counts, countOf, currentMenu, spread, clearSlots, waitUntil, stationNear, openAt, failed, QUICK_MOVE } from 'azaleajs:skills/common';

const CRAFTING = new Set(['crafting_shaped', 'crafting_shapeless', 'crafting_transmute']);

// The grid cells a recipe fills on a grid `width` wide: [{ slot, items }], slot 1.. in reading order; null when it
// does not fit.
export function recipeCells(recipe, width) {
  const cells = [];
  if (recipe.type === 'crafting_shaped') {
    if (recipe.width > width || recipe.height > width) {
      return null;
    }
    recipe.pattern.forEach((row, y) => {
      [...row].forEach((symbol, x) => {
        if (symbol !== ' ') {
          cells.push({ slot: 1 + y * width + x, items: recipe.key[symbol] });
        }
      });
    });
  } else {
    if (recipe.ingredients.length > width * width) {
      return null;
    }
    recipe.ingredients.forEach((items, index) => cells.push({ slot: 1 + index, items }));
  }
  return cells;
}

// What is short to make `times` crafts of the recipe from `have` (Map kind -> count): [{ items, count }].
export function missingFor(recipe, have, times) {
  const missing = [];
  for (const need of recipe.needs) {
    const total = need.count * times;
    const available = need.items.reduce((sum, kind) => sum + (have.get(kind) ?? 0), 0);
    if (available < total) {
      missing.push({ items: need.items, count: total - available });
    }
  }
  return missing;
}

// Which item goes in each cell for `times` crafts from `have`: the alternative the player has most of with at least
// `times` left. [{ slot, kind }], or null when the items on hand do not split that way.
export function planCraft(recipe, have, times, width) {
  const cells = recipeCells(recipe, width);
  if (cells === null) {
    return null;
  }
  const left = new Map(have);
  const plan = [];
  for (const cell of cells) {
    let best = null;
    for (const kind of cell.items) {
      const count = left.get(kind) ?? 0;
      if (count >= times && (best === null || count > left.get(best))) {
        best = kind;
      }
    }
    if (best === null) {
      return null;
    }
    left.set(best, left.get(best) - times);
    plan.push({ slot: cell.slot, kind: best });
  }
  return plan;
}

// The crafting recipes for `item` that `have` can make at least once, those that fit the 2x2 grid first; else all of
// them, fewest missing first.
export function chooseRecipes(item, have) {
  const recipes = (registry().recipesFor(item) ?? []).filter((recipe) => CRAFTING.has(recipe.type));
  const byStation = (a, b) => (a.station === 'inventory' ? 0 : 1) - (b.station === 'inventory' ? 0 : 1);
  const makeable = recipes.filter((recipe) => missingFor(recipe, have, 1).length === 0).sort(byStation);
  if (makeable.length > 0) {
    return makeable;
  }
  const short = (recipe) => missingFor(recipe, have, 1).reduce((sum, need) => sum + need.count, 0);
  return recipes.sort((a, b) => short(a) - short(b) || byStation(a, b));
}

// Crafts `count` of `item` (rounded up to whole crafts). Options: `table` (a crafting table's position), `maxDistance`
// to look for one (24), `place` one from the inventory when none is near (true), `avoid` (tables not to use: a Set of
// 'x,y,z'), `recipe` (a recipe id to use).
// Resolves { ok, made, reason?, missing?, table? (the table it used), placed? (whether it put that table down) }.
export async function craft(player, item, count = 1, options = {}) {
  const client = player.client;
  const kind = String(item).replace(/^minecraft:/, '');
  const before = countOf(player, kind);
  let candidates = chooseRecipes(kind, counts(player));
  if (options.recipe) {
    candidates = candidates.filter((recipe) => recipe.id === String(options.recipe).replace(/^minecraft:/, ''));
  }
  if (candidates.length === 0) {
    return failed('no recipe', { made: 0 });
  }
  const recipe = candidates[0];
  const timesWanted = Math.ceil(count / recipe.result.count);
  const missing = missingFor(recipe, counts(player), timesWanted);
  if (missingFor(recipe, counts(player), 1).length > 0) {
    return failed('missing ingredients', { made: 0, recipe: recipe.id, missing });
  }
  // The table only when the recipe does not fit the 2x2 grid (or one is asked for).
  const useTable = recipe.station === 'crafting_table' || Boolean(options.table);
  let width = 2;
  let table = null;
  let placed = false;
  if (useTable) {
    const carried = countOf(player, 'crafting_table');
    table = await stationNear(player, 'crafting_table', { at: options.table, maxDistance: options.maxDistance ?? 24,
      place: options.place ?? true, avoid: options.avoid ?? null });
    placed = table !== null && countOf(player, 'crafting_table') < carried;
    if (table === null) {
      return failed('no crafting table', { made: 0, recipe: recipe.id, missing: [{ items: ['crafting_table'], count: 1 }] });
    }
    const menu = await openAt(player, table);
    if (menu === null || menu.kind !== 'crafting') {
      // Out of reach (across water, up a cliff): the caller can avoid it, or put its own down.
      return failed('could not open the crafting table', { made: 0, recipe: recipe.id, table, placed });
    }
    width = 3;
  } else if (client.openedContainer()) {
    client.closeContainer();
    await client.waitTicks(1);
  }
  const gridEnd = 1 + width * width;
  let times = timesWanted;
  let reason = null;
  try {
    await clearSlots(client, 1, gridEnd);
    while (times > 0 && client.isAlive()) {
      const batch = Math.min(times, maxBatch(recipe));
      let plan = planCraft(recipe, counts(player), batch, width);
      let size = batch;
      // The items on hand may not split into `batch` per cell (mixed planks): one craft at a time then.
      if (plan === null && batch > 1) {
        plan = planCraft(recipe, counts(player), 1, width);
        size = 1;
      }
      if (plan === null) {
        reason = 'missing ingredients';
        break;
      }
      const made = await craftBatch(client, recipe, plan, size);
      if (!made) {
        reason = 'the server showed no result';
        break;
      }
      times -= size;
    }
  } finally {
    await clearSlots(client, 1, gridEnd).catch(() => {});
    if (useTable && client.openedContainer()) {
      client.closeContainer();
    }
  }
  // The server's inventory update can come a few ticks after the click.
  await waitUntil(client, () => countOf(player, kind) - before >= count, 10);
  const made = Math.max(0, countOf(player, kind) - before);
  if (made >= count) {
    return { ok: true, made, recipe: recipe.id, table, placed };
  }
  return failed(reason ?? 'made fewer', { made, recipe: recipe.id, missing, table, placed });
}

// The most crafts one fill of the grid makes: a stack per cell.
function maxBatch(recipe) {
  const stacks = recipe.ingredients.flat().map((kind) => registry().item(kind)?.stackSize ?? 64);
  return Math.max(1, Math.min(64, ...stacks));
}

// Fills the grid by `plan`, `times` per cell, and shift-clicks the result. Resolves whether a result appeared.
async function craftBatch(client, recipe, plan, times) {
  const byKind = new Map();
  for (const { slot, kind } of plan) {
    byKind.set(kind, [...(byKind.get(kind) ?? []), slot]);
  }
  for (const [kind, slots] of byKind) {
    if (!(await spread(client, kind, slots, times))) {
      return false;
    }
  }
  const shown = await waitUntil(client, () => currentMenu(client).slots[0]?.kind === recipe.result.item, 20);
  if (!shown) {
    return false;
  }
  await client.containerClick(0, 0, QUICK_MOVE);
  // The server takes the ingredients and empties the grid (the client does not know the recipe to predict it).
  await waitUntil(client, () => plan.every(({ slot }) => !currentMenu(client).slots[slot]), 20);
  return true;
}
