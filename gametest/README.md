# GameTest case library

Test cases run on several Minecraft servers, traces compared line by line. Vanilla 26.3 under Fabric (Mojang's GameTest framework) is the oracle; Paper runs the same cases as a plugin. Any Paper fork (plugin) or Fabric server (mod) runs them from one jar.

- A case is a `.case` text file: commands at ticks, asserts, dumps of its box, mock players driven packet by packet
- Each run writes a trace per case; two servers that behave alike write the same bytes
- Needs Java 25 (`JAVA_HOME`), Python 3, network on the first build (Gradle, Fabric Loom, Paper dev bundle)
- Nothing outside this directory and `scripts/gametest*` is involved

```bash
scripts/gametest.sh                       # every case on vanilla and Paper, then Paper vs vanilla; exit 1 on any difference
scripts/gametest.sh compare 'redstone/*'  # a selection; several globs space separated in one argument
```

## Commands

`scripts/gametest.sh <mode> [glob]`:

| Mode | What |
|---|---|
| `compare` (default) | Vanilla and Paper at once, then Paper vs vanilla: tally per top-level dir, every difference in `<work dir>/compare.txt` |
| `vanilla` | Vanilla only; also runs the Java GameTests |
| `paper` | Paper only; traces in `<work dir>/paper` |
| `diff` | Compare the last traces again, no server run |
| `failures` | Failed asserts and missing traces of the oracle's last run: cases wrong about vanilla |
| `stable` | Oracle twice against itself: a difference is a noisy case, fix the case |
| `isolated` | Oracle twice, sharded and ordered differently: a difference is a case reading what an earlier one left (or a noisy one) |
| `jar` | Build `gametest/build/azaleajs-gametest.jar` (Fabric mod + Paper plugin) to hand out |
| `jar-run` | That jar on a Fabric server (oracle, must not fail) and on Paper, against it |
| `results <dir\|zip>` | Someone else's run of the jar, against vanilla ([Handing it out](#handing-it-out)) |

| Env | Default | What |
|---|---|---|
| `GAMETEST_JOBS` | `4` | Servers per side, 6 GB heap each; `compare` starts twice that |
| `GAMETEST_WORK` | `~/.cache/azaleajs/gametest/<checkout>` | Work dir |
| `GAMETEST_ORACLE` | `vanilla` | Side `failures`, `stable`, `isolated` run; `paper` for the plugin |
| `GAMETEST_SHUFFLE_SEED` | random, printed | Order of `isolated`'s second run |
| `GAMETEST_RUN_MEM` | unset | e.g. `8G`: each server in a systemd user scope capped at that |
| `GAMETEST_TIMEOUT` | `3600` | Seconds a `jar-run` server may take |
| `GAMETEST_FABRIC_SERVER` | `~/.cache/azaleajs/fabric-server-26.3` | `jar-run`'s Fabric launcher, vanilla server and libraries |

- Cases split round robin over the shards; each server runs its share one case at a time
- Traces: `<work dir>/{vanilla,paper}/<id>.trace`, merged from `shards/<side>-<k>/` (each keeps its server log); JUnit reports `<side>-junit-<k>.xml` beside them
- `<work dir>/<side>-summary.txt`: each shard's last errors
- Gradle builds each loader once and writes the server command (`fabric/` `runGametest -PgametestCommand=<file>`, `paper/` `gametestCommand`); the script starts it per shard in its own run dir
- Each checkout has its own work dir and each server a free port: two checkouts can run at once

## Layout

Each loader is its own Gradle build sharing this directory's wrapper.

| Dir | What |
|---|---|
| `common/` | The runner: `Case`, `CaseFunction`, `MockPlayers`, `Pins`, `ForcedRandomTicks`, `CaseRunner` (manifest, slots, batches), `Bundle` (the case library a jar carries). No loader code: anything beyond the server's public API is `Platform` |
| `fabric/` | The mod on vanilla: entry point, `FabricPlatform` (mixin accessors), mixins, `JavaTests`. Traces: `vanilla` |
| `paper/` | The plugin (paperweight-userdev, Paper not forked): bootstrapper, `PaperPlatform` (reflection, Moonrise, Starlight), `MockServerPlayer`. Carries the case library. Traces: `paper` |
| `cases/` | `.case` files (id = path without extension), `preamble.commands` |
| `files/` | Copied next to each server; `files/world/datapacks/gametest/` is a data pack on every server |

Vanilla ships one test of its own (`always_pass`); Mojang's internal suite is not in the jar.

## Writing a case

Drop a `.case` file under `cases/`; no build needed.

```
# What this shows, one line. Becomes the reason someone reads the diff.
size 8                  # the box: 8, 16 or 32 cubed. Default 8
ticks 20                # how long the case runs. Required
seed 7                  # pins every random source. Default 1
dump-every 1            # dump the box every N ticks. Default: only at the end
random-ticks 1          # force a random tick on every randomly ticking block every N ticks. Default 0, off
place corner            # middle (default), slot or corner: where the box stands in its slot
copies 4                # run the case in 1 to 4 boxes at once. Default 1
forceload 100 90 255 98 # also force and settle the chunks of this area, x0 z0 x1 z1 from the box. Default none
0 fill ~ ~ ~ ~7 ~ ~2 minecraft:stone
2 setblock ~1 ~1 ~1 minecraft:redstone_block
5 assert execute if block ~3 ~1 ~1 minecraft:redstone_lamp[lit=true]
5 dump
```

Lines are `<tick> <action>`, run in file order within a tick. `~ ~ ~` is the box's lower north-west corner.

| Action | Does |
|---|---|
| `<command>` | Runs as an owner-level source, recording messages and result |
| `assert <command>` | Same; fails the GameTest unless the command succeeds with a non-zero result |
| `dump` | Records every non-air block, block entity and entity in the box |
| `player <name> <verb> ...` | A mock player ([Mock players](#mock-players)) |

- The box is enclosed in barriers, floor included: build your own floor
- Prefer `dump-every 1` on short cases: catching differences nobody asserted is the point
- `assert` the point of the case; a failed assert on vanilla means the case is wrong about vanilla
- Write for a way the feature could be wrong (rule edges: 12th vs 13th pushed block, signal at 15 vs 16), not to show it exists; one case walking a mechanism through its states beats five pokes
- Nothing random the pins don't hold; check new cases with `stable`
- Changes outside the box last for the rest of the run: restore game rules and remove objectives in the last tick
- `cases/preamble.commands` runs unrecorded before every case: resets time, weather, difficulty, common game rules, turns off spawners on the server's own clock. A case needing natural spawning turns it on
- Data pack files (functions, predicates, item modifiers, recipes, loot tables, advancements, tags) go in `files/world/datapacks/gametest/` (`function gametest:hello`), small and named after the case. `datapack list` cannot match across servers
- `fabric/`'s `JavaTests.java` gets the full `GameTestHelper` API but runs on vanilla only: for checking a vanilla fact a case relies on

### Placement headers

Slots are 128 blocks apart: one region (8 chunks) on a Folia-style server that ticks regions in parallel. Vanilla and Paper don't care; these headers put cases where such a server would split them.

| Header | Behaviour |
|---|---|
| `random-ticks <every>` | Every `every` ticks, each randomly ticking block and fluid in the box gets one random tick at the end of its chunk's `tickChunk`. Level random and position LCG seeded per position from case seed, tick and position, so every copy decides the same. `random_tick_speed` set to 0 first. Starts the tick after tick 0's lines; z, y, x within a chunk, server order across chunks (`ForcedRandomTicks.java`) |
| `place middle\|slot\|corner` | `middle`: box at block 48 of the slot on both axes (a 32 box and a mock's 3-chunk ring stay in one region). `slot`: at the slot corner (ring reaches 3 other regions). `corner`: centred on a slot corner, quarters in four regions, borders between `size / 2 - 1` and `size / 2` (`cases/regions/`) |
| `copies <n>` | `n` boxes 33 slots apart in x. Each tick runs every line in copy 1, then copy 2..., each dumped after its lines; records marked `@<tick>/<copy>`. Source stands at the copy's corner but selectors aren't limited to the box: use `distance=..32` or `dx`, never bare `@e[tag=...]`. Objectives shared; no mock players. Worth it only where copies meet through shared state (one score, one loot sequence, one POI manager) |
| `forceload <x0> <z0> <x1> <z1>` | Forces an area relative to each copy's box corner, waits until it ticks before tick 0 (`Case.Forceload`). Keep clear of other boxes (rows 81-127 into a slot are free); the case clears it at its end. Example: `far_writes_*` |
| `forceload-in <dim> <x0> <z0> <x1> <z1>` | Same in another dimension, absolute blocks, 512 a side max. With `~` on all four (`~`, `~-16`): relative to where `execute in <dim>` puts the box corner (x, z times the teleport scale, floored). `forceload-in minecraft:the_nether ~ ~ ~ ~` settles the portal exit chunk of a player at x, z 0-7 of the box (`gamerules/players_nether_portal_*`). Also keeps generation (End crystals) out of the case's ids |
| `volatile-packets <id>... [uncounted <id>...]` | Mask those packets' CRC in this case's `.packets` comparison; ids after `uncounted` not compared at all ([Packets](#packets)) |

### Mock players

`player <name> <verb> [args]` drives a real `ServerPlayer` on a mock connection (`MockPlayers.java`). Each verb encodes the packet a client would send with the server's own codec and writes the frame in: decoder limits, routing, packet queue and handler checks (reach, cooldowns, menu ids) all apply. Coordinates are relative to the box corner, without `~`.

| Verb | Sends |
|---|---|
| `join <x> <y> <z> [yaw] [pitch]` | Places the player, waits (max 10 s) until every chunk it sees is ready to send. `gamemode`, `give`, `tp`, `effect`, `xp` are plain commands |
| `leave` | Disconnects (the case end does too) |
| `move <x> <y> <z> [yaw] [pitch]`, `air ...` | Position packet, on ground or not. No client physics: a player only falls when the case says so |
| `look <yaw> <pitch>`, `status ground\|air` | Rotation packet; on-ground flag alone |
| `use <x> <y> <z> <face> [off]` | Use item on block; `<face>` is `up`, `north`...; hit at the face's middle |
| `useitem [off]`, `release` | Use item in the air; stop using (bow; food is not released) |
| `mine <x> <y> <z> <face>`, `stopmine ...`, `abortmine ...` | Start, finish, abort breaking. Survival needs `stopmine` when the time is up; creative breaks at `mine` |
| `attack <selector>` | Attack, subject to cooldown |
| `interact <selector> [off] [x y z]`, `interactsneak ...` | Interact at a point relative to the entity (default origin). Selectors may not contain spaces |
| `vehicle <x> <y> <z> [yaw] [pitch] [ground]` | Client's vehicle position: moves a ridden boat, horse, pig, strider |
| `fly on\|off` | Creative flight toggle |
| `recipe <id> [max]` | Recipe book: fill the open grid |
| `slotstate <slot> on\|off`, `bundle <slot> <index>`, `spectate <selector>` | Crafter slot toggle, bundle selection, spectator teleport |
| `select <0-8>`, `swap`, `drop`, `dropall`, `stab` | Hotbar slot, swap hands, drop one, drop stack, spear stab |
| `input [forward backward left right jump sneak sprint]` | Held keys; none is the empty set. `sneak` crouches |
| `act <action> [data]` | `start_sprinting`, `stop_sprinting`, `stop_sleeping`, `start_fall_flying`, `open_inventory`, `start_riding_jump` (`data` = strength 0-100), `stop_riding_jump` |
| `click <slot> <button> <input>` | Menu click: `pickup`, `quick_move`, `swap`, `clone`, `throw`, `quick_craft`, `pickup_all` |
| `button <id>`, `close`, `rename <text>`, `trade <n>`, `beacon <effect\|none> <effect\|none>` | Menu button (enchant, stonecutter...), close, anvil name, villager offer, beacon powers |
| `sign <x> <y> <z> <front\|back> <l1>\|<l2>\|<l3>\|<l4>` | Sign editor result |
| `book <slot> <title\|-> <page>\|<page>` | Book and quill; `-` keeps it unsigned |
| `pick <x> <y> <z> [data]`, `pickentity <selector>` | Pick block |
| `paddle <0\|1> <0\|1>`, `respawn`, `command <text>` | Boat paddles, respawn button, typed command (needs `op`) |

**Fields that can lie.** `key=value` and flag words anywhere after the arguments (keys are lower-case letters and digits, so a selector never is one):

| Word | On | Sends |
|---|---|---|
| `seq=<n>` | `use`, `useitem`, `mine`, `stopmine`, `abortmine`, `drop`, `dropall`, `swap`, `release`, `stab` | That block change sequence (the mock's counter does not move) |
| `state=<n>`, `container=<n>` | `click`; `container=` also `button`, `close`, `slotstate`, `recipe` | Another state id / container id |
| `carried=<item>[,<count>]`, `slot<n>=<item>[,<count>]` | `click` | Claimed cursor stack and changed slots, hashed without components; `empty` = empty stack. Without them the click claims nothing changed and the server resyncs |
| `hit=<x>,<y>,<z>`, `inside` | `use` | Hit point from the block's lower corner (not the box's); inside flag |
| `id=<n>`, `id=self` | `attack`, `interact`, `interactsneak`, `pickentity`, `act` | Entity id instead of the selector (`act` otherwise sends the player's own). `dump` prints ids |
| `uuid=<uuid>` | `spectate` | UUID instead of the selector |
| `norot`, `collide` | `move`, `air`; `collide` also `look`, `status` | Position-only packet; horizontal collision flag |
| `time=<ms>` | `chat` | Message timestamp (default: one more than the mock's last) |

**Automatic packets.** Each tick a mock sends its tick end, confirms a pending teleport with the server's position, the connection ticks, then it answers a pending keep-alive; `player_loaded` after `join` and `respawn`. `player <name> hold teleport|keepalive|loaded|tickend ...` withholds (also before `join`; `hold loaded` then needs `loaded`), `unhold ...` resumes:

| Verb | Sends |
|---|---|
| `accept [<id>\|pending\|old] [x y z]` | Teleport confirm: pending id (default), the one before, or any; server's coordinates unless given |
| `keepalive [<id>\|pending]` | Keep-alive answer: last challenge or any id |
| `loaded`, `tickend` | `player_loaded`, `client_tick_end` |

**Other packets.** No signed chat or chat sessions (need a profile key).

| Verb | Sends |
|---|---|
| `creative <slot> <item> [count]` | `set_creative_mode_slot`: item as `give` reads it, components included (no spaces), any count; `empty` |
| `chat <text>` | Unsigned chat, no last-seen messages |
| `swing` | `punch` (no hand) |
| `settings [view distance]` | `client_information`; defaults unless `lang=`, `chat=full\|system\|hidden`, `colors=on\|off`, `skin=<mask>`, `hand=left\|right`, `filter=on\|off`, `listing=on\|off`, `particles=all\|decreased\|minimal` |
| `spectatoraction [id]` | `spectator_action` |
| `recipebook <crafting\|furnace\|blast_furnace\|smoker> <on\|off> <on\|off>`, `recipeseen <recipe>` | Recipe book open/filter settings; recipe seen |
| `advancementtab <advancement>\|close` | Advancement tab opened, or screen closed |
| `difficulty <name>`, `lockdifficulty <true\|false>`, `gamemode <name>` | The packets, not the commands: handler permission checks decide |
| `gamerulepacket <rule> <value> [<rule> <value>...]` | `set_game_rule` |
| `suggest <id> <text>` | Command suggestion request |
| `payload <channel> [hex]` | Custom payload, built by hand (the client codec writes nothing for an unknown channel) |
| `batchreceived <chunks per tick>`, `ping <n>`, `pong <n>` | Chunk batch ack, ping request, pong |
| `commandblock <x> <y> <z> <sequence\|auto\|redstone> <flags\|-> [command]` | `set_command_block`; flags `c` conditional, `a` automatic, `t` track output |
| `cartcommand <selector\|id=<n>> [command]` | `set_command_minecart` |
| `structureblock <x> <y> <z> <update_data\|save_area\|load_area\|scan_area> <save\|load\|corner\|data> <name>` | `set_structure_block`, other fields fixed |
| `jigsaw <x> <y> <z> <name> <target> <pool> <final state>`, `jigsawgenerate <x> <y> <z> <levels> [keep]` | `set_jigsaw_block`, `jigsaw_generate` |
| `testblock <x> <y> <z> <start\|log\|fail\|accept> [message]`, `testinstance <x> <y> <z> <action>` | `set_test_block`, `test_instance_block_action` (no test, size 1) |
| `entityquery <transaction> <selector\|id=<n>>`, `blockquery <transaction> <x> <y> <z>` | Tag queries |
| `cookie <key> [hex]`, `resourcepack <uuid> <action>` | Cookie answer, resource pack status |

**Raw bytes** (hex, spaces ignored, this version's game protocol ids):

- `player <name> raw <hex>`: one frame body (packet id and fields); the runner adds the length
- `rawframe <hex>`: bytes exactly as given (bad length, two frames in one write, half a frame). The other half must follow in the same tick: the next tick starts with the mock's tick end, which lands inside it

**Recorded:**

- Disconnect: `> [disconnect <name>] <reason>`, for `raw`/`rawframe`, verbs from the last three tables, or lines using a "lie" word. A disconnected mock's lines do nothing
- Packet the client codec refuses (e.g. a 385-char sign line): `! player: the client cannot encode this packet`; send it with `raw`
- System messages `> [<name>] <text>`, overlay `> [overlay <name>] <text>`
- Players are not in `dump`: use `data get entity <name>`, and `execute as <name> ...` to act as one
- A case with a mock forces the chunks around its box and ticks the player every tick: dead stays dead until `respawn`, teleports answered next tick, one position per tick

## Reading a difference

```
DIFF entities/boat_water (16 lines)
    @5 entity e77d8c8e-...: vanilla ['7.535164672454694d'] paper ['7.260336239739053d']
```

`@5` is the tick; only differing fields shown. Debug the first differing tick: later ones are usually echoes. Positions are relative to the box.

| Record | Meaning |
|---|---|
| `@t $ <command>` | Command as written |
| `@t > <text>` | A message it sent |
| `@t = <success> <result>` | Its result callback |
| `@t ! assert failed: <command>` | |
| `@t block x y z <state>` | Non-air block |
| `@t be x y z <text>` | `data get block` on a block entity |
| `@t entity <uuid> id=<n> <text>` | `data get entity`, sorted by UUID |

- `scripts/gametest-compare.py <work dir> --base <dir> --against <dir>` compares any two runs; `--limit N` shows more of each
- Either side can be the base: `--against paper` (default) vs vanilla; `--base paper --against paper-first` for Paper `stable`
- A `packets` difference is in the `.packets` files only

## Packets

- Each case with mocks gets a `.packets` file beside its trace: `<mock> <id> <length> <crc32>` per frame received (protocol ids, hex)
- Compared as a multiset per mock (chunks go out on the wall clock, so order moves)
- `gametest-compare.py` masks the CRC of `VOLATILE_PACKETS` (item stacks, sound seeds, chunk light, advancement times...) and drops `light_update`
- Per case: `volatile-packets <id>...` (hex, as in `.packets`) with a comment saying why; runners ignore the line, the case still asserts what they carry. Find them with `stable` (a filtered selection moves the slot and every coordinate)
- `volatile-packets uncounted <id>` drops an id entirely, for packets sent a wall-clock number of times (`forget_level_chunk` in `commands/coverage/waypoint_ranges`)
- Cases where a player respawns differ run to run (`respawn_radius` is random)

## Determinism

Two vanilla runs are byte identical. What it takes:

- **Same server**: plain `DedicatedServer`, not `GameTestServer`; `server.properties` here (flat, seed 0, creative)
- **One case at a time per server**, each in its own slot. Slot = position in the whole selection (manifest's third column), at `(n % 32 * 128, 4, n / 32 * 128)` on every server. Filtered selections move slots: compare only the same selection
- **No leftovers**: preamble resets game rules, time, weather, tick rate; pins reset randoms, counters, map ids, sleepers. `isolated` checks
- **Pins at tick 0** (`Pins.java`): game time, rain/thunder levels, entity id counter, overworld level random and random tick LCG, `generateUniqueSeed` on the server thread (every entity's random and UUID), last map id (`MapIndex`), `SleepStatus`
- **Not pinned**: `RandomSource.createThreadLocalInstance()` (`spreadplayers`, spawn finder offset, warden anger delay) and other dimensions' randoms. Assert an outcome or range; keep exact values out of the trace
- **Chunks settled before tick 0**: every case forces its chunks and waits until they tick
- **Light settled every tick** (`CaseFunction.settleLight`)
- **Same players**: mock UUID from slot and join order
- **Same commands**: Fabric's dev `/debugconfig` cancelled (`DebugConfigCommandMixin`); `/datapack enable|disable` answer the count without Fabric's packs (`DataPackCommandMixin`)
- **A line runs now**: the runner writes the frame on its own netty thread (`Netty Mock IO`), waits on a condition (5 s bound, never a sleep), then drains the `PacketProcessor` and server task queue until empty. Handler exceptions go where vanilla sends them (`onPacketError`, or an "Internal Exception: ..." disconnect for the decoder's)
- Mock encodes with the client's `GameProtocols.Context` (infinite materials, command blocks), so a survival player's creative slot reaches the server's decoder
- **Identity-hash orders**: comparison sorts output-only ones (`canonicalize` in `scripts/gametest-compare.py`: attributes, recipe book, gossips, effects, enchantments, brain memories, `/help gamerule`). `Brain` runs equal-priority behaviours in `HashMap` order: for villagers, piglins and other brain mobs assert outcomes, don't print what the order decides

## Gotchas

Found by `isolated` and the race checks (`!` records, so `failures` lists them):

- `! N entity ids taken between the pins and the first line`: an earlier case's loads (chunks, generation elsewhere) made entities after the pin. Find it in the shard's manifest and keep its loads inside its own ticks
- `! N entity ids taken off the server thread during the case`: generation made entities during the case (Nether striders, End crystals)
- **Level random**: natural random ticks draw from it in every ticking chunk (three `nextInt(48)` per chunk per tick). The runner removes overworld tickets outside the case's areas (`clearForeign`); a case reading the level random after tick 0 still sets `gamerule random_tick_speed 0` or uses `random-ticks`, unless natural random ticks are its subject
- **Other dimensions keep generating** after a case and take entity ids. Force End chunks in the void ring (`forceload add 512 0`), not the origin; force what a case will load with `forceload-in`
- **Nether portal exits** move run to run: build a sealed room at the exit, settle its chunk with `forceload-in minecraft:the_nether ~ ~ ~ ~` (`gamerules/players_nether_portal_creative_delay`)
- **Two mocks see each other** if their chunk wasn't ready when they arrived (`ChunkMap.isChunkTracked`). Settle it before tick 0 (`forceload-in`) or make the second one a marker (`player/respawn_anchor_nether`). A mock's first chunk batch goes out at the start of tick 1: move dimensions at tick 1 (`commands/teleport_dimensions`)
- **Same entity UUIDs every case**: an entity left alive or dying outside the box breaks the next `summon`. Kill what the case made, keep it in the box
- **Slot chunk rings touch the next row's** (slots n and n±32): fence self-spawning things (raids)
- Reset per case: loot random sequences, map id counter, sleepers. The case restores anything else it changes: game rules the preamble skips, ops, teams, objectives, storage, world border

## Paper

`paper/` is a plugin with a bootstrapper, built with paperweight-userdev against the dev bundle; Paper is not forked or patched. `gametestCommand` starts the dev bundle's server (`mojangMappedServerRuntime` classpath, `org.bukkit.craftbukkit.Main`, `--add-plugin=`).

- **Bootstrapper** (`GameTestBootstrap`) registers test functions in `test_function` before it freezes; instances, boxes and the data pack are a pack it writes (`LifecycleEvents.DATAPACK_DISCOVERY`), so `/reload` keeps them
- **Overrides, not mixins**: `MockServerPlayer` records system messages; fields reached by reflection (`PaperPlatform`, Mojang names). Forced random ticks run at the start of the case tick, not each chunk's `tickChunk` end; `generateUniqueSeed` not pinned; off-thread entity id check never fires
- **Moonrise/Starlight**: `clearForeign` removes vanilla and player-loader tickets, unforces forced chunks via the level, and ticks the ticket manager once (a removed ticket holds its chunk one more tick with `UNKNOWN`). Light is settled when Starlight's queue is empty and no chunk holds a light work ticket
- **Mock reads**: keep-alives kept until answered, oldest first; command output names `NullCommandSender`; traces record whole text (`Platform.text`; Paper's `TranslatableContents` stops at 32 parts with `...`)
- **Extra pins** (`PaperPlatform.pinExtra`): `Entity.SHARED_RANDOM` seeded past its `setSeed` lock, the level's `simpleRandom`; chunk loader load/send rates unlimited
- No Java GameTests on Paper
- NBT compared unordered when Paper is on either side: keys sorted, `Paper.*`, `Bukkit.*`, `Spigot.*`, `WorldUUIDLeast`/`Most` dropped (fastutil map vs `HashMap`). Two vanilla runs still compare order

Usual first-record reasons a case differs on Paper: the joining player gets its own "joined the game", shared entity random (UUIDs, draws, dump order), unopened loot chest has `Items: []`, no `/debug`, command error and context are one message, Paper's own random tick algorithm. Paper also doesn't repeat itself (chunk/entity packet timing, `generateUniqueSeed`): check with `GAMETEST_ORACLE=paper scripts/gametest.sh stable` before calling a difference a finding.

## Handing it out

`scripts/gametest.sh jar` builds `gametest/build/azaleajs-gametest.jar` (`scripts/gametest-jar.py` merges both loaders' jars):

- Fabric reads `fabric.mod.json`, Paper `paper-plugin.yml` (manifest `paperweight-mappings-namespace: mojang`, so no remap); neither loads the other's classes
- `common/` is in it once; the merge fails naming classes whose bytes differ between loaders (move that call behind `Platform`)
- Carries the case library, data pack, required `server.properties` and source commit (`azaleajs-gametest/` inside)
- Nests `fabric-gametest-api-v1`, `fabric-lifecycle-events-v1` and their four dependencies (jar-in-jar): a Fabric server needs only the loader. With Fabric API installed the newer of each module wins
- Outside a dev environment the Java GameTests don't register and are skipped

Dropped into `plugins/` (Paper or fork) or `mods/` (Fabric):

- Unpacks cases into `azaleajs-gametest/` (`plugins/azaleajs-gametest/` on Paper; server folder on Fabric, which also copies the data pack into the world's `datapacks/`)
- Runs every case, or `-Dgametest.cases='redstone/*'` (same ids, same slots), then stops the server
- New folder: writes its own `server.properties`. An existing one must match (flat, seed 0...) on a world made with it; otherwise it names the lines, writes `server.properties.gametest` and stops before making a world
- Send back that `azaleajs-gametest/` folder or a zip (traces in `paper/` or `vanilla/`). `scripts/gametest.sh results <dir|zip>` runs vanilla on its selection and compares (`paper-results` or `vanilla-results`), warning if cases changed since the jar's commit

`jar-run [glob]` does the same locally, one server per loader with the whole selection:

- Fabric: jar in `mods/` of Fabric's server launcher (fetched once into `GAMETEST_FABRIC_SERVER`). Source of truth: a failed assert, missing trace or failed test fails the run (`<work dir>/jar-fabric-failures.txt`, its JUnit report)
- Paper: jar in `plugins/` of the dev bundle's server, compared against Fabric (`vanilla-jar`, `paper-jar`); differences in `<work dir>/jar-paper.txt`, never a failure

`../gradlew -p paper jar` alone makes a Paper-only jar with the library (`paper/build/libs/`); Fabric's own jar has no library and does nothing without `gametest.sh`.

## Updating Minecraft

- `fabric/gradle.properties` versions (<https://fabricmc.net/develop>)
- `DataVersion` in the `box*.snbt` structures (`common/`)
- `minecraft` in `fabric/src/main/resources/fabric.mod.json`
- `FabricGameTestModInitializerMixin` hooks a Fabric API implementation detail; may move between versions
- Paper: `paper_dev_bundle` in `paper/gradle.properties` (`io.papermc.paper:dev-bundle` at <https://repo.papermc.io>), `api-version` in `paper-plugin.yml`. A renamed field fails `PaperPlatform.Fields`' initializer at the first case
- Then run `stable` and `failures`: a case that no longer holds on vanilla is wrong about the new version
