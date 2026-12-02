// Golem: builds a golem as a player does, the body first and the head last: four iron blocks in a T with a carved
// pumpkin on top for an iron golem (Hired Help), two snow blocks under a carved pumpkin for a snow golem. The blocks
// come from the need-tree (iron blocks from ingots, a pumpkin carved with shears). `kind`: 'iron' or 'snow' (snow when
// it has no iron to spare).
import { Goal, obtain, carried } from 'azaleajs:goals';
import { placeAt } from 'azaleajs:skills';
import { Vec3 } from 'azaleajs:vec3';

const PLANS = {
  iron: { body: 'iron_block', count: 4, cells: [[0, 0, 0], [0, 1, 0], [-1, 1, 0], [1, 1, 0]], head: [0, 2, 0], entity: 'iron_golem' },
  snow: { body: 'snow_block', count: 2, cells: [[0, 0, 0], [0, 1, 0]], head: [0, 2, 0], entity: 'snow_golem' },
};

export class Golem extends Goal {
  static id = 'golem';
  static facet = 'village';
  static description = 'builds an iron golem (or a snow golem): the body of blocks, a carved pumpkin on top';
  static defaults = { kind: null };
  static advancement = 'adventure/summon_iron_golem';

  static covers() {
    return { advancement: ['adventure/summon_iron_golem'] };
  }

  static choose(params, ctx) {
    if (params.kind) {
      return params;
    }
    return { ...params, kind: carried(ctx, 'iron_ingot') + carried(ctx, 'iron_block') * 9 >= 36 ? 'iron' : 'snow' };
  }

  // Iron to spare for an iron golem, or snow in sight for a snow golem: otherwise not now.
  reachability(ctx) {
    if (this.params.kind === 'iron') {
      return carried(ctx, 'iron_ingot') + carried(ctx, 'iron_block') * 9 >= 36 ? 1 : 0.2;
    }
    try {
      return ctx.player.client.world().findBlocks(['snow_block', 'snow', 'powder_snow'], { maxDistance: 64, count: 1 }).length > 0
        || carried(ctx, 'snow_block') >= 2 ? 1 : 0;
    } catch {
      return 0;
    }
  }

  get label() {
    return this.id + ':' + this.params.kind;
  }

  done() {
    return Boolean(this.state.built);
  }

  async run(ctx) {
    const plan = PLANS[this.params.kind] ?? PLANS.snow;
    for (const [item, count] of [[plan.body, plan.count], ['carved_pumpkin', 1]]) {
      if (carried(ctx, item) < count) {
        const got = await obtain(ctx, item, count, { maxSteps: 40 });
        if (!got.ok) {
          return got;
        }
      }
    }
    const player = ctx.player;
    // Two blocks off on open ground, facing it along x.
    const here = player.position().floored();
    const base = new Vec3(here.x + 2, here.y, here.z);
    for (const [dx, dy, dz] of plan.cells) {
      const result = await placeAt(player, base.offset(dx, dy, dz), { kind: plan.body });
      if (!result.ok) {
        return { ok: false, reason: 'body: ' + result.reason };
      }
    }
    const before = new Set(player.client.entities().filter((entity) => entity.kind === plan.entity).map((entity) => entity.id));
    // The head turns the blocks into the golem at once: the place itself looks like it did not stay.
    const head = await placeAt(player, base.offset(...plan.head), { kind: 'carved_pumpkin' });
    await player.client.waitTicks(10);
    const golem = player.client.entities().find((entity) => entity.kind === plan.entity && !before.has(entity.id));
    if (!golem) {
      return { ok: false, reason: 'no golem came of it' + (head.ok ? '' : ': ' + head.reason) };
    }
    this.state.built = true;
    ctx.count('golem.' + this.params.kind);
    return { ok: true, finished: true };
  }
}
