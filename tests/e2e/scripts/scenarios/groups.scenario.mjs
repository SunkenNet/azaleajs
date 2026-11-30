// The e2e scenarios part: a scenario file with groups, per-group options and an `after` check over the bots' summaries.
export default {
  description: 'two groups with their own options; after() checks every bot joined and acted',
  duration: '15s',
  joinEveryMillis: 300,
  bots: [
    { archetype: 'wanderer', count: 2, options: { radius: 6 } },
    { archetype: 'chatter', count: 1, options: { lines: ['scenario chatter here'], everyMillis: 2000 } },
  ],
  allow: [],
  async after(report, bots) {
    const kinds = bots.map((bot) => bot.archetype).sort().join(',');
    if (kinds !== 'chatter,wanderer,wanderer') {
      throw new Error('after: bots were ' + kinds);
    }
    for (const bot of bots) {
      if (!bot.joined || bot.actions === 0) {
        throw new Error('after: ' + bot.name + ' joined ' + bot.joined + ' with ' + bot.actions + ' actions');
      }
    }
    console.log('scenario after: ok');
  },
};
