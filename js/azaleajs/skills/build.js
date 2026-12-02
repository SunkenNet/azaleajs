// Building block by block, as a player does: each block placed against a solid neighbour (the floor, a wall already
// standing), never where the bot's own body is.
//   import { placeAt, buildingBlocks } from 'azaleajs:skills';
//   await placeAt(player, { x: 10, y: 64, z: 3 });        // with any building block it carries

import { Vec3 } from 'azaleajs:vec3';
import { counts, inReach, overlapsBody, failed, clickable } from 'azaleajs:skills/common';

// Blocks a shelter is made of, commonest first.
export const BUILDING_BLOCKS = ['cobblestone', 'dirt', 'cobbled_deepslate', 'stone', 'andesite', 'diorite', 'granite', 'tuff',
  'sandstone', 'oak_planks', 'spruce_planks', 'birch_planks', 'jungle_planks', 'acacia_planks', 'dark_oak_planks',
  'mangrove_planks', 'cherry_planks', 'pale_oak_planks', 'netherrack', 'mud_bricks', 'coarse_dirt'];

// How many building blocks it carries.
export function buildingBlocks(player) {
  const have = counts(player);
  let total = 0;
  for (const kind of BUILDING_BLOCKS) {
    total += have.get(kind) ?? 0;
  }
  return total;
}

// [face of the neighbour that touches the target, offset from target to neighbour]: the floor first.
const NEIGHBOURS = [['up', 0, -1, 0], ['east', -1, 0, 0], ['west', 1, 0, 0], ['south', 0, 0, -1], ['north', 0, 0, 1], ['down', 0, 1, 0]];

function solid(block) {
  return block !== null && block.fullCube && !block.liquid;
}

function open(block) {
  return block !== null && !block.liquid && (block.isAir() || block.shape === 'empty');
}

// Places a building block (or `kind`) at `target`. Resolves { ok, reason? }; ok when a solid block is there already.
// With `replaceLiquid` the cell may hold water or lava (a block covers it, as a player plugs a lava pool).
export async function placeAt(player, target, { kind = null, replaceLiquid = false } = {}) {
  const cell = new Vec3(Math.floor(target.x), Math.floor(target.y), Math.floor(target.z));
  const here = player.blockAt(cell);
  if (solid(here)) {
    return { ok: true, already: true };
  }
  if (!open(here) && !(replaceLiquid && here !== null && here.liquid)) {
    return failed('occupied');
  }
  if (overlapsBody(player, cell)) {
    return failed('the bot is in the way');
  }
  const have = counts(player);
  const material = kind ?? BUILDING_BLOCKS.find((name) => (have.get(name) ?? 0) > 0);
  if (!material || (have.get(material) ?? 0) === 0) {
    return failed('no blocks', { missing: [{ items: BUILDING_BLOCKS, count: 1 }] });
  }
  for (const [face, dx, dy, dz] of NEIGHBOURS) {
    const against = player.blockAt(cell.offset(dx, dy, dz));
    if (!solid(against) || clickable(against) || !inReach(player, against.position)) {
      continue;
    }
    if (player.client.openedContainer()) {
      player.client.closeContainer();
    }
    if (player.heldItem() !== material) {
      await player.client.equip(material);
    }
    await player.client.placeBlock(against.position, face);
    await player.client.waitTicks(2);
    if (solid(player.blockAt(cell))) {
      return { ok: true };
    }
  }
  return failed('nothing to place it against');
}
