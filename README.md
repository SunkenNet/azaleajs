<img src="assets/icon.svg" width="64" height="64" alt="">

# azaleajs

Minecraft bots on [azalea](https://github.com/azalea-rs/azalea), scripted in JavaScript or TypeScript. One binary,
`azaleajs`, runs anything from one scripted bot to thousands of players in one process, for load tests, gamemode
tests and agents:

- **the protocol, physics and path finding are azalea's** (Rust, Minecraft 26.3), one ECS per runtime thread;
- **the behaviour is JavaScript** on azalea's own `Client` (`import { Client } from 'azaleajs:client'`: azalea's
  methods, events and goals), run by embedded QuickJS on as many runtime threads as you ask for;
- **34 archetypes ship bundled** (wanderers, miners, builders, fighters, chatters, fuzzers, GOAP brains, squads...),
  with scenarios, chat checks and a report that fails the run on anything a player should never see;
- **metrics**: a progress line, run totals in the report, and a Prometheus exporter;
- **an MCP server** lets an agent read the bundled scripts as worked examples, write its own, start bots, watch them
  and read the report, and drive a player by hand;
- **an optional Vulkan window** (from [azalea-graphics](https://github.com/urisinger/azalea-graphics)) follows the
  bots, with a HUD of what each one is doing.

## Install

```sh
# Linux and macOS: the build for this machine into ~/.local/bin, which goes on PATH in your shell's startup file
curl -fsSL https://github.com/SunkenNet/azaleajs/releases/latest/download/install.sh | sh

# Windows (PowerShell): into %LOCALAPPDATA%\azaleajs\bin, which goes on your user PATH
irm https://github.com/SunkenNet/azaleajs/releases/latest/download/install.ps1 | iex
```

The installer checks the binary against the release's `SHA256SUMS`. `sh -s -- --version 0.2.0` picks a release,
`--dir` another directory and `--no-modify-path` leaves your shell files alone (or `AZALEAJS_VERSION`,
`AZALEAJS_INSTALL_DIR`, `AZALEAJS_NO_MODIFY_PATH=1`). While the repository is private, the download needs the GitHub
CLI logged in (`gh auth login`) or `GITHUB_TOKEN`, and the one-liners above need a local copy of the script.

Once a day `azaleajs` asks GitHub, in the background, whether a newer release is out, and says so on stderr when the
command ends; `azaleajs update` installs it (checked against `SHA256SUMS`, in place of the running binary), `azaleajs
update --check` only reports. `AZALEAJS_NO_UPDATE_CHECK=1` turns the check off; it is off under CI, when stderr is not
a terminal, and for `mcp`, `mcp-bridge` and `drive`.

From source (Rust nightly comes from rust-toolchain.toml; azalea is a submodule with our patches on top):

```sh
git clone --recursive https://github.com/SunkenNet/azaleajs && cd azaleajs
scripts/patch-azalea.sh                     # after cloning and after any pull that moves vendor/azalea
cargo build --release -p azaleajs-cli       # target/release/azaleajs
```

## Quick start

```sh
azaleajs list                                       # archetypes and scenarios
azaleajs run wanderer:3,miner:2                     # an ad hoc crowd on localhost:25565 for 60 s
azaleajs run smoke --server play.example.net        # a bundled scenario
azaleajs run --mix wanderer:30,miner:15,fighter:10 --count 500 --threads 8 --join-rate 25 --duration 10m
azaleajs run ./my-scenario.js --duration 2m         # a scenario file
azaleajs run examples/echo-bot.js                   # a script that makes its own bots on azalea's Client
```

The server needs `online-mode=false`, or a proxy or plugin running the handshake verifier (below).

## The command line

```
azaleajs run [SPEC] [--mix A:W,...] [flags]   run bots and report
azaleajs list [--scripts DIR] [--json]        the archetypes and scenarios
azaleajs mcp [flags]                          an MCP server over stdio
azaleajs mcp-bridge --port N                  stdio to a running run's MCP port
azaleajs drive [--name NAME] [--listen PORT]  one player over a JSON-lines control channel
azaleajs types [-o FILE]                      the TypeScript types for scripts
azaleajs assets fetch                         the client assets for the renderer
```

`SPEC` is a scenario name, an ad hoc crowd `archetype[:count],...`, or a `.js`/`.ts` file (a scenario, an archetype
class, or a script that makes its own bots). Instead of a spec, `--mix archetype:weight,...` with `--count N` deals
N bots over the weights (a golden-ratio sequence, so any N is close to the proportions).

| flag | default | what |
| --- | --- | --- |
| `--server HOST[:PORT]` | `AZALEAJS_SERVER`, else `localhost:25565` | where the bots go (a scenario's `server` applies when none is given) |
| `--handshake-secret S` | `AZALEAJS_HANDSHAKE_SECRET` | sign the v1 bot handshake (hex or base64) |
| `--handshake-host H` | the server's host | the host sent in the handshake (virtual hosts) |
| `--auth microsoft --email E` | offline | log in with a Microsoft account (device code, cached) |
| `--count N`, `-n N` | 1 | bots for `--mix` or a file archetype, or per crowd item without a count |
| `--threads N` | 4 | runtime threads, each with an engine of its own |
| `--duration D` | the scenario's, else 60s | how long the bots play once the last one started joining |
| `--join-rate R` | the scenario's, else 10 | logins a second |
| `--max-logins N` | none | at most N logins under way; the gap stretches while the server is slow to let bots in |
| `--name PREFIX` | `bot_` | the bots are `<prefix><index>`: bot_0, bot_1, ... |
| `--seed N` | none | every bot its own random stream, the same from run to run |
| `--rejoin D` | none | a dropped bot (or a failed first join) comes back after about D; drops are counted, not problems |
| `--session D` | none | with `--rejoin`: bots leave after about D (log-normal) and come back |
| `-o key=value` | | any archetype option (the value parsed as JSON when it can be) |
| `--scripts DIR` | | folders searched before the bundled scripts (`archetypes/`, `scenarios/`, `azaleajs/<module>`) |
| `--watch` | | reload an edited script into the running GOAP brains |
| `--view-distance N` | 4 | the render distance sent to the server |
| `--report FILE` | `.azaleajs/reports/<run>-<time>.json` | the JSON report |
| `--json` | | print the report as JSON instead of the summary table |
| `--quiet`, `--progress-every D` | 5s | no progress line, or how often |
| `--ping-every D` | 5s | each bot's pings for rtt (0: none) |
| `--rcvbuf BYTES` | the system's | SO_RCVBUF on every bot socket |
| `--prometheus-port N` | | the run's metrics at `http://0.0.0.0:N/metrics` (`azaleajs_*`) |
| `--mcp-port N` | | the MCP tools over TCP on this run (`azaleajs mcp-bridge --port N` attaches stdio) |
| `--render`, `--screenshot PNG`, `--exit-after-frames N`, `--assets DIR` | | the window (below) |

Durations are `90s`, `2m`, `1h`, `500ms` or plain seconds. `azaleajs run --help` lists every flag.

What a run prints: on stderr the start line, a progress line every 5 s (`t=30s online=200 joined=200 lost=0 kicks=0
errors=0 tps=19.8 rtt=1.2/4.0ms login_p99=310ms moves=3900/s ...`) and a line for each of the first failed connects,
disconnects and bad streams; on stdout the summary table (every bot, the counters, timings and problems) and the
report's path, or the JSON with `--json`. The report also carries the run's totals: every counter, the server's tick
rate, rtt and login, path and plan latencies, peak CPU and memory.

Exit status: 0 when the run passed (no problem outside the scenario's `allow`), 1 when it failed or something broke,
2 for a command line error. The first Ctrl-C (or SIGTERM) stops the run gracefully and still reports; a second ends
the process at once.

`AZALEAJS_LOG` sets the log filter (tracing's syntax), `AZALEAJS_DIAG=1` prints the runtimes' queues every 5 s.

## Archetypes and scenarios

An archetype is a play style a bot runs in a loop (`setup`, `step` until the run ends, `teardown`). `azaleajs list`
shows them all; among them:

- **players**: `wanderer`, `explorer`, `miner`, `lumberjack`, `builder`, `gatherer`, `eat`, `chatter`, `socialite`,
  `casual` (a realistic mix), `idler`, `idle`, `afk`;
- **fighting**: `fighter`, `brawler`, `hunter`, `flee`, `hide`, `investigate`, `survivor`, `scout`;
- **testing a server**: `clicker` (every item, NPC and menu), `commander` (every command), `fuzzer` (command arguments
  and tab completion), `chaos` (odd and invalid input), `hopper` (leaves and rejoins);
- **groups**: `follower`, `crowd` (gathers at a rally point), `squad` (squads build and defend a shelter);
- **planners**: `goap` and `autonomous` (GOAP brains with profiles `default`, `forager`, `skirmisher`), `survival`
  and `roam` (planned roaming), `random-walk`.

Options go with `-o` (`-o radius=8`, `-o chatEvery=30`, `-o profile=forager`, `-o 'profiles=["forager","skirmisher"]'`
round-robin, `-o target=100,64,-20`). Most archetypes have a second, **load flavour** for load tests (endless,
tick-paced play on the keys: miners tunnel, builders never clean up, explorers range far), chosen with `-o load=true`
or a scenario's `load: true`.

A scenario is a module whose default export lists the bots:

```js
// scenarios/lunch-rush.js (run it with: azaleajs run lunch-rush --scripts .)
export default {
  description: 'the cafe at noon',
  duration: '2m',                         // after the last join
  joinEveryMillis: 500,
  bots: [
    { archetype: 'socialite', count: 10 },
    { archetype: 'clicker', count: 2, options: { skip: ['spawn'] } },
  ],
  allow: ['silent-command'],              // problem kinds that do not fail the run
  checks: [{ id: 'npe', description: 'a stack trace in chat', pattern: /NullPointerException/ }],
  async after(report, bots) {             // checks once the bots stopped
    if (bots.filter((bot) => bot.joined).length < 12) report.problem('missing', 'after', 'not everyone got in');
  },
};
```

The bundled scenarios: `smoke` (every command, every menu and bad input), `everything` (one bot of every archetype),
`play-styles` and `bench-50` (load runs), `goap-squads` (squads and GOAP brains).

## Writing scripts

A script is an ES module (`.js`, `.mjs`) or TypeScript (`.ts`, types stripped as it loads). A bot is azalea's
`Client`, with azalea's names:

```js
import { Client, RadiusGoal } from 'azaleajs:client';

const client = Client.join({ username: 'Steve', address: 'localhost:25565' });
client.on('chat', async (packet) => {
  if (packet.content !== 'come') return;
  const player = client.nearestEntity((entity) => entity.username === packet.sender);
  if (player) await client.goto(new RadiusGoal(player.position, 2));
});
client.on('spawn', async () => {
  const log = client.world().findBlock(['oak_log'], { maxDistance: 16 });
  if (log && client.canMine(log)) await client.mine(log.position);
});
```

An archetype is a play style the run loop drives, with the `Player` verbs on top of the client:

```js
// archetypes/pacer.js (run it with: azaleajs run pacer:3 --scripts .)
import { Archetype } from 'azaleajs:archetype';

export class Pacer extends Archetype {
  static id = 'pacer';
  static description = 'walks back and forth near its spawn';
  static defaults = { radius: 6 };

  async step() {
    const point = this.player.randomPointNear(this.options.radius, this.home);
    const outcome = await this.act('walk', () => this.player.gotoXZ(point.x, point.z, 1, 10000));
    this.count(outcome === 'arrived' ? 'arrived' : 'gave-up');
    await this.pause(1000);
  }
}
```

- `azaleajs:client` is the bot itself (azalea's `Client`: `position()`, `walk()`, `lookAt()`, `mine()`, `attack()`,
  `goto(goal)`, `inventory()`, `world().getBlockState()`..., events `spawn`, `chat`, `tick`, `death`,
  `disconnect` and the packets: `setHealth`, `addEntity`, `blockUpdate`, `openScreen`...). `azaleajs:player` is
  the verbs an archetype uses (goto, dig, placeOn, attack, menus, chat, waitForChat...), `azaleajs:archetype` the base
  class, `azaleajs:brain` and `azaleajs:mix` combine archetypes, `azaleajs:goap` and `azaleajs:squad` are the
  planners. `azaleajs:registry`, `azaleajs:block`, `azaleajs:item`, `azaleajs:text` and `azaleajs:vec3` are the
  data types; `azaleajs:bots` re-exports what an archetype or scenario file usually needs.
- `azaleajs types -o azaleajs.d.ts` writes the types for an editor or `tsc`.
- The bundled scripts are examples to read and copy: `js/archetypes/`, `js/scenarios/`, `js/examples/` (GOAP
  goals, actions, sensors and controllers in TypeScript), and the library in `js/azaleajs/`.
- GOAP scripts load into the `goap` and `autonomous` brains: `azaleajs run goap:2 -o 'scripts=["./my-goap"]'` (a
  folder means its `.ts` files). With `--watch` and `--scripts`, an edited script reloads into the running brains.
- `--scripts DIR` folders are searched before the bundled modules with the same layout: `DIR/archetypes/miner.js`
  replaces `azaleajs:archetypes/miner`, `DIR/azaleajs/player.js` replaces `azaleajs:player`, and every archetype and
  scenario under `DIR/archetypes/` and `DIR/scenarios/` is listed and runnable by name.

## For agents: the MCP server

```sh
azaleajs mcp --server play.example.net --scripts ./my-scripts
```

The tools:

- `script_list`, `script_bundled`, `script_read` (your files, or bundled specifiers such as
  `azaleajs:archetypes/miner`), `script_copy` (a bundled script into your folder), `script_write`, `script_check`,
  `script_delete`, `types_snapshot`;
- `bots_list`, `bots_run` (in the background: a scenario, a crowd, a mix or your script file), `bots_play` (the same,
  waiting for the result), `bots_status`, `bots_logs`, `bots_report`, `bots_stop`, `bots_runs`;
- `metrics_snapshot`, `pathfinder_stats`, and the GOAP brains: `goap_scripts`, `bot_facts`, `bot_goals`,
  `bot_actions`, `bot_current`, `bot_set_goal`, `bot_clear_goal`, `bot_path_to`, `bot_cancel`, `bot_predicates`;
- `mc_*` to drive one player by hand: `mc_launch`, `mc_key`, `mc_mouse`, `mc_look`, `mc_goto`, `mc_chat` and
  `mc_chat_log`, `mc_window` and `mc_click_slot`, `mc_dialog`, `mc_hud`, `mc_entities`, `mc_wait_for`, and
  `mc_screenshot` (the blocks' models and textures ray-cast on the CPU; `--resource-packs DIR` lays packs over).

An edited script in the scripts folder reloads into the running GOAP brains (`--no-watch` turns that off).
`run --mcp-port N` serves the same tools on a live run, and `azaleajs mcp-bridge --port N` connects an MCP client
that speaks stdio to it. `scripts/mcp-smoke.py` walks through the whole loop. `azaleajs drive --name me` is one
player over a loopback JSON-lines channel (`{"op": "key", "key": "W", "action": "press"}`) for programs that are not
MCP clients.

## The bot handshake

A server in online mode refuses offline bots. Instead of opening it up, run the handshake verifier on the server or
its proxy and give the bots the same secret:

```sh
export AZALEAJS_HANDSHAKE_SECRET=$(openssl rand -hex 32)    # the verifier's secret
azaleajs run wanderer:20 --server play.example.net
```

Each bot appends a signed token to the server address in its handshake packet: the host, a 0x01 byte, then
`base64url-no-pad("v1|<name>|<epoch millis>|<hex HMAC-SHA256(secret, "v1|<name>|<epoch millis>")>")`. The verifier
checks the signature and the time and lets the bot in under its offline UUID; a player without a token is handled
as usual. The secret is hex, else standard base64. Scripts that connect bots of their own take `handshakeSecret` in
`Client.join` options, and `azaleajs:handshake`'s `handshakeHost(secret, host, name)` builds the address. The Rust
side is `crates/azaleajs-handshake`.

## Rendering

```sh
cargo build --release -p azaleajs-cli --features render
azaleajs assets fetch                                   # the client jar's assets, sha1-checked, into ~/.cache/azaleajs
azaleajs run wanderer:3 --render                        # a window that follows a bot; Tab cycles, F5 camera
azaleajs run idler:1 --render --screenshot shot.png --exit-after-frames 300
```

It needs a Vulkan driver; with no display (or `AZALEAJS_RENDER_HEADLESS=1`) it renders headless for screenshots. The
shaders are Rust (rust-gpu), built by `cargo-gpu` on its own pinned nightly the first time.

## GameTest harness

The GameTest case-comparison harness for vanilla and Paper is documented in [gametest/README.md](gametest/README.md).

## Handshake verifier

The server side of the bot handshake (a Velocity plugin, a Paper plugin and a Fabric mod for vanilla, for online-mode
servers with or without a proxy) is documented in [handshake/README.md](handshake/README.md).

## Repository

| Path | What |
|---|---|
| `crates/azaleajs-engine` | the shared ECS, bot spawning, events, ops, stats and metrics, simulated bots for tests |
| `crates/azaleajs-js` | QuickJS runtime threads, module loader, TypeScript, runs and the report |
| `crates/azaleajs-cli` | the `azaleajs` binary: run, list, mcp, mcp-bridge, drive, types, assets, update |
| `crates/azaleajs-handshake` | the v1 bot handshake token |
| `crates/azaleajs-render`, `azaleajs-assets`, `azaleajs-shaders` | the renderer from azalea-graphics |
| `js/` | every bundled script, compiled into the binary: the library, archetypes, scenarios, examples, types |
| `vendor/azalea` | upstream azalea, a git submodule following its main branch; `patches/azalea/` goes on top (`scripts/patch-azalea.sh`) |
| `gametest/` | the GameTest harness |
| `handshake/` | the handshake verifier: Java library, Velocity plugin, Paper plugin, Fabric mod |
| `scripts/` | end-to-end tests, smoke tests, a local server, the azalea patch and sync scripts, the GameTest runner |
| `install.sh`, `install.ps1` | the installers each release ships |
| `.github/` | CI, the release workflow, Dependabot |
| `docs/ARCHITECTURE.md` | how the engine, the runtimes and the scripts fit together |

## Tests

- `cargo test --workspace`: no server needed: the handshake token, the report, module loading and TypeScript, the bot
  API on simulated bots, the archetypes on a fake player, the mix, the GOAP scripts, the CLI and the MCP server.
- `scripts/check-types.sh`: the example scripts against `js/types/azaleajs.d.ts`.
- `scripts/e2e.sh`: a pinned, sha1-checked vanilla 26.3 server and real bots (`--only <part>`, `--render` for the
  renderer); `scripts/server.sh` starts such a server on its own.

## Keeping azalea current

`vendor/azalea` is a submodule of upstream [azalea](https://github.com/azalea-rs/azalea) at a recorded commit, and
`patches/azalea/*.diff` are the changes this client needs on top, each with a `# Why:` header.
`scripts/patch-azalea.sh` applies them (it resets the submodule to the recorded commit first, and does nothing when the
tree is already patched for it). Every week Dependabot opens a pull request that moves the submodule to upstream main;
CI applies the patches and runs the tests on it. When a patch no longer applies, or upstream now does what a patch did,
`scripts/sync-azalea.sh [commit]` does the same move locally and explains how to refresh the patch. A bump that changes
azalea's crates or their dependencies also needs `cargo check` and the new `Cargo.lock` committed (CI says so).

## CI and releases

`.github/workflows/ci.yml` runs on every push and pull request: format, clippy and `cargo test` on Linux and macOS, a
Windows build, the script types, the handshake Gradle build and the GameTest jar.

To release, set `version` in `[workspace.package]` of `Cargo.toml`, commit, and push a tag `v<version>`.
`.github/workflows/release.yml` checks the tag against that version, builds `azaleajs` for x86_64 and aarch64 Linux,
aarch64 and x86_64 macOS and x86_64 Windows, the handshake jars (library, Velocity, Paper, Fabric) and the GameTest jar
at that version, and publishes them as a GitHub release with `SHA256SUMS`, `install.sh` and `install.ps1`; that
release is what the installers, `azaleajs update` and the update notice read. Run the workflow by hand to build
everything without publishing.

## License and attribution

MIT (`LICENSE`).

- [azalea](https://github.com/azalea-rs/azalea) by mat and contributors, MIT (`vendor/azalea/LICENSE.md`): the
  protocol, physics, path finding and world, vendored with the patches in `patches/azalea/`.
- [azalea-graphics](https://github.com/urisinger/azalea-graphics) by urisinger, MIT
  (`crates/azaleajs-render/LICENSE-azalea-graphics.md`): the renderer, shaders and asset loader, ported to current
  azalea.
