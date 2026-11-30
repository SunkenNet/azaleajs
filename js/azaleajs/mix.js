// An archetype made of others: each step hands over to one of its `parts`, chosen by weight, all on the same player.
// A gamemode builds its own play style the same way:
//
//   export class CafeRegular extends Mix {
//     static id = 'cafe-regular';
//     static parts = [{ archetype: Customer, weight: 3 }, { archetype: Wanderer, weight: 1, options: { radius: 8 } }];
//   }
import { Archetype, optionsFor } from 'azaleajs:archetype';

export class Mix extends Archetype {

  static id = 'mix';
  static description = 'runs one of its parts each step, chosen by weight';
  static parts = [];

  async setup() {
    this.parts = [];
    for (const part of this.constructor.parts) {
      const archetype = new part.archetype(this.player, this.run);
      archetype.options = optionsFor(part.archetype, this.run, part.options);
      archetype.home = this.home;
      this.parts.push({ archetype, weight: part.weight ?? 1 });
      await archetype.setup();
    }
  }

  async step() {
    const part = this.choosePart();
    await part.archetype.step();
    this.countParts();
  }

  choosePart() {
    let total = 0;
    for (const part of this.parts) {
      total += part.weight;
    }
    let roll = this.random() * total;
    for (const part of this.parts) {
      roll -= part.weight;
      if (roll < 0) {
        return part;
      }
    }
    return this.parts[0];
  }

  countParts() {
    let actions = 0;
    let errors = 0;
    for (const part of this.parts) {
      actions += part.archetype.actions;
      errors += part.archetype.errors;
    }
    this.actions = actions;
    this.errors = errors;
  }

  // A rejoin gives every part the new player too.
  usePlayer(player) {
    this.player = player;
    for (const part of this.parts) {
      part.archetype.usePlayer(player);
    }
  }

  onMessage(text) {
    for (const part of this.parts) {
      part.archetype.onMessage(text);
    }
  }

  onDeath() {
    for (const part of this.parts) {
      part.archetype.onDeath();
    }
  }

  async teardown() {
    for (const part of this.parts) {
      await part.archetype.teardown();
    }
  }
}
