// Fighting one mob the way a player does: run it down, hit it when the swing is charged, follow it when it bolts.
//   import { chase, pickPrey } from 'azaleajs:skills';
//   const cow = pickPrey(player, (entity) => entity.kind === 'cow');
//   const result = await chase(player, cow);          // { ok, reason?, hits, position }
//
// The chase steers by hand while the mob is close and on its level (look at it, sprint, jump what is in the way: an
// animal that was hit runs about as fast as a walking player, so a path finder that plans to where it was loses it),
// and walks with the path finder when it is far off, above or below, or the straight line is blocked or runs to a
// drop. A hit lands only with the swing charged (a sword 0.65 s, an axe 1 s, a hand 0.3 s), as vanilla scales damage
// by the charge.

import { RadiusGoal } from 'azaleajs:client';
import { Vec3 } from 'azaleajs:vec3';
import { sleep } from 'azaleajs:player';

const TICK_MILLIS = 50;
// A reach for a hit, eyes to the mob's middle: under vanilla's 3 blocks to its box, so the server takes every hit.
const HIT_REACH = 2.9;
// Steering by hand within this distance (blocks) and this difference in height; beyond, the path finder.
const STEER_DISTANCE = 14;
const STEER_RISE = 1.6;
// A straight run that leaves the bot on the spot this long goes round by the path finder for a while.
const BLOCKED_MILLIS = 1200;
const PATH_MILLIS = 2500;
// Swings in a row that take no health off before the chase is given up.
const MISSES_BEFORE_GIVING_UP = 6;

// The charge time of a swing with the held item, in milliseconds.
export function swingMillis(held) {
  const name = held ?? '';
  if (name.endsWith('_axe')) {
    return 1000;
  }
  if (name.endsWith('_sword')) {
    return 650;
  }
  if (/_(pickaxe|shovel)$/.test(name)) {
    return 850;
  }
  return 300;
}

// The mob to go for among those `accepts` takes within `maxDistance`: the nearest that is calm (not running: a hit
// animal bolts and a calm one stands) and on its level, the others counting as further off.
export function pickPrey(player, accepts, maxDistance = 32) {
  const here = player.position();
  let best = null;
  let bestScore = Infinity;
  for (const entity of player.client.entities()) {
    if (entity.alive === false || !accepts(entity)) {
      continue;
    }
    const distance = entity.position.distanceTo(here);
    if (distance > maxDistance) {
      continue;
    }
    const speed = Math.hypot(entity.velocity.x, entity.velocity.z);
    const score = distance + (speed > 0.15 ? 8 : 0) + (Math.abs(entity.position.y - here.y) > 3 ? 10 : 0);
    if (score < bestScore) {
      best = entity;
      bestScore = score;
    }
  }
  return best;
}

// Whether the bot may run straight at `to`: no solid block on the line at its feet and eyes, and ground (not a drop of
// more than three, not lava or water) a step ahead.
function clearRun(player, to) {
  const here = player.position();
  const client = player.client;
  const flat = new Vec3(to.x, here.y, to.z);
  let sight;
  try {
    sight = client.world().lineOfSight([[here.offset(0, 0.5, 0), flat.offset(0, 0.5, 0)], [here.offset(0, 1.5, 0), flat.offset(0, 1.5, 0)]]);
  } catch {
    return false;
  }
  if (!sight[0] && !sight[1]) {
    return false;
  }
  const dx = to.x - here.x;
  const dz = to.z - here.z;
  const length = Math.hypot(dx, dz) || 1;
  const ahead = { x: Math.floor(here.x + (dx / length) * 1.5), z: Math.floor(here.z + (dz / length) * 1.5) };
  const top = Math.floor(here.y);
  for (let drop = 0; drop <= 3; drop++) {
    const block = player.blockAt({ x: ahead.x, y: top - drop, z: ahead.z });
    if (block === null) {
      return false;
    }
    if (block.kind === 'lava' || block.kind === 'water' && drop > 0) {
      return false;
    }
    if (block.fullCube || block.shape === 'block') {
      return true;
    }
  }
  return false;
}

// Runs the entity down and hits it until it dies, gets `giveUpDistance` away, `timeoutMillis` passes or `stopping()`.
// Resolves { ok: true, hits, position } when it died (position: where, for the drops), else { ok: false, reason:
// 'got away' | 'no way to it' (no nearer for `stuckMillis`) | 'hits do not land' (its health the same after a few) |
// 'timeout' | 'stopped' | 'died', hits, position }.
export async function chase(player, target, { timeoutMillis = 25000, giveUpDistance = 28, stuckMillis = 8000, stopping = () => false } = {}) {
  const client = player.client;
  const until = Date.now() + timeoutMillis;
  let last = target.position.clone();
  // Got away: further off than when the chase began, by a good margin, and further than `giveUpDistance`.
  const start = player.position();
  const giveUp = Math.max(giveUpDistance, Math.hypot(last.x - start.x, last.z - start.z) + 8);
  let hits = 0;
  let nextSwing = 0;
  let mode = 'steer';
  let modeUntil = 0;
  // Where the bot was when it last made headway: a run that leaves it on the spot (a fence, a wall) is blocked, one
  // that only keeps pace with a bolting animal is not.
  let anchor = player.position();
  let anchorAt = Date.now();
  let lastGoal = null;
  let lastGoalAt = 0;
  let reason = 'timeout';
  // Headway on the chase as a whole: the nearest it got and when; none for `stuckMillis` (across water, up a cliff)
  // is no way to it.
  let nearest = Infinity;
  let nearestAt = Date.now();
  // Hits that land take health off: swings that leave it whole (a block between, out of the server's reach) stop.
  let health = typeof target.health === 'number' ? target.health : null;
  let hitsSinceHurt = 0;
  try {
    while (Date.now() < until) {
      if (stopping()) {
        reason = 'stopped';
        break;
      }
      if (!player.alive) {
        reason = 'died';
        break;
      }
      const entity = client.entity(target.id);
      if (entity === null || entity.alive === false) {
        // Gone where it stood close: it died (one that walked off out of sight was far away first).
        if (player.distanceTo(last) < 10) {
          return { ok: true, hits, position: last };
        }
        reason = 'got away';
        break;
      }
      last = entity.position.clone();
      const here = player.position();
      const distance = Math.hypot(last.x - here.x, last.z - here.z);
      if (distance > giveUp) {
        reason = 'got away';
        break;
      }
      const now = Date.now();
      if (distance < nearest - 1) {
        nearest = distance;
        nearestAt = now;
      }
      if (now - nearestAt > stuckMillis && distance > 3) {
        reason = 'no way to it';
        break;
      }
      if (typeof entity.health === 'number') {
        if (health === null || entity.health < health) {
          hitsSinceHurt = 0;
        }
        health = entity.health;
      }
      if (hitsSinceHurt >= MISSES_BEFORE_GIVING_UP) {
        reason = 'hits do not land';
        break;
      }
      if (client.eyePosition().distanceTo(entity.aimPoint()) <= HIT_REACH) {
        await client.lookAt(entity.aimPoint());
        if (now >= nextSwing) {
          client.attack(entity);
          hits++;
          hitsSinceHurt++;
          nextSwing = now + swingMillis(player.heldItem());
        }
      }
      if (distance <= 2.2 || here.distanceTo(anchor) > 1) {
        anchor = here;
        anchorAt = now;
      }
      if (mode === 'path' && now >= modeUntil) {
        mode = 'steer';
        anchor = here;
        anchorAt = now;
      }
      const steerable = distance < STEER_DISTANCE && Math.abs(last.y - here.y) < STEER_RISE;
      if (mode === 'steer' && steerable && now - anchorAt > BLOCKED_MILLIS) {
        // Running at it leaves the bot where it was (a fence, a wall, a hole between): round by the path finder for
        // a while.
        mode = 'path';
        modeUntil = now + PATH_MILLIS;
      }
      if (mode === 'steer' && steerable && (distance <= 2.2 || clearRun(player, last))) {
        if (lastGoal !== null) {
          client.stopPathfinding(true);
          lastGoal = null;
        }
        const yRot = (-Math.atan2(last.x - here.x, last.z - here.z) * 180) / Math.PI;
        client.setDirection(yRot, 0);
        if (distance > 1.6) {
          if (client.hunger().food > 6) {
            client.sprint('forward');
          } else {
            client.walk('forward');
          }
          const physics = client.physics();
          client.setJumping(physics.horizontalCollision || physics.inWater);
        } else {
          client.walk('none');
        }
      } else if (lastGoal === null || lastGoal.distanceTo(last) > 2 || now - lastGoalAt > 3000) {
        // Far, above or below, or the way is not straight: the path finder, aimed afresh as it moves.
        client.setJumping(false);
        client.startGoto(new RadiusGoal(last, 1.5), { retryOnNoPath: false });
        lastGoal = last.clone();
        lastGoalAt = now;
      }
      await sleep(TICK_MILLIS);
    }
  } finally {
    if (player.alive) {
      client.stopPathfinding(true);
      client.stopMoving();
    }
  }
  return { ok: false, reason, hits, position: last };
}
