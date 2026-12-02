// Eating: when the bot is hungry and carries food it eats, more urgently the hungrier it is, and not while something
// dangerous is close. It tests hunger, food items and anything a gamemode changes about eating.
import { Archetype, clamp } from 'azaleajs:archetype';

export class Eat extends Archetype {

  static id = 'eat';
  static description = 'eats what it carries when hungry';
  static defaults = { hungryAt: 16 };

  utility(perception) {
    if (perception.foodItem === null || perception.food >= this.options.hungryAt) {
      return 0;
    }
    let want = 0.3 + 0.6 * (this.options.hungryAt - perception.food) / this.options.hungryAt;
    if (perception.threat !== null && perception.threatDistance < 8) {
      want *= 0.3;
    }
    return clamp(want);
  }

  async step() {
    const food = this.senses.foodItem();
    // Run on its own (not under a brain that asks utility first) it still only eats when hungry: food can't be eaten
    // on a full bar, and the server ignores the attempt.
    if (food === null || this.player.food() >= this.options.hungryAt) {
      await this.pause(500);
      return;
    }
    const before = this.player.food();
    await this.act('eat', () => this.eatItem(food));
    if (this.player.food() > before) {
      this.count('ate.' + food.kind);
    }
  }

  async eatItem(food) {
    try {
      await this.client.equip(food.kind);
      await this.client.consumeHeld();
    } catch {
      // Gone from the pack between the look and the bite (in a furnace that was open): looked at again next time.
      this.count('missed');
    }
  }
}
