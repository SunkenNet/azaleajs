// Feat: one of the small things a player does once for the advancement that marks it, each the run's least done
// first: an arrow shot from a bow at a mob, a crossbow fired, copper waxed and scraped, a sign made to glow, an
// armadillo brushed, a pot shard brushed out of suspicious sand, leather boots on powder snow, a fish caught in a
// bucket, an axolotl or tadpole too, honey taken from a hive with a campfire under it, a parrot seen through a
// spyglass, a disc played in a meadow. Each says what it needs (the need-tree gets it) and what it does; a feat whose
// things the world round it does not have (`where`: powder snow in sight, an armadillo) is taken up only now and then,
// to go and look. Data: a script can add to FEATS.
import { Goal, obtain, carried, explore, preyFor, needsCost } from 'azaleajs:goals';

// The dearest need-tree a feat is taken up for.
const MAX_COST = 600;
import { putDown, useOnBlock, useOnEntity, hold, writeSign, smith } from 'azaleajs:skills';

// What colours a trim (an armour trim's material).
const TRIM_MATERIALS = ['iron_ingot', 'copper_ingot', 'gold_ingot', 'redstone', 'lapis_lazuli', 'emerald', 'diamond', 'amethyst_shard', 'quartz',
  'resin_brick', 'netherite_ingot'];
import { Vec3 } from 'azaleajs:vec3';
import { sleep } from 'azaleajs:player';

// Draws the held bow (or loads the crossbow) at `target` for `millis` and lets go. Resolves whether it shot.
async function shoot(ctx, target, weapon, millis) {
  const client = ctx.client;
  if (!(await hold(ctx.player, weapon))) {
    return false;
  }
  const before = carried(ctx, 'arrow');
  await client.lookAt(target.aimPoint ? target.aimPoint().offset(0, 0.3, 0) : target);
  client.useItem('main');
  await sleep(millis);
  if (weapon === 'crossbow') {
    client.releaseUseItem();
    await client.waitTicks(4);
    await client.lookAt(target.aimPoint ? target.aimPoint().offset(0, 0.3, 0) : target);
    client.useItem('main');
  } else {
    await client.lookAt(target.aimPoint ? target.aimPoint().offset(0, 0.3, 0) : target);
    client.releaseUseItem();
  }
  await client.waitTicks(10);
  return carried(ctx, 'arrow') < before;
}

// Whether what a feat needs of the world is in sight: one of `blocks` within 64, one of `mobs` within 48.
function sees(ctx, blocks, mobs = null) {
  try {
    if (blocks && ctx.player.client.world().findBlocks(blocks, { maxDistance: 64, count: 1 }).length > 0) {
      return true;
    }
  } catch {
    return false;
  }
  return Boolean(mobs) && ctx.player.nearestEntity((entity) => mobs.includes(entity.kind), 48) !== null;
}

// A mob to shoot at: a hostile 6 to 24 blocks off, else any mob that is not a villager or a golem.
function mark(ctx) {
  const player = ctx.player;
  return player.nearestEntity((entity) => entity.alive !== false && entity.category === 'hostile' && player.distanceTo(entity.position) > 6, 24)
    ?? player.nearestEntity((entity) => entity.alive !== false && /^(cow|pig|sheep|chicken|zombie|skeleton|spider)$/.test(entity.kind)
      && player.distanceTo(entity.position) > 5, 24);
}

async function brushBlock(ctx, kinds) {
  const player = ctx.player;
  const found = player.client.world().findBlocks(kinds, { maxDistance: 32, count: 4 });
  if (found.length === 0) {
    return null;
  }
  const at = found[0];
  const before = new Map(player.client.inventory().playerItems().map((item) => [item.kind, item.count]));
  await useOnBlock(player, at, 'brush', { ticks: 4 });
  // The brush works while it is held on the block: about five seconds.
  await sleep(6000);
  ctx.client.releaseUseItem();
  const { collectDrops } = await import('azaleajs:skills/mine');
  await collectDrops(player, new Vec3(at.x + 0.5, at.y + 0.5, at.z + 0.5), { radius: 3, timeoutMillis: 3000 });
  return player.client.inventory().playerItems().some((item) => /_pottery_sherd$/.test(item.kind) && item.count > (before.get(item.kind) ?? 0));
}

export const FEATS = {
  shoot_arrow: { advancement: 'adventure/shoot_arrow', needs: [['bow', 1], ['arrow', 4]], async run(ctx) {
    const target = mark(ctx);
    return target !== null && shoot(ctx, target, 'bow', 1100);
  } },
  ol_betsy: { advancement: 'adventure/ol_betsy', needs: [['crossbow', 1], ['arrow', 2]], async run(ctx) {
    const target = mark(ctx);
    return target !== null && shoot(ctx, target, 'crossbow', 1400);
  } },
  wax_on: { advancement: 'husbandry/wax_on', needs: [['copper_block', 1], ['honeycomb', 1]], async run(ctx) {
    const at = await putDown(ctx.player, 'copper_block');
    return at !== null && (await useOnBlock(ctx.player, at, 'honeycomb', { expect: (block) => block.kind.startsWith('waxed_') })).ok;
  } },
  wax_off: { advancement: 'husbandry/wax_off', needs: [['waxed_copper_block', 1], ['stone_axe', 1]], async run(ctx) {
    const at = await putDown(ctx.player, 'waxed_copper_block');
    return at !== null && (await useOnBlock(ctx.player, at, 'stone_axe', { expect: (block) => !block.kind.startsWith('waxed_') })).ok;
  } },
  make_a_sign_glow: { advancement: 'husbandry/make_a_sign_glow', needs: [['oak_sign', 1], ['glow_ink_sac', 1]],
    where: (ctx) => carried(ctx, 'glow_ink_sac') > 0 || sees(ctx, null, ['glow_squid']), async run(ctx) {
    const sign = await writeSign(ctx.player, 'oak_sign', ['glow']);
    if (!sign.ok) {
      return false;
    }
    const before = carried(ctx, 'glow_ink_sac');
    await useOnBlock(ctx.player, sign.position, 'glow_ink_sac', { ticks: 10 });
    return carried(ctx, 'glow_ink_sac') < before;
  } },
  brush_armadillo: { advancement: 'adventure/brush_armadillo', needs: [['brush', 1]], where: (ctx) => sees(ctx, null, ['armadillo']), async run(ctx) {
    const armadillo = preyFor(ctx, (entity) => entity.kind === 'armadillo', 40);
    if (armadillo === null) {
      await explore(ctx, { purpose: 'armadillo' });
      return false;
    }
    return (await useOnEntity(ctx.player, armadillo, 'brush', { ticks: 20 })).ok;
  } },
  salvage_sherd: { advancement: 'adventure/salvage_sherd', needs: [['brush', 1]], where: (ctx) => sees(ctx, ['suspicious_sand', 'suspicious_gravel']),
    async run(ctx) {
    const result = await brushBlock(ctx, ['suspicious_sand', 'suspicious_gravel']);
    if (result === null) {
      await explore(ctx, { purpose: 'ruins' });
      return false;
    }
    return result;
  } },
  walk_on_powder_snow_with_leather_boots: { advancement: 'adventure/walk_on_powder_snow_with_leather_boots', needs: [['leather_boots', 1]],
    where: (ctx) => sees(ctx, ['powder_snow']), async run(ctx) {
      const snow = ctx.player.client.world().findBlocks(['powder_snow'], { maxDistance: 48, count: 1 })[0];
      if (!snow) {
        await explore(ctx, { purpose: 'powder snow' });
        return false;
      }
      await hold(ctx.player, 'leather_boots');
      ctx.client.useItem('main');
      await ctx.client.waitTicks(4);
      return (await ctx.player.goto(new Vec3(snow.x + 0.5, snow.y + 1, snow.z + 0.5), 0.5, 30000)) === 'arrived';
    } },
  tactical_fishing: { advancement: 'husbandry/tactical_fishing', needs: [['cod_bucket', 1]], where: (ctx) => sees(ctx, null, ['cod', 'salmon']), async run() {
    return true;
  } },
  axolotl_in_a_bucket: { advancement: 'husbandry/axolotl_in_a_bucket', needs: [['axolotl_bucket', 1]], where: (ctx) => sees(ctx, null, ['axolotl']), async run() {
    return true;
  } },
  tadpole_in_a_bucket: { advancement: 'husbandry/tadpole_in_a_bucket', needs: [['tadpole_bucket', 1]], where: (ctx) => sees(ctx, null, ['tadpole']), async run() {
    return true;
  } },
  safely_harvest_honey: { advancement: 'husbandry/safely_harvest_honey', needs: [['campfire', 1], ['glass_bottle', 1]],
    where: (ctx) => sees(ctx, ['bee_nest', 'beehive']), async run(ctx) {
    const player = ctx.player;
    const nest = player.client.world().findBlocks(['bee_nest', 'beehive'], { maxDistance: 32, count: 4 })
      .find((spot) => player.blockAt(spot)?.properties?.honey_level === '5');
    if (!nest) {
      await explore(ctx, { purpose: 'bees' });
      return false;
    }
    // A campfire two under the nest: its smoke keeps the bees calm.
    const ground = player.groundNear(new Vec3(nest.x + 0.5, nest.y - 1, nest.z + 0.5), 4);
    if (ground !== null && Math.abs(ground.y - nest.y) <= 5) {
      await useOnBlock(player, ground.floored().offset(0, -1, 0), 'campfire', { face: 'up', ticks: 10 });
    }
    return (await useOnBlock(player, nest, 'glass_bottle', { expect: (block) => block.properties?.honey_level === '0' })).ok;
  } },
  spyglass_at_parrot: { advancement: 'adventure/spyglass_at_parrot', needs: [['spyglass', 1]], where: (ctx) => sees(ctx, null, ['parrot']), async run(ctx) {
    const parrot = ctx.player.nearestEntity((entity) => entity.kind === 'parrot', 48);
    if (parrot === null) {
      await explore(ctx, { purpose: 'parrots' });
      return false;
    }
    await hold(ctx.player, 'spyglass');
    await ctx.client.lookAt(parrot.aimPoint());
    ctx.client.useItem('main');
    await sleep(1500);
    ctx.client.releaseUseItem();
    return true;
  } },
  trim_with_any_armor_pattern: { advancement: 'adventure/trim_with_any_armor_pattern', needs: [['smithing_table', 1]],
    only: (ctx) => ctx.player.client.inventory().playerItems().some((item) => /_armor_trim_smithing_template$/.test(item.kind)), async run(ctx) {
      const items = ctx.player.client.inventory().playerItems().map((item) => item.kind);
      const template = items.find((kind) => /_armor_trim_smithing_template$/.test(kind));
      const armour = items.find((kind) => /_(helmet|chestplate|leggings|boots)$/.test(kind));
      const material = items.find((kind) => TRIM_MATERIALS.includes(kind));
      if (!template || !armour || !material) {
        return false;
      }
      if (ctx.player.client.world().findBlocks(['smithing_table'], { maxDistance: 24, count: 1 }).length === 0
        && (await putDown(ctx.player, 'smithing_table')) === null) {
        return false;
      }
      return (await smith(ctx.player, template, armour, material)).ok;
    } },
  play_jukebox_in_meadows: { advancement: 'adventure/play_jukebox_in_meadows', needs: [['jukebox', 1]],
    only: (ctx) => ctx.player.client.inventory().playerItems().some((item) => item.kind.startsWith('music_disc_')), async run(ctx) {
      if (ctx.client.biome() !== 'meadow') {
        // (the where is the disc: a meadow it walks to look for)
        await explore(ctx, { purpose: 'meadow' });
        return false;
      }
      const disc = ctx.player.client.inventory().playerItems().find((item) => item.kind.startsWith('music_disc_'));
      const at = await putDown(ctx.player, 'jukebox');
      return at !== null && (await useOnBlock(ctx.player, at, disc.kind, { expect: (block) => block.properties?.has_record === 'true' })).ok;
    } },
};

export class Feat extends Goal {
  static id = 'feat';
  static facet = 'adventure';
  static description = 'does one of the small things an advancement marks (shoots a bow, waxes copper, brushes a sherd ...)';
  static defaults = { feat: null };

  static covers() {
    return { advancement: Object.values(FEATS).map((feat) => feat.advancement) };
  }

  static choose(params, ctx) {
    if (params.feat) {
      return params;
    }
    const done = ctx.archetype.player?.client?.advancements;
    // Those the world round it allows (powder snow in sight for the boots ...), now and then one that sends it looking.
    const kinds = Object.keys(FEATS).filter((feat) => !(FEATS[feat].only && !FEATS[feat].only(ctx))
      && !(done && done.get?.(FEATS[feat].advancement)?.done) && (!FEATS[feat].where || FEATS[feat].where(ctx) || ctx.random() < 0.1));
    // The least done of those whose things it can get from here at a sane cost.
    const cost = new Map(kinds.map((feat) => [feat, needsCost(ctx, FEATS[feat].needs)]));
    const doable = kinds.filter((feat) => cost.get(feat) < MAX_COST);
    // (tries count too, so a crowd spreads over them rather than all going for the cheapest)
    const tried = (feat) => (ctx.shared.get('feat.' + feat) ?? 0) * 4 + (ctx.shared.get('feat-tried.' + feat) ?? 0);
    doable.sort((a, b) => tried(a) - tried(b) || cost.get(a) - cost.get(b));
    const feat = doable[0] ?? kinds[Math.floor(ctx.random() * kinds.length)] ?? 'shoot_arrow';
    ctx.shared.increment('feat-tried.' + feat);
    return { ...params, feat };
  }

  get label() {
    return this.id + ':' + this.params.feat;
  }

  done() {
    return Boolean(this.state.done);
  }

  async run(ctx) {
    const feat = FEATS[this.params.feat];
    if (!feat) {
      return { ok: false, reason: 'no feat ' + this.params.feat };
    }
    for (const [item, count] of feat.needs) {
      if (carried(ctx, item) < count) {
        const got = await obtain(ctx, item, count, { maxSteps: 40 });
        if (!got.ok) {
          return got;
        }
      }
    }
    const done = await feat.run(ctx);
    if (ctx.stopping) {
      return { ok: false, reason: 'stopped' };
    }
    if (!done) {
      return { ok: false, reason: 'the ' + this.params.feat + ' did not come off' };
    }
    this.state.done = true;
    ctx.count('feat.' + this.params.feat);
    ctx.shared.increment('feat.' + this.params.feat);
    return { ok: true, finished: true };
  }
}
