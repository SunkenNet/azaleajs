// Fishing as a player does it: a rod in hand, a cast at open water a few blocks off, a wait for the bite (the bobber
// dips: the server marks it biting and plays the splash), a reel in at once, the catch picked up.
//   import { fish } from 'azaleajs:skills';
//   await fish(player, { catches: 3 });     // { ok, caught: { cod: 2, lily_pad: 1 }, casts }
//
// A cast that lands on dry ground, or no bite within `biteMillis`, is reeled in and cast again.

import { Vec3 } from 'azaleajs:vec3';
import { counts, countOf, failed } from 'azaleajs:skills/common';
import { hold } from 'azaleajs:skills/use';

const BITE_MILLIS = 40000;
const LAND_MILLIS = 3000;
const SPLASH = /fishing_bobber\.splash/;

// Open water to fish in near the bot: a source block with air over it and water round it (not a puddle), within
// `maxDistance`; a spot on dry ground 2 to 4 blocks from it to cast from. { water, stand } or null.
export function fishingSpot(player, maxDistance = 24) {
  let found = [];
  try {
    found = player.client.world().findBlocks(['water'], { maxDistance, count: 64 });
  } catch {
    return null;
  }
  for (const water of found) {
    const around = [water.offset(1, 0, 0), water.offset(-1, 0, 0), water.offset(0, 0, 1), water.offset(0, 0, -1), water.offset(0, 1, 0)];
    const blocks = around.map((cell) => player.blockAt(cell));
    if (!blocks.slice(0, 4).every((block) => block?.liquid) || !(blocks[4]?.isAir())) {
      continue;
    }
    for (const distance of [3, 4, 2, 5]) {
      for (const [dx, dz] of [[1, 0], [-1, 0], [0, 1], [0, -1]]) {
        const stand = player.groundNear(new Vec3(water.x + dx * distance + 0.5, water.y + 1, water.z + dz * distance + 0.5), 3);
        if (stand !== null && Math.abs(stand.y - (water.y + 1)) <= 2) {
          return { water, stand };
        }
      }
    }
  }
  return null;
}

// Casts the rod it holds at `water` and waits for the bobber. Resolves the bobber entity, or null.
async function cast(player, water) {
  const client = player.client;
  const me = client.entityId();
  let bobber = null;
  const onAdd = (entity) => {
    if (entity.kind === 'fishing_bobber' && (entity.data === me || bobber === null)) {
      bobber = entity;
    }
  };
  client.on('addEntity', onAdd);
  try {
    // A little over the water, so the line arcs down onto it.
    await client.lookAt(new Vec3(water.x + 0.5, water.y + 1.6, water.z + 0.5));
    client.useItem('main');
    for (let tick = 0; tick < 30 && bobber === null; tick++) {
      await client.waitTicks(1);
    }
  } finally {
    client.off('addEntity', onAdd);
  }
  return bobber;
}

// Fishes until `catches` items came in, `timeoutMillis` passed or `stopping()`. Options: `water` (a spot; the nearest
// open water otherwise), `rod` ('fishing_rod'). Resolves { ok, caught: { kind: count }, casts, reason? }.
export async function fish(player, { catches = 1, timeoutMillis = 120000, biteMillis = BITE_MILLIS, stopping = () => false, rod = 'fishing_rod' } = {}) {
  const client = player.client;
  if (countOf(player, rod) === 0) {
    return failed('no ' + rod, { caught: {}, casts: 0, missing: [{ items: [rod], count: 1 }] });
  }
  const spot = fishingSpot(player);
  if (spot === null) {
    return failed('no open water near', { caught: {}, casts: 0 });
  }
  if (player.distanceTo(spot.stand) > 1.5) {
    await player.goto(spot.stand, 1, 30000);
  }
  // A line casts a dozen blocks: from where it got to, if the water is that near.
  if (player.distanceTo(spot.water) > 10) {
    await player.goto(spot.water, 6, 15000);
    if (player.distanceTo(spot.water) > 12) {
      return failed('out of reach', { caught: {}, casts: 0 });
    }
  }
  const before = counts(player);
  const caught = () => {
    const out = {};
    let total = 0;
    for (const [kind, count] of counts(player)) {
      const gained = count - (before.get(kind) ?? 0);
      if (gained > 0 && kind !== rod) {
        out[kind] = gained;
        total += gained;
      }
    }
    return { out, total };
  };
  let splashAt = 0;
  const onSound = (sound) => {
    if (SPLASH.test(sound.name ?? '')) {
      splashAt = Date.now();
    }
  };
  client.on('sound', onSound);
  const until = Date.now() + timeoutMillis;
  let casts = 0;
  try {
    while (caught().total < catches && Date.now() < until && player.alive && !stopping()) {
      if (!(await hold(player, rod))) {
        return failed('no ' + rod, { caught: caught().out, casts });
      }
      const bobber = await cast(player, spot.water);
      casts++;
      if (bobber === null) {
        await client.waitTicks(10);
        continue;
      }
      const castAt = Date.now();
      splashAt = 0;
      let bit = false;
      while (Date.now() - castAt < biteMillis && Date.now() < until && !stopping() && player.alive) {
        const now = client.entity(bobber.id);
        if (now === null || now.alive === false) {
          break;
        }
        // On dry ground after a few seconds: no fish there.
        if (Date.now() - castAt > LAND_MILLIS && Math.abs(now.velocity.y) < 0.01 && !player.blockAt(now.position)?.liquid) {
          break;
        }
        if (now.biting || (splashAt > 0 && splashAt >= castAt && now.position.distanceTo(bobber.position) < 32)) {
          bit = true;
          break;
        }
        await client.waitTicks(2);
      }
      // Reel in: on a bite it brings the catch, otherwise it frees the line for another cast.
      client.useItem('main');
      if (bit) {
        await client.waitTicks(30);
      } else {
        await client.waitTicks(6);
      }
    }
  } finally {
    client.off('sound', onSound);
  }
  const result = caught();
  if (result.total >= catches) {
    return { ok: true, caught: result.out, casts };
  }
  return failed(stopping() ? 'stopped' : 'no bite', { caught: result.out, casts });
}
