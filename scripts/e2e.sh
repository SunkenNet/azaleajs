#!/usr/bin/env bash
# End-to-end: a vanilla 26.3 server (pinned, sha1-checked, offline mode, seed "plains", mobs on) and real bots.
#
#   scripts/e2e.sh                 every part below except the renderer and scale
#   scripts/e2e.sh --render        only the renderer part
#   scripts/e2e.sh --only <part>   one part: archetypes, goap_scripts, squads, mix, sessions, scripts, scenarios, cli,
#                                  flags, conduct, mcp, drive, render, scale, strict
#   ARCHETYPES="miner fighter" scripts/e2e.sh --only archetypes
#
# Parts:
#   archetypes  each archetype alone, 2 bots, 60 s: its own sign of work, no problems, no kicks
#   goap_scripts  the goap archetype with the example GOAP scripts loaded (-o scripts=[js/examples/goap, ...]): every
#               scripted goal, action, sensor, controller and utility goal registered, and each ran (the world feeds
#               them food, husks and a hit)
#   squads      a squad of four builds small_shelter (blocks placed), then husks come: DefendArea (lookout, combatants)
#   mix         every archetype together: 200 bots over 4 runtime threads for 120 s (peak RSS and CPU are printed)
#   sessions    bots that leave after ~15 s and come back after ~5 s (--session, --rejoin)
#   scripts     a TypeScript script, examples/echo-bot.js driven by a companion bot, and a dialog and title shown
#               from the console (tests/e2e/dialog-bot.js)
#   scenarios   scenario files from a --scripts folder (tests/e2e/scripts): groups and after(), a scenario's own
#               check and allow, the five built-in chat checks
#   cli         the run's lines (start line and progress on stderr, the summary and report path on stdout, the default
#               names bot_0, bot_1, the report's totals) with -o chatEvery; --json and a scenario's server; list and
#               types; the exit codes (1 for a failed run, 2 for a usage error)
#   flags       drifter bots sent to their hashed homes (-o teleportToHome) under --name, --max-logins and
#               --progress-every; GOAP brain profiles dealt round-robin (-o profiles=[...]); --prometheus-port scraped
#               during a run; --mcp-port reached through mcp-bridge
#   conduct     a server with a code of conduct (enable-code-of-conduct): the bots accept it and play
#   mcp         the MCP smoke test (scripts/mcp-smoke.py)
#   drive       the DrivenPlayer control channel (scripts/drive-smoke.py)
#   render      one bot with --render --screenshot: the PNG must not be one colour
#   scale       (only with --only scale) SCALE_BOTS (2100) bots in one MCP process over SCALE_SERVERS (4) servers
#   strict      (only with --only strict) a stock server of its own (SERVER_PROFILE=stock, no console command at all)
#               and STRICT_BOTS (4) survival bots for STRICT_SECONDS (900): everyone joins, no problems, at least one
#               reaches Stone Age (story/mine_stone) by the server's advancement packets, and the report has its facets
#
# Logs and reports go to run/e2e/. Exits 1 when any part failed.
set -uo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
PORT="${E2E_PORT:-25600}"
SERVER_DIR="$ROOT/run/e2e/server"
OUT="$ROOT/run/e2e"
ADDRESS="127.0.0.1:$PORT"
MODE="all"
ONLY=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --render) MODE="render" ;;
    --only) ONLY="$2"; shift ;;
    *) echo "usage: $0 [--render] [--only part]" >&2; exit 2 ;;
  esac
  shift
done
mkdir -p "$OUT"
TAGS=()
if [[ "$MODE" == "render" || "$ONLY" == "render" ]]; then
  TAGS=(-tags render)
fi
if [[ -n "${AZALEAJS_BIN:-}" ]]; then
  BIN="$AZALEAJS_BIN"
else
  echo "== building${TAGS:+ (render)}"
  BIN="$ROOT/target/go/azaleajs"
  (cd "$ROOT" && CGO_ENABLED=0 go build -mod=readonly "${TAGS[@]}" -o "$BIN" ./cmd/azaleajs)
fi

FAILED=()
PASSED=()
pass() { PASSED+=("$1"); echo "PASS $1"; }
fail() { FAILED+=("$1"); echo "FAIL $1"; }
console() { scripts/server.sh cmd "$SERVER_DIR" "$@"; }

start_server() {
  scripts/server.sh stop "$SERVER_DIR" 2>/dev/null
  rm -rf "$SERVER_DIR"
  echo "== starting the server on $ADDRESS (seed plains)"
  LEVEL_SEED=plains scripts/server.sh start "$SERVER_DIR" "$PORT" 26.3 \
    "difficulty=easy" "spawn-monsters=true" "max-players=500" "view-distance=6" >/dev/null || { echo "the server did not start"; exit 1; }
  console "gamerule advance_time false"
  console "time set day"
  console "gamerule advance_weather false"
  console "gamerule spawn_phantoms false"
}
stop_server() { scripts/server.sh stop "$SERVER_DIR"; }
# The names starting with <prefix> the server has seen join, from its log.
joined_names() {
  grep -ao "\b$1[A-Za-z0-9_]* joined the game" "$SERVER_DIR/logs/latest.log" 2>/dev/null | awk '{print $1}' | sort -u
}
trap stop_server EXIT

# What the world needs for an archetype to have something to do, run a few seconds after its bots joined.
prepare() {
  local archetype="$1"
  sleep 6
  case "$archetype" in
    eat)
      console "give @a minecraft:bread 16"
      # A block in front of each bot's eyes: eating must not turn into a click on it.
      console "execute as @a at @s anchored eyes run setblock ^ ^ ^1 minecraft:stone"
      console "effect give @a minecraft:hunger 6 255 true" ;;
    builder|squad)
      console "give @a minecraft:cobblestone 64" ;;
    clicker|gatherer)
      console 'execute at @a run setblock ~2 ~ ~1 minecraft:chest{Items:[{Slot:0b,id:"minecraft:bread",count:3}]} replace'
      console 'execute at @a run summon minecraft:item ~1 ~1 ~-1 {Item:{id:"minecraft:apple",count:2}}'
      console "execute at @a run summon minecraft:villager ~-2 ~ ~2 {NoAI:1b}" ;;
    lumberjack)
      console "execute at @a run place feature minecraft:oak ~4 ~ ~4"
      console "execute at @a run place feature minecraft:birch ~-4 ~ ~3" ;;
    hunter|flee|hide|investigate|brawler|survivor|scout|casual)
      for wave in 1 2 3 4; do
        console "execute at @a run summon minecraft:husk ~6 ~ ~5"
        sleep 12
      done ;;
  esac
}

part_archetypes() {
  # Every file of js/archetypes is an archetype of the same id; the GOAP brains go last.
  local list="${ARCHETYPES:-$(ls js/archetypes | sed 's/\.js$//' | grep -v -e '^goap$' -e '^autonomous$' | tr '\n' ' ') goap autonomous}"
  for archetype in $list; do
    local report="$OUT/archetype-$archetype.json"
    console "kill @e[type=!minecraft:player]"
    console "time set day"
    prepare "$archetype" &
    local preparing=$!
    "$BIN" run "$archetype:2" --server "$ADDRESS" --duration 60s --join-rate 2 --quiet --report "$report" \
      >"$OUT/archetype-$archetype.log" 2>&1
    wait "$preparing" 2>/dev/null
    if python3 -I scripts/e2e-check.py archetype "$archetype" "$report"; then
      pass "archetype $archetype"
    else
      fail "archetype $archetype"
    fi
  done
}

# Something for each example GOAP script to do: food and hunger (eat_when_hungry plans quick_eat and its scripted
# quickEat controller), husks (the scripted defend goal), then a hit that leaves the bots critical near them (flee).
# Blocks to mine (clear_blocks) and places to walk (reach_objective) are always there.
prepare_goap_scripts() {
  sleep 6
  console "give @a minecraft:bread 16"
  console "effect give @a minecraft:hunger 10 255 true"
  sleep 10
  console "execute at @a run summon minecraft:husk ~5 ~ ~5"
  sleep 6
  console "execute at @a run summon minecraft:husk ~3 ~ ~-3"
  console "damage @a 15"
  sleep 12
  console "kill @e[type=minecraft:husk]"
}

part_goap_scripts() {
  local scripts="[\"$ROOT/js/examples/goap\",\"$ROOT/js/examples/sample_greeter.ts\"]"
  local report="$OUT/goap-scripts.json"
  console "kill @e[type=!minecraft:player]"
  console "time set day"
  prepare_goap_scripts &
  local preparing=$!
  "$BIN" run goap:2 -o "scripts=$scripts" --server "$ADDRESS" --duration 65s --join-rate 2 --quiet --report "$report" \
    >"$OUT/goap-scripts.log" 2>&1
  wait "$preparing" 2>/dev/null
  if python3 -I scripts/e2e-check.py goap-scripts "$report"; then
    pass "goap with the example scripts"
  else
    fail "goap with the example scripts ($OUT/goap-scripts.log)"
  fi
}

# Samples a process every 2 s into <file>: its RSS in KB and its CPU over the last 2 s, in % of one core (from
# /proc/<pid>/stat: ps's %cpu is the average since the process started, not what it uses now).
watch_usage() {
  local pattern="$1" file="$2" pid="" last="" ticks
  local hz
  hz=$(getconf CLK_TCK)
  : >"$file"
  while sleep 2; do
    [[ -n "$pid" && -d "/proc/$pid" ]] || { pid=$(pgrep -f "$pattern" | head -1); last=""; }
    [[ -n "$pid" && -r "/proc/$pid/stat" ]] || continue
    ticks=$(awk '{ print $14 + $15 }' "/proc/$pid/stat" 2>/dev/null) || continue
    if [[ -n "$last" ]]; then
      echo "$(awk '/^VmRSS:/ { print $2 }' "/proc/$pid/status" 2>/dev/null) $(( (ticks - last) * 100 / hz / 2 ))" >>"$file"
    fi
    last=$ticks
  done
}

# A squad with a threat: four bots (two builders, two gatherers) build small_shelter with the cobblestone they are
# given; then husks come, a member spots one, and the squad switches to DefendArea (a lookout scans, three combatants
# chase and fight).
part_squads() {
  local report="$OUT/squads.json"
  console "kill @e[type=!minecraft:player]"
  console "time set day"
  ( sleep 7; console "give @a minecraft:cobblestone 64"
    sleep 40; console "execute at @r run summon minecraft:husk ~6 ~ ~5"; console "execute at @r run summon minecraft:husk ~-5 ~ ~4"
    sleep 15; console "execute at @r run summon minecraft:husk ~5 ~ ~-5" ) &
  local preparing=$!
  "$BIN" run squad:4 --server "$ADDRESS" --duration 80s --join-rate 2 --quiet --report "$report" >"$OUT/squads.log" 2>&1
  local code=$?
  wait "$preparing" 2>/dev/null
  console "kill @e[type=minecraft:husk]"
  if [[ $code -eq 0 ]] && python3 -I scripts/e2e-check.py squads "$report"; then
    pass "squad builds small_shelter, then defends it (DefendArea on an enemy spotted)"
  else
    fail "squad with a threat (exit $code; $OUT/squads.log)"
  fi
}

part_mix() {
  local all
  all="$(ls js/archetypes | sed 's/\.js$//' | sed 's/$/:1/' | tr '\n' ',' | sed 's/,$//')"
  local report="$OUT/mix.json"
  console "kill @e[type=!minecraft:player]"
  echo "== mix: 200 bots, 4 threads, 120 s"
  watch_usage "azaleajs run --mix" "$OUT/mix-usage.txt" &
  local watcher=$!
  "$BIN" run --mix "$all" --count 200 --threads 4 --join-rate 20 --duration 120s --server "$ADDRESS" \
    --report "$report" >"$OUT/mix.log" 2>&1
  kill "$watcher" 2>/dev/null
  local peak_rss peak_cpu
  peak_rss=$(awk '{ if ($1 > max) max = $1 } END { printf "%.0f", max / 1024 }' "$OUT/mix-usage.txt")
  peak_cpu=$(awk '{ if ($2 > max) max = $2 } END { printf "%.0f", max }' "$OUT/mix-usage.txt")
  echo "mix: peak RSS ${peak_rss} MB, peak CPU ${peak_cpu}% (of one core)" | tee "$OUT/mix-peak.txt"
  if python3 -I scripts/e2e-check.py mix "$report" 200 "$OUT/mix.log"; then
    pass "mix 200 bots"
  else
    fail "mix 200 bots"
  fi
}

part_sessions() {
  local report="$OUT/sessions.json"
  "$BIN" run --mix wanderer:1,idle:1,miner:1 --count 10 --threads 2 --session 15s --rejoin 5s \
    --duration 60s --server "$ADDRESS" --report "$report" >"$OUT/sessions.log" 2>&1
  local code=$?
  if [[ $code -eq 0 ]] && python3 -I scripts/e2e-check.py sessions "$report"; then
    pass "sessions and rejoin"
  else
    fail "sessions and rejoin (exit $code)"
  fi
}

part_scripts() {
  local code
  "$BIN" run tests/e2e/typescript-bot.ts --server "$ADDRESS" --duration 60s --quiet --report "$OUT/typescript.json" \
    >"$OUT/typescript.log" 2>&1
  code=$?
  if [[ $code -eq 0 ]] && grep -q "typescript bot: ok" "$OUT/typescript.log"; then
    pass "TypeScript script"
  else
    fail "TypeScript script (exit $code; $OUT/typescript.log)"
  fi
  # The echo test walks a friend 10 blocks off and has the echo bot follow: on a world the archetypes and the mix have
  # dug and built on, that walk can be blocked. Lay open, flat ground round the spawn (the console runs at it) first.
  console "fill ~-14 ~ ~-14 ~14 ~6 ~14 minecraft:air"
  console "fill ~-14 ~-1 ~-14 ~14 ~-1 ~14 minecraft:grass_block"
  MC_HOST=127.0.0.1 MC_PORT="$PORT" MC_USERNAME=echo_bot "$BIN" run tests/e2e/echo-companion.js --server "$ADDRESS" \
    --duration 90s --quiet --report "$OUT/echo.json" >"$OUT/echo.log" 2>&1
  code=$?
  if [[ $code -eq 0 ]] && grep -q "echo bot: ok" "$OUT/echo.log"; then
    pass "examples/echo-bot.js"
  else
    fail "examples/echo-bot.js (exit $code; $OUT/echo.log)"
  fi
  # The dialog: a notice with a body line, a text input and a button whose dynamic/run_command uses the input.
  local dialog='{type:"minecraft:notice",title:"Pick a side",body:{type:"minecraft:plain_message",contents:"Where to?"},inputs:[{type:"minecraft:text",key:"side",label:"Side"}],action:{label:"Go",action:{type:"minecraft:dynamic/run_command",template:"msg dialog_bot $(side)"}}}'
  rm -f "$OUT/dialog.log"
  ( until grep -q "dialog bot: ready" "$OUT/dialog.log" 2>/dev/null; do sleep 1; done
    sleep 2; console "dialog show dialog_bot $dialog"
    sleep 8; console "dialog show dialog_bot $dialog"
    sleep 3; console "dialog clear dialog_bot"
    sleep 2; console 'title dialog_bot title "Dialog done"' ) &
  local shower=$!
  "$BIN" run tests/e2e/dialog-bot.js --server "$ADDRESS" --duration 60s --quiet --report "$OUT/dialog.json" \
    >"$OUT/dialog.log" 2>&1
  code=$?
  kill "$shower" 2>/dev/null
  if [[ $code -eq 0 ]] && grep -q "dialog bot: ok" "$OUT/dialog.log"; then
    pass "dialogs and titles (tests/e2e/dialog-bot.js)"
  else
    fail "dialogs and titles (exit $code; $OUT/dialog.log)"
  fi
}

# Scenario files from a --scripts folder: tests/e2e/scripts/scenarios.
part_scenarios() {
  local code said scripts="$ROOT/tests/e2e/scripts"
  "$BIN" run groups --scripts "$scripts" --server "$ADDRESS" --report "$OUT/scenario-groups.json" \
    >"$OUT/scenario-groups.log" 2>&1
  code=$?
  if [[ $code -eq 0 ]] && grep -q "scenario after: ok" "$OUT/scenario-groups.log"; then
    pass "scenario file: groups, options, after()"
  else
    fail "scenario groups (exit $code; $OUT/scenario-groups.log)"
  fi
  local scenario_flagged scenario_allowed
  for name in flagged allowed; do
    ( sleep 8; console "say scenario-flag-zz" ) &
    said=$!
    "$BIN" run "$name" --scripts "$scripts" --server "$ADDRESS" --report "$OUT/scenario-$name.json" \
      >"$OUT/scenario-$name.log" 2>&1
    code=$?
    wait "$said" 2>/dev/null
    printf -v "scenario_$name" '%s' "$code"
  done
  if [[ $scenario_flagged -eq 1 && $scenario_allowed -eq 0 ]] \
    && python3 -I scripts/e2e-check.py problem "$OUT/scenario-flagged.json" e2e-flag; then
    pass "scenario checks and allow (the server's line fails one run, the allowed one passes)"
  else
    fail "scenario checks: flagged exit $scenario_flagged, allowed exit $scenario_allowed"
  fi
  # The five built-in chat checks (js/azaleajs/checks.js) with nothing allowed: the server says one offending line per
  # check, and the scenario's sayer bot one of its own per check, which echo suppression must pass over.
  ( sleep 10
    console "say !e2e.lobby.welcome!"
    console "say <gold>e2e server tag"
    console "say e2e hello {player}"
    console "say An internal error occurred (e2e)"
    console "say e2e coins: null" ) &
  said=$!
  "$BIN" run builtin-checks --scripts "$scripts" --server "$ADDRESS" --report "$OUT/scenario-builtin-checks.json" \
    >"$OUT/scenario-builtin-checks.log" 2>&1
  code=$?
  wait "$said" 2>/dev/null
  if [[ $code -eq 1 ]] && python3 -I scripts/e2e-check.py builtin-checks "$OUT/scenario-builtin-checks.json"; then
    pass "scenario checks: the five built-in chat checks trip on the server's lines, not the bots' own"
  else
    fail "built-in chat checks (exit $code; $OUT/scenario-builtin-checks.log)"
  fi
}

# The run command line: what it prints where, its report, the scenario's server, list and types, and the exit codes.
part_cli() {
  local code
  # Two bots on a mix with chat lines every 2 s: the start line and progress lines on stderr (tps, and rtt from the
  # bots' pings), the summary and the report's path on stdout, the default names, and the report's totals.
  "$BIN" run --mix idle:1,miner:1 --count 2 -o chatEvery=2 --duration 30s --progress-every 5s --server "$ADDRESS" \
    --report "$OUT/cli-lines.json" >"$OUT/cli-lines.out" 2>"$OUT/cli-lines.err"
  code=$?
  if [[ $code -eq 0 ]] \
    && python3 -I scripts/e2e-check.py run-lines "$OUT/cli-lines.out" "$OUT/cli-lines.err" "$OUT/cli-lines.json" "$ADDRESS"; then
    pass "run lines: start and progress on stderr, summary and report path on stdout, bot_0 and bot_1, totals"
  else
    fail "run lines (exit $code; $OUT/cli-lines.err)"
  fi
  if [[ $code -eq 0 ]] && python3 -I scripts/e2e-check.py counter "$OUT/cli-lines.json" chat-every; then
    pass "-o chatEvery: the bots chat"
  else
    fail "-o chatEvery (exit $code; $OUT/cli-lines.err)"
  fi
  # A scenario's `server`: no --server on the command line, so the bots go where the scenario says; --json prints the
  # report on stdout, --quiet leaves out the progress lines.
  local scenario="$OUT/cli-server.scenario.js"
  printf "export default { description: 'the scenario names the server', duration: '10s', server: '%s',\n  bots: [{ archetype: 'idle', count: 1 }] };\n" \
    "$ADDRESS" >"$scenario"
  env -u AZALEAJS_SERVER "$BIN" run "$scenario" --quiet --json --report "$OUT/cli-server.json" \
    >"$OUT/cli-server.out" 2>"$OUT/cli-server.err"
  code=$?
  if [[ $code -eq 0 ]] && python3 -I scripts/e2e-check.py scenario-server "$OUT/cli-server.out" "$OUT/cli-server.err" \
    "$OUT/cli-server.json" "$ADDRESS"; then
    pass "a scenario's server, --json and --quiet"
  else
    fail "scenario server (exit $code; $OUT/cli-server.err)"
  fi
  # list (the bundled archetypes, and the scenarios of a --scripts folder) and types.
  "$BIN" list --scripts "$ROOT/tests/e2e/scripts" >"$OUT/list.log" 2>&1
  code=$?
  if [[ $code -eq 0 ]] && grep -q "^archetypes:" "$OUT/list.log" && grep -qE "^  wanderer +" "$OUT/list.log" \
    && grep -qE "^  groups +3 bot\(s\)" "$OUT/list.log"; then
    pass "list"
  else
    fail "list (exit $code; $OUT/list.log)"
  fi
  "$BIN" types >"$OUT/types.d.ts" 2>"$OUT/types.err"
  code=$?
  if [[ $code -eq 0 ]] && grep -q "declare module 'azaleajs:goap'" "$OUT/types.d.ts"; then
    pass "types"
  else
    fail "types (exit $code; $OUT/types.err)"
  fi
  # Exit codes: a run whose bots cannot reach the server fails (1); a command line that is wrong is a usage error (2).
  "$BIN" run idle:1 --server 127.0.0.1:1 --duration 5s --report "$OUT/unreachable.json" >"$OUT/unreachable.log" 2>&1
  local failed=$?
  local usages=() args
  : >"$OUT/usage.log"
  for args in "run --mix idle:1 --no-such-flag" "run" "run idle:1 --duration soon" "run idle:1 --session 10s" \
    "run wanderer:1 --mix idle:1" "run idle:1 --name has-a-dash"; do
    # shellcheck disable=SC2086
    "$BIN" $args >>"$OUT/usage.log" 2>&1
    usages+=("$?")
  done
  if [[ $failed -eq 1 && "${usages[*]}" == "2 2 2 2 2 2" ]]; then
    pass "exit codes (a failed run 1, usage errors 2)"
  else
    fail "exit codes: a failed run gave $failed, usage errors ${usages[*]} ($OUT/usage.log)"
  fi
}

part_mcp() {
  rm -rf "$OUT/mcp-scripts" && mkdir -p "$OUT/mcp-scripts"
  if E2E_SERVER_DIR="$SERVER_DIR" python3 -I scripts/mcp-smoke.py "$BIN" "$ADDRESS" "$OUT/mcp-scripts" >"$OUT/mcp.log" 2>&1; then
    pass "MCP smoke"
  else
    fail "MCP smoke ($OUT/mcp.log)"
  fi
  grep -E "^(ok|FAIL)" "$OUT/mcp.log" | sed 's/^/    /'
}

part_drive() {
  if E2E_SERVER_DIR="$SERVER_DIR" python3 -I scripts/drive-smoke.py "$BIN" "$ADDRESS" >"$OUT/drive.log" 2>&1; then
    pass "DrivenPlayer control channel"
  else
    fail "DrivenPlayer control channel ($OUT/drive.log)"
  fi
  grep -E "^(ok|FAIL)" "$OUT/drive.log" | sed 's/^/    /'
}

# The run's flags that shape a crowd.
part_flags() {
  local code
  # Survival bots sent to their hashed homes (they need op for the teleport, 1.5 s after they spawn: op them while
  # they join), named by --name, logging in one at a time (--max-logins 1), with a progress line every 4 s.
  ( for _ in $(seq 16); do
      for name in St_0 St_1 $(joined_names St_); do console "op $name"; done
      sleep 0.5
    done ) >/dev/null 2>&1 &
  local opping=$!
  "$BIN" run drifter:2 --server "$ADDRESS" --name St_ --duration 30s --join-rate 2 --max-logins 1 --progress-every 4s \
    -o teleportToHome=true -o worldBorder=64 -o homeRadius=10 --report "$OUT/flags-drifter.json" \
    >"$OUT/flags-drifter.log" 2>&1
  code=$?
  wait "$opping" 2>/dev/null
  for name in St_0 St_1 $(joined_names St_); do console "deop $name"; done
  if [[ $code -eq 0 ]] && python3 -I scripts/e2e-check.py drifter-homes "$OUT/flags-drifter.log" "$OUT/flags-drifter.json"; then
    pass "drifter homes, --name, --max-logins, --progress-every"
  else
    fail "drifter homes (exit $code; $OUT/flags-drifter.log)"
  fi
  # GOAP brain profiles dealt round-robin, one bot each; husks nearby show each brain acting as its profile (only the
  # skirmisher fights).
  console "kill @e[type=!minecraft:player]"
  # Autonomous bots walk off to their hashed homes, so a husk is put beside each bot every few seconds wherever it has
  # got to (a husk left at spawn is out of every sensor's range by the time a brain looks).
  ( sleep 8
    for _ in 1 2 3 4 5 6; do console "execute at @a run summon minecraft:husk ^ ^ ^4"; sleep 4; done ) &
  local summoning=$!
  "$BIN" run autonomous:2 --server "$ADDRESS" --name Bp_ --duration 35s --join-rate 1 \
    -o 'profiles=["forager","skirmisher"]' --report "$OUT/brain-profiles.json" >"$OUT/brain-profiles.log" 2>&1
  code=$?
  wait "$summoning" 2>/dev/null
  console "kill @e[type=minecraft:husk]"
  if [[ $code -eq 0 ]] && python3 -I scripts/e2e-check.py brain-profiles "$OUT/brain-profiles.json" autonomous forager,skirmisher; then
    pass "brain profiles: forager and skirmisher dealt one autonomous bot each"
  else
    fail "brain profiles (exit $code; $OUT/brain-profiles.log)"
  fi
  # The Prometheus exporter, scraped while the bots play.
  if python3 -I scripts/e2e-check.py prometheus "$BIN" "$ADDRESS" "$OUT/prometheus.log"; then
    pass "--prometheus-port"
  else
    fail "--prometheus-port ($OUT/prometheus.log)"
  fi
  # The MCP tools on a live run, through mcp-bridge.
  if python3 -I scripts/e2e-check.py mcp-port "$BIN" "$ADDRESS" "$OUT/mcp-port.log"; then
    pass "--mcp-port and mcp-bridge"
  else
    fail "--mcp-port ($OUT/mcp-port.log)"
  fi
}

# A server with a code of conduct holds a player in configuration until it accepts.
part_conduct() {
  local dir="$OUT/conduct-server"
  stop_server
  scripts/server.sh stop "$dir" 2>/dev/null
  rm -rf "$dir"
  mkdir -p "$dir/codeofconduct"
  echo "Be kind to the other bots." >"$dir/codeofconduct/en_us.txt"
  LEVEL_SEED=plains scripts/server.sh start "$dir" "$PORT" 26.3 "enable-code-of-conduct=true" >/dev/null \
    || { fail "code of conduct (the server did not start)"; start_server; return; }
  "$BIN" run idle:2 --server "$ADDRESS" --duration 10s --quiet --report "$OUT/conduct.json" >"$OUT/conduct.log" 2>&1
  local code=$?
  scripts/server.sh stop "$dir"
  if [[ $code -eq 0 ]] && python3 -I scripts/e2e-check.py archetype idle "$OUT/conduct.json"; then
    pass "code of conduct accepted"
  else
    fail "code of conduct (exit $code; $OUT/conduct.log)"
  fi
  start_server
}

# Thousands of bots in one process (not in the default list; `--only scale`): one `azaleajs mcp` process runs
# SCALE_BOTS (2100) bots, nine idle to one wanderer, spread over SCALE_SERVERS (4) servers of their own: one 26.3 server
# on this machine stalls past about 900 players, and at 700 its entity tracking (every move checked against every
# player) can fall behind for good and hit the watchdog, so the bots are spread out; the process that holds them all
# is one (scripts/scale-mcp.py). Every bot must join and stay, with no problems; peak RSS and CPU are printed.
part_scale() {
  local servers="${SCALE_SERVERS:-4}" total="${SCALE_BOTS:-2100}" addresses=() dirs=() teamers=()
  local each=$(( total / servers ))
  stop_server
  for index in $(seq 0 $((servers - 1))); do
    local dir="$OUT/scale-server-$index" port=$((PORT + 1 + index))
    scripts/server.sh stop "$dir" 2>/dev/null
    rm -rf "$dir"
    SERVER_MEMORY="${SCALE_SERVER_MEMORY:-8G}" LEVEL_SEED=plains scripts/server.sh start "$dir" "$port" 26.3 \
      "max-players=$((each + 100))" "view-distance=4" "simulation-distance=4" "spawn-monsters=false" >/dev/null \
      || { fail "scale (server $index did not start)"; for d in "${dirs[@]}"; do scripts/server.sh stop "$d"; done; start_server; return; }
    # 26.3's game rules (snake_case). Players spawn spread out and do not push each other: a crowd standing on one
    # block is vanilla's n-squared collision check, which stalls a server long before its player count does (the
    # watchdog's crash report showed the server thread in those n-squared paths).
    scripts/server.sh cmd "$dir" "gamerule advance_time false"
    scripts/server.sh cmd "$dir" "gamerule respawn_radius 200"
    # The locator bar tracks every player as a waypoint for every other: n-squared work on each move.
    scripts/server.sh cmd "$dir" "gamerule locator_bar false"
    scripts/server.sh cmd "$dir" "team add scale"
    scripts/server.sh cmd "$dir" "team modify scale collisionRule never"
    ( while sleep 5; do scripts/server.sh cmd "$dir" "team join scale @a[team=]" || break; done ) >/dev/null 2>&1 &
    teamers+=($!)
    dirs+=("$dir")
    addresses+=("127.0.0.1:$port")
  done
  echo "== scale: $((each * servers)) bots in one process over $servers servers, ${SCALE_JOIN_RATE:-4} joins a second each"
  SCALE_STDERR="$OUT/scale.err" python3 -I scripts/scale-mcp.py "$BIN" "$each" "${SCALE_SECONDS:-300}" "${SCALE_JOIN_RATE:-4}" \
    "${SCALE_MIX:-idle:9,wanderer:1}" "${addresses[@]}" >"$OUT/scale.log" 2>&1
  local code=$?
  kill "${teamers[@]}" 2>/dev/null
  for dir in "${dirs[@]}"; do scripts/server.sh stop "$dir"; done
  grep -E "^(run |scale:|ok|FAIL)" "$OUT/scale.log"
  grep -E "^t=" "$OUT/scale.log" | awk 'NR % 12 == 0' | tail -4
  if [[ $code -eq 0 ]]; then
    pass "scale $((each * servers)) bots in one process"
  else
    fail "scale ($OUT/scale.log)"
  fi
  start_server
}

# The bundled survival play on a stock server: its own server (SERVER_PROFILE=stock: the server's own properties, seed
# plains, no gamerule or time set, no op, no console command), bots that start from nothing; the evidence is the
# advancements the server sent them (survival.advancement.<id>) and the report's facets.
part_strict() {
  local dir="$ROOT/run/e2e/strict-server"
  local port=$((PORT + 1))
  scripts/server.sh stop "$dir" 2>/dev/null
  rm -rf "$dir"
  SERVER_PROFILE=stock LEVEL_SEED=plains scripts/server.sh start "$dir" "$port" 26.3 >/dev/null || { fail "strict: the server did not start"; return; }
  "$BIN" run "survival:${STRICT_BOTS:-4}" --server "127.0.0.1:$port" --duration "${STRICT_SECONDS:-900}s" --join-rate 1 \
    --quiet --report "$OUT/strict.json" >"$OUT/strict.log" 2>&1
  scripts/server.sh stop "$dir"
  if line=$(python3 -I scripts/e2e-check.py strict "$OUT/strict.json"); then
    pass "${line#ok   }"
  else
    fail "${line#FAIL } ($OUT/strict.log)"
  fi
}

part_render() {
  local png="$OUT/render.png"
  rm -f "$png"
  console "kill @e[type=!minecraft:player]"
  # A clear frame: once the bot (standing still) has joined, an open patch round it, a floor under it, and a husk and
  # a pig in front of it. The shot is the last of 900 frames (about 15 s), well after that.
  local joins
  joins=$(grep -c "joined the game" "$SERVER_DIR/logs/latest.log" 2>/dev/null)
  ( until (( $(grep -c "joined the game" "$SERVER_DIR/logs/latest.log" 2>/dev/null) > joins )); do sleep 0.5; done
    sleep 2
    console "execute at @a run fill ~-5 ~ ~-5 ~5 ~5 ~5 minecraft:air"
    console "execute at @a run fill ~-5 ~-1 ~-5 ~5 ~-1 ~5 minecraft:grass_block replace minecraft:air"
    console "execute at @a run summon minecraft:husk ^ ^ ^4 {NoAI:1b}"
    console "execute at @a run summon minecraft:pig ^2 ^ ^5 {NoAI:1b}" ) &
  local stager=$!
  "$BIN" run idle:1 --server "$ADDRESS" --duration 120s --render --screenshot "$png" --exit-after-frames 900 --quiet \
    >"$OUT/render.log" 2>&1
  kill "$stager" 2>/dev/null
  if [[ -f "$png" ]] && python3 -I scripts/e2e-check.py png "$png"; then
    pass "render screenshot ($png)"
  else
    fail "render screenshot ($OUT/render.log)"
  fi
}

# Runs a part; if the server died during it (a crash report, the watchdog), that is a failure of its own, and the
# server is started again so the parts after it still run.
run_part() {
  "part_$1"
  if ! scripts/server.sh alive "$SERVER_DIR"; then
    local report
    report="$(ls -t "$SERVER_DIR"/crash-reports/*.txt 2>/dev/null | head -1)"
    fail "the server stopped during part $1 (${report:-no crash report}; $SERVER_DIR/logs/latest.log)"
    mkdir -p "$OUT/crashed" && cp -r "$SERVER_DIR/logs" "$SERVER_DIR/crash-reports" "$OUT/crashed/" 2>/dev/null
    start_server
  fi
}

start_server
if [[ "$MODE" == "render" ]]; then
  run_part render
elif [[ -n "$ONLY" ]]; then
  run_part "$ONLY"
else
  for part in archetypes goap_scripts squads mix sessions scripts scenarios cli flags conduct mcp drive; do
    run_part "$part"
  done
fi

echo
echo "== ${#PASSED[@]} passed, ${#FAILED[@]} failed"
for item in "${FAILED[@]}"; do
  echo "   failed: $item"
done
[[ ${#FAILED[@]} -eq 0 ]]
