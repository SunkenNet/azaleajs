// Fixture: the things a survival player puts in its base and uses, one kind each time the goal is taken up (the kind
// the run has done least): a door opened and shut, a lever pulled, a note block played, a piston pushed by a lever, a
// hopper feeding a chest, a minecart ridden on rails, a boat on water, a sign written, a book written and signed, an
// item frame with something in it, a painting, an armour stand, a banner, a firework let off, a map filled in, TNT set
// off well away from home when it has some. The items come from the need-tree; each kind says what it needs and what
// it does with them. Data, not code paths: a script can add kinds to FIXTURES.
import { Goal, obtain, carried, needsCost } from 'azaleajs:goals';

// The dearest need-tree a fixture is taken up for.
const MAX_COST = 600;
import { putDown, pressBlock, writeSign, writeBook, ride, dismount, useOnBlock, useOnEntity, hold, store } from 'azaleajs:skills';
import { Vec3 } from 'azaleajs:vec3';
import { sleep } from 'azaleajs:player';

// The block next to a fixture to stand a lever or button on: the ground beside it.
function beside(player, at) {
  for (const [dx, dz] of [[1, 0], [-1, 0], [0, 1], [0, -1]]) {
    const cell = at.offset(dx, 0, dz);
    const block = player.blockAt(cell);
    if (block && (block.isAir() || block.shape === 'empty') && player.blockAt(cell.offset(0, -1, 0))?.fullCube) {
      return cell;
    }
  }
  return null;
}

// Whether a block property changed at `at` after `act()`.
async function toggles(player, at, property, act) {
  const before = player.blockAt(at)?.properties?.[property];
  await act();
  await player.client.waitTicks(6);
  return player.blockAt(at)?.properties?.[property] !== before;
}

export const FIXTURES = {
  door: { needs: [['oak_door', 1]], async use(ctx) {
    const at = await putDown(ctx.player, 'oak_door');
    return at !== null && toggles(ctx.player, at, 'open', () => pressBlock(ctx.player, at));
  } },
  lever: { needs: [['lever', 1]], async use(ctx) {
    const at = await putDown(ctx.player, 'lever');
    return at !== null && toggles(ctx.player, at, 'powered', () => pressBlock(ctx.player, at));
  } },
  note_block: { needs: [['note_block', 1]], async use(ctx) {
    const at = await putDown(ctx.player, 'note_block');
    return at !== null && toggles(ctx.player, at, 'note', () => pressBlock(ctx.player, at));
  } },
  piston: { needs: [['piston', 1], ['lever', 1]], async use(ctx) {
    const player = ctx.player;
    const piston = await putDown(player, 'piston');
    if (piston === null) {
      return false;
    }
    const spot = beside(player, piston);
    if (spot === null) {
      return false;
    }
    const placed = await useOnBlock(player, spot.offset(0, -1, 0), 'lever', { face: 'up', expect: (block) => block.kind === 'lever', watch: spot });
    return placed.ok && toggles(player, piston, 'extended', () => pressBlock(player, spot));
  } },
  hopper: { needs: [['hopper', 1], ['chest', 1], ['cobblestone', 1]], async use(ctx) {
    const player = ctx.player;
    const chest = await putDown(player, 'chest');
    if (chest === null) {
      return false;
    }
    const placed = await useOnBlock(player, chest, 'hopper', { face: 'up', expect: (block) => block.kind === 'hopper', watch: chest.offset(0, 1, 0) });
    if (!placed.ok) {
      return false;
    }
    // An item into the hopper: it passes it down into the chest.
    const stored = await store(player, chest.offset(0, 1, 0), { cobblestone: 1 });
    await sleep(1500);
    return stored.ok;
  } },
  minecart: { needs: [['rail', 4], ['minecart', 1]], async use(ctx) {
    const player = ctx.player;
    for (let index = 0; index < 4; index++) {
      if ((await putDown(player, 'rail')) === null) {
        break;
      }
    }
    const result = await ride(player, 'minecart');
    if (result.ok) {
      await sleep(1500);
      await dismount(player, result.vehicle);
    }
    return result.ok;
  } },
  boat: { needs: [['oak_boat', 1]], async use(ctx) {
    // Down to the water first (a lake or river it can see).
    const water = ctx.player.client.world().findBlocks(['water'], { maxDistance: 64, count: 1 })[0];
    if (!water) {
      return false;
    }
    await ctx.player.goto(water, 4, 60000);
    const result = await ride(ctx.player, 'oak_boat');
    if (result.ok) {
      await sleep(2000);
      await dismount(ctx.player, result.vehicle);
    }
    return result.ok;
  } },
  sign: { needs: [['oak_sign', 1]], async use(ctx) {
    return (await writeSign(ctx.player, 'oak_sign', [ctx.player.name, 'was here'])).ok;
  } },
  book: { needs: [['writable_book', 1]], async use(ctx) {
    return (await writeBook(ctx.player, ['Day ' + Math.floor(ctx.client.time.dayTime / 24000) + ': still alive.'], 'Notes')).ok;
  } },
  item_frame: { needs: [['item_frame', 1], ['stick', 1]], async use(ctx) {
    const player = ctx.player;
    const wall = player.position().floored().offset(1, 0, 0);
    const placed = await useOnBlock(player, wall, 'item_frame', { face: 'west' });
    await player.client.waitTicks(6);
    const frame = player.nearestEntity((entity) => entity.kind === 'item_frame', 5);
    return placed.ok && frame !== null && (await useOnEntity(player, frame, 'stick', { ticks: 10 })).ok;
  } },
  painting: { needs: [['painting', 1]], async use(ctx) {
    const player = ctx.player;
    const wall = player.position().floored().offset(1, 1, 0);
    const placed = await useOnBlock(player, wall, 'painting', { face: 'west' });
    return placed.ok;
  } },
  armor_stand: { needs: [['armor_stand', 1]], async use(ctx) {
    return (await putDown(ctx.player, 'armor_stand')) !== null || ctx.player.nearestEntity((entity) => entity.kind === 'armor_stand', 5) !== null;
  } },
  banner: { needs: [['white_banner', 1]], async use(ctx) {
    return (await putDown(ctx.player, 'white_banner')) !== null;
  } },
  firework: { needs: [['firework_rocket', 1]], async use(ctx) {
    const player = ctx.player;
    const before = carried(ctx, 'firework_rocket');
    const ground = player.position().floored().offset(0, -1, 0);
    await useOnBlock(player, ground, 'firework_rocket', { face: 'up', ticks: 10 });
    return carried(ctx, 'firework_rocket') < before;
  } },
  map: { needs: [['map', 1]], async use(ctx) {
    if (!(await hold(ctx.player, 'map'))) {
      return false;
    }
    ctx.client.useItem('main');
    await ctx.client.waitTicks(10);
    return carried(ctx, 'filled_map') > 0;
  } },
  tnt: { needs: [['tnt', 1], ['flint_and_steel', 1]], only: (ctx) => carried(ctx, 'tnt') > 0, async use(ctx) {
    const player = ctx.player;
    const home = ctx.progress.home;
    if (home && player.distanceTo(home) < 48) {
      return false;
    }
    const at = await putDown(player, 'tnt');
    if (at === null) {
      return false;
    }
    await useOnBlock(player, at, 'flint_and_steel', { face: 'up', ticks: 10 });
    // Away before it goes off (four seconds).
    const here = player.position();
    await player.gotoXZ(here.x + (here.x - at.x) * 6, here.z + (here.z - at.z) * 6, 2, 4000);
    await sleep(3000);
    return player.blockAt(at)?.kind !== 'tnt';
  } },
};

export class Fixture extends Goal {
  static id = 'fixture';
  static facet = 'base';
  static description = 'puts a fixture of its base down and uses it (a door, a lever, a piston, a minecart, a sign ...)';
  static defaults = { kind: null };

  static choose(params, ctx) {
    if (params.kind) {
      return params;
    }
    const kinds = Object.keys(FIXTURES).filter((kind) => !FIXTURES[kind].only || FIXTURES[kind].only(ctx));
    const cost = new Map(kinds.map((kind) => [kind, needsCost(ctx, FIXTURES[kind].needs)]));
    const doable = kinds.filter((kind) => cost.get(kind) < MAX_COST);
    const tried = (kind) => (ctx.shared.get('fixture.' + kind) ?? 0) * 4 + (ctx.shared.get('fixture-tried.' + kind) ?? 0);
    doable.sort((a, b) => tried(a) - tried(b) || cost.get(a) - cost.get(b));
    const kind = doable[0] ?? kinds[Math.floor(ctx.random() * kinds.length)];
    ctx.shared.increment('fixture-tried.' + kind);
    return { ...params, kind };
  }

  get label() {
    return this.id + ':' + this.params.kind;
  }

  done() {
    return Boolean(this.state.done);
  }

  reachability(ctx) {
    // (before it is taken up the kind is not settled: any will do)
    return ctx.progress.home && (this.params.kind === null || FIXTURES[this.params.kind]) ? 1 : 0;
  }

  async run(ctx) {
    const fixture = FIXTURES[this.params.kind];
    for (const [item, count] of fixture.needs) {
      if (carried(ctx, item) < count) {
        const got = await obtain(ctx, item, count, { maxSteps: 40 });
        if (!got.ok) {
          return got;
        }
      }
    }
    if (ctx.progress.home && this.params.kind !== 'tnt' && this.params.kind !== 'boat' && ctx.player.distanceTo(ctx.progress.home) > 24) {
      await ctx.player.goto(ctx.progress.home, 4, 90000);
    }
    const used = await fixture.use(ctx);
    if (ctx.stopping) {
      return { ok: false, reason: 'stopped' };
    }
    if (!used) {
      return { ok: false, reason: 'the ' + this.params.kind + ' did not work' };
    }
    this.state.done = true;
    ctx.count('fixture.' + this.params.kind);
    ctx.shared.increment('fixture.' + this.params.kind);
    return { ok: true, finished: true };
  }
}
