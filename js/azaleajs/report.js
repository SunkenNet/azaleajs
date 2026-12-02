// What a scenario run saw: counters and timings every bot adds to, and problems (failed checks, kicks, errors an
// archetype hit). A run passes when it has no problems the scenario does not allow.
//
// Two kinds:
// - `new Report(name)`: a report of its own, with its own counters, timings, problems and bots, that starts when it
//   is made. A script's own report and a Run's (run.report) are of this kind.
// - The run's report (`report` here, `this.report` in an archetype of a run, `report` in a scenario's after()) is the
//   process's, shared by every runtime: what one bot adds every other reads, and the command line writes and prints
//   it at the end. runReport(name) is a view of it under a scenario name.
// Both have the same API: count, time, problem, addBot, failures, toJson, write, summary, and startedAt, finishedAt,
// counters, timings, problems and bots.

import { native } from 'azaleajs:runtime';

const EXAMPLES_KEPT = 5;
// A Report whose writes go on to another (a Run's report: the run's own, and the process's for the command line).
const FORWARD = Symbol('forward');

export class Report {
  constructor(scenarioName) {
    this.scenario = scenarioName;
    this.startedAt = Date.now();
    this.finishedAt = 0;
    this.counters = new Map();
    this.timings = new Map();
    this.problems = new Map();
    this.bots = [];
  }

  count(name, amount = 1) {
    const now = this.counters.get(name) ?? 0;
    this.counters.set(name, now + amount);
    this[FORWARD]?.count(name, amount);
  }

  counter(name) {
    return this.counters.get(name) ?? 0;
  }

  time(name, millis) {
    let timing = this.timings.get(name);
    if (!timing) {
      timing = { count: 0, total: 0, max: 0, min: Number.MAX_SAFE_INTEGER };
      this.timings.set(name, timing);
    }
    timing.count++;
    timing.total += millis;
    timing.max = Math.max(timing.max, millis);
    timing.min = Math.min(timing.min, millis);
    this[FORWARD]?.time(name, millis);
  }

  // A problem keyed by kind (a check id, 'kick', 'join-failed', 'error'); the same kind keeps a few examples.
  problem(kind, bot, detail) {
    let entry = this.problems.get(kind);
    if (!entry) {
      entry = { count: 0, examples: [] };
      this.problems.set(kind, entry);
    }
    entry.count++;
    if (entry.examples.length < EXAMPLES_KEPT) {
      entry.examples.push({ bot, detail });
    }
    this[FORWARD]?.problem(kind, bot, detail);
  }

  addBot(summary) {
    this.bots.push(summary);
    this[FORWARD]?.addBot(summary);
  }

  failures(allow = []) {
    const failing = [];
    for (const [kind, entry] of this.problems) {
      if (!allow.includes(kind)) {
        failing.push({ kind, ...entry });
      }
    }
    return failing;
  }

  toJson(allow = []) {
    const counters = {};
    for (const [name, value] of this.counters) {
      counters[name] = value;
    }
    const timings = {};
    for (const [name, timing] of this.timings) {
      timings[name] = { count: timing.count, avgMillis: Math.round(timing.total / timing.count), minMillis: timing.min,
        maxMillis: timing.max };
    }
    const problems = {};
    for (const [kind, entry] of this.problems) {
      problems[kind] = entry;
    }
    return {
      scenario: this.scenario,
      startedAt: new Date(this.startedAt).toISOString(),
      seconds: Math.round((this.finishedAt - this.startedAt) / 1000),
      passed: this.failures(allow).length === 0,
      counters,
      timings,
      problems,
      bots: this.bots,
    };
  }

  // write(file, allow): the JSON, indented, with a newline at the end.
  write(file, allow = []) {
    native.writeFile(String(file), JSON.stringify(this.toJson(allow), null, 2) + '\n');
  }

  // summary(allow): the table a run prints at its end.
  summary(allow = []) {
    return summaryOf(this.toJson(allow), allow);
  }
}

// The process's report under a scenario name (see the top of this file).
class RunReport {
  constructor(scenarioName) {
    this.scenario = scenarioName;
  }

  count(name, amount = 1) {
    native.count(String(name), Number(amount));
  }

  counter(name) {
    return native.counter(String(name));
  }

  time(name, millis) {
    native.time(String(name), Number(millis));
  }

  problem(kind, bot, detail) {
    native.problem(String(kind), String(bot), String(detail));
  }

  addBot(summary) {
    native.addBot(JSON.stringify(summary));
  }

  // A key of its own in the written report (beside counters, timings, problems), replaced when set again: the run's
  // `facets` is one.
  section(name, value) {
    native.reportSection(String(name), JSON.stringify(value));
  }

  // toJson(allow): `allow` (the problem kinds that do not fail the run) decides `passed`; left out, the
  // run's own allow list does.
  toJson(allow) {
    const json = JSON.parse(native.report());
    if (Array.isArray(allow)) {
      json.passed = this.failures(allow, json).length === 0;
    }
    return json;
  }

  failures(allow = [], json = null) {
    const report = json ?? JSON.parse(native.report());
    const failing = [];
    for (const [kind, entry] of Object.entries(report.problems)) {
      if (!allow.includes(kind)) {
        failing.push({ kind, ...entry });
      }
    }
    return failing;
  }

  write(file, allow = []) {
    native.writeFile(String(file), JSON.stringify(this.toJson(allow), null, 2) + '\n');
  }

  summary(allow = []) {
    return summaryOf(this.toJson(allow), allow);
  }

  // The fields, read from the shared report: when it started and finished (milliseconds since the epoch), its
  // counters, timings and problems as Maps, and the bots' summaries.
  get startedAt() {
    return Date.parse(this.toJson().startedAt);
  }

  get finishedAt() {
    const json = this.toJson();
    return Date.parse(json.startedAt) + json.seconds * 1000;
  }

  get bots() {
    return this.toJson().bots;
  }

  get counters() {
    return new Map(Object.entries(this.toJson().counters));
  }

  get timings() {
    return new Map(Object.entries(this.toJson().timings));
  }

  get problems() {
    return new Map(Object.entries(this.toJson().problems));
  }
}

function summaryOf(json, allow) {
  const lines = [];
  lines.push('scenario ' + json.scenario + ': ' + (json.passed ? 'PASSED' : 'FAILED') + ' after ' + json.seconds + ' s');
  lines.push('');
  lines.push('  bot                archetype      joined  actions  errors  ended');
  for (const bot of json.bots) {
    lines.push('  ' + pad(bot.name, 18) + ' ' + pad(bot.archetype, 14) + ' ' + pad(bot.joined ? 'yes' : 'no', 7)
      + ' ' + pad(String(bot.actions), 8) + ' ' + pad(String(bot.errors), 7) + ' ' + bot.ended);
  }
  const names = Object.keys(json.counters).sort();
  if (names.length > 0) {
    lines.push('');
    lines.push('  counters');
    for (const name of names) {
      lines.push('    ' + pad(name, 32) + ' ' + json.counters[name]);
    }
  }
  const timed = Object.keys(json.timings).sort();
  if (timed.length > 0) {
    lines.push('');
    lines.push('  timings (avg / min / max ms)');
    for (const name of timed) {
      const timing = json.timings[name];
      lines.push('    ' + pad(name, 32) + ' ' + timing.avgMillis + ' / ' + timing.minMillis + ' / ' + timing.maxMillis
        + '  (' + timing.count + ')');
    }
  }
  const kinds = Object.keys(json.problems).sort();
  if (kinds.length > 0) {
    lines.push('');
    lines.push('  problems');
    for (const kind of kinds) {
      const entry = json.problems[kind];
      const allowed = allow.includes(kind) ? ' (allowed)' : '';
      lines.push('    ' + kind + ' x' + entry.count + allowed);
      for (const example of entry.examples) {
        lines.push('      ' + example.bot + ': ' + example.detail);
      }
    }
  }
  return lines.join('\n');
}

function pad(text, width) {
  const value = String(text);
  return value.length >= width ? value : value + ' '.repeat(width - value.length);
}

// The process's report under `scenarioName` (what a run's archetypes and its scenario's after() get).
export function runReport(scenarioName) {
  return new RunReport(scenarioName);
}

// A Report of its own whose every write also goes to the process's report: a Run's (run.report, read on its own,
// while the command line's report still has what the Run's bots did).
export function forwardingReport(scenarioName) {
  const own = new Report(scenarioName);
  own[FORWARD] = report;
  return own;
}

export const report = new RunReport('run');
