// Landmarks: the structures a player recognises when it comes upon them, by what they are built of (the blocks of the
// game's own structure templates that the land never has by itself: a desert temple's orange terracotta under
// chiseled sandstone, a ruined portal's obsidian on netherrack, a camp's straw bed) and who lives there (villagers, a
// pillager patrol), with the biome deciding the variant (a village in the desert is `village_desert`). Seen once, a
// landmark is remembered (ctx.progress.landmarks, a few) with its containers to loot, and counted as the evidence of
// the structure facet (`evidence.structure.<id>`).
//   import { recognise, biomeHere } from 'azaleajs:landmarks';
//   const found = recognise(ctx);    // [{ structure: 'desert_pyramid', position, containers }] new this time
//
// Each signature: `all` (every one of these blocks seen), or `any` with `with` (one of `any` and one of `with`),
// `mobs` (entities of these kinds, at least `count`), `biomes` (a pattern the biome there must match) and `variant`
// (the structure id from the biome). Data, not code: a script can push its own.

import { Vec3 } from 'azaleajs:vec3';

const RANGE = 48;
const KEPT = 12;

// Ids by biome for the structures that have variants.
function villageOf(biome) {
  if (/desert/.test(biome)) {
    return 'village_desert';
  }
  if (/savanna/.test(biome)) {
    return 'village_savanna';
  }
  if (/snowy/.test(biome)) {
    return 'village_snowy';
  }
  if (/taiga/.test(biome)) {
    return 'village_taiga';
  }
  return 'village_plains';
}

function portalOf(biome) {
  if (/desert/.test(biome)) {
    return 'ruined_portal_desert';
  }
  if (/jungle/.test(biome)) {
    return 'ruined_portal_jungle';
  }
  if (/ocean|beach|river/.test(biome)) {
    return 'ruined_portal_ocean';
  }
  if (/swamp/.test(biome)) {
    return 'ruined_portal_swamp';
  }
  if (/peaks|slopes|windswept|badlands|grove|stony/.test(biome)) {
    return 'ruined_portal_mountain';
  }
  return 'ruined_portal';
}

export const SIGNATURES = [
  { structure: 'village', mobs: ['villager'], count: 2, any: ['bell', 'composter', 'lectern', 'smoker', 'blast_furnace', 'cartography_table', 'fletching_table', 'loom', 'barrel', 'stonecutter', 'grindstone', 'smithing_table', 'brewing_stand'], variant: villageOf },
  { structure: 'pillager_outpost', mobs: ['pillager'], count: 2, any: ['dark_oak_fence', 'dark_oak_log', 'white_wall_banner'] },
  { structure: 'desert_pyramid', all: ['chiseled_sandstone', 'orange_terracotta'] },
  { structure: 'jungle_pyramid', any: ['chiseled_stone_bricks', 'mossy_cobblestone'], with: ['tripwire_hook', 'sticky_piston', 'dispenser'], biomes: /jungle/ },
  { structure: 'igloo', all: ['snow_block', 'white_carpet'] },
  { structure: 'swamp_hut', any: ['potted_red_mushroom', 'cauldron'], with: ['spruce_planks', 'oak_fence'], biomes: /swamp/ },
  { structure: 'ruined_portal', any: ['obsidian', 'crying_obsidian'], with: ['netherrack', 'gold_block', 'magma_block'], variant: portalOf },
  { structure: 'shipwreck', any: ['chest'], with: ['spruce_trapdoor', 'oak_trapdoor', 'dark_oak_trapdoor', 'jungle_trapdoor', 'birch_trapdoor'],
    biomes: /ocean|beach|river/, variant: (biome) => (/beach/.test(biome) ? 'shipwreck_beached' : 'shipwreck') },
  { structure: 'ocean_ruin_warm', any: ['cut_sandstone', 'chiseled_sandstone', 'suspicious_sand'], with: ['sandstone', 'sea_lantern', 'magma_block'], biomes: /warm_ocean|lukewarm_ocean/ },
  { structure: 'ocean_ruin_cold', any: ['stone_bricks', 'mossy_stone_bricks', 'cracked_stone_bricks', 'chiseled_stone_bricks'], with: ['suspicious_gravel', 'sea_lantern', 'magma_block', 'polished_granite'],
    biomes: /ocean/ },
  { structure: 'mineshaft', any: ['rail'], with: ['cobweb'], variant: (biome) => (/badlands/.test(biome) ? 'mineshaft_mesa' : 'mineshaft') },
  { structure: 'trail_ruins', any: ['suspicious_gravel', 'mud_bricks'], with: ['white_terracotta', 'red_terracotta', 'blue_terracotta', 'cyan_terracotta', 'light_gray_terracotta'] },
  { structure: 'abandoned_camp', any: ['straw_bed', 'white_wool_stairs'], with: ['campfire', 'barrel', 'dirt_path'], variant: (biome) => 'abandoned_camp_' + biome },
];
const CONTAINERS = ['chest', 'barrel', 'trapped_chest', 'oxidized_copper_chest', 'decorated_pot', 'suspicious_sand', 'suspicious_gravel'];

// The biome at the bot's feet ('plains'), or null.
export function biomeHere(player) {
  try {
    return player.client.biome();
  } catch {
    return null;
  }
}

function nearest(player, kinds) {
  try {
    const found = player.client.world().findBlocks(kinds, { maxDistance: RANGE, count: 1 });
    return found[0] ?? null;
  } catch {
    return null;
  }
}

// The landmarks it sees from here that it did not know yet; each remembered, counted and returned.
export function recognise(ctx) {
  const player = ctx.player;
  const known = ctx.progress.landmarks ?? (ctx.progress.landmarks = []);
  const out = [];
  let biome = null;
  for (const signature of SIGNATURES) {
    let at = null;
    if (signature.mobs) {
      const kinds = new Set(signature.mobs);
      const mobs = player.client.entities().filter((entity) => kinds.has(entity.kind) && entity.position.distanceTo(player.position()) < RANGE);
      if (mobs.length < (signature.count ?? 1)) {
        continue;
      }
      at = mobs[0].position.floored();
      if (signature.any && nearest(player, signature.any) === null) {
        continue;
      }
    } else if (signature.all) {
      const spots = signature.all.map((kind) => nearest(player, [kind]));
      if (spots.some((spot) => spot === null)) {
        continue;
      }
      at = spots[0];
    } else {
      const first = nearest(player, signature.any);
      if (first === null || (signature.with && nearest(player, signature.with) === null)) {
        continue;
      }
      at = first;
    }
    if (known.some((landmark) => landmark.kind === signature.structure && Math.abs(landmark.position.x - at.x) + Math.abs(landmark.position.z - at.z) < 64)) {
      continue;
    }
    if (signature.biomes || signature.variant) {
      biome = biome ?? (player.client.biomesAt([at])?.[0] ?? biomeHere(player));
      if (biome === null || (signature.biomes && !signature.biomes.test(biome))) {
        continue;
      }
    }
    const structure = signature.variant ? signature.variant(biome) : signature.structure;
    let containers = [];
    try {
      containers = player.client.world().findBlocks(CONTAINERS, { maxDistance: 24, count: 6, origin: at })
        .map((spot) => ({ x: spot.x, y: spot.y, z: spot.z, looted: false }));
    } catch {
      containers = [];
    }
    const landmark = { kind: signature.structure, structure, position: { x: at.x, y: at.y, z: at.z }, containers, at: Date.now() };
    known.push(landmark);
    if (known.length > KEPT) {
      known.shift();
    }
    ctx.count('evidence.structure.' + structure);
    ctx.shared?.increment?.('structure.' + structure);
    ctx.log?.('landmark ' + structure + ' at ' + [at.x, at.y, at.z].join(','));
    out.push(landmark);
  }
  return out;
}

// The nearest remembered landmark with a container not looted yet, or null.
export function lootable(ctx) {
  const here = ctx.player.position();
  let best = null;
  let bestDistance = Infinity;
  for (const landmark of ctx.progress.landmarks ?? []) {
    for (const container of landmark.containers) {
      if (container.looted) {
        continue;
      }
      const distance = here.distanceTo(new Vec3(container.x, container.y, container.z));
      if (distance < bestDistance) {
        best = { landmark, container };
        bestDistance = distance;
      }
    }
  }
  return best;
}
