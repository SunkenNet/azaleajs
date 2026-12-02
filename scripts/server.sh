#!/usr/bin/env bash
# Downloads (checked against the source's checksum where it gives one, cached) and starts a Minecraft server for tests.
#
#   scripts/server.sh fetch [version]            prints the path of the cached server jar
#   scripts/server.sh start <dir> <port> [version] [extra server.properties lines...]
#                                                 starts it in <dir> in the background, waits for "Done", prints the pid
#   scripts/server.sh cmd <dir> <command...>      sends a console command (through the fifo start made)
#   scripts/server.sh stop <dir>                  sends "stop" and waits for the process to end
#   scripts/server.sh alive <dir>                 exit 0 when it is running
#
# SERVER_KIND, which server (default vanilla); each is fetched from its own API, the newest build for the version:
#   vanilla   Mojang's version manifest, sha1-checked
#   paper     PaperMC's fill API, sha256-checked
#   folia     PaperMC's fill API, sha256-checked
#   purpur    Purpur's API, md5-checked
#   fabric    Fabric's meta API: the server launcher of the newest stable loader and installer (the API gives no
#             checksum), run on the sha1-checked vanilla jar
#   <path>    a jar of your own, run as it is
# A kind with no build for the version is an error; nothing else is used instead. Jars are cached under
# $AZALEAJS_CACHE/server/ (~/.cache/azaleajs/server/; vanilla at <version>/server.jar, the others at
# <kind>/<version>/); when an API cannot be reached the newest cached jar of that kind and version is used. What a
# non-vanilla server downloads and unpacks at its first start (libraries, the patched jar) is kept beside its jar and
# linked into each server folder, so a fresh world does not fetch it again.
#
# SERVER_PROFILE, its server.properties (default test):
#   test      the throwaway test server of the e2e tests: offline, no spawn protection, view distance 6, flight
#             allowed, a 5 minute watchdog, ...
#   stock     for capacity runs: the server's own defaults but for online-mode=false, white-list=false (26.x's new
#             default is a white list), server-port, max-players (MAX_PLAYERS, default 2000) and level-seed
#             (LEVEL_SEED); the extra lines still apply. No console commands.
set -euo pipefail

VERSION_DEFAULT="26.3"
CACHE="${AZALEAJS_CACHE:-$HOME/.cache/azaleajs}"
KIND="${SERVER_KIND:-vanilla}"
PROFILE="${SERVER_PROFILE:-test}"
JAVA="${JAVA:-${JAVA_HOME:-$HOME/.jdks/temurin-25.0.4.1}/bin/java}"
if [[ ! -x "$JAVA" ]]; then
  JAVA="java"
fi

die() {
  echo "server.sh: $*" >&2
  exit 1
}

# One field per line of the JSON on stdin, from a Python expression over `d` (the JSON) and `a` (the arguments).
json() {
  local expression="$1"
  shift
  python3 -I -c 'import json, sys
d = json.load(sys.stdin)
a = sys.argv[2:]
value = eval(sys.argv[1])
for item in (value if isinstance(value, (list, tuple)) else [value]):
    print(item)' "$expression" "$@"
}

# The HTTP status of a GET (000 when the host cannot be reached).
status_of() {
  curl -sS -o /dev/null -w '%{http_code}' --max-time 30 "$1" 2>/dev/null || true
}

# Downloads <url> to <jar> and checks it with <tool> (sha1sum, sha256sum, md5sum; empty: no check) against <sum>.
download() {
  local url="$1" jar="$2" tool="$3" sum="$4"
  mkdir -p "$(dirname "$jar")"
  curl -fsSL --retry 2 "$url" -o "$jar.part" || die "could not download $url"
  if [[ -n "$tool" ]]; then
    local actual
    actual="$("$tool" "$jar.part" | cut -d' ' -f1)"
    if [[ "$actual" != "$sum" ]]; then
      rm -f "$jar.part"
      die "$(basename "$jar"): ${tool%sum} mismatch: expected $sum, got $actual"
    fi
  fi
  mv "$jar.part" "$jar"
  touch "$jar.complete"
}

# The newest complete cached jar of a kind and version, for when its API cannot be reached.
cached_jar() {
  local dir="$1" jar
  jar="$(ls -t "$dir"/*.jar 2>/dev/null | while read -r candidate; do
    [[ -f "$candidate.complete" ]] && { echo "$candidate"; break; }
  done)"
  [[ -n "$jar" ]] || return 1
  echo "server.sh: $KIND's API could not be reached; using the cached $(basename "$jar")" >&2
  echo "$jar"
}

# An API answer that failed: no build for the version (404) is an error of its own, else the cached jar if any.
unreachable() {
  local url="$1" dir="$2" version="$3"
  if [[ "$(status_of "$url")" == 404 ]]; then
    die "$KIND has no build for Minecraft $version ($url answers 404)"
  fi
  cached_jar "$dir" || die "$KIND: $url could not be reached and nothing is cached in $dir"
}

fetch_vanilla() {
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
  version_url="$(python3 -I -c 'import json,sys; d=json.load(sys.stdin); print(next((v["url"] for v in d["versions"] if v["id"]==sys.argv[1]), ""))' "$version" <<<"$manifest")"
  [[ -n "$version_url" ]] || die "Mojang has no Minecraft $version"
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

# Paper and Folia: PaperMC's fill API, the newest build of the version, sha256-checked.
fetch_papermc() {
  local project="$1" version="$2"
  local dir="$CACHE/server/$project/$version"
  local url="https://fill.papermc.io/v3/projects/$project/versions/$version/builds/latest"
  local answer
  if ! answer="$(curl -fsSL --max-time 60 "$url" 2>/dev/null)"; then
    unreachable "$url" "$dir" "$version"
    return
  fi
  local fields
  mapfile -t fields < <(json '[d["downloads"]["server:default"][k] for k in ("name", "url")] + [d["downloads"]["server:default"]["checksums"]["sha256"]]' <<<"$answer" 2>/dev/null)
  [[ ${#fields[@]} -eq 3 ]] || die "$project: no server download in $url"
  local jar="$dir/${fields[0]}"
  if [[ ! -f "$jar" || ! -f "$jar.complete" ]]; then
    echo "server.sh: downloading ${fields[0]}" >&2
    download "${fields[1]}" "$jar" sha256sum "${fields[2]}"
  fi
  echo "$jar"
}

# Purpur's API: the newest build of the version, md5-checked.
fetch_purpur() {
  local version="$1"
  local dir="$CACHE/server/purpur/$version"
  local url="https://api.purpurmc.org/v2/purpur/$version"
  local answer build
  if ! answer="$(curl -fsSL --max-time 60 "$url" 2>/dev/null)"; then
    unreachable "$url" "$dir" "$version"
    return
  fi
  build="$(json 'd["builds"]["latest"]' <<<"$answer")" || die "purpur: no builds in $url"
  local jar="$dir/purpur-$version-$build.jar"
  if [[ ! -f "$jar" || ! -f "$jar.complete" ]]; then
    local md5
    md5="$(curl -fsSL --max-time 60 "$url/$build" | json 'd["md5"]')" || die "purpur: no md5 for build $build"
    echo "server.sh: downloading purpur $version build $build" >&2
    download "$url/$build/download" "$jar" md5sum "$md5"
  fi
  echo "$jar"
}

# Fabric's meta API: the server launcher of the newest stable loader and installer for the version.
fetch_fabric() {
  local version="$1"
  local dir="$CACHE/server/fabric/$version"
  local meta="https://meta.fabricmc.net/v2/versions"
  local games loader installer
  if ! games="$(curl -fsSL --max-time 60 "$meta/game" 2>/dev/null)"; then
    cached_jar "$dir" || die "fabric: $meta/game could not be reached and nothing is cached in $dir"
    return
  fi
  [[ -n "$(json '[v["version"] for v in d if v["version"] == a[0]]' "$version" <<<"$games")" ]] ||
    die "fabric has no build for Minecraft $version"
  loader="$(curl -fsSL --max-time 60 "$meta/loader/$version" | json 'next((v["loader"]["version"] for v in d if v["loader"]["stable"]), "")')"
  installer="$(curl -fsSL --max-time 60 "$meta/installer" | json 'next((v["version"] for v in d if v["stable"]), "")')"
  [[ -n "$loader" && -n "$installer" ]] || die "fabric has no stable loader or installer for Minecraft $version"
  local jar="$dir/fabric-server-mc.$version-loader.$loader-launcher.$installer.jar"
  if [[ ! -f "$jar" || ! -f "$jar.complete" ]]; then
    echo "server.sh: downloading the fabric launcher (loader $loader, installer $installer; the API gives no checksum)" >&2
    download "$meta/loader/$version/$loader/$installer/server/jar" "$jar" "" ""
  fi
  echo "$jar"
}

fetch() {
  local version="$1"
  case "$KIND" in
    vanilla) fetch_vanilla "$version" ;;
    paper | folia) fetch_papermc "$KIND" "$version" ;;
    purpur) fetch_purpur "$version" ;;
    fabric) fetch_fabric "$version" ;;
    *.jar)
      [[ -f "$KIND" ]] || die "no server jar $KIND"
      echo "$(cd "$(dirname "$KIND")" && pwd)/$(basename "$KIND")"
      ;;
    *) die "SERVER_KIND is vanilla, paper, folia, purpur, fabric or a .jar path, not $KIND" ;;
  esac
}

# A non-vanilla server's first start downloads and unpacks libraries (and Paper's patched jar); they are kept once per
# kind and version and linked into each server folder.
link_shared() {
  local dir="$1" version="$2"
  local shared="$CACHE/server/$KIND/$version/shared"
  local name
  for name in libraries versions cache .fabric; do
    mkdir -p "$shared/$name"
    if [[ ! -e "$dir/$name" ]]; then
      ln -s "$shared/$name" "$dir/$name"
    fi
  done
}

properties() {
  local port="$1"
  shift
  if [[ "$PROFILE" == stock ]]; then
    # 26.x writes white-list=true into a new server.properties: nobody unlisted could join.
    echo "white-list=false"
    echo "online-mode=false"
    echo "server-port=$port"
    echo "max-players=${MAX_PLAYERS:-2000}"
    echo "level-seed=${LEVEL_SEED:-azaleajs}"
  else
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
  fi
  local line
  for line in "$@"; do
    echo "$line"
  done
}

start() {
  local dir="$1"
  local port="$2"
  local version="${3:-$VERSION_DEFAULT}"
  shift 3 || shift $#
  [[ "$PROFILE" == test || "$PROFILE" == stock ]] || die "SERVER_PROFILE is test or stock, not $PROFILE"
  local jar
  jar="$(fetch "$version")"
  mkdir -p "$dir"
  dir="$(cd "$dir" && pwd)"
  # A throwaway test server for this project's automated tests.
  echo "eula=true" >"$dir/eula.txt"
  properties "$port" "$@" >"$dir/server.properties"
  case "$KIND" in
    paper | folia | purpur) link_shared "$dir" "$version" ;;
    fabric)
      link_shared "$dir" "$version"
      # The launcher runs the cached, sha1-checked vanilla jar instead of downloading its own.
      echo "serverJar=$(fetch_vanilla "$version")" >"$dir/fabric-server-launcher.properties"
      ;;
  esac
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
