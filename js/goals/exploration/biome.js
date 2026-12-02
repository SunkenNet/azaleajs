// Biome: stands in a biome it has not been in, the one fewest bots of the run have seen: it looks along eight
// headings for where the chunks it has loaded are that biome and walks there, else a leg on to load new ground and
// looks again. Covers every overworld biome and Adventuring Time (the advancement wants them all, one bot; a long
// life or a lucky seed).
import { Goal, explore, noteBiome } from 'azaleajs:goals';
import { registry } from 'azaleajs:registry';
import { Vec3 } from 'azaleajs:vec3';

// The other dimensions' biomes, and the one no world generates, are not looked for here.
const ELSEWHERE = /^(nether_wastes|soul_sand_valley|crimson_forest|warped_forest|basalt_deltas|the_end|end_|small_end_islands|the_void|deep_dark)/;
const LOOK = [32, 64, 96];

export function overworldBiomes() {
  try {
    return registry().biomes().filter((biome) => !ELSEWHERE.test(biome));
  } catch {
    return [];
  }
}

export class Biome extends Goal {
  static id = 'biome';
  static facet = 'exploration';
  static description = 'stands in a biome it has not been in (`biome`, or the one the run has seen least)';
  static defaults = { biome: null, legs: 6 };

  static covers() {
    return { biome: overworldBiomes(), advancement: ['adventure/adventuring_time'] };
  }

  static choose(params, ctx) {
    if (params.biome) {
      return params;
    }
    const seen = ctx.progress.biomes ?? new Set();
    const left = overworldBiomes().filter((biome) => !seen.has(biome));
    if (left.length === 0) {
      return { ...params, biome: 'plains' };
    }
    left.sort((a, b) => (ctx.shared.get('biome.' + a) ?? 0) - (ctx.shared.get('biome.' + b) ?? 0) || ctx.random() - 0.5);
    // Of the least seen, one it can find: one that the ground it has loaded has, when there is one.
    const near = Biome.inSight(ctx, new Set(left.slice(0, 12)));
    return { ...params, biome: near?.biome ?? left[0] };
  }

  get label() {
    return this.id + ':' + this.params.biome;
  }

  // The nearest spot along eight headings (at 32, 64 and 96 blocks) in one of `wanted`: { biome, x, z }, or null.
  static inSight(ctx, wanted) {
    const here = ctx.player.position();
    const points = [];
    for (const distance of LOOK) {
      for (let look = 0; look < 8; look++) {
        const angle = (look * Math.PI) / 4;
        points.push(new Vec3(here.x + Math.cos(angle) * distance, here.y, here.z + Math.sin(angle) * distance));
      }
    }
    let biomes = [];
    try {
      biomes = ctx.client.biomesAt(points);
    } catch {
      return null;
    }
    for (let index = 0; index < points.length; index++) {
      if (biomes[index] && wanted.has(biomes[index])) {
        return { biome: biomes[index], x: points[index].x, z: points[index].z };
      }
    }
    return null;
  }

  done(ctx) {
    return Boolean(ctx.progress.biomes?.has(this.params.biome));
  }

  async run(ctx) {
    if ((this.state.legs ?? 0) >= this.params.legs) {
      // Looked long enough round here: a failure (it is put aside), not done.
      this.state.legs = 0;
      return { ok: false, reason: 'none found in ' + this.params.legs + ' legs' };
    }
    const player = ctx.player;
    const spot = Biome.inSight(ctx, new Set([this.params.biome]));
    if (spot !== null) {
      const outcome = await player.gotoXZ(spot.x, spot.z, 4, 90000);
      noteBiome(ctx);
      if (ctx.progress.biomes?.has(this.params.biome)) {
        ctx.count('biome-found');
        return { ok: true, finished: true };
      }
      if (outcome !== 'arrived') {
        this.state.legs = (this.state.legs ?? 0) + 1;
        return { ok: false, reason: 'could not get there: ' + outcome };
      }
    }
    this.state.legs = (this.state.legs ?? 0) + 1;
    const result = await explore(ctx, { purpose: 'biome' });
    noteBiome(ctx);
    return result.ok ? { ok: true } : result;
  }
}
