// One bot of every bundled archetype, for two minutes: a quick look at all of them at once.
const ARCHETYPES = ['afk', 'autonomous', 'brawler', 'builder', 'casual', 'chaos', 'chatter', 'clicker', 'commander',
  'crowd', 'drifter', 'eat', 'explorer', 'fighter', 'flee', 'follower', 'fuzzer', 'gatherer', 'goap', 'hide', 'hopper', 'hunter',
  'idle', 'idler', 'investigate', 'lumberjack', 'miner', 'random-walk', 'roam', 'scout', 'socialite', 'squad',
  'survival', 'survivor', 'wanderer'];

export default {
  description: 'one bot of every bundled archetype',
  duration: '2m',
  joinEveryMillis: 300,
  bots: ARCHETYPES.map((archetype) => ({ archetype, count: 1 })),
  allow: [],
};
