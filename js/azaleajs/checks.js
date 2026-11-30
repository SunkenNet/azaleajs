// The checks every bot runs on what the server shows it, whatever its archetype: each is a mistake a player
// should never see, so a match is reported as a problem. A scenario adds its own with `checks` and turns one off
// by listing its id in `allow`.
export const CHAT_CHECKS = [
  {
    id: 'missing-lang',
    description: 'a lang key rendered as !key! because the bundle has no value for it',
    pattern: /![a-z0-9_-]+(\.[a-z0-9_-]+)+!/,
  },
  {
    id: 'raw-minimessage',
    description: 'a MiniMessage tag that was sent as text instead of being parsed',
    pattern: /<\/?(red|green|blue|gold|yellow|aqua|gray|grey|white|black|dark_[a-z]+|light_purple|bold|italic|b|i|u|color:[^>]+|#[0-9a-fA-F]{6}|gradient[^>]*|lang:[^>]+|click[^>]*|hover[^>]*|reset)>/,
  },
  {
    id: 'unfilled-placeholder',
    description: 'a placeholder such as {0} or {player} the message was sent without',
    pattern: /\{[0-9]+\}|\{[a-z_]+\}/,
  },
  {
    id: 'internal-error',
    description: 'the server answered with an internal error',
    pattern: /An internal error occurred|An unexpected error|Internal Exception|java\.[a-z]+\.[A-Za-z]+Exception/,
  },
  {
    id: 'null-shown',
    description: 'the word null shown where a value belongs',
    pattern: /(:|=)\s*null\b|\bnull\s*(coins|xp|points)\b/i,
  },
];

// The checks that match a chat line, as { id, description }.
export function failedChecks(text, checks, allow) {
  const failed = [];
  for (const check of checks) {
    if (allow.includes(check.id)) {
      continue;
    }
    if (check.pattern.test(text)) {
      failed.push(check);
    }
  }
  return failed;
}
