// The work blocks that change an item: the enchanting table (the item in, lapis beside it, one of three offers
// bought with levels), the anvil (two items combined, or one renamed, for levels), the grindstone (enchantments off,
// some levels back), the brewing stand (bottles below, an ingredient on top, blaze powder to burn).
//   import { enchant, anvil, grindstone, brew } from 'azaleajs:skills';
//   await enchant(player, 'iron_pickaxe');                       // { ok, offer: { slot, cost, level } }
//   await anvil(player, 'iron_sword', { name: 'Biter' });         // { ok }
//   await brew(player, 'nether_wart', { bottles: 'potion' });    // { ok }
//
// Each opens the nearest station within 24 blocks (or `at`), never places one, and puts what it took out back in the
// inventory when it gives up.

import { currentMenu, slotsWith, moveItems, waitUntil, stationNear, openAt, failed, countOf, QUICK_MOVE } from 'azaleajs:skills/common';

async function open(player, kinds, options) {
  const position = await stationNear(player, kinds, { at: options.at ?? null, maxDistance: options.maxDistance ?? 24, place: false });
  if (position === null) {
    return null;
  }
  return openAt(player, position);
}

// Moves `count` of `kind` from the player's part into `slot`. Resolves how many went.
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

// Takes what is in `slots` back into the inventory.
async function empty(client, slots) {
  for (const slot of slots) {
    if (currentMenu(client).slots[slot]) {
      await client.containerClick(slot, 0, QUICK_MOVE);
    }
  }
}

// Enchants one `item` at the nearest enchanting table: the item and lapis in, then the dearest offer its levels pay
// for (or `slot` 0-2). Resolves { ok, offer: { slot, cost }, reason? }.
export async function enchant(player, item, options = {}) {
  const client = player.client;
  if (countOf(player, item) === 0) {
    return failed('no ' + item);
  }
  if (countOf(player, 'lapis_lazuli') === 0) {
    return failed('no lapis', { missing: [{ items: ['lapis_lazuli'], count: 3 }] });
  }
  const menu = await open(player, ['enchanting_table'], options);
  if (menu === null || menu.kind !== 'enchantment') {
    return failed('no enchanting table');
  }
  try {
    await fill(client, item, 0, 1);
    await fill(client, 'lapis_lazuli', 1, Math.min(3, countOf(player, 'lapis_lazuli')));
    // The offers come as menu data once both are in.
    await waitUntil(client, () => (client.openedContainer()?.properties().costs ?? []).some((cost) => cost > 0), 40);
    const { costs } = client.openedContainer()?.properties() ?? { costs: [0, 0, 0] };
    const level = client.experience().level;
    const lapis = countOf(player, 'lapis_lazuli') + (currentMenu(client).slots[1]?.count ?? 0);
    let slot = options.slot ?? -1;
    if (slot < 0) {
      for (let index = 2; index >= 0; index--) {
        // Offer n costs n+1 levels and n+1 lapis, and needs the level it shows.
        if (costs[index] > 0 && level >= costs[index] && lapis >= index + 1) {
          slot = index;
          break;
        }
      }
    }
    if (slot < 0) {
      await empty(client, [0, 1]);
      return failed(costs.some((cost) => cost > 0) ? 'not enough levels' : 'no offers (bookshelves? an enchantable item?)', { costs, level });
    }
    client.containerButton(slot);
    const done = await waitUntil(client, () => (client.openedContainer()?.properties().costs ?? [1])[slot] === 0
      || client.experience().level < level, 40);
    await empty(client, [0, 1]);
    return done ? { ok: true, offer: { slot, cost: costs[slot] } } : failed('the table did not take it', { costs, level });
  } finally {
    if (client.openedContainer()) {
      client.closeContainer();
    }
  }
}

// The anvil: `item` in the first slot, `with` (a second item: a book, the same tool, a material to repair) in the
// second, a new `name` when given; the result taken for the levels it costs. Resolves { ok, cost, reason? }.
export async function anvil(player, item, options = {}) {
  const client = player.client;
  if (countOf(player, item) === 0) {
    return failed('no ' + item);
  }
  const menu = await open(player, ['anvil', 'chipped_anvil', 'damaged_anvil'], options);
  if (menu === null || menu.kind !== 'anvil') {
    return failed('no anvil');
  }
  try {
    await fill(client, item, 0, 1);
    if (options.with) {
      await fill(client, options.with, 1, options.withCount ?? 1);
    }
    if (options.name) {
      client.renameItem(options.name);
    }
    const shown = await waitUntil(client, () => Boolean(currentMenu(client).slots[2]), 30);
    const cost = client.openedContainer()?.properties().cost ?? 0;
    if (!shown || client.experience().level < cost) {
      await empty(client, [0, 1]);
      return failed(shown ? 'not enough levels' : 'nothing to make', { cost });
    }
    await client.containerClick(2, 0, QUICK_MOVE);
    await client.waitTicks(4);
    await empty(client, [0, 1]);
    return { ok: true, cost };
  } finally {
    if (client.openedContainer()) {
      client.closeContainer();
    }
  }
}

// The grindstone: the enchantments taken off `item` (some of their levels come back as experience), or two of a kind
// (`with`) combined into one with their wear added up. Resolves { ok }.
export async function grindstone(player, item, options = {}) {
  const client = player.client;
  if (countOf(player, item) === 0) {
    return failed('no ' + item);
  }
  const menu = await open(player, ['grindstone'], options);
  if (menu === null || menu.kind !== 'grindstone') {
    return failed('no grindstone');
  }
  try {
    await fill(client, item, 0, 1);
    if (options.with) {
      await fill(client, options.with, 1, 1);
    }
    const shown = await waitUntil(client, () => Boolean(currentMenu(client).slots[2]), 30);
    if (!shown) {
      await empty(client, [0, 1]);
      return failed('nothing to take off');
    }
    await client.containerClick(2, 0, QUICK_MOVE);
    await client.waitTicks(4);
    return { ok: true };
  } finally {
    if (client.openedContainer()) {
      client.closeContainer();
    }
  }
}

// The brewing stand: up to three `bottles` (an item kind, 'potion' for water bottles) in slots 0-2, the `ingredient`
// in slot 3, blaze powder in slot 4 when the stand has no fuel; waits the brew (20 s) and takes the bottles out.
// Resolves { ok, brewed, reason? }.
export async function brew(player, ingredient, options = {}) {
  const client = player.client;
  const bottles = options.bottles ?? 'potion';
  if (countOf(player, ingredient) === 0) {
    return failed('no ' + ingredient, { missing: [{ items: [ingredient], count: 1 }] });
  }
  if (countOf(player, bottles) === 0) {
    return failed('no ' + bottles, { missing: [{ items: [bottles], count: 1 }] });
  }
  const menu = await open(player, ['brewing_stand'], options);
  if (menu === null || menu.kind !== 'brewing_stand') {
    return failed('no brewing stand');
  }
  try {
    let placed = 0;
    for (const slot of [0, 1, 2]) {
      if (!currentMenu(client).slots[slot]) {
        placed += await fill(client, bottles, slot, 1);
      }
    }
    if ((client.openedContainer()?.properties().fuel ?? 0) === 0 && !currentMenu(client).slots[4]) {
      if (countOf(player, 'blaze_powder') === 0) {
        await empty(client, [0, 1, 2]);
        return failed('no fuel', { missing: [{ items: ['blaze_powder'], count: 1 }] });
      }
      await fill(client, 'blaze_powder', 4, 1);
    }
    await fill(client, ingredient, 3, 1);
    // A brew takes 400 ticks; brewTime counts down from 400 while it runs.
    await waitUntil(client, () => (client.openedContainer()?.properties().brewTime ?? 0) > 0, 40);
    const finished = await waitUntil(client, () => (client.openedContainer()?.properties().brewTime ?? 0) === 0, 480);
    await empty(client, [0, 1, 2]);
    return finished ? { ok: true, brewed: placed } : failed('the brew did not finish', { brewed: 0 });
  } finally {
    if (client.openedContainer()) {
      client.closeContainer();
    }
  }
}

// The smithing table: a template, the armour or tool to change, and the material (a trim's colour, or netherite);
// the result taken. Resolves { ok, reason? }.
export async function smith(player, template, base, addition, options = {}) {
  const client = player.client;
  for (const item of [template, base, addition]) {
    if (countOf(player, item) === 0) {
      return failed('no ' + item, { missing: [{ items: [item], count: 1 }] });
    }
  }
  const menu = await open(player, ['smithing_table'], options);
  if (menu === null || menu.kind !== 'smithing') {
    return failed('no smithing table');
  }
  try {
    await fill(client, template, 0, 1);
    await fill(client, base, 1, 1);
    await fill(client, addition, 2, 1);
    const shown = await waitUntil(client, () => Boolean(currentMenu(client).slots[3]), 30);
    if (!shown) {
      await empty(client, [0, 1, 2]);
      return failed('nothing to make');
    }
    await client.containerClick(3, 0, QUICK_MOVE);
    await client.waitTicks(4);
    await empty(client, [0, 1, 2]);
    return { ok: true };
  } finally {
    if (client.openedContainer()) {
      client.closeContainer();
    }
  }
}
