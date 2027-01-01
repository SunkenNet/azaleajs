// The mc_* tools: players an agent launches and drives by hand (DrivenPlayer).
// The MCP server (azaleajs mcp) and the drive control channel call `__azaleajs_mc(argument, replyId)` with
// `{ tool, input }`; each tool answers with JSON (and mc_screenshot with a PNG).
//
// Routing: a player joins `input.server` when given, else the server the process was started for (--server,
// AZALEAJS_SERVER, else localhost:25565).

import { native, reply, replyError } from 'azaleajs:runtime';
import { registry } from 'azaleajs:registry';
import { DrivenPlayer } from 'azaleajs:driven';
import { Vec3 } from 'azaleajs:vec3';

const JOIN_TIMEOUT_MILLIS = 30000;
const CHAT_KEPT = 200;
const SCREENSHOT_REACH = 48;
const DEFAULT_WIDTH = 640;
const DEFAULT_HEIGHT = 360;
const FIELD_OF_VIEW = 70;
const TAP_MILLIS = 100;
const CLICK_ANSWER_MILLIS = 1000;
// How far the wheel turns a list by itself, in pixels of the interface.
const UI_SCROLL = 20;
const MOUSE_WINDOW_MILLIS = 750;
const BUTTONS = { left: 0, right: 1 };
const CLICK_MODE = 0;
const SHIFT_CLICK_MODE = 1;
const WAIT_DEFAULT_SECONDS = 10;
const WAIT_MAX_SECONDS = 60;
const NEAR_DEFAULT_BLOCKS = 2;

function remember(chat, text, position) {
  chat.push({ time: new Date().toISOString(), position, text });
  while (chat.length > CHAT_KEPT) {
    chat.shift();
  }
}

function chatPattern(chat) {
  if (!chat) {
    return null;
  }
  try {
    return new RegExp(chat, 'i');
  } catch (failure) {
    throw new Error('chat is not a regular expression: ' + failure.message);
  }
}

function latestMatch(chat, pattern) {
  for (let index = chat.length - 1; index >= 0; index--) {
    if (pattern.test(chat[index].text)) {
      return chat[index];
    }
  }
  return null;
}

function round(value) {
  return Math.round(value * 10) / 10;
}

function splitAddress(address) {
  const colon = address.lastIndexOf(':');
  if (colon < 0) {
    return { host: address, port: 25565 };
  }
  return { host: address.slice(0, colon), port: Number(address.slice(colon + 1)) };
}

export class Players {
  constructor() {
    this.players = new Map();
  }

  async launch(name, server, handshakeHost) {
    if (!name || name.length > 16) {
      throw new Error('a player name is at most 16 characters');
    }
    const running = this.players.get(name);
    if (running && running.bot.alive) {
      return { player: name, joined: false, note: 'already on the server', state: running.bot.status() };
    }
    const route = { name, handshakeHost };
    if (server) {
      const { host, port } = splitAddress(server);
      route.host = host;
      route.port = port;
    }
    const bot = new DrivenPlayer(route);
    const entry = { bot, chat: [] };
    bot.on('message', (text, position) => remember(entry.chat, text, position));
    bot.on('ended', () => this.forget(name, bot));
    const bedrock = JSON.parse(native.connection()).edition === 'bedrock';
    await bot.join(bedrock ? 120000 : JOIN_TIMEOUT_MILLIS);
    this.players.set(name, entry);
    const joined = { player: name, joined: true, client: bedrock ? 'azaleajs (Bedrock)' : 'azaleajs (azalea, Minecraft ' + registry().version + ')', state: bot.status() };
    if (server) {
      joined.server = server;
    }
    return joined;
  }

  forget(name, bot) {
    const entry = this.players.get(name);
    if (entry && entry.bot === bot) {
      this.players.delete(name);
    }
  }

  entry(name) {
    const entry = this.players.get(name);
    if (!entry || !entry.bot.alive) {
      throw new Error(`${name} is not on the server; mc_launch it first`);
    }
    return entry;
  }

  bot(name) {
    return this.entry(name).bot;
  }

  close(name) {
    const entry = this.players.get(name);
    if (!entry) {
      return `${name} was not on the server`;
    }
    entry.bot.quit();
    this.players.delete(name);
    return `${name} left the server`;
  }

  list() {
    const found = [];
    for (const [name, entry] of this.players) {
      found.push({ player: name, pose: entry.bot.pose() });
    }
    return found;
  }

  state(name) {
    const bot = this.bot(name);
    const entities = bot.entityList().length;
    if (bot.client.edition === 'bedrock') {
      const { chunks, screens, session } = bot.client.bedrockState();
      return { ...bot.status(), loadedChunks: chunks.loaded_columns, entities, screens, session };
    }
    return { ...bot.status(), loadedChunks: bot.loadedColumns().length, entities };
  }

  chatLog(name, limit) {
    const chat = this.entry(name).chat;
    return chat.slice(Math.max(0, chat.length - limit));
  }

  key(name, key, action) {
    const bot = this.bot(name);
    if (action === 'tap') {
      if (!bot.setKey(key, true)) {
        throw new Error(`${key} is not a key the player uses (W A S D, SPACE, SHIFT, CTRL, Q, 1 to 9)`);
      }
      setTimeout(() => bot.setKey(key, false), TAP_MILLIS);
    } else if (!bot.setKey(key, action === 'press')) {
      throw new Error(`${key} is not a key the player uses (W A S D, SPACE, SHIFT, CTRL, Q, 1 to 9)`);
    }
    return bot.status();
  }

  async look(name, yaw, pitch, relative) {
    const bot = this.bot(name);
    if (relative) {
      await bot.lookBy(yaw, pitch);
    } else {
      await bot.lookTo(yaw, pitch);
    }
    return bot.status();
  }

  async mouse(name, button) {
    const bot = this.bot(name);
    const click = await bot.clickWatchingWindow(button, MOUSE_WINDOW_MILLIS);
    const answer = { result: click.result };
    if (click.window !== null) {
      answer.windowOpened = bot.windowSummary(click.window);
    }
    answer.state = this.state(name);
    return answer;
  }

  window(name, withInventory) {
    return this.bot(name).windowView(withInventory);
  }

  async clickSlot(name, slot, button, shift) {
    const bot = this.bot(name);
    const started = Date.now();
    const mode = shift ? SHIFT_CLICK_MODE : CLICK_MODE;
    const answer = await bot.clickAndWait(slot, BUTTONS[button], mode, CLICK_ANSWER_MILLIS);
    return { clicked: { slot, button, shift }, server: answer, window: bot.windowView(false), chat: bot.chatSince(started) };
  }

  closeWindow(name) {
    const title = this.bot(name).closeOpenWindow();
    if (title === null) {
      return { closed: false, note: 'no window was open' };
    }
    return { closed: true, title };
  }

  hud(name) {
    const bot = this.bot(name);
    return bot.client.edition === 'bedrock' ? bot.client.bedrockState().hud : bot.hudView();
  }

  dialog(name) {
    const view = this.bot(name).dialogView();
    if (view === null) {
      return { open: false };
    }
    return { open: true, ...view };
  }

  async clickDialog(name, button, values) {
    const bot = this.bot(name);
    if (button === undefined && bot.client.edition !== 'bedrock') {
      throw new Error('give a button: its number or its label');
    }
    const started = Date.now();
    const answer = await bot.clickDialog(button, values, CLICK_ANSWER_MILLIS);
    return { clicked: button, did: answer.did, shownAgain: answer.shownAgain, dialog: this.dialog(name), chat: bot.chatSince(started) };
  }

  closeDialog(name, busy) {
    const did = this.bot(name).escapeDialog(busy);
    if (did === null) {
      return { closed: false, note: 'no dialog was open' };
    }
    return { closed: true, did };
  }

  async waitFor(name, chat, window, near, seconds, dialog) {
    const entry = this.entry(name);
    const bot = entry.bot;
    const pattern = chatPattern(chat);
    if (pattern === null && !window && !near && !dialog) {
      throw new Error('give at least one of chat, window, dialog or near');
    }
    const answer = { met: false };
    if (dialog && bot.dialogView() !== null) {
      answer.alreadyOpenDialog = bot.dialogView();
    }
    if (pattern !== null) {
      answer.earlierChatMatch = latestMatch(entry.chat, pattern);
    }
    if (window && bot.openedContainer) {
      answer.alreadyOpenWindow = bot.windowSummary(bot.openedContainer);
    }
    const met = await bot.waitUntil({ chat: pattern, window, near, dialog }, seconds * 1000);
    if (met !== null) {
      answer.met = true;
      answer.by = met;
    }
    if (!bot.alive) {
      answer.left = bot.endReason;
      return answer;
    }
    answer.state = bot.status();
    return answer;
  }

  // The block at a position: on Bedrock with its state, light, boxes and block entity.
  block(name, x, y, z) {
    const bot = this.bot(name);
    const block = bot.blockStateAt(x, y, z) ?? 'not loaded';
    if (bot.client.edition !== 'bedrock') {
      return { block };
    }
    return { block, ...(bot.client.bedrockBlock({ x, y, z }) ?? {}) };
  }

  // A player of Bedrock, for the tools that only it has.
  bedrock(name) {
    const { client } = this.bot(name);
    if (client.edition !== 'bedrock') {
      throw new Error(`${name} is a Java player; this tool is for Bedrock`);
    }
    return client;
  }

  // The mouse on a screen of the client. A click is answered a moment later, so that new windows, dialogs and chat are
  // in the answer.
  async ui(name, { name: part, x, y, action = 'point', button, shift, text, by = UI_SCROLL }) {
    const client = this.bedrock(name);
    if (x === undefined || y === undefined) {
      return client.screenLayout({ name: part });
    }
    if (action === 'scroll') {
      return client.scrollAt(x, y, by);
    }
    if (action !== 'click') {
      return client.pointAt(x, y);
    }
    const started = Date.now();
    const clicked = client.clickAt(x, y, { button, shift: Boolean(shift), text });
    await client.waitTicks(5);
    const { dialog, screens } = client.bedrockState(['dialog', 'screens']);
    return { ...clicked, dialog, screens, chat: this.bot(name).chatSince(started) };
  }

  async moveItem(name, from, to, count) {
    const client = this.bedrock(name);
    const did = to ? client.moveItem(from, to, count) : client._op('dropItem', { from, count });
    await client.waitTicks(5);
    const { inventory } = client.bedrockState(['inventory']);
    return { ...did, server: inventory.requests.find((answer) => answer.request === did.request) ?? null, inventory };
  }

  // The held map, or one by its id, as a picture.
  async map(name, id) {
    const client = this.bedrock(name);
    const path = `.azaleajs/media/map-${name}-${Date.now()}.png`;
    let map = client.readMap({ id, path });
    for (let tick = 0; !map.known && tick < 40; tick++) {
      await client.waitTicks(1);
      map = client.readMap({ id, path });
    }
    return map;
  }

  screenshot(name, width, height, overlay) {
    const bot = this.bot(name);
    const started = Date.now();
    const pose = bot.pose();
    const drawn = bot.client.screenshot({ width, height, overlay, fov: FIELD_OF_VIEW, reach: SCREENSHOT_REACH });
    if (drawn.renderer === 'bedrock') {
      // Per actor: pixels drawn, whether the pack model (not the collision box) was used, and which landmarks show.
      const actors = (drawn.actors ?? []).map((a) => ({
        id: a.runtime_id, type: a.type, pixels: a.pixels, model: a.model, bounds: a.bounds ?? null,
        visible: Object.entries(a.landmarks ?? {}).filter(([, l]) => l.visible).map(([bone]) => bone).sort(),
      }));
      return { text: `${name} on Bedrock at ${round(pose.x)} ${round(pose.y)} ${round(pose.z)} (CPU ${drawn.width}×${drawn.height})\nactors ${JSON.stringify(actors)}`, pngs: [drawn.png] };
    }
    const status = bot.status();
    return {
      text: `${name} at ${round(pose.x)} ${round(pose.y)} ${round(pose.z)}, yaw ${round(pose.yaw)}, pitch ${round(pose.pitch)}`
        + `, looking at ${status.lookingAt ? status.lookingAt.block : 'nothing in reach'}; drawn in ${Date.now() - started} ms`
        + (drawn.textured
          ? ' (blocks from their models and textures' + (drawn.packs && drawn.packs.length > 0 ? ', with ' + drawn.packs.join(', ') + ' laid over' : '')
          : ' (' + (drawn.note ?? 'blocks as flat colours'))
        + ', entities as boxes; GUI, HUD and item models are not drawn: read them with mc_window'
        + ' and mc_hud; `azaleajs run --render --screenshot` draws the real client view)',
      pngs: [drawn.png],
    };
  }

  entities(name, limit) {
    const bot = this.bot(name);
    const pose = bot.pose();
    const entities = bot.entityList();
    const distance = (entity) => (entity.x - pose.x) ** 2 + (entity.y - pose.y) ** 2 + (entity.z - pose.z) ** 2;
    entities.sort((a, b) => distance(a) - distance(b));
    const nearest = entities.slice(0, limit);
    if (bot.client.edition === 'bedrock') {
      for (const entity of nearest) {
        Object.assign(entity, entityDetails(bot.client.bedrockEntity(entity.id)));
      }
    }
    return nearest;
  }
}

// What Bedrock knows of an entity beyond the list that both editions give, without what is empty.
const DETAILS = { unique_id: 'uniqueId', on_ground: 'onGround', flags: 'flags', name_tag: 'nameTag', scale: 'scale', invisible: 'invisible', color: 'color',
  equipment: 'equipment', item: 'item', painting: 'painting', effects: 'effects', riding: 'riding', passengers: 'passengers', played_animations: 'playedAnimations',
  actor_events: 'events', emote: 'emote' };

function entityDetails(entity) {
  const out = {};
  for (const [from, to] of Object.entries(DETAILS)) {
    const value = entity?.[from];
    if (value !== undefined && value !== null && value !== false && !(Array.isArray(value) && value.length === 0)) {
      out[to] = value;
    }
  }
  return out;
}

const players = new Players();

function number(value, fallback) {
  return value === undefined || value === null ? fallback : Number(value);
}

// Runs one mc_* tool.
export async function runTool(tool, input) {
  const name = input.player;
  switch (tool) {
    case 'mc_launch':
      return players.launch(name, input.server, input.handshake_host);
    case 'mc_close':
      return players.close(name);
    case 'mc_players':
      return players.list();
    case 'mc_state':
      return players.state(name);
    case 'mc_particles':
      return players.bot(name).client.bedrockState().particles;
    case 'mc_record_start':
      return players.bot(name).client.recordStart(input.path, input.fps ?? 30);
    case 'mc_record_stop':
      return players.bot(name).client.recordStop();
    case 'mc_screenshot':
      return players.screenshot(name, number(input.width, DEFAULT_WIDTH), number(input.height, DEFAULT_HEIGHT), input.overlay ?? true);
    case 'mc_goto': {
      const bot = players.bot(name);
      // Without y it walks to the column (wherever the ground is); with y to within a block of the point.
      const outcome = input.y === undefined || input.y === null
        ? await bot.gotoXZ(input.x, input.z, 1, 60000)
        : await bot.walkToPoint(input.x, input.y, input.z);
      return { outcome, state: bot.status() };
    }
    case 'mc_stop':
      players.bot(name).stop();
      return players.state(name);
    case 'mc_chat':
      players.bot(name).say(input.message);
      return 'sent';
    case 'mc_chat_log':
      return players.chatLog(name, number(input.limit, 30));
    case 'mc_key':
      return players.key(name, String(input.key).toUpperCase(), input.action ?? 'tap');
    case 'mc_mouse':
      return players.mouse(name, input.button);
    case 'mc_look':
      return players.look(name, input.yaw, number(input.pitch, 0), Boolean(input.relative));
    case 'mc_scroll':
      players.bot(name).client.setSelectedHotbarSlot(input.slot);
      return players.state(name);
    case 'mc_block':
      return players.block(name, input.x, input.y, input.z);
    case 'mc_use_entity':
      return players.bot(name).actOnEntity(input.id, input.action ?? 'use');
    case 'mc_use_block':
      return players.bot(name).actOnBlock(new Vec3(Math.floor(input.x), Math.floor(input.y), Math.floor(input.z)), input.action ?? 'use', input.face ?? 'up', input.seconds);
    case 'mc_move_item':
      return players.moveItem(name, input.from, input.to, input.count);
    case 'mc_map':
      return players.map(name, input.id);
    case 'mc_bedrock_state':
      return players.bedrock(name).bedrockState(input.topics);
    case 'mc_ui':
      return players.ui(name, input);
    case 'mc_bedrock_registry':
      return players.bedrock(name).bedrockRegistry(input.kind, input.name);
    case 'mc_window':
      return players.window(name, Boolean(input.inventory));
    case 'mc_click_slot':
      return players.clickSlot(name, input.slot, input.button ?? 'left', Boolean(input.shift));
    case 'mc_close_window':
      return players.closeWindow(name);
    case 'mc_hud':
      return players.hud(name);
    case 'mc_dialog':
      return players.dialog(name);
    case 'mc_dialog_click':
      return players.clickDialog(name, input.button, input.values ?? {});
    case 'mc_dialog_close':
      return players.closeDialog(name, Boolean(input.busy));
    case 'mc_wait_for': {
      const seconds = Math.min(WAIT_MAX_SECONDS, Math.max(1, number(input.seconds, WAIT_DEFAULT_SECONDS)));
      const near = input.near ? { ...input.near, distance: input.near.distance ?? NEAR_DEFAULT_BLOCKS } : undefined;
      return players.waitFor(name, input.chat, Boolean(input.window), near, seconds, Boolean(input.dialog));
    }
    case 'mc_entities':
      return players.entities(name, number(input.limit, 20));
    default:
      throw new Error('no tool ' + tool);
  }
}

globalThis.__azaleajs_mc = function (argument, replyId) {
  runTool(argument.tool, argument.input ?? {}).then((value) => reply(replyId, value === undefined ? null : value), (error) => replyError(replyId, error));
};

export { players };
