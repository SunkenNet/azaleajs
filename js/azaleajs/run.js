// A run of bots, spread over the process's runtime threads.
//
// The Rust side plans once (on runtime 0, `__azaleajs_plan`), then paces the joins over every runtime
// (`__azaleajs_startBot`), watches the clock, stops every runtime (`__azaleajs_stopBots`), collects the bots' summaries
// (`__azaleajs_botSummaries`) and lets the scenario check what happened (`__azaleajs_after`). The report, the stop
// flag, the bot names and what the bots typed are shared by all runtimes through `__azaleajs`.
//
// A scenario is a plain object (default export of a module):
//
//   export default {
//     description: 'what it tests',
//     duration: '2m',                          how long the bots play once the last one joined (with a ramp: the
//                                              longest the whole run may take)
//     joinEveryMillis: 1000,                   the gap between two joins
//     ramp: '25:2m',                           join in steps: 25 more bots every 2 minutes (or
//                                              { bots: 25, every: '2m', hold: '10m' }: hold is how long the full
//                                              crowd plays once the last bot started joining, one step if left out)
//     server: 'host:port',                     where they go (the command line wins)
//     namePrefix: 'bot_',                      bots are <prefix><index>
//     load: true,                              run the archetypes' load flavour (see Archetype.loadDefaults)
//     sprint: true,                            tick as fast as a lockstep server lets the bots, every time in the
//                                              run virtual (--sprint; the command line or the MCP's sprint wins)
//     bots: [
//       { archetype: 'wanderer', count: 5 },   an id, or a class
//       { archetype: Commander, count: 1, options: { skip: ['spawn'] } },
//     ],
//     allow: ['silent-command'],               problem kinds that do not fail the run
//     checks: [{ id, description, pattern }],  more text checks besides checks.js
//     async after(report, bots) {},            checks once the bots stopped (bots: their records)
//   };

import { native, reply, replyError, sleep, wallSleep, machineNow, reportError } from 'azaleajs:runtime';
import { CHAT_CHECKS, failedChecks } from 'azaleajs:checks';
import { runArchetype } from 'azaleajs:archetype';
import { Player } from 'azaleajs:player';
import { forwardingReport, report as processReport, runReport } from 'azaleajs:report';
import { loadBots, isArchetype, isScenario, forget } from 'azaleajs:load';
import { botRandom } from 'azaleajs:random';
import { CHAT_LINES } from 'azaleajs:archetypes/chatter';
import { RALLY_KEY } from 'azaleajs:archetypes/crowd';

const JOIN_TIMEOUT_MILLIS = 30000;
// On the wall clock in a sprinted run too (wallSleep): a real shutdown's grace, not game time.
const STOP_GRACE_MILLIS = 20000;
const NAME_LIMIT = 16;
const HUD_EVERY_MILLIS = 500;
// The default name prefix: bots are bot_0, bot_1, ...
export const NAME_PREFIX = 'bot_';
// The default gap between two joins (10 a second).
export const JOIN_EVERY_MILLIS = 100;
// Shared (every runtime): each bot's archetype and join order, for followers choosing a leader.
const BOT_INFO_KEY = 'azaleajs.bot.';
// The archetypes a follower never takes for a leader.
const NOT_LEADING = new Set(['follower', 'idle', 'afk']);

export function parseDuration(value) {
  if (typeof value === 'number') {
    return value;
  }
  const match = /^(\d+(?:\.\d+)?)\s*(ms|s|m|h)?$/.exec(String(value).trim());
  if (match === null) {
    throw new Error('not a duration: ' + value + " (use '90s', '2m', '1h' or milliseconds)");
  }
  const amount = Number(match[1]);
  const unit = match[2] ?? 'ms';
  if (unit === 'h') {
    return amount * 3600000;
  }
  if (unit === 'm') {
    return amount * 60000;
  }
  if (unit === 's') {
    return amount * 1000;
  }
  return amount;
}

// A class (used as is) or an id looked up among the known archetypes.
export function resolveArchetype(value, archetypes) {
  if (typeof value === 'function') {
    return value;
  }
  const found = archetypes.get(value);
  if (!found) {
    const known = [...archetypes.keys()].sort().join(', ');
    throw new Error('no archetype "' + value + '"; known: ' + known);
  }
  return found;
}

function settings() {
  return JSON.parse(native.settings());
}

// A bot's name: the prefix and its index in the run, at most 16 characters (the prefix is cut, never the index, so
// names stay unique).
export function botName(prefix, index) {
  const digits = String(index);
  return prefix.slice(0, Math.max(0, NAME_LIMIT - digits.length)) + digits;
}

// The mix's archetype for the bot at `index`: a golden-ratio sequence over the weights (in the order written), so any
// number of bots is very close to the mix's proportions.
export function pickFromMix(weights, index) {
  let total = 0;
  for (const entry of weights) {
    total += entry.weight;
  }
  const golden = 0.6180339887498949;
  const fraction = ((index * golden + 0.5) % 1 + 1) % 1;
  let remaining = Math.floor(fraction * total);
  let last = null;
  for (const entry of weights) {
    if (entry.weight <= 0) {
      continue;
    }
    if (remaining < entry.weight) {
      return entry.id;
    }
    remaining -= entry.weight;
    last = entry.id;
  }
  return last;
}

// `archetype[:weight],...` (a weight of 1 when left out; the same archetype twice adds up).
export function parseMix(text) {
  const weights = [];
  for (const part of String(text).split(',')) {
    const trimmed = part.trim();
    if (trimmed === '') {
      continue;
    }
    const [id, weightText] = trimmed.split(':');
    const weight = weightText === undefined ? 1 : Number(weightText);
    if (!Number.isFinite(weight) || weight < 0) {
      throw new Error('bad weight in mix: ' + trimmed);
    }
    const existing = weights.find((entry) => entry.id === id);
    if (existing) {
      existing.weight += weight;
    } else {
      weights.push({ id, weight });
    }
  }
  if (!weights.some((entry) => entry.weight > 0)) {
    throw new Error('a mix needs at least one weight above 0');
  }
  return weights;
}

function looksLikeFile(spec) {
  return /\.(mjs|js|ts|mts)$/.test(spec) || spec.startsWith('./') || spec.startsWith('../') || spec.startsWith('/');
}

function absolute(path) {
  if (path.startsWith('/')) {
    return path;
  }
  return native.cwd() + '/' + path.replace(/^\.\//, '');
}

// ---------------------------------------------------------------------------------------------------------------
// Planning (runtime 0)

async function plan(argument) {
  const config = settings();
  forget();
  const { archetypes, scenarios } = await loadBots();
  let scenario = null;
  let kind = 'scenario';
  let scriptSpecifier = null;
  const spec = argument.spec ?? null;

  if (argument.mix) {
    const weights = parseMix(argument.mix);
    for (const entry of weights) {
      resolveArchetype(entry.id, archetypes);
    }
    scenario = { name: argument.name ?? 'mix', bots: [], description: 'mix ' + argument.mix };
    kind = 'mix';
    const count = argument.count ?? 1;
    const entries = [];
    for (let index = 0; index < count; index++) {
      entries.push({ archetype: pickFromMix(weights, index), group: null });
    }
    return checked(finishPlan(scenario, kind, entries, config, argument, null), archetypes, scenario, config);
  }
  if (spec && looksLikeFile(spec)) {
    const file = absolute(spec);
    const exports = await import(file);
    if (isScenario(exports.default)) {
      scenario = { ...exports.default, name: exports.default.name ?? file.slice(file.lastIndexOf('/') + 1).replace(/\.(mjs|js|ts|mts)$/, '').replace(/\.scenario$/, ''), file };
    } else {
      let archetype = null;
      for (const value of Object.values(exports)) {
        if (isArchetype(value)) {
          archetype = value;
          break;
        }
      }
      if (archetype !== null) {
        kind = 'archetype';
        scenario = { name: archetype.id, file, bots: [{ archetype: archetype.id, count: argument.count ?? 1 }] };
      } else {
        kind = 'script';
        scriptSpecifier = file;
        scenario = { name: file.slice(file.lastIndexOf('/') + 1).replace(/\.(mjs|js|ts|mts)$/, ''), bots: [] };
      }
    }
  } else if (spec && scenarios.has(spec)) {
    scenario = scenarios.get(spec);
  } else if (spec) {
    // An ad hoc crowd: archetype[:count],archetype[:count]...
    const bots = [];
    for (const part of spec.split(',')) {
      const trimmed = part.trim();
      if (trimmed === '') {
        continue;
      }
      const [id, countText] = trimmed.split(':');
      resolveArchetype(id, archetypes);
      bots.push({ archetype: id, count: countText === undefined ? (argument.count ?? 1) : Number(countText) });
    }
    scenario = { name: spec.replace(/[^A-Za-z0-9_-]+/g, '-'), bots, description: 'ad hoc ' + spec };
  } else {
    throw new Error('nothing to run: give a scenario, an archetype crowd, --mix or a script');
  }
  const entries = [];
  (scenario.bots ?? []).forEach((group, groupIndex) => {
    const archetype = resolveArchetype(group.archetype, archetypes);
    const count = group.count ?? 1;
    for (let index = 0; index < count; index++) {
      entries.push({ archetype: archetype.id, group: groupIndex });
    }
  });
  return checked(finishPlan(scenario, kind, entries, config, argument, scriptSpecifier), archetypes, scenario, config);
}

// Each bot's options as startBot gives them: the run's, its scenario group's, and its brain profile round-robin.
function entryOptions(config, scenario, entry) {
  let options = { ...(config.options ?? {}) };
  if (scenario && entry.group !== null && entry.group !== undefined && scenario.bots && scenario.bots[entry.group]) {
    options = { ...options, ...(scenario.bots[entry.group].options ?? {}) };
  }
  if (Array.isArray(options.profiles) && options.profiles.length > 0) {
    options.profile = options.profiles[(entry.index ?? 0) % options.profiles.length];
  }
  return options;
}

// An archetype with a static checkOptions(options) refuses options it cannot run with before any bot joins (the GOAP
// brains: an unknown brain profile).
function checked(planned, archetypes, scenario, config) {
  const seen = new Set();
  for (const entry of planned.entries) {
    const given = entry.group !== null && entry.group !== undefined ? scenario.bots?.[entry.group]?.archetype : null;
    const ArchetypeClass = typeof given === 'function' ? given : archetypes.get(entry.archetype);
    if (!ArchetypeClass || typeof ArchetypeClass.checkOptions !== 'function') {
      continue;
    }
    const options = entryOptions(config, scenario, entry);
    const key = ArchetypeClass.id + '|' + JSON.stringify(options);
    if (!seen.has(key)) {
      seen.add(key);
      ArchetypeClass.checkOptions(options);
    }
  }
  return planned;
}

// A scenario's `ramp`: 'BOTS:EVERY' ('25:2m'), or { bots, every, hold }. Null when it has none.
export function parseRamp(value) {
  if (value === undefined || value === null) {
    return null;
  }
  let bots;
  let every;
  let hold = null;
  if (typeof value === 'string') {
    const parts = value.split(':');
    if (parts.length !== 2) {
      throw new Error('not a ramp: ' + value + " (use 'BOTS:EVERY', e.g. '25:2m')");
    }
    bots = Number(parts[0].trim());
    every = parseDuration(parts[1].trim());
  } else {
    bots = Number(value.bots);
    every = parseDuration(value.every);
    hold = value.hold === undefined || value.hold === null ? null : parseDuration(value.hold);
  }
  if (!Number.isInteger(bots) || bots < 1 || !(every > 0) || (hold !== null && !(hold >= 0))) {
    throw new Error('not a ramp: ' + JSON.stringify(value) + ' (at least 1 bot, every more than 0)');
  }
  return { bots, everyMillis: every, holdMillis: hold };
}

// The run's ramp: the command line's (`argument.ramp`: { bots, every } in milliseconds, `argument.hold`) over the
// scenario's; the hold is one step when nothing says. Null for no ramp.
function planRamp(argument, scenario) {
  const given = argument.ramp ? parseRamp({ bots: argument.ramp.bots, every: argument.ramp.every }) : null;
  const fromScenario = parseRamp(scenario.ramp);
  const ramp = given ?? fromScenario;
  if (ramp === null) {
    if (argument.hold !== undefined && argument.hold !== null) {
      throw new Error('a hold needs a ramp (--ramp BOTS:EVERY, or the scenario\'s ramp)');
    }
    return null;
  }
  const hold = argument.hold ?? fromScenario?.holdMillis ?? null;
  return { ...ramp, holdMillis: hold === null ? ramp.everyMillis : parseDuration(hold) };
}

// The plan: the bots' names (<prefix><index>), how long they play, how fast they join, and where they go.
function finishPlan(scenario, kind, entries, config, argument, scriptSpecifier) {
  const prefix = argument.namePrefix ?? scenario.namePrefix ?? NAME_PREFIX;
  let index = 0;
  for (const entry of entries) {
    entry.name = botName(prefix, index);
    entry.index = index;
    index++;
  }
  const ramp = planRamp(argument, scenario);
  const duration = argument.duration ?? scenario.duration ?? (ramp === null ? '60s' : null);
  return {
    name: scenario.name ?? 'scenario',
    description: scenario.description ?? '',
    kind,
    file: scenario.file ?? null,
    scriptSpecifier,
    // With a ramp: the longest the whole run may take (null: no limit); else how long the bots play after the last
    // join started.
    durationMillis: duration === null ? null : parseDuration(duration),
    ramp,
    joinEveryMillis: parseDuration(argument.joinEvery ?? scenario.joinEveryMillis ?? JOIN_EVERY_MILLIS),
    allow: scenario.allow ?? [],
    load: scenario.load === true,
    // Sprint (azaleajs_engine::sprint): the command line's or the MCP's when it says, else the scenario's.
    sprint: typeof argument.sprint === 'boolean' ? argument.sprint : scenario.sprint === true,
    server: scenario.server ?? null,
    entries,
  };
}

globalThis.__azaleajs_plan = function (argument, replyId) {
  plan(argument).then((value) => reply(replyId, value), (error) => replyError(replyId, error));
};

// ---------------------------------------------------------------------------------------------------------------
// Bots (every runtime)

const bots = [];
let scenarioCache = null;
let checks = [...CHAT_CHECKS];
let allow = [];
let hudTimer = null;

async function scenarioFor(planned) {
  if (scenarioCache && scenarioCache.key === planned.name + '|' + planned.file) {
    return scenarioCache.value;
  }
  const { archetypes, scenarios } = await loadBots();
  let scenario = null;
  if (planned.file && planned.kind === 'scenario') {
    const exports = await import(planned.file);
    scenario = exports.default;
  } else if (scenarios.has(planned.name) && planned.kind === 'scenario') {
    scenario = scenarios.get(planned.name);
  }
  if (planned.file && planned.kind === 'archetype') {
    const exports = await import(planned.file);
    for (const value of Object.values(exports)) {
      if (isArchetype(value)) {
        archetypes.set(value.id, value);
      }
    }
  }
  scenarioCache = { key: planned.name + '|' + planned.file, value: { scenario, archetypes } };
  checks = [...CHAT_CHECKS, ...((scenario && scenario.checks) ?? [])];
  allow = planned.allow ?? [];
  return scenarioCache.value;
}

// What an archetype sees of the run: its own options, the shared report, bot names, checks and stop flag, and the run
// itself (`shared`).
class BotContext {
  constructor(bot, options, load, shared = null) {
    this.bot = bot;
    this.options = options;
    // Whether the archetypes run their load flavour (a scenario's `load: true`, or the `load` option).
    this.load = load;
    this.shared = shared ?? processRun(bot.plan ?? { name: bot.planName });
    this.report = this.shared.report;
    // The bot's random source: its own seeded stream under --seed, else Math.random.
    this.random = bot.random;
  }

  get stopping() {
    return native.stopping();
  }

  // True between the player leaving and joining again (a session's rejoin): the archetype waits for the new player.
  get rejoining() {
    return Boolean(this.bot.rejoining);
  }

  get botNames() {
    return JSON.parse(native.botNames());
  }

  // Another number each time botNames may have changed.
  get _namesVersion() {
    return native.botNamesVersion();
  }

  // A bot of the run's archetype id and join order ({ archetype, index }), or null.
  botInfo(name) {
    return JSON.parse(native.kvGet(BOT_INFO_KEY + name));
  }

  checkText(botName, source, text) {
    checkText(botName, source, text);
  }

  async rejoin() {
    await rejoin(this.bot);
  }

  // A leader for a follower: of the 32 bots started before this one on this runtime, the nearest that is in play and
  // leads (not a follower, idle or afk); { name, player } or null.
  threadLeader() {
    return threadLeader(this.bot);
  }

  // The bot did what it was run for: it leaves, and its summary says so.
  finish(reason = 'finished') {
    finishBot(this.bot, reason);
  }
}

// The run as one runtime sees it (its bots are this runtime's): its name, report, allow list and checks, where it
// goes (host, port), how long it runs and how fast it joins, its stop flag, bot names and bot records, and
// checkText / rejoin / anyoneOnline / echoesBots. One per plan.
class ProcessRun {
  constructor(planned) {
    const connection = JSON.parse(native.connection());
    this.name = planned.name ?? 'scenario';
    this.report = runReport(this.name);
    const colon = connection.address.lastIndexOf(':');
    this.host = colon < 0 ? connection.address : connection.address.slice(0, colon);
    this.port = colon < 0 ? 25565 : Number(connection.address.slice(colon + 1));
    this.durationMillis = planned.durationMillis ?? null;
    this.joinEveryMillis = planned.joinEveryMillis ?? null;
    this.bots = bots;
  }

  get allow() {
    return allow;
  }

  get checks() {
    return checks;
  }

  get stopping() {
    return native.stopping();
  }

  get botNames() {
    return JSON.parse(native.botNames());
  }

  checkText(botName, source, text) {
    checkText(botName, source, text);
  }

  echoesBots(text) {
    return native.echoesBots(text);
  }

  async rejoin(bot) {
    await rejoin(bot);
  }

  anyoneOnline() {
    return bots.some((bot) => bot.player && (bot.player.alive || bot.rejoining));
  }

  // The run ends for every runtime (run.rs stops the bots and reports).
  async stop() {
    native.setStopping(true);
  }
}

let processRunCache = null;

// The run as this runtime sees it: the same object for every bot of the run (what one bot keeps on it the others
// see), a new one for the process's next run (stopBots forgets it).
function processRun(planned) {
  const key = (planned.name ?? 'scenario') + '|' + (planned.file ?? '');
  if (processRunCache === null || processRunCache.key !== key) {
    processRunCache = new ProcessRun(planned);
    processRunCache.key = key;
  }
  return processRunCache;
}

// A follower's leader for `bot` (see BotContext.threadLeader).
export function threadLeader(bot) {
  const mine = bots.indexOf(bot);
  for (let back = 1; back <= 32 && back <= mine; back++) {
    const other = bots[mine - back];
    if (!other.player || !other.player.alive || other.rejoining || NOT_LEADING.has(other.archetypeId)) {
      continue;
    }
    return { name: other.name, player: other.player };
  }
  return null;
}

function finishBot(bot, reason) {
  if (bot.finished) {
    return;
  }
  bot.finished = String(reason);
  native.count('bots-finished', 1);
  if (bot.player && bot.player.alive) {
    bot.player.quit();
  }
}

function checkText(botName, source, text) {
  if (!text || native.echoesBots(text)) {
    return;
  }
  for (const check of failedChecks(text, checks, allow)) {
    native.problem(check.id, botName, source + ': ' + text.slice(0, 200));
  }
}

function watchSentText(player) {
  const say = player.say.bind(player);
  player.say = (text) => {
    native.rememberSent(String(text), player.name);
    say(text);
  };
  const command = player.command.bind(player);
  player.command = (text) => {
    const space = text.indexOf(' ');
    if (space > 0) {
      native.rememberSent(text.slice(space + 1), null);
    }
    // A whisper comes back as "You whisper to <target>: <message>" and "<sender> whispers to you: <message>".
    const whisper = /^\/?(?:msg|tell|w|whisper)\s+(\S+)\s+(.+)$/.exec(text);
    if (whisper) {
      native.rememberSent(whisper[2], whisper[1]);
      native.rememberSent(whisper[2], player.name);
    }
    command(text);
  };
}

// Joins a player for the bot and wires the run's checks to it; null when it could not join. A failed join is a
// 'join-failed' problem, except a retried one (`retried`), which tries again later. What it sees goes to `report`
// (the run's; a Run's own) and an end the run did not ask for to `ended`.
async function connect(bot, { retried = false, check = checkText, playerOptions = {}, report = processReport, ended = onEnded } = {}) {
  const config = settings();
  const player = new Player({ ...playerOptions, name: bot.name, random: bot.random });
  // How long a join takes is the machine's and the server's: on the wall clock in a sprinted run too.
  const started = machineNow();
  try {
    const bedrock = JSON.parse(native.connection()).edition === 'bedrock';
    await player.join(config.joinTimeoutMillis ?? (bedrock ? 120000 : JOIN_TIMEOUT_MILLIS));
  } catch (failure) {
    bot.joinFailure = failure.message ?? String(failure);
    if (!retried) {
      report.problem('join-failed', bot.name, bot.joinFailure);
    }
    return null;
  }
  report.time('join', machineNow() - started);
  report.count('joins', 1);
  bot.player = player;
  bot.joined = true;
  player.on('message', (text) => {
    report.count('chat-lines', 1);
    check(bot.name, 'chat', text);
    if (bot.archetype) {
      bot.archetype.onMessage(text);
    }
  });
  player.on('death', () => {
    report.count('deaths', 1);
    if (bot.archetype) {
      bot.archetype.onDeath();
    }
  });
  player.on('ended', (reason) => ended(bot, player, reason));
  player.on('problem', (detail) => report.problem('connection', bot.name, detail));
  watchSentText(player);
  return player;
}

// The rejoin delay after a drop: --rejoin, give or take half.
function rejoinDelay(bot, seconds) {
  return seconds * 1000 * (0.5 + bot.random());
}

export function onEnded(bot, player, reason) {
  if (native.stopping() || bot.rejoining || bot.player !== player || reason === 'quit' || bot.sessionEnding) {
    return;
  }
  const config = settings();
  if (config.session && config.session.rejoinSeconds > 0) {
    // With --rejoin a dropped bot comes back; the drop is counted, not a problem.
    native.count(reason.startsWith('kicked') ? 'kicks' : 'drops', 1);
    scheduleRejoin(bot, rejoinDelay(bot, config.session.rejoinSeconds));
    return;
  }
  if (reason.startsWith('kicked')) {
    native.problem('kick', bot.name, reason);
  } else {
    native.problem('disconnected', bot.name, reason);
  }
}

// Quits the bot's player and joins it again under the same name (Hopper, sessions); the archetype carries on. A
// session's rejoin (`session`) that fails leaves the bot rejoining, for scheduleRejoin to try again.
async function rejoin(bot, { session = false } = {}) {
  bot.rejoining = true;
  const old = bot.player;
  if (old) {
    old.quit();
  }
  native.rejoining(1);
  let player;
  try {
    // An archetype's own rejoin (`context.rejoin()`) waits a second after the quit; a session's rejoin was already
    // delayed by scheduleRejoin.
    if (!session) {
      await sleep(1000);
    }
    player = await connect(bot, { retried: session });
  } finally {
    native.rejoining(-1);
  }
  if (player === null) {
    if (!session) {
      bot.rejoining = false;
    }
    throw new Error('could not rejoin: ' + bot.joinFailure);
  }
  bot.rejoining = false;
  bot.rejoinFailure = null;
  native.count('rejoins', 1);
  native.addStat('rejoins', 1);
  bot.archetype.usePlayer(player);
  startSession(bot);
}

// A session's rejoin after `delayMillis`; one that fails is tried again after --rejoin until the run stops. Each
// failure counts as 'rejoin-failures'; a bot still out when the run ends counts as 'rejoins-unfinished' and its summary
// says why ('rejoin failed: ...').
export function scheduleRejoin(bot, delayMillis) {
  bot.rejoining = true;
  setTimeout(() => {
    if (native.stopping()) {
      bot.rejoining = false;
      return;
    }
    rejoin(bot, { session: true }).catch((error) => {
      bot.rejoinFailure = error.message;
      native.count('rejoin-failures', 1);
      if (native.stopping()) {
        bot.rejoining = false;
        return;
      }
      const config = settings();
      const seconds = config.session && config.session.rejoinSeconds > 0 ? config.session.rejoinSeconds : 5;
      scheduleRejoin(bot, seconds * 1000);
    });
  }, delayMillis);
}

// Sessions (--session): a bot plays about `seconds` (log-normal, sigma 0.5, at least 5 s), leaves, and comes back
// after about `rejoinSeconds`.
function startSession(bot) {
  const config = settings();
  if (!config.session || !(config.session.seconds > 0)) {
    return;
  }
  const u1 = bot.random();
  const u2 = bot.random();
  const z = Math.sqrt(-2 * Math.log(1 - u1)) * Math.cos(2 * Math.PI * u2);
  const seconds = Math.max(5, config.session.seconds * Math.exp(z * 0.5));
  const player = bot.player;
  setTimeout(() => {
    if (native.stopping() || bot.player !== player || !player.alive) {
      return;
    }
    bot.sessionEnding = true;
    player.quit();
    bot.sessionEnding = false;
    native.count('sessions-ended', 1);
    if (config.session.rejoinSeconds > 0) {
      scheduleRejoin(bot, rejoinDelay(bot, config.session.rejoinSeconds));
    }
  }, seconds * 1000);
}

// The `chatEvery` option: every bot but chatters says one of the chat lines at this pace in seconds, give or take
// half. Chatters talk at their own pace.
export function startChatting(bot, options) {
  const random = bot.random ?? Math.random;
  const every = Number(options.chatEvery ?? 0);
  if (!(every > 0) || bot.archetypeId === 'chatter') {
    return;
  }
  const next = () => {
    setTimeout(() => {
      if (native.stopping() || !bot.player || !bot.player.alive) {
        if (!native.stopping()) {
          next();
        }
        return;
      }
      bot.player.say(CHAT_LINES[Math.floor(random() * CHAT_LINES.length)]);
      native.count('chat-every', 1);
      next();
    }, every * 1000 * (0.5 + random()));
  };
  next();
}

function wrapForHud(archetype) {
  const act = archetype.act.bind(archetype);
  archetype.currentStep = 'setup';
  archetype.act = async (name, fn) => {
    archetype.currentStep = name;
    return act(name, fn);
  };
}

function publishHud() {
  for (const bot of bots) {
    if (!bot.player || !bot.player.alive) {
      continue;
    }
    const archetype = bot.archetype;
    let path = [];
    try {
      path = bot.player.client.pathfinderState().path;
    } catch {
      path = [];
    }
    const perception = [];
    const seen = archetype ? archetype.perception : null;
    if (seen) {
      perception.push('threat: ' + (seen.threat ? (seen.threat.name ?? seen.threat.kind) + ' ' + seen.threatDistance.toFixed(1) : 'none'));
      perception.push('friends ' + seen.friends.length + ', strangers ' + seen.strangers.length + ', hostiles ' + seen.hostiles.length);
      if (seen.disturbance) {
        perception.push('heard: ' + seen.disturbance.kind);
      }
      if (seen.mention) {
        perception.push('mentioned by ' + seen.mention.speaker);
      }
    }
    const current = archetype && archetype.current ? archetype.current.constructor.id : null;
    native.hud(bot.name, JSON.stringify({
      name: bot.name,
      archetype: bot.archetypeId + (current ? ' > ' + current : ''),
      step: archetype ? (archetype.current?.currentStep ?? archetype.currentStep ?? '') : '',
      health: bot.player.health(),
      food: bot.player.food(),
      perception,
      path,
    }));
  }
}

async function startBot(argument) {
  const entry = argument.entry;
  const planned = argument.plan;
  const { scenario, archetypes } = await scenarioFor(planned);
  const ArchetypeClass = resolveArchetype(entry.archetype, archetypes);
  const config = settings();
  const options = entryOptions(config, scenario, entry);
  const bot = {
    name: entry.name,
    planName: planned.name,
    plan: planned,
    archetypeId: ArchetypeClass.id,
    archetype: null,
    player: null,
    joined: false,
    loop: null,
    rejoining: false,
    sessionEnding: false,
    finished: null,
    random: botRandom(config.options?.seed, entry.index),
  };
  bots.push(bot);
  native.kvSet(BOT_INFO_KEY + entry.name, JSON.stringify({ archetype: ArchetypeClass.id, index: entry.index ?? null }));
  const play = (player) => {
    // The first bot of the process placed in the world offers where it stands as the crowd's rally point; the first
    // offer stays.
    const here = player.position();
    native.kvSetIfAbsent(RALLY_KEY, JSON.stringify({ x: Math.floor(here.x), y: Math.floor(here.y + 0.2), z: Math.floor(here.z) }));
    const context = new BotContext(bot, options, Boolean(planned.load));
    bot.archetype = new ArchetypeClass(player, context);
    wrapForHud(bot.archetype);
    bot.loop = runArchetype(bot.archetype).catch((error) => reportError('archetype ' + bot.name, error));
    startSession(bot);
    startChatting(bot, options);
    if (config.hud && hudTimer === null) {
      hudTimer = setInterval(publishHud, HUD_EVERY_MILLIS);
    }
  };
  // With --rejoin a first join that fails is tried again after the rejoin delay until the run ends; without it a
  // failed join is a 'join-failed'.
  const retrying = Boolean(config.session && config.session.rejoinSeconds > 0);
  const player = await connect(bot, { retried: retrying });
  if (player !== null) {
    play(player);
    return { joined: true };
  }
  if (!retrying) {
    return { joined: false };
  }
  retryFirstJoin(bot, config.session.rejoinSeconds, play);
  return { joined: false, retrying: true };
}

// One more try at a bot's first join, and the next after it while it keeps failing (see startBot).
export function retryFirstJoin(bot, rejoinSeconds, play) {
  native.count('join-retries', 1);
  setTimeout(async () => {
    if (native.stopping()) {
      return;
    }
    const player = await connect(bot, { retried: true });
    if (native.stopping()) {
      if (player !== null) {
        player.quit();
      }
      return;
    }
    if (player === null) {
      retryFirstJoin(bot, rejoinSeconds, play);
      return;
    }
    play(player);
  }, rejoinDelay(bot, rejoinSeconds));
}

globalThis.__azaleajs_startBot = function (argument, replyId) {
  startBot(argument).then((value) => reply(replyId, value), (error) => replyError(replyId, error));
};

export async function stopBots() {
  const loops = [];
  for (const bot of bots) {
    if (bot.player && bot.player.alive) {
      try {
        bot.player.stop();
      } catch {
        // gone
      }
    }
    if (bot.loop) {
      loops.push(bot.loop);
    }
  }
  await Promise.race([Promise.all(loops), wallSleep(STOP_GRACE_MILLIS)]);
  for (const bot of bots) {
    if (bot.rejoinFailure && !(bot.player && bot.player.alive)) {
      native.count('rejoins-unfinished', 1);
    }
    if (bot.player) {
      bot.player.quit();
    }
  }
  if (hudTimer !== null) {
    clearInterval(hudTimer);
    hudTimer = null;
  }
  processRunCache = null;
  return bots.length;
}

globalThis.__azaleajs_stopBots = function (argument, replyId) {
  stopBots().then((value) => reply(replyId, value), (error) => replyError(replyId, error));
};

// How the bot's play ended, as the report's bot summary says it.
function endedText(bot) {
  if (bot.finished) {
    return bot.finished;
  }
  if (bot.rejoinFailure && !(bot.player && bot.player.alive)) {
    return 'rejoin failed: ' + bot.rejoinFailure;
  }
  return bot.player ? (bot.player.endReason ?? 'online') : 'never joined';
}

function summaries() {
  const out = [];
  for (const bot of bots) {
    out.push({
      name: bot.name,
      archetype: bot.archetype ? bot.archetype.id : bot.archetypeId,
      joined: bot.joined,
      actions: bot.archetype ? bot.archetype.actions : 0,
      errors: bot.archetype ? bot.archetype.errors : 0,
      ended: endedText(bot),
    });
  }
  return out;
}

globalThis.__azaleajs_botSummaries = function (argument, replyId) {
  reply(replyId, summaries());
};

// Live status of this runtime's bots, for `status` and the MCP.
globalThis.__azaleajs_botStatus = function (argument, replyId) {
  const out = [];
  for (const bot of bots) {
    const player = bot.player;
    let position = null;
    if (player && player.alive) {
      try {
        const p = player.position();
        position = { x: Math.round(p.x * 10) / 10, y: Math.round(p.y * 10) / 10, z: Math.round(p.z * 10) / 10 };
      } catch {
        position = null;
      }
    }
    out.push({
      name: bot.name,
      archetype: bot.archetypeId,
      online: Boolean(player && player.alive),
      step: bot.archetype ? (bot.archetype.currentStep ?? '') : '',
      actions: bot.archetype ? bot.archetype.actions : 0,
      errors: bot.archetype ? bot.archetype.errors : 0,
      health: player && player.alive ? player.health() : null,
      food: player && player.alive ? player.food() : null,
      position,
      ended: player && player.alive ? null : endedText(bot),
    });
  }
  reply(replyId, out);
};

// A scenario's after(report, bots) gets the run's report and its bots' records in plan order. A bot of this runtime
// is its live record (with its summary's actions, errors and ended read through); a bot on another runtime (another
// JS context) is its summary with archetypeId. The report is the run's own, shared by every runtime: what after() adds
// or reads is the run's.
function afterRecords(summaryList) {
  const live = new Map(bots.map((bot) => [bot.name, bot]));
  return summaryList.map((summary) => {
    const record = live.get(summary.name);
    if (!record) {
      return { ...summary, archetypeId: summary.archetype };
    }
    for (const key of ['actions', 'errors']) {
      if (!Object.prototype.hasOwnProperty.call(record, key)) {
        Object.defineProperty(record, key, { get: () => (record.archetype ? record.archetype[key] : 0), configurable: true });
      }
    }
    if (!Object.prototype.hasOwnProperty.call(record, 'ended')) {
      Object.defineProperty(record, 'ended', { get: () => endedText(record), configurable: true });
    }
    return record;
  });
}

globalThis.__azaleajs_after = function (argument, replyId) {
  (async () => {
    const { scenario } = await scenarioFor(argument.plan);
    if (scenario && typeof scenario.after === 'function') {
      try {
        await scenario.after(runReport(argument.plan.name), afterRecords(argument.bots ?? []));
      } catch (failure) {
        native.problem('error', 'after', failure.message ?? String(failure));
      }
    }
    // What a crowd that pursued goals tried and got (azaleajs:facets), as the report's `facets`.
    try {
      const { facetsSection } = await import('azaleajs:facets');
      const section = await facetsSection(JSON.parse(native.report()).counters);
      if (section !== null) {
        native.reportSection('facets', JSON.stringify(section));
      }
    } catch (failure) {
      console.error('facets: ' + (failure.message ?? String(failure)));
    }
  })().then(() => reply(replyId, null), (error) => replyError(replyId, error));
};

// A plain script (one that creates its own bots): import it and let it run.
globalThis.__azaleajs_runScript = function (argument, replyId) {
  import(argument.specifier).then(() => reply(replyId, null), (error) => replyError(replyId, error));
};

// The catalog for `list` and the MCP: archetypes and scenarios with where they come from.
globalThis.__azaleajs_catalog = function (argument, replyId) {
  (async () => {
    forget();
    const { archetypes, scenarios } = await loadBots();
    const { sourceOf } = await import('azaleajs:load');
    const archetypeList = [...archetypes.values()]
      .map((archetype) => ({ id: archetype.id, description: archetype.description ?? '', source: sourceOf('archetype', archetype.id) }))
      .sort((a, b) => (a.id < b.id ? -1 : 1));
    const scenarioList = [...scenarios.values()]
      .map((scenario) => ({
        name: scenario.name,
        description: scenario.description ?? '',
        bots: (scenario.bots ?? []).reduce((total, group) => total + (group.count ?? 1), 0),
        file: scenario.file,
        source: sourceOf('scenario', scenario.name),
      }))
      .sort((a, b) => (a.name < b.name ? -1 : 1));
    return { archetypes: archetypeList, scenarios: scenarioList };
  })().then((value) => reply(replyId, value), (error) => replyError(replyId, error));
};

// ---------------------------------------------------------------------------------------------------------------
// Run: a scenario run from a script, apart from the command line's run:
//
//   import { Run } from 'azaleajs:bots';
//   const run = new Run(scenario, { duration: '30s' });
//   const passed = await run.start();        // or start(archetypes), a Map of id -> class
//   console.log(run.report.summary(run.allow));
//
// It joins the bots one after another (each join awaited, then `joinEveryMillis`), plays for the duration while
// anyone is online, stops them (20 s grace), runs the scenario's after(report, bots) with its bot records, adds the
// bots' summaries to the report and resolves whether no problem outside `allow` was seen.
//
// `settings`: server (host:port), duration and joinEvery. What it leaves out is the command line's (its server). The report is
// the Run's own, and what goes into it also goes to the command line's report.
export class Run {
  constructor(scenario, settings = {}) {
    this.scenario = scenario;
    this.name = scenario.name ?? 'scenario';
    this.report = forwardingReport(this.name);
    this.allow = scenario.allow ?? [];
    this.checks = [...CHAT_CHECKS, ...(scenario.checks ?? [])];
    const server = settings.server ?? scenario.server ?? null;
    const address = server ? splitAddress(server) : { host: null, port: null };
    this.host = address.host;
    this.port = address.port;
    this.durationMillis = parseDuration(settings.duration ?? scenario.duration ?? '60s');
    this.joinEveryMillis = parseDuration(settings.joinEvery ?? scenario.joinEveryMillis ?? 1000);
    this.namePrefix = scenario.namePrefix ?? NAME_PREFIX;
    this.stopping = false;
    this.botNames = [];
    this.bots = [];
  }

  // The bots it will join: { name, archetype (a class), options } per bot of the scenario's groups.
  plan(archetypes) {
    const planned = [];
    for (const group of this.scenario.bots ?? []) {
      const archetype = resolveArchetype(group.archetype, archetypes);
      for (let index = 0; index < (group.count ?? 1); index++) {
        planned.push({ name: botName(this.namePrefix, planned.length), archetype, options: group.options ?? {} });
      }
    }
    return planned;
  }

  // Where the bots go: the Run's server, else the command line's.
  address() {
    if (this.host) {
      return this.host + ':' + this.port;
    }
    return JSON.parse(native.connection()).address;
  }

  // Joins, plays, stops and checks; resolves true when the run passed.
  async start(archetypes = null) {
    const known = archetypes ?? (await loadBots()).archetypes;
    const planned = this.plan(known);
    console.log(this.name + ': ' + planned.length + ' bots to ' + this.address() + ' for '
      + Math.round(this.durationMillis / 1000) + 's');
    for (const entry of planned) {
      this.botNames.push(entry.name);
      native.addBotName(entry.name);
    }
    for (const entry of planned) {
      if (this.stopping || native.stopping()) {
        break;
      }
      await this.joinBot(entry);
      await sleep(this.joinEveryMillis);
    }
    const until = Date.now() + this.durationMillis;
    while (!this.stopping && !native.stopping() && Date.now() < until && this.anyoneOnline()) {
      await sleep(250);
    }
    await this.stop();
    if (typeof this.scenario.after === 'function') {
      try {
        await this.scenario.after(this.report, this.bots);
      } catch (failure) {
        this.report.problem('error', 'after', failure.message ?? String(failure));
      }
    }
    this.report.finishedAt = Date.now();
    for (const summary of this.summaries()) {
      this.report.addBot(summary);
    }
    return this.report.failures(this.allow).length === 0;
  }

  // What the Player is given to join: the Run's server, where it has one.
  playerOptions() {
    const options = {};
    if (this.host) {
      options.host = this.host;
      options.port = this.port;
    }
    return options;
  }

  // Joins a player for the bot and wires the Run's checks and report to it; null when it could not join.
  connect(bot) {
    return connect(bot, {
      check: (name, source, text) => this.checkText(name, source, text),
      playerOptions: this.playerOptions(),
      report: this.report,
      ended: (record, player, reason) => this.onEnded(record, player, reason),
    });
  }

  async joinBot(entry) {
    const bot = { name: entry.name, planName: this.name, archetypeId: entry.archetype.id, archetype: null,
      player: null, joined: false, loop: null, rejoining: false, sessionEnding: false, finished: null, random: Math.random };
    this.bots.push(bot);
    const player = await this.connect(bot);
    if (player === null) {
      return;
    }
    bot.archetype = new entry.archetype(player, new RunBotContext(this, bot, entry.options));
    bot.loop = runArchetype(bot.archetype).catch((error) => reportError('archetype ' + bot.name, error));
  }

  checkText(botName, source, text) {
    if (!text || native.echoesBots(text)) {
      return;
    }
    for (const check of failedChecks(text, this.checks, this.allow)) {
      this.report.problem(check.id, botName, source + ': ' + text.slice(0, 200));
    }
  }

  echoesBots(text) {
    return native.echoesBots(text);
  }

  onEnded(bot, player, reason) {
    if (this.stopping || bot.rejoining || bot.player !== player || reason === 'quit') {
      return;
    }
    if (reason.startsWith('kicked')) {
      this.report.problem('kick', bot.name, reason);
    } else {
      this.report.problem('disconnected', bot.name, reason);
    }
  }

  // Quits the bot's player and joins it again under the same name (Hopper); the archetype carries on with it.
  async rejoin(bot) {
    bot.rejoining = true;
    const old = bot.player;
    if (old) {
      old.quit();
    }
    await sleep(1000);
    const player = await this.connect(bot);
    bot.rejoining = false;
    if (player === null) {
      throw new Error('could not rejoin');
    }
    this.report.count('rejoins');
    bot.archetype.usePlayer(player);
  }

  anyoneOnline() {
    for (const bot of this.bots) {
      if (bot.player && (bot.player.alive || bot.rejoining)) {
        return true;
      }
    }
    return this.bots.length === 0;
  }

  async stop() {
    this.stopping = true;
    const loops = [];
    for (const bot of this.bots) {
      if (bot.player && bot.player.alive) {
        bot.player.stop();
      }
      if (bot.loop) {
        loops.push(bot.loop);
      }
    }
    await Promise.race([Promise.all(loops), wallSleep(STOP_GRACE_MILLIS)]);
    for (const bot of this.bots) {
      if (bot.player) {
        bot.player.quit();
      }
    }
  }

  summaries() {
    return this.bots.map((bot) => ({
      name: bot.name,
      archetype: bot.archetype ? bot.archetype.id : bot.archetypeId,
      joined: bot.joined,
      actions: bot.archetype ? bot.archetype.actions : 0,
      errors: bot.archetype ? bot.archetype.errors : 0,
      ended: endedText(bot),
    }));
  }
}

// What an archetype of a Run sees: a BotContext whose `shared` is the Run (its report, stop flag, bot names, checks
// and rejoin).
class RunBotContext extends BotContext {
  constructor(run, bot, options) {
    super(bot, options, Boolean(run.scenario.load), run);
  }

  get stopping() {
    return this.shared.stopping || native.stopping();
  }

  get botNames() {
    return this.shared.botNames;
  }

  // The Run's own list, which its script may change.
  get _namesVersion() {
    return undefined;
  }

  checkText(botName, source, text) {
    this.shared.checkText(botName, source, text);
  }

  async rejoin() {
    await this.shared.rejoin(this.bot);
  }
}

function splitAddress(address) {
  const colon = address.lastIndexOf(':');
  if (colon < 0) {
    return { host: address, port: 25565 };
  }
  return { host: address.slice(0, colon), port: Number(address.slice(colon + 1)) };
}

export { bots, summaries, checkText, BotContext };
