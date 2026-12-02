// Recover: after a death, back to where it died for its things while they still lie there (vanilla keeps dropped
// items five minutes), unless what killed it is still there: not into lava, fire, the void or deep water, not far
// off; at night only when it died near and not to a mob (the mob is still there in the dark). A creeper's blast or a
// fall leaves the things where the bot lay. The death point comes from Pursuit (`progress.deathPoint`).
import { Goal } from 'azaleajs:goals';
import { collectDrops } from 'azaleajs:skills';
import { Vec3 } from 'azaleajs:vec3';
import { isNightTime } from 'azaleajs:goals/survival/night';

// Dropped items last 6000 ticks; it needs time to walk there and pick them up.
const ITEMS_LAST_MILLIS = 4.5 * 60 * 1000;
const UNSAFE = /lava|burn|flames|fire|drown|void|world/;
const BY_A_MOB = /slain|killed|shot|by [A-Z]/;
// At night it goes back only this near.
const NIGHT_RANGE = 48;

export class Recover extends Goal {
  static id = 'recover';
  static facet = 'survival';
  static description = 'goes back to where it died for its things while they still lie there';
  static defaults = { maxDistance: 400 };

  // Whether there is a death point worth going back to.
  pending(ctx) {
    const point = ctx.progress.deathPoint;
    if (!point || Date.now() - point.at > ITEMS_LAST_MILLIS || UNSAFE.test(point.message ?? '')) {
      return false;
    }
    const distance = ctx.player.distanceTo(point);
    if (distance >= this.params.maxDistance) {
      return false;
    }
    return !isNightTime(ctx.client.time.dayTime) || (distance < NIGHT_RANGE && !BY_A_MOB.test(point.message ?? ''));
  }

  done(ctx) {
    return !this.pending(ctx);
  }

  reachability(ctx) {
    return this.pending(ctx) ? 1 : 0;
  }

  // Everything it had is there: nothing else comes close.
  opportunity() {
    return 30;
  }

  async run(ctx) {
    const point = ctx.progress.deathPoint;
    const at = new Vec3(point.x, point.y, point.z);
    ctx.count('recover.went');
    const outcome = await ctx.player.goto(at, 2, 90000);
    if (ctx.stopping) {
      return { ok: false, reason: 'stopped' };
    }
    ctx.progress.deathPoint = null;
    if (outcome !== 'arrived' && ctx.player.distanceTo(at) > 6) {
      return { ok: false, reason: 'could not get back: ' + outcome };
    }
    const walked = await collectDrops(ctx.player, at, { radius: 8, timeoutMillis: 15000 });
    if (walked > 0) {
      ctx.count('recover.picked');
    }
    return { ok: true };
  }
}
