// Something about to explode nearby: a fuse heard (a creeper's hiss, lit TNT) or a mob that explodes closing in.
// The bot sprints away from it for `runMillis`, then turns to look. Any entity type with the `explodes` flag counts
// (azaleajs:classes), not creepers by name.
import { Reaction, runFrom } from 'azaleajs:reactions';

export class Explosive extends Reaction {
  static id = 'explosive';
  static description = 'runs from a hissing fuse or an exploding mob closing in';
  static defaults = { fuseRange: 7, closeRange: 4, runMillis: 1600 };
  static events = ['sound'];

  trigger(perception, event) {
    const here = perception.position;
    if (!here) {
      return 0;
    }
    const fuse = perception.fuse ?? this.archetype.senses.heard('fuse', 2500);
    if (fuse && fuse.at > this.firedAt && fuse.position.distanceTo(here) <= this.options.fuseRange) {
      return 1;
    }
    const mob = perception.explosive;
    if (mob === null || mob.gone || mob.distance > this.options.closeRange) {
      this.lastDistance = mob ? mob.distance : Infinity;
      return 0;
    }
    // Closing in (or already on top of it).
    const closing = mob.distance < (this.lastDistance ?? Infinity) - 0.05 || mob.distance < 2.5;
    this.lastDistance = mob.distance;
    return closing ? 0.85 + 0.1 * (1 - mob.distance / this.options.closeRange) : 0;
  }

  async run(ctx) {
    const here = ctx.player.position();
    const fuse = ctx.archetype.senses.heard('fuse', 3000);
    const source = fuse ? fuse.position : ctx.perception.explosive?.position;
    if (!source || source.distanceTo(here) < 0.01) {
      return;
    }
    await runFrom(ctx.player, source, this.options.runMillis, true);
    if (!ctx.stopping && ctx.player.alive) {
      await ctx.player.lookAt(source);
    }
  }
}
