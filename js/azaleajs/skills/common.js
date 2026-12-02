// What the skills share: the menu that is open, counting and moving items in it, waiting a few game ticks for the
// server, walking into reach of a block, and finding or placing a workstation.
//   import { counts, moveItems, approach, stationNear } from 'azaleajs:skills/common';
//
// Every skill takes the bot's Player (azaleajs:player) and resolves { ok, ... }, with `reason` when it did not do it,
// so a caller (a goal) can decide what to do next without catching errors. A copy of this file in a --scripts folder's
// azaleajs/skills/ replaces it.

import { RadiusGoal, XZRadiusGoal, REACH } from 'azaleajs:client';
import { registry } from 'azaleajs:registry';
import { Vec3 } from 'azaleajs:vec3';
import { classesNow, classOf, CLASS } from 'azaleajs:classes';

// The click modes of vanilla's ContainerClick.
export const PICKUP = 0;
export const QUICK_MOVE = 1;

// The menu the server has open for the bot: a container, else the player's inventory.
export function currentMenu(client) {
  return client.openedContainer() ?? client.inventory();
}

// How many of each item kind the player carries (in the open menu's player part, which is up to date while a container
// is open): Map kind -> count.
export function counts(player) {
  const out = new Map();
  for (const item of currentMenu(player.client).playerItems()) {
    out.set(item.kind, (out.get(item.kind) ?? 0) + item.count);
  }
  return out;
}

export function countOf(player, kind) {
  return counts(player).get(kind) ?? 0;
}

// The player-part slots of the open menu holding `kind`, fullest first.
export function slotsWith(menu, kind) {
  const out = [];
  for (let slot = menu.playerStart; slot < menu.playerEnd; slot++) {
    if (menu.slots[slot]?.kind === kind) {
      out.push(slot);
    }
  }
  return out.sort((a, b) => menu.slots[b].count - menu.slots[a].count);
}

// Waits up to `ticks` game ticks for `check()` to be true; resolves whether it became true.
export async function waitUntil(client, check, ticks = 20) {
  for (let tick = 0; tick <= ticks; tick++) {
    if (check()) {
      return true;
    }
    if (!client.isAlive()) {
      return false;
    }
    await client.waitTicks(1);
  }
  return check();
}

// Puts `count` items from slot `from` into slot `to` of the open menu (which must be empty or hold the same kind):
// the whole stack with two left clicks, else picks it up, right-clicks `count` times and puts the rest back.
// Resolves how many it moved.
export async function moveItems(client, from, to, count) {
  const stack = currentMenu(client).slots[from];
  if (!stack || count <= 0) {
    return 0;
  }
  const moving = Math.min(count, stack.count);
  await client.containerClick(from, 0, PICKUP);
  if (moving === stack.count) {
    await client.containerClick(to, 0, PICKUP);
    // `to` had room for only part of it: the rest goes back
    const rest = currentMenu(client).cursor;
    if (rest) {
      await client.containerClick(from, 0, PICKUP);
      return moving - rest.count;
    }
    return moving;
  }
  for (let placed = 0; placed < moving; placed++) {
    await client.containerClick(to, 1, PICKUP);
  }
  await client.containerClick(from, 0, PICKUP);
  return moving;
}

// Spreads `perSlot` of `kind` into each of `targets` (slots of the open menu), taking from the player's stacks as one
// runs out. Resolves false when the player has too few.
export async function spread(client, kind, targets, perSlot) {
  const left = new Map(targets.map((slot) => [slot, perSlot]));
  while ([...left.values()].some((count) => count > 0)) {
    const menu = currentMenu(client);
    const [source] = slotsWith(menu, kind);
    if (source === undefined) {
      return false;
    }
    let held = menu.slots[source].count;
    await client.containerClick(source, 0, PICKUP);
    for (const [slot, count] of left) {
      let still = count;
      while (still > 0 && held > 0) {
        await client.containerClick(slot, 1, PICKUP);
        still--;
        held--;
      }
      left.set(slot, still);
    }
    if (held > 0) {
      await client.containerClick(source, 0, PICKUP);
    }
  }
  return true;
}

// Shift-clicks every filled slot in [start, end) of the open menu back into the player's part.
export async function clearSlots(client, start, end) {
  for (let slot = start; slot < end; slot++) {
    if (currentMenu(client).slots[slot]) {
      await client.containerClick(slot, 0, QUICK_MOVE);
    }
  }
}

// Whether the bot's eyes are within reach of the block's centre (as the server measures it).
export function inReach(player, position, reach = REACH) {
  return player.client.eyePosition().distanceTo(new Vec3(position.x, position.y, position.z).floored().offset(0.5, 0.5, 0.5)) <= reach - 0.25;
}

// Walks until the block is in reach (beside it; under it for a block overhead). Resolves whether it is. With
// `allowMining` the path may dig through what is in the way (azalea's path finder), as a player digs to an ore.
export async function approach(player, position, timeoutMillis = 20000, { allowMining = false } = {}) {
  const target = new Vec3(position.x, position.y, position.z).floored();
  if (inReach(player, target)) {
    return true;
  }
  const feet = player.position();
  // Just overhead (a log up the trunk): under it. Further up or anywhere else: next to it.
  const rise = target.y - feet.y;
  const goal = rise > 2 && rise <= 4 ? new XZRadiusGoal(target.x + 0.5, target.z + 0.5, 1.5) : new RadiusGoal(target.offset(0.5, 0, 0.5), 2);
  if (allowMining) {
    const until = Date.now() + timeoutMillis;
    const timer = setTimeout(() => player.client.stopPathfinding(true), timeoutMillis);
    try {
      // A goal-pursuing bot's walk ends at a search that finds no way (see Player.walkTo).
      await player.client.goto(goal, { allowMining: true, retryOnNoPath: !player.noPathMillis });
    } catch {
      // stopped or no path
    } finally {
      clearTimeout(timer);
    }
    if (Date.now() >= until) {
      return inReach(player, target);
    }
  } else {
    await player.walk(goal, timeoutMillis);
  }
  return inReach(player, target);
}

// Which of the positions have a face open to the air (a player sees them; a buried ore it does not), from one engine
// call: [bool].
export function exposed(player, positions) {
  if (positions.length === 0) {
    return [];
  }
  const around = [];
  for (const p of positions) {
    around.push({ x: p.x + 1, y: p.y, z: p.z }, { x: p.x - 1, y: p.y, z: p.z }, { x: p.x, y: p.y + 1, z: p.z },
      { x: p.x, y: p.y - 1, z: p.z }, { x: p.x, y: p.y, z: p.z + 1 }, { x: p.x, y: p.y, z: p.z - 1 });
  }
  let blocks;
  try {
    blocks = player.client._op('blocksAt', { positions: around });
  } catch {
    return positions.map(() => true);
  }
  return positions.map((_, index) => {
    for (let face = 0; face < 6; face++) {
      const block = blocks[index * 6 + face];
      // Air or a plant beside it; not water or lava (a block under water is seen, but not got at on foot).
      if (block && !block.liquid && (block.boundingBox === 'empty' || !block.fullCube)) {
        return true;
      }
    }
    return false;
  });
}

// The nearest block of these kinds (names, or '#tag' for a block tag) within `maxDistance`, as a BlockState, or null.
export function nearestOf(player, kinds, maxDistance = 32) {
  const names = blockNames(kinds);
  return names.length === 0 ? null : player.client.world().findBlock(names, { maxDistance });
}

// Block names from names and '#tags'.
export function blockNames(kinds) {
  const out = [];
  for (const kind of Array.isArray(kinds) ? kinds : [kinds]) {
    const name = String(kind).replace(/^minecraft:/, '');
    const members = name.startsWith('#') ? registry().tag(name.slice(1), 'block') ?? [] : [name];
    for (const member of members) {
      if (registry().block(member) && !out.includes(member)) {
        out.push(member);
      }
    }
  }
  return out;
}

// Whether the block cell at `spot` overlaps the player's body (its 0.6 x 1.8 box where it stands): the server refuses
// a block placed there.
export function overlapsBody(player, spot) {
  const here = player.position();
  const half = 0.3;
  return spot.x < here.x + half && spot.x + 1 > here.x - half
    && spot.z < here.z + half && spot.z + 1 > here.z - half
    && spot.y < here.y + 1.8 && spot.y + 1 > here.y;
}

// Whether a right click on this block does something of its own (a table or furnace opens, a door swings, a bed is
// slept in): a block placed against it is never placed, the click opens it instead. By class (azaleajs:classes).
export function clickable(block) {
  if (!block) {
    return false;
  }
  const table = classesNow();
  if (table !== null) {
    const cls = classOf(table.blockRecord(block.kind));
    return cls === CLASS.block.container || cls === CLASS.block.workstation || cls === CLASS.block.bed || cls === CLASS.block.door
      || cls === CLASS.block.redstone;
  }
  return /table|furnace|smoker|chest|barrel|door|gate|_bed$|anvil|loom|stonecutter|grindstone|lever|button/.test(block.kind);
}

// A spot beside the bot to put a block down: air (or a plant it replaces) with something solid under it, not where
// the bot's body is and in reach. The block to click (the one under it), or null.
export function placeSpot(player) {
  const feet = player.position().floored();
  const replaceable = (block) => block && !block.liquid && (block.isAir() || block.shape === 'empty' && registry().inTag(block.kind, 'replaceable', 'block'));
  for (const [dx, dz] of [[1, 0], [0, 1], [-1, 0], [0, -1], [1, 1], [-1, 1], [1, -1], [-1, -1], [2, 0], [0, 2], [-2, 0], [0, -2]]) {
    // Level first; a step up or down (a staircase, a slope) when that is all there is.
    for (const dy of [0, -1, 1, 2]) {
      const spot = feet.offset(dx, dy, dz);
      if (overlapsBody(player, spot)) {
        continue;
      }
      const below = player.blockAt(spot.offset(0, -1, 0));
      // Room above it too, so the block is not walled in where the bot cannot click it again.
      if (replaceable(player.blockAt(spot)) && below && below.fullCube && !below.liquid && !clickable(below)
        && inReach(player, below.position)) {
        return below;
      }
    }
  }
  return null;
}

// Puts a block of `kind` from the inventory down beside the bot (on a floor; failing that, against any wall in reach,
// as in a tunnel); resolves its position, or null.
export async function placeFromInventory(player, kind) {
  if (countOf(player, kind) === 0) {
    return null;
  }
  const below = placeSpot(player);
  if (below === null) {
    const { placeAt } = await import('azaleajs:skills/build');
    const feet = player.position().floored();
    for (const [dx, dy, dz] of [[1, 0, 0], [-1, 0, 0], [0, 0, 1], [0, 0, -1], [1, 1, 0], [-1, 1, 0], [0, 1, 1], [0, 1, -1], [0, 2, 0], [0, -1, 0]]) {
      const spot = feet.offset(dx, dy, dz);
      const result = await placeAt(player, spot, { kind });
      if (result.ok && !result.already) {
        const placed = player.blockAt(spot);
        return placed && placed.kind === kind ? spot : null;
      }
    }
    // Nowhere open (a tunnel's end, a pit): a niche dug beside its feet, the block put down in it.
    return placeInNiche(player, kind);
  }
  if (player.client.openedContainer()) {
    player.client.closeContainer();
  }
  await player.client.equip(kind);
  const placed = await player.client.placeBlock(below.position, 'up');
  if (placed && placed.kind === kind) {
    return below.position.offset(0, 1, 0);
  }
  // The server would not have it there: a niche, then.
  return placeInNiche(player, kind);
}

// Digs the block beside its feet (one with a floor under it and no liquid round it) and puts `kind` down there.
// Resolves its position, or null.
async function placeInNiche(player, kind) {
  const { equipBestTool } = await import('azaleajs:skills/tools');
  const feet = player.position().floored();
  for (const [dx, dz] of [[1, 0], [-1, 0], [0, 1], [0, -1]]) {
    const spot = feet.offset(dx, 0, dz);
    const block = player.blockAt(spot);
    const below = player.blockAt(spot.offset(0, -1, 0));
    if (!block || !below || !block.fullCube || block.liquid || !block.diggable || block.hardness < 0 || clickable(block)
      || !below.fullCube || below.liquid || clickable(below)) {
      continue;
    }
    const around = [spot.offset(1, 0, 0), spot.offset(-1, 0, 0), spot.offset(0, 0, 1), spot.offset(0, 0, -1), spot.offset(0, 1, 0)]
      .map((cell) => player.blockAt(cell));
    if (around.some((cell) => cell === null || cell.liquid)) {
      continue;
    }
    await equipBestTool(player, block);
    if (!(await player.dig(block))) {
      continue;
    }
    await player.client.waitTicks(4);
    await player.client.equip(kind).catch(() => {});
    if (player.heldItem() !== kind) {
      return null;
    }
    const placed = await player.client.placeBlock(below.position, 'up');
    if (placed && placed.kind === kind) {
      return spot;
    }
  }
  return null;
}

// A workstation of `kind` ('crafting_table', 'furnace'...) to use: `at` when given, else the nearest within
// `maxDistance` that is not in `avoid` (a Set of 'x,y,z'), else one placed from the inventory when `place`. Resolves
// its position, or null.
export async function stationNear(player, kind, { at = null, maxDistance = 24, place = true, avoid = null } = {}) {
  if (at) {
    return new Vec3(at.x, at.y, at.z).floored();
  }
  const names = blockNames(kind);
  if (names.length > 0) {
    const found = player.client.world().findBlocks(names, { maxDistance, count: 8 });
    const usable = found.find((position) => avoid === null || !avoid.has(position.x + ',' + position.y + ',' + position.z));
    if (usable) {
      return usable;
    }
  }
  return place ? placeFromInventory(player, kind) : null;
}

// Opens the container at `position` (walking into reach first); resolves the menu, or null.
export async function openAt(player, position, timeoutMillis = 5000) {
  if (!(await approach(player, position))) {
    return null;
  }
  if (player.client.openedContainer()) {
    player.client.closeContainer();
  }
  return player.client.openContainerAt(position, timeoutMillis);
}

// A skill's answer when it did not do what it was asked: `{ ok: false, reason, ...more }`.
export function failed(reason, more = {}) {
  return { ok: false, reason, ...more };
}
