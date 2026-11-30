# GameTest case library

A library of test cases that run on several Minecraft servers and are compared line by line. Vanilla is the oracle: the
real 26.3 server under Fabric, running Mojang's GameTest framework. Paper runs the same cases through the same runner as
a plugin. Any server that loads the plugin (a Paper fork) or the mod (a Fabric server) runs them too, from one jar, and
its traces are compared with vanilla's.

A case is a plain text file: commands at given ticks, asserts, dumps of the blocks and entities in its box, and mock
players driven packet by packet. Each run writes a trace per case; two servers that behave alike write the same bytes.

```bash
scripts/gametest.sh                     # every case on vanilla and on Paper, then Paper against vanilla; exit 1 on any difference
scripts/gametest.sh compare 'redstone/*'
scripts/gametest.sh vanilla             # vanilla only (also runs the Java GameTests)
scripts/gametest.sh paper               # Paper only: its traces in <work dir>/paper
scripts/gametest.sh diff                # compare the last traces again, no server run
scripts/gametest.sh failures            # the failed asserts of the last vanilla run: cases that are wrong about vanilla
scripts/gametest.sh stable              # vanilla twice against itself: a difference is a noisy case, fix the case
scripts/gametest.sh isolated            # vanilla twice, sharded and ordered differently: a difference is a case
                                        # that reads what an earlier case left (or a noisy one), fix the harness or the case
GAMETEST_ORACLE=paper scripts/gametest.sh stable    # Paper twice against itself; also isolated, failures
scripts/gametest.sh jar                 # gametest/build/azaleajs-gametest.jar: one jar, Fabric mod and Paper plugin, to hand out
scripts/gametest.sh jar-run             # that jar on a Fabric server (the oracle, must not fail) and on Paper, against it
scripts/gametest.sh results <dir|zip>   # someone else's run of that jar on its own, against vanilla (below, "Handing it to someone")
```

It needs Java 25 (`JAVA_HOME`), Python 3 and a network connection on the first build, for Gradle, Fabric's Loom and
Paper's dev bundle. Nothing outside this directory and `scripts/gametest*` is involved.

The Java side is three directories, each loader its own Gradle build sharing this directory's wrapper:

| Directory | What |
|---|---|
| `common/` | The runner: `Case`, `CaseFunction`, `MockPlayers`, `Pins`, `ForcedRandomTicks`, `CaseRunner` (manifest, slots, the runner's batches), `Bundle` (the case library a jar carries). No loader in it: what it needs beyond the server's public API is `Platform` |
| `fabric/` | The mod on vanilla: its entry point, `FabricPlatform` (the mixin accessors), the mixins, `JavaTests`. Its traces are `vanilla` |
| `paper/` | The Paper plugin (paperweight-userdev; Paper is not forked): its bootstrapper, which puts the cases in, `PaperPlatform` (reflection, Moonrise, Starlight) and `MockServerPlayer`. The jar carries the case library too. Its traces are `paper` |

The comparison prints a tally per top-level directory (how many cases differ in their traces, their packets, or have
no trace) and the totals; every difference, the first lines of each, is in `<work dir>/compare.txt`, and each shard's
last errors in `<work dir>/<side>-summary.txt`.

Each side runs on `GAMETEST_JOBS` servers at once (4), the cases split round robin, each server running its share one
case at a time; vanilla and Paper run at the same time, so `compare` starts twice that many servers, each with a 6 GB
heap. Gradle builds each loader once and writes the server's command (`fabric/`'s `runGametest
-PgametestCommand=<file>`, `paper/`'s `gametestCommand`), and the script starts it per shard in its own run dir.
Traces land in `~/.cache/azaleajs/gametest/<checkout>/{vanilla,paper}/<id>.trace` (`GAMETEST_WORK` moves it), merged
from `shards/<side>-<k>/`, which keep each server's log; the JUnit reports are `<side>-junit-<k>.xml` beside them.
Every checkout has its own work dir and every server a free port, so two checkouts can run at once. With
`GAMETEST_RUN_MEM=8G` (and systemd), each server runs in a user scope capped at that much memory.

Vanilla ships the framework but only one test of its own (`always_pass`). Mojang's internal suite is not in the jar, so
everything here is ours.

## Writing a case

Adding a case needs no build: drop a `.case` file under `cases/`, and its path without the extension is its id.

```
# What this shows, one line. Becomes the reason someone reads the diff.
size 8                  # the box: 8, 16 or 32 cubed. Default 8
ticks 20                # how long the case runs. Required
seed 7                  # pins every random source. Default 1
dump-every 1            # dump the box every N ticks. Default: only at the end
random-ticks 1          # force a random tick on every randomly ticking block every N ticks. Default 0, off
place corner            # middle (default), slot or corner: where the box stands in its slot (below)
copies 4                # run the case in 1 to 4 boxes at once. Default 1
forceload 100 90 255 98 # also force and settle the chunks of this area, x0 z0 x1 z1 from the box. Default none
0 fill ~ ~ ~ ~7 ~ ~2 minecraft:stone
2 setblock ~1 ~1 ~1 minecraft:redstone_block
5 assert execute if block ~3 ~1 ~1 minecraft:redstone_lamp[lit=true]
5 dump
```

Each line is `<tick> <action>`, run in file order within a tick. `~ ~ ~` is the box's lower north-west corner, and an
action is one of:

| Action | What it does |
|---|---|
| `<command>` | Runs it as an owner-level source, recording its messages and result |
| `assert <command>` | The same, and fails the GameTest unless the command succeeds with a non zero result |
| `dump` | Records every non-air block, block entity and entity in the box |
| `player <name> <verb> ...` | A mock player, below ("Mock players") |

The box is enclosed in barriers, floor included, so build your own floor. Prefer `dump-every 1` on short cases: a
difference nobody thought to assert is exactly what this library is for. An `assert` documents what the case is meant
to show, and a failed one on vanilla means the case is wrong about vanilla, not that another server is.

Anything a case changes outside its box lasts for the rest of the run: restore game rules and remove scoreboard
objectives in the case's last tick. `cases/preamble.commands` runs unrecorded before every case: it resets the time, the
weather, the difficulty and the common game rules, and turns off the spawners that run on the server's own clock. A case
that needs natural spawning or the like turns it on.

### Placement, copies and far areas

Slots are 128 blocks apart, the size of a region (8 chunks) on a server that ticks regions in parallel, Folia-style. On
vanilla and Paper a case runs the same wherever it stands; these headers place it where such a server would split it,
so the same cases test one too.

- **`random-ticks <every>`** forces random ticks. Every `every` game ticks, each block and fluid in the box that is
  randomly ticking gets one random tick, at the end of its chunk's `tickChunk`, where the level's own random ticks run.
  Before each position the level random and the position LCG are seeded from the case seed, the tick and the position
  in the box, so what a tick decides does not depend on which picks came before it, and every copy decides the same.
  The case's `random_tick_speed` is set to 0 first. The forced ticks start the tick after tick 0's lines and stop at
  the end. Within a chunk they go z, y, x; across chunks in the server's order (`ForcedRandomTicks.java`).
- **`place`**: by default (`middle`) a box stands at block 48 of its slot on both axes, so a box of 32 and the ring of
  3 chunks a mock player gets are chunks of one region. `place slot` stands it at the slot's corner instead (its ring
  then reaches into three other regions); `place corner` centres it on a slot corner, so the box's four quarters are in
  four regions, with the borders between `size / 2 - 1` and `size / 2`. Anything that crosses the middle of such a box
  crosses a border: a piston push, an entity, a hopper chain, a neighbour update (`cases/regions/`).
- **`copies <n>`** runs the case in `n` boxes at once, 33 slots apart in x, regions a parallel server may tick at the
  same time on different threads. Each tick runs every line in the first copy, then in the second, and so on, each
  dumped after its lines. The trace marks a copy's records `@<tick>/<copy>`. The command source stands at the copy's
  corner, but selectors are not limited to the box: use `distance=..32` or `dx`, never a bare `@e[tag=...]`.
  Scoreboard objectives are shared, and copies cannot have mock players. Copies can only meet through shared state, so
  the cases worth having make them meet there: one score every copy's command block writes, loot drawn from one random
  sequence, one POI manager, a shooter in another copy's region.
- **`forceload <x0> <z0> <x1> <z1>`** forces the chunks of an area, in blocks from each copy's box corner, and waits
  until they tick before tick 0, as the box's own chunks are (`Case.Forceload`). It is for what a case does past its
  box: the `far_writes_*` cases put a box at a slot's corner (`place slot`) and send a wind charge east with an
  `acceleration_power` that moves it 201 blocks in its first tick, so it lands two regions away within one tick. The
  area must stay clear of other slots' boxes (rows 81 to 127 blocks into a slot are nobody's) and the case clears it at
  its end.
- **`forceload-in <dimension> <x0> <z0> <x1> <z1>`** forces the chunks of an area of another dimension, in absolute
  blocks (512 a side at most), and waits until they tick before tick 0, as `forceload` does. For a case that goes
  there: generating them before the pins keeps what generation makes (the End island's crystals) out of the case's ids.
  With `~` on all four (`~`, `~-16`) the area counts from the box corner where `execute in <dimension>` puts it: its x
  and z times the teleport scale, floored, so in the Nether an eighth of the slot's (`Case.ForceloadIn`,
  `CaseRunner.forceloadInArea`). A Nether portal's exit is the traveller's position scaled the same way, so
  `forceload-in minecraft:the_nether ~ ~ ~ ~` settles the chunk of the exit of a player standing at x and z 0 to 7 of
  the box, and a chunk that ticks before a player arrives is ready to send, so which entities a mock is sent there does
  not ride on the wall clock (`gamerules/players_nether_portal_*`).
- **`volatile-packets <id>... [uncounted <id>...]`** masks those packets' CRC in this case's `.packets` comparison:
  bytes vanilla does not repeat in this case; ids after `uncounted` are not compared at all (below, "Packets").

### What makes a case worth having

Every case has to be able to catch something. Write it for a way the feature could be wrong, not to show the feature
exists: the edges of its rule (the 12th block a piston pushes and the 13th, the signal strength at 15 and at 16 away),
the order things happen in, what a failed attempt leaves behind. One case that walks a mechanism through its states
beats five that each poke it once. Say what it shows in the first line, and `assert` the point of it: the trace comparison
catches differences, the assert is what proves the case still does what it says.

Do not write cases about anything random in a way the pins do not hold: a case is only as good as its stability. Check
new ones with `scripts/gametest.sh stable`.

### Mock players

`player <name> <verb> [arguments]` drives a real `ServerPlayer` on a mock connection (`MockPlayers.java`). Each verb
builds the packet a client would send, encodes it with the server's own serverbound game codec and writes the frame into
the connection, which takes it as it takes a real client's: frame decoder, packet decoder and its limits, routing, the packet queue, the listener's epoch, the
handlers that run on the IO thread there. So the handlers' checks (reach, cooldowns, menu ids) apply, and so do the
codec's. Coordinates are relative to the box corner, without `~`.

| Verb | Sends |
|---|---|
| `join <x> <y> <z> [yaw] [pitch]` | Places the player, then waits (at most 10 s) until every chunk it sees is ready to send: a chunk goes out once its light is done, which runs between ticks, so without the wait a short case's first chunk batch came or not by the wall clock. Everything else, `gamemode`, `give`, `tp`, `effect`, `xp`, is a plain command |
| `leave` | Disconnects. The end of a case does this too |
| `move <x> <y> <z> [yaw] [pitch]`, `air ...` | A position packet, on the ground or not. Nothing else moves a player: there is no client physics, a player only falls when a case says so. `norot` sends the position without a rotation |
| `look <yaw> <pitch>`, `status ground\|air` | A rotation packet; the on-ground flag alone |
| `use <x> <y> <z> <face> [off]` | Use item on block: places, opens, flips. `<face>` is `up`, `north`...; the hit is the middle of that face |
| `useitem [off]`, `release` | Use item in the air; stop using (a bow, food is not released) |
| `mine <x> <y> <z> <face>`, `stopmine ...`, `abortmine ...` | Start, finish and abort breaking. Survival needs `stopmine` when the time is up, creative breaks at `mine` |
| `attack <selector>` | Attack, subject to the attack cooldown |
| `interact <selector> [off] [x y z]`, `interactsneak ...` | Interact with an entity, at a point relative to it (default its origin). Selectors here may not contain spaces |
| `vehicle <x> <y> <z> [yaw] [pitch] [ground]` | Where the client says its vehicle is: how a ridden boat, horse, pig or strider moves |
| `fly on\|off` | The creative flight toggle |
| `recipe <id> [max]` | The recipe book: fill the open grid with that recipe |
| `slotstate <slot> on\|off`, `bundle <slot> <index>`, `spectate <selector>` | A crafter slot toggle, a bundle selection, a spectator's teleport to an entity |
| `select <0-8>`, `swap`, `drop`, `dropall`, `stab` | Hotbar slot, swap hands, drop one, drop the stack, the spear's stab |
| `input [forward backward left right jump sneak sprint]` | The held keys. No key is the empty set. `sneak` is how a player crouches |
| `act <action> [data]` | `data` is the jump strength (0-100) for `start_riding_jump`. `start_sprinting`, `stop_sprinting`, `stop_sleeping`, `start_fall_flying`, `open_inventory`, `start_riding_jump`, `stop_riding_jump` |
| `click <slot> <button> <input>` | A click in the open menu: `pickup`, `quick_move`, `swap`, `clone`, `throw`, `quick_craft`, `pickup_all` |
| `button <id>`, `close`, `rename <text>`, `trade <n>`, `beacon <effect\|none> <effect\|none>` | Menu buttons (enchant, stonecutter...), close, the anvil's name, the villager's offer, the beacon's powers |
| `sign <x> <y> <z> <front\|back> <l1>\|<l2>\|<l3>\|<l4>` | The sign editor's result |
| `book <slot> <title\|-> <page>\|<page>` | Book and quill: `-` keeps it unsigned |
| `pick <x> <y> <z> [data]`, `pickentity <selector>` | Pick block |
| `paddle <0\|1> <0\|1>`, `respawn`, `command <text>` | Boat paddles, the respawn button, a command as the player types it (the player needs `op`) |

**Fields that can lie.** These verbs take `key=value` words and flag words after their arguments, anywhere in the line;
without them a verb sends what it always did. A key is lower case letters and digits, so a selector (`@e[type=pig]`)
is never one.

| Word | On | Sends |
|---|---|---|
| `seq=<n>` | `use`, `useitem`, `mine`, `stopmine`, `abortmine`, `drop`, `dropall`, `swap`, `release`, `stab` | That block change sequence instead of the next one (the mock's counter does not move) |
| `state=<n>`, `container=<n>` | `click`; `container=` also on `button`, `close`, `slotstate`, `recipe` | A state id, a container id other than the open menu's |
| `carried=<item>[,<count>]`, `slot<n>=<item>[,<count>]` | `click` | The cursor stack and the changed slots the client claims, hashed without components; `empty` is the empty stack. Without them a click claims nothing changed, so the server resyncs |
| `hit=<x>,<y>,<z>`, `inside` | `use` | The hit point, from the block's lower corner (not the box's), and the hit's inside flag |
| `id=<n>`, `id=self` | `attack`, `interact`, `interactsneak`, `pickentity`, `act` | An entity id in place of the selector (`act` sends the player's own id otherwise). `dump` prints ids |
| `uuid=<uuid>` | `spectate` | A UUID in place of the selector |
| `norot`, `collide` | `move`, `air`; `collide` on `look`, `status` | The position-only packet; the horizontal collision flag |
| `time=<ms>` | `chat` | The message's time stamp (by default one more than the mock's last) |

**What a mock does unasked, and how a case withholds it.** Each tick a mock first sends its tick end, then confirms a
pending teleport with the position the server sent, then the connection ticks, then it answers a pending keep-alive; it
sends `player_loaded` after `join` and `respawn`. `player <name> hold teleport|keepalive|loaded|tickend ...` stops that
(before `join`, too: `hold loaded` then needs it), `unhold ...` resumes it. The answers can then be sent by hand:

| Verb | Sends |
|---|---|
| `accept [<id>\|pending\|old] [x y z]` | A teleport confirmation: the pending id (default), the one before it, or any; with the coordinates the server sent unless given |
| `keepalive [<id>\|pending]` | A keep-alive answer: the last challenge, or any id |
| `loaded`, `tickend` | `player_loaded`, `client_tick_end` |

**Packets no gameplay verb sends.** Signed chat and chat sessions are left out: they need a profile key.

| Verb | Sends |
|---|---|
| `creative <slot> <item> [count]` | `set_creative_mode_slot`: the item as `give` reads it, components included (no spaces), any count; `empty` |
| `chat <text>` | An unsigned chat message, no last-seen messages |
| `swing` | `punch`: the arm swing (it has no hand) |
| `settings [view distance]` | `client_information`, the defaults unless `lang=`, `chat=full\|system\|hidden`, `colors=on\|off`, `skin=<mask>`, `hand=left\|right`, `filter=on\|off`, `listing=on\|off`, `particles=all\|decreased\|minimal` |
| `spectatoraction [id]` | `spectator_action` |
| `recipebook <crafting\|furnace\|blast_furnace\|smoker> <on\|off> <on\|off>`, `recipeseen <recipe>` | The recipe book's open and filtering settings; a recipe seen |
| `advancementtab <advancement>\|close` | The advancement screen's tab opened, or the screen closed |
| `difficulty <name>`, `lockdifficulty <true\|false>`, `gamemode <name>` | The packets, not the commands: the handlers' permission checks decide |
| `gamerulepacket <rule> <value> [<rule> <value>...]` | `set_game_rule` |
| `suggest <id> <text>` | A command suggestion request |
| `payload <channel> [hex]` | A custom payload, built by hand: the client's codec writes nothing for a channel it does not know |
| `batchreceived <chunks per tick>`, `ping <n>`, `pong <n>` | A chunk batch ack, a ping request, a pong |
| `commandblock <x> <y> <z> <sequence\|auto\|redstone> <flags\|-> [command]` | `set_command_block`; flags `c` conditional, `a` automatic, `t` track output |
| `cartcommand <selector\|id=<n>> [command]` | `set_command_minecart` |
| `structureblock <x> <y> <z> <update_data\|save_area\|load_area\|scan_area> <save\|load\|corner\|data> <name>` | `set_structure_block`, its other fields fixed |
| `jigsaw <x> <y> <z> <name> <target> <pool> <final state>`, `jigsawgenerate <x> <y> <z> <levels> [keep]` | `set_jigsaw_block`, `jigsaw_generate` |
| `testblock <x> <y> <z> <start\|log\|fail\|accept> [message]`, `testinstance <x> <y> <z> <action>` | `set_test_block`, `test_instance_block_action` (no test, size 1) |
| `entityquery <transaction> <selector\|id=<n>>`, `blockquery <transaction> <x> <y> <z>` | The tag queries |
| `cookie <key> [hex]`, `resourcepack <uuid> <action>` | A cookie answer, a resource pack status |

**Bytes as given.** `player <name> raw <hex>` sends one frame body, packet id and fields, behind the length the runner
adds; `rawframe <hex>` writes the bytes exactly as given: a bad length, two frames in one write, half a frame (the other
half has to follow in the same tick: the next tick starts with the mock's tick end, which lands inside it). Spaces in the
hex are ignored. The ids are the game protocol's packet ids for this Minecraft version.

A line that ends the mock's connection records why, `> [disconnect <name>] <reason>`, when it is a `raw` or `rawframe`
line, a verb from the last three tables, or uses a word from the second one (the verbs the library had before keep their
traces). A disconnected mock's lines do nothing, as a closed channel reads nothing. A verb whose packet the client's
codec itself refuses (a sign line of 385 characters) records `! player: the client cannot encode this packet`: send it
with `raw`.

System messages to a mock are recorded as `> [<name>] <text>`, overlay messages as `> [overlay <name>] <text>`. A player is
not in `dump`: use `data get entity <name>`, and `execute as <name> ...` to act as one. A case with a mock forces the chunks
around its box too, so the player's tickets cannot change which chunks tick. It also ticks the player every tick, as a
connection would: a dead player stays dead until `respawn`, a teleport is answered at the next tick, and each tick starts
with the client's tick-end packet, so a player may send one position per tick.

### The data pack

`files/` is copied next to each server before it starts, so `files/world/datapacks/gametest/` is a data pack on every
server. Functions, predicates, item modifiers, recipes, loot tables, advancements and tags a case needs go there
(`function gametest:hello`). Keep its files small and named after the case that uses them. Vanilla runs under Fabric
and Paper adds packs of its own, so `datapack list` cannot match.

Use a `.case` file for anything to compare. A method in `fabric/`'s `JavaTests.java` gets the whole `GameTestHelper`
API but runs on vanilla only: it is for checking a vanilla fact a case relies on.

## Reading a difference

```
DIFF entities/boat_water (16 lines)
    @5 entity e77d8c8e-...: vanilla ['7.535164672454694d'] paper ['7.260336239739053d']
```

`@5` is the tick, and the fields are the ones that differ. The trace has one record per line, positions relative to the
box:

| Record | Meaning |
|---|---|
| `@t $ <command>` | The command as written |
| `@t > <text>` | A message it sent |
| `@t = <success> <result>` | Its result callback |
| `@t ! assert failed: <command>` | |
| `@t block x y z <state>` | A non-air block |
| `@t be x y z <text>` | `data get block` on a block entity |
| `@t entity <uuid> id=<n> <text>` | `data get entity`, entities sorted by UUID |

The first differing tick is the one to debug: everything after it is usually the same difference echoing. A `packets`
difference is in the `.packets` files only (below, "Packets"). `scripts/gametest-compare.py <work dir> --base <dir>
--against <dir>` compares any two runs in the work dir; `--limit N` shows more of each difference.

## Why the traces can match at all

Two vanilla runs are byte identical, and that is what makes any difference from another server a finding. It takes all
of this:

- **The same server.** The mod runs on a plain `DedicatedServer`, not `GameTestServer`, which has its own world preset,
  feature flags and gamerules. Every server reads `server.properties` here: flat, seed 0, creative.
- **One case at a time per server,** each in its own slot, so a case cannot disturb the next. A case's slot is its
  position in the whole selection, the manifest's third column, whichever shard runs it; slot `n` stands at
  `(n % 32 * 128, 4, n / 32 * 128)` on every server, which also makes absolute coordinates in messages match. Cases
  never share a server's ticks: the level random, the random tick LCG, the entity counter and the unique seed are the
  level's or the process's, so two cases at once would draw from each other's.
- **No case reads what the last one left.** The preamble resets the game rules, time, weather and tick rate, and the pins
  below the randoms, the counters, the map id counter and the sleepers `ServerLevel` counted when the last case's
  players left. So a case's trace does not depend on which shard runs it or after which case; `isolated` checks that.
- **Pins at tick 0** (`Pins.java`): game time, the rain and thunder levels, the entity id counter, the overworld's level
  random and random tick LCG, `generateUniqueSeed` on the server thread, which is where every entity's random and UUID
  come from, the last map id (`MapIndex`) and the level's `SleepStatus`.
- **Not pinned: what vanilla draws from JDK randoms.** `RandomSource.createThreadLocalInstance()` (`spreadplayers`, the
  spawn finder's offset, a warden's anger conversion delay) and the other dimensions' randoms stay as nondeterministic
  as in vanilla. A case touching them asserts the outcome or a range and keeps the exact values out of its trace;
  `stable` shows when one does not.
- **Ticking chunks settled before tick 0.** Every case forces its chunks and waits until they tick: a forced chunk
  ticks only once its neighbours have loaded, on the wall clock, and random ticks draw from the level random.
- **Light settled every tick.** Each case tick first waits for the light thread to drain (`CaseFunction.settleLight`).
  At 20 ticks a second it always has; at the runner's 10000 it would race the case, and a crop's growth would depend
  on the wall clock.
- **The same players.** A mock's UUID comes from its slot and join order, and a player ticks in the case's slot, so a run
  of mocks draws the same random numbers.
- **The same commands.** An operator's command tree is vanilla's: the Fabric runner cancels the `/debugconfig` that
  Fabric's networking module registers in a development environment (`DebugConfigCommandMixin`; vanilla registers it
  only with its dev commands). Fabric's resource loader adds packs of its own (`fabric` and one per mod with
  resources), always enabled: the case library's boxes are in them, so they stay, and `/datapack enable|disable` answer
  the count without them (`DataPackCommandMixin`), vanilla's server's answer.

**A line runs now.** A real client's packet waits for the next tick's drain; a mock's must have been handled before the
case's next line, in the GameTest slot, or the trace would depend on threads. The runner writes the frame, waits on a
condition with a 5 s bound (never a sleep that hopes), then runs what it queued:

- It writes into the `EmbeddedChannel`'s inbound side on a netty thread of its own (`Netty Mock IO`), so the pipeline
  and the netty-thread handlers run where a real client's would, and the others meet `PacketUtils`, which queues them
  because the Server thread is not the one running them. The Server thread waits for that thread; while it waits on the
  Server thread (`executeBlocking`: a disconnect from a netty-thread handler), the server's task queue runs.
- Then it drains the `PacketProcessor` and the server's own task queue, not the levels' chunk tasks, until both are
  empty: a handler's exception goes where vanilla sends it (`onPacketError`, logged and suppressed, or a fault and a
  disconnect with "Internal Exception: ..." for the decoder's).

The mock's channel has what the configuration phase leaves: the inbound decoder unset until `placeNewPlayer` sets the
game protocol's (`UnconfiguredPipelineHandler.Inbound`), the outbound encoder the game protocol's. The mock encodes with
the client's side of `GameProtocols.Context` (infinite materials, command blocks), so a creative slot from a survival
player reaches the server's decoder, which skips it. Each tick's tick end, teleport confirmation and keep-alive answer
are frames like any verb's.

**What vanilla does not hold still.** A few orders come from identity hashes and change from one JVM run to the next.
The comparison sorts the ones that only show in output (attributes, the recipe book, gossips, effects, enchantments,
brain memories, `/help gamerule`; `canonicalize` in `scripts/gametest-compare.py`). One changes behaviour: `Brain`
runs behaviours of equal priority in the order of a HashMap keyed by `Activity`, so a villager, piglin or other brain
mob may draw its random numbers in a different order. A case about such a mob asserts the outcome and avoids printing
what the order decides; `stable` shows when one does not. Anything else that differs is reported.

## Writing a case that owns its environment

`isolated` (vanilla twice, sharded and ordered differently) is the check; what it has found so far, and the rule each
gives a case:

- **Natural random ticks draw from the level random** in every ticking chunk (three `nextInt(48)` per chunk per tick at
  the default speed, for precipitation, before any block). Which chunks tick used to depend on what ran before (timed
  tickets, released rings still settling); now the runner removes every overworld ticket outside a case's own areas
  and wait until only its chunks tick before the pins (`clearForeign`). A case that reads the level random after tick
  0 (drops, growth, mob choices) still sets `gamerule random_tick_speed 0` at tick 0, or uses `random-ticks`, unless
  natural random ticks are its subject: then its own chunks are all that draw.
- **Chunks a case loads in another dimension keep generating after it**, and what generation makes takes entity ids
  whenever it finishes, the next case's pinned ones too. The End's main island makes its spike crystals: force End
  chunks out in the void ring (`forceload add 512 0`), not at the origin; a case that goes there forces what it
  will load with `forceload-in`.
- **A Nether portal's first exit stands wherever the generated terrain fits a frame closest**, and the feature order
  between neighbouring Nether chunks is not fixed, so it moved from run to run. A case that
  sends a player through builds a sealed room at the exit and settles its chunk with `forceload-in
  minecraft:the_nether ~ ~ ~ ~` (`gamerules/players_nether_portal_creative_delay`).
- **Two mocks in a chunk that was not ready to send when they arrived see each other** (`ChunkMap.isChunkTracked`
  counts an unready chunk as tracked, a ready one waits to be sent and is not), and when it became ready is the wall
  clock's. Settle the chunk before tick 0 (`forceload-in`), or keep the second one a marker
  (`player/respawn_anchor_nether`). The same goes for a mock's first chunk batch: it goes out at the start of tick 1,
  so a player sent to another dimension at tick 0 gets that dimension's chunks, as many as were ready
  (`commands/teleport_dimensions` moves at tick 1).
- **Every case gets the same entity UUIDs** (the pinned unique seed). An entity left alive, or dying, outside the box
  makes the next case's `summon` fail with duplicate UUIDs: kill what the case made, and keep it in the box.
- **A slot's chunk ring touches the next row's** (slots n and n±32 share a chunk row with a player ring): what spawns
  on its own (raids) needs the area fenced.
- Loot tables' random sequences, the map id counter and the sleepers counted are reset for every case (preamble,
  pins); game rules a case changes and the preamble does not reset are the case's to restore, as are ops, teams,
  objectives, storage and the world border.

## Races

A case that differs in some whole runs only depended on timing: what a thread did when, or what an earlier case left
running. Waiting for one to flip is slow and says little; these checks name the usual causes in the trace itself.

**Checks in every run** (`!` records, so `failures` lists them and the comparison sees them):

- `! N entity ids taken between the pins and the first line`: something an earlier case started (chunks loading,
  generation in another dimension) made entities after this case pinned the id counter. Every id the case hands out
  moved with the wall clock. Find the earlier case in the shard's manifest and keep its loads inside its own ticks.
- `! N entity ids taken off the server thread during the case`: generation made entities while the case ran (a
  Nether chunk's striders, the End's crystals). When the worker got there decides every later id.

## Packets

A mock player's channel has the pipeline a real client's has, so every packet sent to it is encoded. Each case with
mock players gets a `.packets` file beside its trace, one line per frame each mock received, `<mock> <id> <length> <crc32>` (the game protocol's ids, hex), and the comparison
requires those to match too, as a multiset per mock: chunks go out as they are ready, on the wall clock, so the order
moves. `gametest-compare.py` masks the CRC of the packets whose bytes vanilla itself does not repeat (`VOLATILE_PACKETS`:
item stacks, whose enchantments are a hash map, sounds' seeds, chunk light, advancement times...) and leaves out
`light_update`. Cases where a player respawns differ run to run (`respawn_radius` picks the spot at random).

A packet whose bytes vanilla does not repeat in one case only goes in that case's `volatile-packets <id>...` line (hex,
as in the `.packets` file), with a comment saying why: the comparison masks their CRC for that case, as it does
`VOLATILE_PACKETS` everywhere; the runners ignore the line. The case still asserts what those packets carry. Find them
with two vanilla runs of the same selection (`stable`): a filtered selection moves the case to another slot, and every
coordinate with it. Ids after the word `uncounted` (`volatile-packets uncounted 26`) are left out of that case's
comparison altogether, as `light_update` is everywhere: for a packet vanilla sends a wall-clock number of times there,
which the case is not about (`forget_level_chunk` in `commands/coverage/waypoint_ranges`: one per dropped chunk that
was not yet ready to send).

## Paper

`paper/` is a Paper plugin with a bootstrapper, built with paperweight-userdev against the dev bundle: Paper is not
forked or patched, and nothing but the plugin's jar is needed. `gametestCommand` writes a command that starts the dev
bundle's own server (its `mojangMappedServerRuntime` classpath, `org.bukkit.craftbukkit.Main`) with the plugin
(`--add-plugin=`). Its traces go to `<work dir>/paper`, its shards to `shards/paper-<k>/`. The comparison takes either
side as the base: `--against paper` (the default) against vanilla, `--base paper --against paper-first` for `stable`.

How the plugin puts the cases in, and where it differs from the mod:

- **The bootstrapper** (`GameTestBootstrap`) runs before Minecraft's own bootstrap, so the test functions go into
  `test_function` before it freezes, as the mod's do. The test instances, the boxes and the case library's data pack are
  one data pack it writes and the server discovers (`LifecycleEvents.DATAPACK_DISCOVERY`), so a `/reload` keeps them.
- **Overrides, not injections.** The mock's player is a `ServerPlayer` subclass that records its system messages
  (`MockServerPlayer`; Paper keeps the player object through a respawn). The fields the runner reads or pins are reached
  by reflection (`PaperPlatform`; Paper runs Mojang's names). What Fabric's mixins inject into a method body has no
  override: on Paper the forced random ticks run at the start of the case's tick, at the same game time, not at the end
  of each chunk's `tickChunk`; `generateUniqueSeed` is not pinned (Paper's entities draw from the shared random below
  instead); and the off-thread entity id check never fires.
- **Moonrise and Starlight.** Paper's chunk system holds the tickets (`TicketStorage.removeTicketIf` throws), and a
  ticket's removal holds its chunk at its level for one more tick with an `UNKNOWN` ticket: `clearForeign` removes
  vanilla's ticket types and the player chunk loader's there, unforces forced chunks through the level, and ticks the
  ticket manager once so the last case's chunks stop ticking. The light is settled when Starlight's queue is empty and
  no chunk holds a light work ticket.
- **What the mock reads.** A listener keeps every keep-alive it sent until it is answered, and wants the oldest first.
  A command output names a Bukkit sender (`NullCommandSender`, as `CommandSource.NULL`). A trace records a message's whole
  text (`Platform.text`): Paper's `TranslatableContents` stops flattening after 32 parts and writes `...`.
- **Pins Paper needs beyond vanilla's** (`PaperPlatform.pinExtra`). Every entity draws from `Entity.SHARED_RANDOM`, one
  for the process and locked against `setSeed`: the pins seed it past the lock, and the level's `simpleRandom`, which
  Paper's random ticks draw from. A player's chunk loader loads and sends at a rate per second of wall time: the plugin
  makes the rates unlimited.
- **Not on Paper:** the Java GameTests (Fabric's `@GameTest`).

A comparison with Paper on either side reads NBT text as unordered: every compound's keys are sorted and Paper's own
keys (`Paper.*`, `Bukkit.*`, `Spigot.*`, `WorldUUIDLeast`/`Most`) left out, on both sides. Paper's `CompoundTag` is a
fastutil open hash map where vanilla's is a `HashMap`, so `data get` lists keys in another order; two vanilla runs
still compare the order.

Most cases differ on Paper, and most for a handful of reasons, so read a difference by its first record: a joining
player is sent its own "joined the game" (every case with a mock), every entity draws from the one shared random, so
entity UUIDs and what an entity draws differ (and the dump, sorted by UUID, with them), an unopened loot chest has
`Items: []`, `/debug` is not a command, a command error and its context are one message, and Paper has its own random
tick algorithm.

Paper repeats itself less than vanilla: sending chunks and entity updates at points the pins do not hold, it differs in
packets from run to run, and mobs and natural spawning differ by what `generateUniqueSeed` seeds, which a plugin cannot
pin. A difference against Paper in such a case is not a finding by itself: `GAMETEST_ORACLE=paper scripts/gametest.sh
stable` says which cases Paper does not repeat.

### Handing it to someone

`scripts/gametest.sh jar` builds `gametest/build/azaleajs-gametest.jar`, the jar to hand out: the Fabric mod and the Paper
plugin as one (`scripts/gametest-jar.py` merges the two loaders' Gradle jars). Fabric reads its `fabric.mod.json`, Paper
its `paper-plugin.yml` (and `paperweight-mappings-namespace: mojang` in the manifest, so Paper does not remap it), and
neither loads the other's classes. The runner is in it once: both loaders compile `common/` to the same bytes, and the
merge fails naming the classes if they ever differ (the runner then calls something Paper changed, which belongs behind
`Platform`). It carries the case library, the data pack, the `server.properties` the cases need and the commit it was
built from (`azaleajs-gametest/` inside it).

Dropped into the `plugins/` of a Paper server (or a Paper fork), or the `mods/` of a Fabric server, not started by
`gametest.sh`, it unpacks the cases into `azaleajs-gametest/` (`plugins/azaleajs-gametest/` on Paper; in the server's
folder on Fabric, which also copies the data pack into the world's `datapacks/`), selects them as `gametest.sh` does
(every case, or `-Dgametest.cases='redstone/*'`; the same ids get the same slots), runs them and stops the server. A new
folder needs nothing else: with no server.properties the jar writes its own before the server reads it. An existing one
must be the jar's (flat, seed 0...), on a world made with them: otherwise the jar names the lines, writes the file to use
as `server.properties.gametest` and stops the server before it makes a world (Paper would otherwise carry on without the
plugin). What comes back is that `azaleajs-gametest/` folder (or a zip of it), its traces in `paper/` or `vanilla/` by
the loader: `scripts/gametest.sh results <dir|zip>` takes its selection as the manifest, runs vanilla on it and compares
its traces (`paper-results` or `vanilla-results`) against vanilla, warning when the cases changed since the jar's
commit.

The jar nests the Fabric API modules the mod needs (`fabric-gametest-api-v1`, `fabric-lifecycle-events-v1` and the four
they depend on, jar-in-jar), so a Fabric server needs only the loader: it then runs the modules `gametest.sh` does, not
all of Fabric API, whose other mixins would make the oracle less vanilla. A server that has Fabric API too takes the
newer of each module. Outside a development environment the Java GameTests do not register, and the runner leaves them
out.

`scripts/gametest.sh jar-run [glob]` does what someone else would, on both loaders at once, one server each with the
whole selection: the jar in `mods/` of a Fabric server started by Fabric's own server launcher (fetched once into
`GAMETEST_FABRIC_SERVER`, `~/.cache/azaleajs/fabric-server-26.3`, with the vanilla server and the libraries) and in
`plugins/` of the dev bundle's Paper server. Fabric is the source of truth and must never fail: a failed assert, a
missing trace or a failed test there (`<work dir>/jar-fabric-failures.txt`, its JUnit report) fails the run. Paper is
compared against Fabric's traces (`vanilla-jar`, `paper-jar`), every difference in `<work dir>/jar-paper.txt`:
reported, never a failure.

`../gradlew -p paper jar` alone still makes a Paper-only jar with the library (`paper/build/libs/`); Fabric's own jar has
no library, and without `gametest.sh` does nothing.

## Updating Minecraft

Set the versions in `fabric/gradle.properties` (from <https://fabricmc.net/develop>), `DataVersion` in the `box*.snbt`
structures (`common/`), and `minecraft` in `fabric/src/main/resources/fabric.mod.json`. Fabric's hook that the case
registration rides on (`FabricGameTestModInitializerMixin`) is implementation detail and may move between Fabric API
versions. For Paper, `paper_dev_bundle` in `paper/gradle.properties` (the `io.papermc.paper:dev-bundle` versions at
<https://repo.papermc.io>) and `api-version` in `paper-plugin.yml`; a field Paper renamed fails `PaperPlatform.Fields`'
initializer at the first case. Then run `scripts/gametest.sh stable` and `failures`: a case that no longer holds on
vanilla is wrong about the new version.
