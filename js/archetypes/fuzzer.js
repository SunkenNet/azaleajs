// A player who fuzzes every command the server declares to it. It walks the declare_commands tree the server sent at
// join, fills each argument with values typed to its parser (number boundaries, NaN, unicode, MiniMessage and
// placeholder injection, huge strings, odd selectors) or with what tab completion offers there, and tab-completes
// fuzzed prefixes so the server's suggestion providers see odd input too. It reports answers a player should never
// see: "Command failed" or "Something went wrong" (an exception behind the command) and the run's chat checks.
// Commands that move the player away, and subcommands that wipe data, are skipped; `skip` adds more roots.
// `log` names a file that gets every path found, then one JSON line per command and tab completion with its answer.
import { appendFileSync, writeFileSync } from 'node:fs';
import { Archetype } from 'azaleajs:archetype';
import { sleep } from 'azaleajs:player';

const SKIPPED = new Set(['stop', 'restart', 'reload', 'kill', 'logout', 'quit', 'leave', 'server', 'hub', 'lobby', 'l',
  'rtp', 'spawn', 'home', 'warp', 'tpa', 'tpaccept', 'back', 'afk', 'menu', 'join', 'queue', 'play', 'tp', 'wild',
  'suicide', 'disconnect', 'transfer', 'send']);
const WIPING = new Set(['reset', 'wipe', 'purge', 'deleteall', 'resetall']);
const MAX_LINE = 256;
const MAX_PATHS = 4000;
const MAX_DEPTH = 10;
const FAILED_ANSWER = /Command failed|Something went wrong|internal error|An unexpected error/i;

const WORDS = ['0', '-1', 'null', 'undefined', 'NaN', 'nobody', 'a', 'A'.repeat(64), 'ä', 'é', '✖', '🙂', '​',
  '‮', 'x́́́', '<red>x', '!a.b!', '{0}', '%s', '${env:HOME}', '\\', "'", '"', '../..', '@a', '#',
  '__proto__', 'constructor', 'true', 'false', '1e309', '0x10', '00000000-0000-0000-0000-000000000000',
  'minecraft:stone', 'azaleajs:x', 'a:b:c', 'ab'.repeat(120)];
const GREEDY = ['hi', '<click:run_command:/op x>click</click>', '<lang:command.failed>', '<red>red', '{0} {1} %s',
  '!game.x.y!', '‮evil', 'a\nb', '§cred', '🙂'.repeat(100), 'x'.repeat(240), '<hover:show_text:"x">h</hover>',
  '<insert:x>i', '<score:@a:x>', '<selector:@e>', '<nbt:entity:@s:Pos>', '<transition:red:blue:2>', '<<<<<<', '</>'];
const INTEGERS = ['0', '-1', '1', '2147483647', '2147483648', '-2147483648', '-2147483649', '9223372036854775807',
  '9223372036854775808', '1.5', '1e3', '0x7f', '+1', '--1', '٣'];
const DOUBLES = ['0', '-0', 'NaN', 'Infinity', '-Infinity', '1e308', '1e309', '4.9e-324', '1e-400', '-1', '0.1', '1.',
  '.5', '1e', '1d', '0x1p3', '999999999999999999999'];
const ENTITIES = ['@s', '@p', '@a', '@r', '@e', '@e[limit=1]', '@a[distance=..5]', 'nobody', 'Notch',
  '00000000-0000-0000-0000-000000000000', 'ffffffff-ffff-ffff-ffff-ffffffffffff', '@'];
const BOOLEANS = ['true', 'false', 'yes', '1', 'TRUE'];

export class Fuzzer extends Archetype {

  static id = 'fuzzer';
  static description = 'fuzzes every declared command argument by parser type and through tab completion';
  static defaults = { skip: [], only: null, suggestChance: 0.35, tabEvery: 3, waitMillis: 1500, everyMillis: 700,
    log: null };

  async setup() {
    this.paths = [];
    this.next = 0;
    const tree = await this.waitForTree();
    if (!tree) {
      this.problem('no-command-tree', 'the server never sent its command tree');
      return;
    }
    this.nodes = tree.entries;
    this.skipped = new Set([...SKIPPED, ...this.options.skip]);
    this.walk(tree.rootIndex, [], 0, new Set());
    this.count('paths', this.paths.length);
    this.next = Math.floor(this.random() * Math.max(1, this.paths.length));
    if (this.options.log) {
      const described = [];
      for (const path of this.paths) {
        described.push(this.describe(path));
      }
      writeFileSync(this.options.log, '# ' + this.paths.length + ' paths\n' + described.join('\n') + '\n');
    }
  }

  async waitForTree() {
    for (let tries = 0; tries < 40; tries++) {
      if (this.player.commandTree) {
        return this.player.commandTree;
      }
      await sleep(250);
    }
    return null;
  }

  // Collects every chain of nodes from the root that ends at a node the server can run.
  walk(index, chain, depth, seen) {
    if (this.paths.length >= MAX_PATHS || depth > MAX_DEPTH) {
      return;
    }
    const node = this.nodes[index];
    let here = chain;
    if (depth > 0) {
      const name = node.name ?? '';
      if (depth === 1 && !this.wantsRoot(name)) {
        return;
      }
      if (depth > 1 && node.nodeType === 'literal' && WIPING.has(name)) {
        return;
      }
      here = chain.concat([index]);
      if (node.isExecutable) {
        this.paths.push(here);
      }
    }
    if (seen.has(index)) {
      return;
    }
    const nextSeen = new Set(seen);
    nextSeen.add(index);
    let children = node.children;
    if (node.redirectNode !== null && node.redirectNode !== undefined) {
      children = this.nodes[node.redirectNode].children;
    }
    for (const child of children) {
      this.walk(child, here, depth + 1, nextSeen);
    }
  }

  wantsRoot(name) {
    if (this.skipped.has(name) || name.includes(':') || name.startsWith('/')) {
      return false;
    }
    return !this.options.only || this.options.only.includes(name);
  }

  describe(path) {
    const parts = [];
    for (const index of path) {
      const node = this.nodes[index];
      if (node.nodeType === 'literal') {
        parts.push(node.name);
      } else {
        const suggested = node.suggestionsType ? '*' : '';
        parts.push('<' + node.name + ':' + node.parser + suggested + '>');
      }
    }
    return parts.join(' ');
  }

  async step() {
    if (this.paths.length === 0) {
      await this.pause(5000);
      return;
    }
    const path = this.paths[this.next % this.paths.length];
    this.next++;
    if (this.next % this.paths.length === 0) {
      this.count('rounds');
    }
    if (this.next % this.options.tabEvery === 0) {
      await this.fuzzTab(path);
    }
    const line = await this.lineFor(path);
    await this.runLine(line);
    await this.pause(this.options.everyMillis);
  }

  async runLine(line) {
    const answer = await this.act('run', () => this.player.commandAndListen(line, this.options.waitMillis));
    if (this.player.openedContainer) {
      this.count('opened-menu');
      this.player.closeContainer();
    }
    let text = '';
    if (answer) {
      text = answer.join(' | ');
    }
    if (FAILED_ANSWER.test(text)) {
      this.problem('command-failed', '/' + line + ' -> ' + text.slice(0, 200));
    }
    this.log({ at: new Date().toISOString(), line, answer });
  }

  async lineFor(path) {
    const words = [];
    for (const index of path) {
      const node = this.nodes[index];
      if (node.nodeType === 'literal') {
        words.push(node.name);
      } else {
        words.push(await this.valueFor(node, words));
      }
    }
    return words.join(' ').slice(0, MAX_LINE);
  }

  async valueFor(node, before) {
    const parser = String(node.parser ?? '');
    if (this.chance(this.options.suggestChance)) {
      const suggested = await this.suggest(before.join(' ') + ' ');
      if (suggested.length > 0) {
        return this.pick(suggested);
      }
    }
    if (parser.includes('integer') || parser.includes('long')) {
      return this.boundedNumber(node, INTEGERS);
    }
    if (parser.includes('double') || parser.includes('float')) {
      return this.boundedNumber(node, DOUBLES);
    }
    if (parser.includes('bool')) {
      return this.pick(BOOLEANS);
    }
    if (parser.includes('entity') || parser.includes('game_profile') || parser.includes('player')) {
      return this.pick([...ENTITIES, ...this.otherBots(), this.name]);
    }
    if (parser === 'brigadier:string') {
      if (node.stringKind === 'greedy_phrase') {
        return this.pick(GREEDY);
      }
      if (node.stringKind === 'quotable_phrase') {
        return this.pick(['"' + this.pick(GREEDY).replace(/"/g, '') + '"', '"unterminated', '""', this.pick(WORDS)]);
      }
    }
    return this.pick(WORDS);
  }

  // The parser's bounds and one past each, besides the usual edge values.
  boundedNumber(node, values) {
    const picks = values.slice();
    if (node.min !== null && node.min !== undefined) {
      picks.push(String(node.min), String(Number(node.min) - 1));
    }
    if (node.max !== null && node.max !== undefined) {
      picks.push(String(node.max), String(Number(node.max) + 1));
    }
    return this.pick(picks);
  }

  async suggest(prefix) {
    let suggestions;
    try {
      suggestions = await this.client.commandSuggestions('/' + prefix, 1500);
    } catch {
      return [];
    }
    const values = [];
    for (const text of suggestions) {
      if (text) {
        values.push(text);
      }
    }
    return values;
  }

  async fuzzTab(path) {
    const line = await this.lineFor(path);
    const cut = 1 + Math.floor(this.random() * line.length);
    const prefix = line.slice(0, cut);
    const started = Date.now();
    const values = await this.suggest(prefix);
    this.count('tab');
    this.report.time(this.id + '.tab', Date.now() - started);
    for (const value of values) {
      this.checkText('tab /' + prefix, value);
    }
    this.log({ tab: prefix, values: values.slice(0, 20) });
  }

  log(entry) {
    if (this.options.log) {
      appendFileSync(this.options.log, JSON.stringify(entry) + '\n');
    }
  }
}
