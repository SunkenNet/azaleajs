// Node's EventEmitter, as much of it as bot scripts use.

export class EventEmitter {
  constructor() {
    this._events = new Map();
    this._maxListeners = 10;
  }

  _list(name) {
    let list = this._events.get(name);
    if (!list) {
      list = [];
      this._events.set(name, list);
    }
    return list;
  }

  on(name, listener) {
    this._list(name).push({ listener, once: false });
    return this;
  }

  addListener(name, listener) {
    return this.on(name, listener);
  }

  prependListener(name, listener) {
    this._list(name).unshift({ listener, once: false });
    return this;
  }

  once(name, listener) {
    this._list(name).push({ listener, once: true });
    return this;
  }

  prependOnceListener(name, listener) {
    this._list(name).unshift({ listener, once: true });
    return this;
  }

  off(name, listener) {
    const list = this._events.get(name);
    if (!list) {
      return this;
    }
    const index = list.findIndex((entry) => entry.listener === listener || entry.listener.listener === listener);
    if (index >= 0) {
      list.splice(index, 1);
    }
    return this;
  }

  removeListener(name, listener) {
    return this.off(name, listener);
  }

  removeAllListeners(name) {
    if (name === undefined) {
      this._events.clear();
    } else {
      this._events.delete(name);
    }
    return this;
  }

  emit(name, ...args) {
    const list = this._events.get(name);
    if (!list || list.length === 0) {
      if (name === 'error') {
        const error = args[0] instanceof Error ? args[0] : new Error('Unhandled error: ' + String(args[0]));
        throw error;
      }
      return false;
    }
    // With one persistent listener, additions and removals cannot affect this emission.
    if (list.length === 1 && !list[0].once) {
      list[0].listener.apply(this, args);
      return true;
    }
    for (const entry of [...list]) {
      if (entry.once) {
        const index = list.indexOf(entry);
        if (index >= 0) {
          list.splice(index, 1);
        }
      }
      entry.listener.apply(this, args);
    }
    return true;
  }

  listeners(name) {
    return (this._events.get(name) || []).map((entry) => entry.listener);
  }

  rawListeners(name) {
    return this.listeners(name);
  }

  listenerCount(name) {
    return (this._events.get(name) || []).length;
  }

  eventNames() {
    return [...this._events.keys()].filter((name) => this._events.get(name).length > 0);
  }

  setMaxListeners(count) {
    this._maxListeners = count;
    return this;
  }

  getMaxListeners() {
    return this._maxListeners;
  }
}

// events.once(emitter, name): a promise of the event's arguments.
export function once(emitter, name) {
  return new Promise((resolve, reject) => {
    const onEvent = (...args) => {
      emitter.off('error', onError);
      resolve(args);
    };
    const onError = (error) => {
      emitter.off(name, onEvent);
      reject(error);
    };
    emitter.once(name, onEvent);
    if (name !== 'error') {
      emitter.once('error', onError);
    }
  });
}

EventEmitter.EventEmitter = EventEmitter;
EventEmitter.once = once;
export default EventEmitter;
