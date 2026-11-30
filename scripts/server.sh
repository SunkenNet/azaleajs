#!/usr/bin/env bash
# Downloads (sha1-checked, cached) and starts a vanilla Minecraft server for tests.
#
#   scripts/server.sh fetch [version]            prints the path of the cached server.jar
#   scripts/server.sh start <dir> <port> [version] [extra server.properties lines...]
#                                                 starts it in <dir> in the background, waits for "Done", prints the pid
#   scripts/server.sh cmd <dir> <command...>      sends a console command (through the fifo start made)
#   scripts/server.sh stop <dir>                  sends "stop" and waits for the process to end
#   scripts/server.sh alive <dir>                 exit 0 when it is running
set -euo pipefail

VERSION_DEFAULT="26.3"
CACHE="${AZALEAJS_CACHE:-$HOME/.cache/azaleajs}"
JAVA="${JAVA:-${JAVA_HOME:-$HOME/.jdks/temurin-25.0.4.1}/bin/java}"
if [[ ! -x "$JAVA" ]]; then
  JAVA="java"
fi

fetch() {
  local version="$1"
  local dir="$CACHE/server/$version"
  local jar="$dir/server.jar"
  if [[ -f "$jar" && -f "$dir/.complete" ]]; then
    echo "$jar"
    return
  fi
  mkdir -p "$dir"
  local manifest
  manifest="$(curl -fsSL https://piston-meta.mojang.com/mc/game/version_manifest_v2.json)"
  local version_url
  version_url="$(python3 -I -c 'import json,sys; d=json.load(sys.stdin); print(next(v["url"] for v in d["versions"] if v["id"]==sys.argv[1]))' "$version" <<<"$manifest")"
  local server_info
  server_info="$(curl -fsSL "$version_url" | python3 -I -c 'import json,sys; s=json.load(sys.stdin)["downloads"]["server"]; print(s["url"], s["sha1"])')"
  local url="${server_info% *}"
  local sha1="${server_info#* }"
  curl -fsSL "$url" -o "$jar.part"
  local actual
  actual="$(sha1sum "$jar.part" | cut -d' ' -f1)"
  if [[ "$actual" != "$sha1" ]]; then
    echo "server.jar sha1 mismatch: expected $sha1, got $actual" >&2
    rm -f "$jar.part"
    exit 1
  fi
  mv "$jar.part" "$jar"
  touch "$dir/.complete"
  echo "$jar"
}

start() {
  local dir="$1"
  local port="$2"
  local version="${3:-$VERSION_DEFAULT}"
  shift 3 || shift $#
  local jar
  jar="$(fetch "$version")"
  mkdir -p "$dir"
  dir="$(cd "$dir" && pwd)"
  # A throwaway test server for this project's automated tests.
  echo "eula=true" >"$dir/eula.txt"
  {
    echo "online-mode=false"
    echo "server-port=$port"
    echo "white-list=false"
    echo "enforce-secure-profile=false"
    echo "spawn-protection=0"
    echo "view-distance=6"
    echo "simulation-distance=6"
    echo "level-seed=${LEVEL_SEED:-azaleajs}"
    echo "max-players=2000"
    echo "network-compression-threshold=256"
    echo "difficulty=easy"
    echo "spawn-monsters=true"
    echo "allow-flight=true"
    # The watchdog kills a server whose tick takes over a minute; on a machine busy with other work that can be a
    # starved tick, not a hang. Five minutes still catches a real hang.
    echo "max-tick-time=300000"
    for line in "$@"; do
      echo "$line"
    done
  } >"$dir/server.properties"
  rm -f "$dir/console"
  mkfifo "$dir/console"
  (
    cd "$dir"
    # Keep the fifo open for writing so the server never sees EOF on stdin.
    exec 3<>console
    exec "$JAVA" -Xms1G -Xmx${SERVER_MEMORY:-4G} -jar "$jar" --nogui <&3 >server.out 2>&1
  ) &
  local pid=$!
  echo "$pid" >"$dir/server.pid"
  local waited=0
  until grep -q 'Done (' "$dir/server.out" 2>/dev/null; do
    if ! kill -0 "$pid" 2>/dev/null; then
      echo "server exited early; see $dir/server.out" >&2
      tail -20 "$dir/server.out" >&2
      exit 1
    fi
    sleep 1
    waited=$((waited + 1))
    if ((waited > 300)); then
      echo "server did not start within 300 s" >&2
      exit 1
    fi
  done
  echo "$pid"
}

# Fails (exit 1) instead of blocking when the server is gone: a fifo with no reader never takes the write.
cmd() {
  local dir="$1"
  shift
  local pid
  pid="$(cat "$dir/server.pid" 2>/dev/null || true)"
  if [[ -z "$pid" ]] || ! kill -0 "$pid" 2>/dev/null; then
    echo "the server in $dir is not running" >&2
    return 1
  fi
  timeout 5 bash -c 'echo "$1" >"$2/console"' _ "$*" "$dir"
}

# Exit 0 when the server in <dir> is running.
alive() {
  local pid
  pid="$(cat "$1/server.pid" 2>/dev/null || true)"
  [[ -n "$pid" ]] && kill -0 "$pid" 2>/dev/null
}

stop() {
  local dir="$1"
  local pid
  pid="$(cat "$dir/server.pid" 2>/dev/null || true)"
  if [[ -z "$pid" ]] || ! kill -0 "$pid" 2>/dev/null; then
    return 0
  fi
  echo "stop" >"$dir/console" || true
  for _ in $(seq 1 60); do
    if ! kill -0 "$pid" 2>/dev/null; then
      return 0
    fi
    sleep 1
  done
  kill "$pid" 2>/dev/null || true
}

action="${1:-}"
shift || true
case "$action" in
  fetch) fetch "${1:-$VERSION_DEFAULT}" ;;
  start) start "$@" ;;
  cmd) cmd "$@" ;;
  alive) alive "$@" ;;
  stop) stop "$@" ;;
  *)
    echo "usage: $0 fetch|start|cmd|stop ..." >&2
    exit 2
    ;;
esac
