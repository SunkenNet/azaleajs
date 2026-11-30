# Architecture

azaleajs is three layers: **azalea** (protocol, physics, path finding, the world), a thin **engine** that hosts
bots in an azalea ECS and hands their events and state to scripts as JSON, and **JavaScript** (QuickJS) that holds
the behaviour, on azalea's own API: `azaleajs:client` is azalea's `Client` in JavaScript. The Rust side decides
nothing about what a bot does; the scripts decide nothing about packets.

```
                      azaleajs-cli (run / list / mcp / mcp-bridge / drive / types / assets)
                                         |
            +----------------------------+----------------------------+
            |                                                         |
   azaleajs-js: runtime threads (QuickJS)                    azaleajs-engine: one engine thread per runtime
   +-------------------------------+   ops (sync call)   +------------------------------+
   | runtime 0: bots 0, N, 2N ...  | ------------------> | engine 0: a bevy World       |
   | runtime 1: bots 1, N+1 ...    |   BotMsg channel    | (azalea ECS): its bots,      |
   | ...                           | <------------------ | chunks, schedule (60/20 Hz)  |
   +-------------------------------+  (events, ticks)    | engine 1, ... (same stats)   |
            |                                            +------------------------------+
   shared: report, stop flag, bot names,                 per-bot event converters on a small
   sent-text log, key/value store, HUD board            tokio pool; optional: azaleajs-render
```

| crate | what it is |
| --- | --- |
| `azaleajs-engine` | the engine: azalea ECS hosting, event conversion, ops, snapshots, stats, metrics, CPU screenshots |
| `azaleajs-js` | QuickJS runtime threads, the module loader with the bundled `js/`, the TypeScript stripper, runs and reports |
| `azaleajs-cli` | the `azaleajs` binary: commands, flags, the MCP server, the Prometheus exporter, the script watcher |
| `azaleajs-handshake` | the v1 bot handshake token (signing; the verifier lives in `handshake/`) |
| `azaleajs-render`, `azaleajs-shaders`, `azaleajs-assets` | the optional Vulkan renderer (from azalea-graphics), its shaders, the client assets |

## Threads

- **Engine threads** (`azaleajs-engine`): one per runtime thread, each a tokio `LocalSet` on its own small
  multi-threaded runtime (azalea needs `spawn_local` for its ECS runner). Each owns an azalea `App`:
  `azalea_client::DefaultPlugins` and `azalea::bot::DefaultBotPlugins`, plus the renderer's plugin when `--render` is
  on (then there is one engine, the one the window draws). The ECS runs `Update` at 60 Hz and `GameTick` at 20 Hz.
  Runtime `i` adds its bots to engine `i` with `Client::start_client`, so its bots in the same world share chunk
  storage. All engines add to one `Stats`. Why several: azalea reads every bot's socket (and decompresses its
  packets) and runs every bot's physics on its ECS thread, inside the ECS lock. One ECS keeps up with 100 busy bots,
  but at 200 its sockets' receive queues grew to megabytes and the server timed the earliest bots out; four ECS
  threads share the work. Networking writes run on azalea's bevy task pools (raised from 4 to up to 16 threads); path
  searches on bevy's compute pool.
- **Runtime threads** (`azaleajs-js`, `--threads N`): each owns one QuickJS runtime. A QuickJS runtime is `!Send`, so
  it never moves; each thread runs its own event loop: wait on its control channel, its bots' message channel and its
  earliest timer (crossbeam `select!` with a timeout), handle what came, run promise jobs until none are left. The
  bots of a run are dealt round-robin over the runtimes (bot `n` on runtime `n % threads`).
- **The main thread** paces the joins, prints the progress line, and (with `--render`) runs the winit window, which
  must be on the main thread.

## The bridge

Events go **engine to JS**; actions and reads go **JS to engine**.

- **Events.** azalea gives each bot an `mpsc` of `azalea::Event`s (with the `packet-event` feature: every
  clientbound packet). The engine's converter for that bot (`convert.rs`) turns them into events with a JSON payload,
  named as azalea names them: its `Event`s (`login`, `spawn`, `chat`, `tick`, `addPlayer`, `death`, `disconnect`,
  ...) and, for packets azalea has no event for, the clientbound packet (`setHealth`, `addEntity`, `blockUpdate`,
  `openScreen`, `sound`, `showDialog`, `commands`, ...), and sends them, with a `Tick` per game tick, over the bot's
  runtime's crossbeam channel. The converters run on the engine's tokio worker threads and read packets only; they
  never take the ECS lock, which the schedule holds for milliseconds at a time. What needs the ECS each tick (the
  `rtt` ping, the ticks given up) is a system at the end of the game tick (`measure.rs`); an observer there counts
  the position packets each bot sends and its body packets (`moves`: moves, player commands, player inputs), and the
  route searches' time is the planner time (`plan=` on the progress line).
- **Ticks are coalesced.** A tick is state, not an event: while a bot's `Tick` is still queued, later ticks only add
  to its count, which the runtime takes with a swap and hands to JS (`__azaleajs_tick(bot, count)`). A runtime that
  keeps up sees one `Tick` per game tick; one that fell behind finds one per bot, not one per tick, in its queue.
- **Snapshots.** Another end-of-tick system (`snapshot.rs`) copies what scripts read every tick (each bot's own
  state, every entity of each world, by chunk column) out of the ECS. The `state` and `entities` ops read the
  snapshot, not the ECS, so hundreds of bots reading `position()` and `entities()` every tick don't contend with the
  schedule; a script sees the world as of the last tick, as a vanilla client renders it. `client.entities()` reads
  the whole world's list once per tick per runtime (shared by its bots); `client.entity(id)`, which event handlers
  call for every sound, swing and new entity, reads that one entity (`entity` op, an id index in the snapshot) unless
  the bot's or the runtime's copy is already from this tick. Copying the world per event saturated the runtimes at
  800 bots: see Measurements.
- **Ops.** `__azaleajs.op(bot, name, json)` runs `azaleajs_engine::ops::call` right on the runtime thread, against the
  bot's `azalea::Client`. A `Client` is an `Arc` of the ECS lock and an entity id, so an op takes the lock for the
  length of one call (a query, or writing an azalea event) and never across an `await`. Reads (`state`, `entities`,
  `inventory`, `blockAt`, `findBlocks`, `raycast`) are snapshots in JSON; the JS side caches them per game tick
  (`client.position()` reads the bot's state at most once per tick). Op names are azalea's `Client` methods in
  camelCase (`walk`, `setDirection`, `mine`, `blockInteract`, `startUseItem`, `goto`, `disconnect`...).
- **Ops that take time** (`mine`, `goto`) return a pending check instead of a value. The runtime keeps it and runs
  it on each of that bot's `Tick` messages until it settles, then resolves the promise (`__azaleajs_resolve`).
  Checks count game ticks (`Client::ticks_connected`), not calls, so a busy runtime that handles several ticks at
  once doesn't time out early. A walk that gets no closer for 15 s gives up (`stalled`).
- **Shared state** across runtimes lives in `azaleajs_js::Shared`: the report (one `Mutex<Report>` all bots add to),
  the stop flag, the bot names, what bots typed (so a chat check skips a line that only echoes a bot), a key/value
  store (a crowd's rally point, squads' blackboards and claims) and the HUD board the renderer reads.

## Module resolution

`import` resolves in this order (`crates/azaleajs-js/src/modules.rs`):

1. **Node's `events`, `fs` and `path`** are bundled `azaleajs:` modules.
2. **`azaleajs:<path>`**: `azaleajs:archetypes/x`, `azaleajs:scenarios/x`, `azaleajs:examples/x` and
   `azaleajs:types/x` are `js/<that path>`, anything else is `js/azaleajs/<path>`. Each `--scripts` folder is
   searched first with the same layout, so a user file replaces any bundled module. The bundled files are compiled
   into the binary (`include_dir!`).
3. **Relative and absolute paths** are files, relative to the importing module (bundled modules resolve relative
   paths from the working folder). A missing extension tries `.js`, `.mjs`, `.ts`, `.mts`, then `index.*`.

TypeScript is stripped with oxc as the module loads (no lowering: QuickJS runs current JavaScript). JSON loads as a
default export. Archetypes and scenarios are found bundled first, then in each `--scripts` folder's `archetypes/`
and `scenarios/`; a later one with the same id replaces an earlier one.

## A run

1. Every runtime imports `azaleajs:run`. Runtime 0 plans: it resolves the spec (a scenario name, a file, an ad hoc
   crowd, or a `--mix` whose bots are assigned by a golden-ratio sequence over the weights) and names the bots
   `<prefix><index>`.
2. Rust paces the joins: bot `n` starts no sooner than the join gap (`--join-rate`, else the scenario's
   `joinEveryMillis`, else 100 ms) after bot `n - 1`; with `--max-logins` also only while fewer logins are under way,
   the gap stretching while the logins' p99 is high. Each planned bot goes to its runtime (`__azaleajs_startBot`),
   which makes a `Player`, joins it, builds the archetype with the group's options over the run's (`-o key=value`,
   `--seed`) over its defaults (`loadDefaults` first in a load run: `optionsFor`), and runs `runArchetype`: setup,
   steps (padded to 250 ms, 1 s backoff after an error), teardown.
3. The run lasts its duration after the last join started, or until every bot finished what it was run for
   (`Archetype.finish`), or until everyone is offline (unless bots are due to rejoin). With `--rejoin` a dropped bot
   (or a failed first join) comes back after the rejoin delay, give or take half; with `--session` bots also leave
   after a log-normal session and come back.
4. Stop: the stop flag is set (the duration is up, or the first Ctrl-C), every runtime stops its bots and waits for
   their loops (20 s grace), then quits them. Runtime 0 runs the scenario's `after(report, bots)` with the live bot
   records (its own bots' records; a bot of another runtime is its summary) and the run's shared report. Bot
   summaries are added in plan order, the run's totals (every counter, tps, rtt, login, path and plan latencies, peak
   CPU and RSS) are added, the report is written (`--report`, else `.azaleajs/reports/`), and the summary table (or
   `--json`) is printed. The exit code is 0 when the run passed, 1 when it failed or broke, 2 for a usage error
   (`common::Usage`, and clap's own).

What the run prints goes to stderr: the start line, the progress line, and a line for each of the first failed
connects, disconnects with the server's reason and bad streams (`Stats::notes`). stdout has the summary or the JSON.

## The handshake

A bot of an offline-mode run joins as a plain offline player. With `--handshake-secret` (or
`AZALEAJS_HANDSHAKE_SECRET`) it appends a signed token to the server address in its handshake packet:
`<host>\u{1}<base64url(v1|<name>|<millis>|<hex HMAC-SHA256>)>` (`crates/azaleajs-handshake`), which a proxy or
server running the verifier (`handshake/`) checks to admit it without a Mojang session. The engine signs it per
connection (`Admission::handshake_host`), so every join and rejoin carries a fresh timestamp.

## The azalea patch process

`vendor/azalea` is a git submodule of upstream azalea at a recorded commit (Minecraft 26.3), never edited by hand. The changes this client needs are patches in `patches/azalea/`, each saying why; today there are twelve:
`ChunkSectionPos: Hash` (the renderer's mesh keys); the 26.3 `ServerboundPlayerAction` ids (26.3 added
`CHANGE_DESTROY_DIRECTION` at 1, so azalea's finished dig reached the server as an abort; pinned by
`crates/azaleajs-engine/tests/protocol.rs`); accepting a server's code of conduct in the configuration phase (azalea
only logged it, so a bot stayed in configuration on a server with `enable-code-of-conduct`;
`crates/azaleajs-engine/tests/code_of_conduct.rs`); a `PacketReadErrorEvent` for a packet passed over and for a
stream that can't be read, which also ends that connection (`decode_skipped`, `bad_stream`;
`crates/azaleajs-engine/tests/read_errors.rs`); the A* node count (`path_nodes`) and the search's time (the path
latency) in `PathFoundEvent`; a stop that works when the search found no path (azalea ignored it then, so a walk to
an unreachable goal searched again every tick until the 15 s stall and after; `crates/azaleajs-js/tests/miner.rs`); a
disconnect that also cancels a connection still being made (azalea left that task running, so a bot let go during a
slow join logged in afterwards, held by nobody); stops handled before gotos in a frame (a brain that stops a step and
starts a walk in the same tick lost the walk's search); a tab-list resource updated by the entries that changed
(azalea copied a bot's whole tab list into it on every player-info packet: on a server of N bots, N copies of N
entries per join); a socket receive buffer set before connecting (`--rcvbuf`;
`crates/azaleajs-engine/tests/rcvbuf.rs`); and the path finder's own recalculations marked, so one queued before a stop
is dropped instead of setting the stopped goal again (a walk to an unreachable goal then ignored the stop now and then;
azalea's `a_stop_is_not_undone_by_a_pending_recalculation`). `scripts/patch-azalea.sh` resets the submodule to the recorded
commit and applies them in order (once: a stamp in the submodule's git dir records the commit and the patches it
patched for), failing loudly on any that no longer applies. `scripts/sync-azalea.sh [commit]` moves the submodule to
another upstream commit (main by default) and reapplies them; Dependabot opens that move as a weekly pull request.

## Tests

- `cargo test --workspace`, no server: the handshake token against golden vectors; the report; module resolution,
  overrides and TypeScript; **the bot API on simulated bots** (`crates/azaleajs-js/tests/simulation.rs`: a
  networkless azalea connection in the real engine, as azalea's simulation harness builds it: packets in, JS events
  out, ops in, the vanilla packets out); the archetype loop and the archetypes on a fake player; the mix; the GOAP
  scripts; the CLI's flags, exit codes, signals and handshake packet; the MCP server over lines and TCP.
- `scripts/e2e.sh`: a pinned, sha1-checked vanilla 26.3 server and real bots (see the script's header).

## Measurements

From `scripts/e2e.sh --only mix`: 200 bots, one of every archetype in turn, 4 runtime threads, joining at 20 a
second, 120 s, against a vanilla 26.3 server on the same machine:

| measure | value |
| --- | --- |
| machine | AMD Ryzen 9 9955HX (16 cores, 32 threads), 91 GB RAM |
| bots online | 200 of 200 joined; 238 joins (38 rejoins: hoppers and sessions), 0 problems |
| peak RSS (the one process) | 811 MB, about 4.1 MB a bot |
| peak CPU | 1,255 % of one core (about 12.5 of 32 threads) |
| client ticks | 4,000 a second (200 bots × 20) |
| joins | 273 ms mean, 768 ms worst |
| work, over the run | 768 blocks mined by miners, 216 placed by builders, 1,129 items picked up, 2,189 blocks explored |

The server, not the bots, was the limit, at 11 to 15 TPS under 200 busy players, with a round trip of 3.6 ms mean,
24.6 ms worst. Runs of the same mix have measured 662 to 837 MB and 426 to 1,297 % CPU; the spread is other work on
the machine.

From `scripts/e2e.sh --only scale`: one `azaleajs mcp` process, 2,100 bots (`idle:9,wanderer:1`), each run to its
own vanilla 26.3 server on the same machine, 8 runtime threads a run, 4 joins a second per server, 300 s of play:
2,100 of 2,100 joined and stayed, 0 problems, peak 4,049 MB and 1,100 % CPU. At 700 players a vanilla server here can
fall behind for good (a 300 s tick in `ChunkMap$TrackedEntity`, every move checked against every player), with the
bot process at 2,100 online, 4.3 GB and about 740 % CPU throughout.

| measure | `client.entity(id)` copying the world | reading one entity |
| --- | --- | --- |
| bots joined | 1,425 of 2,100 (`join-failed: did not spawn within 30 s`) | 2,100 of 2,100, all stayed, 0 problems |
| peak online, RSS, CPU | 1,960; 11.7 GB; 2,127 % | 2,100; 3.9 GB; 1,245 % |
| runtime queues (all 24) | 3.4 million messages at t=150, growing 60,000 a second | at most 3,300 while joining, at most 600 after |
| runtime time on `addEntity` | 8 ms an event, 17-19 s a second | about 20 µs an event, at most 114 ms a second |
| CPU at 2,100 online (steady) | n/a | ECS systems on bevy's compute pool 7.2 cores, runtimes 1.7, engine threads 1.5 |

`AZALEAJS_DIAG=1` prints the queues and each runtime's time per message kind every 5 s (the scale part keeps the
process's stderr in `run/e2e/scale.err`).

## Design choices

- **azalea's API.** Scripts get azalea's `Client` (`azaleajs:client`), its events and goals. The `Player` verbs
  archetypes use are built on it, and `player.bot` is a small mineflayer-shaped facade for code written against
  mineflayer's names; there is no mineflayer, mineflayer-pathfinder or minecraft-data underneath.
- **azalea's auto-reconnect is off.** azalea rejoins any disconnected client 5 s later under the same entity; the run
  owns that decision (`--rejoin`, sessions, hoppers), and with both on, the two connections kick each other ("You
  logged in from another location").
- **rquickjs.** It meets every need (ES modules, promises, a custom loader).
- **A run's bots are dealt round-robin over runtimes**, not by load: placement happens before anyone has joined.
- **Simulated bots run in the real engine** rather than in azalea's `Simulation` struct, which owns its `World`
  outright while the engine and every `Client` need the shared `Arc<RwLock<World>>`. They are built from the same
  pieces (`RawConnection::new_networkless`, the same registry, login and chunk packets), and the tests exercise the
  real path (engine, converter, runtime, JS).
- **`mc_screenshot` ray-casts on the CPU** (`azaleajs_engine::screenshot`, `textures`): each block state's model
  from the client assets (azaleajs-assets; fetched on first use), textured, tinted and cut out, with
  `--resource-packs` laid over vanilla's textures; flat colours only when the assets cannot be had. The Vulkan
  renderer gives the real view (`run --render --screenshot`).
- **Scripts reload into running GOAP brains** (`crates/azaleajs-cli/src/watch.rs`, azaleajs:goap `reloadScripts`):
  the folders are polled every 500 ms; a changed module is imported again under `<file>?reload=<n>` (QuickJS keeps a
  module by its name; the loader strips the suffix), and each brain rebuilds its domain.
- **Archetypes have two flavours**: the default (bounded and tidy: a miner stops after `maxBlocks`, a builder takes
  its blocks down) and the load flavour (`loadDefaults`, `load: true` in a scenario or `-o load=true`: endless,
  tick-paced play on the keys for load tests, `azaleajs:routines`).
- **The MCP server is a module of the CLI** (`crates/azaleajs-cli/src/mcp.rs`): it is only ever run as `azaleajs mcp`
  (or `run --mcp-port`) and shares the CLI's connection and run setup.
- **The renderer runs headless** (`VK_EXT_headless_surface`) when there is no display, so screenshots work on a
  machine with only SSH sessions.

## Known issues

- **Walks at a spot with no way search every tick.** azalea searches again each tick while a goal stands, so a walk
  whose searches find no way (a log inside a tree, a target in a cliff) spends up to 20 searches a second until the
  engine's 15 s stall. Failing after 1 s of empty searches was tried and reverted: azalea's searches can come back
  empty for over a second and still clear (a bot standing where the search cannot start), and builders' approach
  walks and the MCP `bot_path_to` walk then ended before they began.
- **`rx` on the progress line is 0**: azalea does not expose bytes received.
- **Load-flavour explorers often end a leg blocked** (their legs of 48 to 128 blocks run past the loaded chunks);
  they still load new chunks.
