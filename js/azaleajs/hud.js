// What a player's HUD shows, as plain text, for the mc_hud tool: the sidebar, the tab list, the last title, subtitle
// and action bar, and the boss bars. The engine hands over scoreboards, titles, the action bar, teams and boss bars as
// events. Screenshots also request the styled scoreboard components.

import { textOf } from 'azaleajs:text';

const SIDEBAR_SLOT = 'sidebar';
const SIDEBAR_LINES = 15;
const HIDDEN_HOLDER_PREFIX = '#';

export class Hud {
  constructor() {
    this.objectives = new Map();
    this.displaySlots = new Map();
    this.title = null;
    this.subtitle = null;
    this.actionBar = null;
    this.header = '';
    this.footer = '';
    this.listed = null;
    this.orders = new Map();
  }

  // Called as soon as the client exists: a server sends its scoreboard while the player is still joining.
  attach(client) {
    client.on('setObjective', (data) => this.onObjective(data));
    client.on('setDisplayObjective', (data) => this.displaySlots.set(data.slot, data.name));
    client.on('setScore', (data) => this.onScore(data));
    client.on('resetScore', (data) => this.onResetScore(data));
    client.on('setTitleText', (data) => {
      this.title = seenNow(data.text);
    });
    client.on('setSubtitleText', (data) => {
      this.subtitle = seenNow(data.text);
    });
    client.on('setActionBarText', (data) => {
      this.actionBar = seenNow(data.text);
    });
    client.on('chat', (packet) => {
      if (packet.overlay) {
        this.actionBar = seenNow(packet.message);
      }
    });
    client.on('playerListReset', () => {
      this.header = '';
      this.footer = '';
      this.tabComponents = undefined;
      this.listed = new Set();
      this.orders.clear();
    });
    client.on('playerListOrder', (rows) => {
      for (const [uuid, order] of rows) this.orders.set(uuid, order);
    });
    client.on('playerListing', (rows) => {
      this.listed ??= new Set();
      for (const [uuid, listed, removed] of rows) {
        if (removed) this.orders.delete(uuid);
        if (listed) this.listed.add(uuid);
        else this.listed.delete(uuid);
      }
    });
    client.on('tabList', (data) => {
      this.tabComponents = { headerComponent: data.headerComponent, footerComponent: data.footerComponent };
      this.header = data.header;
      this.footer = data.footer;
    });
  }

  // A chat component (a string, a component object or tagged NBT) as plain text.
  text(value) {
    return textOf(value);
  }

  onObjective(data) {
    if (data.op === 'remove') {
      this.objectives.delete(data.name);
      return;
    }
    let objective = this.objectives.get(data.name);
    if (objective === undefined) {
      objective = { scores: new Map() };
      this.objectives.set(data.name, objective);
    }
    objective.title = data.title;
    objective.titleComponent = data.titleComponent;
    objective.numberFormat = numberFormat(data.numberFormat);
  }

  onScore(data) {
    const objective = this.objectives.get(data.objective);
    if (objective === undefined) {
      return;
    }
    objective.scores.set(data.owner, {
      holder: data.owner,
      value: data.value,
      display: data.display ?? null,
      displayComponent: data.displayComponent,
      numberFormat: numberFormat(data.numberFormat),
    });
  }

  // Without an objective name the holder's scores go from every objective.
  onResetScore(data) {
    if (data.objective) {
      const objective = this.objectives.get(data.objective);
      if (objective !== undefined) {
        objective.scores.delete(data.owner);
      }
      return;
    }
    for (const objective of this.objectives.values()) {
      objective.scores.delete(data.owner);
    }
  }

  view(client, styled = false) {
    return {
      sidebar: this.sidebar(client, styled),
      tabList: { header: this.header, footer: this.footer, players: tabListPlayers(client, this.listed, this.orders) },
      title: this.title,
      subtitle: this.subtitle,
      actionBar: this.actionBar,
      bossBars: bossBars(client),
    };
  }

  // The sidebar as the client draws it: the title, then at most 15 lines from the highest score down (equal scores by
  // holder name), holders starting with # left out.
  sidebar(client, styled = false) {
    const name = this.displaySlots.get(SIDEBAR_SLOT);
    const objective = this.objectives.get(name);
    if (objective === undefined) {
      return null;
    }
    const scores = [];
    for (const score of objective.scores.values()) {
      if (!score.holder.startsWith(HIDDEN_HOLDER_PREFIX)) {
        scores.push(score);
      }
    }
    scores.sort(highestScoreFirst);
    const lines = [];
    for (let index = 0; index < Math.min(scores.length, SIDEBAR_LINES); index++) {
      const score = scores[index];
      const row = { text: lineText(client, score), score: shownNumber(score, objective) };
      if (styled) row.component = score.displayComponent;
      lines.push(row);
    }
    const result = { objective: name, title: objective.title, lines };
    if (styled) result.titleComponent = objective.titleComponent;
    return result;
  }
}

function seenNow(text) {
  return { text, time: new Date().toISOString() };
}

// What a number format shows instead of the score: null for the score itself, '' for blank, the text for fixed.
function numberFormat(format) {
  if (!format) {
    return null;
  }
  if (format.type === 'blank') {
    return '';
  }
  if (format.type === 'fixed') {
    return format.text;
  }
  return null;
}

function highestScoreFirst(left, right) {
  if (left.value !== right.value) {
    return right.value - left.value;
  }
  return compareIgnoringCase(left.holder, right.holder);
}

function lineText(client, score) {
  if (score.display !== null) {
    return score.display;
  }
  return decoratedName(client, score.holder);
}

// The name with its team's prefix and suffix, as the client draws it.
function decoratedName(client, name) {
  for (const team of client.teams.values()) {
    if (team.members.has(name)) {
      return (team.prefix ?? '') + name + (team.suffix ?? '');
    }
  }
  return name;
}

function shownNumber(score, objective) {
  if (score.numberFormat !== null) {
    return score.numberFormat;
  }
  if (objective.numberFormat !== null) {
    return objective.numberFormat;
  }
  return String(score.value);
}

// Java sorts the full list before the 80-entry cut. A custom display name
// changes the lettering, never the profile name used to break ties.
function tabListPlayers(client, listed, orders) {
  const teams = new Map();
  for (const [key, team] of client.teams) {
    for (const member of team.members) teams.set(member, key);
  }
  const players = [];
  for (const [name, info] of client.tabList()) {
    if (listed && !listed.has(info.uuid)) continue;
    const team = teams.get(name) ?? '';
    const shown = info.displayName && info.displayName !== name ? info.displayName : decoratedName(client, name);
    players.push({ name, shown, team, order: orders.get(info.uuid) ?? 0, spectator: info.gameMode === 'spectator' });
  }
  players.sort((a, b) => b.order - a.order || Number(a.spectator) - Number(b.spectator)
    || (a.team < b.team ? -1 : a.team > b.team ? 1 : compareIgnoringCase(a.name, b.name)));
  return players.map(({ name, shown }) => ({ name, shown }));
}

function compareIgnoringCase(left, right) {
  const leftLower = left.toLowerCase();
  const rightLower = right.toLowerCase();
  if (leftLower < rightLower) {
    return -1;
  }
  if (leftLower > rightLower) {
    return 1;
  }
  return 0;
}

// progress runs from 0 to 1.
function bossBars(client) {
  const bars = [];
  for (const bar of client.bossBars.values()) {
    bars.push({ title: String(bar.title ?? ''), progress: bar.progress, colour: bar.color });
  }
  return bars;
}
