// Farming as a player does it: a hoe on dirt or grass near water makes farmland, a seed on farmland plants it, a crop
// at its last age is broken (its drops picked up) and planted again, bone meal on a growing crop grows it.
//   import { till, plant, harvest, boneMeal, cropOf, mature, farmSpots } from 'azaleajs:skills';
//   await till(player, dirt, 'wooden_hoe');            // { ok }
//   await plant(player, farmland, 'wheat_seeds');      // { ok }
//   if (mature(player.blockAt(crop))) await harvest(player, crop);
//
// Which item plants which crop is a table (vanilla's code, not its data); how old a crop gets is read from its block
// states (one `age` property: as many states as ages).

import { registry } from 'azaleajs:registry';
import { Vec3 } from 'azaleajs:vec3';
import { useOnBlock } from 'azaleajs:skills/use';
import { collectDrops } from 'azaleajs:skills/mine';
import { equipBestTool } from 'azaleajs:skills/tools';
import { approach, countOf, failed } from 'azaleajs:skills/common';

// The item that plants each crop block, and what the crop is grown for.
export const SEEDS = {
  wheat: { seed: 'wheat_seeds', product: 'wheat' },
  carrots: { seed: 'carrot', product: 'carrot' },
  potatoes: { seed: 'potato', product: 'potato' },
  beetroots: { seed: 'beetroot_seeds', product: 'beetroot' },
  torchflower_crop: { seed: 'torchflower_seeds', product: 'torchflower' },
  pitcher_crop: { seed: 'pitcher_pod', product: 'pitcher_plant' },
  melon_stem: { seed: 'melon_seeds', product: 'melon_slice' },
  pumpkin_stem: { seed: 'pumpkin_seeds', product: 'pumpkin' },
};
// Ground a hoe turns into farmland.
const TILLABLE = new Set(['dirt', 'grass_block', 'dirt_path', 'coarse_dirt', 'rooted_dirt']);
// Water hydrates farmland this far off (on its level).
const HYDRATES = 4;

// The crop block a seed item plants, or null.
export function cropOf(seed) {
  for (const [block, entry] of Object.entries(SEEDS)) {
    if (entry.seed === seed) {
      return block;
    }
  }
  return null;
}

// The crop blocks that give an item when grown (wheat -> ['wheat']).
export function cropsFor(item) {
  return Object.keys(SEEDS).filter((block) => SEEDS[block].product === item || SEEDS[block].seed === item);
}

// The last age of a crop block (wheat 7, beetroots 3), from how many states it has; 0 when it has no ages.
export function maxAge(kind) {
  const block = registry().block(kind);
  return block ? block.maxStateId - block.minStateId : 0;
}

// Whether a crop block is at its last age.
export function mature(block) {
  if (!block || !(block.kind in SEEDS) || block.properties?.age === undefined) {
    return false;
  }
  return Number(block.properties.age) >= maxAge(block.kind);
}

export function tillable(block) {
  return Boolean(block) && TILLABLE.has(block.kind);
}

// Turns the dirt or grass at `position` into farmland with a hoe (the best it carries unless `hoe`). Resolves { ok }.
export async function till(player, position, hoe = null) {
  const tool = hoe ?? bestHoe(player);
  if (tool === null) {
    return failed('no hoe');
  }
  const block = player.blockAt(position);
  if (block?.kind === 'farmland') {
    return { ok: true, already: true };
  }
  if (!tillable(block)) {
    return failed('not tillable');
  }
  const above = player.blockAt(new Vec3(position.x, position.y + 1, position.z));
  if (above && !above.isAir()) {
    // A flower or grass on it: off first (a hoe only tills under air).
    if (above.shape !== 'empty' || !(await approach(player, above.position)) || !(await player.dig(above))) {
      return failed('covered');
    }
  }
  return useOnBlock(player, position, tool, { expect: (now) => now.kind === 'farmland' });
}

// Plants `seed` on the farmland at `position`. Resolves { ok }.
export async function plant(player, position, seed) {
  if (countOf(player, seed) === 0) {
    return failed('no ' + seed);
  }
  const crop = cropOf(seed);
  const above = new Vec3(position.x, position.y + 1, position.z);
  const there = player.blockAt(above);
  if (there && there.kind === crop) {
    return { ok: true, already: true };
  }
  return useOnBlock(player, position, seed, { watch: above, expect: (now) => now.kind === crop });
}

// Breaks the crop at `position` and picks up what it drops; plants it again from the seed when `replant`. Resolves
// { ok, replanted }.
export async function harvest(player, position, { replant = true } = {}) {
  const block = player.blockAt(position);
  if (!block || !(block.kind in SEEDS)) {
    return failed('no crop');
  }
  if (!(await approach(player, position))) {
    return failed('out of reach');
  }
  await equipBestTool(player, block);
  if (!(await player.dig(block))) {
    return failed('could not break it');
  }
  await collectDrops(player, new Vec3(position.x + 0.5, position.y + 0.5, position.z + 0.5), { radius: 3, timeoutMillis: 3000 });
  let replanted = false;
  if (replant) {
    const farmland = new Vec3(position.x, position.y - 1, position.z);
    if (player.blockAt(farmland)?.kind === 'farmland') {
      replanted = (await plant(player, farmland, SEEDS[block.kind].seed)).ok;
    }
  }
  return { ok: true, replanted };
}

// Bone meal on a growing crop (or a sapling, or grass). Resolves { ok }.
export async function boneMeal(player, position) {
  if (countOf(player, 'bone_meal') === 0) {
    return failed('no bone_meal');
  }
  return useOnBlock(player, position, 'bone_meal');
}

// The best hoe it carries, or null.
export function bestHoe(player) {
  const order = ['netherite_hoe', 'diamond_hoe', 'iron_hoe', 'copper_hoe', 'golden_hoe', 'stone_hoe', 'wooden_hoe'];
  return order.find((hoe) => countOf(player, hoe) > 0) ?? null;
}

// Ground to farm round the water at `water` (a source block): tillable blocks on the water's level within
// HYDRATES of it (the water keeps them wet), then the bank a block up (dry farmland still grows what is planted on it,
// slower), with air over them, nearest first, up to `count`. [Vec3].
export function farmSpots(player, water, count = 8) {
  const out = [];
  const positions = [];
  for (const rise of [0, 1]) {
    for (let dx = -HYDRATES; dx <= HYDRATES; dx++) {
      for (let dz = -HYDRATES; dz <= HYDRATES; dz++) {
        if (dx !== 0 || dz !== 0) {
          positions.push({ x: water.x + dx, y: water.y + rise, z: water.z + dz }, { x: water.x + dx, y: water.y + rise + 1, z: water.z + dz });
        }
      }
    }
  }
  let blocks;
  try {
    blocks = player.client._op('blocksAt', { positions });
  } catch {
    return out;
  }
  for (let index = 0; index < blocks.length; index += 2) {
    const ground = blocks[index];
    const above = blocks[index + 1];
    if (ground && (TILLABLE.has(ground.name) || ground.name === 'farmland') && above && (above.air || above.boundingBox === 'empty') && !above.liquid) {
      out.push(new Vec3(positions[index].x, positions[index].y, positions[index].z));
    }
  }
  out.sort((a, b) => (a.y - b.y) || Math.hypot(a.x - water.x, a.z - water.z) - Math.hypot(b.x - water.x, b.z - water.z));
  return out.slice(0, count);
}
