# Bedrock rendering tests

The Bedrock backend runs [Cinnabar](https://github.com/cinnabar-mc/cinnabar) as a separate client per player.
Its protocol implementation connects to BDS, downloads the server's packs and draws a 960×540 view.
The JS host reads snapshots and sends input over a private authenticated loopback control connection.
Screenshots and video capture the Cinnabar framebuffer. Rendering and MoLang behavior can differ from
Mojang's retail client.

## Run the orbit test on Linux

Use x86-64 Linux with Git, curl, unzip, Python 3, make, a C/C++ toolchain, rustup, Go 1.26.1 or newer,
the X11 runtime, Vulkan and a Vulkan driver. Install Xvfb with its keyboard utilities on machines without
a display. Mesa lavapipe works without a GPU. To select it explicitly, set `VK_DRIVER_FILES` to the
absolute path of your distribution's lavapipe ICD JSON. Install FFmpeg on PATH for MP4 capture.

Review the [Minecraft EULA](https://www.minecraft.net/eula) and Cinnabar's
[PolyForm Noncommercial license](https://github.com/cinnabar-mc/cinnabar/blob/128c7a960963c78aeef8ae1e5477930d655022fb/LICENSE)
before building. The helper fetches the server and vanilla resources on the first run.

```sh
scripts/test-bedrock.sh --accept-eula
# Include a silent MP4 in the results
AZALEAJS_RECORD=1 scripts/test-bedrock.sh --accept-eula
```

The helper selects a free port, starts a fresh BDS with the [orbit pack](../bedrock/fixtures/orbit),
runs [the JS test](../examples/bedrock-particles.js) and stops the server. The client starts its own
Xvfb when neither DISPLAY nor WAYLAND_DISPLAY is set. The test waits for gameplay, saves a reference
frame, sends a particle command and checks the 48-particle emitter. It compares a particle's position
with the predicted point on a 1.2-block circle rotating at 90 degrees per second. An incorrect radius,
motion, missing emitter, insufficient draw instances or a BDS error in the console log fails the smoke test.

Look in `.azaleajs/media/` for `before.png`, `orbit.png`, `later.png`, `particles.json`, `bds.log` and
optionally `orbit.mp4`. This example reuses those filenames. The report includes the sampled world
coordinates and position error. Draw counts cover the entire frame, including other effects. Use the
images to check visibility, color and occlusion.

## Use your own packs or local server

```sh
scripts/build-bedrock.sh --accept-eula
cargo build --locked -p azaleajs-cli
# Start a fresh server with unpacked packs. Omit both paths for a stock server.
scripts/bds.sh --accept-eula path/to/resource_pack path/to/behavior_pack
```

In another terminal, run a script or start the MCP server.

```sh
target/debug/azaleajs run examples/echo-bot.js --edition bedrock --server 127.0.0.1:19132
target/debug/azaleajs run idle:1 --edition bedrock --duration 90s --screenshot .azaleajs/media/spawn.png
target/debug/azaleajs mcp --edition bedrock
```

Type `stop` in the server console when done. The helper uses a disposable offline world, enables cheats
and gives players operator permissions. Keep it isolated from other users and networks. BDS can open
UDP sockets beyond its loopback signaling listener. Set `BDS_PORT` on the server and pass the matching
`--server` on the client to change ports. When reusing a server, configure offline access, install the
packs on that server and grant permissions for the commands the script uses. Beta experiments and
encrypted packs are outside this helper's scope.

Bedrock defaults to `127.0.0.1:19132`. An explicit `--server` overrides an address hardcoded in a script.
Use `client.edition` to branch within a shared script. The normal join, spawn, tick, chat, command, pose,
movement, inventory reads, entity lookup, screenshot and disconnect APIs are available.
`goto` and `startGoto` steer directly toward a coordinate with a 15-second timeout. They cannot plan
around obstacles. Java world scans, mining, crafting, containers, survival goals and ticksync are
unsupported. Allow time for pack preparation and terrain loading in the run duration. A Bedrock tick
reflects a client snapshot, so timings and resource counters from Java capacity tests do not apply.

- `client.bedrockState()` returns screens, HUD, form, chunk counts and particle data. Each emitter includes
  its effect identifier, ID, center, age, count and up to four world-space particle positions.
- `client.bedrockInput({ press: ['MouseRight'] })` sends Cinnabar input. Prefer the shared movement
  and look methods when available.
- `client.screenshot({ path: 'frames/test.png' })` writes a PNG and returns its base64 data in `png`.
  Width and height resize the capture. The CLI `--screenshot` captures the first player's spawn frame.
- `client.recordStart('frames/test.mp4', 24)` starts recording. Call `client.recordStop()` before leaving
  to finish encoding and get the path, frame count and dropped frames.

MCP accepts `"edition": "bedrock"` on `mc_launch`, `bots_run` and `bots_play`. For a visual test,
launch a player, use `mc_look` and `mc_chat` to trigger the effect, inspect `mc_particles`, then call
`mc_screenshot`. Use `mc_record_start` and `mc_record_stop` around the action for an MP4 in
`.azaleajs/media/`. Finish with `mc_close`.

## Build and cache

[bedrock/target.json](../bedrock/target.json) pins the Linux BDS archive, SHA-256, wire protocol and
Cinnabar commit. Check the stable Linux entry in [Mojang's download feed](https://net-secondary.web.minecraft-services.net/api/v1.0/download/links)
when updating the server. Verify a compatible client and rerun the smoke test after changing the pin.
The build script adds read-only state and particle probes to the cached checkout. Rerun it after updating
the probes or the client revision. Set `AZALEAJS_CINNABAR` to use your own compatible instrumented binary.

The default cache is `${XDG_CACHE_HOME:-$HOME/.cache}/azaleajs/bedrock`. It holds the renderer,
compiled assets, server ZIP, logs and fresh worlds under `instances/`. Remove old instance folders when
finished with their worlds and content logs. A separate temporary player profile is used per connection.
