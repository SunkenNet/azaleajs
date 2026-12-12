#!/usr/bin/env bash
# Run a fresh offline BDS for local tests. Pass unpacked resource or behavior packs after --accept-eula.
set -euo pipefail
if [[ ${1:-} != --accept-eula ]]; then
  echo 'Read https://www.minecraft.net/eula before running scripts/bds.sh --accept-eula [pack ...]' >&2
  exit 2
fi
root=$(cd "$(dirname "$0")/.." && pwd)
cache=${XDG_CACHE_HOME:-$HOME/.cache}/azaleajs/bedrock
read -r version sha < <(python3 -c 'import json,sys; t=json.load(open(sys.argv[1])); print(t["bds"],t["linux_sha256"])' "$root/bedrock/target.json")
mkdir -p "$cache/dl" "$cache/instances"
port=${BDS_PORT:-19132}
# A restart while TCP is still in TIME_WAIT can print "Server started" without a listener.
python3 - "$port" <<'PYPORT'
import socket, sys
port = int(sys.argv[1])
if not 1 <= port <= 65535:
    sys.exit("Expected BDS_PORT in 1..65535")
with socket.socket() as sock:
    try:
        sock.bind(("127.0.0.1", port))
    except OSError as exc:
        sys.exit(f"Cannot bind BDS port {port} ({exc}). Wait or choose another BDS_PORT.")
PYPORT
archive="$cache/dl/bds-$version.zip"
if [[ ! -f "$archive" ]]; then
  curl --http1.1 -fLsS --retry 3 -A 'Mozilla/5.0' "https://www.minecraft.net/bedrockdedicatedserver/bin-linux/bedrock-server-$version.zip" -o "$archive.part"
  echo "$sha  $archive.part" | sha256sum -c -
  mv "$archive.part" "$archive"
fi
echo "$sha  $archive" | sha256sum -c -
dir=$(mktemp -d "$cache/instances/test.XXXXXXXX")
echo "BDS $version in $dir"
unzip -q "$archive" -d "$dir"
chmod +x "$dir/bedrock_server"
cat > "$dir/server.properties" <<PROPERTIES
server-ip=127.0.0.1
server-port=$port
enable-lan-visibility=false
online-mode=false
allow-list=false
default-player-permission-level=operator
allow-cheats=true
difficulty=peaceful
view-distance=6
level-name=Test
level-seed=1234
content-log-file-enabled=true
content-log-console-output-enabled=true
PROPERTIES
shift
if (( $# )); then
  python3 - "$dir" "$@" <<'PYPACK'
import json, shutil, sys
from pathlib import Path

root = Path(sys.argv[1])
world = root / "worlds/Test"
world.mkdir(parents=True, exist_ok=True)
stacks = {"resource": [], "behavior": []}
for index, source in enumerate(map(Path, sys.argv[2:])):
    manifest = json.loads((source / "manifest.json").read_text(encoding="utf-8-sig"))
    modules = {module["type"] for module in manifest["modules"]}
    if "resources" in modules:
        kind = "resource"
    elif modules.intersection({"data", "script"}):
        kind = "behavior"
    else:
        sys.exit(f"Unsupported pack type in {source}")
    header = manifest["header"]
    stacks[kind].append({"pack_id": header["uuid"], "version": header["version"]})
    shutil.copytree(source, root / f"{kind}_packs/test-{index}")
for kind, stack in stacks.items():
    if stack:
        (world / f"world_{kind}_packs.json").write_text(json.dumps(stack))
if stacks["resource"]:
    with (root / "server.properties").open("a") as config:
        config.write("texturepack-required=true\n")
PYPACK
fi
cd "$dir"
exec ./bedrock_server
