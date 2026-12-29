// What a bot notices, the way a player would, kept in a memory that is bounded and fades:
//
//   sight    entities in front of it (a field of view, not behind its head) and not behind blocks, within sightRange;
//            anything within feelRange is noticed whichever way it faces. Each one is seen as its class, tier and
//            flags from the shared class table (azaleajs:classes): a creeper is "hostile, tier 8, explodes", never a
//            name to look up. Projectiles in flight are checked for whether they are on course to hit it.
//   the world  one scan per think (azaleajs_engine::classes, a single native call) of a box round the feet: what it
//            stands in and next to (lava, fire, water over the eyes, a cliff edge, the drop under it), the light,
//            the sky, counts of each block class it can see and the best few spots of each. The best K spots of
//            each class it has seen are kept (places): a diamond vein displaces a coal seam, a second coal seam does
//            not. It sees what a player on that screen could: blocks with a face to the air, in the light (in the
//            dark only darkRange round it), along a clear line from its eyes.
//   hearing  sounds the server plays, classified (a creeper's fuse, an explosion, a shot, thunder, a raid horn, the
//            warden, hurt and death sounds, doors and chests, a mob's idle sound as that mob's class), and the arm
//            swings of players around it; the ones worth a look become disturbances
//   pain     every hit it takes, and who dealt it: an attacker is held a grudge against for grudgeMillis, and a
//            neutral mob or a player that hurt it is scored as hostile by this bot (its `provoked` bit)
//   chat     its name said by someone else
//   body     health, hunger and saturation, air, on fire, mob effects, falling, water and lava, the wear of what it
//            holds, free inventory slots, its XP level, day or night, rain and thunder, its dimension
//
// Memory is fixed-size typed arrays (entities: `memorySize` slots, default 32; places: `placesPerClass` per class,
// default 8; sounds: 8): a full entity memory drops its lowest score, tier x recency x nearness, so a tier-9 threat
// far away outlives a chicken underfoot (the tier counts squared). A Perception object is reused from think to think. A Brain (azaleajs:brain)
// asks for a Perception every time it thinks; any archetype can read one with this.perceive().
import { Vec3 } from 'azaleajs:vec3';
import { classesNow, classOf, tierOf, CLASS, FLAG, KINDS } from 'azaleajs:classes';

const SENSE_DEFAULTS = {
  sightRange: 48,
  fieldOfView: 140,
  feelRange: 4,
  hearingRange: 24,
  memoryMillis: 30000,
  grudgeMillis: 60000,
  disturbanceMillis: 20000,
  hurtMillis: 5000,
  mentionMillis: 15000,
  // Bounded memory.
  memorySize: 32,
  placesPerClass: 8,
  // The world scan: half its width, how far down and up, spots per class, lines of sight, sight in the dark; a scan
  // at most every scanMillis, and none while the bot has not moved or turned and no block near it changed.
  scan: true,
  scanRadius: 8,
  scanDown: 4,
  scanUp: 4,
  scanPerClass: 2,
  scanRays: 24,
  darkRange: 5,
  scanMillis: 1000,
};
const EYE_HEIGHT = 1.62;
const DISTURBANCES_KEPT = 20;
const SOUNDS_KEPT = 8;
const IGNORED_SOUNDS = ['music', 'ambient', 'weather', 'block.note_block', 'entity.player.breath', 'ui.'];
// Nearby players often play the same step sound in succession. Only the name filter is shared.
let lastSoundName = null;
let lastIgnored = false;
function ignoreSound(name) {
  if (name !== lastSoundName) {
    lastIgnored = IGNORED_SOUNDS.some((part) => name.includes(part));
    lastSoundName = name;
  }
  return lastIgnored;
}

const HOSTILE_DANGER = 0.5;
const SPEAKER = /^(?:<([A-Za-z0-9_]{3,16})>|(?:\[[^\]]*\]\s*)*([A-Za-z0-9_]{3,16})\s*[:»>])\s/;
const NPC_NAMES = new Set(['villager', 'wandering_trader', 'armor_stand', 'mannequin', 'interaction']);

// The scan answer's layout (azaleajs_engine::classes OUT_*).
export const SCAN = {
  COUNTS: 0, LIGHT_BLOCK: 16, SKY: 17, DROP: 18, HAZARDS: 19, EDGES: 20, DEEPEST: 21, HAZARD: 22, WATER_DEPTH: 26,
  READ: 27, TOP_COUNT: 29, TOP: 30,
};
// Hazard bits of `perception.hazards`.
export const HAZARD = {
  LAVA_NEAR: 1, LAVA_CLOSE: 2, FIRE: 4, EYES_IN_WATER: 8, POWDER_SNOW: 16, PRICKLY: 32, MAGMA: 64, SUFFOCATING: 128,
  FEET_IN_WATER: 256, LAVA_BELOW: 512,
};
// The block classes whose best spots are remembered.
const PLACE_CLASSES = ['resource', 'hazard', 'liquid', 'container', 'workstation', 'crop', 'bed', 'portal', 'spawner'];
// Hazards that mean a scan on every think, not once a second.
const URGENT = HAZARD.LAVA_NEAR | HAZARD.FIRE | HAZARD.EYES_IN_WATER | HAZARD.LAVA_BELOW | HAZARD.SUFFOCATING | HAZARD.POWDER_SNOW;

// Sound kinds, by what the sound's name says.
export const SOUND_KINDS = ['other', 'fuse', 'explosion', 'shot', 'thunder', 'raid', 'warden', 'hurt', 'death', 'container',
  'door', 'portal', 'mob', 'step'];
const SOUND_RULES = [
  [/^entity\.(creeper|tnt)\.primed$/, 'fuse'],
  [/explode/, 'explosion'],
  [/(\.shoot$|arrow\.shoot|crossbow\.(shoot|loading)|\.spit$|blaze\.shoot|ghast\.(warn|shoot)|breeze\.shoot)/, 'shot'],
  [/lightning_bolt\.thunder/, 'thunder'],
  [/raid\.horn/, 'raid'],
  [/^entity\.warden\./, 'warden'],
  [/\.hurt($|_)/, 'hurt'],
  [/\.death$/, 'death'],
  [/(chest|barrel|shulker_box)\.(open|close)/, 'container'],
  [/(door|trapdoor|fence_gate)\.(open|close)/, 'door'],
  [/portal/, 'portal'],
  [/^entity\.[a-z_]+\.(ambient|growl|hiss|angry|scream|stare)/, 'mob'],
  [/\.step$/, 'step'],
];
const soundKinds = new Map();

// The kind of a sound by its name (kept per name).
export function soundKind(name) {
  let kind = soundKinds.get(name);
  if (kind === undefined) {
    kind = SOUND_KINDS.indexOf('other');
    for (const [pattern, label] of SOUND_RULES) {
      if (pattern.test(name)) {
        kind = SOUND_KINDS.indexOf(label);
        break;
      }
    }
    soundKinds.set(name, kind);
  }
  return kind;
}

// The memory bits of an entity slot.
const VISIBLE = 1;
const GONE = 2;
const SEARCHED = 4;
const PROVOKED = 8;

// One remembered entity as the behaviours read it: a view of a memory slot (the same object for the slot's life, its
// fields read from the typed arrays), so a perception allocates nothing per entity.
class Recall {
  constructor(memory, slot) {
    this.memory = memory;
    this.slot = slot;
    this.entity = null;
    this.name = null;
    this.kind = 'other';
    this.position = new Vec3(0, 0, 0);
    this.distance = Infinity;
    this.danger = 0;
  }

  get id() {
    return this.memory.ids[this.slot];
  }

  get record() {
    return this.memory.records[this.slot];
  }

  get class() {
    return KINDS.entity.classes[classOf(this.memory.records[this.slot])];
  }

  get tier() {
    return tierOf(this.memory.records[this.slot]);
  }

  // Whether the entity's type has the flag ('ranged', 'explodes', 'flies', 'swims', 'undead', 'lookProvoked',
  // 'breeds', 'trades').
  has(flag) {
    return (this.memory.records[this.slot] & FLAG.entity[flag]) !== 0;
  }

  get seenAt() {
    return this.memory.seconds(this.memory.seen[this.slot]);
  }

  set seenAt(millis) {
    this.memory.seen[this.slot] = this.memory.stamp(millis);
  }

  get hurtAt() {
    return this.memory.seconds(this.memory.hurt[this.slot]);
  }

  set hurtAt(millis) {
    this.memory.hurt[this.slot] = this.memory.stamp(millis);
  }

  get hurtMe() {
    return this.memory.hurtCount[this.slot];
  }

  set hurtMe(count) {
    this.memory.hurtCount[this.slot] = Math.min(255, count);
  }

  get visible() {
    return (this.memory.bits[this.slot] & VISIBLE) !== 0;
  }

  set visible(value) {
    this.memory.flag(this.slot, VISIBLE, value);
  }

  get gone() {
    return (this.memory.bits[this.slot] & GONE) !== 0;
  }

  set gone(value) {
    this.memory.flag(this.slot, GONE, value);
  }

  get searched() {
    return (this.memory.bits[this.slot] & SEARCHED) !== 0;
  }

  set searched(value) {
    this.memory.flag(this.slot, SEARCHED, value);
  }

  // A neutral mob or a player that turned on this bot: hostile to it, whatever its class says.
  get provoked() {
    return (this.memory.bits[this.slot] & PROVOKED) !== 0;
  }

  set provoked(value) {
    this.memory.flag(this.slot, PROVOKED, value);
  }
}

// What an entity scores (EntityMemory.score) the moment it is seen, this far off.
function worthOf(record, dx, dy, dz) {
  const tier = tierOf(record) + 1;
  return (tier * tier) / (1 + Math.sqrt(dx * dx + dy * dy + dz * dz) / 16);
}

// What the slots of a memory score while one look or claim lasts (EntityMemory.rank): scratch that all memories share.
let slotScores = new Float64Array(32);

// Remembered entities, struct-of-arrays: id, class record, bits, position, seen-at, hurt-at, hits taken from it.
// Times are seconds since the memory was made, as float32.
export class EntityMemory {
  constructor(capacity = 32) {
    this.capacity = capacity;
    this.ids = new Int32Array(capacity).fill(-1);
    this.records = new Uint16Array(capacity);
    this.bits = new Uint8Array(capacity);
    this.hurtCount = new Uint8Array(capacity);
    this.xyz = new Float32Array(capacity * 3);
    this.seen = new Float32Array(capacity);
    this.hurt = new Float32Array(capacity);
    // The slot that scores lowest, as last ranked.
    this.worst = 0;
    this.views = [];
    for (let slot = 0; slot < capacity; slot++) {
      this.views.push(new Recall(this, slot));
    }
    this.size = 0;
    this.base = Date.now();
  }

  // Bytes of state (the typed arrays).
  get bytes() {
    return this.capacity * (4 + 2 + 1 + 1 + 12 + 4 + 4);
  }

  stamp(millis) {
    return millis <= 0 ? 0 : (millis - this.base) / 1000 + 1e-3;
  }

  seconds(stamp) {
    return stamp <= 0 ? 0 : this.base + stamp * 1000;
  }

  flag(slot, bit, on) {
    this.bits[slot] = on ? this.bits[slot] | bit : this.bits[slot] & ~bit;
  }

  slotOf(id) {
    return this.ids.indexOf(id);
  }

  get(id) {
    const slot = this.slotOf(id);
    return slot < 0 ? undefined : this.views[slot];
  }

  has(id) {
    return this.slotOf(id) >= 0;
  }

  // What a slot is worth keeping: tier x recency x nearness, a grudge or provocation counted as a high tier.
  score(slot, now, x, y, z) {
    const tier = this.hurtCount[slot] > 0 || (this.bits[slot] & PROVOKED) ? 15 : tierOf(this.records[slot]);
    const age = (now - this.seconds(Math.max(this.seen[slot], this.hurt[slot]))) / 1000;
    const dx = this.xyz[slot * 3] - x;
    const dy = this.xyz[slot * 3 + 1] - y;
    const dz = this.xyz[slot * 3 + 2] - z;
    const distance = Math.sqrt(dx * dx + dy * dy + dz * dz);
    // The tier counts twice over: what is dangerous is worth keeping far off, what is not only close by.
    return (tier + 1) * (tier + 1) * (1 / (1 + age / 10)) * (1 / (1 + distance / 16));
  }

  // Scores every slot, a free one below all others. A look ranks once and rescores the slots it changes: in a crowd
  // nearly everything in sight is turned down by the same worst slot.
  rank(now, here) {
    if (slotScores.length < this.capacity) {
      slotScores = new Float64Array(this.capacity);
    }
    for (let slot = 0; slot < this.capacity; slot++) {
      slotScores[slot] = this.ids[slot] === -1 ? -Infinity : this.score(slot, now, here.x, here.y, here.z);
    }
    this.findWorst();
  }

  rescore(slot, now, here) {
    const lowest = slotScores[this.worst];
    const score = this.score(slot, now, here.x, here.y, here.z);
    slotScores[slot] = score;
    if (slot === this.worst) {
      this.findWorst();
    } else if (score < lowest || (score === lowest && slot < this.worst)) {
      this.worst = slot;
    }
  }

  findWorst() {
    let worst = 0;
    for (let slot = 1; slot < this.capacity; slot++) {
      if (slotScores[slot] < slotScores[worst]) {
        worst = slot;
      }
    }
    this.worst = worst;
  }

  // The slot for this entity: its own, a free one, else the one with the lowest score (unless the newcomer scores
  // lower still: then -1, and it is not remembered).
  claim(id, record, now, here, x, y, z) {
    const slot = this.slotOf(id);
    if (slot >= 0) {
      return slot;
    }
    this.rank(now, here);
    return this.take(id, record, worthOf(record, x - here.x, y - here.y, z - here.z));
  }

  // The worst slot (as ranked) for a newcomer that scores `worth`, or -1 when that is no more than the slot scores.
  take(id, record, worth) {
    const slot = this.worst;
    if (!(worth > slotScores[slot])) {
      return -1;
    }
    this.release(slot);
    this.ids[slot] = id;
    this.records[slot] = record;
    this.bits[slot] = 0;
    this.hurtCount[slot] = 0;
    this.seen[slot] = 0;
    this.hurt[slot] = 0;
    this.size++;
    return slot;
  }

  release(slot) {
    if (this.ids[slot] === -1) {
      return;
    }
    this.ids[slot] = -1;
    this.views[slot].entity = null;
    this.size--;
  }

  delete(id) {
    const slot = this.slotOf(id);
    if (slot >= 0) {
      this.release(slot);
    }
  }

  clear() {
    for (let slot = 0; slot < this.capacity; slot++) {
      this.release(slot);
    }
  }

  // The views of the remembered entities (a fresh array: for tests and tools, not the per-think path).
  values() {
    const out = [];
    for (let slot = 0; slot < this.capacity; slot++) {
      if (this.ids[slot] !== -1) {
        out.push(this.views[slot]);
      }
    }
    return out;
  }

  setPosition(slot, x, y, z) {
    this.xyz[slot * 3] = x;
    this.xyz[slot * 3 + 1] = y;
    this.xyz[slot * 3 + 2] = z;
    this.views[slot].position.set(x, y, z);
  }
}

// The best K spots of each block class seen: class slots of tier, x, y, z and when.
export class PlaceMemory {
  constructor(perClass = 8, classes = PLACE_CLASSES) {
    this.perClass = perClass;
    this.classNames = classes;
    this.index = new Int8Array(16).fill(-1);
    classes.forEach((name, index) => {
      this.index[CLASS.block[name]] = index;
    });
    const size = classes.length * perClass;
    this.tiers = new Int8Array(size).fill(-1);
    this.xz = new Int32Array(size * 2);
    this.ys = new Int16Array(size);
    this.seen = new Float32Array(size);
    this.base = Date.now();
  }

  get bytes() {
    return this.tiers.length * (1 + 8 + 2 + 4);
  }

  // Takes a spot of class `classIndex`: the same spot or one within 2 of a spot of the same tier refreshes it; a
  // free slot takes it; else it replaces the worst spot (lowest tier, then farthest from `here`) when its tier is
  // higher, or the same tier and the worst one is over 48 blocks away and twice as far as this one.
  note(classIndex, tier, x, y, z, here, now) {
    const at = this.index[classIndex];
    if (at < 0) {
      return false;
    }
    const start = at * this.perClass;
    const stamp = (now - this.base) / 1000 + 1e-3;
    let free = -1;
    let worst = -1;
    let worstTier = 99;
    let worstDistance = -1;
    for (let slot = start; slot < start + this.perClass; slot++) {
      const known = this.tiers[slot];
      if (known < 0) {
        if (free < 0) {
          free = slot;
        }
        continue;
      }
      const sx = this.xz[slot * 2];
      const sz = this.xz[slot * 2 + 1];
      const sy = this.ys[slot];
      if (known === tier && Math.abs(sx - x) <= 2 && Math.abs(sy - y) <= 2 && Math.abs(sz - z) <= 2) {
        this.seen[slot] = stamp;
        return false;
      }
      const distance = Math.hypot(sx - here.x, sy - here.y, sz - here.z);
      if (known < worstTier || (known === worstTier && distance > worstDistance)) {
        worst = slot;
        worstTier = known;
        worstDistance = distance;
      }
    }
    let slot = free;
    if (slot < 0) {
      const distance = Math.hypot(x - here.x, y - here.y, z - here.z);
      const better = tier > worstTier || (tier === worstTier && worstDistance > 48 && worstDistance > 2 * distance);
      if (!better) {
        return false;
      }
      slot = worst;
    }
    this.tiers[slot] = tier;
    this.xz[slot * 2] = x;
    this.xz[slot * 2 + 1] = z;
    this.ys[slot] = y;
    this.seen[slot] = stamp;
    return true;
  }

  // The nearest remembered spot of a class (a name) with a tier in [minTier, maxTier]: { x, y, z, tier, seenAt }, or
  // null. `accept(x, y, z)` can turn a spot down (a goal that knows it is used up).
  nearest(className, from, { minTier = 0, maxTier = 15, accept = null } = {}) {
    const at = this.index[CLASS.block[className]];
    if (at === undefined || at < 0) {
      return null;
    }
    let best = null;
    let bestDistance = Infinity;
    for (let slot = at * this.perClass; slot < (at + 1) * this.perClass; slot++) {
      const tier = this.tiers[slot];
      if (tier < 0 || tier < minTier || tier > maxTier) {
        continue;
      }
      const x = this.xz[slot * 2];
      const y = this.ys[slot];
      const z = this.xz[slot * 2 + 1];
      if (accept && !accept(x, y, z)) {
        continue;
      }
      const distance = Math.hypot(x - from.x, y - from.y, z - from.z);
      if (distance < bestDistance) {
        bestDistance = distance;
        best = { x, y, z, tier, distance, seenAt: this.base + this.seen[slot] * 1000 };
      }
    }
    return best;
  }

  // Every remembered spot of a class, nearest first.
  list(className, from) {
    const out = [];
    const at = this.index[CLASS.block[className]];
    if (at === undefined || at < 0) {
      return out;
    }
    for (let slot = at * this.perClass; slot < (at + 1) * this.perClass; slot++) {
      if (this.tiers[slot] >= 0) {
        const x = this.xz[slot * 2];
        const y = this.ys[slot];
        const z = this.xz[slot * 2 + 1];
        out.push({ x, y, z, tier: this.tiers[slot], distance: Math.hypot(x - from.x, y - from.y, z - from.z) });
      }
    }
    return out.sort((a, b) => a.distance - b.distance);
  }

  // Forgets a spot (it was mined, or is not what it was).
  forget(x, y, z) {
    for (let slot = 0; slot < this.tiers.length; slot++) {
      if (this.tiers[slot] >= 0 && this.xz[slot * 2] === x && this.ys[slot] === y && this.xz[slot * 2 + 1] === z) {
        this.tiers[slot] = -1;
      }
    }
  }

  clear() {
    this.tiers.fill(-1);
  }

  get size() {
    let count = 0;
    for (const tier of this.tiers) {
      if (tier >= 0) {
        count++;
      }
    }
    return count;
  }
}

export class Senses {

  constructor(player, options = {}) {
    this.player = player;
    this.options = { ...SENSE_DEFAULTS, ...options };
    this.memory = new EntityMemory(this.options.memorySize);
    this.places = new PlaceMemory(this.options.placesPerClass);
    this.disturbances = [];
    this.hurtAt = 0;
    this.lastAttackerId = null;
    this.mention = null;
    this.lastHealth = null;
    // Heard sounds: kind, the class record of the mob that made it (0 when none), where and when.
    this.soundKind = new Uint8Array(SOUNDS_KEPT);
    this.soundRecord = new Uint16Array(SOUNDS_KEPT);
    this.soundXyz = new Float32Array(SOUNDS_KEPT * 3);
    this.soundAt = new Float64Array(SOUNDS_KEPT);
    this.soundNext = 0;
    // The world scan's answer, kept and refilled.
    this.scanOut = new Int32Array(SCAN.TOP + 16 * this.options.scanPerClass * 5);
    this.scanParams = [0, 0, 0, 0, 0, 0];
    this.scanned = false;
    this.lastScanAt = 0;
    this.lastScanKey = '';
    this.blocksChanged = true;
    this.scans = 0;
    this.scansSkipped = 0;
    this.perception = null;
    // Reused lists for look().
    this.candidates = [];
    this.worths = [];
    this.targets = [];
    this.targetPool = [];
    this.seenList = [];
  }

  configure(options) {
    this.options = { ...this.options, ...(options ?? {}) };
    if (options && options.memorySize !== undefined && options.memorySize !== this.memory.capacity) {
      this.memory = new EntityMemory(this.options.memorySize);
    }
    if (options && options.placesPerClass !== undefined && options.placesPerClass !== this.places.perClass) {
      this.places = new PlaceMemory(this.options.placesPerClass);
    }
    const scanLength = SCAN.TOP + 16 * Math.min(8, this.options.scanPerClass) * 5;
    if (scanLength !== this.scanOut.length) {
      this.scanOut = new Int32Array(scanLength);
      this.scanned = false;
    }
  }

  // Bytes of the bounded perception state: entity memory, places, sounds and the scan buffer.
  get bytes() {
    return this.memory.bytes + this.places.bytes + SOUNDS_KEPT * (1 + 2 + 12 + 8) + this.scanOut.byteLength;
  }

  // Starts listening on the azalea client once it has spawned.
  attach(client) {
    this.client = client;
    this.lastHealth = client.health();
    client.on('damageEvent', (damage) => this.onDamage(damage));
    client.on('setHealth', (health) => this.onHealth(health));
    client.on('sound', (sound) => this.onSound(sound));
    client.on('animate', (animate) => this.onSwing(client.entity(animate.id)));
    client.on('removeEntities', ({ ids }) => this.onGone(ids));
    client.on('death', () => this.onDeath());
    client.on('blockUpdate', () => {
      this.blocksChanged = true;
    });
  }

  // The class record of an entity (0, class other, when the table is not built yet: see recordOf's fallback).
  recordOf(entity) {
    const table = classesNow();
    if (table !== null) {
      return table.entityRecord(entity.kind);
    }
    // Before the table is ready, the engine's category: hostile mobs at tier 4, players, drops, the rest friendly.
    if (entity.kind === 'player') {
      return CLASS.entity.player | (6 << 4);
    }
    if (entity.category === 'hostile') {
      return CLASS.entity.hostile | (4 << 4);
    }
    if (entity.kind === 'item' || entity.kind === 'experience_orb') {
      return CLASS.entity.drop;
    }
    if (entity.category === 'object') {
      return CLASS.entity.other;
    }
    return CLASS.entity.friendly | (1 << 4);
  }

  // Events.

  // The server's damage event: who was hurt and, when there is one, the entity that did it.
  onDamage(damage) {
    if (damage.id !== this.client.entityId()) {
      return;
    }
    this.hurtAt = Date.now();
    const source = damage.sourceId === null || damage.sourceId === undefined ? null : this.client.entity(damage.sourceId);
    if (!source) {
      return;
    }
    const memory = this.remember(source, true);
    if (memory === null) {
      return;
    }
    memory.hurtMe++;
    memory.hurtAt = Date.now();
    memory.provoked = true;
    this.lastAttackerId = source.id;
    this.addDisturbance('hurt', source.position, source.username ?? source.kind);
  }

  // A health drop without a damage event (fall, fire, starving) still hurts.
  onHealth(packet) {
    if (this.lastHealth !== null && packet.health < this.lastHealth) {
      this.hurtAt = Date.now();
    }
    this.lastHealth = packet.health;
  }

  onSound({ name, position: at, entityId, volume }) {
    if (ignoreSound(name)) {
      return;
    }
    const entity = entityId !== undefined && entityId !== null ? this.client.entity(entityId) : null;
    const source = at ? at : entity?.position ?? null;
    if (!source) {
      return;
    }
    const here = this.client.position();
    const dx = source.x - here.x;
    const dy = source.y - here.y;
    const dz = source.z - here.z;
    const distance = Math.sqrt(dx * dx + dy * dy + dz * dz);
    if (distance > this.options.hearingRange * Math.max(1, volume ?? 1)) {
      return;
    }
    // Every sound in earshot is heard, classified (a fuse right beside the bot matters most).
    const kind = soundKind(name);
    const slot = this.soundNext;
    this.soundNext = (slot + 1) % SOUNDS_KEPT;
    this.soundKind[slot] = kind;
    this.soundRecord[slot] = entity ? this.recordOf(entity) : this.recordOfSound(name);
    this.soundXyz[slot * 3] = source.x;
    this.soundXyz[slot * 3 + 1] = source.y;
    this.soundXyz[slot * 3 + 2] = source.z;
    this.soundAt[slot] = Date.now();
    // One too near to need a look (it is felt) is no disturbance.
    if (distance < this.options.feelRange) {
      return;
    }
    this.addDisturbance('sound', toPoint(source), name);
  }

  // The class record of the mob a sound names ('entity.zombie.ambient'), or 0.
  recordOfSound(name) {
    const match = /^entity\.([a-z_]+)\./.exec(name);
    const table = classesNow();
    return match && table ? table.entityRecord(match[1]) : 0;
  }

  // The latest sound of a kind ('fuse', 'explosion', ...) heard within `millis`: { position, at, record }, or null.
  heard(kindName, millis = 3000) {
    const kind = SOUND_KINDS.indexOf(kindName);
    const now = Date.now();
    let best = -1;
    for (let slot = 0; slot < SOUNDS_KEPT; slot++) {
      if (this.soundKind[slot] === kind && now - this.soundAt[slot] <= millis && (best < 0 || this.soundAt[slot] > this.soundAt[best])) {
        best = slot;
      }
    }
    if (best < 0) {
      return null;
    }
    return { kind: kindName, at: this.soundAt[best], record: this.soundRecord[best],
      position: new Vec3(this.soundXyz[best * 3], this.soundXyz[best * 3 + 1], this.soundXyz[best * 3 + 2]) };
  }

  onSwing(entity) {
    if (!entity || entity.kind !== 'player') {
      return;
    }
    if (this.client.position().distanceTo(entity.position) > this.options.hearingRange) {
      return;
    }
    this.addDisturbance('swing', entity.position, entity.username);
  }

  onGone(ids) {
    for (const id of ids) {
      const memory = this.memory.get(id);
      if (memory) {
        memory.gone = true;
      }
    }
  }

  // A death clears what it knew of entities and sounds; it wakes up somewhere else (places are kept: it knows the
  // world it lived in).
  onDeath() {
    this.memory.clear();
    this.disturbances = [];
    this.lastAttackerId = null;
    this.soundAt.fill(0);
  }

  // Called by the player for every chat line. Only a line another player said counts: "<name> text" or "name: text";
  // join, leave and death lines carry the bot's name too but nobody is talking to it.
  onMessage(text) {
    const name = this.player.name;
    const speaker = speakerOf(text);
    if (speaker === null || speaker === name) {
      return;
    }
    const said = text.slice(text.indexOf(speaker) + speaker.length);
    if (!said.includes(name)) {
      return;
    }
    this.mention = { at: Date.now(), text, speaker, answered: false };
  }

  addDisturbance(kind, position, source) {
    this.disturbances.push({ kind, position: toPoint(position), source, at: Date.now(), checked: false });
    if (this.disturbances.length > DISTURBANCES_KEPT) {
      this.disturbances.shift();
    }
  }

  // A behaviour that went to look marks the disturbance checked, so the bot stops going back.
  dismiss(disturbance) {
    if (disturbance) {
      disturbance.checked = true;
    }
  }

  // Sight.

  // Whether the bot can see the entity now: in range, inside its field of view (or close enough to feel) and no
  // block between its eyes and the entity's.
  canSee(entity) {
    const eyes = this.client.position().offset(0, EYE_HEIGHT, 0);
    const target = entity.position.offset(0, (entity.height ?? 1.8) * 0.8, 0);
    const distance = eyes.distanceTo(target);
    if (distance > this.options.sightRange) {
      return false;
    }
    if (distance > this.options.feelRange && !this.inFieldOfView(target)) {
      return false;
    }
    return this.clearLine(eyes, target);
  }

  inFieldOfView(target) {
    const facing = this.client.viewVector();
    const here = this.client.position();
    return this.inView(facing, here.x, here.y + EYE_HEIGHT, here.z, target.x, target.y, target.z);
  }

  inView(facing, ex, ey, ez, tx, ty, tz) {
    const dx = tx - ex;
    const dy = ty - ey;
    const dz = tz - ez;
    const length = Math.sqrt(dx * dx + dy * dy + dz * dz) || 1;
    const cosine = (facing.x * dx + facing.y * dy + facing.z * dz) / length;
    return cosine >= this.viewEdge();
  }

  // The cosine of the angle from straight ahead to the edge of its field of view.
  viewEdge() {
    return Math.cos((this.options.fieldOfView / 2) * Math.PI / 180);
  }

  // Whether a straight line between two points passes no solid block.
  clearLine(from, to) {
    const direction = to.minus(from);
    const distance = direction.norm();
    if (distance < 0.01) {
      return true;
    }
    const hit = this.client.world().raycast(from, to);
    return hit === null || hit.hit.distanceTo(from) >= distance - 0.1;
  }

  // Whether something standing with its eyes at `from` could see a player standing at `spot` (FEAR's cover test).
  exposedAt(from, spot) {
    return this.clearLine(from, toPoint(spot).offset(0, EYE_HEIGHT, 0));
  }

  // Every entity the player can see now, remembered. The lines of sight are checked in one engine call (a call per
  // entity was the run's busiest call by far), and only of what the memory would keep.
  look() {
    const seen = this.seenList;
    seen.length = 0;
    const now = Date.now();
    const here = this.client.position();
    const ex = here.x;
    const ey = here.y + EYE_HEIGHT;
    const ez = here.z;
    const facing = this.client.viewVector();
    const edge = this.viewEdge();
    const range = this.options.sightRange;
    const feel = this.options.feelRange;
    const memory = this.memory;
    memory.rank(now, here);
    // No slot scores below this while the look lasts, so a newcomer worth less is turned down whether in sight or not.
    let floor = slotScores[memory.worst];
    const candidates = this.candidates;
    const worths = this.worths;
    candidates.length = 0;
    worths.length = 0;
    for (const entity of this.client._entitiesAround?.(ex, ez, range) ?? this.player.entities()) {
      const at = entity.position;
      const dx = at.x - ex;
      const dy = at.y + (entity.height ?? 1.8) * 0.8 - ey;
      const dz = at.z - ez;
      const distance = Math.sqrt(dx * dx + dy * dy + dz * dz);
      if (distance > range) {
        continue;
      }
      if (distance > feel && !((facing.x * dx + facing.y * dy + facing.z * dz) / (distance || 1) >= edge)) {
        continue;
      }
      const worth = worthOf(this.recordOf(entity), dx, at.y - here.y, dz);
      const slot = memory.slotOf(entity.id);
      if (slot >= 0) {
        // Its slot scores no less than this once it is seen.
        floor = Math.min(floor, worth,
          worthOf(memory.records[slot], Math.fround(at.x) - here.x, Math.fround(at.y) - here.y, Math.fround(at.z) - here.z));
      }
      candidates.push(entity);
      worths.push(worth);
    }
    // The memory keeps times and places as float32s, so a score may come out a little lower.
    floor *= 0.99;
    const targets = this.targets;
    targets.length = 0;
    for (let index = 0; index < candidates.length; index++) {
      if (worths[index] < floor) {
        continue;
      }
      const entity = candidates[index];
      const kept = targets.length;
      candidates[kept] = entity;
      worths[kept] = worths[index];
      let target = this.targetPool[kept];
      if (!target) {
        target = { x: 0, y: 0, z: 0 };
        this.targetPool.push(target);
      }
      target.x = entity.position.x;
      target.y = entity.position.y + (entity.height ?? 1.8) * 0.8;
      target.z = entity.position.z;
      targets.push(target);
    }
    let visible = null;
    if (targets.length > 0) {
      try {
        visible = this.client._op('lineOfSight', { x: ex, y: ey, z: ez, targets });
      } catch {
        visible = null;
      }
    }
    for (let index = 0; index < targets.length; index++) {
      if (!visible || !visible[index]) {
        continue;
      }
      const entity = candidates[index];
      const record = this.recordOf(entity);
      let slot = memory.slotOf(entity.id);
      if (slot < 0) {
        slot = memory.take(entity.id, record, worths[index]);
        if (slot < 0) {
          continue;
        }
      }
      const view = this.viewOf(slot, entity, record);
      view.seenAt = now;
      memory.setPosition(slot, entity.position.x, entity.position.y, entity.position.z);
      view.gone = false;
      view.searched = false;
      memory.rescore(slot, now, here);
      seen.push(view);
    }
    return seen;
  }

  // The memory of an entity (claimed when new; null when the memory is full of things that matter more).
  // `forced`: always claim (whoever hurt it).
  remember(entity, forced = false) {
    let slot = this.memory.slotOf(entity.id);
    const record = this.recordOf(entity);
    if (slot < 0) {
      const now = Date.now();
      const here = this.client.position();
      slot = this.memory.claim(entity.id, forced ? record | 0xf0 : record, now, here, entity.position.x, entity.position.y, entity.position.z);
      if (slot < 0) {
        return null;
      }
      this.memory.records[slot] = record;
      this.memory.setPosition(slot, entity.position.x, entity.position.y, entity.position.z);
    }
    return this.viewOf(slot, entity, record);
  }

  // The view of a slot, which is this entity's.
  viewOf(slot, entity, record) {
    const view = this.memory.views[slot];
    view.entity = entity;
    view.name = entity.username ?? entity.kind;
    view.kind = kindOf(entity, record);
    return view;
  }

  forget() {
    const now = Date.now();
    const memory = this.memory;
    for (let slot = 0; slot < memory.capacity; slot++) {
      if (memory.ids[slot] === -1) {
        continue;
      }
      const hurtAt = memory.seconds(memory.hurt[slot]);
      const lastNoticed = Math.max(memory.seconds(memory.seen[slot]), hurtAt);
      const keepFor = hurtAt > 0 ? this.options.grudgeMillis : this.options.memoryMillis;
      if (now - lastNoticed > keepFor) {
        if (memory.ids[slot] === this.lastAttackerId) {
          this.lastAttackerId = null;
        }
        memory.release(slot);
      }
    }
  }

  // The world.

  // Scans round the feet when it is due (scanMillis), skipped while nothing moved, turned or changed near it.
  scanWorld(now, here) {
    if (!this.options.scan || typeof this.client.scanInto !== 'function') {
      return false;
    }
    const direction = this.client.direction?.() ?? { yRot: 0 };
    const key = Math.floor(here.x) + ',' + Math.floor(here.y) + ',' + Math.floor(here.z) + ',' + Math.round(direction.yRot / 30);
    const due = now - this.lastScanAt >= this.options.scanMillis;
    const moved = key !== this.lastScanKey || this.blocksChanged;
    // Feet that are in trouble are looked at on every think.
    const urgent = this.scanned && (this.scanOut[SCAN.HAZARDS] & URGENT) !== 0;
    if (this.scanned && !urgent && (!due || !moved)) {
      if (due) {
        this.scansSkipped++;
        this.lastScanAt = now;
      }
      return false;
    }
    const params = this.scanParams;
    params[0] = this.options.scanRadius;
    params[1] = this.options.scanDown;
    params[2] = this.options.scanUp;
    params[3] = this.options.scanPerClass;
    params[4] = this.options.scanRays;
    params[5] = this.options.darkRange;
    let written = 0;
    try {
      written = this.client.scanInto(params, this.scanOut);
    } catch {
      written = 0;
    }
    if (written === 0) {
      return false;
    }
    this.scans++;
    this.scanned = true;
    this.lastScanAt = now;
    this.lastScanKey = key;
    this.blocksChanged = false;
    const out = this.scanOut;
    for (let index = 0; index < out[SCAN.TOP_COUNT]; index++) {
      const at = SCAN.TOP + index * 5;
      this.places.note(out[at], out[at + 1], out[at + 2], out[at + 3], out[at + 4], here, now);
    }
    return true;
  }

  // The perception.

  // What the bot knows right now. `friends` is the set of player names on its side (the run's other bots).
  perceive(friends = new Set()) {
    this.forget();
    const now = Date.now();
    const client = this.client;
    const here = client.position();
    const physics = client.physics();
    const dayTime = ((client.time.dayTime % 24000) + 24000) % 24000;
    const seen = this.look();
    for (let slot = 0; slot < this.memory.capacity; slot++) {
      this.memory.flag(slot, VISIBLE, false);
    }
    for (const memory of seen) {
      memory.visible = true;
    }
    const scanned = this.scanWorld(now, here);
    const health = client.health();
    const perception = this.perception ?? (this.perception = blankPerception(this));
    perception.at = now;
    perception.position = here;
    perception.health = health;
    perception.healthFraction = Math.max(0, Math.min(1, health / 20));
    const hunger = client.hunger();
    perception.food = hunger.food;
    perception.saturation = hunger.saturation ?? 0;
    perception.air = client.airSupply();
    perception.onFire = client.onFire?.() ?? false;
    perception.effects = client.effects?.() ?? NO_EFFECTS;
    perception.fallDistance = client.fallDistance?.() ?? 0;
    perception.inWater = physics.inWater;
    perception.inLava = physics.inLava ?? false;
    perception.onGround = physics.onGround ?? true;
    perception.velocityY = physics.velocity ? physics.velocity.y : 0;
    perception.falling = !perception.onGround && perception.velocityY < -0.4 && !perception.inWater;
    perception.isDay = dayTime < 13000 || dayTime >= 23000;
    perception.dayTime = dayTime;
    perception.raining = Boolean(client.raining);
    perception.thundering = Boolean(client.thundering);
    perception.dimension = client.dimension?.() ?? null;
    perception.bossBars = client.bossBars ? client.bossBars.size : 0;
    perception.hurtRecently = now - this.hurtAt < this.options.hurtMillis;
    perception.hurtAt = this.hurtAt;
    perception.seen = seen;
    perception.scanned = scanned;
    this.readWorld(perception);
    this.readInventory(perception);
    for (const list of [perception.friends, perception.strangers, perception.hostiles, perception.npcs, perception.drops,
      perception.threats, perception.animals, perception.projectiles]) {
      list.length = 0;
    }
    perception.threat = null;
    perception.threatDistance = Infinity;
    perception.attacker = null;
    perception.incoming = null;
    perception.explosive = null;
    const memory = this.memory;
    for (let slot = 0; slot < memory.capacity; slot++) {
      if (memory.ids[slot] === -1) {
        continue;
      }
      const view = memory.views[slot];
      const x = memory.xyz[slot * 3] - here.x;
      const y = memory.xyz[slot * 3 + 1] - here.y;
      const z = memory.xyz[slot * 3 + 2] - here.z;
      view.distance = Math.sqrt(x * x + y * y + z * z);
      this.sort(perception, view, friends, now);
    }
    perception.threats.sort(byDangerThenDistance);
    if (perception.threats.length > 0) {
      perception.threat = perception.threats[0];
      perception.threatDistance = perception.threat.distance;
    }
    const attacker = this.lastAttackerId === null ? undefined : this.memory.get(this.lastAttackerId);
    if (attacker && now - attacker.hurtAt < this.options.grudgeMillis) {
      perception.attacker = attacker;
    }
    perception.disturbance = this.freshestDisturbance(now);
    perception.mention = null;
    if (this.mention && now - this.mention.at < this.options.mentionMillis && !this.mention.answered) {
      perception.mention = this.mention;
    }
    perception.fuse = this.heard('fuse', 2500);
    return perception;
  }

  // The body only (health, air, fire, lava, falling): what an armed reflex reads every tick, from the client's state
  // of this tick (no sight, no scan, nothing allocated).
  refreshBody(perception) {
    const client = this.client;
    const physics = client.physics();
    perception.health = client.health();
    perception.healthFraction = Math.max(0, Math.min(1, perception.health / 20));
    perception.air = client.airSupply();
    perception.onFire = client.onFire?.() ?? false;
    perception.fallDistance = client.fallDistance?.() ?? 0;
    perception.inWater = physics.inWater;
    perception.inLava = physics.inLava ?? false;
    perception.onGround = physics.onGround ?? true;
    perception.velocityY = physics.velocity ? physics.velocity.y : 0;
    perception.falling = !perception.onGround && perception.velocityY < -0.4 && !perception.inWater;
    perception.position = client.position();
  }

  // The scan's answer into the perception (the last one stands while a scan is skipped).
  readWorld(perception) {
    const out = this.scanOut;
    const known = this.scanned;
    perception.hazards = known ? out[SCAN.HAZARDS] : 0;
    perception.edges = known ? out[SCAN.EDGES] : 0;
    perception.drop = known ? out[SCAN.DROP] : 0;
    perception.deepestDrop = known ? out[SCAN.DEEPEST] : 0;
    perception.waterDepth = known ? out[SCAN.WATER_DEPTH] : 0;
    perception.sky = known ? out[SCAN.SKY] === 1 : true;
    perception.blockLight = known ? out[SCAN.LIGHT_BLOCK] : 0;
    // Sky light where it stands: full by day, 4 by night, less in rain; none under a roof.
    const daylight = perception.isDay ? (perception.thundering ? 10 : perception.raining ? 12 : 15) : 4;
    perception.skyLight = perception.sky ? daylight : 0;
    perception.light = Math.max(perception.blockLight, perception.skyLight);
    perception.eyesInWater = (perception.hazards & HAZARD.EYES_IN_WATER) !== 0;
    const hazard = perception.nearestHazard;
    hazard.tier = known ? out[SCAN.HAZARD] : 0;
    hazard.x = out[SCAN.HAZARD + 1];
    hazard.y = out[SCAN.HAZARD + 2];
    hazard.z = out[SCAN.HAZARD + 3];
    perception.counts = out;
  }

  // Free slots, the wear of the held item, what it carries to eat and its best gear.
  readInventory(perception) {
    perception.foodItem = null;
    perception.freeSlots = 0;
    perception.held = null;
    perception.heldWear = 0;
    let menu;
    try {
      menu = this.client.inventory();
    } catch {
      return;
    }
    if (!menu) {
      return;
    }
    if (typeof menu.playerItems === 'function') {
      for (const item of menu.playerItems()) {
        if (perception.foodItem === null && item.food !== null && item.food !== undefined) {
          perception.foodItem = item;
        }
      }
    }
    if (Array.isArray(menu.slots) && menu.playerStart !== undefined) {
      for (let slot = 9; slot < 45; slot++) {
        if (!menu.slots[slot]) {
          perception.freeSlots++;
        }
      }
      const heldSlot = this.client.selectedHotbarSlot?.() ?? 0;
      const held = menu.slots[36 + heldSlot] ?? null;
      perception.held = held;
      perception.heldWear = held && held.maxDamage ? held.damage / held.maxDamage : 0;
    }
    perception.xpLevel = this.client.experience?.()?.level ?? 0;
  }

  // Puts one remembered entity into the lists of the perception, and works out how dangerous it is: a hostile at
  // tier / 8 (4 is 0.5, 8 and up 1), a boss 1, a neutral mob or player only once it turned on this bot.
  sort(perception, memory, friends, now) {
    const record = memory.record;
    const cls = classOf(record);
    const tier = tierOf(record);
    let danger = 0;
    if (memory.hurtMe > 0 && now - memory.hurtAt < this.options.grudgeMillis) {
      danger = 1;
    } else if (!memory.gone && (cls === CLASS.entity.hostile)) {
      danger = Math.min(1, Math.max(0.1, tier / 8));
    } else if (!memory.gone && cls === CLASS.entity.boss) {
      danger = 1;
    } else if (!memory.gone && memory.provoked && (cls === CLASS.entity.neutral || cls === CLASS.entity.player)) {
      danger = Math.max(HOSTILE_DANGER, Math.min(1, tier / 8));
    }
    memory.danger = danger;
    if (danger > 0 && !memory.gone) {
      perception.threats.push(memory);
    }
    if (!memory.gone && (record & FLAG.entity.explodes) && memory.distance < 16
      && (perception.explosive === null || memory.distance < perception.explosive.distance)) {
      perception.explosive = memory;
    }
    if (!memory.visible) {
      return;
    }
    if (cls === CLASS.entity.projectile && memory.entity) {
      perception.projectiles.push(memory);
      if (onCourse(memory.entity, perception.position) && (perception.incoming === null || memory.distance < perception.incoming.distance)) {
        perception.incoming = memory;
      }
      return;
    }
    if (memory.kind === 'player' && friends.has(memory.name)) {
      perception.friends.push(memory);
    } else if (memory.kind === 'player') {
      perception.strangers.push(memory);
    } else if (memory.kind === 'hostile') {
      perception.hostiles.push(memory);
    } else if (memory.kind === 'npc') {
      perception.npcs.push(memory);
    } else if (memory.kind === 'item') {
      perception.drops.push(memory);
    } else if (memory.kind === 'animal') {
      perception.animals.push(memory);
    }
  }

  freshestDisturbance(now) {
    let freshest = null;
    for (const disturbance of this.disturbances) {
      if (disturbance.checked || now - disturbance.at > this.options.disturbanceMillis) {
        continue;
      }
      if (freshest === null || disturbance.at > freshest.at) {
        freshest = disturbance;
      }
    }
    return freshest;
  }

  // Something in the inventory it can eat, or null.
  foodItem() {
    for (const item of this.client.inventory().playerItems()) {
      if (item.food !== null && item.food !== undefined) {
        return item;
      }
    }
    return null;
  }
}

const NO_EFFECTS = Object.freeze([]);

function blankPerception(senses) {
  return {
    at: 0, position: null, health: 20, healthFraction: 1, food: 20, saturation: 0, air: 20, onFire: false,
    effects: NO_EFFECTS, fallDistance: 0, falling: false, inWater: false, inLava: false, onGround: true, velocityY: 0,
    isDay: true, dayTime: 0, raining: false, thundering: false, dimension: null, bossBars: 0,
    hurtRecently: false, hurtAt: 0, seen: [], scanned: false,
    hazards: 0, edges: 0, drop: 0, deepestDrop: 0, waterDepth: 0, sky: true, blockLight: 0, skyLight: 15, light: 15,
    eyesInWater: false, nearestHazard: { tier: 0, x: 0, y: 0, z: 0 }, counts: null,
    places: senses.places,
    foodItem: null, freeSlots: 0, held: null, heldWear: 0, xpLevel: 0,
    friends: [], strangers: [], hostiles: [], npcs: [], drops: [], animals: [], projectiles: [], threats: [],
    threat: null, threatDistance: Infinity, attacker: null, incoming: null, explosive: null, fuse: null,
    disturbance: null, mention: null,
  };
}

// Whether a projectile in flight passes within 1.5 blocks of `target` (the body's middle) in the next 1.5 s.
function onCourse(entity, target) {
  const v = entity.velocity;
  if (!v) {
    return false;
  }
  const speed2 = v.x * v.x + v.y * v.y + v.z * v.z;
  if (speed2 < 0.01) {
    return false;
  }
  const px = target.x - entity.position.x;
  const py = target.y + 0.9 - entity.position.y;
  const pz = target.z - entity.position.z;
  // Ticks to the closest approach, along the velocity (per tick).
  const t = (px * v.x + py * v.y + pz * v.z) / speed2;
  if (t < 0 || t > 30) {
    return false;
  }
  const cx = px - v.x * t;
  const cy = py - v.y * t;
  const cz = pz - v.z * t;
  return cx * cx + cy * cy + cz * cz < 2.25;
}

// The kind the behaviours sort by: 'player', 'hostile' (a hostile or boss), 'item', 'npc' (a trader, and the
// gamemode NPC kinds), 'animal' (friendly and neutral mobs), else 'other'.
function kindOf(entity, record) {
  if (entity.kind === 'player') {
    return 'player';
  }
  if (entity.kind === 'item') {
    return 'item';
  }
  if (NPC_NAMES.has(entity.kind)) {
    return 'npc';
  }
  const cls = classOf(record);
  if (cls === CLASS.entity.hostile || cls === CLASS.entity.boss) {
    return 'hostile';
  }
  if (cls === CLASS.entity.friendly && (record & FLAG.entity.trades)) {
    return 'npc';
  }
  if (cls === CLASS.entity.friendly || cls === CLASS.entity.neutral) {
    return 'animal';
  }
  return 'other';
}

// The player name a chat line starts with ("<name> hi", "[rank] name: hi", "name » hi"), or null for a system line.
function speakerOf(text) {
  const match = SPEAKER.exec(text);
  if (match === null) {
    return null;
  }
  return match[1] ?? match[2];
}

function byDangerThenDistance(first, second) {
  if (first.danger !== second.danger) {
    return second.danger - first.danger;
  }
  return first.distance - second.distance;
}

function toPoint(point) {
  return new Vec3(point.x, point.y, point.z);
}
