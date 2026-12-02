// The run report's `facets`: what the crowd tried and got of vanilla, from the counters goal-pursuing bots leave.
//
//   goals:      per goal facet (story, survival, combat, ...): attempted { goal id: times taken up }, achieved
//               { goal label: bots that got there }, neverAttempted [goal ids no bot took up]
//   catalogue:  per catalogue facet (advancement, craft, smelt, kill, ...; azaleajs:goals/catalogue): total entries,
//               covered (entries a goal covers), achieved (entries the evidence shows done) and the first of them
//   evidence:   the server's own word: advancements done ({ id: bots }, `<archetype>.advancement.<id>`) and statistics
//               ({ 'crafted:stone_pickaxe': bots }, `<archetype>.stat.<type>.<key>`, asked for as each bot leaves); and
//               what goals saw done where the server keeps no record a client can read: a biome stood in, a structure
//               recognised, an animal bred or tamed, a trade made ({ 'biome:plains': times },
//               `<archetype>.evidence.<facet>.<entry>`)
//
// Written by the run's last step (azaleajs:run's after) when any bot pursued goals.
//   import { facetsSection } from 'azaleajs:facets';
//   const facets = await facetsSection(report.counters);   // an object of counters (name -> number)

import { loadGoals } from 'azaleajs:load';

const LISTED = 12;
// Which statistics show a catalogue facet done.
const STAT_FOR = { craft: ['crafted'], smelt: ['crafted'], kill: ['killed'] };

// The facets section from the run's counters, or null when no bot pursued goals.
export async function facetsSection(counters) {
  const names = Object.keys(counters);
  if (!names.some((name) => /\.goal\.[^.]+$/.test(name))) {
    return null;
  }
  const attempted = new Map();
  const achieved = new Map();
  const advancements = {};
  const stats = {};
  const seen = {};
  for (const name of names) {
    const value = counters[name];
    let match = /^[^.]+\.goal\.([^.]+)$/.exec(name);
    if (match) {
      attempted.set(match[1], (attempted.get(match[1]) ?? 0) + value);
      continue;
    }
    match = /^[^.]+\.goal-done\.(.+)$/.exec(name);
    if (match) {
      achieved.set(match[1], (achieved.get(match[1]) ?? 0) + value);
      continue;
    }
    match = /^[^.]+\.advancement\.(.+)$/.exec(name);
    if (match) {
      advancements[match[1]] = (advancements[match[1]] ?? 0) + value;
      continue;
    }
    match = /^[^.]+\.stat\.([^.]+)\.(.+)$/.exec(name);
    if (match) {
      const key = match[1] + ':' + match[2];
      stats[key] = (stats[key] ?? 0) + value;
      continue;
    }
    match = /^[^.]+\.evidence\.([^.]+)\.(.+)$/.exec(name);
    if (match) {
      const key = match[1] + ':' + match[2];
      seen[key] = (seen[key] ?? 0) + value;
    }
  }
  const known = await loadGoals();
  const goals = {};
  for (const Goal of known.values()) {
    const facet = Goal.facet ?? 'none';
    const entry = goals[facet] ?? (goals[facet] = { attempted: {}, achieved: {}, neverAttempted: [] });
    const times = attempted.get(Goal.id) ?? 0;
    if (times > 0) {
      entry.attempted[Goal.id] = times;
    } else {
      entry.neverAttempted.push(Goal.id);
    }
    for (const [label, bots] of achieved) {
      if (label === Goal.id || label.startsWith(Goal.id + ':')) {
        entry.achieved[label] = bots;
      }
    }
  }
  return { goals, catalogue: await catalogueFacets(known, advancements, stats, seen), evidence: { advancements, stats: topStats(stats), seen } };
}

// Per catalogue facet: total, covered by a goal, and achieved by the evidence.
async function catalogueFacets(known, advancements, stats, seen = {}) {
  let all;
  let covered;
  try {
    const { facets, coverage } = await import('azaleajs:goals/catalogue');
    all = await facets();
    covered = await coverage(known);
  } catch {
    // No game data (no server jar): the goals and evidence stand alone.
    return null;
  }
  const out = {};
  for (const [facet, entries] of all) {
    const done = [];
    for (const entry of entries) {
      const shown = facet === 'advancement' ? (advancements[entry] ?? 0) > 0 : (STAT_FOR[facet] ?? []).some((type) => (stats[type + ':' + entry] ?? 0) > 0);
      if (shown || (seen[facet + ':' + entry] ?? 0) > 0) {
        done.push(entry);
      }
    }
    out[facet] = {
      total: entries.length,
      covered: entries.filter((entry) => covered.has(facet + ':' + entry)).length,
      achieved: done.length,
      examples: done.slice(0, LISTED),
    };
  }
  return out;
}

// The statistics, the most widely held first, a bounded number of them.
function topStats(stats) {
  const out = {};
  for (const [key, bots] of Object.entries(stats).sort((a, b) => b[1] - a[1]).slice(0, 200)) {
    out[key] = bots;
  }
  return out;
}
