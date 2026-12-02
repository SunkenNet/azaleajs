// The drifter (`survival` up to 0.1.1; no progression): roams round its home, and every tick rolls once to mine
// (`mineProbability`, a break attempt on the nearest solid block) or, when hungry with food in its hotbar, to eat
// (`eatProbability`); at night it keeps closer to home (max(8, homeRadius / 4)), mines less and eats more. Its home is where it spawned, or with `teleportToHome` a spot
// hashed from its name within `worldBorder` blocks of 0,0, where it is sent on spawn (it needs op).
import { Archetype } from 'azaleajs:archetype';
import { Vec3 } from 'azaleajs:vec3';
import { sleep } from 'azaleajs:player';
import { readBox } from 'azaleajs:routines';

const MASK = (1n << 64n) - 1n;

// A 32-bit string hash: h = 31 * h + each UTF-16 unit, wrapping.
function stringHash(text) {
  let hash = 0;
  for (let index = 0; index < text.length; index++) {
    hash = (Math.imul(hash, 31) + text.charCodeAt(index)) | 0;
  }
  return hash;
}

// murmur3's 64-bit finaliser on a sign-extended int, then its absolute value as a signed 64-bit number.
function mix(value) {
  let h = BigInt.asUintN(64, BigInt(value));
  h ^= h >> 33n;
  h = (h * 0xff51afd7ed558ccdn) & MASK;
  h ^= h >> 33n;
  h = (h * 0xc4ceb9fe1a85ec53n) & MASK;
  h ^= h >> 33n;
  const signed = BigInt.asIntN(64, h);
  // The minimum has no positive counterpart and stays negative.
  return signed < 0n && signed !== -(1n << 63n) ? -signed : signed;
}

// A bot's home from its name: a block within `worldBorder` blocks of 0,0 on each axis, the same for the same name.
export function hashedHome(name, worldBorder) {
  const span = BigInt(worldBorder * 2 + 1);
  const hash = BigInt(stringHash(name));
  const x = Number(BigInt.asIntN(32, mix(hash) % span)) - worldBorder;
  const z = Number(BigInt.asIntN(32, mix(hash ^ 0x9e3779b97f4a7c15n) % span)) - worldBorder;
  return { x, z };
}

// A roam target: a block within `radius` of `around` on each axis (a square), at the bot's own height; on the ground
// there when the column is loaded.
export function roamTarget(archetype, around, radius) {
  const r = Math.max(0, Math.floor(radius));
  const x = Math.floor(around.x) + Math.floor(archetype.random() * (2 * r + 1)) - r;
  const z = Math.floor(around.z) + Math.floor(archetype.random() * (2 * r + 1)) - r;
  const y = Math.floor(archetype.player.position().y);
  const point = new Vec3(x + 0.5, y, z + 0.5);
  return archetype.player.groundNear(point) ?? point;
}

// Night by the day clock: ticks 13000 to 23000 of the day.
export function isNight(dayTime) {
  const time = ((dayTime % 24000) + 24000) % 24000;
  return time >= 13000 && time < 23000;
}

// The first block, scanning dy -2..2, then dx and dz -r..r, that is a solid floor and not a hazard; and the face of
// it that points at the bot.
function nearbySolidBlock(archetype, radius) {
  const here = archetype.player.position();
  const feet = new Vec3(Math.trunc(here.x), Math.floor(here.y), Math.trunc(here.z));
  let cell;
  try {
    cell = readBox(archetype.client, feet, radius, -2, 2);
  } catch {
    return null;
  }
  for (let dy = -2; dy <= 2; dy++) {
    for (let dx = -radius; dx <= radius; dx++) {
      for (let dz = -radius; dz <= radius; dz++) {
        const t = cell(feet.x + dx, feet.y + dy, feet.z + dz);
        if (t.loaded && !t.open && !t.tall && !t.water && !t.danger) {
          const face = Math.abs(dy) >= Math.abs(dx) && Math.abs(dy) >= Math.abs(dz) ? (dy > 0 ? 'down' : 'up')
            : Math.abs(dx) >= Math.abs(dz) ? (dx > 0 ? 'west' : 'east') : (dz > 0 ? 'north' : 'south');
          return { position: new Vec3(feet.x + dx, feet.y + dy, feet.z + dz), face };
        }
      }
    }
  }
  return null;
}

export class Drifter extends Archetype {
  static id = 'drifter';
  static description = 'roams round home, mines and eats by chance each tick, closer to home at night';
  static defaults = {
    homeRadius: 128, mineProbability: 0.05, eatProbability: 0.02, tickMillis: 50, changeMillis: 30000,
    teleportToHome: false, worldBorder: 2500,
  };

  async setup() {
    if (!this.options.teleportToHome) {
      return;
    }
    // 1.5 s after spawn, spreadplayers puts the bot on the ground at its home at once (a /tp from high up would drop it
    // a long way with real physics).
    const home = hashedHome(this.name, this.options.worldBorder);
    await this.pause(1500);
    this.player.command('spreadplayers ' + home.x + ' ' + home.z + ' 0 1 false ' + this.name);
    const until = Date.now() + 10000;
    while (!this.stopping && Date.now() < until) {
      const here = this.player.position();
      if (Math.hypot(here.x - home.x - 0.5, here.z - home.z - 0.5) < 4) {
        this.home = here;
        this.count('home');
        return;
      }
      await this.pause(250);
    }
    this.count('home-missed');
  }

  // One roam target, walked to while every tick (`tickMillis`) rolls once: under the mine chance it tries to break the
  // first solid block within 4 (a start and a finish of digging at once); under the mine plus eat chance, when hungry
  // (food under 18) with food in the hotbar, it eats it; else it roams on. At night the mine chance is 0.3 times, the
  // eat chance 1.5 times, and the roam radius max(8, homeRadius / 4). A target is kept until it is reached,
  // `changeMillis` passes or the walk gives up.
  async step() {
    const radius = (night) => (night ? Math.max(8, Math.floor(this.options.homeRadius / 4)) : this.options.homeRadius);
    const target = roamTarget(this, this.home, radius(isNight(this.client.time.dayTime)));
    let outcome = null;
    const walk = this.act('roam', () => this.player.gotoXZ(target.x, target.z, 1, this.options.changeMillis)).then((value) => {
      outcome = value;
    });
    while (outcome === null && !this.stopping) {
      await sleep(this.options.tickMillis);
      this.tick();
    }
    await walk;
    this.count(outcome === 'arrived' ? 'arrived' : 'gave-up');
  }

  // One tick's roll.
  tick() {
    if (this.stopping) {
      return;
    }
    const night = isNight(this.client.time.dayTime);
    const mineChance = this.options.mineProbability * (night ? 0.3 : 1);
    const eatChance = this.options.eatProbability * (night ? 1.5 : 1);
    const roll = this.random();
    if (roll < mineChance) {
      this.attemptMine();
      return;
    }
    if (roll < mineChance + eatChance && this.player.food() < 18) {
      this.attemptEat();
    }
  }

  attemptMine() {
    const block = nearbySolidBlock(this, 4);
    if (block === null) {
      return;
    }
    const { position, face } = block;
    this.actions++;
    this.count('mine');
    this.client._op('playerAction', { action: 'start', x: position.x, y: position.y, z: position.z, face });
    this.client._op('playerAction', { action: 'finish', x: position.x, y: position.y, z: position.z, face });
  }

  // The hotbar's food selected, then a use of it (UseItem).
  attemptEat() {
    const menu = this.client.inventory();
    let slot = -1;
    for (let index = 0; index < 9; index++) {
      const item = menu.slots[36 + index];
      if (item && item.food !== null) {
        slot = index;
        break;
      }
    }
    if (slot < 0) {
      return;
    }
    this.actions++;
    this.count('eat');
    if (slot !== this.client.selectedHotbarSlot()) {
      this.client.setSelectedHotbarSlot(slot);
    }
    this.client._op('rawUseItem', {});
  }
}
