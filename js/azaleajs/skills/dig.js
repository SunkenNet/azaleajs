// Digging the way a player does underground: a staircase down (never straight down) or a tunnel two high, a block at
// a time, with the best tool in hand. Before each block it looks at what is round it: lava or water next to a block
// it is about to open ends that direction (the bot turns), and a missing floor is bridged with a block it carries (or
// ends that direction). What it digs drops at its feet and is picked up as it steps on.
//   import { digStairs, tunnel } from 'azaleajs:skills';
//   await digStairs(player, { toY: 16, steps: 40 });                  // down to y 16 (or 40 steps)
//   await tunnel(player, { length: 32, until: () => found() });        // 32 blocks on, or until found() says so
//
// Both resolve { ok, dug, steps, reason? } ('hazard', 'no floor', 'no tool', 'blocked', 'stopped'; with `closed`,
// 'opening' and its `cell` when the way ahead is open already: a cave the dig would let in).

import { Vec3 } from 'azaleajs:vec3';
import { RadiusGoal } from 'azaleajs:client';
import { equipBestTool, canHarvest } from 'azaleajs:skills/tools';
import { failed } from 'azaleajs:skills/common';
import { placeAt, buildingBlocks } from 'azaleajs:skills/build';

// Headings: +x, +z, -x, -z.
const HEADINGS = [[1, 0], [0, 1], [-1, 0], [0, -1]];
const DANGEROUS = new Set(['lava', 'water', 'bubble_column', 'fire', 'soul_fire', 'powder_snow']);
const FALLS = new Set(['sand', 'red_sand', 'gravel', 'suspicious_sand', 'suspicious_gravel']);

function blocksAt(player, positions) {
  try {
    return player.client._op('blocksAt', { positions: positions.map((p) => ({ x: p.x, y: p.y, z: p.z })) });
  } catch {
    return positions.map(() => null);
  }
}

// Whether opening `cell` lets lava or water in: any face neighbour of it (other than the bot's side) is a liquid or
// fire, or the block above it falls.
function opensHazard(player, cell) {
  const around = [cell.offset(1, 0, 0), cell.offset(-1, 0, 0), cell.offset(0, 1, 0), cell.offset(0, -1, 0), cell.offset(0, 0, 1), cell.offset(0, 0, -1)];
  const blocks = blocksAt(player, around);
  for (let index = 0; index < blocks.length; index++) {
    const block = blocks[index];
    if (block && DANGEROUS.has(block.name)) {
      return block.name;
    }
  }
  return null;
}

// Whether the column over `cell` is open to the sky (nothing solid in the 24 above it).
function skyAbove(player, cell) {
  const positions = [];
  for (let dy = 1; dy <= 24; dy++) {
    positions.push({ x: cell.x, y: cell.y + dy, z: cell.z });
  }
  const blocks = blocksAt(player, positions);
  return blocks.every((block) => block === null || block.air || (block.boundingBox === 'empty' && !block.liquid));
}

// Digs one block when it is not open already. Resolves true when it is open now. With `force`, a block that wants a
// tool it lacks is dug all the same (slowly, for nothing), as a player with a broken pickaxe digs out of a hole.
async function clear(player, cell, force = false) {
  const block = player.blockAt(cell);
  if (block === null) {
    return false;
  }
  if (block.isAir() || block.shape === 'empty') {
    return !block.liquid;
  }
  if (block.liquid || DANGEROUS.has(block.kind) || !block.diggable || block.hardness < 0) {
    return false;
  }
  if (block.requiresTool && !canHarvest(player, block) && !force) {
    // It would break, but slowly and for nothing: a player goes round it.
    return false;
  }
  await equipBestTool(player, block);
  const fresh = player.blockAt(cell);
  if (!fresh || !(await player.dig(fresh))) {
    return false;
  }
  // Sand or gravel falling into the gap: dig until it stays open (a few at most).
  for (let index = 0; index < 4; index++) {
    await player.client.waitTicks(4);
    const now = player.blockAt(cell);
    if (!now || now.isAir() || now.shape === 'empty') {
      return true;
    }
    if (!FALLS.has(now.kind) || !(await player.dig(now))) {
      return false;
    }
  }
  return true;
}

async function stepTo(player, cell) {
  const goal = new RadiusGoal(new Vec3(cell.x + 0.5, cell.y, cell.z + 0.5), 0.4);
  const outcome = await player.walk(goal, 4000);
  return outcome === 'arrived';
}

function feet(player) {
  const p = player.position();
  return new Vec3(Math.floor(p.x), Math.floor(p.y + 0.2), Math.floor(p.z));
}

// Picks a heading whose next cells are not hazards, starting from `prefer` (an index into HEADINGS).
function heading(player, prefer, down) {
  for (let turn = 0; turn < 4; turn++) {
    const index = (prefer + turn) % 4;
    const [dx, dz] = HEADINGS[index];
    const here = feet(player);
    const rise = down === 'up' ? 1 : down ? -1 : 0;
    const next = here.offset(dx, rise, dz);
    const cells = rise !== 0 ? [next.offset(0, 2, 0), next.offset(0, 1, 0), next] : [next, next.offset(0, 1, 0)];
    if (cells.every((cell) => opensHazard(player, cell) === null)) {
      return index;
    }
  }
  return -1;
}

// One step of a staircase (down -1, up +1) or a tunnel (0) along HEADINGS[index]. Resolves { ok, dug, reason }.
async function step(player, index, down, force = false, closed = false) {
  const [dx, dz] = HEADINGS[index];
  const here = feet(player);
  const rise = down === 'up' ? 1 : down ? -1 : 0;
  const next = here.offset(dx, rise, dz);
  const cells = rise < 0 ? [next.offset(0, 2, 0), next.offset(0, 1, 0), next]
    : rise > 0 ? [here.offset(0, 2, 0), next.offset(0, 1, 0), next] : [next.offset(0, 1, 0), next];
  let dug = 0;
  for (const cell of cells) {
    const hazard = opensHazard(player, cell);
    if (hazard !== null) {
      return { ok: false, dug, reason: 'hazard', hazard };
    }
    const before = player.blockAt(cell);
    if (closed && cell === next && before && before.isAir() && !before.liquid && !skyAbove(player, cell)) {
      // The cell it steps into is open already, under rock: a cave (or another's tunnel) on the other side. (Its
      // head room, and anything under the sky, is no cave.)
      return { ok: false, dug, reason: 'opening', cell };
    }
    const opened = await clear(player, cell, force);
    if (!opened) {
      return { ok: false, dug, reason: 'blocked' };
    }
    if (before && !before.isAir() && before.shape !== 'empty') {
      dug++;
    }
  }
  let floor = player.blockAt(next.offset(0, -1, 0));
  if (floor && !floor.liquid && floor.shape !== 'block' && buildingBlocks(player) > 0) {
    // A gap under the next step (a cave, a ravine): a block put down to stand on, as a player bridges.
    await placeAt(player, next.offset(0, -1, 0));
    floor = player.blockAt(next.offset(0, -1, 0));
  }
  if (!floor || floor.shape !== 'block' || floor.liquid) {
    return { ok: false, dug, reason: 'no floor' };
  }
  if (!(await stepTo(player, next))) {
    return { ok: false, dug, reason: 'blocked' };
  }
  return { ok: true, dug };
}

async function walkDigging(player, options, down) {
  const stopping = options.stopping ?? (() => false);
  let index = Math.max(0, HEADINGS.findIndex(([dx, dz]) => dx === options.dx && dz === options.dz));
  if (options.dx === undefined) {
    index = Math.floor(Math.random() * 4);
  }
  const limit = options.steps ?? options.length ?? 32;
  let dug = 0;
  let steps = 0;
  let turns = 0;
  while (steps < limit && player.alive && !stopping()) {
    if (down === true && feet(player).y <= (options.toY ?? -Infinity)) {
      return { ok: true, dug, steps, reached: true };
    }
    if (down === 'up' && feet(player).y >= (options.toY ?? Infinity)) {
      return { ok: true, dug, steps, reached: true };
    }
    if (options.until && options.until()) {
      return { ok: true, dug, steps, found: true };
    }
    const chosen = heading(player, index, down);
    if (chosen < 0) {
      return failed('hazard', { dug, steps });
    }
    index = chosen;
    const result = await step(player, index, down, options.force === true, options.closed === true);
    dug += result.dug;
    if (!result.ok && result.reason === 'opening') {
      return failed('opening', { dug, steps, cell: result.cell });
    }
    if (!result.ok) {
      if (++turns > 4) {
        return failed(result.reason, { dug, steps, hazard: result.hazard ?? null });
      }
      index = (index + 1) % 4;
      continue;
    }
    turns = 0;
    steps++;
  }
  if (stopping()) {
    return failed('stopped', { dug, steps });
  }
  return { ok: steps > 0, dug, steps, reason: steps > 0 ? undefined : 'blocked' };
}

// A staircase down to `toY` (or `steps` steps). Options: toY, steps (40), dx/dz (a heading; random), until (a check
// that ends it early), stopping, force (dig what wants a tool it lacks, slowly). Needs a pickaxe for stone (it goes
// round what it cannot harvest, unless forced).
export async function digStairs(player, options = {}) {
  return walkDigging(player, { steps: 40, ...options }, true);
}

// A staircase up to `toY` (out of a hole, a cave): options as digStairs.
export async function digUp(player, options = {}) {
  return walkDigging(player, { steps: 16, ...options }, 'up');
}

// A tunnel two high, `length` blocks on (32). Options as digStairs.
export async function tunnel(player, options = {}) {
  return walkDigging(player, { length: 32, ...options }, false);
}
