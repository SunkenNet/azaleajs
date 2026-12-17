#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../bedrock/client"
cache=${XDG_CACHE_HOME:-$HOME/.cache}/azaleajs/bedrock
mkdir -p "$cache"
go build -mod=readonly -o "$cache/azaleajs-bedrock" .
printf '%s\n' "$cache/azaleajs-bedrock" > "$cache/headless-path"
