// Trade: a trade made with a villager (one with a trade: not a nitwit, not a baby) or a wandering trader, the emerald
// economy as a player plays it: it sells what it carries that a merchant buys (wheat, coal, sticks, paper, raw meat,
// string, wool ...) for emeralds, or gets it first when the need-tree makes it cheaply, and buys what it can afford
// that is worth having (by item class and tier: gear, food, books, the bottle o' enchanting). The offers it saw are
// remembered (ctx.progress.trades), so the need-tree can use a trade as a source. With no merchant in sight it walks to
// a village it knows (azaleajs:landmarks), else explores for one. Covers trading with each merchant and What a Deal!
import { Goal, obtain, explore, noteOffers, plannerWorld } from 'azaleajs:goals';
import { planObtain } from 'azaleajs:obtain';
import { openTrades, trade, priceOf, canAfford, worthOf } from 'azaleajs:skills';
import { classesNow, FLAG } from 'azaleajs:classes';
import { registry } from 'azaleajs:registry';
import { Vec3 } from 'azaleajs:vec3';

// The dearest plan (cost) it makes to have something to sell.
const SELL_COST = 120;

let merchantKinds = null;

// The kinds that trade with a player in the overworld (the class flag; a piglin barters, a later wave's).
export function merchants() {
  const table = classesNow();
  if (table === null) {
    return ['villager', 'wandering_trader'];
  }
  merchantKinds = merchantKinds ?? registry().entities.map((entity) => entity.name)
    .filter((name) => (table.entityRecord(name) & FLAG.entity.trades) && name !== 'piglin');
  return merchantKinds;
}

function trades(entity) {
  return entity.alive !== false && !entity.baby && (entity.kind !== 'villager' || (entity.profession && !/^(none|nitwit)$/.test(entity.profession)));
}

export class Trade extends Goal {
  static id = 'trade';
  static facet = 'village';
  static description = 'trades with a villager or wandering trader: sells what it has for emeralds, buys what is worth having';
  static defaults = { trades: 1, legs: 6 };
  static advancement = 'adventure/trade';

  static covers() {
    return { trade: merchants(), advancement: ['adventure/trade'] };
  }

  done() {
    return (this.state.made ?? 0) >= this.params.trades;
  }

  // A merchant in sight, or a village it knows, makes it likely.
  opportunity(perception, ctx) {
    if (perception.animals.some((memory) => memory.entity && merchants().includes(memory.entity.kind))) {
      return 4;
    }
    return (ctx.progress.landmarks ?? []).some((landmark) => landmark.kind === 'village') ? 2 : 1;
  }

  async run(ctx) {
    if ((this.state.legs ?? 0) >= this.params.legs) {
      // Looked long enough round here: a failure (it is put aside), not done.
      this.state.legs = 0;
      return { ok: false, reason: 'none found in ' + this.params.legs + ' legs' };
    }
    const player = ctx.player;
    const kinds = new Set(merchants());
    let merchant = player.nearestEntity((entity) => kinds.has(entity.kind) && trades(entity), 48);
    if (merchant === null) {
      const village = (ctx.progress.landmarks ?? []).filter((landmark) => landmark.kind === 'village')
        .sort((a, b) => player.distanceTo(a.position) - player.distanceTo(b.position))[0];
      if (village && player.distanceTo(village.position) > 16) {
        await player.goto(new Vec3(village.position.x, village.position.y, village.position.z), 8, 120000);
        merchant = player.nearestEntity((entity) => kinds.has(entity.kind) && trades(entity), 48);
      }
    }
    if (merchant === null) {
      this.state.legs = (this.state.legs ?? 0) + 1;
      return explore(ctx, { purpose: 'village' });
    }
    const open = await openTrades(player, merchant);
    if (!open.ok) {
      this.state.legs = (this.state.legs ?? 0) + 1;
      return open;
    }
    const offers = open.offers;
    player.client.closeContainer();
    noteOffers(ctx, merchant, offers);
    const index = this.pick(ctx, offers);
    if (index < 0) {
      // Nothing it can pay for: something it can sell, made first when that is cheap.
      const sale = this.sellable(ctx, offers);
      if (sale === null) {
        this.state.legs = (this.state.legs ?? 0) + 1;
        return { ok: false, reason: 'nothing to trade with ' + merchant.kind };
      }
      const got = await obtain(ctx, sale.item, sale.count, { maxSteps: 30 });
      if (!got.ok) {
        return got;
      }
      return { ok: true };
    }
    const result = await trade(player, merchant, index, { times: 1 });
    if (result.ok) {
      this.state.made = (this.state.made ?? 0) + 1;
      ctx.count('traded');
      ctx.count('evidence.trade.' + merchant.kind);
      ctx.log('traded with a ' + merchant.kind + ': ' + Object.entries(result.got).map(([item, count]) => item + ' x' + count).join(', '));
      return { ok: true, finished: this.state.made >= this.params.trades };
    }
    return result;
  }

  // The offer to take: what it can afford now, a purchase worth having first (by worth), else a sale for emeralds of
  // something it carries beyond what it keeps. -1 when none.
  pick(ctx, offers) {
    let best = -1;
    let bestScore = 0;
    offers.forEach((offer, index) => {
      if (offer.outOfStock || !offer.result || !canAfford(ctx.player, offer)) {
        return;
      }
      const buying = offer.costA.item === 'emerald';
      const score = buying ? 2 + worthOf(offer.result.item) : 1 + (offer.result.item === 'emerald' ? 1 : 0);
      if (score > bestScore) {
        best = index;
        bestScore = score;
      }
    });
    return best;
  }

  // An offer that pays emeralds for something the need-tree makes cheaply from here: { item, count }, or null.
  sellable(ctx, offers) {
    const world = plannerWorld(ctx);
    let best = null;
    for (const offer of offers) {
      if (offer.outOfStock || offer.result?.item !== 'emerald' || offer.costB) {
        continue;
      }
      const count = priceOf(offer);
      const plan = planObtain(offer.costA.item, count, { ...world, have: new Map(world.have), stations: { ...world.stations } });
      if (Number.isFinite(plan.cost) && plan.cost < SELL_COST && (best === null || plan.cost < best.cost)) {
        best = { item: offer.costA.item, count, cost: plan.cost };
      }
    }
    return best;
  }
}
