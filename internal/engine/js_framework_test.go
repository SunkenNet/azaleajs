package engine

import (
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"azaleajs/internal/js"
	"azaleajs/internal/js/jsonv"
)

// The Rust build's azaleajs-js tests/framework.rs that need the engine's game data (the fake client reads block states
// from the registry) or connect to a local socket; the rest are in internal/js.

func frameworkHost(t *testing.T) *js.Host {
	t.Helper()
	e := StartSimulated()
	t.Cleanup(e.Close)
	return startJSHost(t, e, "framework")
}

func frameworkSame(t *testing.T, got jsonv.Value, want string, what string) {
	t.Helper()
	if !minerJSONEqual(t, got, want) {
		t.Errorf("%s: got %s, want %s", what, jsonv.Marshal(got), want)
	}
}

func frameworkNumber(t *testing.T, value jsonv.Value, what string) float64 {
	t.Helper()
	number, ok := jsonv.AsF64(value)
	if !ok {
		t.Fatalf("%s: not a number: %s", what, jsonv.Marshal(value))
	}
	return number
}

func evalFakes(t *testing.T, host *js.Host, code string) jsonv.Value {
	t.Helper()
	return evalJS(t, host, frameworkFakes+"\n"+code)
}

func evalFakeClient(t *testing.T, host *js.Host, code string) jsonv.Value {
	t.Helper()
	return evalJS(t, host, frameworkFakes+"\n"+frameworkFakeClient+"\n"+code)
}

// frameworkFakes is a fake run and player for driving one archetype without a server: the player records the verbs
// it is asked for.
const frameworkFakes = `
const { Vec3 } = await import('azaleajs:vec3');
const { EventEmitter } = await import('azaleajs:events');
const sleepFor = (millis) => new Promise((resolve) => setTimeout(resolve, millis));
function fakeRun(options = {}, extra = {}) {
  const problems = [];
  const counters = {};
  return Object.assign({
    options, problems, counters, stopping: false, botNames: ['me'], checkText() {},
    report: { count: (name, amount = 1) => { counters[name] = (counters[name] ?? 0) + amount; }, time() {}, problem: (kind, bot, detail) => problems.push([kind, detail]) },
  }, extra);
}
function fakeEntity(name, x, z, extra = {}) {
  return Object.assign({ username: name, kind: 'player', category: 'player', alive: true, position: new Vec3(x, 64, z) }, extra);
}
function fakePlayer(extra = {}) {
  const calls = [];
  return Object.assign(new EventEmitter(), {
    name: 'me', alive: true, calls, here: new Vec3(0, 64, 0),
    senses: { perceive: () => ({ threat: null, attacker: null, mention: null, friends: [], healthFraction: 1, hostiles: [] }), configure() {}, mention: null },
    position() { return this.here.clone(); },
    distanceTo(point) { return this.here.distanceTo(new Vec3(point.x, point.y, point.z)); },
    stop() { calls.push(['stop']); },
    say(text) { calls.push(['say', text]); },
    command(text) { calls.push(['command', text]); },
    async gotoXZ(x, z, range, timeout) { calls.push(['gotoXZ', x, z, range, timeout]); return 'arrived'; },
    async goto(point, range, timeout) { calls.push(['goto', point.x, point.y, point.z, range, timeout]); return 'arrived'; },
    async walkStraight(yRot, millis) { calls.push(['walkStraight', millis]); await sleepFor(5); return 1; },
    follow(entity) { calls.push(['follow', entity.username]); },
    nearestPlayer() { return null; },
    nearestHostile() { return null; },
    nearestEntity() { return null; },
    nearestNamed() { return null; },
    async equip() { return false; },
  }, extra);
}
`

// frameworkFakeClient is a fake azalea client for the tick-paced routines (azaleajs:routines): it records the keys,
// looks and routes, and reads blocks from world(x, y, z) (a block name) through the stateIds op.
const frameworkFakeClient = `
const { registry } = await import('azaleajs:registry');
function fakeClient(world = () => 'air', extra = {}) {
  const calls = [];
  const direction = { yRot: 0, xRot: 0 };
  const id = (name) => registry().block(name).defaultState;
  return Object.assign({
    calls, physicsNow: { inWater: false, inLava: false, horizontalCollision: false, onGround: true },
    direction: () => ({ ...direction }),
    setDirection(yRot, xRot) { direction.yRot = yRot; direction.xRot = xRot; calls.push(['look', Math.round(yRot), Math.round(xRot)]); },
    physics() { return this.physicsNow; },
    stopMoving() { calls.push(['stop']); },
    walk(to) { calls.push(['walk', to]); },
    sprint(to) { calls.push(['sprint', to]); },
    setJumping(jumping) { calls.push(['jump', jumping]); },
    gameMode: () => 'survival',
    eyePosition() { return null; },
    startGoto(goal) { calls.push(['startGoto', goal.toJson()]); },
    pathfinderState: () => ({ hasGoal: true }),
    stopPathfinding() { calls.push(['stopPathfinding']); },
    async lookAt() {},
    async goto(goal) { calls.push(['goto', goal.toJson()]); return { reached: true }; },
    on() {}, off() {},
    _op(name, args) {
      if (name !== 'stateIds') throw new Error('no op ' + name);
      const out = [];
      for (let y = args.y0; y <= args.y1; y++) for (let z = args.z0; z <= args.z1; z++) for (let x = args.x0; x <= args.x1; x++) out.push(id(world(x, y, z)));
      return out;
    },
  }, extra);
}
`

const sensesScript = `
        const { Senses } = await import('azaleajs:senses');
        const { EventEmitter } = await import('azaleajs:events');
        const { Vec3 } = await import('azaleajs:vec3');
        const { ItemStack } = await import('azaleajs:item');
        const entity = (id, kind, category, x, z, extra = {}) => ({ id, kind, category, position: new Vec3(x, 64, z), height: 1.8, username: null, ...extra });
        const entities = new Map();
        const add = (...list) => { for (const e of list) entities.set(e.id, e); };
        add(
          entity(10, 'zombie', 'hostile', 0.5, 6),                      // ahead: seen
          entity(11, 'skeleton', 'hostile', 0.5, -10),                  // behind, far: not seen
          entity(12, 'spider', 'hostile', 0.5, -3),                     // behind, within feelRange: felt
          entity(13, 'husk', 'hostile', 0.5, 20),                       // ahead, behind a wall
          entity(14, 'zombie', 'hostile', 0.5, 60),                     // beyond sightRange
          entity(20, 'player', 'player', 3, 8, { username: 'friend' }),
          entity(21, 'player', 'player', -3, 12, { username: 'griefer' }),
          entity(22, 'villager', 'passive', 1, 9),
          entity(23, 'item', 'object', -1, 5),
          entity(24, 'cow', 'animal', 2, 7),
        );
        const blocked = new Set([13]);
        const client = Object.assign(new EventEmitter(), {
          entityId: () => 1,
          entity: (id) => entities.get(id) ?? null,
          position: () => new Vec3(0.5, 64, 0.5),
          viewVector: () => new Vec3(0, 0, 1),
          health: () => 20,
          hunger: () => ({ food: 15 }),
          airSupply: () => 280,
          physics: () => ({ inWater: true }),
          time: { dayTime: 1000 },
          inventory: () => ({ playerItems: () => [new ItemStack('stone', 3), new ItemStack('bread', 2)] }),
          world: () => ({ raycast: () => null }),
          // The engine's line-of-sight check: a wall hides the blocked entities.
          _op: (name, args) => args.targets.map((target) => ![...blocked].some((id) => {
            const at = entities.get(id)?.position;
            return at && Math.abs(at.x - target.x) < 0.01 && Math.abs(at.z - target.z) < 0.01;
          })),
        });
        const player = { name: 'sim_bot', entities: () => [...entities.values()] };
        const senses = new Senses(player);
        senses.attach(client);
        const names = (list) => list.map((memory) => memory.name).sort();
        const summary = (p) => ({
          seen: p.seen.map((m) => m.id).sort((a, b) => a - b), hostiles: names(p.hostiles), friends: names(p.friends),
          strangers: names(p.strangers), npcs: names(p.npcs), drops: names(p.drops),
          threats: p.threats.map((m) => [m.name, m.danger]), threat: p.threat?.name ?? null,
          threatDistance: Number.isFinite(p.threatDistance) ? Math.round(p.threatDistance * 100) / 100 : null,
          attacker: p.attacker?.name ?? null, hurtRecently: p.hurtRecently,
          disturbance: p.disturbance ? { kind: p.disturbance.kind, source: p.disturbance.source } : null,
          mention: p.mention?.speaker ?? null,
        });
        const friends = new Set(['friend']);
        const out = {};
        const first = senses.perceive(friends);
        out.first = summary(first);
        out.body = { health: first.health, healthFraction: first.healthFraction, food: first.food, air: first.air, inWater: first.inWater, isDay: first.isDay, foodItem: first.foodItem?.kind ?? null };

        // Pain: a hit from a player makes it the attacker, the worst threat, and a disturbance where it stood.
        client.emit('damageEvent', { id: 2, sourceId: 21 });            // someone else was hurt: ignored
        out.otherHurt = summary(senses.perceive(friends)).attacker;
        client.emit('damageEvent', { id: 1, sourceId: 21 });
        out.hurt = summary(senses.perceive(friends));
        // A health drop with no damage event (a fall) still hurts.
        senses.hurtAt = 0;
        client.emit('setHealth', { health: 20 });
        out.noDrop = senses.perceive(friends).hurtRecently;
        client.emit('setHealth', { health: 15 });
        out.fell = senses.perceive(friends).hurtRecently;

        // Hearing: a sound worth a look; ambient sounds, ones too near (felt) or too far are not.
        senses.disturbances = [];
        client.emit('sound', { name: 'ambient.cave', position: { x: 10, y: 64, z: 0 }, volume: 1 });
        client.emit('sound', { name: 'block.chest.open', position: { x: 2, y: 64, z: 1 }, volume: 1 });
        client.emit('sound', { name: 'block.chest.open', position: { x: 90, y: 64, z: 0 }, volume: 1 });
        out.quiet = senses.disturbances.length;
        client.emit('sound', { name: 'block.chest.open', position: { x: 12, y: 64, z: 0 }, volume: 1 });
        out.sound = summary(senses.perceive(friends)).disturbance;
        await new Promise((resolve) => setTimeout(resolve, 5));
        // A player's arm swing nearby is heard; a mob's is not.
        client.emit('animate', { id: 24 });
        client.emit('animate', { id: 20 });
        out.swing = summary(senses.perceive(friends)).disturbance;
        senses.dismiss(senses.perceive(friends).disturbance);
        out.afterDismiss = summary(senses.perceive(friends)).disturbance;

        // Chat: a line another player said with the bot's name in it; not its own, not a system line.
        senses.onMessage('<sim_bot> I am sim_bot');
        senses.onMessage('sim_bot joined the game');
        out.noMention = summary(senses.perceive(friends)).mention;
        senses.onMessage('<alex> hey sim_bot, over here');
        out.mention = summary(senses.perceive(friends)).mention;

        // Gone: a removed entity is no threat any more.
        client.emit('removeEntities', { ids: [10, 12] });
        entities.delete(10);
        entities.delete(12);
        out.gone = summary(senses.perceive(friends)).threats;

        // Memory fades: what is no longer seen is forgotten after memoryMillis.
        senses.configure({ memoryMillis: 30, grudgeMillis: 30 });
        entities.delete(20);
        entities.delete(21);
        await new Promise((resolve) => setTimeout(resolve, 80));
        out.faded = summary(senses.perceive(friends));
        // Night, and death forgets everything.
        client.time.dayTime = 14000;
        out.night = senses.perceive(friends).isDay;
        client.emit('death');
        out.dead = { memory: senses.memory.size, disturbances: senses.disturbances.length, attacker: senses.lastAttackerId };
        return out;
`

// What the Senses report from the client's events: sight, pain, sound, chat and the body (whose food item the item
// registry names).
func TestFrameworkSensesReportSightPainSoundChatAndBody(t *testing.T) {
	host := frameworkHost(t)
	result := evalJS(t, host, sensesScript)
	first := jsonv.Get(result, "first")
	// Sight: ahead in range and in the clear; behind only within feelRange; not through walls or beyond 48 blocks.
	frameworkSame(t, jsonv.Get(first, "seen"), "[10,12,20,21,22,23,24]", "seen")
	frameworkSame(t, jsonv.Get(first, "hostiles"), `["spider","zombie"]`, "hostiles")
	frameworkSame(t, jsonv.Get(first, "friends"), `["friend"]`, "friends")
	frameworkSame(t, jsonv.Get(first, "strangers"), `["griefer"]`, "strangers")
	frameworkSame(t, jsonv.Get(first, "npcs"), `["villager"]`, "npcs")
	frameworkSame(t, jsonv.Get(first, "drops"), `["item"]`, "drops")
	frameworkSame(t, jsonv.Get(first, "threats"), `[["spider",0.5],["zombie",0.5]]`, "hostiles are threats, nearest first")
	frameworkSame(t, jsonv.Get(first, "threat"), `"spider"`, "threat")
	frameworkSame(t, jsonv.Get(first, "threatDistance"), "3.5", "threatDistance")
	frameworkSame(t, jsonv.Get(first, "attacker"), "null", "attacker")
	frameworkSame(t, jsonv.Get(first, "hurtRecently"), "false", "hurtRecently")
	frameworkSame(t, jsonv.Get(result, "body"),
		`{"health":20,"healthFraction":1,"food":15,"air":280,"inWater":true,"isDay":true,"foodItem":"bread"}`, "body")

	frameworkSame(t, jsonv.Get(result, "otherHurt"), "null", "someone else hurt")
	hurt := jsonv.Get(result, "hurt")
	frameworkSame(t, jsonv.Get(hurt, "attacker"), `"griefer"`, "attacker")
	frameworkSame(t, jsonv.Get(hurt, "threat"), `"griefer"`, "whoever hurt it is the worst threat, however far")
	frameworkSame(t, jsonv.At(jsonv.Get(hurt, "threats"), 0), `["griefer",1]`, "the worst threat")
	frameworkSame(t, jsonv.Get(hurt, "hurtRecently"), "true", "hurtRecently")
	frameworkSame(t, jsonv.Get(hurt, "disturbance"), `{"kind":"hurt","source":"griefer"}`, "disturbance")
	frameworkSame(t, jsonv.Get(result, "noDrop"), "false", "noDrop")
	frameworkSame(t, jsonv.Get(result, "fell"), "true", "fell")

	frameworkSame(t, jsonv.Get(result, "quiet"), "0", "ambient, felt and far sounds are not disturbances")
	frameworkSame(t, jsonv.Get(result, "sound"), `{"kind":"sound","source":"block.chest.open"}`, "sound")
	frameworkSame(t, jsonv.Get(result, "swing"), `{"kind":"swing","source":"friend"}`, "swing")
	frameworkSame(t, jsonv.Get(result, "afterDismiss"), `{"kind":"sound","source":"block.chest.open"}`,
		"a checked disturbance gives way to the next freshest")

	frameworkSame(t, jsonv.Get(result, "noMention"), "null", "noMention")
	frameworkSame(t, jsonv.Get(result, "mention"), `"alex"`, "mention")

	threats, _ := jsonv.AsArray(jsonv.Get(result, "gone"))
	var gone []string
	for _, threat := range threats {
		name, _ := jsonv.AsString(jsonv.At(threat, 0))
		gone = append(gone, name)
	}
	if !slices.Equal(gone, []string{"griefer"}) {
		t.Error("removed hostiles are no threat:", jsonv.Marshal(jsonv.Get(result, "gone")))
	}
	faded := jsonv.Get(result, "faded")
	frameworkSame(t, jsonv.Get(faded, "threats"), "[]", "faded threats")
	frameworkSame(t, jsonv.Get(faded, "attacker"), "null", "the grudge ran out")
	frameworkSame(t, jsonv.Get(faded, "seen"), "[22,23,24]", "faded seen")
	frameworkSame(t, jsonv.Get(result, "night"), "false", "night")
	frameworkSame(t, jsonv.Get(result, "dead"), `{"memory":0,"disturbances":0,"attacker":null}`, "dead")
}

const loadFlavourScript = `
        const routines = await import('azaleajs:routines');
        const { Wanderer } = await import('azaleajs:archetypes/wanderer');
        const { Idle } = await import('azaleajs:archetypes/idle');
        const { Chatter } = await import('azaleajs:archetypes/chatter');
        const { Miner } = await import('azaleajs:archetypes/miner');
        const { Lumberjack } = await import('azaleajs:archetypes/lumberjack');
        const { Builder } = await import('azaleajs:archetypes/builder');
        const { Crowd } = await import('azaleajs:archetypes/crowd');
        const { Follower } = await import('azaleajs:archetypes/follower');
        const run = await import('azaleajs:run');
        const { native } = await import('azaleajs:runtime');
        const fixed = (value) => () => value;
        const make = (Class, options, load, client, extra = {}) =>
          new Class(fakePlayer({ client, ...extra }), fakeRun(options, { load, random: fixed(0.2) }));
        const out = {};

        // The wanderer: random 0.2 draws a heading of -108 held 72 ticks and a stand of 32 ticks after its first tick,
        // sprinting (0.2 < sprintiness 0.22) but for its last 20; at tick 104 the next.
        const wanderClient = fakeClient();
        const wanderer = make(Wanderer, {}, true, wanderClient);
        out.wanderStyle = [wanderer.options.style, make(Wanderer, {}, false, fakeClient()).options.style];
        await routines.wanderTicks(wanderer, 110);
        const keys = wanderClient.calls.filter((c) => ['stop', 'walk', 'sprint'].includes(c[0])).map((c) => c[0]);
        out.wanderKeys = keys.filter((key, index) => index === 0 || keys[index - 1] !== key);
        out.wanderYaw = Math.round(wanderClient.direction().yRot);
        out.wanderRoutes = wanderClient.calls.filter((c) => c[0] === 'goto' || c[0] === 'startGoto').length;
        wanderClient.physicsNow = { ...wanderClient.physicsNow, horizontalCollision: true };
        wanderer.mind.pauseTicks = 0;
        wanderClient.calls.length = 0;
        await routines.wanderTicks(wanderer, 6);
        out.wanderJumps = wanderClient.calls.some((c) => c[0] === 'jump' && c[1] === true);

        // idle: glances round in a load run (one tick in 80), never otherwise.
        const looks = async (load) => {
          const client = fakeClient();
          const idle = make(Idle, {}, load, client);
          await routines.idleTicks(idle, 60, { look: idle.options.lookRound });
          return client.calls.filter((c) => c[0] === 'look').length;
        };
        out.idleLooks = [await looks(true), await looks(false)];

        // The chatter: nothing on its first tick, then on its clock; chatterEvery 0 never; no answer to a mention.
        const chatter = (options, load) => {
          const player = fakePlayer({ client: fakeClient() });
          player.senses.mention = { at: Date.now(), text: 'me?', speaker: 'alex', answered: false };
          return [player, new Chatter(player, fakeRun({ everyMillis: 20, ...options }, { load }))];
        };
        const [talker, loadChatter] = chatter({}, true);
        loadChatter.chatTick();
        out.firstTick = talker.calls.length;
        for (const until = Date.now() + 400; Date.now() < until;) { loadChatter.chatTick(); await sleepFor(5); }
        out.talked = talker.calls.length;
        out.answered = talker.calls.some((c) => c[1] === 'yes?');
        const [mute, muteChatter] = chatter({ chatterEvery: 0, everyMillis: 0 }, true);
        for (const until = Date.now() + 300; Date.now() < until;) { muteChatter.chatTick(); await sleepFor(5); }
        out.mute = mute.calls.length;
        const [plainTalker, plainChatter] = chatter({ everyMillis: 1 }, false);
        await plainChatter.step();
        out.plainAnswers = plainTalker.calls[0];

        // Caps: a load-run miner and lumberjack have none.
        const miner = make(Miner, {}, true, fakeClient());
        await miner.setup();
        miner.broken = 1000;
        const lumberjack = make(Lumberjack, {}, true, fakeClient());
        await lumberjack.setup();
        lumberjack.felled = 1000;
        const plainMiner = make(Miner, {}, false, fakeClient());
        out.caps = { miner: [miner.options.rules, miner.options.maxBlocks, miner.done], lumberjack: [lumberjack.options.rules, lumberjack.options.maxLogs, lumberjack.done], plain: [plainMiner.options.rules, plainMiner.options.maxBlocks] };

        // findDig on a stone floor at 63 (the bot stands at 0,64,0): coal ore at 2,63,0 (too slow by hand), dirt at
        // 0,63,3, an oak log at -2,64,0.
        const world = (x, y, z) => {
          if (x === -2 && y === 64 && z === 0) return 'oak_log';
          if (y > 63) return 'air';
          if (x === 2 && y === 63 && z === 0) return 'coal_ore';
          if (x === 0 && y === 63 && z === 3) return 'dirt';
          return 'stone';
        };
        const digger = make(Miner, {}, true, fakeClient(world), { here: new Vec3(0.5, 64, 0.5) });
        const creativeDigger = make(Miner, {}, true, fakeClient(world, { gameMode: () => 'creative' }), { here: new Vec3(0.5, 64, 0.5) });
        const at = (position) => (position ? [position.x, position.y, position.z] : null);
        out.dig = { any: at(routines.findDig(digger, 4, 'any')), creative: at(routines.findDig(creativeDigger, 4, 'any')),
          log: at(routines.findDig(digger, 12, 'log')), ground: at(routines.findDig(digger, 5, 'ground')) };

        // findPlace: a site at 0,64,0 on that floor, the bot 5 blocks east: the lowest course, nearest the middle, in reach.
        const placer = make(Builder, {}, true, fakeClient(world, { eyePosition: () => new Vec3(5.5, 65.62, 0.5) }), { here: new Vec3(5.5, 64, 0.5) });
        const place = routines.findPlace(placer, new Vec3(0, 64, 0));
        out.place = { target: at(place.target), against: at(place.against), face: place.face };
        const near = make(Builder, {}, true, fakeClient(world, { eyePosition: () => new Vec3(0.5, 65.62, 2.5) }), { here: new Vec3(0.5, 64, 2.5) });
        out.nearPick = at(routines.findPlace(near, new Vec3(0, 64, 0)).target);
        out.builderRules = [placer.options.rules, make(Builder, {}, false, fakeClient()).options.rules];
        let dug = 0;
        placer.player.dig = async () => { dug++; return true; };
        placer.placed = [new Vec3(1, 64, 1)];
        await placer.teardown();
        out.builderLeavesItStanding = dug;

        // The follower's leader: the nearest earlier bot of its thread in play that leads.
        const bot = (name, archetypeId, alive = true) => ({ name, archetypeId, player: { alive } });
        const me = bot('me', 'follower');
        run.bots.push(bot('a', 'wanderer'), bot('b', 'idle'), bot('c', 'miner', false), bot('d', 'follower'), me);
        out.leader = run.threadLeader(me)?.name ?? null;
        const late = bot('late', 'follower');
        for (let index = 0; index < 32; index++) run.bots.push(bot('i' + index, 'afk'));
        run.bots.push(late);
        out.tooFar = run.threadLeader(late);
        const followClient = fakeClient();
        const follower = make(Follower, {}, true, followClient);
        await follower.followTask({ name: 'a', player: { alive: true, position: () => new Vec3(10.5, 64, 0.5) } }, 6);
        out.followRoute = followClient.calls.find((c) => c[0] === 'startGoto')?.[1] ?? null;

        // The crowd's rally: where the process's first bot stood (run.js offers every bot's), not its own position.
        native.kvSet('crowd.rally', JSON.stringify({ x: 100, y: 64, z: -5 }));
        const crowd = make(Crowd, {}, true, fakeClient(), { here: new Vec3(7, 70, 7), sharedSetIfAbsent: (key, value) => JSON.parse(native.kvSetIfAbsent(key, JSON.stringify(value))) });
        await crowd.setup();
        out.rally = crowd.rally;
        return out;
`

// The archetypes' load flavour (their loadDefaults): the wanderer on the keys (no routes), idle glancing round, the
// chatter on its own clock (not at once, no answers, silent with chatterEvery 0), the miner and lumberjack with no cap
// and findDig's choice, the builder's site (a ring and a pillar, left standing), the follower's leader on its own
// thread, and the crowd's rally from the process's first bot.
func TestFrameworkLoadFlavourArchetypes(t *testing.T) {
	host := frameworkHost(t)
	result := evalFakeClient(t, host, loadFlavourScript)
	all := jsonv.Marshal(result)
	frameworkSame(t, jsonv.Get(result, "wanderStyle"), `["load",null]`, "wanderStyle")
	frameworkSame(t, jsonv.Get(result, "wanderKeys"), `["sprint","stop","sprint","walk","sprint","stop"]`,
		"a tick, the stand, a sprint, its last second walked, the next heading, the keys let go")
	frameworkSame(t, jsonv.Get(result, "wanderYaw"), "-108", "wanderYaw")
	frameworkSame(t, jsonv.Get(result, "wanderRoutes"), "0", "a load-run wanderer uses no routes")
	frameworkSame(t, jsonv.Get(result, "wanderJumps"), "true", "it jumps what blocks it")
	looks := jsonv.Get(result, "idleLooks")
	if frameworkNumber(t, jsonv.At(looks, 0), "idleLooks") <= 0 || frameworkNumber(t, jsonv.At(looks, 1), "idleLooks") != 0 {
		t.Error(all)
	}
	frameworkSame(t, jsonv.Get(result, "firstTick"), "0", "a load-run chatter does not talk on its first tick")
	if frameworkNumber(t, jsonv.Get(result, "talked"), "talked") < 5 {
		t.Error(all)
	}
	frameworkSame(t, jsonv.Get(result, "answered"), "false", "a load-run chatter answers no mention")
	frameworkSame(t, jsonv.Get(result, "mute"), "0", "chatterEvery 0 never talks")
	frameworkSame(t, jsonv.Get(result, "plainAnswers"), `["say","yes?"]`, "a plain chatter answers its name first")
	frameworkSame(t, jsonv.Get(result, "caps"),
		`{"miner":["load",0,false],"lumberjack":["load",0,false],"plain":[null,32]}`, "caps")
	frameworkSame(t, jsonv.Path(result, "dig", "any"), "[0,63,3]", "ground before stone, the ore too slow by hand")
	frameworkSame(t, jsonv.Path(result, "dig", "creative"), "[2,63,0]", "in creative the ore comes first")
	frameworkSame(t, jsonv.Path(result, "dig", "log"), "[-2,64,0]", "log")
	frameworkSame(t, jsonv.Path(result, "dig", "ground"), "[0,63,3]", "quick ground only")
	frameworkSame(t, jsonv.Get(result, "place"), `{"target":[2,64,0],"against":[2,63,0],"face":"up"}`, "place")
	frameworkSame(t, jsonv.Get(result, "nearPick"), "[0,64,0]",
		"the pillar in the middle first when it is in reach (the ring next to it is left open)")
	frameworkSame(t, jsonv.Get(result, "builderRules"), `["load",null]`, "builderRules")
	frameworkSame(t, jsonv.Get(result, "builderLeavesItStanding"), "0", "builderLeavesItStanding")
	frameworkSame(t, jsonv.Get(result, "leader"), `"a"`, "leader")
	frameworkSame(t, jsonv.Get(result, "tooFar"), "null", "only the 32 before it on its thread")
	frameworkSame(t, jsonv.Path(result, "followRoute", "range"), "3.0",
		"within 2.5 blocks (+ 0.5 in the goal's range)")
	frameworkSame(t, jsonv.Path(result, "followRoute", "x"), "10.5", "followRoute x")
	frameworkSame(t, jsonv.Get(result, "rally"), `{"x":100,"y":64,"z":-5}`, "rally")
}

const drifterScript = `
        const { Drifter, hashedHome } = await import('azaleajs:archetypes/drifter');
        const { Roam } = await import('azaleajs:archetypes/roam');
        const { Autonomous } = await import('azaleajs:goap');
        const { SquadMember } = await import('azaleajs:archetypes/squad');
        const out = {};
        const bread = { kind: 'bread', count: 4, food: 5 };
        const surviving = (options, { food = 10, night = false, random = Math.random } = {}) => {
          const client = fakeClient(() => 'stone', {
            time: { dayTime: night ? 18000 : 1000, gameTime: 0 },
            inventory: () => ({ slots: Object.assign(new Array(46).fill(null), { 38: bread }) }),
            selectedHotbarSlot: () => 0,
            setSelectedHotbarSlot(slot) { this.calls.push(['slot', slot]); },
          });
          const op = client._op.bind(client);
          client._op = (name, args) => {
            if (name === 'playerAction') { client.calls.push(['dig', args.action]); return { seq: 1 }; }
            if (name === 'rawUseItem') { client.calls.push(['use']); return { seq: 1 }; }
            return op(name, args);
          };
          const player = fakePlayer({ client, food: () => food, groundNear: () => null });
          return new Drifter(player, fakeRun(options, { random }));
        };
        // One roll a tick: about 5% of 4000 ticks break a block (START and FINISH), about 2% eat when hungry.
        const ticking = surviving({});
        for (let index = 0; index < 4000; index++) ticking.tick();
        out.mines = ticking.client.calls.filter((c) => c[0] === 'dig' && c[1] === 'start').length;
        out.eats = ticking.client.calls.filter((c) => c[0] === 'use').length;
        out.ateFromHotbar = ticking.client.calls.find((c) => c[0] === 'slot')?.[1] ?? null;
        const full = surviving({}, { food: 20 });
        for (let index = 0; index < 4000; index++) full.tick();
        out.fullEats = full.client.calls.filter((c) => c[0] === 'use').length;
        // By day a roll under 0.05 mines, under 0.07 eats; at night mine 0.3x (under 0.015), eat 1.5x (up to 0.045).
        const rolled = (roll, night) => {
          const bot = surviving({}, { night, random: () => roll });
          bot.tick();
          return bot.client.calls.map((c) => c[0]).filter((c) => c === 'dig' || c === 'use')[0] ?? 'roam';
        };
        out.rolls = [rolled(0.04, false), rolled(0.06, false), rolled(0.08, false), rolled(0.02, true), rolled(0.014, true), rolled(0.05, true)];
        // Roam targets: the whole homeRadius (128), max(8, r / 4) at night.
        const spread = async (options, night) => {
          const bot = surviving(options, { night });
          bot.home = new Vec3(0, 64, 0);
          let widest = 0;
          for (let index = 0; index < 60; index++) {
            await bot.step();
            const call = bot.player.calls.filter((c) => c[0] === 'gotoXZ').at(-1);
            widest = Math.max(widest, Math.abs(Math.floor(call[1])), Math.abs(Math.floor(call[2])));
          }
          return widest;
        };
        out.day = await spread({}, false);
        out.night = await spread({ homeRadius: 16 }, true);
        out.nightWide = await spread({ homeRadius: 200 }, true);

        // roam: round where the bot stands now, not its spawn.
        const roamer = new Roam(fakePlayer({ groundNear: () => null, here: new Vec3(1000.5, 64, -999.5) }), fakeRun({ radius: 8 }));
        roamer.home = new Vec3(0, 64, 0);
        await roamer.setup();
        let roamFar = 0;
        for (let index = 0; index < 30; index++) {
          await roamer.step();
          const call = roamer.player.calls.filter((c) => c[0] === 'gotoXZ').at(-1);
          roamFar = Math.max(roamFar, Math.abs(call[1] - 1000.5), Math.abs(call[2] + 999.5));
        }
        out.roamFar = roamFar;

        // autonomous: its home hashed within worldBorder, its wander objectives within homeRadius (128) of it.
        const brain = new Autonomous(fakePlayer({ name: 'Bot_7', client: fakeClient(), groundNear: () => null }), fakeRun({ worldBorder: 300 }));
        brain.home = new Vec3(0, 64, 0);
        await brain.setup();
        brain.domain.sensors = [];
        brain.perceive = () => ({});
        brain.sense();
        const home = hashedHome('Bot_7', 300);
        out.autonomousHome = [brain.home.x - 0.5, brain.home.z - 0.5, home.x, home.z];
        out.objectiveNearHome = Math.abs(brain.intent.objective.x - brain.home.x) <= 129 && Math.abs(brain.intent.objective.z - brain.home.z) <= 129;
        out.autonomousRadius = brain.options.homeRadius;
        brain.client.off('tick', brain.onTick);

        // Squads without an anchor (squadSize 1: every bot its own squad): within anchorRadius (12) of where the first
        // member stood, on the ground there.
        const anchors = (options) => {
          const shared = new Map();
          let members = 0;
          const list = [];
          for (let index = 0; index < 12; index++) {
            const member = new SquadMember(fakePlayer({
              here: new Vec3(5000, 70, 5000),
              // No world loaded: the anchor's ground search falls back to the first member's height.
              blockAt: () => null,
              sharedIncrement: () => ++members,
              sharedSetIfAbsent: (key, value) => { if (!shared.has(key)) shared.set(key, value); return shared.get(key); },
            }), fakeRun({ squadSize: 1, ...options }));
            member.setup();
            list.push(member.anchor);
          }
          return list;
        };
        const near = anchors({});
        out.nearAnchors = near.every((a) => Math.abs(a.x - 5000) <= 12 && Math.abs(a.z - 5000) <= 12 && a.y === 70);
        const wide = anchors({ anchorRadius: 40 });
        out.wideAnchors = [wide.every((a) => Math.abs(a.x - 5000) <= 40 && Math.abs(a.z - 5000) <= 40), wide.some((a) => Math.abs(a.x - 5000) > 12 || Math.abs(a.z - 5000) > 12)];
        return out;
`

// The drifter, roam, autonomous and squad archetypes: the drifter rolls its mine and eat chances once a tick (not ×20
// a step) and roams its whole homeRadius (max(8, r/4) at night); roam's targets are round where the bot stands;
// autonomous is homed within worldBorder; a squad without an anchor builds within anchorRadius of its first bot.
func TestFrameworkDrifterRoamAutonomousAndSquad(t *testing.T) {
	host := frameworkHost(t)
	result := evalFakeClient(t, host, drifterScript)
	all := jsonv.Marshal(result)
	if mines := frameworkNumber(t, jsonv.Get(result, "mines"), "mines"); mines < 140 || mines > 260 {
		t.Error("5% of 4000 ticks:", all)
	}
	if eats := frameworkNumber(t, jsonv.Get(result, "eats"), "eats"); eats < 40 || eats > 130 {
		t.Error("2% of 4000 ticks when hungry:", all)
	}
	frameworkSame(t, jsonv.Get(result, "ateFromHotbar"), "2", "the hotbar's food (slot 38) selected first")
	frameworkSame(t, jsonv.Get(result, "fullEats"), "0", "not when food is 18 or more")
	frameworkSame(t, jsonv.Get(result, "rolls"), `["dig","use","roam","use","dig","roam"]`, "rolls")
	day := frameworkNumber(t, jsonv.Get(result, "day"), "day")
	night := frameworkNumber(t, jsonv.Get(result, "night"), "night")
	wide := frameworkNumber(t, jsonv.Get(result, "nightWide"), "nightWide")
	if !(day > 64 && day <= 128) {
		t.Error("the whole home radius, no cap at 32:", all)
	}
	if !(night <= 8 && night > 4) {
		t.Error("max(8, 16 / 4) at night:", all)
	}
	if !(wide > 8 && wide <= 50) {
		t.Error("200 / 4 at night:", all)
	}
	if frameworkNumber(t, jsonv.Get(result, "roamFar"), "roamFar") > 8.5 {
		t.Error("roam's targets are round where it stands:", all)
	}
	home := jsonv.Get(result, "autonomousHome")
	if jsonv.Marshal(jsonv.At(home, 0)) != jsonv.Marshal(jsonv.At(home, 2)) ||
		jsonv.Marshal(jsonv.At(home, 1)) != jsonv.Marshal(jsonv.At(home, 3)) {
		t.Error(all)
	}
	frameworkSame(t, jsonv.Get(result, "objectiveNearHome"), "true", "objectiveNearHome")
	frameworkSame(t, jsonv.Get(result, "autonomousRadius"), "128", "autonomousRadius")
	frameworkSame(t, jsonv.Get(result, "nearAnchors"), "true", "nearAnchors")
	frameworkSame(t, jsonv.Get(result, "wideAnchors"), "[true,true]", "wideAnchors")
}

const idleKeepaliveScript = `
        const { Idle } = await import('azaleajs:archetypes/idle');
        const moves = async (options, seconds) => {
          const client = fakeClient();
          client.physicsNow = { ...client.physicsNow, inWater: true };
          const idle = new Idle(fakePlayer({ client }), fakeRun(options));
          await idle.setup();
          const started = Date.now();
          for (let step = 0; step < seconds; step++) {
            await idle.step();
          }
          return {
            keepalives: idle.run.counters['idle.keepalive'] ?? 0,
            millis: Date.now() - started,
            jumped: client.calls.some((c) => c[0] === 'jump' && c[1] === true),
            looked: client.calls.some((c) => c[0] === 'look'),
          };
        };
        return { fast: await moves({ keepaliveMillis: 200 }, 2), slow: await moves({ keepaliveMillis: 1000 }, 2), standing: await moves({}, 1) };
`

// Idle with keepaliveMillis only stands: every period, at a fixed rate, a move with no keys held, none in the first
// half second after spawning. It never glances round nor swims (it never holds jump); without the option idle swims up
// in water.
func TestFrameworkIdleKeepaliveMovesOnItsPeriod(t *testing.T) {
	host := frameworkHost(t)
	result := evalFakeClient(t, host, idleKeepaliveScript)
	all := jsonv.Marshal(result)
	// A move on every period that falls after the first half second, over the time the steps really took (a busy
	// machine stretches them): give or take one for a period that falls on either edge.
	movesIn := func(run jsonv.Value, period uint64) bool {
		millis, _ := jsonv.AsU64(jsonv.Get(run, "millis"))
		keepalives, _ := jsonv.AsU64(jsonv.Get(run, "keepalives"))
		expected := millis/period - 499/period
		low := expected
		if low > 0 {
			low--
		}
		return keepalives >= low && keepalives <= expected+1
	}
	fast := jsonv.Get(result, "fast")
	if !movesIn(fast, 200) {
		t.Error("a move every 200 ms after the first half second:", all)
	}
	if frameworkNumber(t, jsonv.Get(fast, "keepalives"), "keepalives") < 7 {
		t.Error(all)
	}
	slow := jsonv.Get(result, "slow")
	if !movesIn(slow, 1000) {
		t.Error("a move a second:", all)
	}
	if frameworkNumber(t, jsonv.Get(slow, "millis"), "millis") < 1950 {
		t.Error(all)
	}
	for _, run := range []jsonv.Value{fast, slow} {
		frameworkSame(t, jsonv.Get(run, "jumped"), "false", "a keepalive idle never jumps, in water too")
		frameworkSame(t, jsonv.Get(run, "looked"), "false", "nor glances round")
	}
	standing := jsonv.Get(result, "standing")
	frameworkSame(t, jsonv.Get(standing, "keepalives"), "0", "standing keepalives")
	frameworkSame(t, jsonv.Get(standing, "jumped"), "true", "without keepaliveMillis it swims up")
	frameworkSame(t, jsonv.Get(standing, "looked"), "false", "and glances round only with lookRound")
}

const idlerAfkScript = `
        const { Idler } = await import('azaleajs:archetypes/idler');
        const { Afk } = await import('azaleajs:archetypes/afk');
        const out = {};

        // The idler: a look, then a wait of lookEveryMillis x 0.5-1.5.
        const looks = [];
        const idlerPlayer = fakePlayer({ async lookAround() { looks.push(Date.now()); } });
        const idler = new Idler(idlerPlayer, fakeRun({ lookEveryMillis: 200 }));
        for (let step = 0; step < 4; step++) {
          await idler.step();
        }
        out.idlerLooks = looks.length;
        out.idlerGaps = looks.slice(1).map((at, index) => at - looks[index]);
        out.idlerCounted = idler.run.counters['idler.look'];
        out.idlerUtility = [
          idler.utility({ hurtRecently: false, threat: null }) > 0,
          idler.utility({ hurtRecently: true, threat: null }),
          idler.utility({ hurtRecently: false, threat: {} }),
        ];

        // afk, in water: random() 0.2 is a stand of 400 ticks, a look to -36 yaw, -12 pitch, and a jump.
        const client = fakeClient();
        client.physicsNow = { ...client.physicsNow, inWater: true };
        const jumps = [];
        const run = fakeRun({}, { random: () => 0.2 });
        const afk = new Afk(fakePlayer({ client, async jump() { jumps.push('jump'); } }), run);
        setTimeout(() => { run.stopping = true; }, 1200);
        const started = Date.now();
        await afk.step();
        out.afkMillis = Date.now() - started;
        out.afkLooks = client.calls.filter((c) => c[0] === 'look').map((c) => [c[1], c[2]]);
        out.afkJumps = jumps.length;
        out.afkSwims = client.calls.some((c) => c[0] === 'jump' && c[1] === true);
        out.afkCounters = Object.keys(run.counters).sort();
        return out;
`

// The AFK players: the idler stands where it spawned, looks round every lookEveryMillis give or take half, and stands
// about only when nothing hurts or threatens it; afk stands 200-1199 ticks at a time, each stand beginning with a look
// within 60 degrees aside and 20 up or down (turned to as a mouse turns) and a jump one time in three, with no glances
// otherwise, and swims up in water.
func TestFrameworkIdlerAndAfkPlayers(t *testing.T) {
	host := frameworkHost(t)
	result := evalFakeClient(t, host, idlerAfkScript)
	all := jsonv.Marshal(result)
	frameworkSame(t, jsonv.Get(result, "idlerLooks"), "4", "idlerLooks")
	gaps, _ := jsonv.AsArray(jsonv.Get(result, "idlerGaps"))
	for _, gap := range gaps {
		if value := frameworkNumber(t, gap, "gap"); value < 95 || value > 600 {
			t.Error("a look every 200 ms, give or take half (the step's floor below, a loaded CI runner's late timers above):", all)
		}
	}
	frameworkSame(t, jsonv.Get(result, "idlerCounted"), "4", "idlerCounted")
	frameworkSame(t, jsonv.Get(result, "idlerUtility"), "[true,0,0]", "nobody stands still while hurt or threatened")

	// The look is turned to over ticks, at most the bot's turn speed (8 + 0.2 x 14 = 10.8 degrees) a tick.
	looks, _ := jsonv.AsArray(jsonv.Get(result, "afkLooks"))
	if len(looks) == 0 {
		t.Fatal(all)
	}
	frameworkSame(t, looks[0], "[-11,-11]", "the first tick turns 10.8 degrees")
	frameworkSame(t, looks[len(looks)-1], "[-36,-12]", "and it gets there")
	if len(looks) < 4 {
		t.Error(all)
	}
	frameworkSame(t, jsonv.Get(result, "afkJumps"), "1", "a jump one time in three (0.2 < 1/3)")
	frameworkSame(t, jsonv.Get(result, "afkSwims"), "true", "it swims up in water")
	if frameworkNumber(t, jsonv.Get(result, "afkMillis"), "afkMillis") < 1100 {
		t.Error("it stands (its 400 ticks, until the run stops):", all)
	}
	frameworkSame(t, jsonv.Get(result, "afkCounters"), `["afk.jump","afk.look","afk.swam"]`, "afkCounters")
}

const loadFighterScript = `
        const { Fighter } = await import('azaleajs:archetypes/fighter');
        const routines = await import('azaleajs:routines');
        const zombie = fakeEntity(null, 10, 0, { kind: 'zombie', category: 'hostile' });
        const cow = fakeEntity(null, 6, 0, { kind: 'cow', category: 'animal' });
        // A roam that lasts until the bot is stopped (or 3 s); a monster that shows up distance blocks off at 300 ms.
        const roaming = (distance) => {
          const started = Date.now();
          let release = null;
          const player = fakePlayer({
            nearestHostile: (radius) => (Date.now() - started >= 300 && distance <= radius ? zombie : null),
            nearestEntity: () => null,
            stop() { this.calls.push(['stop']); release?.(); },
            gotoXZ() { return new Promise((resolve) => { release = () => resolve('stopped'); setTimeout(() => resolve('arrived'), 3000); }); },
          });
          return player;
        };
        const watch = async (distance) => {
          const player = roaming(distance);
          const fighter = new Fighter(player, fakeRun({}, { load: true, botInfo: () => ({ archetype: 'fighter', index: 3 }), random: () => 0.9 }));
          const started = Date.now();
          await fighter.roam();
          return { millis: Date.now() - started, seen: fighter.run.counters['fighter.monster-seen'] ?? 0, next: fighter.chooseTarget({ attacker: null })?.kind ?? null };
        };
        const near = await watch(12);
        const far = await watch(20);

        // In a fight with a cow, a zombie that comes within 24 waits for the fight to end.
        let monster = null;
        const fightPlayer = fakePlayer({ nearestHostile: () => monster, nearestEntity: () => cow });
        const fighter = new Fighter(fightPlayer, fakeRun({}, { load: true, random: () => 0.1 }));
        const first = fighter.chooseTarget({ attacker: null })?.kind;
        monster = zombie;
        const during = fighter.chooseTarget({ attacker: null })?.kind;
        fighter.fight.until = Date.now() - 1;
        const after = fighter.chooseTarget({ attacker: null })?.kind;

        // aim: 0.07 degrees off is under half a count (there); 0.1 is a count's turn.
        const aimer = new Fighter(fakePlayer({ client: fakeClient() }), fakeRun({}, { load: true, random: () => 0.2 }));
        const there = routines.aim(aimer, 0.07, 0);
        const lookedAfterThere = aimer.client.calls.filter((c) => c[0] === 'look').length;
        const notYet = routines.aim(aimer, 0.1, 0);
        const lookedAfterCount = aimer.client.calls.filter((c) => c[0] === 'look').length;
        return { near, far, fight: [first, during, after], there, lookedAfterThere, notYet, lookedAfterCount, perCount: routines.DEGREES_PER_COUNT };
`

// A load-run fighter keeps an eye out while it roams: once a second, on the tick its join index gives, a monster
// within 16 blocks ends the roam and it fights; one 20 blocks off does not, and a fight it is in (an animal) is not
// dropped for a monster until the fight's 30 s are up. And aim() turns in whole mouse counts (0.15 degrees): half a
// count off is there, more is a count's turn.
func TestFrameworkLoadFighterWatchesForMonstersAndAimsInMouseCounts(t *testing.T) {
	host := frameworkHost(t)
	result := evalFakeClient(t, host, loadFighterScript)
	all := jsonv.Marshal(result)
	near := jsonv.Get(result, "near")
	frameworkSame(t, jsonv.Get(near, "seen"), "1", "a monster within 16 is seen")
	if frameworkNumber(t, jsonv.Get(near, "millis"), "millis") >= 1600 {
		t.Error("within the second after it came (first look at 150 ms, then every 1 s):", all)
	}
	frameworkSame(t, jsonv.Get(near, "next"), `"zombie"`, "and fought next")
	far := jsonv.Get(result, "far")
	frameworkSame(t, jsonv.Get(far, "seen"), "0", "20 blocks off is not near")
	if frameworkNumber(t, jsonv.Get(far, "millis"), "millis") < 2900 {
		t.Error("the roam goes on:", all)
	}
	frameworkSame(t, jsonv.Get(result, "fight"), `["cow","cow","zombie"]`, "fight")
	frameworkSame(t, jsonv.Get(result, "there"), "true", "there")
	frameworkSame(t, jsonv.Get(result, "lookedAfterThere"), "0", "lookedAfterThere")
	frameworkSame(t, jsonv.Get(result, "notYet"), "false", "0.1 degrees is a whole count away")
	frameworkSame(t, jsonv.Get(result, "lookedAfterCount"), "1", "lookedAfterCount")
	frameworkSame(t, jsonv.Get(result, "perCount"), "0.15", "perCount")
}

func setRunTarget(t *testing.T, host *js.Host, address string, settings string) {
	t.Helper()
	connection := host.Shared.Connection()
	connection.Address = address
	host.Shared.SetConnection(connection)
	value, err := jsonv.Parse(settings)
	if err != nil {
		t.Fatal(err)
	}
	host.Shared.SetSettings(value)
}

// A failed session rejoin is tried again after the rejoin delay instead of failing the run; a bot still out at the end
// shows in its summary and the 'rejoins-unfinished' counter.
func TestFrameworkAFailedSessionRejoinIsRetried(t *testing.T) {
	host := frameworkHost(t)
	// Nothing listens on port 1: every join is refused at once.
	setRunTarget(t, host, "127.0.0.1:1", `{"session":{"seconds":0,"rejoinSeconds":0.3},"joinTimeoutMillis":3000}`)
	result := evalJS(t, host, `
        const run = await import('azaleajs:run');
        const { native } = await import('azaleajs:runtime');
        const { report } = await import('azaleajs:report');
        const bot = { name: 'retry_bot', planName: 'retry', archetypeId: 'idle', archetype: null, player: null, joined: true, loop: null, rejoining: false, sessionEnding: false };
        run.bots.push(bot);
        run.scheduleRejoin(bot, 10);
        const until = Date.now() + 20000;
        while (native.counter('rejoin-failures') < 3 && Date.now() < until) {
          await new Promise((resolve) => setTimeout(resolve, 100));
        }
        const rejoiningMeanwhile = bot.rejoining;
        native.setStopping(true);
        await new Promise((resolve) => setTimeout(resolve, 2500));
        await run.stopBots();
        return {
          unfinished: native.counter('rejoins-unfinished'),
          failures: native.counter('rejoin-failures'),
          rejoiningMeanwhile,
          problems: Object.keys(report.toJson().problems),
          summary: run.summaries().find((entry) => entry.name === 'retry_bot').ended,
        };
	`)
	all := jsonv.Marshal(result)
	if frameworkNumber(t, jsonv.Get(result, "failures"), "failures") < 3 {
		t.Error("retried:", all)
	}
	frameworkSame(t, jsonv.Get(result, "rejoiningMeanwhile"), "true", "the archetype keeps waiting for the bot")
	frameworkSame(t, jsonv.Get(result, "problems"), "[]", "a failed rejoin is not a problem")
	if summary, _ := jsonv.AsString(jsonv.Get(result, "summary")); !strings.HasPrefix(summary, "rejoin failed") {
		t.Error(all)
	}
	frameworkSame(t, jsonv.Get(result, "unfinished"), "1.0", "unfinished")
}

// closingServer takes each connection and hangs up at once (a join fails "could not join"); when each came in.
func closingServer(t *testing.T) (string, func() []time.Time) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	var mu sync.Mutex
	var accepted []time.Time
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			accepted = append(accepted, time.Now())
			mu.Unlock()
			conn.Close()
		}
	}()
	return listener.Addr().String(), func() []time.Time {
		mu.Lock()
		defer mu.Unlock()
		return append([]time.Time(nil), accepted...)
	}
}

// A dropped bot with a session rejoin comes back after the rejoin delay × (0.5..1.5) (the bot's own random draw),
// with no wait beyond it; a session rejoin that fails is tried again after the rejoin delay itself. An archetype's own
// rejoin (context.rejoin()) waits a second after the quit.
func TestFrameworkASessionRejoinComesWhenDueAndAnArchetypeRejoinASecondAfter(t *testing.T) {
	host := frameworkHost(t)
	address, accepted := closingServer(t)
	setRunTarget(t, host, address,
		`{"options":{},"joinTimeoutMillis":2000,"session":{"seconds":0,"rejoinSeconds":0.6}}`)
	evalJS(t, host, "await import('azaleajs:run'); return null;")
	dropped := time.Now()
	evalFakes(t, host, `
        const run = await import('azaleajs:run');
        const { native } = await import('azaleajs:runtime');
        // random() 0: the least of the jitter, half the rejoin delay (0.3 s).
        const bot = { name: 'bot_0', planName: 'rejoin', archetypeId: 'idle', archetype: null, player: null,
          joined: true, loop: null, rejoining: false, sessionEnding: false, finished: null, random: () => 0 };
        run.bots.push(bot);
        const player = fakePlayer({ name: 'bot_0', quit() {} });
        bot.player = player;
        run.onEnded(bot, player, 'disconnected: gone');
        await sleepFor(1400);
        native.setStopping(true);
        await sleepFor(300);
        return null;
	`)
	times := accepted()
	if len(times) < 2 {
		t.Fatal("the rejoin connected, failed and came back:", times)
	}
	if first := times[0].Sub(dropped); first < 290*time.Millisecond || first >= 800*time.Millisecond {
		t.Error("half the delay and no more:", first)
	}
	if again := times[1].Sub(times[0]); again < 590*time.Millisecond || again >= 1100*time.Millisecond {
		t.Error("a failed rejoin waits the delay itself:", again)
	}

	// An archetype's own rejoin: quit, a second, then join again.
	host = frameworkHost(t)
	address, accepted = closingServer(t)
	setRunTarget(t, host, address, `{"options":{},"joinTimeoutMillis":2000}`)
	evalJS(t, host, "await import('azaleajs:run'); return null;")
	asked := time.Now()
	evalFakes(t, host, `
        const { BotContext } = await import('azaleajs:run');
        const bot = { name: 'bot_1', planName: 'hop', archetypeId: 'hopper', archetype: null, player: null,
          joined: true, loop: null, rejoining: false, sessionEnding: false, finished: null, random: Math.random };
        bot.player = fakePlayer({ name: 'bot_1', quit() {} });
        const context = new BotContext(bot, {}, false);
        await context.rejoin().catch(() => null);
        return null;
	`)
	times = accepted()
	if len(times) == 0 {
		t.Fatal("the rejoin connected")
	}
	if first := times[0].Sub(asked); first < 990*time.Millisecond {
		t.Error("an archetype's rejoin waits a second after the quit:", first)
	}
}
