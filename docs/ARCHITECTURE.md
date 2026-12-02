# Architecture

- Three layers: **azalea** (protocol, physics, path finding, world), a thin **engine** (hosts bots in an azalea ECS, hands events and state to scripts as JSON), **JavaScript** on QuickJS (all behaviour)
- `azaleajs:client` is azalea's `Client` in JS; Rust decides nothing about what a bot does, scripts decide nothing about packets

| Crate | What |
| --- | --- |
| `azaleajs-engine` | azalea ECS hosting, event conversion, ops, snapshots, stats, metrics, CPU screenshots |
| `azaleajs-js` | QuickJS runtime threads, module loader with the bundled `js/`, TypeScript stripper, runs and reports |
| `azaleajs-cli` | the `azaleajs` binary: commands, flags, MCP server, Prometheus exporter, script watcher |
| `azaleajs-render`, `-shaders`, `-assets` | optional Vulkan renderer (from azalea-graphics), its shaders, client assets; `-assets` also extracts the server jar's game data |

## Threads

- **Engine threads** (`azaleajs-engine`), one per runtime thread (one total with `--render`, the one the window draws)
  - Each a tokio `LocalSet` on its own small multi-threaded runtime (azalea's ECS runner needs `spawn_local`)
  - Owns an azalea `App`: `azalea_client::DefaultPlugins` + `azalea::bot::DefaultBotPlugins` (+ the renderer's plugin with `--render`)
  - `Update` at 60 Hz, `GameTick` at 20 Hz; all engines add to one `Stats`; runtime `i` adds its bots to engine `i` (`Client::start_client`), so its bots in one world share chunk storage
  - Why several: azalea reads every socket, decompresses and runs physics on the ECS thread inside the ECS lock; one ECS handles 100 busy bots, at 200 the receive queues grew to MB and the server timed bots out
  - Network writes on azalea's bevy task pools (raised from 4 to up to 16 threads); path searches on bevy's compute pool
- **Runtime threads** (`azaleajs-js`, `--threads N`): one QuickJS runtime each (`!Send`, never moves)
  - Loop: crossbeam `select!` (with timeout) on the control channel, its bots' message channel and the earliest timer; handle it; run promise jobs until none are left
  - Bot `n` runs on runtime `n % threads` (round-robin, not by load: placement happens before anyone joins)
- **Main thread**: paces joins, prints the progress line, runs the winit window with `--render` (winit needs the main thread)

## The bridge

- **Events** (`convert.rs`): a per-bot converter reads azalea's `mpsc` of `azalea::Event`s (`packet-event` feature: every clientbound packet) and sends JSON events, plus a `Tick` per game tick, over the runtime's crossbeam channel. Converters run on the engine's tokio workers, read packets only, never take the ECS lock
  - Named as azalea names them: its `Event`s (`login`, `spawn`, `chat`, `tick`, `addPlayer`, `death`, `disconnect`, ...), else the clientbound packet (`setHealth`, `addEntity`, `blockUpdate`, `openScreen`, `sound`, `showDialog`, `commands`, ...)
- **Ticks are coalesced**: while a bot's `Tick` is queued, later ticks only add to its count; the runtime swaps it out into `__azaleajs_tick(bot, count)`. A lagging runtime has one `Tick` per bot queued, not one per tick
- **End-of-tick system** `measure.rs`: `rtt` ping, ticks given up; an observer counts each bot's position packets and body packets (`moves`: moves, player commands, player inputs). Route search time is the planner time (`plan=` on the progress line)
- **Snapshots** (`snapshot.rs`, end of tick): copies each bot's own state and every entity of each world (by chunk column) out of the ECS. The `state` and `entities` ops read this, so scripts see the world as of the last tick and don't contend with the schedule
- **Entity reads**: `client.entities()` reads the whole world once per tick per runtime (shared by its bots); `client.entity(id)` reads one entity (`entity` op, id index in the snapshot) unless the bot's or runtime's copy is from this tick. Copying the world per event saturated the runtimes at 800 bots (see Measurements)
- **Ops**: `__azaleajs.op(bot, name, json)` runs `azaleajs_engine::ops::call` on the runtime thread against the bot's `azalea::Client` (an `Arc` of the ECS lock + entity id), holding the lock for one call, never across an `await`
  - Names are azalea `Client` methods in camelCase (`walk`, `setDirection`, `mine`, `blockInteract`, `startUseItem`, `goto`, `disconnect`, ...)
  - Reads (`state`, `entities`, `inventory`, `blockAt`, `findBlocks`, `raycast`) return JSON snapshots; JS caches them per game tick
- **Ops that take time** (`mine`, `goto`) return a pending check, run on each of the bot's `Tick`s until it settles, then `__azaleajs_resolve`
  - Checks count game ticks (`Client::ticks_connected`), not calls, so a busy runtime doesn't time out early; a walk that gets no closer for 15 s gives up (`stalled`)
- **Shared state** (`azaleajs_js::Shared`): the report (one `Mutex<Report>`), stop flag, bot names, what bots typed (chat checks skip a bot's echo), key/value store (rally points, squad blackboards, claims), HUD board for the renderer

## Sprint

`run --sprint` (a scenario's `sprint: true`, MCP `bots_run`/`bots_play` `sprint`): the bots tick as fast as the server's lockstep lets them instead of every 50 ms, so a run plays its game time in less wall time. It needs a server that locksteps (a server with a `ticksync` lockstep plugin, `plugins/ticksync/README.md` there); against any other server the run fails within 5 s (a `sprint` problem: `... got no lockstep marker ...`), it never runs bots ahead of a server

- **The protocol** (`azaleajs_engine::sprint`; the server's half is the plugin's)

| Step | Who | What |
| --- | --- | --- |
| opt in | bot, once in the game | serverbound custom payload `ticksync:lockstep`, a VarInt version (1); again every second until a marker comes, the run fails after 5 s |
| marker | server, the end of every tick | clientbound custom payload `ticksync:tick` to every bot that opted in: the tick (long) and flags (byte; 1: lockstep is over, tick on your own clock again) |
| answer | bot, the end of every game tick | the vanilla `ServerboundClientTickEnd` (azalea sends one each tick) |
| next tick | server | once every participant answered its marker; one that does not answer within the server's stall limit (1 s by default) stops counting until it answers again, then catches up (each tick waits for two of its answers until it owes none); with none counting, vanilla's 50 ms clock |

- **An engine in sprint** (`sprint.rs`, a copy of azalea's `run_schedule_loop`, which it is line for line with sprint off; the sprint systems join the schedule the first time sprint is on): its next game tick runs once every bot of it in lockstep has a marker it has not ticked for and its runtimes have caught up with the last tick, Update as often as it takes meanwhile (2 ms of spinning after the last progress, then a sleep of 1 ms between looks). A path search under way (azalea searches on bevy's compute pool, beside the ticks) gets what real time gives it: the tick waits for it, up to 50 ms of wall time from the last, so a search costs a bot as many ticks as in real time, not a hundred. One tick per marker: a bot that got several ticks back to back, so its answers stay counted against the right markers. Bots not in lockstep (joining, or ended by the server) tick along; with none in lockstep the engine is on azalea's clock
  - Waits are bounded: a marker 5 s (`MARKER_WAIT`, then it ticks anyway: `markerTimeouts`), the runtimes 1 s (`SCRIPT_WAIT`: `scriptTimeouts`)
  - Several engines, threads and processes on one server: each bot is a participant of its own; the server waits for all of them, each engine for its own bots
- **Virtual time** (`crates/azaleajs-js/src/clock.rs`): a runtime's script clock is its engine's game ticks, 50 ms each, from where the wall clock was when the run turned sprint on: `Date.now()` and `new Date()`, `performance.now()`, `process.hrtime()`, `native.now()`, `setTimeout`/`setInterval`/`sleep` (timers fire in virtual order) and everything built on them (the Brain's think, cooldowns, memory ages, stuck detectors, the archetype loop's pacing, sessions and rejoins). The run's schedule (`--duration`, the ramp, the join gap, curve samples) is the furthest engine's ticks
  - A runtime tells its engine the last tick it has handled everything for (its bots' messages, the timers due by then); while it sleeps with nothing due before a later tick, every tick up to that one
- **Left on the wall clock**, on purpose: rtt, ack, login, path and plan latencies, CPU, client tick time (measurements of the machine and network: `machineNow()` in scripts); a bot's join timeout (30 s) and the stop grace (20 s) (`wallTimeout`, `wallSleep`: a real server's login and a real shutdown); the MCP's one-hour cap; the progress line every 5 s, log lines' times, the report's `startedAt` and `seconds`
- **What the run says**: the start line and the progress line (`virtual=<s> speed=<x>`), the report's `sprint` section (`virtualSeconds`, `wallSeconds`, `speedup`, `achievedTps`, `clientTicks` against `serverGameTicks`, and per engine `ticks`, `lockstepTicks`, `markerWaitMillis`, `scriptWaitMillis` and `pathWaitMillis` per tick, timeouts, `endedByServer`) and the summary's `sprinted:` line. `tps` everywhere is the rate achieved; ticks are never given up and `client_behind` is never set (the server waits for the client, whose tick time then bounds the speed); the curve's `t` is virtual and a `wall_s` column is added
- **Speed** is bounded by the slowest of: the server's tick, the round trip (marker out, Update, tick-end back), the engine's Update and game tick, the runtimes catching up, and path searches; `markerWaitMillis` is the first three, `scriptWaitMillis` the runtimes, `pathWaitMillis` the searches
- Off (the default) nothing changes: the runner is azalea's loop, the sprint systems are not scheduled, the script clock is the wall's

## Game data and skills

- `azaleajs:registry`'s recipes, drops, tags, advancements, biome and structure ids come from the vanilla server jar's `data/minecraft/` (servers no longer send recipes to clients)
  - `azaleajs_assets::server_data` writes `~/.cache/azaleajs/data/<version>/server-data.json` the first time a script asks: the jar from `scripts/server.sh`'s cache (`~/.cache/azaleajs/server/<version>/`), else Mojang's manifest (sha1-checked, then cached there); offline after that. A run that never asks reads nothing
  - `azaleajs_engine::gamedata` loads it once per process (`native.gameData`); JS keeps each answer per runtime
  - Loot tables are read, not rolled: an unenchanted tool (Silk Touch on request), no Fortune or Looting, an adult mob killed by a player, a grown crop; chances multiply through pool, entry and condition; nothing when the block needs a correct tool and the tool is not one
- Which tools mine a block (`registry().mining`) is vanilla's `tool` component from azalea's default item components (no jar)
- Events: `updateAdvancements` (and `advancement` when one is done), `awardStats` (`client.requestStats()`), `merchantOffers` (on the menu's `offers`), `containerSetData` (the menu's `data`, `properties()`), `openSignEditor`; `addEntity` carries the packet's `data` (a fishing bobber's owner)
- Entities in the snapshot carry `traits` (baby, sheared, tamed, a bobber's bite, a zombie villager curing), a tamed one's `owner`, a villager's `profession` and `level`, only when set; ops for the menus' own packets: `containerButton` (enchanting offers, stonecutter, loom), `selectTrade`, `renameItem`, `signUpdate`, `editBook`; `biomesAt` (names from the registry the server sent)
- Skills (`js/azaleajs/skills/`, `azaleajs:skills`): `craft` (clicks in the 2x2 grid or on a table, not the recipe book), `smelt`, `bestToolFor`, `mineAndCollect` (blocks with a face to the air only, unless asked), `digStairs`/`digUp`/`tunnel` (never straight down; lava or water beside the next block turns it), `placeAt` (against a solid neighbour, never where its body is, never against a block a click opens: a table, a furnace, a door); a station with nowhere to go down is put in a niche dug beside the feet, `store`/`withdraw`, `sleep`, `chase` (runs a mob down: steers by hand, sprinting and jumping, while it is close and level and the line is clear, the path finder otherwise; hits with the swing charged; gives up when it gets no nearer for 8 s or six hits take no health off) and `pickPrey` (calm ones first); short sequences of the Player verbs, each resolving `{ ok, reason? }` (with `missing` or `tools` when something is short), replaceable per file from a `--scripts` folder
  - Overworld living: `useOnBlock`/`useOnEntity`/`fillFrom` (a right click with an item, waiting for the server's change), `till`/`plant`/`harvest`/`boneMeal` (crop ages read from the block states; which item plants which crop is a table), `fish` (cast, the bobber's biting flag or splash, reel), `breed`/`tame`/`shear`/`milk` (breeding food is the `<kind>_food` item tag), `trade` (open, `selectTrade`, take slot 2; `priceOf` as the server charges), `enchant`/`anvil`/`grindstone`/`brew`/`smith`, `loot` (a container emptied of what is worth carrying by item class and tier), `putDown`/`writeSign`/`writeBook`/`pressBlock`/`ride`/`dismount`

## Goals, perception and reactions

- **Class table** (`azaleajs:classes`, rules in `js/classes/vanilla.js`, `crates/azaleajs-engine/src/classes.rs`): every entity type, block and item boiled down to a 16-bit record (class 4 bits, tier 4, flags 8): entities friendly, neutral, hostile, boss, player, drop, projectile, vehicle, other; blocks air, filler, resource, hazard, liquid, container, workstation, crop, bed, portal, door, climbable, redstone, spawner, light, plant; items tool, weapon, armour, food, block, material, fuel, potion, ammo, utility, treasure
  - Rules are data: ordered, matched by names, tiers, category, tag, pattern or a function; a later rule file's id replaces, `before` inserts. The first runtime builds the table from the rules and hands the block, item and entity records to the engine, which spreads the block records over every block state (~60 KB per process); the other runtimes read it back
- **Senses** (`azaleajs:senses`): entities seen as class, tier and flags (field of view, line of sight in one `lineOfSight` op), remembered in fixed typed arrays (`memorySize` 32; full: the lowest tier² x recency x nearness goes); classified hearing (fuse, explosion, shot, thunder, raid, warden, hurt, death, doors, chests, a mob's idle sound as its class); body (on fire and effects from the snapshot, fall distance, wear, free slots); weather, dimension, light (estimated: sky open from the column, block light from emitters in the scan box less distance)
  - **World scan** (`native.scan`, `classes::scan`): one call per think writes into the bot's own `Int32Array` (no JSON): per-class counts of blocks with a face to the air within sight (`darkRange` in the dark), the best `scanPerClass` spots per class that a line from the eyes reaches (`scanRays`), and what the feet are next to (lava, fire, water over the eyes, edges and drops). Skipped while the bot has not moved or turned and no block near it changed, at most every `scanMillis` (1 s) unless the feet are in trouble. The best spots feed the place memory (best `placesPerClass` per class)
  - Perception state: ~2.9 KB of typed arrays per bot (entities 0.9, places 1.1, sounds 0.2, scan buffer 0.8); one Perception object reused per bot
- **Reactions** (`azaleajs:reactions`, `js/reactions/`): `trigger(perception, event)` urgency and `run(ctx)`. A Brain's reflexes check them on every think, on the events they name (between thinks), and every tick while one is `armed`; the most urgent over 0.5 runs after the `skill` delay (580 ms at 0 to 80 ms at 1, ±25 %, missed 30 % to 0), stopping the running behaviour first. Bundled: `explosive`, `lava` (lava it stays beside, firing again from one spot, is covered with a block, else let be 15 s; beside means at the body's level or a pit next to it, not under a solid block), `drowning`, `fire`, `starving`, `edge`, `shield` (raised at an arrow on course, a ranged mob close, a fuse beside it), `suffocation` (digs out the gravel in its head), `counter` (fights back for a few seconds at a hostile hitting it at arm's length, when armed and not low; never one that explodes)
- **Stuck detector** (`Brain.watchProgress`): a bot that goes `stuckMillis` (2 min) without moving `stuckBlocks` (4) or its inventory changing is counted once per period (`<brain>.stuck.<behaviour goal step>`), unless its behaviour says waiting is the point (the night); the behaviour's `unstick()` lets go (a Pursuit puts the goal aside for 2 min and marks the bot trapped: its next walk out digs through or up)
- **Goals** (`azaleajs:goals`, `js/goals/<facet>/`): `static id`, `facet`, `defaults` (parameters), `stage`, `covers(data)`; `done`, `reachability`, `opportunity`, `needs`, resumable `run(ctx)`. `obtain(ctx, item, count)` plans a need-tree (`azaleajs:obtain`: recipes, smelting, natural blocks with the tool they need, overworld mobs, known chests; costed, depth-bounded, what is carried used once), does the first step and plans again
  - A mine step for a log takes any log (every plank does early on); none in its 32 it walks to the nearest it sees within 96 or remembers (`progress.sightings`, a few per kind), then explores: legs of 36 to 56 blocks on the heading it last kept (a treeless plain is walked across, not circled), turning from sea and walls, back toward home past 320. Ores are dug for down a staircase, after provisions (wood felled while trees are at hand, a spare pickaxe when the one it has is nearly worn out); ore it sees in the rock is walked to digging through what is in the way. A step gathers a batch (logs and common ores 6, ground 16). The same step done 12 times running is no headway: that source is off the table for 5 min. A bot shut in (no way anywhere, or the stuck detector) digs up, through rock it has no pickaxe for if it must
  - Base keeping: away from home a bot with a table in its pack puts its own down beside it (one 20 blocks off may be across a stream) and picks it up again when the obtain is done; at home the table and furnace stay (`progress.stations`); a station it could not open is not used again (16 kept)
  - Hunting (`huntDown`): the chase skill on the calm prey nearest on its level, up to `kills` of a herd, one that got away let be for a minute
  - Use sources (not in the data: vanilla's code): grown crops in sight (`harvest`; a field's young crops are never broken), a rod (`fish`, the fishing loot tables' chances), an item used on a block or mob (`use`: shears on a full nest, an axe on a log, a bucket on a cow; a made block is put down first), concrete powder set in water (`set`), a bucket or bottle filled (`fill`), an egg waited for (`wait`), copper left to weather (`weather`, about an hour a stage), a trade it saw (`trade`). Pets (cats, horses ...) are never hunted for drops; swimming mobs are dear to hunt. Down a mine (no sky, below home) what is on the surface costs the walk, so a smelt burns coal from the rock rather than logs from the top; it takes 8 logs' worth down with it
  - Base keeping: a full pack (under 3 free slots) puts the surplus in the home chest when it is near, else throws out the stone kinds and junk beyond what it keeps (`makeRoom`); the `chest` goal keeps the chest and takes the kit back out after a death; without iron gear a cave a staircase breaks into is sealed and passed by
  - Landmarks (`azaleajs:landmarks`): structures recognised by blocks of their own templates (a camp's straw bed, a desert temple's orange terracotta under chiseled sandstone, a ruined portal's obsidian on netherrack) and their dwellers, the variant from the biome there; each explore leg looks round; remembered with their containers (`loot`; a desert temple's, round its TNT, let be). Biomes are noted as it goes. Both count as evidence (`<archetype>.evidence.<facet>.<entry>`, read by `azaleajs:facets`), with breeding, taming and trades
  - Never hit: traders (by class flag) and golems (`neverHit`); `counter` never fights back at tier 9 and over (a golem)
- **Pursuit** (`azaleajs:pursuit`): the Brain behaviour that holds the weighted goal list (`{ goal, weight, params }`, `{ facet }`, `{ rest }`; `-o <goal>.<param>=` and `goalWeights`/`goalParams` override) and draws the next by weight x reachability x opportunity, story stages in order; progress (home, bed, shelter, stations, done goals, the furthest stage and when each was reached, the death point) on the object, kept across rejoins. An `urgent` goal (the night) that becomes reachable breaks into the running goal, which goes on after it. MCP `bot_goals`, `bot_current`, `bot_set_goal` (with `params`), `bot_clear_goal` reach it through `azaleajs:goap`'s tool dispatch
- **Facets** (`azaleajs:facets`): after the run, the report's `facets` from the counters: per goal facet the goals attempted, achieved and never attempted; per catalogue facet the entries achieved by the evidence (advancements the server sent, and the statistics each survival bot asks for as it leaves: crafted, killed, killed_by, mined); a script can add a section of its own (`report.section(name, value)`, `native.reportSection`)
- **Catalogue** (`js/goals/catalogue.js`): facets from the data (advancements, crafted and smelted items, mobs to kill, breed and trade with, biomes, structures, dimensions); each covered by a goal's `covers`, or listed in `js/goals/unreached.txt` (never on a stock server) or `pending.txt` (by content wave)
- `survival` (`js/archetypes/survival.js`): Pursuit with the story line (settle, wooden, stone tools, food, furnace, iron tools, a shield, a shelter, a bed), the night (home from day time 10800, under cover 12300 to 23300: its shelter, else dug in three down and sealed, else walled in where it stands; a torch when it has coal; dug in with a night ahead, it tunnels along the hole's bottom for ore, sealing any cave it opens) and recover (back to the death point for its things within 4.5 min, not into lava, fire or water; at night only near and not to a mob), the overworld's living (`chest`, `farm`, `fish`, `trade`, `loot`, `breed`, `tame`, `enchant`, `structure`, `biome`, `fixture`, `feat`), taken up once the story got far enough (a goal's `after`: chest and field after the furnace, the rest after iron tools; `rest` still gives each a small weight before), food taking the cheapest forage plan once when there is nothing it can hunt, plus Flee, Hide, Hunter, Eat, Investigate and every reflex; the archetype that was `survival` before is `drifter`. Its report counters: `survival.furthest.<stage>` (kept through deaths), `pursuit.stage-minute.<stage>.<minute>`, `survival.advancement.<id>`, `survival.death.<cause>`, `survival.ate`/`never-ate`, `survival.stuck.<state>`

## Module resolution

`import` resolves in this order (`crates/azaleajs-js/src/modules.rs`):

| Specifier | Resolves to |
| --- | --- |
| `events`, `fs`, `path` | bundled `azaleajs:` modules |
| `azaleajs:archetypes/x`, `scenarios/x`, `goals/x`, `reactions/x`, `classes/x`, `examples/x`, `types/x` | `js/<path>` |
| any other `azaleajs:<path>` | `js/azaleajs/<path>` |
| relative or absolute path | file relative to the importer (bundled modules: relative to the working folder) |

- Each `--scripts` folder is searched first with the same layout, so a user file replaces any bundled module (bundled files are compiled in with `include_dir!`)
- Missing extension tries `.js`, `.mjs`, `.ts`, `.mts`, then `index.*`; TypeScript is stripped with oxc at load (no lowering); JSON loads as a default export
- Archetypes and scenarios: bundled first, then each `--scripts` folder's `archetypes/` and `scenarios/`; a later one with the same id wins; goals (`goals/`, with facet folders), reactions (`reactions/`) and class rules (`classes/`) the same way

## A run

1. **Plan**: every runtime imports `azaleajs:run`; runtime 0 resolves the spec (scenario name, file, ad hoc crowd, or `--mix` assigned by a golden-ratio sequence over the weights) and names bots `<prefix><index>`
2. **Join** (paced by Rust): bot `n` starts at least the join gap after bot `n - 1` (`--join-rate`, else the scenario's `joinEveryMillis`, else 100 ms)
   - `--max-logins`: also only while fewer logins are under way; the gap stretches while the login p99 is high
   - `--ramp B:E` (or the scenario's `ramp`; `crates/azaleajs-js/src/ramp.rs`): also not before its step, step `k` at `k x E` from the first join; steps keep to the clock (a step still joining runs on into the next); a crowd's groups are interleaved by share
   - The runtime (`__azaleajs_startBot`) makes a `Player`, joins it, builds the archetype with options: group's over run's (`-o key=value`, `--seed`) over defaults (`loadDefaults` first in a load run: `optionsFor`)
   - `runArchetype`: setup, steps (padded to 250 ms, 1 s backoff after an error), teardown
3. **Play** until the duration after the last join started (a ramp: `--hold` after it, default one step, and never past `--duration` from the first join), or every bot finished (`Archetype.finish`), or everyone is offline (unless rejoins are due)
   - **Curve** (`crates/azaleajs-js/src/curve.rs`): every `--curve-every` (5 s) the main thread reads the counters, the rtt, ack and client tick histograms, the login ring and the process CPU (`stats::Reading`); the difference from the reading before is the sample (`stats::Interval`), so each number is that interval's. Kicks are split by their text (`stats::KickReason`: timeout, refused for full or throttled, other). `client_behind`: ticks given up or a client tick p99 over 50 ms
   - `--rejoin`: a dropped bot (or failed first join) comes back after the rejoin delay, give or take half; `--session`: bots also leave after a log-normal session and come back
4. **Stop** (duration up or first Ctrl-C): stop flag set; runtimes stop their bots, wait for their loops (20 s grace), quit
   - Runtime 0 runs the scenario's `after(report, bots)` with live bot records (another runtime's bot is its summary) and the shared report
   - Bot summaries added in plan order, then run totals (every counter, tps, rtt, login/path/plan latencies, peak CPU and RSS)
   - Report written (`--report`, else `.azaleajs/reports/`), with `curve` (and `ramp`) and the curve's CSV beside it; summary table (or `--json`) printed
- Metrics (Prometheus, MCP `metrics_snapshot`): the counters, plus server TPS, rtt and ack p50/p99, client tick p99 and CPU over a window of the last 10 to 20 s (`Stats::recent`), kicks by reason, ticks given up, RSS

- Exit code: 0 passed, 1 failed or broke, 2 usage error (`common::Usage` and clap's own)
- stderr: start line, progress line, the first failed connects, disconnects with the server's reason, bad streams (`Stats::notes`); stdout: summary or JSON

## azalea patches

- `vendor/azalea`: submodule of upstream azalea at a recorded commit (Minecraft 26.3), never edited by hand; changes are patches in `patches/azalea/`, each saying why

```sh
scripts/patch-azalea.sh            # reset the submodule to the recorded commit, apply the patches in order
scripts/sync-azalea.sh [commit]    # move to another upstream commit (default: main) and reapply
```

- `patch-azalea.sh` applies once (a stamp in the submodule's git dir records the commit and patches) and fails loudly on a patch that no longer applies; Dependabot opens the submodule move as a weekly pull request

| Patch | What and why | Test |
| --- | --- | --- |
| 0001 | `ChunkSectionPos: Hash` (renderer mesh keys) | |
| 0002 | 26.3 `ServerboundPlayerAction` ids: 26.3 added `CHANGE_DESTROY_DIRECTION` at 1, so finished digs reached the server as aborts | `crates/azaleajs-engine/tests/protocol.rs` |
| 0003 | accept the server's code of conduct in configuration (azalea only logged it; bots stuck with `enable-code-of-conduct`) | `crates/azaleajs-engine/tests/code_of_conduct.rs` |
| 0004 | `PacketReadErrorEvent` for a skipped packet and an unreadable stream, which also ends the connection (`decode_skipped`, `bad_stream`) | `crates/azaleajs-engine/tests/read_errors.rs` |
| 0005, 0007 | A* node count (`path_nodes`) and search time (path latency) in `PathFoundEvent` | |
| 0006 | a stop works when the search found no path (else an unreachable goal was searched every tick until the 15 s stall and after) | `crates/azaleajs-js/tests/miner.rs` |
| 0008 | disconnect also cancels a connection still being made (else a bot let go during a slow join logged in later, held by nobody) | |
| 0009 | stops handled before gotos in a frame (stop + new walk in one tick lost the walk's search) | |
| 0010 | tab-list resource updated by changed entries only (azalea copied the whole list per player-info packet: N copies of N entries per join) | |
| 0011 | socket receive buffer set before connecting (`--rcvbuf`) | `crates/azaleajs-engine/tests/rcvbuf.rs` |
| 0012 | path finder's own recalculations marked, so one queued before a stop is dropped (else a walk to an unreachable goal sometimes ignored the stop) | azalea's `a_stop_is_not_undone_by_a_pending_recalculation` |
| 0013 | entity updates in a shared world: a client that loads an entity another already has starts in step with the world's count and counts updates others applied (else the entity froze for everyone once the first client walked off: chases at a pig that was elsewhere, "hits do not land") | `crates/azaleajs-engine/tests/shared_entities.rs` |

## Tests

- `cargo test --workspace` (no server): the report; module resolution, overrides and TypeScript; archetype loop and archetypes on a fake player; the mix; GOAP scripts; CLI flags, exit codes, signals and handshake packet; MCP server over lines and TCP
  - **Bot API on simulated bots** (`crates/azaleajs-js/tests/simulation.rs`): a networkless azalea connection in the real engine; packets in, JS events out, ops in, vanilla packets out
  - **Goals, reactions, classes and senses** (`crates/azaleajs-js/tests/goals.rs`): the need-tree, goal parameters and the weighted choice with `rest`, a reaction interrupting a goal that resumes, each reflex, opportunity, the skill delay, the class table (every entry classified, `tests/snapshots/classes.txt` of each class's members, `AZALEAJS_UPDATE_SNAPSHOTS=1` to rewrite it), bounded memory, a perception scene on a simulated bot, and the catalogue (it prints the counts per facet)
  - **Overworld living on a simulated bot** (`crates/azaleajs-js/tests/living.rs`): till and plant, fish (cast, bite, reel), breed (both fed, the baby), trade (select, take the result), enchant (item and lapis in, the offer its levels pay for)
  - **Skills on a simulated bot** (`crates/azaleajs-js/tests/skills.rs`): the test answers as the server would and checks each click (craft in the grid and on a table, smelt, chests, mine and collect, sleep), plus the advancement, statistics, trade and container-data events
  - **Game data** (`azaleajs_engine::gamedata` tests): recipes, tags, advancements and drops read from the cached 26.3 server jar (skipped without it: `scripts/server.sh fetch`)
- `scripts/e2e.sh`: a pinned, sha1-checked vanilla 26.3 server and real bots (parts and options in the script's header)
- `scripts/capacity.sh` (not CI): a ramp against each `SERVER_KIND` of `scripts/server.sh` (vanilla, paper, folia, purpur, fabric, a jar; fetched from each one's API, checksum-checked where it gives one) in turn with stock `server.properties`, then `scripts/capacity-chart.py` draws one page of the curves
- `AZALEAJS_DIAG=1` prints the queues and each runtime's time per message kind every 5 s (the scale part keeps stderr in `run/e2e/scale.err`)

## Measurements

AMD Ryzen 9 9955HX (16 cores, 32 threads), 91 GB RAM, vanilla 26.3 server(s) on the same machine.

| | `e2e.sh --only mix` | `e2e.sh --only scale` |
| --- | --- | --- |
| setup | 200 bots, every archetype in turn, 4 runtime threads, 20 joins/s, 120 s | one `azaleajs mcp` process, 2,100 bots (`idle:9,wanderer:1`), each run to its own server, 8 runtime threads a run, 4 joins/s per server, 300 s |
| joined | 200 of 200; 238 joins (38 rejoins: hoppers and sessions), 0 problems | 2,100 of 2,100, all stayed, 0 problems |
| peak RSS | 811 MB, ~4.1 MB a bot (runs: 662 to 837 MB) | 4,049 MB |
| peak CPU | 1,255 % of one core (runs: 426 to 1,297 %, varies with other load) | 1,100 % |
| other | 4,000 client ticks/s; joins 273 ms mean, 768 ms worst; 768 blocks mined, 216 placed, 1,129 items picked up, 2,189 blocks explored | |
| limit | the server: 11 to 15 TPS, rtt 3.6 ms mean, 24.6 ms worst | at 700 players a vanilla server can fall behind for good (300 s tick in `ChunkMap$TrackedEntity`) while the bots hold 2,100 online, 4.3 GB, ~740 % CPU |

- `survival`, 20 bots for 30 min from a fresh stock world (no commands), three seeds (`azaleajs`, `plains`, `1234`), 4 runtime threads: Stone Age 60 of 60 (median 2.5 min); smelt_iron 39, iron_tools 37 of 60; deaths 0.6 to 0.9 per bot-hour (2 of 60 in the night window, the rest underground by day and at dusk); path search 51 to 81 ms/s, 4.5 to 5.7 searches/s per 20 bots (Phase 2's survival: 490 ms/s, 162/s, 1.2 deaths per bot-hour); client 2.8 to 3.1 % of a core and 25 to 29 MB per bot (process included)
- Scale CPU at 2,100 online: ECS systems on bevy's compute pool 7.2 cores, runtimes 1.7, engine threads 1.5
- When `client.entity(id)` copied the whole world, the scale run got 1,425 of 2,100 joined (`did not spawn within 30 s`), 11.7 GB, 2,127 % CPU, runtime queues growing 60,000 messages/s, 8 ms per `addEntity` (now ~20 µs)

## Design choices

- **azalea's API**: scripts get azalea's `Client`, events and goals; archetypes' `Player` verbs are built on it; `player.bot` is a small mineflayer-shaped facade. No mineflayer, mineflayer-pathfinder or minecraft-data underneath
- **azalea's auto-reconnect is off**: the run owns rejoining (`--rejoin`, sessions, hoppers); with both on, the two connections kick each other ("You logged in from another location")
- **Simulated bots run in the real engine**, not azalea's `Simulation` (it owns its `World`; the engine needs the shared `Arc<RwLock<World>>`); built from the same pieces (`RawConnection::new_networkless`, same registry, login and chunk packets)
- **`mc_screenshot` ray-casts on the CPU** (`azaleajs_engine::screenshot`, `textures`): block models from the client assets (fetched on first use), textured, tinted, cut out, `--resource-packs` over vanilla; flat colours without assets. `run --render --screenshot` gives the real view, headless (`VK_EXT_headless_surface`) when there is no display
- **Scripts reload into running GOAP brains** (`crates/azaleajs-cli/src/watch.rs`, `azaleajs:goap` `reloadScripts`): folders polled every 500 ms; a changed module is re-imported as `<file>?reload=<n>` (the loader strips the suffix) and each brain rebuilds its domain
- **Two archetype flavours**: default is bounded and tidy (a miner stops after `maxBlocks`, a builder takes its blocks down); load (`loadDefaults`, `load: true` in a scenario or `-o load=true`) is endless tick-paced play for load tests (`azaleajs:routines`)
- **MCP server is a CLI module** (`crates/azaleajs-cli/src/mcp.rs`): only run as `azaleajs mcp` or `run --mcp-port`, shares the CLI's connection and run setup

## Known issues

- **Walks to a spot with no way search every tick** (up to 20 searches/s) until the engine's 15 s stall, by default. Failing after 1 s of empty searches was tried and reverted: searches can come back empty for over a second and still clear, which ended builders' approach walks and MCP `bot_path_to` before they began. Goal-pursuing bots (`survival`) set `player.noPathMillis`: their walks pass `retryOnNoPath: false` (the `goto` op's, azalea's `PathfinderOpts::retry_on_no_path`), so a search that finds no way at all, not even a partial one, ends the walk ('no path'; once more after a second when it ended at once, while the chunks round a bot that just arrived come in), and a goal that ended 'no path' or 'stalled' is not walked to again from about there for a minute (`player.unreachable`, 32 kept). Twenty of them searching for unreachable logs and tables were 2 to 4 cores of path search before
- **`rx` on the progress line is 0**: azalea does not expose bytes received
- **Load-flavour explorers often end a leg blocked** (legs of 48 to 128 blocks run past loaded chunks); they still load new chunks
