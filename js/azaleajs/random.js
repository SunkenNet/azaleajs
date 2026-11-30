// Seeded random streams for `--seed`, one per bot: the stream of the bot at `index` in the run starts from seed *
// 0x9e3779b97f4a7c15 + index + session * 0x2545f4914f6cdd1d (mod 2^64), so its traits and choices (where it wanders,
// what it says, how long its session lasts) depend on the seed and its place in the run, not on how its runtime
// interleaves it with other bots. Without a seed a bot uses Math.random.

const MASK = (1n << 64n) - 1n;
const GOLDEN = 0x9e3779b97f4a7c15n;
const SESSION = 0x2545f4914f6cdd1dn;

// The seed of one bot's stream (a BigInt, 64 bits).
export function streamSeed(seed, index, session = 0) {
  return (BigInt.asUintN(64, BigInt(seed)) * GOLDEN + BigInt(index) + BigInt(session) * SESSION) & MASK;
}

function splitmix64(state) {
  const next = (state + GOLDEN) & MASK;
  let z = next;
  z = ((z ^ (z >> 30n)) * 0xbf58476d1ce4e5b9n) & MASK;
  z = ((z ^ (z >> 27n)) * 0x94d049bb133111ebn) & MASK;
  return [next, z ^ (z >> 31n)];
}

// A stream of numbers in [0, 1) from a 64-bit seed: xoshiro128** seeded by splitmix64.
export function randomStream(seed64) {
  let state = BigInt.asUintN(64, BigInt(seed64));
  const words = [];
  for (let index = 0; index < 2; index++) {
    let value;
    [state, value] = splitmix64(state);
    words.push(Number(value & 0xffffffffn) | 0, Number(value >> 32n) | 0);
  }
  let [a, b, c, d] = words;
  if ((a | b | c | d) === 0) {
    a = 1;
  }
  return () => {
    const result = Math.imul(rotl(Math.imul(b, 5), 7), 9);
    const t = b << 9;
    c ^= a;
    d ^= b;
    b ^= c;
    a ^= d;
    c ^= t;
    d = rotl(d, 11);
    return (result >>> 0) / 4294967296;
  };
}

function rotl(value, bits) {
  return (value << bits) | (value >>> (32 - bits));
}

// The random source of the bot at `index`: its own seeded stream when the run has a seed, else Math.random.
export function botRandom(seed, index, session = 0) {
  if (seed === undefined || seed === null || seed === '') {
    return Math.random;
  }
  return randomStream(streamSeed(seed, index ?? 0, session));
}
