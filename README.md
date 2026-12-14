<img src="assets/icon.svg" width="64" height="64" alt="">

# azaleajs

Minecraft bots on [azalea](https://github.com/azalea-rs/azalea), scripted in JavaScript or TypeScript. One binary runs one bot or thousands.

## What it is for

- **Capacity stress tests**: crowds of broad archetypes whose goals the gamemode defines; the default, `survival`, starts from nothing on a stock server (no commands) and works up a story line: a home away from spawn, wooden, stone and iron tools, food (it runs animals down), a furnace, a shield, a shelter and a bed of any colour, the night under cover on a schedule (home toward evening, dug in or in its shelter from dusk), back for its things after a death; between those, the overworld's living: a chest at home (the surplus in, its kit back out after a death), a field by water (tilled, planted, harvested), fishing, trading with villagers for emeralds, looting the structures it recognises, breeding and taming, enchanting, a base's fixtures (doors, levers, pistons, minecarts, signs, books), new biomes, an advancement's small feats; every other goal it has gets a small weight. The report counts how far each bot got, its advancements, deaths by cause, stalls by state (`survival.stuck.<state>`) and has a `facets` section (attempted, achieved, never attempted; biomes, structures, breeding and trades from what the goals saw). The nether, the end and the late game are not covered yet: `js/goals/pending.txt` lists what is left, by wave
- **Agent-written tests**: an MCP server so a coding agent writes a script for one feature, runs it, and A/B tests builds by their reports

## What it does

- Protocol, physics and path finding from azalea (Rust, Minecraft 26.3); behaviour in JS/TS on embedded QuickJS
- 35 bundled archetypes (survival, wanderers, miners, builders, fighters, chatters, fuzzers, GOAP brains, squads) and scenarios
- Goals per facet of vanilla (`js/goals/`), an archetype only weighting them; a need-tree that gets any item from what a bot has and sees; perception by class and tier (one shared table, `js/classes/`), bounded memory, a world scan, and reflexes (`js/reactions/`: fuses, lava, drowning, fire, starving, edges, a shield up, fallen gravel, fighting back). All ordinary script files a `--scripts` folder can leave out, change or add to
- Game data from the vanilla server jar (recipes, loot tables, tags, advancements) and skills on top of it: craft, smelt, best tool, mine and collect, dig, build, chests, sleep, chase a mob down (`azaleajs:skills`)
- Report that fails the run on problems a player should never see; Prometheus exporter
- MCP server so an agent can write scripts, run bots, read reports and drive a player by hand
- Optional Vulkan window that follows the bots (from [azalea-graphics](https://github.com/urisinger/azalea-graphics))

## Headless Bedrock testing

Use `--edition bedrock` to drive an offline, loopback Bedrock Dedicated Server with the same JS/TS host. Each
player runs a hidden [Cinnabar](https://github.com/cinnabar-mc/cinnabar) client. Capture the rendered HUD,
terrain and pack effects, or assert MoLang motion from `client.bedrockState().particles`.

After reviewing the [Minecraft EULA](https://www.minecraft.net/eula) and Cinnabar's
[noncommercial license](https://github.com/cinnabar-mc/cinnabar/blob/dev/LICENSE), run the Linux example with
`scripts/test-bedrock.sh --accept-eula`. It starts a fresh BDS, runs the orbit fixture and writes the PNGs
and report to `.azaleajs/media/`. See [Bedrock setup and scripting](docs/BEDROCK.md) for prerequisites,
video capture, MCP tools and current limitations. Java remains the default.

## Install

```sh
# Linux / macOS
curl -fsSL https://github.com/SunkenNet/azaleajs/releases/latest/download/install.sh | sh
# Windows (cmd)
curl -fsSL -o "%TEMP%\azaleajs-install.cmd" https://github.com/SunkenNet/azaleajs/releases/latest/download/install.cmd && "%TEMP%\azaleajs-install.cmd"
```

- Checks the binary against the release's `SHA256SUMS`
- Installs to `~/.local/bin` or `%LOCALAPPDATA%\azaleajs\bin` and adds it to PATH
- `azaleajs update` updates (`--check` only reports); a daily update notice is off with `AZALEAJS_NO_UPDATE_CHECK=1`
- Registers the MCP server with the coding agents it finds (`azaleajs mcp install`); off with `AZALEAJS_NO_MCP=1`
- Env vars: `AZALEAJS_VERSION`, `AZALEAJS_INSTALL_DIR`, `AZALEAJS_NO_MODIFY_PATH=1`

## Quick start

```sh
azaleajs                                           # the command shell (in a terminal)
azaleajs run survival:200 --duration 10m           # stress: 200 bots playing survival from nothing
azaleajs list                                      # archetypes and scenarios
azaleajs run wanderer:3,miner:2                    # ad hoc crowd on localhost:25565 for 60 s
azaleajs run smoke --server play.example.net       # bundled scenario
azaleajs run --mix wanderer:30,miner:15,fighter:10 --count 500 --threads 8 --join-rate 25 --duration 10m
azaleajs run ./my-scenario.js                      # your own scenario, archetype or script
```

- The server needs `online-mode=false` (or give the bots accounts: `--auth microsoft --email ...`)
- Report goes to `.azaleajs/reports/`; exit status 0 passed, 1 failed, 2 bad command line

## Shell

- Bare `azaleajs` in a terminal: full-screen shell that takes the commands below without the `azaleajs` prefix
- Colours commands, flags, archetype and scenario names, numbers and paths as you type; red is unknown
- Tab completes (commands, flags, names, files); the flag under the cursor is explained below the line
- Several runs at once, each with a status line; Ctrl-C or `stop [n|all]` ends a run gracefully (report written), twice kills it
- Up/Down history, PgUp/PgDn scroll, `help`, `jobs`, `clear`, Ctrl-D or `exit` leaves
- `azaleajs -p "run smoke --duration 30s"` runs one shell line without the shell
- Bare `azaleajs` without a terminal prints the help and exits 2

## Commands

| Command | What |
| --- | --- |
| (none) | Command shell |
| `-p "<line>"` | One shell line, no shell |
| `run` | Run bots and report |
| `list` | Archetypes and scenarios |
| `mcp` | MCP server over stdio |
| `mcp install` / `mcp uninstall` | Register the MCP server with your coding agents |
| `mcp-bridge --port N` | Connect stdio to a running `run --mcp-port N` |
| `drive` | One player over a JSON-lines control channel |
| `types` | TypeScript types for scripts |
| `assets fetch` | Client assets for the renderer |
| `update` | Install the latest release |

## Common `run` flags

- `--server HOST[:PORT]` (or `AZALEAJS_SERVER`), default `localhost:25565`
- `--count N` / `-n N`, `--threads N` (default 4), `--duration D` (default 60s), `--join-rate R` (default 10/s)
- `--ramp BOTS:EVERY` (e.g. `25:2m`): join in steps of BOTS every EVERY until `--count`; `--hold D` how long the full crowd plays after the last join started (default one step); with a ramp `--duration` limits the whole run
- `--sprint`: tick as fast as the server's lockstep lets the bots (a server with a `ticksync` lockstep plugin) instead of every 50 ms; every time in the run is virtual, 50 ms a game tick, and the report gives virtual and wall time and the speed-up; fails at once against a server that does not lockstep ([docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) "Sprint")
- `--curve-every D` (default 5s): a curve sample per interval into the report (`curve`) and a CSV beside it, `0` for none
- `-o key=value`: archetype option, e.g. `-o radius=8`, `-o load=true` for the load-test flavour
- `--scripts DIR`: your archetypes/scenarios, searched before the bundled ones
- `--json`, `--report FILE`, `--prometheus-port N`, `--mcp-port N`; the rest: `azaleajs run --help`

## Capacity runs

```sh
azaleajs run --mix idle:9,wanderer:1 --count 300 --ramp 25:2m --hold 10m --server host:port
scripts/capacity.sh --kinds vanilla,paper,purpur --count 200 --ramp 20:2m      # each kind in turn, one chart
```

- A ramp adds BOTS bots every EVERY (step k starts k x EVERY after the first join); within a step the join gap and `--max-logins` pace the logins; a crowd's groups are interleaved so each step has the crowd's shares
- The curve (report `curve`, CSV `<report>.csv`), one row per interval: `t, step, target, started, online, tps, rtt_p50_ms, rtt_p99_ms, ack_p50_ms, ack_p99_ms, logins, login_p99_ms, kicks_timeout, kicks_refused, kicks_other, failed_connects, disconnects, deaths, client_tick_p99_ms, ticks_given_up, client_behind, cpu_percent, rss_mb`
- Every number is for its interval (`online` and `rss_mb` are the value at its end); an empty cell is nothing measured; `kicks_refused` is the server full or throttling logins
- `client_behind` = 1: the client gave up ticks or a client tick took over 50 ms; read that sample's server numbers with care
- A scenario takes `ramp: '25:2m'` or `ramp: { bots: 25, every: '2m', hold: '10m' }`; MCP `bots_run`/`bots_play` take `ramp` and `hold_seconds` (a whole run of at most an hour), and `sprint`
- `scripts/capacity.sh`: same seed, fresh world, stock `server.properties` (`online-mode=false`, port, `max-players`, seed; no console commands), one server at a time; `SERVER_KIND` in `scripts/server.sh` is `vanilla`, `paper`, `folia`, `purpur`, `fabric` or a jar path; writes `run/capacity/<time>/chart.html` (players against TPS and against ping, a line per kind)
- No pass or fail: the curve is recorded

## Archetypes, scenarios and scripts

- `azaleajs list` shows every archetype and scenario; sources in `js/archetypes/` and `js/scenarios/` to copy
- A scenario is a module whose default export lists the bots (`bots`, `duration`, `allow`, `checks`)
- Goals (`js/goals/<facet>/`), reactions (`js/reactions/`) and class rules (`js/classes/`) are found the same way; a goal-pursuing archetype only weights them: `static goals = [{ facet: 'story', weight: 10 }, { goal: 'obtain', weight: 2, params: { item: 'bread' } }, { rest: 0.05 }]`, overridable per run with `-o obtain.item=cake -o hunt.weight=3`
- MCP `bot_goals`, `bot_current`, `bot_set_goal` (with `params`) and `bot_clear_goal` work on such bots
- Scripts are ES modules or TypeScript; a bot is azalea's `Client`:

```js
import { Client, RadiusGoal } from 'azaleajs:client';

const client = Client.join({ username: 'Steve', address: 'localhost:25565' });
client.on('chat', async (packet) => {
  if (packet.content !== 'come') return;
  const player = client.nearestEntity((entity) => entity.username === packet.sender);
  if (player) await client.goto(new RadiusGoal(player.position, 2));
});
```

- `azaleajs types -o azaleajs.d.ts` writes the types for your editor; examples in `examples/` and `js/examples/` (GOAP)

## MCP server

```sh
azaleajs mcp install --dry-run                     # what it would run and write
azaleajs mcp install                               # every agent found here
azaleajs mcp install --agent claude,cursor -- --server play.example.net --scripts ./my-scripts
azaleajs mcp uninstall
```

- Agents: Claude Code and Codex (through their own `mcp add`), opencode, Cursor, Claude Desktop (their JSON config)
- Config files keep their key order and comments; a file that cannot be edited safely is left alone, with what to add by hand
- `--agent a,b` names agents (`claude`, `codex`, `opencode`, `cursor`, `claude-desktop`); arguments after `--` go to `azaleajs mcp`
- The registered server sleeps: no scripts folder, watcher or engine until the first tool call
- Tools: `script_*` (read/write scripts), `bots_*` (run, status, report), GOAP inspection, `mc_*` (drive one player, screenshots)
- On a live run: `run --mcp-port N`, then `azaleajs mcp-bridge --port N`; `azaleajs drive` for non-MCP programs

## Java CPU screenshots

Manual Java MCP players request 32 chunks by default. Set `--view-distance` to override it. Crowd runs
still default to four. `mc_screenshot` uses a 70° vertical field of view and traces up to 512 blocks.
The server controls which chunks arrive. Read the JSON line after the PNG description before judging a view.

- Set `tab: true` in Java `mc_screenshot` to overlay the listed roster, header and footer. The CPU
  approximation draws styled display names, ping bars and heads in alphabetical order. Missing
  skin textures fall back to the cached default player.
  `tabBossGapPixels` measures from the bottom of the last visible boss bar to the first Tab
  glyph or player row. Negative values flag overlap. It is null unless both layers are present.
  Profiles sent with listing disabled remain available for skin rendering. The HUD skips them.
  `glowingPlayers` counts player outlines in range. Outlines use white without team colours.
- `loadedColumns` counts columns in the player's snapshot. `nearestMissingColumnChebyshevChunks` is the first
  square ring with a missing column, including ring zero for a missing camera chunk. A null value means the
  entire sampled square is loaded. Wait for streaming to settle before comparing frames.
- `solidLeafPlanes` counts fully leaf-covered 16 × 16 cross sections on all three axes across the snapshot.
  Inspect `inspectSectionOrigins` for possible palette damage, including outside the camera view. Deliberate
  hedges can match. A clean result only covers loaded sections and this specific failure pattern.
- `onScreen` lists up to 64 projected text displays with pixel bounds, clipping and pixels visible against
  terrain and entities. `potentialOverlaps` flags intersecting rectangles including the approximate sidebar
  and boss bars. Padding and transparent pixels can cause false positives.
- Save 64×64 wide player skins as `<texture hash>.png` in `~/.cache/azaleajs/skins` or set
  `AZALEAJS_SKIN_CACHE` to your own folder. The renderer matches the profile against local files and
  applies each outer layer according to the received avatar flags.
  `profileSkinPlayers` counts supported profiles in range, `cachedSkinPlayers` counts successful matches,
  `outerSkinPlayers` counts matches with the hat and all clothing layers enabled by the server,
  and `defaultSkinPlayers` counts all fallbacks, including slim profiles.
- The CPU view uses vanilla bitmap glyphs, standing players, boxes for other entities and styled Java sidebar display names.
  Team-only prefixes, score suffixes and boss bars use plain text.
  Custom fonts, poses, item models, menus and animation interpolation need a client
  check. Use `mc_window` and `mc_hud` for state. A single screenshot samples the latest entity metadata.

## Renderer

```sh
cargo build --release -p azaleajs-cli --features render
azaleajs assets fetch
azaleajs run wanderer:3 --render                   # Tab cycles bots, F5 camera
```

- Needs a Vulkan driver; `--screenshot shot.png` saves a frame, headless when there is no display

## Build from source

```sh
git clone --recursive https://github.com/SunkenNet/azaleajs && cd azaleajs
scripts/patch-azalea.sh                            # after cloning and after any pull that moves vendor/azalea
cargo build --release -p azaleajs-cli              # target/release/azaleajs
```

- Rust nightly comes from `rust-toolchain.toml`; architecture, azalea patches and tests: [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)
- GameTest harness: [gametest/README.md](gametest/README.md)

## License

MIT (`LICENSE`).

- [azalea](https://github.com/azalea-rs/azalea) by mat and contributors, MIT (`vendor/azalea/LICENSE.md`): protocol, physics, path finding and world, vendored with the patches in `patches/azalea/`
- [azalea-graphics](https://github.com/urisinger/azalea-graphics) by urisinger, MIT (`crates/azaleajs-render/LICENSE-azalea-graphics.md`): renderer, shaders and asset loader, ported to current azalea
