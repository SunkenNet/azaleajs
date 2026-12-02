// Shelter: a hut at home, built block by block: a room three long, one wide and two high (the bot's spot, then two
// for a bed) walled and roofed in whatever building blocks it carries (cobblestone, dirt, planks: 20 of them), on the
// flattest ground near home. The door is a gap of two blocks at the bot's end, closed from inside at night and dug
// open in the morning (azaleajs goal `night`).
import { Goal, obtain, bestCarried, carried } from 'azaleajs:goals';
import { placeAt, buildingBlocks } from 'azaleajs:skills';
import { Vec3 } from 'azaleajs:vec3';

const BLOCKS_NEEDED = 20;

function solid(block) {
  return block !== null && block.fullCube && !block.liquid;
}

function open(block) {
  return block !== null && !block.liquid && (block.isAir() || block.shape === 'empty');
}

// The cells of a shelter whose room starts at `a` (the bot's spot) and runs three blocks east.
export function shelterPlan(a) {
  const { x, y, z } = a;
  const lower = [[x - 1, y, z], [x + 3, y, z]];
  for (let dx = 0; dx < 3; dx++) {
    lower.push([x + dx, y, z - 1], [x + dx, y, z + 1]);
  }
  const upper = lower.map(([cx, , cz]) => [cx, y + 1, cz]);
  // The rim block over the door end first: the roof is placed against it, one along from the next.
  const roof = [[x - 1, y + 2, z], [x, y + 2, z], [x + 1, y + 2, z], [x + 2, y + 2, z]];
  const room = [[x, y, z], [x + 1, y, z], [x + 2, y, z]];
  const floor = [[x - 1, y - 1, z], [x + 3, y - 1, z], ...room.map(([cx, , cz]) => [cx, y - 1, cz]),
    ...room.flatMap(([cx, , cz]) => [[cx, y - 1, cz - 1], [cx, y - 1, cz + 1]])];
  return { room, floor, walls: [...lower, ...upper, ...roof], door: [[x - 1, y, z], [x - 1, y + 1, z]], bed: [x + 1, y, z] };
}

export class Shelter extends Goal {
  static id = 'shelter';
  static facet = 'story';
  static description = 'builds a walled, roofed hut (three by one, two high) at home';
  static defaults = { searchRadius: 8 };

  done(ctx) {
    const shelter = ctx.progress.shelter;
    if (!shelter) {
      return false;
    }
    // Still standing: the roof's last block and a wall's.
    const plan = shelterPlan(shelter.position);
    const probe = [plan.walls[plan.walls.length - 1], plan.walls[3]];
    return probe.every(([x, y, z]) => {
      const block = ctx.player.blockAt({ x, y, z });
      return block === null || solid(block);
    });
  }

  // A spot near home where the room's floor is solid and the room and walls are open or solid already.
  findSite(ctx) {
    const player = ctx.player;
    const home = ctx.progress.home ?? player.position();
    const radius = this.params.searchRadius;
    let best = null;
    for (let ring = 0; ring <= radius && best === null; ring++) {
      for (let dx = -ring; dx <= ring && best === null; dx++) {
        for (let dz = -ring; dz <= ring && best === null; dz++) {
          if (Math.max(Math.abs(dx), Math.abs(dz)) !== ring) {
            continue;
          }
          for (const dy of [0, 1, -1, 2, -2]) {
            const a = new Vec3(Math.floor(home.x) + dx, Math.floor(home.y) + dy, Math.floor(home.z) + dz);
            if (this.siteOk(player, a)) {
              best = a;
              break;
            }
          }
        }
      }
    }
    return best;
  }

  siteOk(player, a) {
    const plan = shelterPlan(a);
    for (const [x, y, z] of plan.floor) {
      if (!solid(player.blockAt({ x, y, z }))) {
        return false;
      }
    }
    for (const [x, y, z] of plan.room) {
      if (!open(player.blockAt({ x, y, z })) || !open(player.blockAt({ x, y: y + 1, z }))) {
        return false;
      }
    }
    for (const [x, y, z] of plan.walls) {
      const block = player.blockAt({ x, y, z });
      if (block === null || !(open(block) || solid(block))) {
        return false;
      }
    }
    return true;
  }

  async run(ctx) {
    const player = ctx.player;
    const short = BLOCKS_NEEDED - buildingBlocks(player);
    if (short > 0) {
      const material = bestCarried(ctx, 'tool', 'pickaxe') ? 'cobblestone' : 'dirt';
      const result = await obtain(ctx, material, carried(ctx, material) + short);
      if (!result.ok && buildingBlocks(player) < BLOCKS_NEEDED) {
        return result;
      }
    }
    const home = ctx.progress.home;
    if (home && player.distanceTo(home) > 8) {
      await player.goto(home, 3, 60000);
    }
    const site = ctx.progress.shelter?.position ?? this.findSite(ctx);
    if (!site) {
      return { ok: false, reason: 'no flat ground near home' };
    }
    const a = new Vec3(site.x, site.y, site.z);
    const outcome = await player.goto(a.offset(0.5, 0, 0.5), 0.4, 30000);
    if (ctx.stopping) {
      return { ok: false, reason: 'stopped' };
    }
    if (outcome !== 'arrived' && player.distanceTo(a.offset(0.5, 0, 0.5)) > 0.8) {
      return { ok: false, reason: 'could not get to the site: ' + outcome };
    }
    const plan = shelterPlan(a);
    ctx.progress.shelter = { position: { x: a.x, y: a.y, z: a.z }, door: plan.door, bed: plan.bed };
    let placed = 0;
    for (const [x, y, z] of plan.walls) {
      if (ctx.stopping) {
        return { ok: false, reason: 'stopped' };
      }
      const result = await placeAt(player, { x, y, z });
      if (!result.ok) {
        return { ok: false, reason: 'wall at ' + [x, y, z].join(',') + ': ' + result.reason };
      }
      placed += result.already ? 0 : 1;
    }
    ctx.count('built');
    ctx.log('shelter at ' + [a.x, a.y, a.z].join(',') + ' (' + placed + ' blocks)');
    return { ok: true };
  }
}
