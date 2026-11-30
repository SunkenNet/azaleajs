// What a bot notices, the way a player would, kept in a memory that fades:
//
//   sight    entities in front of it (a field of view, not behind its head) and not behind blocks, within sightRange;
//            anything within feelRange is noticed whichever way it faces
//   hearing  sounds the server plays (footsteps, hits, chests, explosions) and the arm swings of players around it,
//            each a disturbance at a place that is worth a look for a while
//   pain     every hit it takes, and who dealt it: an attacker is held a grudge against for grudgeMillis
//   chat     its name said by someone else
//   body     health, hunger, air, fire, water, day or night, and what it carries to eat
//
// An entity it saw is remembered where it was last seen, so an attacker that went round a corner is still a threat
// at that spot and a place to search. A Brain (brain.mjs) asks for a Perception every time it thinks and lets each
// behaviour score itself on it; any archetype can read one with this.perceive().
import { Vec3 } from 'azaleajs:vec3';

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
};
const EYE_HEIGHT = 1.62;
const DISTURBANCES_KEPT = 20;
const IGNORED_SOUNDS = ['music', 'ambient', 'weather', 'block.note_block', 'entity.player.breath', 'ui.'];
const HOSTILE_DANGER = 0.5;
const SPEAKER = /^(?:<([A-Za-z0-9_]{3,16})>|(?:\[[^\]]*\]\s*)*([A-Za-z0-9_]{3,16})\s*[:»>])\s/;
const NPC_NAMES =new Set(['villager', 'wandering_trader', 'armor_stand', 'mannequin', 'interaction']);

export class Senses {

  constructor(player, options = {}) {
    this.player = player;
    this.options = { ...SENSE_DEFAULTS, ...options };
    this.memory = new Map();
    this.disturbances = [];
    this.hurtAt = 0;
    this.lastAttackerId = null;
    this.mention = null;
    this.lastHealth = null;
  }

  configure(options) {
    this.options = { ...this.options, ...(options ?? {}) };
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
    const memory = this.remember(source);
    memory.hurtMe++;
    memory.hurtAt = Date.now();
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
    for (const ignored of IGNORED_SOUNDS) {
      if (name.includes(ignored)) {
        return;
      }
    }
    const source = at ? at : entityId !== undefined ? this.client.entity(entityId)?.position : null;
    if (!source) {
      return;
    }
    const position = toPoint(source);
    const distance = this.client.position().distanceTo(position);
    if (distance < this.options.feelRange) {
      return;
    }
    if (distance > this.options.hearingRange * Math.max(1, volume)) {
      return;
    }
    this.addDisturbance('sound', position, name);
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

  // A death clears what it knew; it wakes up somewhere else.
  onDeath() {
    this.memory.clear();
    this.disturbances = [];
    this.lastAttackerId = null;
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
    this.disturbances.push({ kind, position: position.clone(), source, at: Date.now(), checked: false });
    if (this.disturbances.length > DISTURBANCES_KEPT) {
      this.disturbances.shift();
    }
  }

  // A behaviour that went to look marks the disturbance checked, so the bot stops going back.
  dismiss(disturbance) {
    disturbance.checked = true;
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
    const toTarget = target.minus(this.client.position().offset(0, EYE_HEIGHT, 0)).normalize();
    const cosine = facing.x * toTarget.x + facing.y * toTarget.y + facing.z * toTarget.z;
    const angle = Math.acos(Math.max(-1, Math.min(1, cosine))) * 180 / Math.PI;
    return angle <= this.options.fieldOfView / 2;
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

  // Looks at every entity around and remembers the ones it can see.
  // Every entity the player can see now. The lines of sight are checked in one engine call (a call per entity was
  // the run's busiest call by far).
  look() {
    const seen = [];
    const eyes = this.client.position().offset(0, EYE_HEIGHT, 0);
    const candidates = [];
    const targets = [];
    for (const entity of this.player.entities()) {
      const target = entity.position.offset(0, (entity.height ?? 1.8) * 0.8, 0);
      const distance = eyes.distanceTo(target);
      if (distance > this.options.sightRange) {
        continue;
      }
      if (distance > this.options.feelRange && !this.inFieldOfView(target)) {
        continue;
      }
      candidates.push(entity);
      targets.push({ x: target.x, y: target.y, z: target.z });
    }
    let visible = [];
    if (targets.length > 0) {
      try {
        visible = this.client._op('lineOfSight', { x: eyes.x, y: eyes.y, z: eyes.z, targets });
      } catch {
        visible = targets.map(() => false);
      }
    }
    for (let index = 0; index < candidates.length; index++) {
      if (!visible[index]) {
        continue;
      }
      const entity = candidates[index];
      const memory = this.remember(entity);
      memory.seenAt = Date.now();
      memory.position = entity.position.clone();
      memory.gone = false;
      memory.searched = false;
      seen.push(memory);
    }
    return seen;
  }


  remember(entity) {
    let memory = this.memory.get(entity.id);
    if (!memory) {
      memory = { id: entity.id, entity, name: entity.username ?? entity.kind, kind: kindOf(entity),
        position: entity.position.clone(), seenAt: 0, hurtMe: 0, hurtAt: 0, gone: false, searched: false };
      this.memory.set(entity.id, memory);
    }
    memory.entity = entity;
    return memory;
  }

  forget() {
    const now = Date.now();
    for (const memory of this.memory.values()) {
      const lastNoticed = Math.max(memory.seenAt, memory.hurtAt);
      const keepFor = memory.hurtAt > 0 ? this.options.grudgeMillis : this.options.memoryMillis;
      if (now - lastNoticed > keepFor) {
        this.memory.delete(memory.id);
      }
    }
  }

  // The perception.

  // What the bot knows right now. `friends` is the set of player names on its side (the run's other bots).
  perceive(friends = new Set()) {
    this.forget();
    const now = Date.now();
    const here = this.client.position();
    const physics = this.client.physics();
    const dayTime = this.client.time.dayTime % 24000;
    const seen = this.look();
    const seenIds = new Set();
    for (const memory of seen) {
      seenIds.add(memory.id);
    }

    const perception = {
      at: now,
      position: here,
      health: this.client.health(),
      healthFraction: Math.max(0, Math.min(1, this.client.health() / 20)),
      food: this.client.hunger().food,
      air: this.client.airSupply(),
      onFire: false,
      inWater: physics.inWater,
      isDay: dayTime < 13000 || dayTime >= 23000,
      hurtRecently: now - this.hurtAt < this.options.hurtMillis,
      hurtAt: this.hurtAt,
      seen,
      friends: [],
      strangers: [],
      hostiles: [],
      npcs: [],
      drops: [],
      threats: [],
      threat: null,
      threatDistance: Infinity,
      attacker: null,
      disturbance: null,
      mention: null,
      foodItem: this.foodItem(),
    };

    for (const memory of this.memory.values()) {
      memory.visible = seenIds.has(memory.id);
      memory.distance = here.distanceTo(memory.position);
      this.sort(perception, memory, friends);
    }
    perception.threats.sort(byDangerThenDistance);
    if (perception.threats.length > 0) {
      perception.threat = perception.threats[0];
      perception.threatDistance = perception.threat.distance;
    }
    const attacker = this.memory.get(this.lastAttackerId);
    if (attacker && now - attacker.hurtAt < this.options.grudgeMillis) {
      perception.attacker = attacker;
    }
    perception.disturbance = this.freshestDisturbance(now);
    if (this.mention && now - this.mention.at < this.options.mentionMillis && !this.mention.answered) {
      perception.mention = this.mention;
    }
    return perception;
  }

  // Puts one remembered entity into the lists of the perception, and works out how dangerous it is.
  sort(perception, memory, friends) {
    memory.danger = 0;
    if (memory.hurtMe > 0 && Date.now() - memory.hurtAt < this.options.grudgeMillis) {
      memory.danger = 1;
    } else if (memory.kind === 'hostile' && !memory.gone) {
      memory.danger = HOSTILE_DANGER;
    }
    if (memory.danger > 0 && !memory.gone) {
      perception.threats.push(memory);
    }
    if (!memory.visible) {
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
      if (item.food !== null) {
        return item;
      }
    }
    return null;
  }
}

function kindOf(entity) {
  if (entity.kind === 'player') {
    return 'player';
  }
  if (entity.category === 'hostile') {
    return 'hostile';
  }
  if (entity.kind === 'item') {
    return 'item';
  }
  if (NPC_NAMES.has(entity.kind)) {
    return 'npc';
  }
  if (entity.category === 'animal' || entity.category === 'passive') {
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
