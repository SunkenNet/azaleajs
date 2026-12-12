#!/usr/bin/env bash
# Builds an isolated Cinnabar developer client for local noncommercial testing.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
if [[ ${1:-} != --accept-eula ]]; then
  echo 'Read https://www.minecraft.net/eula and https://github.com/cinnabar-mc/cinnabar/blob/dev/LICENSE first.' >&2
  echo 'Pass --accept-eula to fetch and compile the vanilla pack for local use.' >&2
  exit 2
fi
revision=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["cinnabar"])' "$root/bedrock/target.json")
cache=${XDG_CACHE_HOME:-$HOME/.cache}/azaleajs/bedrock
checkout="$cache/cinnabar-$revision"
export TMPDIR="$cache/work"
mkdir -p "$TMPDIR" "$checkout"
cd "$checkout"
if [[ ! -d .git ]]; then
  git init -q
  git fetch --depth=1 https://github.com/cinnabar-mc/cinnabar.git "$revision"
  git checkout --detach FETCH_HEAD
fi
[[ $(git rev-parse HEAD) == "$revision" ]] || { echo "Unexpected checkout in $checkout" >&2; exit 1; }
python3 "$root/bedrock/cinnabar/instrument.py"
export CARGO_BUILD_JOBS=${CARGO_BUILD_JOBS:-8}
export CARGO_PROFILE_DEV_DEBUG=0 CARGO_PROFILE_DEV_OPT_LEVEL=0
export CARGO_NET_GIT_FETCH_WITH_CLI=true
make play-build PROFILE=dev CLIENT_FEATURES='--features developer-control'
printf '%s\n' "$checkout/target/debug/cinnabar" > "$cache/client-path"
echo "Bedrock client ready in $checkout/target/debug"
