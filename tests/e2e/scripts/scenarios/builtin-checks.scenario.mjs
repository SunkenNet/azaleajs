// The e2e scenarios part: the five built-in chat checks of js/azaleajs/checks.js, with nothing allowed. The e2e script
// has the server say one offending line per check; each must trip its check, and the run must fail with exactly those
// five kinds. The sayer bot says an offending line per check too: the bots' own lines (echo suppression) must trip
// nothing.
import { Archetype } from 'azaleajs:archetype';

// One line per check, each matching only its own check's pattern.
export const BOT_LINES = [
  '!e2e.bot.echo!', // missing-lang
  '<gold>e2e bot tag', // raw-minimessage
  'e2e bot says {player}', // unfilled-placeholder
  'An internal error occurred, says the bot', // internal-error
  'bot coins: null', // null-shown
];

export class EchoSayer extends Archetype {
  static id = 'e2e-echo-sayer';
  static description = 'says one line per built-in chat check, once, then stands';
  static defaults = {};

  utility() {
    return 0.01;
  }

  async step() {
    if (!this.said) {
      this.said = true;
      await this.pause(3000);
      for (const line of BOT_LINES) {
        await this.act('say', () => this.player.say(line));
        await this.pause(1500);
      }
    }
    await this.pause(1000);
  }
}

export default {
  description: 'the server trips each built-in chat check once; the bots\' own lines trip none',
  duration: '25s',
  bots: [
    { archetype: 'e2e-echo-sayer', count: 1 },
    { archetype: 'idle', count: 1 },
  ],
  allow: [],
};
