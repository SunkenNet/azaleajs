// Bed: a bed at home, inside the shelter when there is one (its far two cells), made from wool and planks when it has
// none. Any colour does: three wool of one colour make that colour's bed, so it takes the sheep it finds (a sheep
// drops wool of its own colour) and makes the bed of the colour it has three of; shears, when it has them, take the
// wool and leave the sheep.
import { Goal, obtain, carried, huntDown, explore } from 'azaleajs:goals';
import { registry } from 'azaleajs:registry';
import { placeFromInventory, pickPrey, collectDrops } from 'azaleajs:skills';
import { Vec3 } from 'azaleajs:vec3';

function bedCarried(ctx) {
  const beds = registry().tag('beds') ?? ['white_bed'];
  return beds.find((bed) => carried(ctx, bed) > 0) ?? null;
}

const COLOURS = ['white', 'orange', 'magenta', 'light_blue', 'yellow', 'lime', 'pink', 'gray', 'light_gray', 'cyan', 'purple',
  'blue', 'brown', 'green', 'red', 'black'];

// The colour of wool it has most of, with how many: { colour, count } (white and 0 when it has none).
export function woolColour(have) {
  let best = { colour: 'white', count: 0 };
  for (const colour of COLOURS) {
    const count = have(colour + '_wool');
    if (count > best.count) {
      best = { colour, count };
    }
  }
  return best;
}

export class Bed extends Goal {
  static id = 'bed';
  static facet = 'story';
  static description = 'places a bed at home, in its shelter when it has one';
  // `item`: a bed of one colour only; null takes the colour it has the wool for.
  static defaults = { item: null, sheep: 6 };

  done(ctx) {
    const bed = ctx.progress.bed;
    if (!bed) {
      return false;
    }
    const block = ctx.player.blockAt(bed);
    return block === null || /_bed$/.test(block.kind);
  }

  // Three wool of one colour: sheared when it has shears, else from the sheep it kills (up to `sheep` of them).
  async gatherWool(ctx) {
    let tries = 0;
    while (woolColour((kind) => carried(ctx, kind)).count < 3 && !ctx.stopping && tries < this.params.sheep) {
      tries++;
      if (carried(ctx, 'shears') > 0) {
        const sheep = pickPrey(ctx.player, (entity) => entity.kind === 'sheep', 32);
        if (sheep !== null && (await this.shear(ctx, sheep))) {
          continue;
        }
      }
      const result = await huntDown(ctx, (entity) => entity.kind === 'sheep', { kills: 1, tries: 2, maxDistance: 48 });
      if (!result.ok) {
        if (result.reason === 'none in sight') {
          const leg = await explore(ctx, { purpose: 'sheep' });
          if (!leg.ok) {
            return { ok: false, reason: 'no sheep: ' + leg.reason };
          }
          continue;
        }
        return result;
      }
    }
    if (ctx.stopping) {
      return { ok: false, reason: 'stopped' };
    }
    return woolColour((kind) => carried(ctx, kind)).count >= 3 ? { ok: true } : { ok: false, reason: 'not three wool of a colour' };
  }

  // Shears a sheep: up to it, shears in hand, a right click; the wool it drops picked up.
  async shear(ctx, sheep) {
    const player = ctx.player;
    const before = woolColour((kind) => carried(ctx, kind)).count;
    await player.goto(sheep.position, 2, 15000);
    if (ctx.stopping || player.distanceTo(sheep.position) > 3.5) {
      return false;
    }
    await player.client.equip('shears');
    await player.useEntity(sheep);
    await collectDrops(player, sheep.position, { radius: 4, timeoutMillis: 3000 });
    const gained = woolColour((kind) => carried(ctx, kind)).count > before;
    if (gained) {
      ctx.count('sheared');
    }
    return gained;
  }

  async run(ctx) {
    const player = ctx.player;
    let bed = bedCarried(ctx);
    if (bed === null) {
      let item = this.params.item;
      if (item === null) {
        const wool = await this.gatherWool(ctx);
        if (!wool.ok) {
          return wool;
        }
        item = woolColour((kind) => carried(ctx, kind)).colour + '_bed';
      }
      const result = await obtain(ctx, item, 1);
      if (!result.ok) {
        return result;
      }
      bed = bedCarried(ctx);
      if (bed === null) {
        return { ok: false, reason: 'no bed made' };
      }
    }
    const shelter = ctx.progress.shelter;
    if (shelter) {
      // From the bot's spot, facing the room: the bed's foot in the middle cell, its head in the far one.
      const a = new Vec3(shelter.position.x + 0.5, shelter.position.y, shelter.position.z + 0.5);
      await player.goto(a, 0.4, 30000);
      if (ctx.stopping) {
        return { ok: false, reason: 'stopped' };
      }
      const [x, y, z] = shelter.bed;
      await player.client.equip(bed);
      await player.lookAt(new Vec3(x + 2, y + 0.2, z + 0.5));
      await player.client.placeBlock(new Vec3(x, y - 1, z), 'up');
      await player.client.waitTicks(3);
      const placed = player.blockAt({ x, y, z });
      if (placed && /_bed$/.test(placed.kind)) {
        ctx.progress.bed = { x, y, z };
        return { ok: true };
      }
      return { ok: false, reason: 'the bed did not go down in the shelter' };
    }
    const home = ctx.progress.home;
    if (home && player.distanceTo(home) > 6) {
      await player.goto(home, 3, 60000);
    }
    const at = await placeFromInventory(player, bed);
    if (at === null) {
      return { ok: false, reason: 'nowhere to place it' };
    }
    ctx.progress.bed = { x: at.x, y: at.y, z: at.z };
    return { ok: true };
  }
}
