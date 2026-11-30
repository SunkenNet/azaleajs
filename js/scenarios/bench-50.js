// A benchmark: 50 bots of a load run's main play styles for 100 s. Run it with --threads 4 and --view-distance 10.
export default {
  description: '50 bots in a load run for 100 s, a benchmark mix',
  // The archetypes with their loadDefaults: endless, tick-paced play.
  load: true,
  duration: '100s',
  joinEveryMillis: 50,
  bots: [
    { archetype: 'wanderer', count: 15 },
    { archetype: 'explorer', count: 8, options: { maxDistance: 300 } },
    { archetype: 'miner', count: 7 },
    { archetype: 'builder', count: 5 },
    { archetype: 'fighter', count: 5 },
    { archetype: 'chatter', count: 2 },
    { archetype: 'follower', count: 5 },
    { archetype: 'crowd', count: 3 },
  ],
  allow: [],
};
