// A player who types every command it is allowed to: it asks the server which commands it can tab-complete (or uses
// `commands`), runs each bare and with a few odd arguments, and reports any answer that a player should never see
// (the run's chat checks) or no answer at all. It tests the command layer and every command's error paths.
import { Archetype } from 'azaleajs:archetype';

const ODD_ARGUMENTS = ['', 'help', '?', '0', '-1', '999999999', 'nobody', '"', 'a'.repeat(80), '@a', '../..'];
const SKIPPED = new Set(['stop', 'restart', 'reload', 'kill', 'logout', 'quit', 'leave', 'server', 'hub', 'lobby', 'l']);

export class Commander extends Archetype {

  static id = 'commander';
  static description = 'runs every command it can tab-complete, bare and with odd arguments';
  static defaults = { commands: null, skip: [], arguments: ODD_ARGUMENTS, waitMillis: 1200, everyMillis: 1500 };

  async setup() {
    let commands = this.options.commands;
    if (!commands) {
      commands = await this.player.availableCommands();
    }
    const skipped = new Set([...SKIPPED, ...this.options.skip]);
    this.queue = [];
    for (const name of commands) {
      if (skipped.has(name) || name.includes(':')) {
        continue;
      }
      for (const argument of this.options.arguments) {
        this.queue.push(argument === '' ? name : name + ' ' + argument);
      }
    }
    this.count('commands-found', commands.length);
    this.next = 0;
  }

  async step() {
    if (this.queue.length === 0) {
      await this.pause(5000);
      return;
    }
    const line = this.queue[this.next % this.queue.length];
    this.next++;
    const answer = await this.act('run', () => this.player.commandAndListen(line, this.options.waitMillis));
    if (this.player.openedContainer) {
      this.count('opened-menu');
      this.player.closeContainer();
    } else if (answer && answer.length === 0) {
      this.count('silent');
      this.problem('silent-command', '/' + line + ' got no answer');
    }
    if (this.next === this.queue.length) {
      this.count('rounds');
    }
    await this.pause(this.options.everyMillis);
  }
}
