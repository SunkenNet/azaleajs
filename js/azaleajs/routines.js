// Tick-paced play routines, for the archetypes in a load run (see `loadDefaults` in azaleajs:archetype): block classes
// (terrainOf), the choice of what to dig (findDig), walking about on the keys (wanderTicks), standing (idleTicks),
// heading out (exploreLeg), digging a block it went to (digTask), tunnelling when nothing is near (tunnel), and where a
// builder puts its next block (findPlace). A tick is 50 ms; durations below are in ticks.
import { Vec3 } from 'azaleajs:vec3';
import { BlockState } from 'azaleajs:block';
import { RadiusGoal, XZRadiusGoal, WalkDirection, SprintDirection } from 'azaleajs:client';
import { sleep } from 'azaleajs:player';

export const TICK_MILLIS = 50;
export const REACH = 4.2;

// Natural ground (a builder's material), and the dangerous blocks.
const GROUND = new Set(['dirt', 'grass_block', 'coarse_dirt', 'rooted_dirt', 'podzol', 'mycelium', 'sand', 'red_sand', 'gravel',
  'clay', 'snow_block', 'stone', 'cobblestone', 'deepslate', 'cobbled_deepslate', 'andesite', 'diorite', 'granite', 'tuff',
  'netherrack', 'end_stone', 'sandstone', 'red_sandstone', 'mud', 'dirt_path', 'farmland']);
const DANGER = new Set(['fire', 'soul_fire', 'magma_block', 'cactus', 'sweet_berry_bush', 'wither_rose', 'powder_snow', 'cobweb',
  'campfire', 'soul_campfire', 'lava']);
// Blocks with a block entity, which are never dug (a chest, a sign, a furnace...).
const BLOCK_ENTITY = /(chest|barrel|shulker_box|furnace|smoker|hopper|dispenser|dropper|_sign|_bed|banner|beacon|spawner|lectern|brewing_stand|enchanting_table|jukebox|bell|beehive|bee_nest|campfire|skull|_head|command_block|structure_block|jigsaw|conduit|end_gateway|end_portal|crafter|vault|trial_spawner|decorated_pot|chiseled_bookshelf|sculk_sensor|sculk_shrieker|sculk_catalyst|creaking_heart|comparator|daylight_detector)$/;

const classes = new Map();

// The class of a block state: open (a body passes), water, lava, danger, diggable, needsTool, log, leaves,
// ore, ground, tall, and digTicks (a bare hand on the ground: destroy time × 30 ticks, × 100 when it needs a tool; 0
// for an instant break).
export function terrainOf(stateId) {
  let info = classes.get(stateId);
  if (info !== undefined) {
    return info;
  }
  const state = stateId < 0 ? null : BlockState.fromId(stateId);
  const name = state ? state.kind : 'void';
  const water = name === 'water' || name === 'bubble_column' || state?.properties?.waterlogged === true;
  const lava = name === 'lava';
  const air = name === 'air' || name === 'cave_air' || name === 'void_air';
  const tall = /(_fence|_wall|_fence_gate)$/.test(name) && !/sign$/.test(name);
  const open = state === null ? false : air || state.shape === 'empty';
  const diggable = state !== null && state.diggable && !air && !state.liquid && !BLOCK_ENTITY.test(name) && state.hardness >= 0;
  const digTicks = !diggable ? Infinity : state.hardness === 0 ? 0 : Math.ceil(state.hardness * (state.requiresTool ? 100 : 30));
  info = {
    name, loaded: state !== null, air, open, water, lava, danger: DANGER.has(name) || lava, tall, diggable,
    needsTool: Boolean(state?.requiresTool), digTicks,
    log: /(_log|_stem|_wood|_hyphae)$/.test(name), leaves: /_leaves$/.test(name),
    ore: /_ore$/.test(name) || name === 'ancient_debris', ground: GROUND.has(name),
  };
  classes.set(stateId, info);
  return info;
}

// The state ids of a box round `centre` (dx, dz in -h..h, dy in lo..hi), read in one go.
export function readBox(client, centre, h, lo, hi) {
  const x0 = centre.x - h;
  const z0 = centre.z - h;
  const ids = client._op('stateIds', { x0, y0: centre.y + lo, z0, x1: centre.x + h, y1: centre.y + hi, z1: centre.z + h });
  const width = 2 * h + 1;
  return (x, y, z) => {
    const ix = x - x0;
    const iy = y - centre.y - lo;
    const iz = z - z0;
    if (ix < 0 || iz < 0 || iy < 0 || ix >= width || iz >= width || y > centre.y + hi) {
      return terrainOf(-1);
    }
    return terrainOf(ids[(iy * width + iz) * width + ix]);
  };
}

// The block a body stands in (0.2 above the feet).
export function feetOf(player) {
  const p = player.position();
  return new Vec3(Math.floor(p.x), Math.floor(p.y + 0.2), Math.floor(p.z));
}

function eyeDistance(player, position) {
  const eye = player.client.eyePosition();
  return eye.distanceTo(new Vec3(position.x + 0.5, position.y + 0.5, position.z + 0.5));
}

// findDig: the block worth digging within `radius` of the feet, one with a face open to the air (not under water) and
// not the one under the feet, scored by what it is (`want`: 'any' ores 12, logs 4, ground 5, leaves 0.5, else 1;
// 'ground' quick ground only; 'log' logs only), how near and how quick, plus a random part. Outside creative it leaves
// what a bare hand takes more than 160 ticks on, and with `want` other than 'any' what needs a tool.
export function findDig(archetype, radius, want) {
  const player = archetype.player;
  const client = archetype.client;
  const from = feetOf(player);
  const creative = client.gameMode() === 'creative';
  const yLo = want === 'log' ? -2 : -radius;
  const yHi = want === 'log' ? radius : Math.min(radius, 3);
  let cell;
  try {
    cell = readBox(client, from, radius + 1, yLo - 1, yHi + 1);
  } catch {
    return null;
  }
  let best = null;
  let bestScore = -Infinity;
  for (let dy = yLo; dy <= yHi; dy++) {
    for (let dx = -radius; dx <= radius; dx++) {
      for (let dz = -radius; dz <= radius; dz++) {
        if (dx === 0 && dz === 0 && dy === -1) {
          continue;
        }
        const x = from.x + dx;
        const y = from.y + dy;
        const z = from.z + dz;
        const t = cell(x, y, z);
        if (!t.diggable || t.open) {
          continue;
        }
        let value;
        if (want === 'log') {
          if (!t.log) {
            continue;
          }
          value = 10;
        } else if (want === 'ground') {
          if (!(t.ground && t.digTicks <= 40)) {
            continue;
          }
          value = 6;
        } else {
          value = t.ore ? 12 : t.log ? 4 : t.ground ? 5 : t.leaves ? 0.5 : 1;
        }
        if (!creative && t.digTicks > 160) {
          continue;
        }
        if (t.needsTool && !creative && !t.ore && want !== 'any') {
          continue;
        }
        if (!exposed(cell, x, y, z)) {
          continue;
        }
        const score = value - Math.sqrt(dx * dx + dy * dy + dz * dz) - t.digTicks / 40 + archetype.random();
        if (score > bestScore) {
          bestScore = score;
          best = new Vec3(x, y, z);
        }
      }
    }
  }
  return best;
}

const SIDES = [[0, 1, 0], [0, -1, 0], [1, 0, 0], [-1, 0, 0], [0, 0, 1], [0, 0, -1]];

function exposed(cell, x, y, z) {
  for (const [sx, sy, sz] of SIDES) {
    const t = cell(x + sx, y + sy, z + sz);
    if (t.loaded && t.open && !t.water) {
      return true;
    }
  }
  return false;
}

// A body's traits, drawn once a bot: how often it sprints, how fast it turns, its heading.
export function mindOf(archetype) {
  if (!archetype.mind) {
    archetype.mind = {
      sprintiness: 0.1 + archetype.random() * 0.6,
      turnSpeed: 8 + archetype.random() * 14,
      heading: archetype.random() * 360 - 180,
      misses: 0,
      walkTicks: 0,
      pauseTicks: 0,
      targetYaw: 0,
    };
  }
  return archetype.mind;
}

function wrapDegrees(degrees) {
  return degrees - 360 * Math.round(degrees / 360);
}

// Degrees a mouse count turns at vanilla's default sensitivity (0.5); turns go in whole counts.
export const DEGREES_PER_COUNT = 0.15;

// The eyes towards `yaw`, `pitch` (vanilla's degrees: yaw 0 faces +z), at most the turn speed a tick, as a mouse does.
// True once they are there: less than half a mouse count off, which no whole count gets closer to. The turn itself
// goes in whole counts: azalea's set_direction (LookDirection::update) rounds each change to a multiple of 0.15
// degrees.
export function aim(archetype, yaw, pitch, ticks = 1) {
  const mind = mindOf(archetype);
  const direction = archetype.client.direction();
  const most = mind.turnSpeed * ticks;
  const dy = Math.max(-most, Math.min(most, wrapDegrees(yaw - direction.yRot)));
  const dp = Math.max(-most, Math.min(most, pitch - direction.xRot));
  const counts = (degrees) => Math.trunc(Math.abs(degrees) / DEGREES_PER_COUNT + 0.5);
  if (counts(dy) === 0 && counts(dp) === 0) {
    return true;
  }
  archetype.client.setDirection(direction.yRot + dy, Math.max(-90, Math.min(90, direction.xRot + dp)));
  return false;
}

function inFluid(archetype) {
  const physics = archetype.client.physics();
  return physics.inWater || physics.inLava;
}

// Ticks until an event that happens with `chance` each tick (a geometric draw: the same odds as a roll every tick).
function ticksUntil(archetype, chance) {
  return 1 + Math.floor(Math.log(1 - archetype.random()) / Math.log(1 - chance));
}

// How often a standing bot looks whether it is in water: a quarter second is soon enough to keep a head above it, and
// a standing crowd of thousands wakes four times a second, not twenty.
const FLUID_CHECK_TICKS = 5;

// Stands for `ticks` (0: until the archetype stops), now and then glancing round (one tick in 80, up to 45 degrees
// aside and 15 up or down, turned to as a mouse turns) unless `look` is false, swimming up in water.
// `turnTo` ({ yaw, pitch }) is a look it turns to first, as a mouse turns (the afk player's nudge).
export async function idleTicks(archetype, ticks, { look = true, onTick = null, turnTo = null } = {}) {
  const client = archetype.client;
  client.stopMoving();
  let target = turnTo;
  let jumping = null;
  let glance = look ? ticksUntil(archetype, 1 / 80) : Infinity;
  let tick = 0;
  while ((ticks === 0 || tick < ticks) && !archetype.stopping) {
    if (tick >= glance) {
      target = { yaw: client.direction().yRot + (archetype.random() - 0.5) * 90, pitch: (archetype.random() - 0.5) * 30 };
      glance = tick + ticksUntil(archetype, 1 / 80);
    }
    if (tick % FLUID_CHECK_TICKS === 0) {
      const swim = inFluid(archetype);
      if (swim !== jumping) {
        client.setJumping(swim);
        jumping = swim;
      }
      onTick?.();
    }
    // Turning goes tick by tick; standing still wakes at the next fluid check or glance.
    let step = target !== null ? 1 : Math.max(1, Math.min(FLUID_CHECK_TICKS - (tick % FLUID_CHECK_TICKS), glance - tick));
    if (ticks !== 0) {
      step = Math.min(step, ticks - tick);
    }
    if (target !== null && aim(archetype, target.yaw, target.pitch)) {
      target = null;
    }
    await sleep(step * TICK_MILLIS);
    tick += step;
  }
}

// How many ticks the wander keys are held between looks at the body: every other tick keeps the jumps over what
// blocks it in time at a sprint, at half the work of every tick.
const WANDER_STEP_TICKS = 2;

// Wanders for `ticks` (0: until the archetype stops): a heading held 40-199 ticks, eased into as a mouse
// turns, a stop of 20-79 ticks before one heading in four; forward all the while, sprinting with the bot's sprintiness
// (a roll a tick) except in a heading's last second, jumping what blocks it and in water. No path finding.
export async function wanderTicks(archetype, ticks, { onTick = null } = {}) {
  const mind = mindOf(archetype);
  const client = archetype.client;
  const start = archetype.player.position();
  // What the keys hold now: 'stopped', 'walk' or 'sprint'.
  let keys = null;
  let jumping = null;
  const jump = (wanted) => {
    if (wanted !== jumping) {
      client.setJumping(wanted);
      jumping = wanted;
    }
  };
  try {
    for (let tick = 0; (ticks === 0 || tick < ticks) && !archetype.stopping; tick += WANDER_STEP_TICKS) {
      onTick?.();
      if (mind.pauseTicks > 0) {
        mind.pauseTicks = Math.max(0, mind.pauseTicks - WANDER_STEP_TICKS);
        if (keys !== 'stopped') {
          client.stopMoving();
          keys = 'stopped';
        }
        jump(inFluid(archetype));
        await sleep(WANDER_STEP_TICKS * TICK_MILLIS);
        continue;
      }
      if (mind.walkTicks <= 0) {
        mind.walkTicks = 40 + Math.floor(archetype.random() * 160);
        mind.targetYaw = archetype.random() * 360 - 180;
        if (Math.floor(archetype.random() * 4) === 0) {
          mind.pauseTicks = 20 + Math.floor(archetype.random() * 60);
        }
      }
      mind.walkTicks -= WANDER_STEP_TICKS;
      aim(archetype, mind.targetYaw, 0, WANDER_STEP_TICKS);
      const wanted = archetype.random() < mind.sprintiness && mind.walkTicks > 20 ? 'sprint' : 'walk';
      if (wanted !== keys) {
        if (wanted === 'sprint') {
          client.sprint(SprintDirection.Forward);
        } else {
          client.walk(WalkDirection.Forward);
        }
        keys = wanted;
      }
      const physics = client.physics();
      jump(physics.horizontalCollision || physics.inWater || physics.inLava);
      await sleep(WANDER_STEP_TICKS * TICK_MILLIS);
    }
  } finally {
    if (archetype.player.alive) {
      client.stopMoving();
      client.setJumping(false);
    }
  }
  const end = archetype.player.alive ? archetype.player.position() : start;
  return Math.hypot(end.x - start.x, end.z - start.z);
}

// A route's goal: within radius + 0.5 of the middle of block x, z at
// height y (the feet), or of the column with `xzOnly`.
export function blockGoal(x, y, z, radius, xzOnly = false) {
  return xzOnly ? new XZRadiusGoal(x + 0.5, z + 0.5, radius + 0.5) : new RadiusGoal(new Vec3(x + 0.5, y, z + 0.5), radius + 0.5);
}

// Walks a route to `goal` for at most `ticks`; 'arrived' or why not. A route that fails counts a miss (three in a row
// and the next choice is a little walk about instead, as a lost player does).
export async function goRoute(archetype, goal, ticks, { allowMining = false } = {}) {
  const client = archetype.client;
  const timer = setTimeout(() => client.stopPathfinding(true), ticks * TICK_MILLIS);
  let outcome;
  try {
    const result = await client.goto(goal, { allowMining });
    outcome = result.reached ? 'arrived' : 'not reached';
  } catch (failure) {
    outcome = failure.message ?? String(failure);
  } finally {
    clearTimeout(timer);
  }
  const mind = mindOf(archetype);
  if (outcome === 'arrived') {
    mind.misses = 0;
  } else {
    mind.misses++;
  }
  return outcome;
}

// After three failed routes, a walk about of 60-159 ticks instead of the next choice. True when it did.
export async function lostWalk(archetype) {
  const mind = mindOf(archetype);
  if (mind.misses < 3) {
    return false;
  }
  mind.misses = 0;
  archetype.count('lost-walk');
  await wanderTicks(archetype, 60 + Math.floor(archetype.random() * 100));
  return true;
}

// exploreLeg: `min`..`max` blocks on along the bot's heading, which drifts up to 40 degrees a leg (and points home,
// give or take 30, past `radius` of `home`); reached within 4 blocks, given 12 ticks a block and 400 more.
export async function exploreLeg(archetype, min, max, { radius = 0, home = null } = {}) {
  const mind = mindOf(archetype);
  const here = archetype.player.position();
  mind.heading += (archetype.random() - 0.5) * 80;
  if (radius > 0 && home) {
    const dx = here.x - home.x;
    const dz = here.z - home.z;
    if (dx * dx + dz * dz > radius * radius) {
      mind.heading = (Math.atan2(dx, -dz) * 180) / Math.PI + (archetype.random() - 0.5) * 60;
    }
  }
  const distance = min + archetype.random() * (max - min);
  const rad = (mind.heading * Math.PI) / 180;
  const x = Math.floor(here.x - Math.sin(rad) * distance);
  const z = Math.floor(here.z + Math.cos(rad) * distance);
  return archetype.act('explore', () => goRoute(archetype, blockGoal(x, 0, z, 4, true), Math.round(distance * 12 + 400)));
}

// digTask on `position` for at most `ticks`: a route into reach (one that digs its way for a miner), then the dig.
// Once it is dug, a builder or lumberjack (`pickUp`) walks onto where it was to pick up the drop, as a player reaches
// for its loot; a miner goes straight on to its next choice. Resolves true when the block was dug.
export async function digTask(archetype, position, ticks, { allowMining = false, pickUp = false } = {}) {
  const player = archetype.player;
  const until = Date.now() + ticks * TICK_MILLIS;
  if (eyeDistance(player, position) > REACH) {
    const outcome = await archetype.act('approach', () => goRoute(archetype, blockGoal(position.x, position.y, position.z, 2), Math.max(1, Math.round((until - Date.now()) / TICK_MILLIS)), { allowMining }));
    if (outcome !== 'arrived' || eyeDistance(player, position) > REACH) {
      archetype.count('out-of-reach');
      return false;
    }
  }
  const block = player.blockAt(position);
  if (!block || block.isAir() || !block.diggable) {
    return false;
  }
  const dug = await archetype.act('dig', () => player.dig(block));
  if (!dug) {
    archetype.count('cut-short');
    return false;
  }
  archetype.count('dug');
  if (pickUp && archetype.client.gameMode() !== 'creative') {
    await archetype.act('pick-up', () => goRoute(archetype, blockGoal(position.x, position.y, position.z, 1), 100));
  }
  return true;
}

// tunnel: when there is nothing to dig in sight, a player branch-mines: along its heading (to the nearest axis,
// turning 90 degrees one time in three), a step down each block until `depth` (12 to 51, at most 2 under its feet, not
// within 6 of the world's floor), then level, 12 to 23 blocks; it stops short of a hole, water, lava or what is not
// loaded. Each step digs what is in its way (nearest the head first), then walks into it. Resolves the steps walked.
export async function tunnel(archetype, { minY = -64, ticks = 1200 } = {}) {
  const mind = mindOf(archetype);
  const player = archetype.player;
  const client = archetype.client;
  if (Math.floor(archetype.random() * 3) === 0) {
    mind.heading += archetype.random() < 0.5 ? 90 : -90;
  }
  const feet = feetOf(player);
  const depth = Math.max(minY + 6, Math.min(feet.y - 2, 12 + Math.floor(archetype.random() * 40)));
  const length = 12 + Math.floor(archetype.random() * 12);
  const h = ((mind.heading + 45) % 360 + 360) % 360;
  const [ax, az] = h < 90 ? [0, 1] : h < 180 ? [-1, 0] : h < 270 ? [0, -1] : [1, 0];
  let cell;
  try {
    cell = readBox(client, feet, length + 1, -length - 2, 3);
  } catch {
    return 0;
  }
  const steps = [];
  let y = feet.y;
  for (let n = 0; n < length; n++) {
    if (y > depth) {
      y--;
    }
    const x = feet.x + ax * (n + 1);
    const z = feet.z + az * (n + 1);
    const below = cell(x, y - 1, z);
    if (!below.loaded || below.open || below.water || below.danger || below.tall) {
      break;
    }
    let wet = false;
    for (const dy of [0, 1, 2]) {
      const t = cell(x, y + dy, z);
      if (t.water || t.danger || !t.loaded) {
        wet = true;
      }
    }
    if (wet) {
      break;
    }
    steps.push(new Vec3(x, y, z));
  }
  if (steps.length === 0) {
    mind.misses++;
    archetype.count('tunnel-blocked');
    return 0;
  }
  const until = Date.now() + ticks * TICK_MILLIS;
  let walked = 0;
  let from = feet;
  for (const step of steps) {
    if (archetype.stopping || Date.now() > until) {
      break;
    }
    // The head's cell when climbing or going down, then the step's upper and lower cell.
    const cells = [];
    if (step.y > from.y) {
      cells.push(from.offset(0, 2, 0));
    } else if (step.y < from.y) {
      cells.push(step.offset(0, 2, 0));
    }
    cells.push(step.offset(0, 1, 0), step);
    for (const position of cells) {
      const block = player.blockAt(position);
      if (!block || block.isAir() || block.shape === 'empty' || block.liquid) {
        continue;
      }
      if (!block.diggable) {
        archetype.count('tunnel-blocked');
        return walked;
      }
      if (await archetype.act('tunnel', () => player.dig(block))) {
        archetype.count('dug');
      }
    }
    const outcome = await player.goto(step.offset(0.5, 0, 0.5), 0.8, 4000);
    if (outcome !== 'arrived') {
      mind.misses++;
      return walked;
    }
    walked++;
    from = step;
  }
  mind.misses = 0;
  return walked;
}

// findPlace: the next block of a builder's site round `anchor`: an air cell in reach (the middle column and a ring 2-3
// blocks out, up to 4 high: walls and a pillar, the middle left open), not where the bot stands, next to something
// solid to click on; the lowest first, then the nearest the middle. { against, face, location } or null.
export function findPlace(archetype, anchor) {
  const player = archetype.player;
  const pos = player.position();
  let cell;
  try {
    cell = readBox(archetype.client, anchor, 4, -1, 5);
  } catch {
    return null;
  }
  const faces = [['down', 0, -1, 0], ['north', 0, 0, -1], ['south', 0, 0, 1], ['west', -1, 0, 0], ['east', 1, 0, 0], ['up', 0, 1, 0]];
  const opposite = { down: 'up', up: 'down', north: 'south', south: 'north', west: 'east', east: 'west' };
  let best = null;
  let bestScore = Infinity;
  for (let dy = 0; dy <= 4; dy++) {
    for (let dx = -3; dx <= 3; dx++) {
      for (let dz = -3; dz <= 3; dz++) {
        if (Math.abs(dx) < 2 && Math.abs(dz) < 2 && Math.abs(dx) + Math.abs(dz) !== 0) {
          continue;
        }
        const t = new Vec3(anchor.x + dx, anchor.y + dy, anchor.z + dz);
        if (cell(t.x, t.y, t.z).name !== 'air') {
          continue;
        }
        if (t.x < pos.x + 0.3 && t.x + 1 > pos.x - 0.3 && t.z < pos.z + 0.3 && t.z + 1 > pos.z - 0.3 && t.y < pos.y + 1.8 && t.y + 1 > pos.y) {
          continue;
        }
        if (eyeDistance(player, t) > REACH) {
          continue;
        }
        for (const [name, nx, ny, nz] of faces) {
          const against = cell(t.x + nx, t.y + ny, t.z + nz);
          if (!against.loaded || against.open || against.tall || against.water) {
            continue;
          }
          const score = dy * 10 + Math.abs(dx) + Math.abs(dz);
          if (score < bestScore) {
            bestScore = score;
            best = { target: t, against: new Vec3(t.x + nx, t.y + ny, t.z + nz), face: opposite[name] };
          }
          break;
        }
      }
    }
  }
  return best;
}
