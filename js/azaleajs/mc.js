// The mc_* tools: players an agent launches and drives by hand (DrivenPlayer).
// The MCP server (azaleajs mcp) and the drive control channel call `__azaleajs_mc(argument, replyId)` with
// `{ tool, input }`; each tool answers with JSON (and mc_screenshot with a PNG).
//
// Routing: a player joins `input.server` when given, else the server the process was started for (--server,
// AZALEAJS_SERVER, else localhost:25565).

import { native, reply, replyError } from 'azaleajs:runtime';
import { registry } from 'azaleajs:registry';
import { DrivenPlayer } from 'azaleajs:driven';

const JOIN_TIMEOUT_MILLIS = 30000;
const CHAT_KEPT = 200;
const DEFAULT_WIDTH = 640;
const DEFAULT_HEIGHT = 360;
const TAP_MILLIS = 100;
const CLICK_ANSWER_MILLIS = 1000;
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
    const joined = { player: name, joined: true, client: bedrock ? 'Cinnabar (Bedrock)' : 'azaleajs (azalea, Minecraft ' + registry().version + ')', state: bot.status() };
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
    return { ...bot.status(), loadedChunks: bot.client.edition === 'bedrock' ? bot.client.bedrockState().chunks.loaded_columns : bot.loadedColumns().length, entities: bot.entityList().length };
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
    const started = Date.now();
    const answer = await bot.clickDialog(button, values, CLICK_ANSWER_MILLIS);
    return { clicked: button, did: answer.did, shownAgain: answer.shownAgain, dialog: this.dialog(name), chat: bot.chatSince(started) };
  }

  closeDialog(name) {
    const did = this.bot(name).escapeDialog();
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

  screenshot(name, width, height, tab) {
    const bot = this.bot(name);
    const started = Date.now();
    const pose = bot.pose();
    const hud = bot.client.edition === 'bedrock' ? undefined : bot.hud.view(bot.client, true);
    const overlay = hud && { sidebar: hud.sidebar, bossBars: hud.bossBars };
    if (overlay && tab) {
      const profiles = bot.client.tabList();
      const players = hud.tabList.players.slice(0, 80).map((row) => ({ ...row, ping: profiles.get(row.name)?.latency }));
      overlay.tab = { ...hud.tabList, ...bot.hud.tabComponents, players };
    }
    const drawn = bot.client.screenshot({ width, height, hud: overlay });
    if (drawn.renderer === 'cinnabar') {
      return { text: `${name} on Bedrock at ${round(pose.x)} ${round(pose.y)} ${round(pose.z)} (Cinnabar ${drawn.width}×${drawn.height})`, pngs: [drawn.png] };
    }
    const status = bot.status();
    return {
      text: `${name} at ${round(pose.x)} ${round(pose.y)} ${round(pose.z)}, yaw ${round(pose.yaw)}, pitch ${round(pose.pitch)}`
        + `, looking at ${status.lookingAt ? status.lookingAt.block : 'nothing in reach'}; drawn in ${Date.now() - started} ms`
        + (drawn.textured
          ? ' (blocks from their models and textures' + (drawn.packs && drawn.packs.length > 0 ? ', with ' + drawn.packs.join(', ') + ' laid over' : '')
          : ' (' + (drawn.note ?? 'blocks as flat colours'))
        + ', approximate entities, sidebar and boss bars, no menus or item models)'
        + (drawn.review.solidLeafPlanes ? ' Inspect ' + drawn.review.solidLeafPlanes + ' solid 16×16 leaf planes.' : '')
        + (drawn.review.tabBossGapPixels < 0 ? ' Tab overlaps the boss bar area.' : '')
        + (drawn.review.potentialOverlaps.length ? ' Check overlapping display bounds.' : '')
        + (drawn.review.bitmapFont ? '' : ' Missing bitmap font. Text visibility unverified.')
        + '\n' + JSON.stringify(drawn.review),
      pngs: [drawn.png],
    };
  }

  entities(name, limit) {
    const bot = this.bot(name);
    const pose = bot.pose();
    const entities = bot.entityList();
    const distance = (entity) => (entity.x - pose.x) ** 2 + (entity.y - pose.y) ** 2 + (entity.z - pose.z) ** 2;
    entities.sort((a, b) => distance(a) - distance(b));
    return entities.slice(0, limit);
  }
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
      return players.screenshot(name, number(input.width, DEFAULT_WIDTH), number(input.height, DEFAULT_HEIGHT), input.tab === true);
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
      return { block: players.bot(name).blockStateAt(input.x, input.y, input.z) ?? 'not loaded' };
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
      return players.closeDialog(name);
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
