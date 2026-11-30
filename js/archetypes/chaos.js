// A player who does everything wrong as fast as the server allows: flicks hotbar slots, drops and swaps items,
// spams sneak, swings and clicks, clicks slots that do not exist, types odd text and half commands, and snaps its head
// around. It never attacks or writes to anything on purpose; it tests that the server and every handler stay up
// and answer sensibly under input no tidy player would send.
import { Archetype } from 'azaleajs:archetype';

// No § or control characters: a vanilla server kicks for those before a gamemode sees them.
const TEXT = ['', ' ', '/', '//', '/ ', '&kbroken', '{0}', '<red>hi</red>', '%s', '‮reversed', 'ä ö ü 漢字 😀',
  'x'.repeat(256)];

export class Chaos extends Archetype {

  static id = 'chaos';
  static description = 'sends fast, odd and invalid input: slot flicks, drops, spam, bad slots, odd text';
  static defaults = { everyMillis: 150, text: TEXT };

  async step() {
    const move = this.weighted({ slot: 4, sneak: 3, swing: 3, use: 2, look: 3, drop: 1, text: 1, command: 1,
      badSlot: 1, offhand: 1 });
    await this.act(move, () => this.perform(move));
    await this.pause(this.options.everyMillis);
  }

  async perform(move) {
    if (move === 'slot') {
      this.player.selectSlot(Math.floor(this.random() * 9));
    } else if (move === 'sneak') {
      this.sneaking = !this.sneaking;
      this.client.setCrouching(this.sneaking);
    } else if (move === 'swing') {
      this.player.swing();
    } else if (move === 'use') {
      this.player.useHeldItem();
    } else if (move === 'look') {
      await this.player.lookAround();
    } else if (move === 'drop') {
      await this.dropHeld();
    } else if (move === 'text') {
      this.player.say(this.pick(this.options.text).slice(0, 256) || '.');
    } else if (move === 'command') {
      this.player.command(this.pick(['', 'help ', 'msg', 'tp', 'give', '?', 'a', 'pay -1', 'pay 1e309']));
    } else if (move === 'badSlot') {
      await this.clickBadSlot();
    } else if (move === 'offhand') {
      this.client.swapHands();
    }
  }

  async dropHeld() {
    if (this.client.heldItem()) {
      this.client.dropHeld(false);
    }
  }

  async clickBadSlot() {
    const menu = this.player.openedContainer ?? this.client.inventory();
    const slot = this.pick([-999, -1, menu.slots.length, menu.slots.length + 10]);
    try {
      await this.client.containerClick(slot, 0, 0);
    } catch {
      this.count('client-refused');
    }
  }

  async teardown() {
    this.client.stopMoving();
  }
}
