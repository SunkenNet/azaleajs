// Structure: goes looking for the structures a player meets on the surface and underground (a village, a pillager
// outpost, a ruined portal, a shipwreck, a desert or jungle temple, an igloo, a swamp hut, a mineshaft, ocean ruins,
// trail ruins, an abandoned camp), recognised by what they are built of (azaleajs:landmarks), each leg looking round
// from where it ends; done when it found one it did not know. A pillager outpost is kept away from without iron gear.
// Loot is the `loot` goal's.
import { Goal, explore } from 'azaleajs:goals';
import { recognise, SIGNATURES } from 'azaleajs:landmarks';
import { registry } from 'azaleajs:registry';
import { gearTier } from 'azaleajs:tactics';

// The other dimensions' structures, and the late game's (later waves), are not looked for here.
const LATER = new Set(['ancient_city', 'bastion_remnant', 'end_city', 'fortress', 'mansion', 'monument', 'nether_fossil', 'ruined_portal_nether',
  'stronghold', 'trial_chambers', 'buried_treasure']);

export function overworldStructures() {
  try {
    return registry().structures().filter((structure) => !LATER.has(structure));
  } catch {
    return [];
  }
}

export class Structure extends Goal {
  static id = 'structure';
  static facet = 'exploration';
  static description = 'explores until it recognises a structure it did not know (a village, a temple, a ruined portal, a camp ...)';
  static defaults = { legs: 8 };

  static covers() {
    const kinds = new Set(SIGNATURES.map((signature) => signature.structure));
    return { structure: overworldStructures().filter((structure) => [...kinds].some((kind) => structure.startsWith(kind))) };
  }

  done() {
    return (this.state.found ?? 0) > 0;
  }

  async run(ctx) {
    if ((this.state.legs ?? 0) >= this.params.legs) {
      // Looked long enough round here: a failure (it is put aside), not done.
      this.state.legs = 0;
      return { ok: false, reason: 'none found in ' + this.params.legs + ' legs' };
    }
    this.state.legs = (this.state.legs ?? 0) + 1;
    const before = recognise(ctx).length;
    if (before > 0) {
      this.state.found = before;
      return { ok: true, finished: true };
    }
    const result = await explore(ctx, { purpose: 'structures' });
    const landmarks = ctx.progress.landmarks ?? [];
    const fresh = landmarks.filter((landmark) => landmark.at >= (this.startedAt ?? (this.startedAt = Date.now() - 1)));
    if (fresh.length > 0) {
      this.state.found = fresh.length;
      // An outpost's crossbows are a death for a bot in stone: it turns away.
      if (fresh.some((landmark) => landmark.kind === 'pillager_outpost') && gearTier(ctx.player) < 4) {
        ctx.progress.heading = (ctx.progress.heading ?? 0) + Math.PI;
        ctx.count('outpost-avoided');
      }
      return { ok: true, finished: true };
    }
    return result.ok ? { ok: true } : result;
  }
}
