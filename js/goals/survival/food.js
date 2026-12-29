// Food: carries at least `points` food points (raw meat counts three quarters until cooked): hunts the friendly mobs
// that drop food (by class, never by name: whatever in sight is friendly and drops something edible), cooks what it
// caught when it has a furnace and fuel. It kills up to `kills` of a herd in one go, running each down (the chase
// skill), the calm ones first. With no animals in sight it takes the cheapest food the need-tree knows a way to from
// here (bread from grown wheat, fish on a line, berries off a bush, kelp dried in the furnace, apples ...), weighed
// by what each fills. Hunger and animals in sight raise it.
import { Goal, carried, huntDown, explore, obtain, plannerWorld } from 'azaleajs:goals';
import { planObtain } from 'azaleajs:obtain';
import { smelt } from 'azaleajs:skills';
import { registry } from 'azaleajs:registry';
import { inClass } from 'azaleajs:tactics';

const BAD = /rotten_flesh|spider_eye|poisonous_potato|pufferfish|chorus_fruit/;
const COOKED = { beef: 'cooked_beef', porkchop: 'cooked_porkchop', mutton: 'cooked_mutton', chicken: 'cooked_chicken',
  rabbit: 'cooked_rabbit', cod: 'cooked_cod', salmon: 'cooked_salmon', potato: 'baked_potato' };

// Food points it carries (raw meat three quarters: it is better cooked).
export function foodPoints(ctx) {
  let points = 0;
  for (const item of ctx.player.client.inventory().playerItems()) {
    if (item.food === null || item.food === undefined || BAD.test(item.kind)) {
      continue;
    }
    points += item.food * item.count * (COOKED[item.kind] ? 0.75 : 1);
  }
  return points;
}

// The foods worth a plan of their own (what a player eats from the land when there is nothing to hunt), with how many
// to get: the need-tree costs each from here and the cheapest per point is taken.
const FORAGE = [['bread', 3], ['baked_potato', 4], ['cooked_cod', 3], ['cooked_salmon', 3], ['sweet_berries', 8], ['carrot', 6],
  ['beetroot', 8], ['dried_kelp', 12], ['apple', 3], ['melon_slice', 8], ['glow_berries', 8], ['mushroom_stew', 1], ['pumpkin_pie', 2]];

// The cheapest food plan from here: { item, count, cost } per point of food, or null when every one costs `within` or
// more a point.
export function cheapestFood(ctx, within = Infinity) {
  const world = plannerWorld(ctx);
  let best = null;
  for (const [item, count] of FORAGE) {
    const food = registry().food(item);
    if (!food) {
      continue;
    }
    const points = food.foodPoints * count;
    const least = best === null ? within : best.perPoint;
    let plan;
    try {
      plan = planObtain(item, carried(ctx, item) + count, { ...world, stations: { ...world.stations } }, least * points + 0.001);
    } catch {
      continue;
    }
    const perPoint = plan.cost / points;
    if (perPoint < least) {
      best = { item, count, cost: plan.cost, perPoint };
    }
  }
  return best;
}

function edibleDrops(kind) {
  try {
    return registry().entityDrops(kind).some((drop) => registry().food(drop.item) !== null && !BAD.test(drop.item));
  } catch {
    return false;
  }
}

export class Food extends Goal {
  static id = 'food';
  static facet = 'survival';
  static description = 'carries at least `points` food points: hunts friendly mobs that drop food, cooks the meat';
  // `forageCost`: the dearest plan per food point it takes instead of walking on to find animals.
  static defaults = { points: 24, kills: 3, forageCost: 5 };

  static covers(data) {
    return { advancement: ['husbandry/root'] };
  }

  done(ctx) {
    return foodPoints(ctx) >= this.params.points;
  }

  reachability(ctx) {
    return 1;
  }

  opportunity(perception) {
    let boost = 1;
    if (perception.food < 14) {
      boost += (14 - perception.food) / 2;
    }
    if (perception.animals.length > 0) {
      boost += 1;
    }
    return boost;
  }

  async run(ctx) {
    const player = ctx.player;
    // Cook what it caught when a furnace is near (or carried) and something burns.
    for (const [raw, cooked] of Object.entries(COOKED)) {
      const count = carried(ctx, raw);
      if (count > 0 && (ctx.progress.stations.furnace || carried(ctx, 'furnace') > 0)) {
        if (ctx.progress.stations.furnace && player.distanceTo(ctx.progress.stations.furnace) > 4) {
          await player.goto(ctx.progress.stations.furnace, 3, 60000);
        }
        const result = await smelt(player, cooked, count, {});
        if (result.ok || result.made > 0) {
          ctx.count('cooked');
          return { ok: true };
        }
      }
    }
    // A player kills what of the herd it can catch, not one animal per trip: up to `kills`, the next calm one after
    // each (the rest stand round the one that was hit).
    // Land animals: a fish is caught with a rod (a later wave), not run down in the water.
    const result = await huntDown(ctx, (entity) => inClass(entity, { class: 'friendly', without: ['swims'] }) && edibleDrops(entity.kind),
      { kills: this.params.kills, tries: 3, maxDistance: 28 });
    if (result.ok) {
      ctx.count('hunted');
      return { ok: true };
    }
    if (result.reason !== 'none in sight' && (this.state.chaseFailures = (this.state.chaseFailures ?? 0) + 1) < 2) {
      return result;
    }
    // Nothing to hunt (or nothing it can catch): the cheapest food the land gives from here.
    const forage = this.state.foraged ? null : cheapestFood(ctx, this.params.forageCost);
    if (forage !== null) {
      // Once per taking up: a forage that failed is not tried over and over.
      this.state.foraged = true;
      ctx.count('forage.' + forage.item);
      ctx.log('food from ' + forage.item + ' (cost ' + Math.round(forage.cost) + ')');
      const got = await obtain(ctx, forage.item, carried(ctx, forage.item) + forage.count, { maxSteps: 8 });
      if (got.ok) {
        ctx.count('foraged');
        return { ok: true };
      }
      if (ctx.stopping) {
        return got;
      }
    }
    return explore(ctx, { purpose: 'animals' });
  }
}
