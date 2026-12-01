# Architecture

- Three layers: **azalea** (protocol, physics, path finding, world), a thin **engine** (hosts bots in an azalea ECS, hands events and state to scripts as JSON), **JavaScript** on QuickJS (all behaviour)
- `azaleajs:client` is azalea's `Client` in JS; Rust decides nothing about what a bot does, scripts decide nothing about packets

| Crate | What |
| --- | --- |
| `azaleajs-engine` | azalea ECS hosting, event conversion, ops, snapshots, stats, metrics, CPU screenshots |
| `azaleajs-js` | QuickJS runtime threads, module loader with the bundled `js/`, TypeScript stripper, runs and reports |
| `azaleajs-cli` | the `azaleajs` binary: commands, flags, MCP server, Prometheus exporter, script watcher |
| `azaleajs-handshake` | v1 handshake token signing (verifier in `handshake/`) |
| `azaleajs-render`, `-shaders`, `-assets` | optional Vulkan renderer (from azalea-graphics), its shaders, client assets |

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

## Module resolution

`import` resolves in this order (`crates/azaleajs-js/src/modules.rs`):

| Specifier | Resolves to |
| --- | --- |
| `events`, `fs`, `path` | bundled `azaleajs:` modules |
| `azaleajs:archetypes/x`, `scenarios/x`, `examples/x`, `types/x` | `js/<path>` |
| any other `azaleajs:<path>` | `js/azaleajs/<path>` |
| relative or absolute path | file relative to the importer (bundled modules: relative to the working folder) |

- Each `--scripts` folder is searched first with the same layout, so a user file replaces any bundled module (bundled files are compiled in with `include_dir!`)
- Missing extension tries `.js`, `.mjs`, `.ts`, `.mts`, then `index.*`; TypeScript is stripped with oxc at load (no lowering); JSON loads as a default export
- Archetypes and scenarios: bundled first, then each `--scripts` folder's `archetypes/` and `scenarios/`; a later one with the same id wins

## A run

1. **Plan**: every runtime imports `azaleajs:run`; runtime 0 resolves the spec (scenario name, file, ad hoc crowd, or `--mix` assigned by a golden-ratio sequence over the weights) and names bots `<prefix><index>`
2. **Join** (paced by Rust): bot `n` starts at least the join gap after bot `n - 1` (`--join-rate`, else the scenario's `joinEveryMillis`, else 100 ms)
   - `--max-logins`: also only while fewer logins are under way; the gap stretches while the login p99 is high
   - The runtime (`__azaleajs_startBot`) makes a `Player`, joins it, builds the archetype with options: group's over run's (`-o key=value`, `--seed`) over defaults (`loadDefaults` first in a load run: `optionsFor`)
   - `runArchetype`: setup, steps (padded to 250 ms, 1 s backoff after an error), teardown
3. **Play** until the duration after the last join started, or every bot finished (`Archetype.finish`), or everyone is offline (unless rejoins are due)
   - `--rejoin`: a dropped bot (or failed first join) comes back after the rejoin delay, give or take half; `--session`: bots also leave after a log-normal session and come back
4. **Stop** (duration up or first Ctrl-C): stop flag set; runtimes stop their bots, wait for their loops (20 s grace), quit
   - Runtime 0 runs the scenario's `after(report, bots)` with live bot records (another runtime's bot is its summary) and the shared report
   - Bot summaries added in plan order, then run totals (every counter, tps, rtt, login/path/plan latencies, peak CPU and RSS)
   - Report written (`--report`, else `.azaleajs/reports/`); summary table (or `--json`) printed

- Exit code: 0 passed, 1 failed or broke, 2 usage error (`common::Usage` and clap's own)
- stderr: start line, progress line, the first failed connects, disconnects with the server's reason, bad streams (`Stats::notes`); stdout: summary or JSON

## The handshake

- Offline-mode bots join as plain offline players; with `--handshake-secret` (or `AZALEAJS_HANDSHAKE_SECRET`) the server address in the handshake packet carries a signed token (`crates/azaleajs-handshake`):

```
<host>\u{1}<base64url(v1|<name>|<millis>|<hex HMAC-SHA256>)>
```

- A proxy or server running the verifier (`handshake/`) checks it and admits the bot without a Mojang session
- Signed per connection (`Admission::handshake_host`): every join and rejoin carries a fresh timestamp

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

## Tests

- `cargo test --workspace` (no server): handshake token against golden vectors; the report; module resolution, overrides and TypeScript; archetype loop and archetypes on a fake player; the mix; GOAP scripts; CLI flags, exit codes, signals and handshake packet; MCP server over lines and TCP
  - **Bot API on simulated bots** (`crates/azaleajs-js/tests/simulation.rs`): a networkless azalea connection in the real engine; packets in, JS events out, ops in, vanilla packets out
- `scripts/e2e.sh`: a pinned, sha1-checked vanilla 26.3 server and real bots (parts and options in the script's header)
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

- **Walks to a spot with no way search every tick** (up to 20 searches/s) until the engine's 15 s stall. Failing after 1 s of empty searches was tried and reverted: searches can come back empty for over a second and still clear, which ended builders' approach walks and MCP `bot_path_to` before they began
- **`rx` on the progress line is 0**: azalea does not expose bytes received
- **Load-flavour explorers often end a leg blocked** (legs of 48 to 128 blocks run past loaded chunks); they still load new chunks
