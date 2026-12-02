// Taking cover, as FEAR's soldiers do: looks at the spots around it for one the threat cannot see (a block between
// the threat's eyes and the bot's), preferring spots close to the bot and far from the threat, walks there and
// waits, peeking out now and then (most of all from a ranged threat, by its class flags); where there is no cover it gives up hiding for a few seconds and flees instead.
// Under a Brain it is what a cautious, hurt bot does when it is seen. It tests line of sight, ranged mobs and how a
// gamemode's maps play for a player under fire.
import { Archetype, clamp } from 'azaleajs:archetype';

const CANDIDATES = 16;

export class Hide extends Archetype {

  static id = 'hide';
  static description = 'takes cover behind blocks from whatever threatens it, then peeks';
  static defaults = { searchRadius: 10, waitMillis: 3000, giveUpMillis: 5000, threatRange: 16 };

  async setup() {
    this.noCoverUntil = 0;
  }

  utility(perception) {
    const threat = perception.threat;
    if (threat === null || !threat.visible || Date.now() < this.noCoverUntil) {
      return 0;
    }
    const fear = 1 - this.traits.courage;
    const wounded = 1 - perception.healthFraction;
    let want = 0.3 * fear + 0.4 * wounded;
    if (perception.hurtRecently) {
      want += 0.2;
    }
    // A threat across the map is no reason to hide: full urge within threatRange, none at twice that.
    const closeness = clamp((2 * this.options.threatRange - perception.threatDistance) / this.options.threatRange);
    // A ranged threat is what cover is for.
    const ranged = typeof threat.has === 'function' && threat.has('ranged') ? 1.4 : 1;
    return clamp(threat.danger * want * closeness * ranged);
  }

  async step() {
    const perception = this.perceive();
    const threat = perception.threat;
    if (threat === null) {
      await this.pause(500);
      return;
    }
    const threatEyes = threat.position.offset(0, 1.6, 0);
    const cover = this.findCover(perception.position, threatEyes);
    if (cover === null) {
      this.count('no-cover');
      this.noCoverUntil = Date.now() + this.options.giveUpMillis;
      return;
    }
    const outcome = await this.act('take-cover', () => this.player.goto(cover, 0.8, 8000));
    if (outcome === 'arrived' && !this.senses.exposedAt(threatEyes, this.player.position())) {
      this.count('in-cover');
      await this.pause(this.options.waitMillis);
      await this.act('peek', () => this.player.lookAt(threat.position));
    }
  }

  // The best standing spot within searchRadius the threat cannot see, or null.
  findCover(here, threatEyes) {
    let best = null;
    let bestScore = -Infinity;
    for (let i = 0; i < CANDIDATES; i++) {
      const angle = (i / CANDIDATES) * Math.PI * 2;
      const distance = 3 + this.random() * (this.options.searchRadius - 3);
      const spot = this.standingSpot(here.x + Math.cos(angle) * distance, here.y, here.z + Math.sin(angle) * distance);
      if (spot === null || this.senses.exposedAt(threatEyes, spot)) {
        continue;
      }
      const score = spot.distanceTo(threatEyes) - here.distanceTo(spot) * 0.5;
      if (score > bestScore) {
        best = spot;
        bestScore = score;
      }
    }
    return best;
  }

  // Where a player could stand at x, z within a few blocks of height y: air for feet and head over a solid block.
  standingSpot(x, y, z) {
    for (let dy = 3; dy >= -3; dy--) {
      const feetY = Math.floor(y) + dy;
      const feet = this.player.blockAt({ x, y: feetY, z });
      const head = this.player.blockAt({ x, y: feetY + 1, z });
      const ground = this.player.blockAt({ x, y: feetY - 1, z });
      if (feet === null || head === null || ground === null) {
        continue;
      }
      if (feet.shape === 'empty' && head.shape === 'empty' && ground.shape === 'block') {
        return feet.position.offset(0.5, 0, 0.5);
      }
    }
    return null;
  }
}
