// Settle: walks from where it joined to its home, a spot hashed from its name within `spread` blocks, so a crowd
// leaves spawn by itself and spreads out (no commands). Where the walk cannot get there or ends in water, it tries half
// way, then where it joined; after `tries` legs home is where it stands.
import { Goal } from 'azaleajs:goals';
import { hashedHome } from 'azaleajs:archetypes/drifter';
import { Vec3 } from 'azaleajs:vec3';

// Standing ground near the bot (rings of 6 to 24 blocks, eight headings each from `start`), or null.
export function dryGroundNear(player, start = 0) {
  const here = player.position();
  for (const distance of [6, 12, 18, 24]) {
    for (let look = 0; look < 8; look++) {
      const angle = start + (look * Math.PI) / 4;
      const ground = player.groundNear(new Vec3(here.x + Math.cos(angle) * distance, here.y, here.z + Math.sin(angle) * distance), 8);
      if (ground !== null) {
        return ground;
      }
    }
  }
  return null;
}

export class Settle extends Goal {
  static id = 'settle';
  static facet = 'story';
  static stage = 1;
  static description = 'walks to its home, a spot hashed from its name within `spread` blocks of where it joined';
  static defaults = { spread: 160, tries: 3 };

  static covers() {
    return { dimension: ['overworld'] };
  }

  done(ctx) {
    return ctx.progress.home !== null;
  }

  async run(ctx) {
    const player = ctx.player;
    const progress = ctx.progress;
    if (!progress.origin) {
      const here = player.position();
      progress.origin = { x: Math.floor(here.x), y: Math.floor(here.y), z: Math.floor(here.z) };
    }
    const offset = hashedHome(player.name, this.params.spread);
    progress.settleTries = (progress.settleTries ?? 0) + 1;
    // The hashed spot; when that is sea or out of reach, half way there; then where it joined.
    const share = progress.settleTries === 1 ? 1 : progress.settleTries === 2 ? 0.5 : 0;
    const target = { x: progress.origin.x + Math.round(offset.x * share), z: progress.origin.z + Math.round(offset.z * share) };
    const outcome = await player.gotoXZ(target.x + 0.5, target.z + 0.5, 3, 90000);
    if (ctx.stopping) {
      return { ok: false, reason: 'stopped' };
    }
    let here = player.position();
    let reach = 12;
    if (ctx.client.physics().inWater) {
      // The walk ended in water (a river, a lake shore): onto the nearest dry ground, then judge.
      const ground = dryGroundNear(player, ctx.random() * Math.PI * 2);
      if (ground !== null) {
        await player.goto(ground, 1, 20000);
        here = player.position();
        // The shore next to the spot is as good a home.
        reach = 36;
      }
    }
    const close = Math.hypot(here.x - target.x, here.z - target.z) < reach;
    const dry = !ctx.client.physics().inWater;
    if (((close || progress.settleTries >= this.params.tries) && dry) || progress.settleTries > this.params.tries + 1) {
      progress.home = new Vec3(Math.floor(here.x) + 0.5, Math.floor(here.y + 0.2), Math.floor(here.z) + 0.5);
      ctx.archetype.home = progress.home;
      if (ctx.brain) {
        ctx.brain.home = progress.home;
      }
      ctx.count(close ? 'home' : 'home-near');
      return { ok: true };
    }
    return { ok: false, reason: 'walk: ' + outcome };
  }
}
