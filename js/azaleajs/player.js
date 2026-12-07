// One player on a server, with the verbs an archetype needs: walking (azalea's path finder), looking, chat and
// commands, fighting, digging, placing, using items, blocks and entities, and clicking menus. The underlying azalea
// client is `player.client` (azaleajs:client) for anything these verbs leave out.
//
// azalea speaks the server's version (26.3) itself, ends each tick, announces the loaded level, accepts the resource
// pack and reads every registry.
import { EventEmitter } from 'azaleajs:events';
import { Client, RadiusGoal, XZRadiusGoal, WalkDirection, SprintDirection, REACH, registry } from 'azaleajs:client';
import { Vec3 } from 'azaleajs:vec3';
import { BlockState } from 'azaleajs:block';
import { Senses } from 'azaleajs:senses';
import { native, wallTimeout } from 'azaleajs:runtime';

// The server version this client speaks.
export const BOT_PROTOCOL = '26.3';

const CHAT_KEPT = 500;
const DEFAULT_GOTO_TIMEOUT_MILLIS = 30000;
const DEFAULT_WAIT_MILLIS = 5000;
// Unreachable goals: how many are kept, and how far the bot may have gone from where it tried before it tries again.
const UNREACHABLE_KEPT = 32;
const UNREACHABLE_NEAR = 6;

export class Player extends EventEmitter {

  constructor(options) {
    super();
    this.name = options.name;
    this.host = options.host ?? null;
    this.port = options.port ?? null;
    this.handshakeHost = options.handshakeHost ?? null;
    // The bot's random source (its seeded stream under --seed, see azaleajs:random).
    this.random = options.random ?? Math.random;
    this.client = null;
    this.chat = [];
    this.ended = false;
    this.endReason = null;
    this.joinedAt = 0;
    this.senses = new Senses(this);
    // Counts walks started and stopped, so a walk notices that another walk or stop() took over.
    this.walkNumber = 0;
    // The control states (setControlState, hold), named as mineflayer names them.
    this.controls = { ...CONTROL_STATES };
  }

  // Resolves once the player has spawned; rejects with the kick or error that stopped it first.
  join(timeoutMillis) {
    return new Promise((resolve, reject) => {
      const options = { username: this.name };
      if (this.host) {
        options.host = this.host;
      }
      if (this.port) {
        options.port = this.port;
      }
      if (this.handshakeHost) {
        options.handshakeHost = this.handshakeHost;
      }
      const client = Client.join(options);
      this.client = client;
      client.on('chat', (packet) => this.onMessage(packet.message, packet.overlay ? 'game_info' : packet.kind));
      client.on('resourcePackPush', () => this.emit('resourcePack'));
      let settled = false;
      // On the wall clock in a sprinted run too: a real server's login takes the time it takes.
      const timer = wallTimeout(() => {
        settled = true;
        client.disconnect();
        reject(new Error(this.name + ' did not spawn within ' + timeoutMillis / 1000 + ' s'));
      }, timeoutMillis);
      client.once('spawn', () => {
        if (settled) {
          return;
        }
        settled = true;
        clearTimeout(timer);
        this.onFirstSpawn(client);
        resolve(this);
      });
      client.once('ended', (reason) => {
        if (settled) {
          return;
        }
        settled = true;
        clearTimeout(timer);
        reject(new Error(this.name + (String(reason).startsWith('kicked') ? ' was kicked while joining: ' + String(reason).slice(8) : ' could not join: ' + reason)));
      });
    });
  }

  // The command tree the server declares to this player (the fuzzer walks it); it is sent again on a change.
  get commandTree() {
    return this.client ? this.client.commands : null;
  }

  onFirstSpawn(client) {
    this.joinedAt = Date.now();
    this.senses.attach(client);
    client.on('death', (data) => {
      // What vanilla said ("<name> was blown up by Creeper"), for whoever counts deaths by cause.
      this.lastDeathMessage = data?.message ?? '';
      this.emit('death');
    });
    client.on('ended', (reason) => this.finish(String(reason ?? 'disconnected')));
    client.on('error', (failure) => this.emit('problem', 'connection error: ' + failure.message));
  }

  onMessage(text, position) {
    this.chat.push({ at: Date.now(), position, text });
    if (this.chat.length > CHAT_KEPT) {
      this.chat.shift();
    }
    this.senses.onMessage(text);
    this.emit('message', text, position);
  }

  finish(reason) {
    if (this.ended) {
      return;
    }
    this.ended = true;
    this.endReason = reason;
    this.emit('ended', reason);
  }

  get alive() {
    return this.client !== null && !this.ended;
  }

  quit() {
    if (this.client !== null && !this.ended) {
      this.client.disconnect();
    }
    this.finish('quit');
  }

  // Where the player is and what it carries.

  position() {
    return this.client.position();
  }

  distanceTo(point) {
    return this.client.position().distanceTo(toVec3(point));
  }

  health() {
    return this.client.health();
  }

  food() {
    return this.client.hunger().food;
  }

  // The kind of the held stack ('bread'), or null.
  heldItem() {
    return this.client.heldItem()?.kind ?? null;
  }

  // The stacks in the player's inventory.
  items() {
    return this.client.inventory().playerItems();
  }

  itemNamed(kind) {
    return this.client.inventory().find(kind);
  }

  async equip(kind) {
    if (this.itemNamed(kind) === null) {
      return false;
    }
    await this.client.equip(kind);
    return true;
  }

  selectSlot(slot) {
    this.client.setSelectedHotbarSlot(slot);
  }

  // Chat and commands.

  say(text) {
    this.client.chat(text);
  }

  command(text) {
    this.client.sendCommand(text.startsWith('/') ? text.slice(1) : text);
  }

  chatSince(sinceMillis) {
    const lines = [];
    for (const line of this.chat) {
      if (line.at >= sinceMillis) {
        lines.push(line.text);
      }
    }
    return lines;
  }

  // Whether any chat line since `sinceMillis` (since joining by default) matches (a string it contains, or a RegExp).
  saw(pattern, sinceMillis = 0) {
    for (const line of this.chat) {
      if (line.at >= sinceMillis && matches(line.text, pattern)) {
        return true;
      }
    }
    return false;
  }

  // Resolves with the first chat line after now that matches (a string it contains, or a RegExp), or null in time.
  waitForChat(pattern, timeoutMillis = DEFAULT_WAIT_MILLIS) {
    return new Promise(resolve => {
      const listener = text => {
        if (matches(text, pattern)) {
          clearTimeout(timer);
          this.off('message', listener);
          resolve(text);
        }
      };
      const timer = setTimeout(() => {
        this.off('message', listener);
        resolve(null);
      }, timeoutMillis);
      this.on('message', listener);
    });
  }

  // Runs a command and resolves with the chat lines the server sent back within the wait.
  // Runs the command and returns what the server said back in the next `waitMillis`. The wait starts once the command
  // has left (it may wait for the spam budget, see Client.chat) and is counted in server time too: a server running
  // slow, or stalled, has not had `waitMillis` to answer yet. At most 20 s more.
  async commandAndListen(text, waitMillis = 1000) {
    const before = Date.now();
    this.command(text);
    const queuedUntil = Date.now() + 20000;
    while (this.client.pendingChat() > 0 && Date.now() < queuedUntil) {
      await sleep(50);
    }
    const sentTime = this.client.time.gameTime;
    await sleep(waitMillis);
    const serverTicks = Math.ceil(waitMillis / 50) + 20;
    const until = Date.now() + 20000;
    while (this.chatSince(before).length === 0 && this.client.time.gameTime - sentTime < serverTicks && Date.now() < until) {
      await sleep(100);
    }
    return this.chatSince(before);
  }

  // The commands the server lets this player complete from an empty slash.
  async availableCommands() {
    try {
      const suggestions = await this.client.commandSuggestions('/', DEFAULT_WAIT_MILLIS);
      return suggestions.map((text) => text.replace(/^\//, ''));
    } catch {
      return [];
    }
  }

  // Walking and looking.

  // Walks to within `range` blocks of the point; resolves 'arrived', or the reason it gave up.
  async goto(point, range = 1, timeoutMillis = DEFAULT_GOTO_TIMEOUT_MILLIS) {
    return this.walkTo(new RadiusGoal(toVec3(point), range), timeoutMillis);
  }

  async gotoXZ(x, z, range = 1, timeoutMillis = DEFAULT_GOTO_TIMEOUT_MILLIS) {
    return this.walkTo(new XZRadiusGoal(x, z, range), timeoutMillis);
  }

  // Walks with azalea's path finder (it finds partial paths into unloaded chunks and replans as it walks, so a long
  // walk is one goto); resolves 'arrived', 'stopped' (another walk or stop() took over), 'stalled', 'timeout' or
  // 'not reached'.
  // With `noPathMillis` set on the player (a goal-pursuing bot sets it), a search that finds no way at all, not even a
  // partial one, ends the walk ('no path'; once more after a second when it ended at once, as the chunks round a bot
  // that just arrived may still be coming in) instead of being searched again every tick until the stall. A goal that
  // ended 'no path' or 'stalled' is remembered for `unreachableMillis` (60 s) while the bot is still near where it
  // tried from: a walk to it then ends at once ('no path'), with no search.
  async walkTo(goal, timeoutMillis = DEFAULT_GOTO_TIMEOUT_MILLIS) {
    this.walkNumber++;
    const walkNumber = this.walkNumber;
    const careful = Boolean(this.noPathMillis);
    const key = careful ? goalKey(goal) : null;
    if (careful && this.knownUnreachable(key)) {
      this.walksSkipped = (this.walksSkipped ?? 0) + 1;
      return 'no path';
    }
    let timedOut = false;
    const started = Date.now();
    const timer = setTimeout(() => {
      timedOut = true;
      this.client.stopPathfinding(true);
    }, timeoutMillis);
    let outcome;
    try {
      for (let attempt = 0; ; attempt++) {
        const from = this.position();
        const result = await this.client.goto(goal, { retryOnNoPath: !careful });
        outcome = result.reached ? 'arrived' : result.stalled ? 'stalled' : 'not reached';
        if (!careful || outcome !== 'not reached' || timedOut || this.walkNumber !== walkNumber) {
          break;
        }
        // Not reached with no retry: a search found no way on. Where it got nowhere at all, there is no path; a walk
        // that went some way first (a partial path to its end) only did not get there.
        const moved = this.position().distanceTo(from);
        if (moved >= 2) {
          break;
        }
        outcome = 'no path';
        const quick = Date.now() - started < 1500 && moved < 1;
        if (attempt > 0 || !quick || !this.alive) {
          break;
        }
        await sleep(1000);
        if (this.walkNumber !== walkNumber || timedOut) {
          break;
        }
      }
    } catch (failure) {
      outcome = failure.message ?? String(failure);
    } finally {
      clearTimeout(timer);
    }
    if (outcome === 'arrived') {
      return outcome;
    }
    if (this.walkNumber !== walkNumber) {
      return 'stopped';
    }
    if (timedOut) {
      return 'timeout';
    }
    if (careful && (outcome === 'no path' || outcome === 'stalled')) {
      this.rememberUnreachable(key);
    }
    return outcome;
  }

  // Whether a walk to this goal (goalKey) failed lately from about here.
  knownUnreachable(key) {
    const entry = this.unreachable?.get(key);
    if (!entry) {
      return false;
    }
    if (Date.now() > entry.until || this.position().distanceTo(entry.from) > UNREACHABLE_NEAR) {
      this.unreachable.delete(key);
      return false;
    }
    return true;
  }

  rememberUnreachable(key) {
    this.unreachable = this.unreachable ?? new Map();
    this.unreachable.delete(key);
    this.unreachable.set(key, { until: Date.now() + (this.unreachableMillis ?? 60000), from: this.position() });
    // Bounded: the oldest goes.
    if (this.unreachable.size > UNREACHABLE_KEPT) {
      this.unreachable.delete(this.unreachable.keys().next().value);
    }
  }

  // A straight leg on the controls, no path finding, jumping whatever blocks the way. `yRot`
  // is azalea's (degrees, 0 = south, 90 = west). Resolves the blocks it covered.
  async walkStraight(yRot, millis, sprint = false) {
    this.walkNumber++;
    const walkNumber = this.walkNumber;
    const start = this.position();
    this.client.setDirection(yRot, 0);
    await this.client.waitTicks(1);
    if (sprint) {
      this.client.sprint(SprintDirection.Forward);
    } else {
      this.client.walk(WalkDirection.Forward);
    }
    const until = Date.now() + millis;
    try {
      while (Date.now() < until && this.alive && this.walkNumber === walkNumber) {
        const physics = this.client.physics();
        this.client.setJumping(physics.horizontalCollision || physics.inWater || physics.inLava);
        await sleep(100);
      }
    } finally {
      if (this.alive) {
        this.client.stopMoving();
      }
    }
    return this.alive ? horizontalDistance(start, this.position()) : 0;
  }

  // A shared value every bot of the process sees (the first writer wins with setIfAbsent).
  sharedGet(key) {
    return JSON.parse(native.kvGet(String(key)));
  }

  sharedSet(key, value) {
    native.kvSet(String(key), JSON.stringify(value));
  }

  // An atomic counter every bot of the process shares; returns the new value (1 for the first caller).
  sharedIncrement(key) {
    return native.kvIncrement(String(key));
  }

  sharedSetIfAbsent(key, value) {
    return JSON.parse(native.kvSetIfAbsent(String(key), JSON.stringify(value)));
  }

  // Keeps walking after the entity (re-aiming each second) until stop(), another walk, or the entity is gone.
  follow(entity, range = 2) {
    this.walkNumber++;
    const walkNumber = this.walkNumber;
    const step = () => {
      if (!this.alive || this.walkNumber !== walkNumber || !entity.alive) {
        return;
      }
      if (this.distanceTo(entity.position) > range) {
        this.client.startGoto(new RadiusGoal(entity.position, range));
      }
      setTimeout(step, 1000);
    };
    step();
  }

  stop() {
    this.walkNumber++;
    this.controls = { ...CONTROL_STATES };
    this.client.stopPathfinding(true);
    this.client.stopMoving();
  }

  // A random point on the ground within `radius` blocks of `around` (the player by default).
  // A point is on the ground when a player can stand there: something solid below (not leaves, not a fluid) and
  // room for feet and head. Up to 8 random columns are tried, each searched 10 blocks up and down from `around`'s
  // height for its highest standing spot; a column inside a tree canopy has none. When no column has one (the
  // chunks are not loaded yet), the last point drawn is returned at `around`'s height.
  randomPointNear(radius, around) {
    const centre = around ? toVec3(around) : this.position();
    let point = null;
    for (let attempt = 0; attempt < 8; attempt++) {
      const angle = this.random() * Math.PI * 2;
      const distance = this.random() * radius;
      point = new Vec3(centre.x + Math.cos(angle) * distance, centre.y, centre.z + Math.sin(angle) * distance);
      const ground = this.groundNear(point, 10);
      if (ground !== null) {
        return ground;
      }
    }
    return point;
  }

  // The highest standing spot in this point's column within `span` blocks of its height, or null.
  groundNear(point, span = 10) {
    const x = Math.floor(point.x);
    const z = Math.floor(point.z);
    const base = Math.floor(point.y) - span - 1;
    const positions = [];
    for (let y = base; y <= base + 2 * span + 3; y++) {
      positions.push({ x, y, z });
    }
    let blocks;
    try {
      blocks = this.client._op('blocksAt', { positions });
    } catch {
      return null;
    }
    const solid = (block) => block && block.boundingBox !== 'empty' && !block.liquid && !String(block.name).endsWith('leaves');
    const open = (block) => block && block.boundingBox === 'empty' && !block.liquid;
    // The highest spot: the surface, not a cave pocket under it.
    for (let index = blocks.length - 2; index >= 1; index--) {
      if (solid(blocks[index - 1]) && open(blocks[index]) && open(blocks[index + 1])) {
        return new Vec3(point.x, base + index, point.z);
      }
    }
    return null;
  }

  async lookAt(point) {
    await this.client.lookAt(toVec3(point));
  }

  async lookAround() {
    this.client.setDirection(this.random() * 360 - 180, (this.random() - 0.5) * 60);
    await this.client.waitTicks(1);
  }

  // Walks one way (a WalkDirection: 'forward', 'left'...) for a while, then stops.
  async step(direction, millis) {
    this.client.walk(direction);
    await sleep(millis);
    this.client.walk(WalkDirection.None);
  }

  async jump() {
    this.client.jump();
    await sleep(300);
  }

  // Entities around the player.

  entities() {
    return this.client.entities();
  }

  // The closest entity within `maxDistance` that `accepts(entity)` returns true for, or null.
  nearestEntity(accepts, maxDistance = 32) {
    return this.client.nearestEntity(accepts, maxDistance);
  }

  nearestPlayer(maxDistance = 32, allowed = null) {
    return this.nearestEntity(entity => isPlayerAllowed(entity, allowed), maxDistance);
  }

  nearestHostile(maxDistance = 16) {
    return this.nearestEntity(isHostile, maxDistance);
  }

  nearestDroppedItem(maxDistance = 16) {
    return this.nearestEntity(isDroppedItem, maxDistance);
  }

  nearestNamed(names, maxDistance = 16) {
    return this.nearestEntity(entity => names.includes(entity.kind) || names.includes(entity.username), maxDistance);
  }

  // Swings at the entity when it is in reach; resolves true when it hit.
  async attack(entity) {
    if (!entity.alive || this.client.eyePosition().distanceTo(entity.aimPoint()) > REACH) {
      return false;
    }
    await this.client.lookAt(entity.aimPoint());
    return Boolean(this.client.attack(entity));
  }

  async useEntity(entity) {
    await this.client.lookAt(entity.aimPoint());
    this.client.entityInteract(entity);
  }

  // Blocks around the player.

  blockAt(point) {
    return this.client.world().getBlockState(toVec3(point).floored());
  }

  blockAtCursor() {
    return this.client.blockLookingAt(REACH);
  }

  // The closest block whose kind is in `kinds` (registry names), within `maxDistance`, or null.
  nearestBlock(kinds, maxDistance = 16) {
    const known = kinds.filter((kind) => registry().block(kind) !== null);
    if (known.length === 0) {
      return null;
    }
    return this.client.world().findBlock(known, { maxDistance });
  }

  // Whether the block can be mined from where the player stands (measured from the eyes, as the server does).
  canReach(block) {
    return this.client.canMine(block);
  }

  // Resolves true when the block was dug; false when the player cannot mine it, or mining stopped first (the player
  // died, moved, or another dig started).
  async dig(block) {
    if (!this.client.canMine(block)) {
      return false;
    }
    try {
      await this.client.mine(block.position);
    } catch {
      return false;
    }
    return true;
  }

  // Places the held block on top of `below`; resolves the placed position or null.
  async placeOn(below) {
    if (!this.client.heldItem()) {
      return null;
    }
    const placed = await this.client.placeBlock(below.position, 'up');
    return placed ? below.position.offset(0, 1, 0) : null;
  }

  async useBlock(block) {
    await this.client.blockInteract(block.position);
  }

  // Uses the held item itself (a menu item, food, a bow), whatever is in front: a right-click would open the
  // chest the bot happens to face instead, and azalea never follows a block click with the item's own use.
  useHeldItem() {
    this.client.useItem();
  }

  swing() {
    this.client.swingArm();
  }

  async drop(kind, count = 1) {
    const item = this.itemNamed(kind);
    if (item === null) {
      return false;
    }
    await this.client.throwItem(item.slot, Math.min(count, item.count));
    return true;
  }

  // Menus: chests, inventory GUIs, anything the server opens as a container.

  get openedContainer() {
    return this.client.openedContainer();
  }

  // Resolves with the container the server opens within the wait (or the one open now), or null.
  waitForContainer(timeoutMillis = DEFAULT_WAIT_MILLIS) {
    return this.client.waitForContainer(timeoutMillis);
  }

  // The container's own slots (not the player inventory under it) that hold an item.
  containerSlots() {
    const menu = this.client.openedContainer();
    if (!menu) {
      return [];
    }
    const filled = [];
    for (let slot = 0; slot < menu.playerStart; slot++) {
      const item = menu.slots[slot];
      if (item) {
        filled.push(slotEntry(slot, item));
      }
    }
    return filled;
  }

  async clickSlot(slot, button = 0, mode = 0) {
    await this.client.containerClick(slot, button, mode);
  }

  closeContainer() {
    this.client.closeContainer();
  }

  // The control states, as mineflayer names them (hold() and `player.bot.setControlState` use them): 'forward',
  // 'back', 'left', 'right', 'jump', 'sprint' and 'sneak'. The four directions combine into one azalea WalkDirection.
  setControlState(control, state) {
    if (!(control in CONTROL_STATES)) {
      throw new Error('no control "' + control + '" (' + Object.keys(CONTROL_STATES).join(', ') + ')');
    }
    this.controls[control] = Boolean(state);
    if (control === 'jump') {
      this.client.setJumping(this.controls.jump);
    } else if (control === 'sneak') {
      this.client.setCrouching(this.controls.sneak);
    } else {
      this.applyWalkControls();
    }
  }

  getControlState(control) {
    return Boolean(this.controls[control]);
  }

  clearControlStates() {
    this.controls = { ...CONTROL_STATES };
    this.client.stopMoving();
  }

  applyWalkControls() {
    const controls = this.controls;
    const ahead = (controls.forward ? 1 : 0) - (controls.back ? 1 : 0);
    const side = (controls.left ? 1 : 0) - (controls.right ? 1 : 0);
    if (controls.sprint && ahead > 0) {
      this.client.sprint(side > 0 ? SprintDirection.ForwardLeft : side < 0 ? SprintDirection.ForwardRight : SprintDirection.Forward);
      return;
    }
    this.client.walk(WALK_DIRECTIONS[ahead + 1][side + 1]);
  }

  // --- Short names for the verbs above ----------------------------------------------------------------------------

  // Holds a control ('forward', 'back', 'left', 'right', 'jump', 'sprint', 'sneak') for a while, then lets go.
  async hold(control, millis) {
    this.setControlState(control, true);
    await sleep(millis);
    if (this.alive) {
      this.setControlState(control, false);
    }
  }

  // Walks with the path finder to an azalea goal; 'arrived' or why it gave up (walkTo).
  walk(goal, timeoutMillis = DEFAULT_GOTO_TIMEOUT_MILLIS) {
    return this.walkTo(goal, timeoutMillis);
  }

  // Frees a walk stuck on a block edge: a jump back.
  nudgeWhenStuck(reason) {
    if (reason !== 'stuck') {
      return;
    }
    this.setControlState('jump', true);
    this.setControlState('back', true);
    setTimeout(() => {
      if (this.alive) {
        this.setControlState('jump', false);
        this.setControlState('back', false);
      }
    }, 350);
  }

  // The container the server has open, or null.
  get openWindow() {
    return this.openedContainer;
  }

  // The container the server opens within the wait (or the one open now), or null.
  waitForWindow(timeoutMillis = DEFAULT_WAIT_MILLIS) {
    return this.waitForContainer(timeoutMillis);
  }

  // The container's own filled slots as { slot, name, label, lore, count } (`name` is the item's registry name, as
  // mineflayer's item.name; `kind` the same, as containerSlots gives it).
  windowSlots() {
    return this.containerSlots().map((entry) => ({ slot: entry.slot, name: entry.kind, kind: entry.kind, label: entry.label, lore: entry.lore, count: entry.count }));
  }

  // closeContainer.
  closeWindow() {
    this.closeContainer();
  }

  // A mineflayer-shaped bot, a small part of mineflayer's API over azalea's client (see MineflayerBot below); anything
  // else is on `player.client`.
  get bot() {
    if (this.client === null) {
      return null;
    }
    if (this.mineflayerBot === undefined || this.mineflayerBot.client !== this.client) {
      this.mineflayerBot = new MineflayerBot(this);
    }
    return this.mineflayerBot;
  }
}

const CONTROL_STATES = Object.freeze({ forward: false, back: false, left: false, right: false, jump: false, sprint: false, sneak: false });

// [ahead + 1][side + 1]: ahead -1 back, 1 forward; side -1 right, 1 left.
const WALK_DIRECTIONS = [
  [WalkDirection.BackwardRight, WalkDirection.Backward, WalkDirection.BackwardLeft],
  [WalkDirection.Right, WalkDirection.None, WalkDirection.Left],
  [WalkDirection.ForwardRight, WalkDirection.Forward, WalkDirection.ForwardLeft],
];

// mineflayer's angles: yaw in radians, 0 facing north (-z), counter-clockwise; pitch in radians, up positive.
// azalea's: yRot in degrees, 0 facing south (+z), clockwise; xRot in degrees, down positive.
function mineflayerYaw(yRot) {
  const yaw = Math.PI - (yRot * Math.PI) / 180;
  return ((yaw % (2 * Math.PI)) + 2 * Math.PI) % (2 * Math.PI);
}

function mineflayerPitch(xRot) {
  return (-xRot * Math.PI) / 180;
}

// mineflayer's block faces by number (a block_dig packet's `face`, placeBlock's face vector).
const MINEFLAYER_FACES = ['down', 'up', 'north', 'south', 'west', 'east'];
const FACE_VECTORS = { '0,-1,0': 'down', '0,1,0': 'up', '0,0,-1': 'north', '0,0,1': 'south', '-1,0,0': 'west', '1,0,0': 'east' };
// mineflayer's events, as the Player or its azalea client sends them: [source, event, adapt the arguments].
const MINEFLAYER_EVENTS = {
  spawn: ['client', 'spawn', () => []],
  death: ['player', 'death', () => []],
  end: ['player', 'ended', (reason) => [reason]],
  kicked: ['player', 'ended', (reason) => (String(reason).startsWith('kicked') ? [String(reason).replace(/^kicked:?\s*/, ''), false] : null)],
  messagestr: ['player', 'message', (text, position) => [text, position]],
  message: ['player', 'message', (text, position) => [text, position]],
  windowOpen: ['client', 'containerOpen', (menu) => [menu]],
  windowClose: ['client', 'containerClose', (closed) => [closed.menu]],
  blockUpdate: ['client', 'blockUpdate', (update) => [null, update.state]],
  entitySpawn: ['client', 'addEntity', (entity) => [entity]],
  physicsTick: ['client', 'tick', () => []],
  physicTick: ['client', 'tick', () => []],
};

// The part of mineflayer's `bot` reachable through `player.bot` (and `this.bot` in an archetype), on azalea's client
// with mineflayer's semantics, for code written against the mineflayer API:
//   who and where it is: username, entity, health, food, foodSaturation, oxygenLevel, time, game, experience,
//     entities, players, registry (blocksByName, itemsByName, foodsByName, entitiesByName, blocks, items)
//   its hands and inventory: heldItem, inventory (slots, items()), currentWindow, equip, consume, toss, tossStack,
//     clickWindow, closeWindow, setQuickBarSlot, activateItem, deactivateItem
//   the world: blockAt, blockAtCursor, entityAtCursor, findBlock, canDigBlock, dig, placeBlock, activateBlock,
//     activateEntity, attack, world.raycast
//   its controls: setControlState, getControlState, clearControlStates, look, lookAt, swingArm, chat, quit,
//     tabComplete, pathfinder (setGoal, goto, stop, isMoving), acceptResourcePack
//   events: on, once, off, removeListener (spawn, death, end, kicked, messagestr, windowOpen, ...; other names go to
//     the azalea client's events)
//   packets: _client.write(name, params) for these serverbound packets: block_dig, arm_animation, held_item_slot,
//     use_item, block_place, use_entity, entity_action, chat_message, chat_command, client_command, close_window,
//     window_click, set_creative_slot
// Positions are Vec3s, items azalea's ItemStacks (`name` and `type` as mineflayer's), blocks azaleajs:block's
// BlockStates (`name` too), entities azalea's (azaleajs:client Entity). Everything else is on `player.client`.
class MineflayerBot {
  constructor(player) {
    this.player = player;
    this.client = player.client;
    this.listeners = new Map();
    this._client = new MineflayerPackets(this);
    this.world = { raycast: (from, direction, range) => this.raycast(from, direction, range) };
    this.pathfinder = {
      setGoal: (goal) => (goal ? this.client.startGoto(goal) : this.client.stopPathfinding(true)),
      // mineflayer-pathfinder's goto rejects when it does not get there.
      goto: async (goal) => {
        const outcome = await this.player.walkTo(goal);
        if (outcome !== 'arrived') {
          throw new Error('goto: ' + outcome);
        }
      },
      stop: () => this.client.stopPathfinding(false),
      isMoving: () => Boolean(this.client.pathfinderState().hasGoal),
    };
  }

  get username() {
    return this.client.username();
  }

  // mineflayer's bot.entity: the player's own position, angles and size.
  get entity() {
    const direction = this.client.direction();
    const physics = this.client.physics();
    return {
      id: this.client.entityId(),
      type: 'player',
      username: this.client.username(),
      position: this.client.position(),
      velocity: physics.velocity,
      onGround: physics.onGround,
      isInWater: Boolean(physics.inWater),
      yaw: mineflayerYaw(direction.yRot),
      pitch: mineflayerPitch(direction.xRot),
      height: this.client.dimensions().height,
      width: this.client.dimensions().width,
    };
  }

  get health() {
    return this.client.health();
  }

  get food() {
    return this.client.hunger().food;
  }

  get foodSaturation() {
    return this.client.hunger().saturation;
  }

  get oxygenLevel() {
    return this.client.airSupply();
  }

  // mineflayer's bot.time: the day clock (timeOfDay 0-23999, isDay before 13000 and from 23000), the day count and
  // the world's age, in ticks.
  get time() {
    const dayTime = this.client.time.dayTime;
    const timeOfDay = ((dayTime % 24000) + 24000) % 24000;
    return {
      time: dayTime,
      timeOfDay,
      day: Math.floor(dayTime / 24000),
      isDay: timeOfDay < 13000 || timeOfDay >= 23000,
      age: this.client.time.gameTime,
    };
  }

  get game() {
    return { gameMode: this.client.gameMode(), dimension: this.client.dimension() };
  }

  get experience() {
    return this.client.experience();
  }

  get heldItem() {
    return this.client.heldItem();
  }

  get inventory() {
    const menu = this.client.inventory();
    return { id: 0, slots: menu.slots, items: () => menu.playerItems() };
  }

  get currentWindow() {
    return this.client.openedContainer();
  }

  // Entities by id, as mineflayer's bot.entities.
  get entities() {
    const byId = {};
    for (const entity of this.client.entities()) {
      byId[entity.id] = entity;
    }
    return byId;
  }

  // Players in sight by name, as mineflayer's bot.players ({ username, entity }).
  get players() {
    const byName = {};
    for (const entity of this.client.entities()) {
      if (entity.kind === 'player' && entity.username) {
        byName[entity.username] = { username: entity.username, entity };
      }
    }
    return byName;
  }

  // mineflayer's bot.registry (minecraft-data's tables): blocks, items, foods and entities by name and by id.
  get registry() {
    if (mineflayerRegistry === null) {
      const data = registry();
      const byName = (list) => Object.fromEntries(list.map((entry) => [entry.name, entry]));
      const byId = (list) => Object.fromEntries(list.map((entry) => [entry.id, entry]));
      mineflayerRegistry = {
        version: { minecraftVersion: data.version, version: data.protocol },
        blocksByName: byName(data.blocks),
        itemsByName: byName(data.items),
        foodsByName: byName(data.foods),
        entitiesByName: byName(data.entities),
        blocks: byId(data.blocks),
        items: byId(data.items),
        foods: byId(data.foods),
        entities: byId(data.entities),
        blocksArray: data.blocks,
        itemsArray: data.items,
      };
    }
    return mineflayerRegistry;
  }

  chat(text) {
    this.player.say(text);
  }

  quit() {
    this.player.quit();
  }

  end() {
    this.player.quit();
  }

  setControlState(control, state) {
    this.player.setControlState(control, state);
  }

  getControlState(control) {
    return this.player.getControlState(control);
  }

  clearControlStates() {
    this.player.clearControlStates();
  }

  // mineflayer's look: yaw and pitch in its radians.
  async look(yaw, pitch) {
    this.client.setDirection(180 - (yaw * 180) / Math.PI, (-pitch * 180) / Math.PI);
    await this.client.waitTicks(1);
  }

  lookAt(point) {
    return this.player.lookAt(point);
  }

  attack(entity) {
    return this.client.attack(entity);
  }

  activateItem(offHand = false) {
    if (offHand) {
      this.client.useItem('off');
    } else {
      this.client.startUseItem();
    }
  }

  deactivateItem() {
    this.client.releaseUseItem();
  }

  swingArm() {
    this.client.swingArm();
  }

  setQuickBarSlot(slot) {
    this.client.setSelectedHotbarSlot(slot);
  }

  blockAt(point) {
    return this.player.blockAt(point);
  }

  // The block under the crosshair within `maxDistance` (mineflayer's default 256), or null.
  blockAtCursor(maxDistance = 256) {
    return this.client.blockLookingAt(maxDistance);
  }

  // The entity under the crosshair within `maxDistance` (mineflayer's 3.5), or null.
  entityAtCursor(maxDistance = 3.5) {
    return this.client.entityLookingAt(maxDistance);
  }

  // mineflayer's findBlock({ matching, maxDistance, point }): the nearest block whose id or name `matching` gives (one,
  // a list, or a function of the block), or null.
  findBlock(options = {}) {
    const found = this.findBlocks({ ...options, count: 1 });
    return found.length > 0 ? this.blockAt(found[0]) : null;
  }

  // mineflayer's findBlocks: the positions of up to `count` matching blocks, nearest first.
  findBlocks({ matching, maxDistance = 16, count = 1, point = null } = {}) {
    const origin = point ? toVec3(point) : this.client.position();
    if (typeof matching === 'function') {
      return this.scanBlocks(matching, Math.min(maxDistance, 16), count, origin);
    }
    const wanted = (Array.isArray(matching) ? matching : [matching]).map((entry) => (typeof entry === 'number' ? registry().blockById(entry)?.name : String(entry)))
      .filter((name) => name && registry().block(name) !== null);
    if (wanted.length === 0) {
      return [];
    }
    return this.client.world().findBlocks(wanted, { maxDistance, count, origin });
  }

  // A function `matching` reads every block of the cube round `origin` (16 blocks at most each way).
  scanBlocks(matching, radius, count, origin) {
    const centre = origin.floored();
    const positions = [];
    const span = Math.ceil(radius);
    for (let dy = -span; dy <= span; dy++) {
      for (let dx = -span; dx <= span; dx++) {
        for (let dz = -span; dz <= span; dz++) {
          if (dx * dx + dy * dy + dz * dz <= radius * radius) {
            positions.push({ x: centre.x + dx, y: centre.y + dy, z: centre.z + dz });
          }
        }
      }
    }
    const blocks = this.client._op('blocksAt', { positions });
    const found = [];
    blocks.forEach((info, index) => {
      if (!info) {
        return;
      }
      const block = BlockState.fromJson(info, positions[index]);
      if (block && matching(block)) {
        found.push(block.position);
      }
    });
    found.sort((a, b) => a.distanceTo(origin) - b.distanceTo(origin));
    return found.slice(0, count);
  }

  // mineflayer's canDigBlock: a block that can be dug at all, within reach of the eyes.
  canDigBlock(block) {
    return this.client.canMine(block);
  }

  // mineflayer's dig: resolves once the block broke, rejects when digging stopped first.
  async dig(block) {
    if (!(await this.player.dig(block))) {
      throw new Error('Digging aborted');
    }
  }

  stopDigging() {
    this.client.stopMining();
  }

  // mineflayer's placeBlock(referenceBlock, faceVector): the held block against that face; rejects when no block
  // appeared, as mineflayer's does.
  async placeBlock(referenceBlock, faceVector) {
    const face = FACE_VECTORS[[faceVector.x, faceVector.y, faceVector.z].join(',')];
    if (!face) {
      throw new Error('placeBlock: not a face vector: ' + JSON.stringify(faceVector));
    }
    const placed = await this.client.placeBlock(referenceBlock.position, face);
    if (!placed) {
      throw new Error('No block has been placed : the block is still ' + (this.blockAt(referenceBlock.position.offset(faceVector.x, faceVector.y, faceVector.z))?.name ?? 'air'));
    }
  }

  async activateBlock(block) {
    await this.client.blockInteract(block.position);
  }

  async activateEntity(entity) {
    await this.player.useEntity(entity);
  }

  // mineflayer's equip(item, destination): an item (or its numeric type, or its name) into the hand; 'off-hand' swaps
  // it there afterwards. Armour slots are not kept.
  async equip(item, destination = 'hand') {
    const kind = itemKind(item);
    if (kind === null) {
      throw new Error('equip: no item ' + JSON.stringify(item));
    }
    if (this.client.inventory().find(kind) === null) {
      throw new Error("Can't find " + kind + ' in slots');
    }
    if (destination !== 'hand' && destination !== 'off-hand') {
      throw new Error('equip: destination ' + destination + ' is not kept (hand, off-hand)');
    }
    await this.client.equip(kind);
    if (destination === 'off-hand') {
      this.client.swapHands();
      await this.client.waitTicks(1);
    }
  }

  // mineflayer's unequip('hand'): the held stack into another inventory slot.
  async unequip(destination = 'hand') {
    const held = this.client.heldItem();
    const empty = this.client.inventory().firstEmptySlot();
    if (destination !== 'hand' || !held || empty === null) {
      return;
    }
    await this.client.containerClick(held.slot, 0, 1);
  }

  // mineflayer's consume: eats or drinks what is held; rejects when it was not consumed.
  async consume() {
    await this.client.consumeHeld();
  }

  // mineflayer's toss(itemType, metadata, count): throws `count` (null: 1) of the first stack of that item.
  async toss(itemType, metadata, count) {
    const kind = itemKind(itemType);
    const stack = kind === null ? null : this.client.inventory().find(kind);
    if (stack === null) {
      throw new Error('toss: no ' + (kind ?? itemType) + ' in the inventory');
    }
    await this.client.throwItem(stack.slot, Math.min(count ?? 1, stack.count));
  }

  // mineflayer's tossStack(item): throws the whole stack.
  async tossStack(item) {
    await this.client.throwItem(item.slot, item.count);
  }

  // mineflayer's clickWindow(slot, mouseButton, mode) on the open window, else the inventory; a slot outside the
  // window is refused, as mineflayer refused it.
  async clickWindow(slot, mouseButton, mode) {
    await this.client.containerClick(slot, mouseButton, mode);
  }

  closeWindow() {
    this.client.closeContainer();
  }

  // mineflayer's tabComplete(text, assumeCommand, sendBlockInSight, timeout): the server's completions as
  // { match, tooltip } (mineflayer 4's shape).
  async tabComplete(text, assumeCommand = false, sendBlockInSight = true, timeout = 5000) {
    const line = assumeCommand && !String(text).startsWith('/') ? '/' + text : String(text);
    const matches = await this.client.commandSuggestions(line, timeout);
    return matches.map((match) => ({ match, tooltip: undefined }));
  }

  // mineflayer's world.raycast(from, direction, range): the first block on the ray, or null.
  raycast(from, direction, range) {
    const start = toVec3(from);
    const unit = toVec3(direction).clone().normalize();
    return this.client.world().raycast(start, start.plus(unit.scaled(range)));
  }

  acceptResourcePack() {
  }

  denyResourcePack() {
  }

  on(name, listener) {
    this.listen(name, listener, false);
    return this;
  }

  once(name, listener) {
    this.listen(name, listener, true);
    return this;
  }

  off(name, listener) {
    const key = this.listeners.get(listener);
    if (key && key.name === name) {
      key.source.off(key.event, key.wrapper);
      this.listeners.delete(listener);
    }
    return this;
  }

  removeListener(name, listener) {
    return this.off(name, listener);
  }

  removeAllListeners(name) {
    for (const [listener, key] of [...this.listeners]) {
      if (name === undefined || key.name === name) {
        this.off(key.name, listener);
      }
    }
    return this;
  }

  listen(name, listener, once) {
    const [sourceName, event, adapt] = MINEFLAYER_EVENTS[name] ?? ['client', name, (...args) => args];
    const source = sourceName === 'player' ? this.player : this.client;
    const wrapper = (...args) => {
      const adapted = adapt(...args);
      if (adapted === null) {
        return;
      }
      if (once) {
        this.off(name, listener);
      }
      listener(...adapted);
    };
    this.listeners.set(listener, { name, event, source, wrapper });
    source.on(event, wrapper);
  }
}

let mineflayerRegistry = null;

// An item as mineflayer's calls take it: an Item (its `name`), a numeric item id, or a name.
function itemKind(item) {
  if (item === null || item === undefined) {
    return null;
  }
  if (typeof item === 'number') {
    return registry().items.find((entry) => entry.id === item)?.name ?? null;
  }
  if (typeof item === 'object') {
    return item.kind ?? item.name ?? null;
  }
  return String(item).replace(/^minecraft:/, '');
}

// `bot._client.write(name, params)`: serverbound packets written by hand, by node-minecraft-protocol's names, sent as
// the same 26.3 packets through azalea's ops. A name it does not know is an error that lists the ones it does.
class MineflayerPackets {
  constructor(bot) {
    this.bot = bot;
  }

  write(name, params = {}) {
    const client = this.bot.client;
    const at = (location) => ({ x: Number(location?.x ?? 0), y: Number(location?.y ?? 0), z: Number(location?.z ?? 0) });
    const hand = (value) => (Number(value) === 1 ? 'off' : 'main');
    switch (name) {
      case 'block_dig': {
        // status: 0 start, 1 cancel, 2 finish digging, 3 drop the stack, 4 drop one, 5 release the used item (an
        // arrow, a meal), 6 swap the hands.
        const status = Number(params.status);
        const face = MINEFLAYER_FACES[Number(params.face)] ?? 'up';
        const action = { 0: 'start', 1: 'cancel', 2: 'finish' }[status];
        if (action) {
          client._op('playerAction', { action, ...at(params.location), face });
        } else if (status === 3 || status === 4) {
          client.dropHeld(status === 3);
        } else if (status === 5) {
          client.releaseUseItem();
        } else if (status === 6) {
          client.swapHands();
        } else {
          throw new Error('block_dig: no status ' + params.status);
        }
        return;
      }
      case 'arm_animation':
        client.swingArm();
        return;
      case 'held_item_slot':
        client.setSelectedHotbarSlot(Number(params.slotId ?? params.slot));
        return;
      case 'use_item':
        client._op('rawUseItem', { hand: hand(params.hand) });
        return;
      case 'block_place': {
        const face = typeof params.direction === 'number' ? MINEFLAYER_FACES[params.direction] : params.direction;
        const args = { ...at(params.location), face: face ?? 'up', hand: hand(params.hand) };
        if (params.cursorX !== undefined) {
          args.cursor = { x: Number(params.cursorX), y: Number(params.cursorY), z: Number(params.cursorZ) };
        }
        const { seq } = client._op('blockInteract', args);
        client._trackAck(seq);
        return;
      }
      case 'use_entity':
        // mouse: 0 interact, 1 attack, 2 interact at.
        if (Number(params.mouse) === 1) {
          client._op('rawAttack', { id: Number(params.target) });
        } else {
          client._op('rawInteract', { id: Number(params.target), hand: hand(params.hand), sneaking: Boolean(params.sneaking) });
        }
        return;
      case 'entity_action':
        // actionId: 0 start sneaking, 1 stop (the 26.x sneak is the player input's; azalea sends it).
        if (Number(params.actionId) === 0 || Number(params.actionId) === 1) {
          client.setCrouching(Number(params.actionId) === 0);
          return;
        }
        throw new Error('entity_action: action ' + params.actionId + ' is not kept (0 and 1: sneaking)');
      case 'chat_message':
        client.chat(String(params.message));
        return;
      case 'chat_command':
      case 'chat_command_signed':
        client.sendCommand(String(params.command));
        return;
      case 'client_command':
        if (Number(params.actionId ?? params.payload) === 0) {
          client.respawn();
          return;
        }
        throw new Error('client_command: action ' + (params.actionId ?? params.payload) + ' is not kept (0: respawn)');
      case 'close_window':
        client.closeContainer();
        return;
      case 'window_click':
        client.containerClick(Number(params.slot), Number(params.mouseButton ?? 0), Number(params.mode ?? 0)).catch(() => {});
        return;
      case 'set_creative_slot':
        client.setCreativeSlot(Number(params.slot), itemKind(params.item?.name ?? params.item?.itemId ?? null), Number(params.item?.itemCount ?? params.item?.count ?? 1));
        return;
      default:
        throw new Error('_client.write: no packet ' + name + ' (block_dig, arm_animation, held_item_slot, use_item, block_place, '
          + 'use_entity, entity_action, chat_message, chat_command, client_command, close_window, window_click, set_creative_slot)');
    }
  }
}

// Whether one of the lines (as commandAndListen returns them) contains the text.
export function anyLineIncludes(lines, text) {
  if (!lines) {
    return false;
  }
  for (const line of lines) {
    if (line.includes(text)) {
      return true;
    }
  }
  return false;
}

export function sleep(millis) {
  return new Promise(resolve => setTimeout(resolve, millis));
}

// A goal as a short key, its numbers to whole blocks: two walks to the same spot have the same key.
export function goalKey(goal) {
  return JSON.stringify(goal.toJson(), (name, value) => (typeof value === 'number' ? Math.floor(value) : value));
}

export function horizontalDistance(from, to) {
  const dx = to.x - from.x;
  const dz = to.z - from.z;
  return Math.sqrt(dx * dx + dz * dz);
}

export function toVec3(point) {
  if (point instanceof Vec3) {
    return point;
  }
  if (point.position) {
    return point.position;
  }
  return new Vec3(point.x, point.y, point.z);
}

// One filled slot as the menu tools show it: the slot number a click takes, then the item as itemEntry gives it.
export function slotEntry(slot, item) {
  return { slot, ...itemEntry(item) };
}

// An item as the menu tools show it: its kind, its name and lore as plain text, and the count.
export function itemEntry(item) {
  return { kind: item.kind, label: itemLabel(item), lore: itemLore(item), count: item.count };
}

// The item's custom name as plain text, else its vanilla name.
export function itemLabel(item) {
  if (item.customName) {
    return textOf(item.customName);
  }
  return item.displayName ?? item.kind;
}

// The item's lore lines as plain text.
export function itemLore(item) {
  const lore = item.lore;
  const lines = [];
  if (!lore || lore.length === 0) {
    return lines;
  }
  const entries = Array.isArray(lore) ? lore : [lore];
  for (const entry of entries) {
    lines.push(textOf(entry));
  }
  return lines;
}

function matches(text, pattern) {
  if (pattern instanceof RegExp) {
    return pattern.test(text);
  }
  return text.includes(pattern);
}

function isPlayerAllowed(entity, allowed) {
  if (entity.kind !== 'player' || !entity.username) {
    return false;
  }
  if (allowed === null) {
    return true;
  }
  return allowed.has(entity.username);
}

function isHostile(entity) {
  return entity.category === 'hostile';
}

function isDroppedItem(entity) {
  return entity.kind === 'item';
}

// Plain text from whatever the server sent: a string, JSON text, a chat component, or a component as NBT.
export function textOf(value) {
  if (value === null || value === undefined) {
    return '';
  }
  if (typeof value === 'string') {
    return textOfString(value);
  }
  if (Array.isArray(value)) {
    let text = '';
    for (const part of value) {
      text += textOf(part);
    }
    return text;
  }
  if (typeof value.type === 'string' && value.value !== undefined) {
    return textOf(simplifyNbt(value));
  }
  if (typeof value !== 'object') {
    return String(value);
  }
  let text = '';
  if (typeof value.text === 'string') {
    text += value.text;
  } else if (typeof value[''] === 'string') {
    text += value[''];
  } else if (typeof value.translate === 'string') {
    text += value.fallback ?? value.translate;
  }
  if (value.extra) {
    text += textOf(value.extra);
  }
  return text;
}

function textOfString(value) {
  const trimmed = value.trim();
  if (!trimmed.startsWith('{') && !trimmed.startsWith('[') && !trimmed.startsWith('"')) {
    return value;
  }
  try {
    return textOf(JSON.parse(trimmed));
  } catch {
    return value;
  }
}

function simplifyNbt(tag) {
  if (tag.type === 'compound') {
    const simple = {};
    for (const key of Object.keys(tag.value)) {
      simple[key] = simplifyNbt(tag.value[key]);
    }
    return simple;
  }
  if (tag.type === 'list') {
    const items = [];
    for (const item of tag.value.value) {
      items.push(simplifyNbt({ type: tag.value.type, value: item }));
    }
    return items;
  }
  return tag.value;
}
