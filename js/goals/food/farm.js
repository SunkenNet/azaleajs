// Farm: a field by water near home, kept as a player keeps one: the ground round the water tilled with a hoe, seeds
// planted (whatever seeds it has: wheat from the grass it cuts, carrots and potatoes, beetroot), what has grown
// harvested and planted again, bone meal on what is still growing. Up to `plots` plots; done when the field is
// planted and nothing on it is grown (a visit later finds it grown). Covers planting a seed (A Seedy Place).
import { Goal, obtain, carried, explore, grownCrops } from 'azaleajs:goals';
import { till, plant, harvest, boneMeal, farmSpots, bestHoe, liquidSource, mature, SEEDS } from 'azaleajs:skills';
import { Vec3 } from 'azaleajs:vec3';

// How far from home a field may be (water within it).
const FIELD_RANGE = 40;
// Seeds it gathers from the grass before a field when it has none.
const SEEDS_WANTED = 4;

export class Farm extends Goal {
  static id = 'farm';
  static facet = 'food';
  static description = 'tills a field by water near home, plants what seeds it has, harvests and replants what has grown';
  static defaults = { plots: 8 };
  static advancement = 'husbandry/plant_seed';

  static covers() {
    return { advancement: ['husbandry/plant_seed'] };
  }

  seeds(ctx) {
    return Object.values(SEEDS).map((entry) => entry.seed).filter((seed) => carried(ctx, seed) > 0);
  }

  field(ctx) {
    return ctx.progress.farm ?? null;
  }

  // Grown crops on its field.
  grown(ctx) {
    const field = this.field(ctx);
    if (!field) {
      return [];
    }
    return field.plots.filter((plot) => mature(ctx.player.blockAt({ x: plot.x, y: plot.y + 1, z: plot.z })));
  }

  done(ctx) {
    const field = this.field(ctx);
    if (!field || field.plots.length < Math.min(this.params.plots, field.room ?? this.params.plots)) {
      return false;
    }
    // Planted and nothing grown, or it is too far to look (it is looked at when it is home again).
    if (ctx.player.distanceTo(field.water) > 48) {
      return true;
    }
    const planted = field.plots.every((plot) => {
      const above = ctx.player.blockAt({ x: plot.x, y: plot.y + 1, z: plot.z });
      return above === null || above.kind in SEEDS;
    });
    return planted && this.grown(ctx).length === 0;
  }

  reachability(ctx) {
    return ctx.progress.home ? 1 : 0;
  }

  // Grown crops in sight: the harvest is there to take.
  opportunity(perception, ctx) {
    return this.grown(ctx).length > 0 ? 4 : 1;
  }

  async run(ctx) {
    const player = ctx.player;
    let field = this.field(ctx);
    if (!field) {
      const home = ctx.progress.home;
      if (player.distanceTo(home) > 16) {
        await player.goto(home, 3, 60000);
      }
      const water = this.fieldWater(ctx);
      if (water === null) {
        // No water near home: the walk to look for some.
        return explore(ctx, { purpose: 'water' });
      }
      field = ctx.progress.farm = { water: { x: water.x, y: water.y, z: water.z }, plots: [], room: null };
    }
    const water = new Vec3(field.water.x, field.water.y, field.water.z);
    if (player.distanceTo(water) > 12) {
      const outcome = await player.goto(water, 4, 60000);
      if (outcome !== 'arrived' && player.distanceTo(water) > 12) {
        return { ok: false, reason: 'could not get to the field: ' + outcome };
      }
    }
    if (player.blockAt(water)?.kind !== 'water') {
      // The water is gone (filled in): another field next time.
      ctx.progress.farm = null;
      return { ok: false, reason: 'the field has no water' };
    }
    // The harvest first: grown crops on the field (and any it sees near).
    for (const position of [...this.grown(ctx).map((plot) => new Vec3(plot.x, plot.y + 1, plot.z)),
      ...grownCrops(player, 'wheat', 12), ...grownCrops(player, 'carrots', 12), ...grownCrops(player, 'potatoes', 12)].slice(0, 16)) {
      if (ctx.stopping) {
        return { ok: false, reason: 'stopped' };
      }
      const result = await harvest(player, position, { replant: true });
      if (result.ok) {
        ctx.count('harvested');
      }
    }
    if (this.seeds(ctx).length === 0) {
      // Seeds from the grass round it (an eighth of the grass cut drops one).
      const got = await obtain(ctx, 'wheat_seeds', SEEDS_WANTED, { maxSteps: 12 });
      if (!got.ok && this.seeds(ctx).length === 0) {
        return got;
      }
    }
    if (bestHoe(player) === null) {
      const hoe = await obtain(ctx, 'wooden_hoe', 1, { maxSteps: 12 });
      if (!hoe.ok) {
        return hoe;
      }
    }
    if (player.distanceTo(water) > 8) {
      await player.goto(water, 3, 30000);
    }
    const spots = farmSpots(player, water, this.params.plots);
    field.room = spots.length;
    let planted = 0;
    for (const spot of spots) {
      if (ctx.stopping) {
        return { ok: false, reason: 'stopped' };
      }
      const seed = this.seeds(ctx)[0];
      if (!seed) {
        break;
      }
      const above = player.blockAt(spot.offset(0, 1, 0));
      if (above && above.kind in SEEDS) {
        this.keep(field, spot);
        continue;
      }
      const tilled = await till(player, spot);
      if (!tilled.ok) {
        continue;
      }
      const sown = await plant(player, spot, seed);
      if (sown.ok) {
        planted++;
        this.keep(field, spot);
        ctx.count('planted');
        ctx.count('evidence.farm.' + seed);
      }
    }
    // Bone meal on what grows, when it has some.
    for (const plot of field.plots) {
      if (carried(ctx, 'bone_meal') === 0 || ctx.stopping) {
        break;
      }
      const crop = new Vec3(plot.x, plot.y + 1, plot.z);
      if (!mature(player.blockAt(crop))) {
        await boneMeal(player, crop);
      }
    }
    if (planted === 0 && field.plots.length === 0) {
      // That water has no ground round it to till (a beach, a cliff pool): another next time.
      ctx.progress.farm = null;
      return { ok: false, reason: 'nowhere to plant' };
    }
    return { ok: true };
  }

  // The water near home with the most ground round it to till (a river bank, not a beach).
  fieldWater(ctx) {
    const player = ctx.player;
    let found = [];
    try {
      found = player.client.world().findBlocks(['water'], { maxDistance: FIELD_RANGE, count: 48 });
    } catch {
      return null;
    }
    let best = null;
    let bestRoom = 1;
    for (const water of found.filter((_, index) => index % 3 === 0).slice(0, 16)) {
      const above = player.blockAt(water.offset(0, 1, 0));
      if (!above || !above.isAir()) {
        continue;
      }
      const room = farmSpots(player, water, this.params.plots).length;
      if (room > bestRoom) {
        best = water;
        bestRoom = room;
      }
    }
    return best ?? liquidSource(player, 'water', FIELD_RANGE);
  }

  keep(field, spot) {
    if (!field.plots.some((plot) => plot.x === spot.x && plot.y === spot.y && plot.z === spot.z)) {
      field.plots.push({ x: spot.x, y: spot.y, z: spot.z });
      if (field.plots.length > 16) {
        field.plots.shift();
      }
    }
  }
}
