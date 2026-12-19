#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
cache=${XDG_CACHE_HOME:-$HOME/.cache}/azaleajs/bedrock
mkdir -p "$cache"
CGO_ENABLED=0 go build -mod=readonly -o "$cache/azaleajs-bedrock" ./cmd/azaleajs-bedrock
printf '%s\n' "$cache/azaleajs-bedrock" > "$cache/headless-path"
