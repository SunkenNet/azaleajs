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
if [[ -z ${AZALEAJS_CINNABAR:-} && ! -f "$cache/client-path" ]]; then
  scripts/build-bedrock.sh --accept-eula
fi
if [[ -z ${AZALEAJS_BIN:-} ]]; then
  cargo build --locked -p azaleajs-cli
  AZALEAJS_BIN=${CARGO_TARGET_DIR:-target}/debug/azaleajs
fi
export BDS_PORT
BDS_PORT=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])')
log=.azaleajs/media/bds.log
pipe=$(mktemp -d "$cache/work/smoke.XXXXXXXX")
mkfifo "$pipe/console"
exec 3<>"$pipe/console"
scripts/bds.sh --accept-eula bedrock/fixtures/orbit <&3 >"$log" 2>&1 &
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
import json, sys
with open(".azaleajs/media/particles.json") as f:
    if not json.load(f).get("particles"):
        sys.exit("The script did not finish the particle assertions")
PY
if grep -Ei '\[.*(ERROR|FATAL)\]' "$log"; then exit 1; fi
