// Putting items into a chest (or barrel, shulker box, any container with a grid) and taking them out.
//   import { store, withdraw } from 'azaleajs:skills';
//   await store(player, chestPosition, { cobblestone: 64, dirt: Infinity });   // { ok, moved: { cobblestone: 64, ... } }
//   await withdraw(player, chestPosition, { iron_ingot: 3 });
//   await store(player, chestPosition, (item) => item.kind.endsWith('_log'));  // every stack it matches
//
// Whole stacks go by shift-click; part of a stack is picked up, right-clicked in one at a time, and the rest put back.

import { currentMenu, moveItems, openAt, failed, QUICK_MOVE } from 'azaleajs:skills/common';
import { classesNow, classOf, tierOf, CLASS } from 'azaleajs:classes';

// The wanted counts: { kind: count } as given, a list of kinds (all of each), or a predicate (all of every stack it
// accepts) applied to the stacks in [start, end).
function wanted(items, menu, start, end) {
  if (typeof items === 'function') {
    const out = {};
    for (let slot = start; slot < end; slot++) {
      const item = menu.slots[slot];
      if (item && items(item)) {
        out[item.kind] = Infinity;
      }
    }
    return out;
  }
  if (Array.isArray(items)) {
    return Object.fromEntries(items.map((kind) => [String(kind).replace(/^minecraft:/, ''), Infinity]));
  }
  return Object.fromEntries(Object.entries(items).map(([kind, count]) => [kind.replace(/^minecraft:/, ''), count]));
}

// A slot in [start, end) that takes more of `kind`: a stack of it with room, else an empty one; or null.
function roomFor(menu, kind, start, end) {
  let empty = null;
  for (let slot = start; slot < end; slot++) {
    const item = menu.slots[slot];
    if (item && item.kind === kind && item.count < item.maxStackSize) {
      return slot;
    }
    if (!item && empty === null) {
      empty = slot;
    }
  }
  return empty;
}

// Moves the wanted items from slots [fromStart, fromEnd) to [toStart, toEnd) of the open menu; resolves
// { kind: moved }.
async function transfer(client, items, fromStart, fromEnd, toStart, toEnd) {
  const moved = {};
  for (const [kind, count] of Object.entries(wanted(items, currentMenu(client), fromStart, fromEnd))) {
    let left = count;
    moved[kind] = 0;
    for (let slot = fromStart; slot < fromEnd && left > 0; slot++) {
      const menu = currentMenu(client);
      const item = menu.slots[slot];
      if (!item || item.kind !== kind) {
        continue;
      }
      if (item.count <= left) {
        const before = item.count;
        await client.containerClick(slot, 0, QUICK_MOVE);
        const after = currentMenu(client).slots[slot];
        const went = before - (after && after.kind === kind ? after.count : 0);
        moved[kind] += went;
        left -= went;
        if (went < before) {
          break; // no room left
        }
        continue;
      }
      const target = roomFor(menu, kind, toStart, toEnd);
      if (target === null) {
        break;
      }
      const went = await moveItems(client, slot, target, left);
      moved[kind] += went;
      left -= went;
    }
  }
  return moved;
}

function settle(moved, items) {
  const asked = typeof items === 'function' || Array.isArray(items) ? null : items;
  const short = {};
  if (asked) {
    for (const [kind, count] of Object.entries(asked)) {
      const done = moved[kind.replace(/^minecraft:/, '')] ?? 0;
      if (Number.isFinite(count) && done < count) {
        short[kind] = count - done;
      }
    }
  }
  return Object.keys(short).length === 0 ? { ok: true, moved } : failed('not all of it', { moved, short });
}

// Puts items from the player's inventory into the container at `position`.
export async function store(player, position, items) {
  const menu = await openAt(player, position);
  if (menu === null) {
    return failed('could not open it', { moved: {} });
  }
  try {
    return settle(await transfer(player.client, items, menu.playerStart, menu.playerEnd, 0, menu.playerStart), items);
  } finally {
    player.client.closeContainer();
  }
}

// Takes items from the container at `position` into the player's inventory.
export async function withdraw(player, position, items) {
  const menu = await openAt(player, position);
  if (menu === null) {
    return failed('could not open it', { moved: {} });
  }
  try {
    return settle(await transfer(player.client, items, 0, menu.playerStart, menu.playerStart, menu.playerEnd), items);
  } finally {
    player.client.closeContainer();
  }
}

// What the container at `position` holds: { kind: count }, or null when it would not open.
export async function contents(player, position) {
  const menu = await openAt(player, position);
  if (menu === null) {
    return null;
  }
  const out = {};
  for (const item of menu.containerItems()) {
    out[item.kind] = (out[item.kind] ?? 0) + item.count;
  }
  player.client.closeContainer();
  return out;
}

// What an item is worth to a player who finds it in a chest, by its class and tier (azaleajs:classes): treasure most,
// then gear by material, food, the materials goals are made of; plain blocks least.
export function worthOf(kind) {
  const table = classesNow();
  if (table === null) {
    return 1;
  }
  const record = table.itemRecord(kind);
  const tier = tierOf(record);
  switch (classOf(record)) {
    case CLASS.item.treasure:
      return 6 + tier;
    case CLASS.item.tool:
    case CLASS.item.weapon:
    case CLASS.item.armour:
      return 2 + tier * 2;
    case CLASS.item.food:
    case CLASS.item.potion:
    case CLASS.item.utility:
      return 3 + Math.min(tier, 4);
    case CLASS.item.material:
    case CLASS.item.fuel:
    case CLASS.item.ammo:
      return 1 + tier;
    default:
      return 0;
  }
}

// Takes from the container at `position` everything worth `minWorth` or more (worthOf). Resolves { ok, moved, seen
// (what it held: { kind: count }) }.
export async function loot(player, position, { minWorth = 3 } = {}) {
  const menu = await openAt(player, position);
  if (menu === null) {
    return failed('could not open it', { moved: {}, seen: {} });
  }
  try {
    const seen = {};
    for (const item of menu.containerItems()) {
      seen[item.kind] = (seen[item.kind] ?? 0) + item.count;
    }
    const moved = await transfer(player.client, (item) => worthOf(item.kind) >= minWorth, 0, menu.playerStart, menu.playerStart, menu.playerEnd);
    return { ok: true, moved, seen };
  } finally {
    player.client.closeContainer();
  }
}
