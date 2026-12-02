// A shield up against what is coming: an arrow (any projectile) on course to hit, a ranged mob close and facing it, a
// fuse hissing beside it. Only with a shield in the off hand (one in the pack is put there first, between fights); the
// block is held `blockMillis`, the bot facing the danger, then let go. By class and flags (`ranged`, `explodes`),
// never by mob name.
import { Reaction } from 'azaleajs:reactions';
import { sleep } from 'azaleajs:player';

const OFFHAND_SLOT = 45;

export class Shield extends Reaction {
  static id = 'shield';
  static description = 'raises a shield at an arrow on course, a ranged mob close by or a fuse beside it';
  static defaults = { rangedRange: 12, fuseRange: 4, blockMillis: 1500 };
  static events = ['sound'];

  // The stack in the off hand (the inventory menu's slot 45), or null.
  offhand() {
    try {
      return this.client.inventory().slots?.[OFFHAND_SLOT] ?? null;
    } catch {
      return null;
    }
  }

  // Whether it carries a shield, looked at every few seconds (not on every think).
  hasShield() {
    const now = Date.now();
    if (now >= (this.shieldCheckAt ?? 0)) {
      this.shieldCheckAt = now + 3000;
      try {
        this.shielded = this.offhand()?.kind === 'shield' || this.client.inventory().playerItems().some((item) => item.kind === 'shield');
      } catch {
        this.shielded = false;
      }
    }
    return this.shielded;
  }

  trigger(perception) {
    if (!perception.position || !this.hasShield() || Date.now() - this.doneAt < 400) {
      return 0;
    }
    if (perception.incoming) {
      return 0.9;
    }
    const fuse = perception.fuse;
    if (fuse && fuse.position && fuse.position.distanceTo(perception.position) <= this.options.fuseRange) {
      return 0.8;
    }
    const threat = perception.threat;
    if (threat && typeof threat.has === 'function' && threat.has('ranged') && threat.visible
      && perception.threatDistance <= this.options.rangedRange) {
      return 0.6;
    }
    return 0;
  }

  async run(ctx) {
    const client = this.client;
    if (this.offhand()?.kind !== 'shield') {
      // Into the off hand: the shield to the hand, then swapped over.
      try {
        await client.equip('shield');
      } catch {
        this.shieldCheckAt = 0;
        return;
      }
      client.swapHands();
      await client.waitTicks(2);
    }
    const perception = ctx.perception;
    const toward = perception.incoming?.position ?? perception.threat?.position ?? perception.fuse?.position ?? null;
    if (toward) {
      await ctx.player.lookAt(toward.offset ? toward.offset(0, 1.2, 0) : toward);
    }
    client.useItem('off');
    this.archetype.count('shield.raised');
    const until = Date.now() + this.options.blockMillis;
    while (Date.now() < until && !ctx.stopping) {
      await sleep(50);
    }
    client.releaseUseItem();
  }
}
