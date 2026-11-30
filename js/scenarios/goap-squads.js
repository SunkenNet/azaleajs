// The planners together: two squads of four building a shelter (and defending it when a lookout sees a monster), and
// GOAP brains running the example scripts (the TypeScript ones in azaleajs:examples/goap).
export default {
  description: 'two squads build shelters, GOAP brains run the example scripts',
  duration: '3m',
  joinEveryMillis: 500,
  bots: [
    { archetype: 'squad', count: 8, options: { squadSize: 4 } },
    {
      archetype: 'goap',
      count: 4,
      options: {
        scripts: ['azaleajs:examples/goap/combat', 'azaleajs:examples/goap/sensors', 'azaleajs:examples/goap/survival', 'azaleajs:examples/sample_greeter'],
      },
    },
  ],
  allow: [],
};
