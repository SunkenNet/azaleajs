// Going to see: walks to the freshest thing the bot heard (a hit, footsteps, a chest, an explosion) or to where it
// last saw whoever hurt it, looks around there, and marks it checked. Under a Brain curious and aggressive bots do it
// most, like SAIN's search for a lost enemy. It tests sounds, the events behind them, and what players find when
// they come running.
import { Archetype, clamp } from 'azaleajs:archetype';

export class Investigate extends Archetype {

  static id = 'investigate';
  static description = 'goes to look at sounds it heard and where it last saw an attacker';
  static defaults = { freshMillis: 20000 };

  utility(perception) {
    const lead = this.lead(perception);
    if (lead === null) {
      return 0;
    }
    const age = (Date.now() - lead.at) / this.options.freshMillis;
    const freshness = clamp(1 - age);
    let interest = 0.2 + 0.5 * this.traits.curiosity;
    if (lead.kind !== 'sound') {
      interest = 0.2 + 0.3 * this.traits.curiosity + 0.4 * this.traits.aggression * perception.healthFraction;
    }
    return clamp(interest * freshness);
  }

  // What is worth a look: an attacker it can no longer see, else the freshest unchecked disturbance.
  lead(perception) {
    const attacker = perception.attacker;
    if (attacker !== null && !attacker.visible && !attacker.gone && !attacker.searched) {
      return { kind: 'lost', position: attacker.position, at: attacker.hurtAt, source: attacker.name, memory: attacker };
    }
    return perception.disturbance;
  }

  async step() {
    const lead = this.lead(this.perceive());
    if (lead === null) {
      await this.pause(500);
      return;
    }
    const outcome = await this.act('go-look', () => this.player.goto(lead.position, 3, 15000));
    if (outcome === 'arrived') {
      this.count('arrived');
    }
    await this.act('look', () => this.player.lookAround());
    await this.pause(800);
    await this.act('look', () => this.player.lookAround());
    if (lead.memory) {
      lead.memory.searched = true;
    } else {
      this.senses.dismiss(lead);
    }
    this.count('checked.' + lead.kind);
  }
}
