// A smoke test: a small crowd for two minutes. Casual players fill the server, the commander tries every command with
// odd arguments, the clicker opens every menu and chaos sends bad input. Any !key!, raw <tag>, {0}, internal error or
// kick fails the run.
export default {
  description: 'every command, every menu and bad input with a small crowd',
  duration: '2m',
  joinEveryMillis: 1000,
  bots: [
    { archetype: 'casual', count: 3 },
    { archetype: 'commander', count: 1 },
    { archetype: 'clicker', count: 1 },
    { archetype: 'chaos', count: 1 },
  ],
  allow: [],
};
