// Night: a need on a schedule, not a reaction after dark. Toward evening (from `homeAt`, day time 10800) a bot with a
// shelter heads home while there is light to walk by; from dusk (`coverAt`, 12300, before the first mobs spawn) to
// dawn (`dawnAt`, 23300; or in a thunderstorm) it is under cover: in its shelter, the door closed behind it and a torch lit, in its
// bed when it has one (that sets its respawn point, and brings the morning when enough players sleep); without a
// shelter, or too far from it, it digs in where it stands (three down on solid ground, the hole sealed over its head),
// or where there is no ground to dig into, walls itself in (a block round its feet and head and one over it). Dug in
// with most of the night ahead and a pickaxe, it does what a player does down there: a short tunnel along the hole's
// bottom for the ore its walls show, any cave it opens sealed at once, back to the hole before dawn.
// In the morning it waits until the sun is well up (`wakeAt`) and the mobs it sees round it burned or went, opens up
// and goes back to what it was doing. Pursuit
// lets it break into whatever goal runs (`urgent`), so the evening is never spent finishing a staircase.
import { Goal, carried, obtain, bestCarried } from 'azaleajs:goals';
import { placeAt, sleep as sleepIn, digUp, buildingBlocks, equipBestTool, tunnel, mineAndCollect, exposed } from 'azaleajs:skills';
import { registry } from 'azaleajs:registry';
import { Vec3 } from 'azaleajs:vec3';
import { sleep } from 'azaleajs:player';

const HOME_AT = 10800;
const COVER_AT = 12300;
const DAWN_AT = 23300;
// Out of cover only once the sun is well up (zombies and skeletons in the open burn): day time 600.
const WAKE_AT = 600;
// A shelter further off than this at dusk is not worth the walk in the dark: it digs in.
const SHELTER_RANGE = 96;
// Hostiles this close keep it in the hole in the morning.
const MORNING_CLEAR = 10;
// Night left (ticks) for a tunnel from its hole to be worth starting.
const NIGHT_WORK_TICKS = 2400;
const ORE_TAGS = ['coal_ores', 'iron_ores', 'copper_ores', 'gold_ores', 'redstone_ores', 'lapis_ores', 'diamond_ores', 'emerald_ores'];
let ores = null;

function oreBlocks() {
  if (ores === null) {
    ores = [];
    for (const tag of ORE_TAGS) {
      try {
        ores.push(...(registry().tag(tag, 'block') ?? []));
      } catch {
        // no game data
      }
    }
  }
  return ores;
}

// Steps onto (x, z) on the controls, a tick at a time (the path finder's goals are whole blocks).
export async function centreOn(player, x, z, ticks = 20) {
  const client = player.client;
  try {
    for (let tick = 0; tick < ticks; tick++) {
      const here = player.position();
      const dx = x - here.x;
      const dz = z - here.z;
      if (Math.hypot(dx, dz) < 0.15) {
        break;
      }
      client.setDirection((-Math.atan2(dx, dz) * 180) / Math.PI, 0);
      client.walk('forward');
      await client.waitTicks(1);
      client.walk('none');
    }
  } finally {
    client.stopMoving();
  }
}

export function dayTimeOf(dayTime) {
  return ((dayTime % 24000) + 24000) % 24000;
}

// From dusk to dawn (the time of day in ticks).
export function isNightTime(dayTime, coverAt = COVER_AT, dawnAt = DAWN_AT) {
  const time = dayTimeOf(dayTime);
  return time >= coverAt && time < dawnAt;
}

export class Night extends Goal {
  static id = 'night';
  static facet = 'survival';
  static description = 'heads home toward evening; spends the night in its shelter (and bed) or dug in';
  static defaults = { waitMillis: 2000, homeAt: HOME_AT, coverAt: COVER_AT, dawnAt: DAWN_AT, wakeAt: WAKE_AT };
  // Pursuit breaks into the running goal for it once it is reachable (azaleajs:pursuit).
  static urgent = true;

  static covers() {
    return { advancement: ['adventure/sleep_in_bed'] };
  }

  night(ctx) {
    return isNightTime(ctx.client.time.dayTime, this.params.coverAt, this.params.dawnAt) || Boolean(ctx.client.thundering);
  }

  // Under cover it stays from dusk until the sun is well up (`wakeAt`), past the dawn that ends taking cover.
  stayIn(ctx) {
    if (this.night(ctx)) {
      return true;
    }
    const time = dayTimeOf(ctx.client.time.dayTime);
    return Boolean(this.state.inside) && (time >= this.params.dawnAt || time < this.params.wakeAt);
  }

  // Evening with a shelter worth walking home to.
  evening(ctx) {
    const time = dayTimeOf(ctx.client.time.dayTime);
    const shelter = ctx.progress.shelter;
    if (time < this.params.homeAt || time >= this.params.coverAt || !shelter) {
      return false;
    }
    const distance = ctx.player.distanceTo(shelter.position);
    return distance > 8 && distance < SHELTER_RANGE * 2;
  }

  reachability(ctx) {
    return this.night(ctx) || this.evening(ctx) || this.state.inside ? 1 : 0;
  }

  // In the evening and at night it is the thing to do.
  opportunity() {
    return 40;
  }

  done(ctx) {
    return !this.night(ctx) && !this.evening(ctx) && !this.state.inside;
  }

  async run(ctx) {
    const player = ctx.player;
    const shelter = ctx.progress.shelter;
    if (this.evening(ctx) && !this.state.inside) {
      // Home while it is light.
      ctx.count('night.home');
      const outcome = await player.goto(new Vec3(shelter.position.x + 0.5, shelter.position.y, shelter.position.z + 0.5), 3, 90000);
      if (ctx.stopping) {
        return { ok: false, reason: 'stopped' };
      }
      if (outcome !== 'arrived' && !this.night(ctx)) {
        ctx.log('could not get home for the night: ' + outcome);
      }
      if (!this.night(ctx)) {
        // Light the way in: torches, if it has coal and sticks.
        await this.torches(ctx);
        return { ok: true };
      }
    }
    if (this.night(ctx) && !this.state.inside) {
      await this.torches(ctx);
      if (shelter && player.distanceTo(shelter.position) < SHELTER_RANGE) {
        await this.enterShelter(ctx, shelter);
      } else {
        await this.digIn(ctx);
      }
      if (this.state.inside === 'outside') {
        // No ground to dig into here (a cave floor over air, a tunnel over a ravine): walled in where it stands.
        await this.wallIn(ctx);
      }
      // No sound ground here (sand over a cave, water round it): a few steps on and again.
      for (let tries = 0; this.state.inside === 'outside' && tries < 4 && !ctx.stopping; tries++) {
        const dry = this.dryGround(ctx, 8 + tries * 8);
        if (dry !== null) {
          await player.goto(dry, 1, 20000);
        } else {
          const here = player.position();
          const angle = ctx.random() * Math.PI * 2;
          await player.gotoXZ(here.x + Math.cos(angle) * 10, here.z + Math.sin(angle) * 10, 2, 15000);
        }
        this.state.inside = null;
        await this.digIn(ctx);
        if (this.state.inside === 'outside') {
          await this.wallIn(ctx);
        }
      }
    }
    if (ctx.stopping) {
      return { ok: false, reason: 'stopped' };
    }
    // In bed when there is one: vanilla lets a player in from about 12540, so it tries again until it is let in.
    let nextTry = 0;
    while (this.stayIn(ctx) && !ctx.stopping) {
      if (this.state.inside === 'hole' && !this.state.worked && this.nightLeft(ctx) > NIGHT_WORK_TICKS) {
        this.state.worked = true;
        await this.nightMine(ctx);
        continue;
      }
      if (this.state.inside === 'shelter' && ctx.progress.bed && !this.state.slept && Date.now() >= nextTry) {
        const result = await sleepIn(player, { bed: ctx.progress.bed, waitMillis: 15000 });
        if (result.ok) {
          this.state.slept = true;
          ctx.progress.slept = Date.now();
          ctx.count('slept');
        } else {
          nextTry = Date.now() + 10000;
        }
      }
      await sleep(this.params.waitMillis);
    }
    if (ctx.stopping) {
      return { ok: false, reason: 'stopped' };
    }
    // Morning: the mobs round it burn or wander off first.
    const until = Date.now() + 60000;
    while (Date.now() < until && !ctx.stopping && this.hostilesNear(ctx)) {
      await sleep(this.params.waitMillis);
    }
    if (ctx.stopping) {
      return { ok: false, reason: 'stopped' };
    }
    await this.leave(ctx);
    return { ok: true };
  }

  // Ticks of the night left before the dawn.
  nightLeft(ctx) {
    const time = dayTimeOf(ctx.client.time.dayTime);
    return time >= this.params.coverAt ? this.params.dawnAt - time : 0;
  }

  // The night in a hole is a player's mining time: a short tunnel along the hole's bottom for the ore its walls show,
  // any opening into a cave sealed at once and the tunnel turned, back to the hole before dawn is near (the morning's
  // way out starts there).
  async nightMine(ctx) {
    const player = ctx.player;
    if (bestCarried(ctx, 'tool', 'pickaxe') === null || buildingBlocks(player) < 4) {
      return;
    }
    const start = player.position();
    const ores = oreBlocks();
    const near = () => {
      try {
        const found = player.client.world().findBlocks(ores, { maxDistance: 4, count: 2 });
        return found.length > 0 && exposed(player, found).some(Boolean);
      } catch {
        return false;
      }
    };
    let legs = 0;
    while (legs < 4 && !ctx.stopping && this.nightLeft(ctx) > NIGHT_WORK_TICKS / 2) {
      legs++;
      const dug = await tunnel(player, { length: 8, until: near, stopping: () => ctx.stopping, closed: true });
      if (dug.reason === 'opening' && dug.cell) {
        // Sealed, the floor and the head of it.
        await placeAt(player, dug.cell);
        await placeAt(player, { x: dug.cell.x, y: dug.cell.y + 1, z: dug.cell.z });
        ctx.count('night.sealed');
        continue;
      }
      if (dug.found) {
        const mined = await mineAndCollect(player, ores, 3, { maxDistance: 5, exposedOnly: true, timeoutMillis: 30000, stopping: () => ctx.stopping });
        if (mined.gained > 0) {
          ctx.count('night.mined');
        }
      }
      if (!dug.ok && !dug.found) {
        break;
      }
    }
    if (!ctx.stopping && player.position().distanceTo(start) > 2) {
      await player.goto(start, 0.5, 30000);
    }
  }

  hostilesNear(ctx) {
    const perception = ctx.archetype.perceive();
    return Boolean(perception && perception.hostiles.some((memory) => memory.distance < MORNING_CLEAR));
  }

  // Four torches from coal (or charcoal) and a stick, in the hand grid, when it has none.
  async torches(ctx) {
    if (carried(ctx, 'torch') > 0 || carried(ctx, 'coal') + carried(ctx, 'charcoal') === 0) {
      return;
    }
    const result = await obtain(ctx, 'torch', 4, { maxSteps: 4 });
    if (result.ok) {
      ctx.count('torches');
    }
  }

  // A torch on the floor where it stands (a room lit is a room no mob spawns in).
  async light(ctx, at) {
    if (carried(ctx, 'torch') === 0) {
      return;
    }
    const player = ctx.player;
    const below = player.blockAt({ x: at.x, y: at.y - 1, z: at.z });
    const cell = player.blockAt(at);
    if (!below || !below.fullCube || !cell || !(cell.isAir() || cell.shape === 'empty')) {
      return;
    }
    await player.client.equip('torch');
    await player.client.placeBlock(below.position, 'up');
    await player.client.waitTicks(2);
    if (player.blockAt(at)?.kind === 'torch') {
      ctx.count('lit');
    }
  }

  async enterShelter(ctx, shelter) {
    const player = ctx.player;
    const a = new Vec3(shelter.position.x + 0.5, shelter.position.y, shelter.position.z + 0.5);
    // Open the door from outside when it is shut.
    for (const [x, y, z] of shelter.door) {
      const block = player.blockAt({ x, y, z });
      if (block && block.fullCube) {
        if (player.distanceTo(new Vec3(x, y, z)) > 4) {
          await player.goto(new Vec3(x - 1.5, y, z + 0.5), 1, 30000);
        }
        await equipBestTool(player, block);
        await player.dig(block);
      }
    }
    const outcome = await player.goto(a, 0.4, 45000);
    if (outcome !== 'arrived' && player.distanceTo(a) > 0.8) {
      ctx.log('could not reach the shelter: ' + outcome);
      return this.digIn(ctx);
    }
    for (const [x, y, z] of shelter.door) {
      await placeAt(player, { x, y, z });
    }
    this.state.inside = 'shelter';
    ctx.count('sheltered');
    // The far end of the room, when no bed is there.
    if (!ctx.progress.bed) {
      await this.light(ctx, { x: shelter.position.x + 2, y: shelter.position.y, z: shelter.position.z });
    }
  }

  // A standing spot on dry ground about `distance` off (out of the water, off the sand bar), or null.
  dryGround(ctx, distance) {
    const player = ctx.player;
    const here = player.position();
    const start = ctx.random() * Math.PI * 2;
    for (let look = 0; look < 8; look++) {
      const angle = start + (look * Math.PI) / 4;
      const ground = player.groundNear(new Vec3(here.x + Math.cos(angle) * distance, here.y, here.z + Math.sin(angle) * distance), 12);
      if (ground !== null && this.diggable(ctx, Math.floor(ground.x), Math.floor(ground.y), Math.floor(ground.z))) {
        return ground;
      }
    }
    return null;
  }

  // Where it can dig in: solid ground three down with a floor under it, no liquid or air pocket beside the hole; here
  // first, then a few steps round.
  diggable(ctx, x, top, z) {
    const player = ctx.player;
    for (let depth = 1; depth <= 4; depth++) {
      const block = player.blockAt({ x, y: top - depth, z });
      if (!block || block.liquid || (depth <= 3 && (!block.diggable || block.hardness < 0)) || !block.fullCube) {
        this.state.why = depth + ' down: ' + (block ? block.kind : 'unloaded');
        return false;
      }
      if (depth <= 3) {
        for (const [dx, dz] of [[1, 0], [-1, 0], [0, 1], [0, -1]]) {
          const side = player.blockAt({ x: x + dx, y: top - depth, z: z + dz });
          if (!side || side.liquid) {
            this.state.why = depth + ' down beside: ' + (side ? side.kind : 'unloaded');
            return false;
          }
        }
      }
    }
    return true;
  }

  // Three down where it stands (or a step or two off, where the ground is sound), the hole sealed over its head with
  // a block it dug.
  async digIn(ctx) {
    const player = ctx.player;
    const here = player.position();
    const top = Math.floor(here.y + 0.2);
    let spot = null;
    for (const [dx, dz] of [[0, 0], [1, 0], [0, 1], [-1, 0], [0, -1], [2, 0], [0, 2], [-2, 0], [0, -2], [2, 2], [-2, -2]]) {
      const x = Math.floor(here.x) + dx;
      const z = Math.floor(here.z) + dz;
      if (this.diggable(ctx, x, top, z)) {
        spot = { x, z };
        break;
      }
    }
    if (spot === null) {
      ctx.log('could not dig in: no sound ground (' + (this.state.why ?? '?') + ')');
      ctx.count('night.no-ground');
      this.state.inside = 'outside';
      return;
    }
    if (spot.x !== Math.floor(here.x) || spot.z !== Math.floor(here.z)) {
      await player.goto(new Vec3(spot.x + 0.5, top, spot.z + 0.5), 0.3, 8000);
    }
    const { x, z } = spot;
    // On the middle of the block: a body over its edge stands on the next one and does not drop into the hole.
    await centreOn(player, x + 0.5, z + 0.5);
    let stopped = null;
    for (let depth = 1; depth <= 3; depth++) {
      const block = player.blockAt({ x, y: top - depth, z });
      if (!block || block.liquid || !block.diggable) {
        stopped = depth + ': ' + (block ? block.kind : 'unloaded');
        break;
      }
      if (!block.isAir()) {
        await equipBestTool(player, block);
        if (!(await player.dig(block))) {
          stopped = depth + ': the dig of ' + block.kind + ' failed';
          break;
        }
      }
      // Down into the hole: it drops as the block goes (a nudge to the middle when it hangs on the edge).
      for (let tick = 0; tick < 20 && Math.floor(player.position().y + 0.2) > top - depth; tick++) {
        if (tick === 6) {
          await centreOn(player, x + 0.5, z + 0.5);
        }
        await player.client.waitTicks(1);
      }
    }
    if (stopped !== null) {
      ctx.log('digging in stopped at ' + stopped);
    }
    // What it dug lands at its feet and is picked up as it settles in the hole.
    await player.client.waitTicks(10);
    const now = Math.floor(player.position().y + 0.2);
    if (now > top - 2 || buildingBlocks(player) === 0) {
      ctx.log('could not dig in: ' + (now > top - 2 ? 'still at ' + (now - top) + ' after digging' : 'no block to seal it'));
      ctx.count('night.dig-failed');
      this.state.inside = 'outside';
      return;
    }
    const sealed = await placeAt(player, { x, y: now + 2, z });
    this.state.inside = 'hole';
    ctx.count(sealed.ok ? 'dug-in' : 'dug-in-open');
  }

  // Blocks round its feet and head and one over it, where those are open: a box a mob cannot get into, wherever it
  // stands (on a cave floor, in a tunnel, on sand). Each goes against the one below it, the roof against the walls.
  async wallIn(ctx) {
    const player = ctx.player;
    const here = player.position();
    const x = Math.floor(here.x);
    const y = Math.floor(here.y + 0.2);
    const z = Math.floor(here.z);
    const cells = [];
    for (const dy of [0, 1]) {
      for (const [dx, dz] of [[1, 0], [-1, 0], [0, 1], [0, -1]]) {
        cells.push({ x: x + dx, y: y + dy, z: z + dz });
      }
    }
    cells.push({ x, y: y + 2, z });
    let open = 0;
    for (const cell of cells) {
      const result = await placeAt(player, cell);
      if (!result.ok) {
        open++;
      }
    }
    this.state.inside = open === 0 ? 'walled' : 'outside';
    this.state.walledAt = { x, y, z };
    ctx.count(open === 0 ? 'walled-in' : 'night.wall-failed');
    if (open > 0) {
      ctx.log('walled in with ' + open + ' gaps');
    }
  }

  async leave(ctx) {
    const player = ctx.player;
    if (this.state.inside === 'shelter' && ctx.progress.shelter) {
      for (const [x, y, z] of ctx.progress.shelter.door) {
        const block = player.blockAt({ x, y, z });
        if (block && block.fullCube) {
          await equipBestTool(player, block);
          await player.dig(block);
        }
      }
    } else if (this.state.inside === 'hole') {
      const here = player.position();
      await digUp(player, { toY: Math.floor(here.y) + 3, steps: 6 });
    } else if (this.state.inside === 'walled' && this.state.walledAt) {
      // Out the way it faces: the wall's two blocks there.
      const { x, y, z } = this.state.walledAt;
      for (const cell of [{ x: x + 1, y, z }, { x: x + 1, y: y + 1, z }]) {
        const block = player.blockAt(cell);
        if (block && block.fullCube) {
          await equipBestTool(player, block);
          await player.dig(block);
        }
      }
    }
    this.state.inside = null;
  }
}
