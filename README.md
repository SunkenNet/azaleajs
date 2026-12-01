<img src="assets/icon.svg" width="64" height="64" alt="">

# azaleajs

Minecraft bots on [azalea](https://github.com/azalea-rs/azalea), scripted in JavaScript or TypeScript. One binary runs one bot or thousands.

## What it is for

- **Capacity stress tests**: crowds of broad archetypes whose goals the gamemode defines; the default, `survival`, plays through full vanilla gameplay
- **Agent-written tests**: an MCP server so a coding agent writes a script for one feature, runs it, and A/B tests builds by their reports

## What it does

- Protocol, physics and path finding from azalea (Rust, Minecraft 26.3); behaviour in JS/TS on embedded QuickJS
- 34 bundled archetypes (wanderers, miners, builders, fighters, chatters, fuzzers, GOAP brains, squads) and scenarios
- Report that fails the run on problems a player should never see; Prometheus exporter
- MCP server so an agent can write scripts, run bots, read reports and drive a player by hand
- Optional Vulkan window that follows the bots (from [azalea-graphics](https://github.com/urisinger/azalea-graphics))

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
azaleajs run survival:200 --duration 10m           # stress: 200 bots playing vanilla survival
azaleajs list                                      # archetypes and scenarios
azaleajs run wanderer:3,miner:2                    # ad hoc crowd on localhost:25565 for 60 s
azaleajs run smoke --server play.example.net       # bundled scenario
azaleajs run --mix wanderer:30,miner:15,fighter:10 --count 500 --threads 8 --join-rate 25 --duration 10m
azaleajs run ./my-scenario.js                      # your own scenario, archetype or script
```

- The server needs `online-mode=false`, or the handshake verifier (see below)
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
- `-o key=value`: archetype option, e.g. `-o radius=8`, `-o load=true` for the load-test flavour
- `--scripts DIR`: your archetypes/scenarios, searched before the bundled ones
- `--json`, `--report FILE`, `--prometheus-port N`, `--mcp-port N`; the rest: `azaleajs run --help`

## Archetypes, scenarios and scripts

- `azaleajs list` shows every archetype and scenario; sources in `js/archetypes/` and `js/scenarios/` to copy
- A scenario is a module whose default export lists the bots (`bots`, `duration`, `allow`, `checks`)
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

## Online-mode servers (handshake)

- Install the verifier on the server or proxy (Velocity, Paper, Fabric): [handshake/README.md](handshake/README.md)
- Give the bots the same secret: `AZALEAJS_HANDSHAKE_SECRET=...` or `--handshake-secret`
- Token format: [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md#the-handshake)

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
