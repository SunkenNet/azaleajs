// The runtime every script runs in: timers, console, a little of Node's `process`, and the bridge between the bots
// (driven from Rust through `__azaleajs`) and the JavaScript objects that stand for them.
//
// In a sprinted run (`run --sprint`) the script clock is virtual: `Date`, `performance.now()`, `process.hrtime()`,
// `native.now()` and every timer advance 50 ms a game tick, so behaviour per tick is what it is in real time. What must
// stay on the wall clock uses `wallTimeout`/`wallSleep`, what measures the machine `machineNow()`.
//
// Rust calls these globals:
//   __azaleajs_started(botId)                 the bot's entity exists; ops can be sent to it
//   __azaleajs_dispatch(botId, name, json)    an event (azalea's Event or packet name)
//   __azaleajs_sound(botId, name, x, y, z, volume, pitch)    positional sound in packet units
//   __azaleajs_blocks(botId, numbers)         blocks changed: x, y, z and the new state's id of each
//   __azaleajs_ticks(numbers)                 game ticks passed: the bot and how many (more than one when the runtime
//                                             fell behind), for each bot
//   __azaleajs_ended(botId, reason)           the bot is gone
//   __azaleajs_resolve(pendingId, ok, json)   a pending op settled
//   __azaleajs_timer(timerId)                 a timer is due
// and any function a host call names, as fn(argument, replyId); the function answers with reply(replyId, ...).

const native = globalThis.__azaleajs;

// ---------------------------------------------------------------------------------------------------------------
// Ops

const pending = new Map();

// Runs a bot op that answers at once (queries and most actions) and returns its result.
export function op(botId, name, args = {}) {
  const text = native.op(botId, name, JSON.stringify(args));
  const value = JSON.parse(text);
  if (value !== null && typeof value === 'object' && '$pending' in value) {
    throw new Error('op ' + name + ' takes time; use opAsync');
  }
  return value;
}

// Runs a bot op that may take time (digging, walking a path); resolves when it settles.
export function opAsync(botId, name, args = {}) {
  let text;
  try {
    text = native.op(botId, name, JSON.stringify(args));
  } catch (error) {
    return Promise.reject(error);
  }
  const value = JSON.parse(text);
  if (value !== null && typeof value === 'object' && '$pending' in value) {
    return new Promise((resolve, reject) => {
      pending.set(value.$pending, { resolve, reject });
    });
  }
  return Promise.resolve(value);
}

globalThis.__azaleajs_resolve = function (id, ok, json) {
  stoppingKnown = false;
  const entry = pending.get(id);
  if (!entry) {
    return;
  }
  pending.delete(id);
  const value = JSON.parse(json);
  if (ok) {
    entry.resolve(value);
  } else {
    entry.reject(new Error(value && value.message ? value.message : String(value)));
  }
};

// Whether the run is stopping. Scripts ask before everything that they do, for every sound and every block that changed,
// so the engine is asked once for all that a tick, a timer or an answer sets off.
let stopping = false;
let stoppingKnown = false;

export function isStopping() {
  if (!stoppingKnown) {
    stopping = native.stopping();
    stoppingKnown = true;
  }
  return stopping;
}

export function stopRun() {
  native.setStopping(true);
  stopping = true;
}

// ---------------------------------------------------------------------------------------------------------------
// Bots: whoever created a bot registers a handler for its events.

const handlers = new Map();

export function registerBot(botId, handler) {
  handlers.set(botId, handler);
}

export function unregisterBot(botId) {
  handlers.delete(botId);
}

function safely(what, fn) {
  try {
    fn();
  } catch (error) {
    reportError(what, error);
  }
}

export function reportError(what, error) {
  const text = error && error.stack ? error.message + '\n' + error.stack : String(error);
  native.log('', 'error', what + ': ' + text);
  native.print('err', '[js] ' + what + ': ' + text);
}

globalThis.__azaleajs_started = function (botId) {
  const handler = handlers.get(botId);
  if (handler && handler.onStarted) {
    safely('started', () => handler.onStarted());
  }
};

globalThis.__azaleajs_dispatch = function (botId, name, json) {
  const handler = handlers.get(botId);
  if (handler && handler.onEvent) {
    const data = JSON.parse(json);
    safely('event ' + name, () => handler.onEvent(name, data));
  }
};

// Keep the event shape and non-finite handling of the JSON bridge, without a stringify/parse per footstep.
globalThis.__azaleajs_sound = function (botId, name, x, y, z, volume, pitch) {
  const handler = handlers.get(botId);
  if (handler && handler.onEvent) {
    try {
      handler.onEvent('sound', {
        name, position: { x: x / 8, y: y / 8, z: z / 8 },
        volume: Number.isFinite(volume) ? volume : null,
        pitch: Number.isFinite(pitch) ? pitch : null,
      });
    } catch (error) {
      reportError('event sound', error);
    }
  }
};

// One call for all blocks of a packet: each is an event of its own to the scripts.
globalThis.__azaleajs_blocks = function (botId, numbers) {
  const handler = handlers.get(botId);
  for (let at = 0; at < numbers.length; at += 4) {
    // A listener may have let go of the bot.
    if (!handler || !handler.onBlock || handlers.get(botId) !== handler) {
      return;
    }
    try {
      handler.onBlock(numbers[at], numbers[at + 1], numbers[at + 2], numbers[at + 3]);
    } catch (error) {
      reportError('event blockUpdate', error);
    }
  }
};

globalThis.__azaleajs_ticks = function (numbers) {
  stoppingKnown = false;
  for (let at = 0; at < numbers.length; at += 2) {
    const handler = handlers.get(numbers[at]);
    if (handler && handler.onTick) {
      try {
        handler.onTick(numbers[at + 1]);
      } catch (error) {
        reportError('tick', error);
      }
    }
  }
};

globalThis.__azaleajs_ended = function (botId, reason) {
  const handler = handlers.get(botId);
  handlers.delete(botId);
  if (handler && handler.onEnded) {
    safely('ended', () => handler.onEnded(reason));
  }
};

// ---------------------------------------------------------------------------------------------------------------
// Timers

const timers = new Map();

globalThis.__azaleajs_timer = function (id) {
  stoppingKnown = false;
  const timer = timers.get(id);
  if (!timer) {
    return;
  }
  if (timer.interval !== null) {
    const next = native.timer(timer.interval);
    timers.delete(id);
    timers.set(next, timer);
    timer.handle.id = next;
  } else {
    timers.delete(id);
  }
  safely('timer', () => timer.fn(...timer.args));
};

class Timeout {
  constructor(id) {
    this.id = id;
  }
  ref() {
    return this;
  }
  unref() {
    return this;
  }
  hasRef() {
    return true;
  }
  [Symbol.toPrimitive]() {
    return this.id;
  }
}

function addTimer(fn, millis, args, repeat) {
  if (typeof fn !== 'function') {
    throw new TypeError('the callback must be a function');
  }
  const delay = Math.max(0, Number(millis) || 0);
  const id = native.timer(delay);
  const handle = new Timeout(id);
  timers.set(id, { fn, args, interval: repeat ? Math.max(1, delay) : null, handle });
  return handle;
}

function clearTimer(handle) {
  if (handle === undefined || handle === null) {
    return;
  }
  const id = typeof handle === 'object' ? handle.id : handle;
  if (timers.delete(id)) {
    native.clearTimer(id);
  }
}

globalThis.setTimeout = (fn, millis, ...args) => addTimer(fn, millis, args, false);
globalThis.setInterval = (fn, millis, ...args) => addTimer(fn, millis, args, true);
globalThis.setImmediate = (fn, ...args) => addTimer(fn, 0, args, false);
globalThis.clearTimeout = clearTimer;
globalThis.clearInterval = clearTimer;
globalThis.clearImmediate = clearTimer;
if (typeof globalThis.queueMicrotask !== 'function') {
  globalThis.queueMicrotask = (fn) => Promise.resolve().then(fn);
}

export function sleep(millis) {
  return new Promise((resolve) => setTimeout(resolve, millis));
}

// A timeout on the wall clock whatever the run: what a real server or a real shutdown takes (a join's timeout, the
// stop grace). In real time the same as setTimeout.
export function wallTimeout(fn, millis, ...args) {
  if (typeof fn !== 'function') {
    throw new TypeError('the callback must be a function');
  }
  const id = native.wallTimer(Math.max(0, Number(millis) || 0));
  const handle = new Timeout(id);
  timers.set(id, { fn, args, interval: null, handle });
  return handle;
}

export function wallSleep(millis) {
  return new Promise((resolve) => wallTimeout(resolve, millis));
}

// Milliseconds on the machine's clock whatever the run: for measuring (latencies, search times), never for behaviour.
export function machineNow() {
  return native.machineNow();
}

// ---------------------------------------------------------------------------------------------------------------
// The script clock in a sprinted run: Date reads the virtual clock (`new Date()` with no argument, `Date.now()`).

const RealDate = Date;

class VirtualDate extends RealDate {
  constructor(...args) {
    if (args.length === 0) {
      super(native.dateNow());
    } else {
      super(...args);
    }
  }

  static now() {
    return native.dateNow();
  }
}

function installClock() {
  globalThis.Date = native.sprinting() ? VirtualDate : RealDate;
}

// Rust (`Host::set_sprint`) turns a runtime's virtual clock on or off before a run's bots join.
globalThis.__azaleajs_setSprint = function (argument, replyId) {
  native.setSprint(Boolean(argument.on));
  installClock();
  reply(replyId, native.sprinting());
};

// ---------------------------------------------------------------------------------------------------------------
// console, performance, process

function format(value, depth = 0) {
  if (typeof value === 'string') {
    return value;
  }
  if (value instanceof Error) {
    return value.stack ? value.message + '\n' + value.stack : String(value);
  }
  if (value === undefined) {
    return 'undefined';
  }
  if (typeof value === 'function') {
    return '[Function ' + (value.name || 'anonymous') + ']';
  }
  if (typeof value === 'object' && value !== null) {
    try {
      const seen = new WeakSet();
      return JSON.stringify(value, (key, item) => {
        if (typeof item === 'object' && item !== null) {
          if (seen.has(item)) {
            return '[Circular]';
          }
          seen.add(item);
        }
        if (typeof item === 'bigint') {
          return item.toString();
        }
        return item;
      });
    } catch {
      return String(value);
    }
  }
  return String(value);
}

function line(args) {
  return args.map((value) => format(value)).join(' ');
}

globalThis.console = {
  log: (...args) => native.print('out', line(args)),
  info: (...args) => native.print('out', line(args)),
  debug: (...args) => native.print('out', line(args)),
  warn: (...args) => native.print('err', line(args)),
  error: (...args) => native.print('err', line(args)),
  trace: (...args) => native.print('err', line(args) + '\n' + new Error().stack),
  dir: (value) => native.print('out', format(value)),
  table: (value) => native.print('out', format(value)),
  time: () => {},
  timeEnd: () => {},
  assert: (condition, ...args) => {
    if (!condition) {
      native.print('err', 'Assertion failed: ' + line(args));
    }
  },
};

globalThis.performance = { now: () => native.now(), timeOrigin: native.wallNow() - native.now() };

const processListeners = new Map();
const envProxy = new Proxy(
  {},
  {
    get(_, name) {
      if (typeof name !== 'string') {
        return undefined;
      }
      const value = native.env(name);
      return value === null ? undefined : value;
    },
    has(_, name) {
      return typeof name === 'string' && native.env(name) !== null;
    },
  },
);

globalThis.process = {
  env: envProxy,
  argv: ['azaleajs', 'script'],
  platform: 'linux',
  version: 'v20.0.0-azaleajs',
  versions: { node: '20.0.0' },
  exitCode: undefined,
  pid: 0,
  cwd: () => native.cwd(),
  exit: (code) => native.exit(code === undefined ? (globalThis.process.exitCode ?? 0) : code),
  on(name, listener) {
    if (!processListeners.has(name)) {
      processListeners.set(name, []);
    }
    processListeners.get(name).push(listener);
    return this;
  },
  once(name, listener) {
    return this.on(name, listener);
  },
  off(name, listener) {
    const list = processListeners.get(name) || [];
    processListeners.set(name, list.filter((item) => item !== listener));
    return this;
  },
  removeListener(name, listener) {
    return this.off(name, listener);
  },
  emit(name, ...args) {
    for (const listener of processListeners.get(name) || []) {
      safely('process ' + name, () => listener(...args));
    }
  },
  nextTick: (fn, ...args) => Promise.resolve().then(() => fn(...args)),
  hrtime: Object.assign(
    (previous) => {
      const nanos = BigInt(Math.round(native.now() * 1e6));
      const seconds = Number(nanos / 1000000000n);
      const rest = Number(nanos % 1000000000n);
      if (!previous) {
        return [seconds, rest];
      }
      let ds = seconds - previous[0];
      let dn = rest - previous[1];
      if (dn < 0) {
        ds -= 1;
        dn += 1e9;
      }
      return [ds, dn];
    },
    { bigint: () => BigInt(Math.round(native.now() * 1e6)) },
  ),
  memoryUsage: () => ({ rss: 0, heapUsed: 0, heapTotal: 0 }),
  stdout: { write: (text) => native.print('out', String(text).replace(/\n$/, '')) },
  stderr: { write: (text) => native.print('err', String(text).replace(/\n$/, '')) },
};

// ---------------------------------------------------------------------------------------------------------------
// Host calls

export function reply(replyId, value) {
  if (replyId) {
    native.reply(replyId, true, JSON.stringify(value === undefined ? null : value));
  }
}

export function replyError(replyId, error) {
  const text = error && error.stack ? error.message + '\n' + error.stack : String(error);
  if (replyId) {
    native.reply(replyId, false, JSON.stringify(text));
  } else {
    reportError('host call', error);
  }
}

// Runs code (or an async function body) and replies with its JSON result. Used by tests and the MCP.
globalThis.__azaleajs_eval = function (argument, replyId) {
  stoppingKnown = false;
  Promise.resolve()
    .then(() => {
      const fn = new Function('return (async () => {\n' + argument.code + '\n})();');
      return fn();
    })
    .then((value) => reply(replyId, value), (error) => replyError(replyId, error));
};

// Imports a module and replies with its export names.
globalThis.__azaleajs_import = function (argument, replyId) {
  import(argument.specifier).then(
    (module) => reply(replyId, Object.keys(module)),
    (error) => replyError(replyId, error),
  );
};

// Runs `fn(argument)` exported by a module, and replies with what it returns (awaited).
globalThis.__azaleajs_invoke = function (argument, replyId) {
  stoppingKnown = false;
  import(argument.specifier)
    .then((module) => {
      const fn = module[argument.export || 'default'];
      if (typeof fn !== 'function') {
        throw new Error(argument.specifier + ' exports no function ' + (argument.export || 'default'));
      }
      return fn(argument.argument);
    })
    .then((value) => reply(replyId, value), (error) => replyError(replyId, error));
};

export const runtimeIndex = native.runtimeIndex;
export { native };
