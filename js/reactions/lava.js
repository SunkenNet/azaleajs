// Lava: in it, beside the feet, under a drop it is about to fall into, or breaking through where it digs. The bot
// stops digging and walking and gets away from the nearest lava (out of it, jumping, when it is in). Lava beside it
// that it did not get away from (walled in, or its goal walked it back) is covered with a block, as a player does;
// lava that stays beside a bot that is not moving toward it is let be for a while, not fled from three times a second.
import { Reaction, runFrom } from 'azaleajs:reactions';
import { native } from 'azaleajs:runtime';
import { HAZARD } from 'azaleajs:senses';
import { Vec3 } from 'azaleajs:vec3';
import { placeAt, buildingBlocks } from 'azaleajs:skills/build';

const lavaStates = new Map();
// Fired again this soon from about the same spot (not in lava) is the same lava: cover it.
const AGAIN_MILLIS = 20000;
// Lava beside it that it could neither get away from nor cover is let be this long (unless it is in it).
const LET_BE_MILLIS = 15000;

function isLava(stateId) {
  let lava = lavaStates.get(stateId);
  if (lava === undefined) {
    try {
      lava = JSON.parse(native.stateInfo(stateId))?.name === 'lava';
    } catch {
      lava = false;
    }
    lavaStates.set(stateId, lava);
  }
  return lava;
}

// The lava cells round the feet a block could cover: beside the body and one down beside it.
function lavaAround(player) {
  const feet = player.position().floored();
  const cells = [];
  for (const dy of [-1, 0, 1]) {
    for (const [dx, dz] of [[1, 0], [-1, 0], [0, 1], [0, -1], [1, 1], [1, -1], [-1, 1], [-1, -1]]) {
      cells.push(feet.offset(dx, dy, dz));
    }
  }
  let blocks;
  try {
    blocks = player.client._op('blocksAt', { positions: cells });
  } catch {
    return [];
  }
  return cells.filter((_, index) => blocks[index]?.name === 'lava');
}

export class Lava extends Reaction {
  static id = 'lava';
  static description = 'gets out of lava and away from lava beside it or breaking through; covers lava it stays beside';
  static defaults = { breakthroughRange: 3, runMillis: 900 };
  static events = ['blockUpdate'];

  trigger(perception, event) {
    if (perception.inLava) {
      return 1;
    }
    if (event && event.name === 'blockUpdate' && perception.position) {
      const at = event.data.position;
      const here = perception.position;
      if (Math.abs(at.x - here.x) <= this.options.breakthroughRange && Math.abs(at.y - here.y) <= 3
        && Math.abs(at.z - here.z) <= this.options.breakthroughRange && isLava(event.data.stateId)) {
        this.breakthrough = new Vec3(at.x + 0.5, at.y, at.z + 0.5);
        return 0.9;
      }
    }
    if (Date.now() < (this.letBeUntil ?? 0) && this.letBeAt && perception.position
      && Math.abs(perception.position.x - this.letBeAt.x) + Math.abs(perception.position.z - this.letBeAt.z) < 2) {
      return 0;
    }
    if (perception.hazards & HAZARD.LAVA_NEAR) {
      return 0.8;
    }
    if (perception.hazards & HAZARD.LAVA_BELOW) {
      return 0.75;
    }
    return 0;
  }

  armed(perception) {
    return perception.inLava || (perception.hazards & (HAZARD.LAVA_NEAR | HAZARD.LAVA_CLOSE)) !== 0;
  }

  async run(ctx) {
    const client = ctx.client;
    const player = ctx.player;
    try {
      client.stopMining?.();
    } catch {
      // not digging
    }
    const here = player.position();
    const inLava = Boolean(ctx.perception?.inLava);
    // The same lava again, from about where it stood last time: it did not get away, so it covers it.
    const again = !inLava && this.lastAt && here.distanceTo(this.lastAt) < 2 && Date.now() - (this.lastTime ?? 0) < AGAIN_MILLIS;
    this.lastAt = here;
    this.lastTime = Date.now();
    if (again) {
      if (await this.cover(ctx)) {
        ctx.count('covered');
        return;
      }
      // Nothing to cover it with, or nowhere to put it: let it be for a while (it is beside the bot, not under it).
      this.letBeUntil = Date.now() + LET_BE_MILLIS;
      this.letBeAt = here;
      ctx.count('let-be');
      return;
    }
    const hazard = ctx.perception.nearestHazard;
    let source = this.breakthrough ?? null;
    this.breakthrough = null;
    if (source === null && hazard && hazard.tier >= 9) {
      source = new Vec3(hazard.x + 0.5, hazard.y, hazard.z + 0.5);
    }
    if (source === null) {
      // In lava with none seen: back the way it was facing.
      const view = client.viewVector();
      source = new Vec3(here.x + view.x, here.y, here.z + view.z);
    }
    client.setJumping?.(true);
    await runFrom(player, source, this.options.runMillis, true);
    client.setJumping?.(false);
  }

  // Puts a building block on each lava cell round its feet. Resolves whether it covered any.
  async cover(ctx) {
    const player = ctx.player;
    if (buildingBlocks(player) === 0) {
      return false;
    }
    let covered = 0;
    for (const cell of lavaAround(player).slice(0, 4)) {
      if (ctx.stopping) {
        break;
      }
      const result = await placeAt(player, cell, { replaceLiquid: true });
      if (result.ok) {
        covered++;
      }
    }
    return covered > 0;
  }
}
