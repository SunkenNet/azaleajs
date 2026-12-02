#!/usr/bin/env bash
# A capacity run: the same ramp, seed and crowd against each server kind in turn, one server at a time, each on a
# fresh world with stock server.properties (SERVER_PROFILE=stock in scripts/server.sh: the server's defaults but for
# online-mode=false, the port, max-players and the seed; no console commands). Each run's curve (the CSV beside its
# report) is kept, then one page compares them: players online against TPS and against ping, a line per kind. It
# records the curves; nothing passes or fails. Not part of CI.
#
#   scripts/capacity.sh [options] [-- more azaleajs run flags]
#     --kinds K,K        server kinds, SERVER_KIND values (vanilla, paper, folia, purpur, fabric, a .jar path)
#                        [vanilla,paper]
#     --mix MIX          the crowd, archetype:weight,... [idle:9,wanderer:1]
#     --count N          bots [100]
#     --ramp BOTS:EVERY  [10:1m]
#     --hold D           how long the full crowd plays once the last bot started joining [one step]
#     --seed SEED        the level seed [azaleajs-capacity]; the bots always run with --seed 1
#     --version V        Minecraft version [26.3]
#     --port P           the servers' port [25620]
#     --threads N        runtime threads [4]
#     --out DIR          [run/capacity/<UTC time>]
#     --bin PATH         the azaleajs binary [target/release/azaleajs, built first]
#
# Writes <out>/<kind>/report.json, report.csv, run.log and server/ (the server's folder and log), and <out>/chart.html.
# A kind whose server does not start (no build for the version, say) is reported and skipped. SERVER_MEMORY sets the
# servers' -Xmx (4G).
set -uo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

KINDS="vanilla,paper"
MIX="idle:9,wanderer:1"
COUNT=100
RAMP="10:1m"
HOLD=""
SEED="azaleajs-capacity"
VERSION="26.3"
PORT=25620
THREADS=4
OUT="$ROOT/run/capacity/$(date -u +%Y-%m-%dT%H-%M-%S)"
BIN=""
EXTRA=()
while [[ $# -gt 0 ]]; do
  case "$1" in
    --kinds) KINDS="$2"; shift ;;
    --mix) MIX="$2"; shift ;;
    --count) COUNT="$2"; shift ;;
    --ramp) RAMP="$2"; shift ;;
    --hold) HOLD="$2"; shift ;;
    --seed) SEED="$2"; shift ;;
    --version) VERSION="$2"; shift ;;
    --port) PORT="$2"; shift ;;
    --threads) THREADS="$2"; shift ;;
    --out) OUT="$2"; shift ;;
    --bin) BIN="$2"; shift ;;
    --) shift; EXTRA=("$@"); break ;;
    -h | --help) sed -n '2,24p' "$0"; exit 0 ;;
    *) echo "capacity.sh: unknown option $1 (see --help)" >&2; exit 2 ;;
  esac
  shift
done

source "$HOME/.cargo/env" 2>/dev/null || true
if [[ -z "$BIN" ]]; then
  echo "== building (release)"
  cargo build --release -p azaleajs-cli 2>&1 | tail -1
  BIN="$ROOT/target/release/azaleajs"
fi
[[ -x "$BIN" ]] || { echo "capacity.sh: no binary at $BIN" >&2; exit 1; }

if python3 -I -c 'import socket, sys; s = socket.socket(); s.bind(("127.0.0.1", int(sys.argv[1])))' "$PORT" 2>/dev/null; then
  :
else
  echo "capacity.sh: port $PORT is taken; give another with --port" >&2
  exit 1
fi

mkdir -p "$OUT"
OUT="$(cd "$OUT" && pwd)"
SERVER_DIR=""
cleanup() {
  if [[ -n "$SERVER_DIR" ]]; then
    scripts/server.sh stop "$SERVER_DIR" 2>/dev/null
  fi
}
trap cleanup EXIT
trap 'exit 130' INT TERM

hold=()
if [[ -n "$HOLD" ]]; then
  hold=(--hold "$HOLD")
fi
CHARTED=()
SKIPPED=()
IFS=',' read -r -a kinds <<<"$KINDS"
for kind in "${kinds[@]}"; do
  name="$(basename "$kind" .jar)"
  dir="$OUT/$name"
  rm -rf "$dir"
  mkdir -p "$dir"
  SERVER_DIR="$dir/server"
  echo "== $name: starting a fresh server on 127.0.0.1:$PORT (seed $SEED, stock server.properties)"
  if ! SERVER_KIND="$kind" SERVER_PROFILE=stock LEVEL_SEED="$SEED" MAX_PLAYERS=$((COUNT + 10)) \
    scripts/server.sh start "$SERVER_DIR" "$PORT" "$VERSION" >"$dir/server-start.log" 2>&1; then
    echo "   $name: the server did not start:"
    tail -5 "$dir/server-start.log" | sed 's/^/     /'
    scripts/server.sh stop "$SERVER_DIR" 2>/dev/null
    SERVER_DIR=""
    SKIPPED+=("$name")
    continue
  fi
  echo "== $name: $COUNT bots ($MIX), ramp $RAMP${HOLD:+, hold $HOLD}"
  "$BIN" run --mix "$MIX" --count "$COUNT" --ramp "$RAMP" "${hold[@]}" --seed 1 --threads "$THREADS" \
    --server "127.0.0.1:$PORT" --report "$dir/report.json" "${EXTRA[@]}" >"$dir/run.out" 2>"$dir/run.log"
  status=$?
  scripts/server.sh stop "$SERVER_DIR"
  SERVER_DIR=""
  if [[ -f "$dir/report.csv" ]]; then
    echo "   $name: run exited $status; curve $dir/report.csv ($(($(wc -l <"$dir/report.csv") - 1)) samples)"
    CHARTED+=("$name=$dir/report.csv")
  else
    echo "   $name: run exited $status and wrote no curve; see $dir/run.log"
    SKIPPED+=("$name")
  fi
done

if [[ ${#CHARTED[@]} -gt 0 ]]; then
  python3 -I scripts/capacity-chart.py "$OUT/chart.html" "${CHARTED[@]}" && echo "== chart: $OUT/chart.html"
fi
if [[ ${#SKIPPED[@]} -gt 0 ]]; then
  echo "== skipped: ${SKIPPED[*]}"
fi
[[ ${#CHARTED[@]} -gt 0 ]]
