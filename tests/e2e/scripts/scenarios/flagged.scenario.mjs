// The e2e scenarios part: a scenario's own text check. The e2e script has the server say "scenario-flag-zz"; this
// check must catch it and fail the run.
export default {
  description: 'a scenario check that the server trips',
  duration: '15s',
  bots: [{ archetype: 'idle', count: 1 }],
  checks: [{ id: 'e2e-flag', description: 'the marker the e2e server says', pattern: /scenario-flag-zz/ }],
};
