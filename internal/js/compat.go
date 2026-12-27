package js

// compatSource adds what QuickJS-ng (the Rust build's engine) has built in and QuickJS does not, and scripts may use.
const compatSource = `(() => {
  const define = (target, name, value) => {
    if (!(name in target)) {
      Object.defineProperty(target, name, { value, writable: true, configurable: true, enumerable: false });
    }
  };
  const letters = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/';
  define(globalThis, 'btoa', function btoa(data) {
    const text = String(data);
    let out = '';
    for (let index = 0; index < text.length; index += 3) {
      const codes = [text.charCodeAt(index), text.charCodeAt(index + 1), text.charCodeAt(index + 2)];
      for (const code of codes) {
        if (code > 255) {
          throw new DOMExceptionLike('Invalid character', 'InvalidCharacterError');
        }
      }
      const [a, b, c] = codes;
      out += letters[a >> 2] + letters[((a & 3) << 4) | (b >> 4 || 0)];
      out += index + 1 < text.length ? letters[((b & 15) << 2) | (c >> 6 || 0)] : '=';
      out += index + 2 < text.length ? letters[c & 63] : '=';
    }
    return out;
  });
  define(globalThis, 'atob', function atob(data) {
    const text = String(data).replace(/[\t\n\f\r ]/g, '');
    if (text.length % 4 === 1 || /[^A-Za-z0-9+/=]/.test(text) || /=[^=]/.test(text)) {
      throw new DOMExceptionLike('Invalid character', 'InvalidCharacterError');
    }
    let out = '';
    let bits = 0;
    let count = 0;
    for (const char of text.replace(/=+$/, '')) {
      bits = (bits << 6) | letters.indexOf(char);
      count += 6;
      if (count >= 8) {
        count -= 8;
        out += String.fromCharCode((bits >> count) & 255);
      }
    }
    return out;
  });
  function DOMExceptionLike(message, name) {
    const error = new Error(message);
    error.name = name;
    return error;
  }
  define(Array, 'fromAsync', async function fromAsync(items, map, thisArg) {
    const out = [];
    let index = 0;
    const iterator = items[Symbol.asyncIterator] ? items : (items[Symbol.iterator] ? items : Array.from(items));
    for await (const item of iterator) {
      out.push(map ? await map.call(thisArg, item, index) : item);
      index++;
    }
    return out;
  });
  define(Error, 'captureStackTrace', function captureStackTrace(target) {
    const stack = new Error().stack;
    target.stack = stack.slice(stack.indexOf('\n') + 1);
  });
  // QuickJS 2026-06-04 gives BigInt.asUintN's result back as a negative number when its top bit is set
  // (asUintN(32, -1n) is -1n, not 4294967295n); the drifter's hashed homes depend on it.
  const unsigned = BigInt.asUintN;
  Object.defineProperty(BigInt, 'asUintN', {
    value: {
      asUintN(bits, bigint) {
        const result = unsigned(bits, bigint);
        return result < 0n ? result + (1n << BigInt(Math.trunc(Number(bits)))) : result;
      },
    }.asUintN,
    writable: true,
    configurable: true,
    enumerable: false,
  });
  // quickjs-ng's localeCompare answers -1, 0 or 1; QuickJS's the difference of the first unequal code points.
  const compare = String.prototype.localeCompare;
  Object.defineProperty(String.prototype, 'localeCompare', {
    value: {
      localeCompare(that) {
        return Math.sign(compare.apply(this, arguments));
      },
    }.localeCompare,
    writable: true,
    configurable: true,
    enumerable: false,
  });
})();
`
