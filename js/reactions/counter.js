// Hit by a hostile at arm's length while it holds a weapon and has health to spare: it turns and fights back (the chase
// skill for a few seconds) instead of digging on with a zombie at its back. Not one that explodes (that is the
// explosive reflex's) and not one that shoots from afar (cover is Hide's). By class and flags, never by name.
import { Reaction } from 'azaleajs:reactions';
import { chase } from 'azaleajs:skills';
import { gearTier, hasFlag } from 'azaleajs:tactics';
import { bestCarried } from 'azaleajs:goals';

export class Counter extends Reaction {
  static id = 'counter';
  static description = 'fights back at a hostile that hits it at arm\'s length, when armed and not low';
  static defaults = { range: 4, minHealth: 7, fightMillis: 6000 };
  static events = ['damageEvent'];

  trigger(perception) {
    const attacker = perception.attacker;
    if (attacker === null || !attacker.entity || attacker.kind !== 'hostile' || !perception.hurtRecently
      || attacker.distance > this.options.range || perception.health < this.options.minHealth) {
      return 0;
    }
    // Never one that explodes, and never a village's iron golem (or anything that strong) that a stray swing angered:
    // that fight is a death; Flee's.
    if (hasFlag(attacker.entity, 'explodes') || gearTier(this.player) === 0 || (attacker.tier ?? 0) >= 9) {
      return 0;
    }
    return 0.7;
  }

  async run(ctx) {
    const attacker = ctx.perception.attacker;
    if (!attacker || !attacker.entity) {
      return;
    }
    const weapon = bestCarried(ctx, 'weapon') ?? bestCarried(ctx, 'tool', 'axe');
    if (weapon !== null && ctx.player.heldItem() !== weapon.item) {
      // A weapon it no longer has (the inventory changed under it): it fights with what it holds.
      await ctx.client.equip(weapon.item).catch(() => {});
    }
    const result = await chase(ctx.player, attacker.entity, { timeoutMillis: this.options.fightMillis, giveUpDistance: 10,
      stopping: () => ctx.stopping });
    if (result.ok) {
      ctx.count('killed');
    }
  }
}
