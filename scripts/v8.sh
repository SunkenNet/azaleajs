#!/usr/bin/env bash
# Links the V8 library of a target (internal/v8): engine.c in front of the V8 that rusty_v8 publishes for each of its
# releases. The packed result goes where `go build -tags v8` embeds it.
#
#   scripts/v8.sh [linux_amd64]
#
# Build it on the oldest glibc that azaleajs shall run on (Debian 12): CC (default cc) is the compiler that links.
set -euo pipefail
cd "$(dirname "$0")/.."

version=158.1.0
target="${1:-linux_amd64}"
case "$target" in
  linux_amd64)
    archive=librusty_v8_release_x86_64-unknown-linux-gnu.a.gz
    sha256=c5182b69b5530da17d086a99deb595509af439cc26cc3612713087ebd75b7894 ;;
  *) echo "v8.sh: no V8 for $target yet" >&2; exit 2 ;;
esac

cache="${XDG_CACHE_HOME:-$HOME/.cache}/azaleajs/v8-$version"
mkdir -p "$cache" internal/v8/library
if ! echo "$sha256  $cache/$archive" | sha256sum --check --status 2> /dev/null; then
  curl -fsSL --retry 3 -o "$cache/$archive" "https://github.com/denoland/rusty_v8/releases/download/v$version/$archive"
  echo "$sha256  $cache/$archive" | sha256sum --check --quiet
fi
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
gzip -dc "$cache/$archive" > "$work/libv8.a"
printf '{ global: az_*; local: *; };\n' > "$work/exports"
# V8's Temporal is a Rust library that rusty_v8 does not put in. The engine turns Temporal off (internal/v8/library.go).
{
  echo '#include <stdlib.h>'
  nm -u "$work/libv8.a" 2> /dev/null | grep -o 'temporal_rs_[A-Za-z0-9_]*' | sort -u | sed 's/.*/void &(void) { abort(); }/'
} > "$work/temporal.c"
"${CC:-cc}" -std=c11 -O2 -Wall -Wextra -Werror -fPIC -shared -o "$work/library" internal/v8/engine/engine.c "$work/temporal.c" "$work/libv8.a" \
  -static-libgcc -Wl,--no-undefined -Wl,--gc-sections -Wl,-s -Wl,--version-script="$work/exports" -lgcc_eh -lpthread -ldl -lm
gzip -9 -n -c "$work/library" > "internal/v8/library/$target.so.gz"
ls -l "internal/v8/library/$target.so.gz"
