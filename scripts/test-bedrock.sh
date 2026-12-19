#!/usr/bin/env bash
# Launch the local fixture, run the script, and stop the server even on failure.
set -euo pipefail
if [[ ${1:-} != --accept-eula || $# != 1 ]]; then
  echo 'Read https://www.minecraft.net/eula before running scripts/test-bedrock.sh --accept-eula' >&2
  exit 2
fi
cd "$(dirname "$0")/.."
cache=${XDG_CACHE_HOME:-$HOME/.cache}/azaleajs/bedrock
mkdir -p "$cache/work" .azaleajs/media
export TMPDIR="$cache/work"
if [[ -z ${AZALEAJS_BEDROCK_CLIENT:-} ]]; then
  scripts/build-bedrock.sh
fi
if [[ -z ${AZALEAJS_BIN:-} ]]; then
  AZALEAJS_BIN=$PWD/target/go/azaleajs
  CGO_ENABLED=0 go build -mod=readonly -o "$AZALEAJS_BIN" ./cmd/azaleajs
fi
export BDS_PORT
BDS_PORT=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])')
log=.azaleajs/media/bds.log
pipe=$(mktemp -d "$cache/work/smoke.XXXXXXXX")
mkfifo "$pipe/console"
exec 3<>"$pipe/console"
# The actors behavior pack with the Entity Lab stage merged in, and a second asset
# variant whose texture override sits at the top of the stack.
stage=$(mktemp -d "$cache/work/stage.XXXXXXXX")
python3 scripts/bedrock-entity-world.py --output "$stage/addon" --unpacked "$stage" >/dev/null
scripts/bds.sh --accept-eula bedrock/fixtures/lantern-override bedrock/fixtures/lantern bedrock/fixtures/orbit \
  "$stage/resource" "$stage/behavior" bedrock/fixtures/lantern-actors <&3 >"$log" 2>&1 &
server=$!
shutdown() {
  echo stop >&3
  for _ in {1..100}; do
    kill -0 "$server" 2>/dev/null || break
    sleep 0.1
  done
  kill "$server" 2>/dev/null || true
  wait "$server" || true
  exec 3>&-
  rm "$pipe/console"
  rmdir "$pipe"
  rm -rf "$stage"
}
trap shutdown EXIT
for _ in {1..600}; do
  if grep -q 'Server started' "$log"; then break; fi
  kill -0 "$server" 2>/dev/null || break
  sleep 0.2
done
if ! grep -q 'Server started' "$log"; then
  tail -30 "$log" >&2
  exit 1
fi
"$AZALEAJS_BIN" run examples/bedrock-particles.js --edition bedrock --server "127.0.0.1:$BDS_PORT" \
  --duration 120s --report .azaleajs/media/particles.json
python3 - <<'PY'
import json, os, sys
with open(".azaleajs/media/particles.json") as f:
    report = json.load(f)
    if not report.get("particles"):
        sys.exit("The script did not finish the particle assertions")
    if os.getenv("AZALEAJS_RECORD") == "1" and not report.get("video", {}).get("frames"):
        sys.exit("Missing recorded video frames")
PY
if [[ ${AZALEAJS_VISUAL:-0} != 1 ]]; then
  "$AZALEAJS_BIN" run examples/bedrock-entities.js --edition bedrock --server "127.0.0.1:$BDS_PORT" \
    --duration 120s --report .azaleajs/media/actors.json
  python3 - <<'PY'
import json
with open(".azaleajs/media/actors.json") as f:
    report = json.load(f)
    if not report["passed"] or not report.get("actorTest", {}).get("removed") or not report.get("modelTest"):
        raise SystemExit("Entity lifecycle and model assertions did not finish")
PY
else
  # Exercise the same two-client JS fixture as scripts/e2e.sh. Provide a level
  # walking surface so the result doesn't depend on spawn terrain or pathfinding.
  MC_HOST=127.0.0.1 MC_PORT="$BDS_PORT" "$AZALEAJS_BIN" run tests/e2e/echo-companion.js \
    --edition bedrock --server "127.0.0.1:$BDS_PORT" --duration 80s \
    --report .azaleajs/media/echo.json >.azaleajs/media/echo.log 2>&1 &
  pair=$!
  for _ in {1..300}; do
    if grep -q 'Player Spawned: friend_bot' "$log" && grep -q 'Player Spawned: echo_bot' "$log"; then
      sleep 0.5
      echo 'execute at friend_bot run fill ~-6 200 ~-6 ~16 200 ~12 white_concrete' >&3
      echo 'execute at friend_bot run tp @a ~ 201 ~' >&3
      break
    fi
    kill -0 "$pair" 2>/dev/null || break
    sleep 0.1
  done
  if ! wait "$pair" || ! grep -q 'echo bot: ok' .azaleajs/media/echo.log; then
    cat .azaleajs/media/echo.log >&2
    exit 1
  fi
  echo 'Verified shared echo and follow fixture'
  # Keep the first calibration trace fixed across subsequent test runs.
  trace=.azaleajs/media/trace
  if [[ -f "$trace/view-000.gz" ]]; then trace=.azaleajs/media/regression; fi
  AZALEAJS_BEDROCK_TRACE="${AZALEAJS_BEDROCK_TRACE:-$trace}" python3 scripts/bedrock-mcp-smoke.py "$AZALEAJS_BIN" "127.0.0.1:$BDS_PORT"
fi
# The entity stage is scored separately from the terrain views. Only aggregate
# numbers are printed; the recording and the trace stay local.
if [[ -f .azaleajs/media/entity/stage.gob.gz ]]; then
  entity_reference=${AZALEAJS_BEDROCK_ENTITY_REFERENCE:-$HOME/.azaleajs/bedrock/entity-reference.mp4}
  if [[ -f "$entity_reference" ]]; then
    python3 scripts/bedrock-visual.py entity "$entity_reference"
  else
    echo 'Entity visual comparison pending: no local entity reference recording'
  fi
fi
if grep -Ei '\[.*(ERROR|FATAL)\]' "$log"; then exit 1; fi
