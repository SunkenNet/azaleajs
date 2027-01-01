// azalea's `Client`, in JavaScript.
//
//   import { Client, RadiusGoal } from 'azaleajs:client';
//   const client = Client.join({ username: 'Steve', address: 'localhost:25565' });
//   client.on('spawn', async () => {
//     client.chat('hi');
//     await client.goto(new RadiusGoal(client.position().offset(10, 0, 0), 1));
//   });
//
// Every bot is an azalea client in the engine (protocol, physics, the path finder, mining); this object is its handle,
// with azalea's method names in camelCase: `position()`, `direction()`, `health()`, `hunger()`, `inventory()`,
// `walk()`, `sprint()`, `jump()`, `lookAt()`, `mine()`, `attack()`, `blockInteract()`, `startUseItem()`, `goto()`...
// Angles are azalea's `LookDirection`: degrees, yRot 0 = south (+z) growing clockwise (90 = west), xRot positive
// looking down. Events are azalea's `Event` names (`login`, `spawn`, `chat`, `tick`, `addPlayer`, `removePlayer`,
// `updatePlayer`, `death`, `disconnect`, `receiveChunk`) and, for packets azalea has no event for, the clientbound
// packet's name (`setHealth`, `addEntity`, `removeEntities`, `blockUpdate`, `openScreen`, `containerSetSlot`, ...).
// Reads are of the world as of the last game tick (published by the engine each tick) and cached until the next one.

import { EventEmitter } from 'azaleajs:events';
import { Vec3 } from 'azaleajs:vec3';
import { op, opAsync, registerBot, unregisterBot, native } from 'azaleajs:runtime';
import { registry } from 'azaleajs:registry';
import { BlockState } from 'azaleajs:block';
import { ItemStack } from 'azaleajs:item';
import { FormattedText, textOf } from 'azaleajs:text';

export { Vec3, BlockState, ItemStack, FormattedText, textOf, registry };

// How far from the bot `entities()` reaches by default.
const ENTITY_RANGE = 128;
// What a survival player can reach (azalea's default block interaction range).
export const REACH = 4.5;
const NO_EFFECTS = Object.freeze([]);
// The numbers the engine tells of an entity that moved: its id and its motion (Entity.updateMotion).
const MOTION_NUMBERS = 10;
// Vanilla's chat spam guard (ServerGamePacketListenerImpl.detectRateSpam): +20 a line or command, -1 a server tick,
// kicked above 200. The client keeps a margin under it.
const SPAM_COST = 20;
const SPAM_BUDGET = 180;
const OUTBOX_LIMIT = 32;

function vec(point) {
  if (point instanceof Vec3) {
    return point;
  }
  if (point && point.position) {
    return vec(point.position);
  }
  return new Vec3(point.x, point.y, point.z);
}

// ---------------------------------------------------------------------------------------------------------------
// Goals: azalea's path finder goals. `client.goto(goal)` walks until the goal is reached.

export class Goal {
  toJson() {
    throw new Error('a goal must describe itself with toJson()');
  }
}

// Stand on this block position.
export class BlockPosGoal extends Goal {
  constructor(position) {
    super();
    this.position = vec(position).floored();
  }

  toJson() {
    return { type: 'block', x: this.position.x, y: this.position.y, z: this.position.z };
  }
}

// Get within `radius` blocks of a point.
export class RadiusGoal extends Goal {
  constructor(position, radius = 1) {
    super();
    this.position = vec(position);
    this.radius = radius;
  }

  toJson() {
    return { type: 'near', x: this.position.x, y: this.position.y, z: this.position.z, range: this.radius };
  }
}

// Stand on this column, at any height.
export class XZGoal extends Goal {
  constructor(x, z) {
    super();
    this.x = Math.floor(x);
    this.z = Math.floor(z);
  }

  toJson() {
    return { type: 'xz', x: this.x, z: this.z };
  }
}

// Get within `radius` blocks of a column, at any height.
export class XZRadiusGoal extends Goal {
  constructor(x, z, radius = 1) {
    super();
    this.x = x;
    this.z = z;
    this.radius = radius;
  }

  toJson() {
    return { type: 'nearXZ', x: this.x, z: this.z, range: this.radius };
  }
}

// Stand at this height.
export class YGoal extends Goal {
  constructor(y) {
    super();
    this.y = Math.floor(y);
  }

  toJson() {
    return { type: 'y', y: this.y };
  }
}

// Anywhere the other goal is not reached (walking away from something).
export class InverseGoal extends Goal {
  constructor(goal) {
    super();
    this.goal = goal;
  }

  toJson() {
    return { type: 'invert', goal: this.goal.toJson() };
  }
}

// Any of the goals.
export class OrGoal extends Goal {
  constructor(goals) {
    super();
    this.goals = goals;
  }

  toJson() {
    return { type: 'any', goals: this.goals.map((goal) => goal.toJson()) };
  }
}

// All of the goals at once.
export class AndGoal extends Goal {
  constructor(goals) {
    super();
    this.goals = goals;
  }

  toJson() {
    return { type: 'all', goals: this.goals.map((goal) => goal.toJson()) };
  }
}

// azalea's WalkDirection and SprintDirection.
export const WalkDirection = Object.freeze({
  None: 'none',
  Forward: 'forward',
  Backward: 'backward',
  Left: 'left',
  Right: 'right',
  ForwardLeft: 'forwardLeft',
  ForwardRight: 'forwardRight',
  BackwardLeft: 'backwardLeft',
  BackwardRight: 'backwardRight',
});

export const SprintDirection = Object.freeze({
  Forward: 'forward',
  ForwardLeft: 'forwardLeft',
  ForwardRight: 'forwardRight',
});

// ---------------------------------------------------------------------------------------------------------------
// Entities

// The bits of Entity.traits (azaleajs_engine::snapshot TRAIT_*).
export const ENTITY_TRAITS = Object.freeze({ baby: 1, sheared: 2, tame: 4, biting: 8, converting: 16 });

// An entity's place in its world's lists (WorldEntities), which nobody else has a use for.
let placeOf;
let setPlace;

// Another entity as the bot sees it, as of the last game tick.
export class Entity {
  #place = -1;

  static {
    placeOf = (entity) => entity.#place;
    setPlace = (entity, place) => {
      entity.#place = place;
    };
  }

  constructor(id) {
    // The entity's network id (azalea's MinecraftEntityId).
    this.id = id;
    this.uuid = null;
    // The registry name (azalea's EntityKind): 'zombie', 'player', 'item'...
    this.kind = 'unknown';
    // What it is to a player: 'player', 'hostile', 'animal', 'passive', 'object', ...
    this.category = 'other';
    this.username = null;
    this.customName = null;
    this.position = new Vec3(0, 0, 0);
    this.velocity = new Vec3(0, 0, 0);
    this.yRot = 0;
    this.xRot = 0;
    this.onGround = true;
    this.height = 1.8;
    this.width = 0.6;
    this.health = null;
    // For a dropped item, the stack it carries.
    this.item = null;
    // Whether it is another bot of this process.
    this.isBot = false;
    // False once it died or the server removed it.
    this.alive = true;
    // What a player sees of it beyond its body (bits of ENTITY_TRAITS: a baby, a sheared sheep, tamed, a fishing
    // bobber with a bite, a zombie villager being cured), a tamed one's owner (uuid), a villager's profession and level.
    this.traits = 0;
    this.owner = null;
    this.profession = null;
    this.level = 0;
    // Bedrock only: the synced variant and entity properties, and the client
    // model the bot resolved from resource packs (controller states, landmarks).
    this.variant = null;
    this.properties = null;
    this.model = null;
  }

  get baby() {
    return (this.traits & ENTITY_TRAITS.baby) !== 0;
  }

  get sheared() {
    return (this.traits & ENTITY_TRAITS.sheared) !== 0;
  }

  get tame() {
    return (this.traits & ENTITY_TRAITS.tame) !== 0;
  }

  get biting() {
    return (this.traits & ENTITY_TRAITS.biting) !== 0;
  }

  get converting() {
    return (this.traits & ENTITY_TRAITS.converting) !== 0;
  }

  update(json) {
    this.uuid = json.uuid ?? this.uuid;
    this.kind = json.kind;
    this.category = json.category;
    this.username = json.username ?? null;
    this.customName = json.customName ?? null;
    this.position.set(json.position.x, json.position.y, json.position.z);
    if (json.velocity) {
      this.velocity.set(json.velocity.x, json.velocity.y, json.velocity.z);
    }
    this.yRot = json.yRot ?? 0;
    this.xRot = json.xRot ?? 0;
    this.onGround = json.onGround ?? true;
    this.height = json.height;
    this.width = json.width;
    this.health = json.health ?? null;
    this.isBot = json.isBot ?? false;
    this.item = json.item ? ItemStack.fromJson(json.item) : null;
    this.alive = !json.dead;
    this.traits = json.traits ?? 0;
    this.owner = json.owner ?? null;
    this.profession = json.profession ?? null;
    this.level = json.level ?? 0;
    this.variant = json.variant ?? null;
    this.properties = json.properties ?? null;
    this.model = json.model ?? null;
  }

  // Its motion alone, from `at` on in the numbers the engine tells of an entity that moved (entityMotion).
  updateMotion(numbers, at) {
    this.position.set(numbers[at], numbers[at + 1], numbers[at + 2]);
    this.velocity.set(numbers[at + 3], numbers[at + 4], numbers[at + 5]);
    this.yRot = numbers[at + 6] ?? 0;
    this.xRot = numbers[at + 7] ?? 0;
    this.onGround = numbers[at + 8] === 1;
  }

  // The point a player aims at to hit it (its eyes, roughly).
  aimPoint() {
    return this.position.offset(0, this.height * 0.8, 0);
  }
}

// The entities of each world this runtime's bots are in, refreshed when the engine publishes a new tick. Bots in the
// same world share one list (a list per bot, parsed per bot, was most of a crowded run's work), and the engine tells
// only what changed since the runtime last asked (the whole list as JSON, every tick, was most of what was left).
const worlds = new Map();

class WorldEntities {
  constructor() {
    this.tick = -1;
    // The engine's number for the state it last told, to be told only what changed after it; Bedrock has none.
    this.version = undefined;
    this.entities = new Map();
    // Entities changed here other than by an answer of the engine's, which has to tell them again.
    this.touched = new Set();
    // The same entities in the order they came, with their ids and positions beside them: every bot goes through all of
    // them for every look, and numbers in a row take a small part of the time that visiting each object did. The place
    // of one that is gone stays empty (null, and NaN for its x) until many are.
    this.order = [];
    this.ids = [];
    this.xyz = new Float64Array(3 * 64);
    this.gaps = 0;
    // Goes up with every change of the above.
    this.changes = 0;
  }

  // The entity with this id, made when it is new.
  obtain(id) {
    let entity = this.entities.get(id);
    if (!entity) {
      entity = new Entity(id);
      this.entities.set(id, entity);
      this.place(entity);
    }
    return entity;
  }

  drop(id) {
    const entity = this.entities.get(id);
    if (!entity) {
      return;
    }
    entity.alive = false;
    this.entities.delete(id);
    const place = placeOf(entity);
    this.order[place] = null;
    this.xyz[place * 3] = NaN;
    this.gaps++;
    this.changes++;
    if (this.gaps > 64 && this.gaps * 2 > this.order.length) {
      this.order = [];
      this.ids = [];
      this.gaps = 0;
      for (const kept of this.entities.values()) {
        this.place(kept);
      }
    }
  }

  // Gives the entity the next place.
  place(entity) {
    setPlace(entity, this.order.length);
    this.order.push(entity);
    this.ids.push(entity.id);
    if (this.order.length * 3 > this.xyz.length) {
      const larger = new Float64Array(this.xyz.length * 2);
      larger.set(this.xyz);
      this.xyz = larger;
    }
    this.follow(entity);
  }

  // Takes over the entity's position; after every change of it.
  follow(entity) {
    const at = placeOf(entity) * 3;
    const { x, y, z } = entity.position;
    this.xyz[at] = x;
    this.xyz[at + 1] = y;
    this.xyz[at + 2] = z;
    this.changes++;
  }

  // Takes in an answer of the engine: all entities, or with `moved` and `gone` what changed since `version`.
  apply(answer) {
    this.tick = answer.tick;
    this.version = answer.version;
    this.touched.clear();
    for (const json of answer.entities) {
      const entity = this.obtain(json.id);
      entity.update(json);
      this.follow(entity);
    }
    if (answer.moved) {
      const moved = answer.moved;
      for (let at = 0; at < moved.length; at += MOTION_NUMBERS) {
        const entity = this.obtain(moved[at]);
        entity.updateMotion(moved, at + 1);
        this.follow(entity);
      }
      answer.gone.forEach((id) => this.drop(id));
      return;
    }
    const told = new Set(answer.entities.map((json) => json.id));
    for (const id of [...this.entities.keys()]) {
      if (!told.has(id)) {
        this.drop(id);
      }
    }
  }
}

// The world the bot is in as this runtime knows it, or undefined.
function knownWorld(client) {
  const name = (client.edition === 'bedrock' ? null : client.dimension()) ?? client._worldName;
  return name ? worlds.get(name) : undefined;
}

function worldEntities(client) {
  const known = knownWorld(client);
  if (client.edition !== 'bedrock' && known && known.tick === native.snapshotTick()) {
    return known;
  }
  let answer;
  try {
    answer = client._op('worldEntities', { viewer: native.runtimeIndex, since: known?.version, again: known ? [...known.touched] : [] });
  } catch {
    return known ?? null;
  }
  if (!answer.world) {
    return known ?? null;
  }
  client._worldName = answer.world;
  let world = worlds.get(answer.world);
  if (!world) {
    world = new WorldEntities();
    worlds.set(answer.world, world);
  }
  if (answer.version !== undefined || world.tick !== answer.tick) {
    world.apply(answer);
  }
  return world;
}

// ---------------------------------------------------------------------------------------------------------------
// Menus: the player's inventory and the containers the server opens (azalea's Menu).

export class Menu {
  constructor(json, isInventory) {
    // The container id: 0 for the player's own inventory.
    this.id = isInventory ? 0 : json.id;
    // azalea's MenuKind: 'inventory', 'generic_9x3', 'crafting'...
    this.kind = isInventory ? 'inventory' : (json.type ?? 'unknown');
    this.title = isInventory ? 'Inventory' : (json.title ?? '');
    this.titleJson = isInventory ? null : (json.titleJson ?? null);
    this.slots = [];
    this.cursor = null;
    // The menu's numbers as the server sets them (ContainerSetData), by property: see `properties()`.
    this.data = {};
    // A villager's or wandering trader's trades (the merchantOffers event), for a merchant menu.
    this.offers = null;
    // False until a container's contents have arrived (they follow the packet that opens it).
    this.filled = isInventory;
    // Where the player's own 36 slots start (the container's slots come before them), and the hotbar's 9.
    this.playerStart = isInventory ? 9 : 0;
    this.playerEnd = isInventory ? 45 : 0;
    this.hotbarStart = isInventory ? 36 : 0;
    this.fill(json);
  }

  fill(json) {
    if (!json) {
      return;
    }
    const size = json.size ?? this.slots.length;
    const slots = new Array(size).fill(null);
    for (const itemJson of json.slots || []) {
      if (itemJson.slot < size) {
        slots[itemJson.slot] = ItemStack.fromJson(itemJson);
      }
    }
    this.slots = slots;
    this.cursor = json.cursor ? ItemStack.fromJson(json.cursor) : null;
    if (this.id !== 0) {
      this.playerStart = json.inventoryStart ?? Math.max(0, size - 36);
      this.playerEnd = size;
      this.hotbarStart = size - 9;
    }
  }

  // The stacks in the player's part of the menu (main inventory and hotbar).
  playerItems() {
    const out = [];
    for (let slot = this.playerStart; slot < this.playerEnd; slot++) {
      if (this.slots[slot]) {
        out.push(this.slots[slot]);
      }
    }
    return out;
  }

  // The stacks in the container's own slots (before the player's).
  containerItems() {
    const out = [];
    for (let slot = 0; slot < this.playerStart; slot++) {
      if (this.slots[slot]) {
        out.push(this.slots[slot]);
      }
    }
    return out;
  }

  // The first stack of this kind in the player's part, or null.
  find(kind) {
    for (const item of this.playerItems()) {
      if (item.kind === kind) {
        return item;
      }
    }
    return null;
  }

  count(kind) {
    let total = 0;
    for (const item of this.playerItems()) {
      if (item.kind === kind) {
        total += item.count;
      }
    }
    return total;
  }

  // The menu's numbers by name for the kinds that have them: a furnace's fuel and progress (ticks), a brewing stand's,
  // an enchanting table's three offers; otherwise the raw `data` by property number.
  properties() {
    const d = (property) => this.data[property] ?? 0;
    switch (this.kind) {
      case 'furnace':
      case 'blast_furnace':
      case 'smoker':
        return { litTime: d(0), litDuration: d(1), cookingProgress: d(2), cookingTotalTime: d(3) };
      case 'brewing_stand':
        return { brewTime: d(0), fuel: d(1) };
      case 'enchantment':
        return { costs: [d(0), d(1), d(2)], seed: d(3), clues: [d(4), d(5), d(6)], clueLevels: [d(7), d(8), d(9)] };
      case 'anvil':
        return { cost: d(0) };
      case 'beacon':
        return { levels: d(0), primary: d(1), secondary: d(2) };
      default:
        return { ...this.data };
    }
  }

  firstEmptySlot() {
    for (let slot = this.hotbarStart; slot < this.playerEnd; slot++) {
      if (!this.slots[slot]) {
        return slot;
      }
    }
    for (let slot = this.playerStart; slot < this.hotbarStart; slot++) {
      if (!this.slots[slot]) {
        return slot;
      }
    }
    return null;
  }
}

// ---------------------------------------------------------------------------------------------------------------
// The world: block reads (azalea's `client.world().get_block_state(pos)`), searches and a raycast.

export class World {
  constructor(client) {
    this.client = client;
    this._cache = new Map();
    this._cacheTick = -1;
  }

  // The block state at a position, or null where no chunk is loaded. Reads are kept until the next tick or a block
  // update there, so scripts that look at the same blocks again (senses, cover searches) don't ask each time.
  getBlockState(point) {
    const position = vec(point);
    const key = Math.floor(position.x) + ',' + Math.floor(position.y) + ',' + Math.floor(position.z);
    const tick = this.client._ticks;
    if (this._cacheTick !== tick) {
      this._cacheTick = tick;
      this._cache = new Map();
    }
    if (this._cache.has(key)) {
      const cached = this._cache.get(key);
      return cached ? BlockState.fromJson(cached) : null;
    }
    let json;
    try {
      json = this.client._op('blockAt', { x: position.x, y: position.y, z: position.z });
    } catch {
      return null;
    }
    this._cache.set(key, json);
    return json ? BlockState.fromJson(json) : null;
  }

  _forget(x, y, z) {
    if (this._cacheTick === this.client._ticks && this._cache.size > 0) {
      this._cache.delete(x + ',' + y + ',' + z);
    }
  }

  // The nearest blocks of these kinds (registry names) within `maxDistance` of `origin` (the bot by default), nearest
  // first; azalea's `find_blocks`.
  findBlocks(kinds, { maxDistance = 16, count = 1, origin = null } = {}) {
    const names = (Array.isArray(kinds) ? kinds : [kinds]).map((name) => String(name).replace(/^minecraft:/, ''));
    if (names.length === 0) {
      return [];
    }
    const from = origin ? vec(origin) : null;
    const found = this.client._op('findBlocks', {
      names,
      maxDistance,
      count,
      point: from ? { x: from.x, y: from.y, z: from.z } : undefined,
    });
    return found.map((position) => new Vec3(position.x, position.y, position.z));
  }

  // The nearest block of these kinds, as a BlockState, or null.
  findBlock(kinds, options = {}) {
    const [position] = this.findBlocks(kinds, { ...options, count: 1 });
    return position ? this.getBlockState(position) : null;
  }

  // The first block a straight line from `from` to `to` hits: the block, with `face` and `hit` (the point), or null.
  raycast(from, to) {
    const start = vec(from);
    const end = vec(to);
    const hit = this.client._op('raycast', { x: start.x, y: start.y, z: start.z, tx: end.x, ty: end.y, tz: end.z });
    if (!hit) {
      return null;
    }
    const block = BlockState.fromJson(hit);
    block.face = hit.face;
    block.hit = new Vec3(hit.intersect.x, hit.intersect.y, hit.intersect.z);
    return block;
  }

  // Whether nothing solid lies between each pair of points ([from, to] pairs), in one call.
  lineOfSight(pairs) {
    return this.client._op('lineOfSight', {
      pairs: pairs.map(([from, to]) => [from.x, from.y, from.z, to.x, to.y, to.z]),
    });
  }

  // The chunk columns the bot has loaded, as [x, z] chunk coordinates.
  loadedChunks() {
    return this.client._op('loadedColumns').map(({ x, z }) => [x, z]);
  }

  // One chunk column's blocks (palette and indices per section).
  chunk(chunkX, chunkZ) {
    return this.client._op('column', { x: chunkX, z: chunkZ });
  }
}

// ---------------------------------------------------------------------------------------------------------------
// The client

export class Client extends EventEmitter {
  // Joins a server (azalea's `Client::join`): returns the client at once; `spawn` fires when it is in the world,
  // `disconnect` and `ended` when it could not join or left.
  //   address: 'host:port' (or host and port); `auth` for a Microsoft account. What it leaves out is the command
  //   line's.
  static join(options) {
    if (!options || !options.username) {
      throw new Error('Client.join needs a username');
    }
    return new Client(options);
  }

  constructor(options) {
    super();
    this.edition = JSON.parse(native.connection()).edition;
    this._username = options.username;
    this._id = native.spawn(JSON.stringify(spawnOptions(options)));
    this._ticks = 0;
    this._stateTick = -1;
    this._state = null;
    this._setEntities(null, [], []);
    this._entitiesTick = -1;
    // The events that came and found no listener; the engine keeps them to itself (native.listens).
    this._unheard = new Set();
    this._inventory = null;
    this._inventoryDirty = true;
    this._container = null;
    this._tabList = new Map();
    this._suggestions = new Map();
    this._acks = new Map();
    this._spam = 0;
    this._spamTime = null;
    this._outbox = [];
    this._outboxDropped = 0;
    this._started = false;
    this._spawned = false;
    this._ended = false;
    this._world = new World(this);
    // The latest of what the server said about these (the packets azalea has no component for).
    this.time = { gameTime: 0, dayTime: 0 };
    this.commands = null;
    this.bossBars = new Map();
    this.teams = new Map();
    this.raining = false;
    // A thunderstorm (the server's thunder level over a half).
    this.thundering = false;
    // Advancements as the server reports them (updateAdvancements): id ('story/mine_stone') -> { id, title, parent,
    // requirements, criteria: { name: millis or null }, done }. The `advancement` event fires when one is done.
    this.advancements = new Map();
    // Statistics the server sent (awardStats, after `requestStats()`): 'mined:stone' -> count.
    this.stats = new Map();
    registerBot(this._id, {
      onStarted: () => {
        this._started = true;
        this.emit('init');
      },
      onEvent: (name, data) => this._onEvent(name, data),
      onBlock: (x, y, z, stateId) => this._onBlock(x, y, z, stateId),
      onTick: (count) => this._onTick(count),
      onEnded: (reason) => this._onEnded(reason),
    });
  }

  _op(name, args) {
    return op(this._id, name, args);
  }

  _opAsync(name, args) {
    return opAsync(this._id, name, args);
  }

  // The bot's own state as of the last tick (read at most once per tick).
  _self() {
    if (!this._started) {
      return null;
    }
    if (this._stateTick !== this._ticks) {
      this._stateTick = this._ticks;
      try {
        this._state = this._op('state') ?? this._state;
      } catch {
        // gone; keep the last state
      }
    }
    return this._state;
  }

  // --- who and where -----------------------------------------------------------------------------------------------

  username() {
    return this._username;
  }

  // The bot's network entity id (azalea's MinecraftEntityId), or null before it joined.
  entityId() {
    return this._self()?.entityId ?? null;
  }

  position() {
    const state = this._self();
    return state ? new Vec3(state.position.x, state.position.y, state.position.z) : new Vec3(0, 0, 0);
  }

  eyePosition() {
    const state = this._self();
    return this.position().offset(0, state?.eyeHeight ?? 1.62, 0);
  }

  // azalea's LookDirection, in degrees. Right after a turn it is the direction asked for: the engine's snapshot shows it
  // from the end of the next tick.
  direction() {
    if (this._turned && this._ticks <= this._turned.until) {
      return { yRot: this._turned.yRot, xRot: this._turned.xRot };
    }
    const state = this._self();
    return { yRot: state?.yRot ?? 0, xRot: state?.xRot ?? 0 };
  }

  // The unit vector the bot looks along.
  viewVector() {
    const { yRot, xRot } = this.direction();
    const y = (yRot * Math.PI) / 180;
    const x = (xRot * Math.PI) / 180;
    return new Vec3(-Math.sin(y) * Math.cos(x), -Math.sin(x), Math.cos(y) * Math.cos(x));
  }

  // azalea's Physics: velocity, onGround, inWater, inLava, horizontalCollision.
  physics() {
    const state = this._self();
    return {
      velocity: state ? new Vec3(state.velocity.x, state.velocity.y, state.velocity.z) : new Vec3(0, 0, 0),
      onGround: state?.onGround ?? true,
      inWater: state?.isInWater ?? false,
      inLava: state?.isInLava ?? false,
      horizontalCollision: state?.horizontalCollision ?? false,
    };
  }

  // azalea's EntityDimensions.
  dimensions() {
    const state = this._self();
    return { width: state?.width ?? 0.6, height: state?.height ?? 1.8, eyeHeight: state?.eyeHeight ?? 1.62 };
  }

  health() {
    return this._self()?.health ?? 20;
  }

  // azalea's Hunger: food (0..20) and saturation.
  hunger() {
    const state = this._self();
    return { food: state?.food ?? 20, saturation: state?.saturation ?? 5 };
  }

  experience() {
    return this._self()?.experience ?? { level: 0, points: 0, progress: 0 };
  }

  // Breath left, 0..20.
  airSupply() {
    return this._self()?.oxygen ?? 20;
  }

  gameMode() {
    return this._self()?.gameMode ?? 'survival';
  }

  // Whether the bot is burning (its entity's on-fire flag, as the server set it).
  onFire() {
    return this._self()?.onFire ?? false;
  }

  // Its mob effects: [[name, amplifier, ticks left], ...] ('poison', 0, 140); empty most of the time.
  effects() {
    return this._self()?.effects ?? NO_EFFECTS;
  }

  // How far it has fallen since it last stood on something (azalea's physics), in blocks.
  fallDistance() {
    return this._self()?.fallDistance ?? 0;
  }

  // The world scan (azaleajs_engine::classes): `params` [radius, down, up, perClass, rays, darkRange] and the answer
  // written into `out`, an Int32Array the caller keeps (azaleajs:senses reads it). Resolves how many values were
  // written: 0 before the class table is built or while the bot is not in a world.
  scanInto(params, out) {
    if (!this._started) {
      return 0;
    }
    return native.scan(this._id, params, out);
  }

  // The world the bot is in ('minecraft:overworld'...).
  dimension() {
    return this._self()?.dimension ?? null;
  }

  isDead() {
    return this._self()?.dead ?? false;
  }

  // Whether the client is in the world (spawned and not gone).
  isAlive() {
    return this._spawned && !this._ended;
  }

  // The bed the bot sleeps in, or null when it is awake.
  sleepingPosition() {
    try {
      const position = this._started ? this._op('sleepingPos') : null;
      return position ? new Vec3(position.x, position.y, position.z) : null;
    } catch {
      return null;
    }
  }

  // Gets out of bed (the "Leave Bed" button).
  leaveBed() {
    this._op('leaveBed');
  }

  // Asks the server for this player's statistics (as the statistics screen does); resolves with `stats` once they
  // come, or null in time.
  requestStats(timeoutMillis = 5000) {
    return new Promise((resolve) => {
      const onStats = () => {
        clearTimeout(timer);
        resolve(this.stats);
      };
      const timer = setTimeout(() => {
        this.off('awardStats', onStats);
        resolve(null);
      }, timeoutMillis);
      this.once('awardStats', onStats);
      this._op('requestStats');
    });
  }

  // Game ticks since the bot joined (azalea's `ticks_connected`).
  ticksConnected() {
    return this._ticks;
  }

  // Everyone in the tab list: username -> { uuid, gameMode, latency, displayName }.
  tabList() {
    return this._tabList;
  }

  // --- the world and what is in it --------------------------------------------------------------------------------

  world() {
    return this._world;
  }

  // Entities within `range` of the bot (not the bot), as of the last tick.
  entities(range = ENTITY_RANGE) {
    this._refreshEntities();
    if (range >= ENTITY_RANGE) {
      return this._entities.slice();
    }
    const here = this.position();
    return this._entities.filter((entity) => entity.position.distanceTo(here) <= range);
  }

  // Those of `entities()` that may be within `range` of the point at (x, z) and any height, for who measures each more
  // closely. In a crowd most are farther off, and are passed over without a look at them. Not to change, nor to keep.
  _entitiesAround(x, z, range) {
    this._refreshEntities();
    const world = this._entitiesWorld;
    if (world === null || world.changes !== this._entitiesChanges) {
      return this._entities;
    }
    const xyz = world.xyz;
    // A little more than the range, whatever the rounding.
    const reach = (range + 0.01) * (range + 0.01);
    const out = [];
    for (let index = 0; index < this._entityPlaces.length; index++) {
      const at = this._entityPlaces[index] * 3;
      const dx = xyz[at] - x;
      const dz = xyz[at + 2] - z;
      if (dx * dx + dz * dz <= reach) {
        out.push(this._entities[index]);
      }
    }
    return out;
  }

  // The entities near the bot, and where the world they are from keeps them.
  _setEntities(world, entities, places) {
    this._entities = entities;
    this._entityPlaces = places;
    this._entityIds = places.map((place) => world.ids[place]);
    this._entitiesWorld = world;
    this._entitiesChanges = world?.changes;
  }

  // The entity with this network id, or null.
  entity(id) {
    if (!this._started) {
      return null;
    }
    const world = knownWorld(this);
    if (this._entitiesTick === this._ticks) {
      const entity = world?.entities.get(id);
      return entity && this._entities.includes(entity) ? entity : null;
    }
    // One entity is looked up alone: event handlers ask who made a sound or swung an arm many times a tick, and a
    // copy of the whole world for each of them was most of a crowded run's work.
    if (world && world.tick === native.snapshotTick()) {
      const entity = world.entities.get(id);
      if (!entity || id === this.entityId() || entity.position.distanceTo(this.position()) > ENTITY_RANGE) {
        return null;
      }
      return entity;
    }
    let json;
    try {
      json = this._op('entity', { id });
    } catch {
      return null;
    }
    if (json === null) {
      return null;
    }
    const entity = world ? world.obtain(id) : new Entity(id);
    entity.update(json);
    world?.follow(entity);
    world?.touched.add(id);
    return entity;
  }

  // The closest entity within `maxDistance` that `accepts(entity)` is true for, or null.
  nearestEntity(accepts = () => true, maxDistance = 32) {
    const here = this.position();
    let best = null;
    let bestDistance = maxDistance;
    for (const entity of this.entities()) {
      if (!accepts(entity)) {
        continue;
      }
      const distance = entity.position.distanceTo(here);
      if (distance <= bestDistance) {
        best = entity;
        bestDistance = distance;
      }
    }
    return best;
  }

  _refreshEntities() {
    if (this._entitiesTick === this._ticks || !this._started) {
      return;
    }
    this._entitiesTick = this._ticks;
    const world = worldEntities(this);
    if (world === null) {
      return;
    }
    const me = this.entityId();
    const { x, y, z } = this.position();
    const { order, ids, xyz } = world;
    const nearby = [];
    const places = [];
    for (let place = 0; place < order.length; place++) {
      const dx = xyz[place * 3] - x;
      const dy = xyz[place * 3 + 1] - y;
      const dz = xyz[place * 3 + 2] - z;
      if (dx * dx + dy * dy + dz * dz <= ENTITY_RANGE * ENTITY_RANGE && ids[place] !== me) {
        nearby.push(order[place]);
        places.push(place);
      }
    }
    this._setEntities(world, nearby, places);
  }

  // The block the bot looks at within `range`, or null (azalea's HitResult).
  blockLookingAt(range = REACH) {
    const eye = this.eyePosition();
    return this._world.raycast(eye, eye.plus(this.viewVector().scaled(range)));
  }

  // The entity the bot looks at within `range` (nothing solid in between), or null.
  entityLookingAt(range = 3) {
    const eye = this.eyePosition();
    const direction = this.viewVector();
    const block = this.blockLookingAt(range);
    const blockDistance = block ? block.hit.distanceTo(eye) : Infinity;
    let best = null;
    let bestDistance = Infinity;
    for (const entity of this.entities(range + 4)) {
      const half = entity.width / 2;
      const distance = rayBox(eye, direction, entity.position.offset(-half, 0, -half), entity.position.offset(half, entity.height, half));
      if (distance !== null && distance <= range && distance < blockDistance && distance < bestDistance) {
        best = entity;
        bestDistance = distance;
      }
    }
    return best;
  }

  // Whether the block is in reach from the eyes (as the server measures it) and can be mined at all.
  canMine(block) {
    return Boolean(block) && block.diggable && this.eyePosition().distanceTo(block.position.offset(0.5, 0.5, 0.5)) <= REACH;
  }

  // --- inventory ---------------------------------------------------------------------------------------------------

  // The player's inventory menu (slots 0-45: crafting, armour, main, hotbar 36-44, offhand 45). Read again only after
  // the server changed a slot.
  inventory() {
    if (this._inventoryDirty || this._inventory === null || this._ticks <= (this._inventoryFreshUntil ?? -1)) {
      this._inventoryDirty = false;
      let json = null;
      try {
        json = this._started ? this._op('inventory') : null;
      } catch {
        json = null;
      }
      if (this._inventory === null) {
        this._inventory = new Menu(json ?? { size: 46, slots: [] }, true);
      } else if (json) {
        this._inventory.fill(json);
      }
    }
    return this._inventory;
  }

  // The container the server has open for the bot (a chest, a plugin menu), or null (azalea's `get_open_container`).
  openedContainer() {
    return this._container;
  }

  // The selected hotbar slot, 0-8.
  selectedHotbarSlot() {
    return this._self()?.heldSlot ?? 0;
  }

  // The stack in the selected hotbar slot, or null.
  heldItem() {
    const inventory = this.inventory();
    return inventory.slots[inventory.hotbarStart + this.selectedHotbarSlot()] ?? null;
  }

  setSelectedHotbarSlot(slot) {
    this._op('setSelectedHotbarSlot', { slot });
    this._stateTick = -1;
  }

  // Puts a stack of this kind in the hand (moving it to the hotbar if needed); resolves once it is there.
  // The move is a click in the player's inventory: with a container open it goes to the wrong window, so that is
  // closed first; and a busy server can answer a click with a resync that undoes it (a stale state id just after a
  // pick-up), so it is tried again, from wherever the stack now is, up to three times.
  async equip(kind) {
    if (this.heldItem()?.kind === kind) {
      return;
    }
    if (this._container) {
      this.closeContainer();
      await this.waitTicks(1);
    }
    for (let attempt = 0; attempt < 3; attempt++) {
      this._op('equip', { name: kind, destination: 'hand' });
      for (let tick = 0; tick < 20; tick++) {
        await this.waitTicks(1);
        this._inventoryDirty = true;
        this._stateTick = -1;
        if (this.heldItem()?.kind === kind) {
          return;
        }
      }
    }
    throw new Error('equip: ' + kind + ' did not reach the hand');
  }

  // Throws `count` items (the whole stack by default) from an inventory slot.
  async throwItem(slot, count) {
    this._op('toss', { slot, count });
    await this.waitTicks(2);
  }

  // Drops the held stack (`all`) or one of it, as the Q key does.
  dropHeld(all = false) {
    this._op('dropHeld', { all });
  }

  swapHands() {
    this._op('swapHands');
  }

  // Creative mode: puts a stack in an inventory slot.
  setCreativeSlot(slot, kind, count = 1) {
    this._op('setCreativeSlot', { slot, item: kind ?? 'air', count: kind ? count : 0 });
  }

  // Clicks a slot of the open container (or the inventory): azalea's ContainerClick with the vanilla button and mode.
  async containerClick(slot, button = 0, mode = 0) {
    const menu = this._container ?? this.inventory();
    if (slot !== -999 && (slot < -1 || slot >= menu.slots.length)) {
      throw new Error('containerClick: slot ' + slot + ' is outside the menu');
    }
    this._op('containerClick', { slot, button, mode, window: menu.id });
    await this.waitTicks(1);
    this._inventoryDirty = true;
    this._refreshContainer();
  }

  closeContainer() {
    if (!this._container) {
      return;
    }
    const closing = this._container;
    this._op('closeContainer');
    this._container = null;
    // azalea copies the container's player part back into the inventory on closing, in the engine's next update:
    // read afresh until then (a read now, cached, was the inventory as it was before the container opened, and a
    // craft on a table looked as if it had made nothing).
    this._inventoryDirty = true;
    this._inventoryFreshUntil = this._ticks + 10;
    this.emit('containerClose', { id: closing.id, menu: closing });
  }

  // Right-clicks the block and resolves with the container it opens (azalea's `open_container_at`), or null if the
  // server opens none within `timeoutMillis`.
  async openContainerAt(position, timeoutMillis = 5000) {
    const opened = this.waitForContainer(timeoutMillis);
    await this.blockInteract(position);
    return opened;
  }

  // Resolves with the next container the server opens (or the one open now, once its contents are in), or null in
  // time.
  waitForContainer(timeoutMillis = 5000) {
    if (this._container && this._container.filled) {
      return Promise.resolve(this._container);
    }
    return new Promise((resolve) => {
      const onOpen = (menu) => {
        clearTimeout(timer);
        resolve(menu);
      };
      const timer = setTimeout(() => {
        this.off('containerOpen', onOpen);
        resolve(null);
      }, timeoutMillis);
      this.once('containerOpen', onOpen);
    });
  }

  _refreshContainer() {
    if (!this._container) {
      return;
    }
    try {
      const json = this._op('container');
      if (json) {
        this._container.fill(json);
      }
    } catch {
      // closed meanwhile
    }
  }

  // --- talking -------------------------------------------------------------------------------------------------------

  // Sends a chat message; one starting with '/' is sent as a command (as azalea's `chat` does).
  chat(message) {
    const text = String(message);
    for (let start = 0; start < Math.max(1, text.length); start += 256) {
      this._spamCounted('chat', { text: text.slice(start, start + 256) });
    }
  }

  // Runs a command (without the slash).
  sendCommand(command) {
    this._spamCounted('sendCommand', { command: String(command) });
  }

  // Vanilla's chat spam guard, kept on this side so a bot is never kicked "for spamming": each chat line or command
  // adds 20, each server tick takes 1 off, and the server kicks above 200. Server ticks, not ours: on a server running
  // at 5 TPS the same pace is four times the spam. The server's game time (sent every second) says how many passed.
  // What would go over waits here, in order, and goes as the budget comes back.
  _spamCounted(op, args) {
    if (this._outbox.length === 0 && this._spam + SPAM_COST <= SPAM_BUDGET) {
      this._spam += SPAM_COST;
      this._op(op, args);
      return;
    }
    if (this._outbox.length >= OUTBOX_LIMIT) {
      this._outbox.shift();
      this._outboxDropped++;
    }
    this._outbox.push([op, args]);
  }

  _flushOutbox() {
    while (this._outbox.length > 0 && !this._ended && this._spam + SPAM_COST <= SPAM_BUDGET) {
      const [op, args] = this._outbox.shift();
      this._spam += SPAM_COST;
      try {
        this._op(op, args);
      } catch {
        // the client is gone
      }
    }
  }

  // Chat lines and commands waiting for the spam budget (see `chat()`).
  pendingChat() {
    return this._outbox.length;
  }

  // Asks the server to complete a command line; resolves with the suggestions' text.
  commandSuggestions(text, timeoutMillis = 5000) {
    const { id } = this._op('tabComplete', { text });
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        this._suggestions.delete(id);
        reject(new Error('command suggestions timed out'));
      }, timeoutMillis);
      this._suggestions.set(id, (matches) => {
        clearTimeout(timer);
        resolve(matches);
      });
    });
  }

  // --- moving and looking ------------------------------------------------------------------------------------------

  // azalea's `walk`: keeps walking this way (a WalkDirection) until told otherwise; 'none' stops.
  walk(direction) {
    this._op('walk', { direction });
  }

  // azalea's `sprint`: keeps sprinting this way (a SprintDirection) until `walk('none')`.
  sprint(direction = SprintDirection.Forward) {
    this._op('sprint', { direction });
  }

  // Jumps once (when on the ground).
  jump() {
    this._op('jump');
  }

  setJumping(jumping) {
    this._op('setJumping', { jumping: Boolean(jumping) });
  }

  setCrouching(crouching) {
    this._op('setCrouching', { crouching: Boolean(crouching) });
  }

  // Stops walking, sprinting, jumping and crouching.
  stopMoving() {
    this.walk(WalkDirection.None);
    this.setJumping(false);
    this.setCrouching(false);
  }

  // azalea's `set_direction`: yRot and xRot in degrees.
  setDirection(yRot, xRot) {
    const pitch = Math.max(-90, Math.min(90, xRot));
    this._op('setDirection', { yRot, xRot: pitch });
    this._turned = { yRot, xRot: pitch, until: this._ticks + 2 };
    this._stateTick = -1;
  }

  // Turns to look at a point; resolves on the next tick, when the server has the new direction.
  lookAt(point) {
    const target = vec(point);
    this._op('lookAt', { x: target.x, y: target.y, z: target.z });
    const eye = this.eyePosition();
    const dx = target.x - eye.x;
    const dy = target.y - eye.y;
    const dz = target.z - eye.z;
    const yRot = (-Math.atan2(dx, dz) * 180) / Math.PI;
    const xRot = (-Math.atan2(dy, Math.sqrt(dx * dx + dz * dz)) * 180) / Math.PI;
    this._turned = { yRot, xRot, until: this._ticks + 2 };
    this._stateTick = -1;
    return this.waitTicks(1);
  }

  // Walks with azalea's path finder until the goal is reached; resolves { reached, position, stalled? }. A goal the
  // path finder can't get closer to for 15 s gives up (`stalled`). `allowMining` lets it break blocks on the way;
  // `retryOnNoPath: false` ends the walk (not reached) at the first search that finds no way at all, where the path
  // finder would otherwise search again every tick.
  async goto(goal, { allowMining = false, retryOnNoPath = true } = {}) {
    const result = await this._opAsync('goto', { goal: goal.toJson(), allowMining, retryOnNoPath });
    return { ...result, position: new Vec3(result.position.x, result.position.y, result.position.z) };
  }

  // Starts walking to the goal and returns at once (azalea's `start_goto`); a new goal replaces the old one.
  startGoto(goal, { allowMining = false, retryOnNoPath = true } = {}) {
    this._op('startGoto', { goal: goal.toJson(), allowMining, retryOnNoPath });
  }

  // Stops after the current step (or at once with `force`).
  stopPathfinding(force = false) {
    this._op('stopPathfinding', { force });
  }

  // What the path finder is doing: { calculating, hasGoal, partial, path: [[x, y, z]...] }.
  pathfinderState() {
    return this._op('pathState');
  }

  // --- mining, building and using things --------------------------------------------------------------------------

  // Mines the block at this position (looking at it first) and resolves once it broke; rejects if mining stopped
  // first (the bot died, moved out of reach, or started mining something else). azalea's `mine`. Bedrock players only
  // guess how long a hand takes for the game's own blocks: `seconds` says it, with a tool or an effect.
  async mine(position, { seconds } = {}) {
    const target = vec(position);
    await this._opAsync('mine', { x: target.x, y: target.y, z: target.z, seconds });
  }

  // Stops mining (azalea's `left_click_mine(false)`).
  stopMining(position) {
    const target = position ? vec(position) : null;
    this._op('stopMining', target ? { x: target.x, y: target.y, z: target.z } : {});
  }

  // Right-clicks a block face (azalea's `block_interact`): places the held block against it, or uses the block.
  // Resolves the sequence number the server acknowledges.
  async blockInteract(position, face = 'up') {
    const target = vec(position).floored();
    await this.lookAt(target.offset(0.5, 0.5, 0.5));
    const { seq } = this._op('blockInteract', { x: target.x, y: target.y, z: target.z, face });
    this._trackAck(seq);
    return seq;
  }

  // Places the held block against `against`'s face (a face name: 'up', 'north'...); resolves the new block's state,
  // or null when nothing was placed within 5 s (no block in hand, or the server refused).
  async placeBlock(against, face = 'up') {
    const offsets = { down: [0, -1, 0], up: [0, 1, 0], north: [0, 0, -1], south: [0, 0, 1], west: [-1, 0, 0], east: [1, 0, 0] };
    const [dx, dy, dz] = offsets[face];
    const destination = vec(against).floored().offset(dx, dy, dz);
    if (this.edition === 'bedrock') {
      return this._placeOnBedrock(vec(against).floored(), face, destination);
    }
    const placed = new Promise((resolve) => {
      const onUpdate = (update) => {
        if (update.position.equals(destination)) {
          finish(update.state.isAir() ? null : update.state);
        }
      };
      const finish = (state) => {
        clearTimeout(timer);
        this.off('blockUpdate', onUpdate);
        if (state) {
          native.addStat('places', 1);
        }
        resolve(state);
      };
      const timer = setTimeout(() => {
        const now = this._world.getBlockState(destination);
        finish(now && !now.isAir() && now.shape !== 'empty' ? now : null);
      }, 5000);
      this.on('blockUpdate', onUpdate);
    });
    // A place attempt counts as the click goes out, whatever the server answers.
    native.addStat('place_attempts', 1);
    await this.blockInteract(against, face);
    return placed;
  }

  // Bedrock tells of no block update: the new block is looked for.
  async _placeOnBedrock(against, face, destination) {
    const before = this._world.getBlockState(destination)?.kind;
    native.addStat('place_attempts', 1);
    await this.blockInteract(against, face);
    for (let tick = 0; tick < 100 && !this._ended; tick++) {
      await this.waitTicks(1);
      const now = this._world.getBlockState(destination);
      if (now && now.kind !== 'air' && now.kind !== before) {
        native.addStat('places', 1);
        return now;
      }
    }
    return null;
  }

  // Right-clicks (azalea's `start_use_item`): the block or entity in front within reach, else the held item (eating,
  // drawing a bow, a menu item). To use the held item whatever is in front, `useItem()`.
  startUseItem() {
    this._op('startUseItem');
  }

  // Uses the held item itself (eat, drink, draw a bow) whatever is in front: a ServerboundUseItem, the packet vanilla
  // sends after a block click that did nothing. `startUseItem()` clicks the block or entity in front instead.
  useItem(hand = 'main') {
    return this._op('useItem', { hand: hand === 'off' ? 'off' : 'main' }).seq;
  }

  releaseUseItem() {
    this._op('releaseUseItem');
  }

  // Eats or drinks the held item; resolves once it was consumed (the stack shrank or food went up), rejects after 3 s.
  async consumeHeld() {
    const before = this.hunger().food;
    const held = this.heldItem();
    // Not `startUseItem()`: facing a block within reach, that clicks the block and the bread is never eaten.
    this.useItem();
    const started = native.now();
    while (native.now() - started < 3000) {
      await this.waitTicks(4);
      const now = this.heldItem();
      if (this.hunger().food > before || (held !== null && (!now || now.kind !== held.kind || now.count < held.count))) {
        return;
      }
    }
    this.releaseUseItem();
    throw new Error('the item was not consumed');
  }

  // Attacks the entity (azalea's `attack`); false when it is gone.
  attack(entity) {
    return this._op('attack', { id: typeof entity === 'number' ? entity : entity.id });
  }

  // Right-clicks the entity (azalea's `entity_interact`); false when it is gone.
  entityInteract(entity) {
    return this._op('entityInteract', { id: typeof entity === 'number' ? entity : entity.id });
  }

  swingArm() {
    this._op('swingArm');
  }

  // Presses a button of the open menu (vanilla's ContainerButtonClick): an enchanting table's offer 0-2, a
  // stonecutter's or loom's recipe by its index, a lectern's page turn.
  containerButton(button) {
    return this._op('containerButton', { button, container: this._container?.id ?? undefined });
  }

  // Picks an offer of the open merchant menu by its index in `offers`: the server moves what it costs from the
  // inventory into the trade slots, and the result appears in slot 2.
  selectTrade(index) {
    this._op('selectTrade', { index });
  }

  // The name an anvil puts on the item in its first slot.
  renameItem(name) {
    this._op('renameItem', { name: String(name) });
  }

  // Writes the lines (up to four) of the sign at `position` (after placing it, while the server waits for the text).
  signUpdate(position, lines, front = true) {
    const at = vec(position).floored();
    this._op('signUpdate', { x: at.x, y: at.y, z: at.z, lines: lines.map(String).slice(0, 4), front });
  }

  // Writes a book and quill in hotbar `slot` (0-8); with a title it is signed (a written book).
  editBook(slot, pages, title = null) {
    this._op('editBook', { slot, pages: pages.map(String), title: title === null ? undefined : String(title) });
  }

  // The biome at each position ('plains', 'river'...), or null where the chunk is not loaded: one engine call.
  biomesAt(positions) {
    return this._op('biomesAt', { positions: positions.map((p) => ({ x: Math.floor(p.x), y: Math.floor(p.y), z: Math.floor(p.z) })) });
  }

  // The biome at the bot's feet.
  biome() {
    try {
      return this.biomesAt([this.position()])[0] ?? null;
    } catch {
      return null;
    }
  }

  // --- life ----------------------------------------------------------------------------------------------------------

  respawn() {
    this._op('respawn');
  }

  // Leaves the server (azalea's `disconnect`).
  disconnect() {
    if (this._ended) {
      return;
    }
    try {
      this._op('disconnect');
    } catch {
      // already gone
    }
    this._onEnded('quit');
  }

  // Resolves after `ticks` game ticks (or when the client ends).
  waitTicks(ticks = 1) {
    const until = this._ticks + Math.max(1, ticks);
    return new Promise((resolve) => {
      const check = () => {
        if (this._ticks >= until || this._ended) {
          this.off('tick', check);
          resolve();
        }
      };
      this.on('tick', check);
    });
  }

  // The latest Bedrock snapshot, including the particle simulation and submitted draw count. With `topics` (an array of
  // names: 'camera', 'sky', 'shapes', 'inventory'..., see BedrockTopics in the types) these parts of what the player
  // knows, as of now: the snapshot leaves out what is large or seldom asked for.
  bedrockState(topics) {
    return this._op('bedrockState', topics === undefined ? undefined : { topics: [].concat(topics) });
  }

  // Bedrock only, from here to `readMap`. What the server registered: 'blocks', 'items', 'biomes', 'dimensions',
  // 'entities', 'commands', 'recipes', 'trims', 'rules', 'shapes', or 'packets' (what this client does with each
  // packet). With a name one entry, or null.
  bedrockRegistry(kind, name) {
    return this._op('bedrockRegistry', { kind, name });
  }

  // Everything known of an entity (or its id): flags, name tag, equipment, effects, seat, animations the server played.
  // Without one, of this player.
  bedrockEntity(entity) {
    return this._op('bedrockEntity', { id: typeof entity === 'object' ? entity?.id : entity });
  }

  // Everything known of a block: its state, boxes, light, block entity, and a custom block's components.
  bedrockBlock(position) {
    const at = vec(position).floored();
    return this._op('block', { x: at.x, y: at.y, z: at.z });
  }

  // The block entities (signs, chests, banners) near the player, nearest first: { kind: 'Sign', radius, limit }.
  blockEntities(options = {}) {
    return this._op('blockEntities', options);
  }

  // What is open in front of the player, or null: a form, an NPC's dialogue, a data driven screen, a sign to write, or
  // the death screen, all in the words of the mc_dialog tool (title, body, inputs by key, buttons by number).
  dialog() {
    return this._op('dialog');
  }

  // Presses a button (its number or label; true or false for a question) after setting inputs by key or label. A data
  // driven screen also takes values alone. What a client would not let the player do throws.
  answerDialog({ button = null, values = {} } = {}) {
    return this._op('answerDialog', { button, values });
  }

  // Closes it as Escape does; with `busy` a form is answered as if the player could not see it at all. Null when
  // nothing was open.
  closeDialog({ busy = false } = {}) {
    return this._op('closeDialog', { busy });
  }

  // With a copy of the game's own pack (bedrockAssets) its screens are laid out as the client does it, with what the
  // server's packs change in them. These four work on the screen in front, or on the HUD when there is none. Places are
  // in pixels of the interface from the top left, for a picture as large as the last one (960x540 before the first):
  // `size` has how many there are.
  //
  // Every part that shows: { screen, size, cursor, parts: [{ name, type, x, y, width, height, text, texture, button }] }.
  // `name` leaves only those whose name, type, text, texture or button has it.
  screenLayout({ name } = {}) {
    return this._op('screenLayout', { name });
  }

  // Moves the mouse there. Answers what is under it, and the text that it brings up beside it.
  pointAt(x, y) {
    return this._op('pointAt', { x, y });
  }

  // Clicks there: a button, a switch, a list, a slot (`button` 'right' and `shift` count as in clickSlot). `text` is
  // typed into a field. Throws for what the client would not let the player use.
  clickAt(x, y, { button = 'left', shift = false, text } = {}) {
    return this._op('clickAt', { x, y, button, shift, text });
  }

  // Turns the mouse wheel there by so many pixels, down when positive.
  scrollAt(x, y, by) {
    return this._op('scrollAt', { x, y, by });
  }

  // Changes variables of the data store that a data driven screen shows, by their full names and unchecked.
  setData(values) {
    return this._op('setData', { values });
  }

  // Moves `count` items (the whole stack by default) between slots: { container, slot } with the container 'inventory'
  // (0-8 the hotbar, 9-35 the rest), 'armor', 'offhand', 'cursor', 'window' or 'crafting'. Different items change
  // places. bedrockState('inventory').requests tells what the server answered.
  moveItem(from, to, count) {
    return this._op('moveItem', { from, to, count });
  }

  // Picks the block or entity as the middle mouse button does.
  pickBlock(position, withData = false) {
    const at = vec(position).floored();
    this._op('pickBlock', { x: at.x, y: at.y, z: at.z, data: withData });
  }

  pickEntity(entity, withData = false) {
    return this._op('pickEntity', { id: typeof entity === 'number' ? entity : entity.id, data: withData });
  }

  // Gets off what the player rides.
  dismount() {
    this._op('dismount');
  }

  // Asks the server to open the player's inventory, or its settings form.
  openInventory() {
    this._op('openInventory');
  }

  openSettings() {
    this._op('openSettings');
  }

  // A map's pixels and decorations: the held map, or the one with this id. Asks the server for one that is not known
  // yet ({ known: false }); writes a PNG with `path`.
  readMap({ id, path } = {}) {
    return this._op('readMap', { id: id === undefined ? undefined : String(id), path });
  }

  bedrockInput(input) {
    return this._op('bedrockInput', input);
  }

  recordStart(path, fps = 30, audio = true) {
    return this._op('recordStart', { path, fps, audio });
  }

  recordStop() {
    return this._op('recordStop');
  }

  // A base64 PNG. Bedrock renders the current view and optionally writes options.path.
  screenshot(options = {}) {
    return this._op('screenshot', options);
  }

  // Bedrock only. Log every client tick (camera, actors, terrain changes) to a .gob.gz movie trace for replay.
  traceStart(path) {
    return this._op('traceStart', { path });
  }

  traceStop() {
    return this._op('traceStop');
  }

  // --- events ----------------------------------------------------------------------------------------------------

  // Everything that adds a listener asks for its list here.
  _list(name) {
    if (this._unheard.delete(name)) {
      native.listens(this._id, name, true);
    }
    return super._list(name);
  }

  // An event found no listener: the engine need not hand over the next one, until there is.
  _unheardOf(name) {
    if (this.emit === EventEmitter.prototype.emit) {
      this._unheard.add(name);
      native.listens(this._id, name, false);
    }
  }

  // `count` game ticks passed (more than one when this runtime fell behind its bots' ticks).
  _onTick(count = 1) {
    this._ticks += count;
    this.emit('tick');
  }

  _onEnded(reason) {
    if (this._ended) {
      return;
    }
    this._ended = true;
    if (this.edition === 'bedrock') {
      worlds.delete(this._worldName);
    }
    unregisterBot(this._id);
    this.emit('ended', reason);
  }

  _trackAck(seq) {
    // A latency of the machine and the network: on its clock whatever the run.
    this._acks.set(seq, native.machineNow());
    if (this._acks.size > 16) {
      this._acks.delete(this._acks.keys().next().value);
    }
  }

  // The server changed a block.
  _onBlock(x, y, z, stateId) {
    this._world._forget(x, y, z);
    if (this.listenerCount('blockUpdate') === 0 && this.emit === EventEmitter.prototype.emit) {
      return;
    }
    const position = new Vec3(x, y, z);
    const state = BlockState.fromId(stateId);
    if (state) {
      state.position = position;
    }
    this.emit('blockUpdate', { position, state });
  }

  // Engine events, re-emitted with their payload turned into this module's types where there is one.
  _onEvent(name, data) {
    switch (name) {
      case 'spawn':
        this._ticks++;
        this._stateTick = -1;
        this._spawned = true;
        this.emit('spawn');
        return;
      case 'chat':
        this.emit('chat', data);
        return;
      case 'setHealth':
      case 'setExperience':
      case 'setHeldSlot':
        this._stateTick = -1;
        break;
      case 'addEntity': {
        if (this.listenerCount('addEntity') === 0) {
          this._unheardOf('addEntity');
          return;
        }
        const entity = this.entity(data.id) ?? Object.assign(new Entity(data.id), { kind: data.kind, category: data.category });
        entity.position.set(data.position.x, data.position.y, data.position.z);
        const world = knownWorld(this);
        world?.touched.add(data.id);
        if (world?.entities.get(data.id) === entity) {
          world.follow(entity);
        }
        // The type's own number from the packet: a fishing bobber's or arrow's owner id.
        entity.data = data.data ?? 0;
        this.emit('addEntity', entity);
        return;
      }
      case 'removeEntities': {
        for (const id of data.ids) {
          const index = this._entityIds.indexOf(id);
          if (index >= 0) {
            this._entities[index].alive = false;
            this._entities.splice(index, 1);
            this._entityIds.splice(index, 1);
            this._entityPlaces.splice(index, 1);
            // Another bot may still have it in sight.
            knownWorld(this)?.touched.add(id);
          }
        }
        break;
      }
      case 'blockChangedAck': {
        const sentAt = this._acks.get(data.seq);
        if (sentAt !== undefined) {
          this._acks.delete(data.seq);
          native.recordAck(native.machineNow() - sentAt);
        }
        break;
      }
      case 'openScreen': {
        const menu = new Menu({ id: data.id, type: data.type, title: data.title, titleJson: data.titleJson, slots: [], size: 0 }, false);
        this._container = menu;
        this.emit('openScreen', data);
        // The contents come in the next packet: announce the container once they are in.
        setTimeout(() => {
          if (this._container === menu) {
            this._refreshContainer();
            menu.filled = true;
            this.emit('containerOpen', menu);
          }
        }, 60);
        return;
      }
      case 'containerClose': {
        const menu = this._container;
        this._container = null;
        this._inventoryDirty = true;
        this._inventoryFreshUntil = this._ticks + 10;
        this.emit('containerClose', { id: data.id, menu });
        return;
      }
      case 'containerSetContent':
      case 'containerSetSlot':
      case 'setPlayerInventory':
      case 'setCursorItem':
        this._inventoryDirty = true;
        this._refreshContainer();
        break;
      case 'addPlayer':
      case 'updatePlayer':
        this._tabList.set(data.username, {
          uuid: data.uuid,
          gameMode: data.gamemode,
          latency: data.ping,
          displayName: data.displayName ?? data.username,
        });
        break;
      case 'removePlayer':
        this._tabList.delete(data.username);
        break;
      case 'setTime': {
        // 26.3 sends the day clock only now and then; in between, the day moves on at the clock's rate (0 with
        // the daylight cycle off), as the vanilla client runs it.
        const gameTime = Number(data.gameTime);
        let dayTime = this.time.dayTime;
        if (data.dayTime !== null && data.dayTime !== undefined) {
          dayTime = Number(data.dayTime);
          this._dayRate = Number(data.dayRate ?? 1);
        } else if (this._dayRate !== undefined && gameTime > this.time.gameTime) {
          dayTime += (gameTime - this.time.gameTime) * this._dayRate;
        }
        if (this._spamTime !== null && gameTime > this._spamTime) {
          this._spam = Math.max(0, this._spam - (gameTime - this._spamTime));
        }
        this._spamTime = gameTime;
        this.time = { gameTime, dayTime };
        this._flushOutbox();
        break;
      }
      case 'commands':
        this.commands = data;
        break;
      case 'updateAdvancements': {
        const completed = updateAdvancements(this.advancements, data);
        this.emit('updateAdvancements', data);
        for (const advancement of completed) {
          this.emit('advancement', advancement);
        }
        return;
      }
      case 'awardStats':
        for (const stat of data.stats) {
          this.stats.set(stat.type + ':' + stat.key, stat.value);
        }
        break;
      case 'containerSetData':
        if (this._container && this._container.id === data.id) {
          this._container.data[data.property] = data.value;
        }
        break;
      case 'merchantOffers':
        if (this._container && this._container.id === data.id) {
          this._container.offers = data.offers;
        }
        break;
      case 'commandSuggestions': {
        const waiter = this._suggestions.get(data.id);
        if (waiter) {
          this._suggestions.delete(data.id);
          waiter(data.matches);
        }
        break;
      }
      case 'bossEvent':
        if (data.op === 'remove') {
          this.bossBars.delete(data.id);
        } else {
          this.bossBars.set(data.id, { ...(this.bossBars.get(data.id) ?? { title: '', progress: 1, color: 'white' }), ...withoutUndefined(data) });
        }
        break;
      case 'setPlayerTeam':
        updateTeams(this.teams, data);
        break;
      case 'gameEvent':
        if (data.event === 'StartRaining') {
          this.raining = true;
        } else if (data.event === 'StopRaining') {
          this.raining = false;
          this.thundering = false;
        } else if (data.event === 'ThunderLevelChange') {
          this.thundering = data.param > 0.5;
        }
        break;
      case 'respawn':
        this._setEntities(null, [], []);
        this._stateTick = -1;
        break;
      case 'error':
        if (this.listenerCount('error') === 0) {
          native.log(this._username, 'error', data.message);
          return;
        }
        this.emit('error', new Error(data.message));
        return;
      default:
        if (!this.emit(name, data)) {
          this._unheardOf(name);
        }
        return;
    }
    this.emit(name, data);
  }
}

// Applies an updateAdvancements packet to the known advancements; returns those it completed. The first packet after
// joining (`reset`) is the whole tree with what was done before, so it completes nothing.
function updateAdvancements(known, data) {
  if (data.reset) {
    known.clear();
  }
  for (const id of data.removed) {
    known.delete(id);
  }
  for (const added of data.added) {
    const before = known.get(added.id);
    known.set(added.id, { ...added, criteria: before?.criteria ?? {}, done: before?.done ?? false });
  }
  const completed = [];
  for (const [id, criteria] of Object.entries(data.progress)) {
    const advancement = known.get(id) ?? { id, title: null, parent: null, requirements: [], criteria: {}, done: false };
    advancement.criteria = { ...advancement.criteria, ...criteria };
    const was = advancement.done;
    // Every group of the requirements has a criterion done (vanilla's AdvancementRequirements.test).
    const requirements = advancement.requirements;
    advancement.done = requirements.length > 0 && requirements.every((group) => group.some((name) => advancement.criteria[name] != null));
    known.set(id, advancement);
    if (advancement.done && !was && !data.reset) {
      completed.push(advancement);
    }
  }
  return completed;
}

function withoutUndefined(object) {
  const out = {};
  for (const [key, value] of Object.entries(object)) {
    if (value !== undefined && key !== 'op') {
      out[key] = value;
    }
  }
  return out;
}

function updateTeams(teams, data) {
  if (data.op === 'remove') {
    teams.delete(data.team);
    return;
  }
  const team = teams.get(data.team) ?? { name: data.team, members: new Set() };
  if (data.params) {
    Object.assign(team, data.params);
  }
  for (const member of data.players ?? []) {
    if (data.op === 'leave') {
      team.members.delete(member);
    } else {
      team.members.add(member);
    }
  }
  teams.set(data.team, team);
}

function rayBox(origin, direction, min, max) {
  let tmin = -Infinity;
  let tmax = Infinity;
  for (const axis of ['x', 'y', 'z']) {
    if (Math.abs(direction[axis]) < 1e-9) {
      if (origin[axis] < min[axis] || origin[axis] > max[axis]) {
        return null;
      }
      continue;
    }
    let t1 = (min[axis] - origin[axis]) / direction[axis];
    let t2 = (max[axis] - origin[axis]) / direction[axis];
    if (t1 > t2) {
      [t1, t2] = [t2, t1];
    }
    tmin = Math.max(tmin, t1);
    tmax = Math.min(tmax, t2);
    if (tmin > tmax) {
      return null;
    }
  }
  return tmin >= 0 ? tmin : tmax >= 0 ? 0 : null;
}

function spawnOptions(options) {
  const out = { username: options.username };
  if (options.address) {
    const address = String(options.address);
    const colon = address.lastIndexOf(':');
    const hasPort = colon > address.lastIndexOf(']') && (address.startsWith('[') || address.indexOf(':') === colon);
    const host = hasPort ? address.slice(0, colon) : address;
    const port = hasPort ? address.slice(colon + 1) : null;
    out.host = host;
    if (port) {
      out.port = Number(port);
    }
  }
  if (options.host) {
    out.host = options.host;
  }
  if (options.port) {
    out.port = options.port;
  }
  for (const key of ['auth', 'viewDistance', 'email', 'simulated', 'handshakeHost', 'bedrockAssets']) {
    if (options[key] !== undefined) {
      out[key] = options[key];
    }
  }
  return out;
}

export default Client;
