// A social player: says something every so often and answers when another player says its name. It tests the chat
// pipeline (formatting, filters, cross-server chat) and that chat stays readable with many players talking.
//
// In a load run (its loadDefaults) it walks about on the keys as the wanderer does (a wander of 20-40 s, then a
// moment's stand, and again), and on a clock of its own every `everyMillis` (15 s, give or take half; the first only
// after one such wait) says one of CHAT_LINES or, half the time, runs one of its `commands` (CHAT_COMMANDS). It does
// not answer mentions. `chatterEvery: 0` (--chatter-every 0) is a chatter that never talks.
import { Archetype, clamp } from 'azaleajs:archetype';
import { idleTicks, wanderTicks } from 'azaleajs:routines';

const LINES = ['hi all', 'anyone want to team up?', 'gg', 'where is spawn?', 'lol', 'nice build', 'brb', 'how do I start?'];
// The chat lines of a load run (its chatters' and --chat-every's).
export const CHAT_LINES = ['hi', 'anyone around?', 'nice day', 'lol', 'where is everyone', 'brb', 'gg', 'anyone want to trade?',
  'found a cave', 'how do i get to spawn', 'this server is smooth', 'back'];
// The commands a chatter runs in a load run (--commands replaces them).
export const CHAT_COMMANDS = ['/list', '/help', '/me waves', '/seed', '/time query gametime'];

export class Chatter extends Archetype {

  static id = 'chatter';
  static description = 'chats every so often and answers mentions';
  // lines: what it says. everyMillis: the pause between chats, give or take half. commands: commands it runs half the
  // time instead of a line (none by default). wander: walk about on the keys and chat on a clock meanwhile (off).
  // answer: answer a mention of its name with 'yes?' (on).
  static defaults = { lines: LINES, everyMillis: 15000 };
  static loadDefaults = { lines: CHAT_LINES, commands: CHAT_COMMANDS, wander: true, answer: false };

  // chatterEvery 0 (or less) is a chatter that never talks; so is everyMillis 0 for a wandering chatter.
  get silent() {
    const flag = this.options.chatterEvery;
    if (flag !== undefined && flag !== null && !(Number(flag) > 0)) {
      return true;
    }
    return this.options.wander && !(Number(this.options.everyMillis) > 0);
  }

  // Answering its name comes first for a sociable bot; small talk fills quiet moments.
  utility(perception) {
    if (perception.mention !== null) {
      return clamp(0.3 + 0.6 * this.traits.sociability);
    }
    if (perception.threat !== null) {
      return 0;
    }
    return 0.02 + 0.15 * this.traits.sociability;
  }

  async step() {
    if (this.options.wander) {
      // A wander of 400-799 ticks, then a stand of 10-29 ticks before the next choice; the talk goes on its own clock
      // meanwhile.
      const onTick = () => this.chatTick();
      await this.act('walk', () => wanderTicks(this, 400 + Math.floor(this.random() * 400), { onTick }));
      await idleTicks(this, 10 + Math.floor(this.random() * 20), { onTick });
      return;
    }
    if (this.silent) {
      await this.pause(1000);
      return;
    }
    const mention = this.senses.mention;
    const commands = this.options.commands ?? [];
    if (this.options.answer !== false && mention !== null && !mention.answered) {
      mention.answered = true;
      await this.act('reply', () => this.player.say('yes?'));
    } else if (commands.length > 0 && this.chance(0.5)) {
      await this.act('command', () => this.player.command(this.pick(commands)));
    } else {
      await this.act('say', () => this.player.say(this.pick(this.options.lines)));
    }
    await this.pause(this.options.everyMillis * (0.5 + this.random()));
  }

  // The chat clock of a wandering chatter: when the chat is due (every everyMillis, give or take half, counted from
  // the first tick), a command half the time when it has any, else a line.
  chatTick() {
    if (this.silent || this.stopping) {
      return;
    }
    const now = Date.now();
    if (this.chatDue === undefined || this.chatDue === null) {
      this.chatDue = now + this.options.everyMillis * (0.5 + this.random());
      return;
    }
    if (now < this.chatDue) {
      return;
    }
    this.chatDue = null;
    this.actions++;
    const commands = this.options.commands ?? [];
    if (commands.length > 0 && this.chance(0.5)) {
      this.count('command');
      this.player.command(this.pick(commands));
    } else {
      this.count('say');
      this.player.say(this.pick(this.options.lines));
    }
  }
}
