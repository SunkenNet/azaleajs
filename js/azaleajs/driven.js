// A Player driven by hand through the mc_* tools (by an agent such as Claude), instead of an archetype. The world's
// columns come from the engine (`column` op). It joins like every bot (azaleajs:player: the resource pack) and adds
// what the tools need: angles in the game's degrees (azalea's: yaw 0 = south, turning clockwise, pitch positive looking
// down), keys, clicks on blocks, entities and menu slots, a walk to a point, waiting for chat, a container or a place,
// the HUD as text (azaleajs:hud), and the world it knows as palette chunk columns, which screenshots are drawn from.
import { BlockState } from 'azaleajs:block';
import { Vec3 } from 'azaleajs:vec3';
import { WalkDirection, SprintDirection } from 'azaleajs:client';
import { BedrockDialogs } from 'azaleajs:bedrock-dialogs';
import { Dialogs } from 'azaleajs:dialogs';
import { Hud } from 'azaleajs:hud';
import { Player, itemEntry, sleep, slotEntry } from 'azaleajs:player';

const AIR = new Set(['minecraft:air', 'minecraft:cave_air', 'minecraft:void_air']);
const MOVE_KEYS = new Set(['W', 'S', 'A', 'D', 'CTRL']);
const REACH_BLOCKS = 5;
const WALK_RANGE_BLOCKS = 1;
const WALK_TIMEOUT_MILLIS = 60000;
const POLL_MILLIS = 25;
// The packets a server answers a menu click with: a container opening or closing, or slots (and the cursor) changing.
const MENU_EVENTS = ['openScreen', 'containerClose', 'containerSetContent', 'containerSetSlot', 'setCursorItem',
  'setPlayerInventory'];
// A menu redraws in a burst of slot packets, often a tick or two after the click: the answer counts as complete once
// the server has been quiet this long.
const ANSWER_QUIET_MILLIS = 150;
const FACE_STEPS = { down: [0, -1, 0], up: [0, 1, 0], north: [0, 0, -1], south: [0, 0, 1], west: [-1, 0, 0], east: [1, 0, 0] };

// A yaw in (-180, 180].
// What mc_entities shows of a Bedrock client model: enough to assert state and pose.
function modelSummary(model) {
  const states = {};
  for (const [name, controller] of Object.entries(model.controllers ?? {})) states[name] = controller.state;
  return {
    entity: model.entity, geometry: model.geometry, textures: model.textures, texturePacks: model.texture_packs, states,
    controllers: model.controllers, animations: model.animations, variables: model.variables,
    landmarks: model.landmarks, quads: model.quads, events: model.events ?? [], fallback: model.fallback ?? null,
    problems: model.problems ?? [],
  };
}

function wrapYaw(yaw) {
  let wrapped = yaw % 360;
  if (wrapped > 180) {
    wrapped -= 360;
  }
  if (wrapped <= -180) {
    wrapped += 360;
  }
  return wrapped;
}

export class DrivenPlayer extends Player {

  constructor(options) {
    super(options);
    this.stateNames = new Map();
    this.hud = new Hud();
    this.dialogs = new Dialogs(this.hud);
    // The keys held down (W, A, S, D, SPACE, SHIFT, CTRL).
    this.keys = new Set();
  }

  // The HUD is listened to from the moment the client exists: a server sends its scoreboard and tab list while the
  // player is still joining. The client is created synchronously inside super.join.
  join(timeoutMillis) {
    const joining = super.join(timeoutMillis);
    this.hud.attach(this.client);
    if (this.client.edition === 'bedrock') {
      this.dialogs = new BedrockDialogs();
    }
    this.dialogs.attach(this.client);
    return joining;
  }

  onFirstSpawn(client) {
    super.onFirstSpawn(client);
    client.on('receiveChunk', (chunk) => this.emit('column', chunk.x, chunk.z));
    client.on('blockUpdate', (update) => this.emit('blockChange', Math.floor(update.position.x / 16), Math.floor(update.position.z / 16)));
  }

  pose() {
    const position = this.client.position();
    const { yRot, xRot } = this.client.direction();
    return {
      x: position.x,
      y: position.y,
      z: position.z,
      yaw: wrapYaw(yRot),
      pitch: xRot,
      eyeHeight: this.client.dimensions().eyeHeight,
    };
  }

  status() {
    const cursor = this.blockUnderCrosshair();
    let lookingAt = null;
    if (cursor) {
      lookingAt = { block: 'minecraft:' + cursor.kind, x: cursor.position.x, y: cursor.position.y, z: cursor.position.z };
    }
    return {
      player: this.name,
      pose: this.pose(),
      dimension: (this.client.dimension() ?? '').replace('minecraft:', ''),
      gameMode: this.client.gameMode(),
      health: this.client.health(),
      food: this.client.hunger().food,
      heldItem: this.heldItem(),
      hotbarSlot: this.client.selectedHotbarSlot(),
      lookingAt,
    };
  }

  // A key held down or let go: W A S D walk (CTRL sprints forward), SPACE jumps, SHIFT crouches, 1-9 pick the hotbar
  // slot, Q drops the held stack. False for a key it doesn't know.
  setKey(key, held) {
    if (MOVE_KEYS.has(key) || key === 'SPACE' || key === 'SHIFT') {
      if (held) {
        this.keys.add(key);
      } else {
        this.keys.delete(key);
      }
      if (key === 'SPACE') {
        this.client.setJumping(held);
      } else if (key === 'SHIFT') {
        this.client.setCrouching(held);
      } else {
        this.applyMoveKeys();
      }
      return true;
    }
    if (held && /^[1-9]$/.test(key)) {
      this.client.setSelectedHotbarSlot(Number(key) - 1);
      return true;
    }
    if (held && key === 'Q' && this.client.heldItem()) {
      this.client.dropHeld(true);
      return true;
    }
    return false;
  }

  // azalea's walk or sprint direction for the movement keys held.
  applyMoveKeys() {
    const forward = this.keys.has('W') && !this.keys.has('S');
    const backward = this.keys.has('S') && !this.keys.has('W');
    const left = this.keys.has('A') && !this.keys.has('D');
    const right = this.keys.has('D') && !this.keys.has('A');
    let direction = WalkDirection.None;
    if (forward) {
      direction = left ? WalkDirection.ForwardLeft : right ? WalkDirection.ForwardRight : WalkDirection.Forward;
    } else if (backward) {
      direction = left ? WalkDirection.BackwardLeft : right ? WalkDirection.BackwardRight : WalkDirection.Backward;
    } else if (left) {
      direction = WalkDirection.Left;
    } else if (right) {
      direction = WalkDirection.Right;
    }
    if (forward && this.keys.has('CTRL')) {
      this.client.sprint(direction === WalkDirection.Forward ? SprintDirection.Forward : direction);
    } else {
      this.client.walk(direction);
    }
  }

  async lookBy(yawDegrees, pitchDegrees) {
    const pose = this.pose();
    await this.lookTo(pose.yaw + yawDegrees, pose.pitch + pitchDegrees);
  }

  async lookTo(yawDegrees, pitchDegrees) {
    this.client.setDirection(yawDegrees, Math.max(-90, Math.min(90, pitchDegrees)));
    await this.client.waitTicks(1);
  }

  // The block under the crosshair within reach, or null.
  blockUnderCrosshair() {
    return this.client.blockLookingAt(REACH_BLOCKS);
  }

  // Left hits the entity under the crosshair or breaks the block, right uses the entity or the block (or the held item
  // when there is neither). On Bedrock middle picks the entity or the block.
  async click(button) {
    const entity = this.client.entityLookingAt(REACH_BLOCKS);
    if (this.client.edition === 'bedrock' && entity === null && button === 'right') {
      // The client clicks the exact point of the block under the crosshair.
      const target = this.blockUnderCrosshair();
      this.client.startUseItem();
      return 'used ' + (target?.kind ?? this.heldItem() ?? 'an empty hand');
    }
    if (button === 'middle') {
      return this.pick(entity);
    }
    if (entity !== null) {
      return this.clickEntity(button, entity);
    }
    const target = this.blockUnderCrosshair();
    if (button === 'left') {
      if (target === null) {
        this.client.swingArm();
        return 'nothing in reach';
      }
      await this.client.mine(target.position);
      return 'broke ' + target.kind;
    }
    if (target !== null) {
      await this.client.blockInteract(target.position, target.face ?? 'up');
      return 'used ' + target.kind;
    }
    this.client.startUseItem();
    return 'used ' + (this.heldItem() ?? 'an empty hand');
  }

  pick(entity) {
    if (this.client.edition !== 'bedrock') {
      throw new Error('the middle button works on Bedrock only');
    }
    if (entity !== null) {
      this.client.pickEntity(entity);
      return 'picked ' + entity.kind;
    }
    const target = this.blockUnderCrosshair();
    if (target === null) {
      return 'nothing in reach';
    }
    this.client.pickBlock(target.position);
    return 'picked ' + target.kind;
  }

  // Uses, attacks or picks an entity by its id, wherever the player looks.
  actOnEntity(id, action) {
    const entity = this.client.entity(id);
    if (entity === null) {
      throw new Error('no entity ' + id + ' near the player; mc_entities lists them');
    }
    let done;
    if (action === 'attack') {
      done = this.client.attack(entity);
    } else if (action === 'pick') {
      done = this.client.pickEntity(entity);
    } else {
      done = this.client.entityInteract(entity);
    }
    return { entity: entity.kind, action, done: done !== false };
  }

  // Uses (places the held block against), breaks or picks a block by its position.
  async actOnBlock(position, action, face, seconds) {
    const block = this.client.world().getBlockState(position)?.kind ?? null;
    if (action === 'break') {
      await this.client.mine(position, { seconds });
      return { block, action, done: true };
    }
    if (action === 'pick') {
      this.client.pickBlock(position);
      return { block, action, done: true };
    }
    await this.client.blockInteract(position, face);
    await this.client.waitTicks(4);
    const [dx, dy, dz] = FACE_STEPS[face];
    const beside = position.offset(dx, dy, dz);
    return { block, action, done: true, now: this.client.world().getBlockState(position)?.kind ?? null, beside: this.client.world().getBlockState(beside)?.kind ?? null };
  }

  async clickEntity(button, entity) {
    const name = entity.username ?? entity.kind ?? 'an entity';
    if (button === 'left') {
      return this.client.attack(entity) === false ? 'entity out of reach' : 'hit ' + name;
    }
    return this.client.entityInteract(entity) === false ? 'entity out of reach' : 'used ' + name;
  }

  // Clicks like click() and resolves { result, window }: the container the server opened for it (a chest, a menu)
  // while the click ran or within waitMillis after, else null.
  async clickWatchingWindow(button, waitMillis) {
    let opened = null;
    const listener = menu => {
      opened = menu;
    };
    this.client.on('containerOpen', listener);
    try {
      const result = await this.click(button);
      const deadline = Date.now() + waitMillis;
      while (opened === null && Date.now() < deadline) {
        await sleep(POLL_MILLIS);
      }
      return { result, window: opened };
    } finally {
      this.client.off('containerOpen', listener);
    }
  }

  // Menus.

  // A container in short: its title as plain text, its kind and how many slots it has above the player's inventory.
  windowSummary(menu) {
    return { title: menu.title, type: menu.kind, size: menu.playerStart };
  }

  // The open container as the mc_window tool shows it, with its filled slots, or { open: false }; the item on the
  // cursor when there is one; and with withInventory the player's own filled slots, numbered as a click takes them.
  windowView(withInventory) {
    const menu = this.client.openedContainer();
    let view = { open: false };
    if (menu) {
      view = { open: true, ...this.windowSummary(menu), slots: this.containerSlots() };
    }
    const cursor = (menu ?? this.client.inventory()).cursor;
    if (cursor) {
      view.cursor = itemEntry(cursor);
    }
    if (withInventory) {
      view.inventory = this.inventorySlots();
    }
    return view;
  }

  // The player's own filled slots. Under an open container they carry the container's numbers for them; with none
  // open, the inventory's own (0 the crafting result, 1 to 4 the grid, 5 to 8 armour, 9 to 35 the main inventory, 36
  // to 44 the hotbar, 45 the off hand). hotbar is the hotbar position, as mc_scroll takes it.
  inventorySlots() {
    const open = this.client.openedContainer();
    const menu = open ?? this.client.inventory();
    const first = open ? menu.playerStart : 0;
    const filled = [];
    for (let slot = first; slot < menu.slots.length; slot++) {
      const item = menu.slots[slot];
      if (!item) {
        continue;
      }
      const entry = slotEntry(slot, item);
      if (slot >= menu.hotbarStart && slot < menu.hotbarStart + 9) {
        entry.hotbar = slot - menu.hotbarStart;
      }
      filled.push(entry);
    }
    return filled;
  }

  // Clicks a slot of the open container, or of the player's inventory when none is open (button 0 left, 1 right; mode
  // 0 a click, 1 a shift-click), and resolves how the server answered within waitMillis:
  // { opened, closed, slotUpdates }.
  async clickAndWait(slot, button, mode, waitMillis) {
    const open = this.client.openedContainer();
    const menu = open ?? this.client.inventory();
    if (slot < 0 || slot >= menu.slots.length) {
      throw new Error('slot ' + slot + ' is not in the ' + (open ? 'open window' : 'inventory')
        + ' (0 to ' + (menu.slots.length - 1) + ')');
    }
    const answer = this.menuAnswer(waitMillis);
    await this.client.containerClick(slot, button, mode);
    return answer;
  }

  // Starts listening for menu packets now; resolves once the server sent some and then went ANSWER_QUIET_MILLIS
  // without another, or after waitMillis.
  menuAnswer(waitMillis) {
    const client = this.client;
    const answer = { opened: false, closed: false, slotUpdates: 0 };
    return new Promise(resolve => {
      let quietTimer = null;
      let deadlineTimer = null;
      const listeners = [];
      const finish = () => {
        clearTimeout(quietTimer);
        clearTimeout(deadlineTimer);
        for (const [name, listener] of listeners) {
          client.off(name, listener);
        }
        resolve(answer);
      };
      for (const name of MENU_EVENTS) {
        const listener = () => {
          if (name === 'openScreen') {
            answer.opened = true;
          } else if (name === 'containerClose') {
            answer.closed = true;
          } else {
            answer.slotUpdates++;
          }
          clearTimeout(quietTimer);
          quietTimer = setTimeout(finish, ANSWER_QUIET_MILLIS);
        };
        listeners.push([name, listener]);
        client.on(name, listener);
      }
      deadlineTimer = setTimeout(finish, waitMillis);
    });
  }

  // Closes the open container; returns its title, or null when none was open.
  closeOpenWindow() {
    const menu = this.client.openedContainer();
    if (!menu) {
      return null;
    }
    const title = menu.title;
    this.closeContainer();
    return title;
  }

  // Waiting.

  // Waits until one of the conditions holds, or millis pass. chat: a RegExp that a chat line arriving from now on
  // matches; window: true for a container opening from now on; dialog: true for the server showing a dialog from now
  // on; near: { x, y, z, distance } that the player comes within. Resolves what was met first ({ chat: line },
  // { window: summary }, { dialog: view } or { near: distance }), or null at the timeout
  // or when the player left the server.
  async waitUntil(conditions, millis) {
    let met = null;
    const onMessage = text => {
      if (met === null && conditions.chat && conditions.chat.test(text)) {
        met = { chat: text };
      }
    };
    const onWindow = window => {
      if (met === null && conditions.window) {
        met = { window: this.windowSummary(window) };
      }
    };
    const onDialog = dialog => {
      if (met === null && conditions.dialog) {
        met = { dialog };
      }
    };
    this.on('message', onMessage);
    this.client.on('containerOpen', onWindow);
    const stopDialogs = this.dialogs.onOpen(onDialog);
    try {
      const deadline = Date.now() + millis;
      while (met === null && this.alive && Date.now() < deadline) {
        met = this.nearMet(conditions.near);
        if (met === null) {
          await sleep(POLL_MILLIS);
        }
      }
      return met;
    } finally {
      this.off('message', onMessage);
      this.client.off('containerOpen', onWindow);
      stopDialogs();
    }
  }

  // Dialogs.

  // The open dialog as text (azaleajs:dialogs), or null when none is open.
  dialogView() {
    return this.dialogs.view();
  }

  // Presses a button of the open dialog after setting the given inputs, then waits up to millis for the server to show
  // a dialog again (a server's dialog often redraws at once; a click that only runs a command waits the whole time, so
  // its chat arrives). Returns what the click did and how many dialogs the server showed meanwhile.
  async clickDialog(button, values, millis) {
    const before = this.dialogs.opened;
    const did = this.dialogs.click(this.client, button, values);
    const deadline = Date.now() + millis;
    while (this.alive && this.dialogs.opened === before && Date.now() < deadline) {
      await sleep(POLL_MILLIS);
    }
    return { did, shownAgain: this.dialogs.opened - before };
  }

  // Escape on the open dialog; returns what that did, or null when none was open.
  escapeDialog(busy = false) {
    return this.dialogs.escape(this.client, busy);
  }

  nearMet(near) {
    if (!near) {
      return null;
    }
    const distance = this.distanceTo(near);
    if (distance > near.distance) {
      return null;
    }
    return { near: Math.round(distance * 10) / 10 };
  }

  hudView() {
    return this.hud.view(this.client);
  }

  // Walks there with the path finder; resolves 'arrived' or the reason it gave up.
  walkToPoint(x, y, z) {
    return this.goto(new Vec3(x, y, z), WALK_RANGE_BLOCKS, WALK_TIMEOUT_MILLIS);
  }

  // The entities this player's client knows, as plain values in game degrees.
  entityList() {
    const found = [];
    for (const entity of this.entities()) {
      found.push({
        id: entity.id,
        type: entity.category,
        name: entity.username ?? entity.customName ?? entity.kind,
        kind: entity.kind,
        x: entity.position.x,
        y: entity.position.y,
        z: entity.position.z,
        yaw: wrapYaw(entity.yRot),
        height: entity.height ?? 1.8,
        width: entity.width ?? 0.6,
        ...(entity.model ? { variant: entity.variant, properties: entity.properties, model: modelSummary(entity.model) } : {}),
      });
    }
    return found;
  }

  loadedColumns() {
    return this.client.world().loadedChunks();
  }

  stateName(id) {
    if (!this.stateNames.has(id)) {
      const block = BlockState.fromId(id);
      const properties = block.properties;
      const keys = Object.keys(properties).sort();
      let name = 'minecraft:' + block.kind;
      if (keys.length > 0) {
        const pairs = [];
        for (const key of keys) {
          pairs.push(key + '=' + String(properties[key]));
        }
        name += '[' + pairs.join(',') + ']';
      }
      this.stateNames.set(id, name);
    }
    return this.stateNames.get(id);
  }

  // The block state at a position as this player knows it, or null where its world has no loaded chunk.
  blockStateAt(x, y, z) {
    const block = this.client.world().getBlockState(new Vec3(Math.floor(x), Math.floor(y), Math.floor(z)));
    if (block === null) {
      return null;
    }
    return this.client.edition === 'bedrock' ? 'minecraft:' + block.kind : this.stateName(block.id);
  }

  // A loaded column as palette sections: { x, z, sections: [{ y, palette, indices }] } with indices the
  // base64 of 4096 16-bit palette positions (y, z, x order), all-air sections left out.
  encodeColumn(chunkX, chunkZ) {
    let column;
    try {
      column = this.client.world().chunk(chunkX, chunkZ);
    } catch {
      return null;
    }
    const sections = [];
    for (const section of column.sections) {
      let solid = false;
      for (const state of section.palette) {
        if (!AIR.has(state)) {
          solid = true;
        }
      }
      if (!solid) {
        continue;
      }
      sections.push({ y: Math.floor(section.y / 16), palette: section.palette, indices: base64OfUint16(section.indices) });
    }
    return { x: chunkX, z: chunkZ, sections };
  }
}

const BASE64 = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/';

// The base64 of 16-bit numbers stored little-endian, as Buffer.from(Uint16Array.buffer).toString('base64') gives.
export function base64OfUint16(values) {
  const bytes = new Uint8Array(values.length * 2);
  for (let index = 0; index < values.length; index++) {
    bytes[index * 2] = values[index] & 0xff;
    bytes[index * 2 + 1] = (values[index] >> 8) & 0xff;
  }
  let out = '';
  for (let index = 0; index < bytes.length; index += 3) {
    const a = bytes[index];
    const b = index + 1 < bytes.length ? bytes[index + 1] : 0;
    const c = index + 2 < bytes.length ? bytes[index + 2] : 0;
    out += BASE64[a >> 2] + BASE64[((a & 3) << 4) | (b >> 4)];
    out += index + 1 < bytes.length ? BASE64[((b & 15) << 2) | (c >> 6)] : '=';
    out += index + 2 < bytes.length ? BASE64[c & 63] : '=';
  }
  return out;
}
