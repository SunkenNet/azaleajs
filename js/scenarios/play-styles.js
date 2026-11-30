// A quick check of the main play styles: eight bots in a load run for a minute; every bot must stay in play.
export default {
  description: 'the main play styles in a load run: wanderer, explorer, miners, lumberjack, builders, fighter, chatter',
  // The archetypes with their loadDefaults: endless, tick-paced play.
  load: true,
  duration: '60s',
  joinEveryMillis: 250,
  bots: [
    { archetype: 'wanderer', count: 1 },
    { archetype: 'explorer', count: 1 },
    { archetype: 'miner', count: 2 },
    { archetype: 'lumberjack', count: 1 },
    { archetype: 'builder', count: 2 },
    { archetype: 'fighter', count: 1 },
    { archetype: 'chatter', count: 1 },
  ],
  allow: [],
};
