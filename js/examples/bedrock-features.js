// Joins any Bedrock server and reports what the client's state shows of each thing that a server can make a client show:
//   azaleajs run examples/bedrock-features.js --edition bedrock --server 127.0.0.1:19132 --duration 60s --report features.json
// The report's `features` section has an entry for each topic, and .azaleajs/media/features.png is the view at the end. A
// packet that the client could not decode, and one that was expected and never came, are problems of the run. What a pack
// or the server sent that could not be shown is in features.problems, with the reason.
//
// FEATURES_SECONDS   how long it watches (10)
// FEATURES_COMMANDS  commands to run first, separated by ;
// FEATURES_EXPECT    packets that have to come, separated by , (PlaySound,CameraInstruction)
// FEATURES_PLAYER    the player's name
import { Client } from 'azaleajs:client';
import { report } from 'azaleajs:report';

const env = (name, fallback) => process.env['FEATURES_' + name] || fallback;
const list = (text, separator) => text.split(separator).map((part) => part.trim()).filter((part) => part !== '');

const seconds = Number(env('SECONDS', 10));
const client = Client.join({ username: env('PLAYER', 'FeatureTest') });

// Much is shown for a moment only, so the player looks often and remembers what it saw.
const seen = { titles: new Set(), subtitles: new Set(), actionBars: new Set(), popups: new Set(), toasts: new Set(), bossBars: new Set(), dialogs: new Set(),
  effects: new Map(), shapes: new Map(), cameras: new Set(), fogs: new Set(), sidebar: null, mostFade: 0, hidden: new Set(), locks: new Set() };

function remember(into, text) {
  if (text) {
    into.add(text);
  }
}

function watch() {
  const { particles, hud } = client.bedrockState();
  for (const emitter of particles.emitters) {
    seen.effects.set(emitter.effect, Math.max(seen.effects.get(emitter.effect) ?? 0, emitter.count));
  }
  remember(seen.titles, hud.title.text);
  remember(seen.subtitles, hud.title.subtitle);
  remember(seen.actionBars, hud.action_bar.text);
  remember(seen.popups, hud.popup.text);
  remember(seen.popups, hud.tip.text);
  hud.toasts.forEach((toast) => remember(seen.toasts, toast.title + ': ' + toast.message));
  hud.boss_bars.forEach((bar) => remember(seen.bossBars, bar.title));
  hud.hidden.forEach((element) => seen.hidden.add(element));
  hud.input_locks.forEach((lock) => seen.locks.add(lock));
  seen.sidebar = hud.scoreboard.sidebar ?? seen.sidebar;
  const { camera, sky, shapes, dialog } = client.bedrockState(['camera', 'sky', 'shapes', 'dialog']);
  if (camera.detached) {
    seen.cameras.add(camera.preset || 'a spline');
  }
  seen.mostFade = Math.max(seen.mostFade, camera.fade.alpha);
  (sky.fog.stack ?? []).forEach((fog) => seen.fogs.add(fog));
  for (const shape of shapes) {
    seen.shapes.set(shape.id, shape.type + (shape.text ? ': ' + shape.text : ''));
  }
  if (dialog) {
    remember(seen.dialogs, dialog.kind + ': ' + dialog.title);
  }
}

// How many of each, the most common first.
function tally(names) {
  const counts = new Map();
  for (const name of names) {
    counts.set(name, (counts.get(name) ?? 0) + 1);
  }
  return Object.fromEntries([...counts].sort((a, b) => b[1] - a[1]));
}

function features() {
  const { packets, session, registry, actors, world, sky, sounds, players, inventory, messages, camera, particles, problems } = client.bedrockState(['packets', 'session',
    'registry', 'actors', 'world', 'sky', 'sounds', 'players', 'inventory', 'messages', 'camera', 'particles', 'problems']);
  const modelled = actors.filter((actor) => actor.model && !actor.model.fallback);
  const total = Object.values(packets.received).reduce((sum, count) => sum + count, 0);
  return {
    packets: { total, kinds: Object.keys(packets.received).length, ...packets },
    session,
    registry,
    world: { ...world, block_entities: tally(client.blockEntities({ limit: 1024 }).map((entity) => entity.id)) },
    particles: { effects: particles.effects, broken: particles.broken, seen: Object.fromEntries(seen.effects) },
    entities: {
      total: actors.length, kinds: tally(actors.map((actor) => actor.type)), with_model: modelled.length,
      without_model: [...new Set(actors.filter((actor) => actor.model?.fallback).map((actor) => actor.type + ': ' + actor.model.fallback))],
      problems: [...new Set(actors.flatMap((actor) => (actor.model?.problems ?? []).map((problem) => actor.type + ': ' + problem)))],
      name_tags: actors.filter((actor) => actor.name_tag?.visible).map((actor) => actor.name_tag.text),
      riding: actors.filter((actor) => actor.riding).length, wearing: actors.filter((actor) => actor.equipment).length,
      played_animations: [...new Set(actors.flatMap((actor) => (actor.played_animations ?? []).map((played) => played.animation + ' ' + played.state)))],
    },
    camera: { seen: [...seen.cameras], presets: camera.presets, instructions: camera.instructions, most_fade: seen.mostFade },
    sky: { ...sky, fogs_seen: [...seen.fogs] },
    shapes: [...seen.shapes.values()],
    sounds: { heard: sounds.heard, playing: sounds.active, not_played: [...new Set(sounds.recent.filter((sound) => sound.problem).map((sound) => sound.name + ': ' + sound.problem))] },
    screen: {
      titles: [...seen.titles], subtitles: [...seen.subtitles], action_bars: [...seen.actionBars], popups: [...seen.popups], toasts: [...seen.toasts], boss_bars: [...seen.bossBars],
      dialogs: [...seen.dialogs], sidebar: seen.sidebar, hidden: [...seen.hidden], input_locks: [...seen.locks], messages: (messages ?? []).map((message) => message.message),
    },
    players: players.map((player) => ({ name: player.name, skin: player.skin })),
    inventory: { items: inventory.inventory.filter((item) => item).length, window: inventory.window?.type ?? null },
    problems,
  };
}

client.once('spawn', async () => {
  const bot = client.username();
  try {
    for (const command of list(env('COMMANDS', ''), ';')) {
      client.sendCommand(command.replace(/^\//, ''));
    }
    for (let tick = 0; tick < seconds * 20 && client.isAlive(); tick += 2) {
      watch();
      await client.waitTicks(2);
    }
    const found = features();
    client.screenshot({ path: '.azaleajs/media/features.png', width: 960, height: 540 });
    report.section('features', found);
    found.packets.errors.forEach((error) => report.problem('packet-error', bot, error));
    for (const name of list(env('EXPECT', ''), ',')) {
      if (!found.packets.received[name]) {
        report.problem('packet-missing', bot, name + ' never came');
      }
    }
    console.log(`${found.packets.total} packets of ${found.packets.kinds} kinds, ${found.entities.total} entities, ${found.problems.length} problems;`
      + ` ignored: ${found.packets.ignored.join(', ') || 'none'}`);
  } catch (error) {
    report.problem('features', bot, String(error?.stack ?? error));
  } finally {
    client.disconnect();
  }
});
client.on('disconnect', ({ reason }) => report.problem('disconnected', client.username(), reason));
