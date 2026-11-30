#!/usr/bin/env bash
# The GameTest case library: runs gametest/cases on vanilla (the Fabric mod in gametest/fabric, through Mojang's GameTest
# framework: the oracle) and on Paper (the plugin in gametest/paper, the same runner), then compares their traces. `jar`
# makes the one jar both loaders load, to run the library on any Paper fork or Fabric server. See gametest/README.md.
#
#   scripts/gametest.sh [compare] [glob]          # vanilla and Paper at once, then Paper against vanilla: a tally per
#                                                 # directory, every difference in <work dir>/compare.txt. Exit 1 on any
#                                                 # difference. The default mode
#   scripts/gametest.sh vanilla [glob]            # vanilla only: writes the traces, runs the Java GameTests too
#   scripts/gametest.sh paper [glob]              # Paper only (the plugin, on the dev bundle's server): its traces
#   scripts/gametest.sh diff                      # the comparison again, no server run
#   scripts/gametest.sh failures [glob]           # the failed asserts and missing traces of the oracle's last run
#   scripts/gametest.sh stable [glob]             # the oracle twice, compared with itself: a difference is a noisy case
#   scripts/gametest.sh isolated [glob]           # the oracle twice, sharded and ordered differently: a difference is a
#                                                 # case that depends on the cases run before it (or a noisy one)
#   scripts/gametest.sh jar                       # gametest/build/azaleajs-gametest.jar: the Fabric mod and the Paper
#                                                 # plugin as one jar, with the case library, to hand to someone
#   scripts/gametest.sh jar-run [glob]            # that jar on its own on a Fabric server (Fabric's launcher, fetched
#                                                 # once) and on Paper, one server each, as someone else runs it. Fabric
#                                                 # is the oracle: any failure there fails the run. Paper is compared
#                                                 # against it, and its differences only reported
#   scripts/gametest.sh results <dir|zip>         # the azaleajs-gametest/ folder (or a zip of it) of a server that jar
#                                                 # ran on by itself (someone else's Paper, Paper fork or Fabric server):
#                                                 # vanilla on the same selection, then those traces against vanilla
#
# glob selects case ids (redstone/*, */sand_falls); several, space separated, in one argument ('redstone/* player/*').
#
# Each side runs the selection on N servers at once (shards), each running its cases one at a time. A case owns its
# environment: the preamble and the pins reset the world state it reads at tick 0, and its slot (the third column of the
# manifest, its position in the whole selection) is the same in every shard and on both servers. So which shard runs a
# case, and after which cases, changes nothing in its trace; `isolated` checks that. A filtered selection still moves
# slots: compare only traces from the same selection (this script always does).
#
# Every checkout has its own work dir, and every server a free port, so runs from several checkouts don't meet.
# Env: GAMETEST_JOBS (4) servers per side,
#      GAMETEST_WORK (${XDG_CACHE_HOME:-~/.cache}/azaleajs/gametest/<checkout>) the work dir,
#      GAMETEST_ORACLE (vanilla) the side `failures`, `stable` and `isolated` run or read (paper: the plugin's),
#      GAMETEST_SHUFFLE_SEED the order `isolated`'s second run uses (else random, printed),
#      GAMETEST_RUN_MEM (unset) runs each server in a systemd user scope capped at that much memory (8G), when
#      systemd-run is there; unset, the server runs directly, held by its own -Xmx,
#      GAMETEST_TIMEOUT (3600) how long a jar-run server may take, in seconds,
#      GAMETEST_FABRIC_SERVER (${XDG_CACHE_HOME:-~/.cache}/azaleajs/fabric-server-<minecraft>) where jar-run keeps
#      Fabric's server launcher and what it fetches.
set -uo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
MODE="${1:-compare}" # compare|vanilla|paper|diff|failures|stable|isolated|jar|jar-run|results
GLOB="${2:-*}"
CACHE="${XDG_CACHE_HOME:-$HOME/.cache}/azaleajs"
WORK="${GAMETEST_WORK:-$CACHE/gametest/$(basename "$ROOT")}"
CASES="$ROOT/gametest/cases"
JOBS="${GAMETEST_JOBS:-4}"
mkdir -p "$WORK"

case "$MODE" in
  diff | failures) ;;
  *)
    exec 8> "$WORK.lock"
    flock -n 8 || { echo "gametest.sh: another run uses $WORK" >&2; exit 2; }
    ;;
esac

# Every process this script started, deepest first.
descendants() {
  local child
  for child in $(pgrep -P "$1"); do
    descendants "$child"
    echo "$child"
  done
}

# An interrupt stops the servers too, not only the shells waiting for them.
trap 'trap - INT TERM; kill $(descendants $$) 2> /dev/null; exit 130' INT TERM

# The selection, `id <tab> path <tab> slot`, slots by position.
select_cases() {
  cp "$CASES/preamble.commands" "$WORK/preamble.commands"
  (cd "$CASES" && find . -name '*.case' | sed 's|^\./||; s|\.case$||' | LC_ALL=C sort) | while read -r id; do
    set -f
    for pattern in $GLOB; do
      # shellcheck disable=SC2254
      case "$id" in $pattern) printf '%s\t%s\n' "$id" "$CASES/$id.case"; break ;; esac
    done
  done | awk -F '\t' '{ printf "%s\t%s\t%d\n", $1, $2, NR - 1 }' > "$WORK/manifest.txt"
  [ -s "$WORK/manifest.txt" ] || { echo "gametest.sh: no case matches '$GLOB'" >&2; exit 2; }
  echo "gametest.sh: $(wc -l < "$WORK/manifest.txt") cases"
}

# A port nothing listens on now. Another process may take it before the server binds it; that run then fails to boot.
free_port() {
  python3 -I -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'
}

# run_server <command...>: a server, as a child of this script. With GAMETEST_RUN_MEM set and systemd-run present, in a
# transient user scope with that memory cap, so a server that grows past its heap is stopped before the machine is.
run_server() {
  if [ -n "${GAMETEST_RUN_MEM:-}" ] && command -v systemd-run > /dev/null; then
    systemd-run --user --wait --pipe --collect --same-dir -q -p MemoryMax="$GAMETEST_RUN_MEM" -p MemorySwapMax=0 \
      -E PATH="$PATH" -E HOME="$HOME" -E JAVA_HOME="${JAVA_HOME:-}" "$@"
  else
    "$@"
  fi
}

# shard_dirs <side> <jobs> [shuffle seed]: splits the selection round robin into <WORK>/shards/<side>-<k>, each with
# its manifest (the cases keep their slots) and the preamble, and prints the dirs. A seed shuffles each shard's order.
shard_dirs() {
  local side="$1" jobs="$2" seed="${3:-}" count k dir
  rm -rf "$WORK/shards/$side"-*
  count=$(wc -l < "$WORK/manifest.txt")
  [ "$jobs" -le "$count" ] || jobs=$count
  for ((k = 0; k < jobs; k++)); do
    dir="$WORK/shards/$side-$k"
    mkdir -p "$dir"
    cp "$WORK/preamble.commands" "$dir/"
    awk -v n="$jobs" -v k="$k" '(NR - 1) % n == k' "$WORK/manifest.txt" | if [ -n "$seed" ]; then
      python3 -I -c 'import random, sys; lines = sys.stdin.readlines(); random.Random(sys.argv[1]).shuffle(lines); sys.stdout.writelines(lines)' "$seed-$k"
    else
      cat
    fi > "$dir/manifest.txt"
    echo "$dir"
  done
}

# The sides, one per loader: `vanilla` is the Fabric mod (gametest/fabric) on vanilla, `paper` the plugin
# (gametest/paper) on Paper. Both run the shared runner (gametest/common) and write <side>/<id>.trace.
loader_of() { case "$1" in paper) echo paper ;; *) echo fabric ;; esac; }

# Gradle builds the loader once and writes the server's java command, NUL separated, to $WORK/<side>-command; each shard
# starts it in its own run dir.
side_command() {
  local side="$1" loader task
  loader=$(loader_of "$side")
  case "$loader" in
    fabric) task=runGametest ;;
    paper) task=gametestCommand ;;
  esac
  (cd "$ROOT/gametest/$loader" && ../gradlew --no-daemon --console=plain -q "$task" -PgametestCommand="$WORK/$side-command") \
    > "$WORK/gradle-$loader.log" 2>&1 || { echo "gametest.sh: gradle failed, see $WORK/gradle-$loader.log" >&2; return 1; }
}

# run_side_shard <side> <shard dir> <java tests true|false>
run_side_shard() {
  local side="${1:?}" dir="${2:?}" java_tests="$3" run="$2/run" command=()
  rm -rf "${dir:?}/run" "${dir:?}/${side:?}" "${dir:?}/${side:?}-junit.xml"
  mkdir -p "$run"
  cp -r "$ROOT/gametest/files/." "$run/"
  echo "eula=true" > "$run/eula.txt"
  { cat "$ROOT/gametest/server.properties"; echo "server-port=$(free_port)"; } > "$run/server.properties"
  mapfile -d '' command < "$WORK/$side-command"
  (cd "$run" && run_server env GAMETEST_DIR="$dir" GAMETEST_JAVA="$java_tests" "${command[@]}") < /dev/null > "$dir/$side.log" 2>&1
  local status=$?
  [ "$status" = 0 ] && [ -e "$dir/$side-junit.xml" ] || { echo "gametest.sh: $side shard failed ($status), see $dir/$side.log" >&2; return 1; }
}

# run_side <side> [shuffle seed] [jobs]: every shard at once, then their traces in $WORK/<side>. The Java GameTests run
# in the first shard only.
run_side() {
  local side="${1:?}" seed="${2:-}" jobs="${3:-$JOBS}" dirs=() pids=() failed=0 k start=$SECONDS
  rm -rf "${WORK:?}/${side:?}" "${WORK:?}/${side:?}"-junit*.xml
  side_command "$side" || return 1
  mapfile -t dirs < <(shard_dirs "$side" "$jobs" "$seed")
  for k in "${!dirs[@]}"; do
    run_side_shard "$side" "${dirs[$k]}" "$([ "$k" = 0 ] && echo true || echo false)" &
    pids+=($!)
  done
  for k in "${!pids[@]}"; do wait "${pids[$k]}" || failed=1; done
  mkdir -p "$WORK/$side"
  for k in "${!dirs[@]}"; do
    [ -d "${dirs[$k]}/$side" ] && cp -r "${dirs[$k]}/$side/." "$WORK/$side/"
    [ -e "${dirs[$k]}/$side-junit.xml" ] && cp "${dirs[$k]}/$side-junit.xml" "$WORK/$side-junit-$k.xml"
    { echo "== ${dirs[$k]}/$side.log"; grep -a -E 'game tests|\[Server thread/ERROR\]| ERROR\]:|failed|cannot run' "${dirs[$k]}/$side.log" | tail -n 5; }
  done > "$WORK/$side-summary.txt"
  echo "gametest.sh: $side finished, ${#dirs[@]} shards, $((SECONDS - start)) s (each shard's last errors: $WORK/$side-summary.txt)"
  [ "$failed" = 0 ]
}

# The comparison, Paper against vanilla unless told otherwise: a tally on the terminal, every difference in
# $WORK/compare.txt.
compare() {
  python3 -I "$ROOT/scripts/gametest-compare.py" "$WORK" --report "$WORK/compare.txt" "$@"
}

# Vanilla and Paper at once, then Paper against vanilla.
run_compare() {
  local vanilla_pid paper_pid status=0
  run_side vanilla & vanilla_pid=$!
  run_side paper & paper_pid=$!
  wait "$vanilla_pid" || status=1
  wait "$paper_pid" || status=1
  [ "$status" = 0 ] || return 1
  compare
}

# The oracle twice (GAMETEST_ORACLE: vanilla, or paper); the second run with <jobs> shards and a <seed>ed order,
# compared with the first.
run_twice() {
  local seed="$1" jobs="$2" side="${GAMETEST_ORACLE:-vanilla}"
  run_side "$side" || return 1
  rm -rf "${WORK:?}/${side:?}-first"
  mv "$WORK/$side" "$WORK/$side-first"
  run_side "$side" "$seed" "$jobs" || return 1
  compare --base "$side" --against "$side-first"
}

# The one jar both loaders load (scripts/gametest-jar.py): each loader's Gradle jar, merged. It carries the case library
# (gametest/README.md, "Handing it to someone").
build_jar() {
  local out="$ROOT/gametest/build/azaleajs-gametest.jar" loader version
  for loader in fabric paper; do
    (cd "$ROOT/gametest/$loader" && ../gradlew --no-daemon --console=plain -q jar) > "$WORK/gradle-$loader-jar.log" 2>&1 \
      || { echo "gametest.sh: gradle failed, see $WORK/gradle-$loader-jar.log" >&2; return 1; }
  done
  mkdir -p "$(dirname "$out")"
  version=$(sed -n 's/^version=//p' "$ROOT/gametest/paper/gradle.properties")
  python3 -I "$ROOT/scripts/gametest-jar.py" "$ROOT/gametest/paper/build/libs/azaleajs-gametest-paper-$version.jar" \
    "$ROOT/gametest/fabric/build/libs/azaleajs-gametest-$version.jar" "$out"
}

# The Fabric server the jar runs on in jar-run, as someone else's would be: Fabric's own server launcher for this
# Minecraft and loader (gametest/fabric/gradle.properties), which fetches the vanilla server and the loader's libraries
# on its first start. Kept in GAMETEST_FABRIC_SERVER; a run dir links its libraries and caches there. Nothing but the
# loader and the jar: the Fabric API modules are in the jar.
fabric_server() {
  local mc loader dir
  mc=$(sed -n 's/^minecraft_version=//p' "$ROOT/gametest/fabric/gradle.properties")
  loader=$(sed -n 's/^loader_version=//p' "$ROOT/gametest/fabric/gradle.properties")
  dir="${GAMETEST_FABRIC_SERVER:-$CACHE/fabric-server-$mc}"
  mkdir -p "$dir/libraries" "$dir/.fabric"
  if [ ! -s "$dir/fabric-server-launch-$loader.jar" ]; then
    curl -fsSL -o "$dir/launch.part" "https://meta.fabricmc.net/v2/versions/loader/$mc/$loader/${GAMETEST_FABRIC_INSTALLER:-1.1.2}/server/jar" \
      && mv "$dir/launch.part" "$dir/fabric-server-launch-$loader.jar" || { echo "gametest.sh: could not fetch Fabric's server launcher" >&2; return 1; }
  fi
  echo "$dir"
}

# jar_run_server <fabric|paper> <run dir> <java>: a fresh server folder with the jar's server.properties (a free port)
# and the jar in mods/ or plugins/, started without GAMETEST_DIR, as someone else starts it: the jar unpacks and selects
# the cases itself (-Dgametest.cases), runs them and stops the server. JAR_RUN_MAIN is the rest of the command.
jar_run_server() {
  local loader="$1" run="$2" java="$3" into status
  into="$run/$([ "$loader" = fabric ] && echo mods || echo plugins)"
  rm -rf "${run:?}"
  mkdir -p "$into"
  cp "$ROOT/gametest/build/azaleajs-gametest.jar" "$into/"
  { cat "$ROOT/gametest/server.properties"; echo "server-port=$(free_port)"; } > "$run/server.properties"
  echo "eula=true" > "$run/eula.txt"
  if [ "$loader" = fabric ]; then
    printf 'serverJar=%s\n' "$JAR_RUN_FABRIC/server.jar" > "$run/fabric-server-launcher.properties"
    ln -s "$JAR_RUN_FABRIC/libraries" "$run/libraries"
    ln -s "$JAR_RUN_FABRIC/.fabric" "$run/.fabric"
  fi
  (cd "$run" && run_server timeout -k 60 "${GAMETEST_TIMEOUT:-3600}" "$java" "-Dgametest.cases=$GLOB" -Xmx6G "${JAR_RUN_MAIN[@]}") \
    < /dev/null > "$run.log" 2>&1
  status=$?
  [ "$status" = 0 ] || echo "gametest.sh: $loader server exited $status, see $run.log" >&2
  return "$status"
}

# The jar (build_jar) on its own on both loaders, the whole selection on one server each, as someone else runs it: a
# Fabric server (fabric_server) and Paper (the dev bundle's server, gametest/paper's). Fabric is the oracle and must not
# fail: a failed assert, a missing trace or a failed test there fails the run ($WORK/vanilla-jar). Paper's traces
# ($WORK/paper-jar) are compared against Fabric's in $WORK/jar-paper.txt: its differences are reported, never a failure.
run_jar() {
  local fabric java paper_command=() fabric_pid paper_pid status=0 start=$SECONDS bad
  build_jar || return 1
  fabric=$(fabric_server) || return 1
  side_command paper || return 1
  mapfile -d '' paper_command < "$WORK/paper-command"
  java="${paper_command[0]}"
  rm -rf "${WORK:?}/jar" "${WORK:?}/vanilla-jar" "${WORK:?}/paper-jar"
  mkdir -p "$WORK/jar"
  # Fabric's launcher keeps the vanilla jar and the libraries where it starts: in the shared folder, linked.
  (
    JAR_RUN_FABRIC="$fabric"
    JAR_RUN_MAIN=(-jar "$fabric/fabric-server-launch-$(sed -n 's/^loader_version=//p' "$ROOT/gametest/fabric/gradle.properties").jar" nogui)
    jar_run_server fabric "$WORK/jar/fabric" "$java"
  ) &
  fabric_pid=$!
  (
    # The command gametestCommand wrote, without its java, its -Xmx and its --add-plugin.
    JAR_RUN_MAIN=("${paper_command[@]:2:3}")
    jar_run_server paper "$WORK/jar/paper" "$java"
  ) &
  paper_pid=$!
  wait "$fabric_pid" || status=1
  wait "$paper_pid"
  echo "gametest.sh: jar-run servers finished, $((SECONDS - start)) s (logs: $WORK/jar/fabric.log, $WORK/jar/paper.log)"

  local folder="$WORK/jar/fabric/azaleajs-gametest" paper_folder="$WORK/jar/paper/plugins/azaleajs-gametest"
  [ -s "$folder/manifest.txt" ] || { echo "gametest.sh: the Fabric server selected no cases, see $WORK/jar/fabric.log" >&2; return 1; }
  awk -F '\t' -v cases="$CASES" '{ printf "%s\t%s/%s.case\t%s\n", $1, cases, $1, $3 }' "$folder/manifest.txt" > "$WORK/manifest.txt"
  cp "$CASES/preamble.commands" "$WORK/preamble.commands"
  [ -d "$folder/vanilla" ] && cp -r "$folder/vanilla" "$WORK/vanilla-jar"
  [ -d "$paper_folder/paper" ] && cp -r "$paper_folder/paper" "$WORK/paper-jar"
  if ! cmp -s <(cut -f1,3 "$folder/manifest.txt") <(cut -f1,3 "$paper_folder/manifest.txt" 2> /dev/null); then
    echo "gametest.sh: Paper's selection is not Fabric's" >&2
  fi

  # Fabric, the oracle: every case passes.
  echo "gametest.sh: Fabric, $(find "$WORK/vanilla-jar" -name '*.trace' 2> /dev/null | wc -l) traces of $(wc -l < "$WORK/manifest.txt") cases"
  python3 -I "$ROOT/scripts/gametest-compare.py" "$WORK" --failures "*" --side vanilla-jar > "$WORK/jar-fabric-failures.txt" || status=1
  bad=$(grep -c '<failure' "$folder/vanilla-junit.xml" 2> /dev/null)
  [ -e "$folder/vanilla-junit.xml" ] || { echo "gametest.sh: Fabric wrote no JUnit report: it did not finish" >&2; status=1; }
  [ "${bad:-0}" = 0 ] || { echo "gametest.sh: $bad tests failed on Fabric ($folder/vanilla-junit.xml)" >&2; status=1; }
  if [ "$status" = 0 ]; then
    echo "gametest.sh: Fabric: every case passed"
  else
    echo "gametest.sh: FABRIC FAILED: $WORK/jar-fabric-failures.txt" >&2
    head -n 20 "$WORK/jar-fabric-failures.txt" >&2
  fi

  # Paper against Fabric: reported, not a failure.
  echo "gametest.sh: Paper against Fabric, every difference in $WORK/jar-paper.txt:"
  python3 -I "$ROOT/scripts/gametest-compare.py" "$WORK" --base vanilla-jar --against paper-jar --report "$WORK/jar-paper.txt"
  return "$status"
}

# The results of a run of the jar on its own (someone else's Paper, Paper fork or Fabric server): the azaleajs-gametest/
# folder or a zip of it. Its traces (paper/ or vanilla/, by the loader) into $WORK/<side>-results, its selection as the
# manifest (same ids, same slots), then vanilla on that selection and the comparison, in $WORK/results-vanilla.txt.
run_results() {
  local zip unpack commit side
  zip="$(realpath "${1:?results <dir|zip>}")"
  unpack="$WORK/results-unpack"
  rm -rf "${WORK:?}/results-unpack" "${WORK:?}/paper-results" "${WORK:?}/vanilla-results"
  mkdir -p "$unpack"
  if [ -d "$zip" ]; then
    cp -r "$zip/." "$unpack/"
  else
    (cd "$unpack" && python3 -I -c 'import sys, zipfile; zipfile.ZipFile(sys.argv[1]).extractall(".")' "$zip") || return 1
    # A zip of the folder itself holds it at its top.
    [ -e "$unpack/manifest.txt" ] || [ ! -d "$unpack/azaleajs-gametest" ] || unpack="$unpack/azaleajs-gametest"
  fi
  commit=$(cat "$unpack/version.txt" 2> /dev/null)
  if [ -z "$commit" ] || ! git -C "$ROOT" cat-file -e "$commit^{commit}" 2> /dev/null; then
    echo "gametest.sh: WARNING: the jar was built from ${commit:-an unknown commit}, not in this checkout: its cases may not be these" >&2
  elif ! git -C "$ROOT" diff --quiet "$commit" -- gametest/cases gametest/files; then
    echo "gametest.sh: WARNING: gametest/cases or gametest/files changed since the jar's commit ${commit:0:8}: those cases differ by that too" >&2
  fi
  cp "$CASES/preamble.commands" "$WORK/preamble.commands"
  awk -F '\t' -v cases="$CASES" '{ printf "%s\t%s/%s.case\t%s\n", $1, cases, $1, $3 }' "$unpack/manifest.txt" > "$WORK/manifest.txt"
  for side in paper vanilla; do [ -d "$unpack/$side" ] && break; done
  [ -d "$unpack/$side" ] || { echo "gametest.sh: no paper/ or vanilla/ traces in $zip" >&2; return 1; }
  mv "$unpack/$side" "$WORK/$side-results"
  echo "gametest.sh: $side, $(wc -l < "$WORK/manifest.txt") cases, $(find "$WORK/$side-results" -name '*.trace' | wc -l) traces in the results"
  run_side vanilla || return 1
  python3 -I "$ROOT/scripts/gametest-compare.py" "$WORK" --against "$side-results" --report "$WORK/results-vanilla.txt"
}

case "$MODE" in
  compare) select_cases; run_compare ;;
  vanilla) select_cases; run_side vanilla ;;
  paper) select_cases; run_side paper ;;
  diff) compare ;;
  failures) python3 -I "$ROOT/scripts/gametest-compare.py" "$WORK" --failures "$GLOB" --side "${GAMETEST_ORACLE:-vanilla}" ;;
  stable) select_cases; run_twice "" "$JOBS" ;;
  isolated)
    select_cases
    seed="${GAMETEST_SHUFFLE_SEED:-$RANDOM$RANDOM}"
    echo "gametest.sh: second run shuffled, GAMETEST_SHUFFLE_SEED=$seed, $((JOBS + 1)) shards"
    run_twice "$seed" "$((JOBS + 1))"
    ;;
  jar) build_jar ;;
  jar-run) run_jar ;;
  results) run_results "$2" ;;
  *) echo "gametest.sh: unknown mode $MODE" >&2; exit 2 ;;
esac
