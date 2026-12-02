// The catalogue: every facet of vanilla, derived from the server jar's data, and the goal that achieves each.
//
//   advancement:<id>   every advancement a player sees           craft:<item>   every crafting recipe's result
//   smelt:<item>       every furnace, blast furnace or smoker result
//   kill:<mob>         every mob (friendly, neutral, hostile, boss)  breed:<mob>  every mob that breeds or is tamed
//   trade:<mob>        every mob that trades                      biome:<id>, structure:<id>, dimension:<id>
//
// A facet is covered when a goal's `covers(data)` names it (azaleajs:goals). One no goal covers is listed in
// goals/unreached.txt (with the reason it can never be reached on a stock server) or goals/pending.txt (not yet: the
// wave of goals that will cover it); the catalogue test fails on a facet in neither, and on a listed one that a goal
// now covers, so both lists stay true as goals are added and as a new Minecraft version adds content.
//   import { catalogue } from 'azaleajs:goals/catalogue';
//   const report = await catalogue();   // { facets, covered, unreached, pending, missing, stale, byFacet }

import { registry } from 'azaleajs:registry';
import { classes, CLASS, FLAG, classOf } from 'azaleajs:classes';
import { loadGoals } from 'azaleajs:load';
import { native } from 'azaleajs:runtime';

const DIMENSIONS = ['overworld', 'the_nether', 'the_end'];

// Every facet entry from the data: Map facet -> sorted entries.
export async function facets() {
  const data = registry();
  const table = await classes();
  const out = new Map();
  const add = (facet, entry) => {
    if (!out.has(facet)) {
      out.set(facet, new Set());
    }
    out.get(facet).add(entry);
  };
  for (const advancement of data.advancements()) {
    add('advancement', advancement.id);
  }
  for (const recipe of data.recipes()) {
    const item = recipe.result?.item;
    if (!item) {
      continue;
    }
    if (/^crafting_/.test(recipe.type)) {
      add('craft', item);
    } else if (['smelting', 'blasting', 'smoking'].includes(recipe.type)) {
      add('smelt', item);
    }
  }
  for (const entity of data.entities) {
    const record = table.entityRecord(entity.name);
    const cls = classOf(record);
    if ([CLASS.entity.friendly, CLASS.entity.neutral, CLASS.entity.hostile, CLASS.entity.boss].includes(cls)) {
      add('kill', entity.name);
    }
    if (record & FLAG.entity.breeds) {
      add('breed', entity.name);
    }
    if (record & FLAG.entity.trades) {
      add('trade', entity.name);
    }
  }
  for (const biome of data.biomes()) {
    add('biome', biome);
  }
  for (const structure of data.structures()) {
    add('structure', structure);
  }
  for (const dimension of DIMENSIONS) {
    add('dimension', dimension);
  }
  return new Map([...out].map(([facet, entries]) => [facet, [...entries].sort()]));
}

// 'facet:entry' -> [goal ids] for every facet some goal covers.
export async function coverage(goals = null) {
  const known = goals ?? (await loadGoals());
  const data = { registry: registry(), classes: await classes() };
  const out = new Map();
  for (const Goal of known.values()) {
    const covers = Goal.covers(data) ?? {};
    for (const facet of Object.keys(covers)) {
      for (const entry of covers[facet]) {
        const key = facet + ':' + entry;
        if (!out.has(key)) {
          out.set(key, []);
        }
        out.get(key).push(Goal.id);
      }
    }
  }
  return out;
}

// A list file: 'facet:entry  # reason' lines (blank lines and '#' lines skipped; the reason of a group is the last
// '# ' heading above it when a line has none). Map key -> reason.
export function parseList(text) {
  const out = new Map();
  let heading = '';
  for (const raw of String(text ?? '').split('\n')) {
    const line = raw.trim();
    if (line === '') {
      continue;
    }
    if (line.startsWith('#')) {
      heading = line.replace(/^#+\s*/, '');
      continue;
    }
    const hash = line.indexOf('#');
    const key = (hash >= 0 ? line.slice(0, hash) : line).trim();
    const reason = hash >= 0 ? line.slice(hash + 1).trim() : heading;
    out.set(key, reason);
  }
  return out;
}

// The bundled list, then each --scripts folder's goals/<name>.
function readList(name) {
  const out = parseList(native.bundledText('goals/' + name));
  for (const dir of JSON.parse(native.scriptDirs())) {
    try {
      for (const [key, reason] of parseList(native.readFile(dir.replace(/\/+$/, '') + '/goals/' + name))) {
        out.set(key, reason);
      }
    } catch {
      // no list there
    }
  }
  return out;
}

// The whole picture: { facets: { facet: count }, covered: { facet: count }, unreached: { facet: count }, pending:
// { facet: count }, missing: ['facet:entry' in no goal and no list], stale: ['facet:entry' listed but covered],
// uncovered: [every 'facet:entry' no goal covers] }.
export async function catalogue({ goals = null, unreached = null, pending = null } = {}) {
  const all = await facets();
  const covered = await coverage(goals);
  const never = unreached ?? readList('unreached.txt');
  const later = pending ?? readList('pending.txt');
  const report = { facets: {}, covered: {}, unreached: {}, pending: {}, missing: [], stale: [], uncovered: [] };
  const known = new Set();
  for (const [facet, entries] of all) {
    report.facets[facet] = entries.length;
    report.covered[facet] = 0;
    report.unreached[facet] = 0;
    report.pending[facet] = 0;
    for (const entry of entries) {
      const key = facet + ':' + entry;
      known.add(key);
      if (covered.has(key)) {
        report.covered[facet]++;
        if (never.has(key) || later.has(key)) {
          report.stale.push(key);
        }
        continue;
      }
      report.uncovered.push(key);
      if (never.has(key)) {
        report.unreached[facet]++;
      } else if (later.has(key)) {
        report.pending[facet]++;
      } else {
        report.missing.push(key);
      }
    }
  }
  // A listed entry the data no longer has is stale too (a version dropped it).
  for (const key of [...never.keys(), ...later.keys()]) {
    if (!known.has(key)) {
      report.stale.push(key);
    }
  }
  return report;
}
