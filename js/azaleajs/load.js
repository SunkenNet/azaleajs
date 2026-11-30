// Finds archetypes and scenarios: the bundled ones (js/archetypes, js/scenarios), then each --scripts folder's
// archetypes/ and scenarios/ (every .mjs, .js and .ts file under them). A later one with the same id or name replaces
// an earlier one, so a scripts folder can override a premade archetype. An archetype is an exported class with a string static `id` and a `step` method; a scenario is a
// module whose default export has a `bots` array (named after the file: smoke.scenario.mjs and smoke.mjs are both
// "smoke").

import { native } from 'azaleajs:runtime';

export function isArchetype(value) {
  return typeof value === 'function' && typeof value.id === 'string' && value.prototype
    && typeof value.prototype.step === 'function';
}

export function isScenario(value) {
  return value !== null && typeof value === 'object' && Array.isArray(value.bots);
}

const MODULE_FILE = /\.(mjs|js|ts|mts)$/;

function moduleFiles(folder) {
  const files = [];
  const entries = JSON.parse(native.listDir(folder)).sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
  for (const entry of entries) {
    if (entry.name === 'node_modules' || entry.name.startsWith('.')) {
      continue;
    }
    const path = folder + '/' + entry.name;
    if (entry.dir) {
      files.push(...moduleFiles(path));
    } else if (MODULE_FILE.test(entry.name) && !entry.name.endsWith('.d.ts')) {
      files.push(path);
    }
  }
  return files;
}

function scenarioName(file) {
  const base = file.slice(file.lastIndexOf('/') + 1);
  return base.replace(MODULE_FILE, '').replace(/\.scenario$/, '');
}

async function addModule(specifier, archetypes, scenarios, source) {
  const exports = await import(specifier);
  for (const key of Object.keys(exports)) {
    const value = exports[key];
    if (isArchetype(value)) {
      archetypes.set(value.id, value);
      sources.set('archetype:' + value.id, source);
    } else if (key === 'default' && isScenario(value)) {
      const name = value.name ?? scenarioName(specifier);
      scenarios.set(name, { ...value, name, file: specifier });
      sources.set('scenario:' + name, source);
    }
  }
}

const sources = new Map();

// Where each archetype and scenario came from: 'bundled' or 'scripts'.
export function sourceOf(kind, name) {
  return sources.get(kind + ':' + name) ?? 'bundled';
}

let cached = null;

export async function loadBots() {
  if (cached !== null) {
    return cached;
  }
  const archetypes = new Map();
  const scenarios = new Map();
  for (const path of JSON.parse(native.bundled('archetypes'))) {
    await addModule('azaleajs:' + path, archetypes, scenarios, 'bundled');
  }
  for (const path of JSON.parse(native.bundled('scenarios'))) {
    await addModule('azaleajs:' + path, archetypes, scenarios, 'bundled');
  }
  for (const dir of JSON.parse(native.scriptDirs())) {
    for (const sub of ['archetypes', 'scenarios']) {
      for (const file of moduleFiles(dir.replace(/\/+$/, '') + '/' + sub)) {
        await addModule(file, archetypes, scenarios, 'scripts');
      }
    }
  }
  cached = { archetypes, scenarios };
  return cached;
}

// Forgets what was loaded, so edited scripts are imported again (QuickJS caches modules by name, so a changed file
// is picked up under a fresh name: see `freshSpecifier`).
export function forget() {
  cached = null;
  sources.clear();
}
