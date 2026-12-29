#!/usr/bin/env bash
# Links the V8 library of a target (internal/v8): engine.c in front of the V8 that rusty_v8 publishes for each of its
# releases. Every `go build` of that target from then on embeds the packed result, and runs its scripts in V8.
#
#   scripts/v8.sh [linux_amd64 | windows_amd64]    (default: the system it runs on)
#
# linux_amd64: build it on the oldest glibc that azaleajs shall run on (Debian 12). CC (default cc) is the compiler that links.
# windows_amd64: in Git Bash on Windows, with MinGW's gcc and Visual Studio's C++ tools. It needs no Windows SDK.
set -euo pipefail
cd "$(dirname "$0")/.."

version=158.1.0
case "$(uname -s)" in
  MINGW* | MSYS*) here=windows_amd64 ;;
  *) here=linux_amd64 ;;
esac
target="${1:-$here}"
case "$target" in
  linux_amd64)
    archive=librusty_v8_release_x86_64-unknown-linux-gnu.a.gz
    sha256=c5182b69b5530da17d086a99deb595509af439cc26cc3612713087ebd75b7894 ;;
  windows_amd64)
    archive=rusty_v8_release_x86_64-pc-windows-msvc.lib.gz
    sha256=6eda664328789d105601de0388a136ab603c291a1ae2b77e6be99faae0b71745 ;;
  *) echo "v8.sh: no V8 for $target yet" >&2; exit 2 ;;
esac
if [[ "$target" != "$here" ]]; then
  echo "v8.sh: $target is linked on that system" >&2
  exit 2
fi

cache="${XDG_CACHE_HOME:-$HOME/.cache}/azaleajs/v8-$version"
packed="internal/v8/library/$target/v8.gz"
mkdir -p "$cache" "$(dirname "$packed")"
if ! echo "$sha256  $cache/$archive" | sha256sum --check > /dev/null 2>&1; then
  curl -fsSL --retry 3 -o "$cache/$archive" "https://github.com/denoland/rusty_v8/releases/download/v$version/$archive"
  echo "$sha256  $cache/$archive" | sha256sum --check --quiet
fi
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
gzip -dc "$cache/$archive" > "$work/libv8.a"

# V8's Temporal is a Rust library that rusty_v8 does not put in. The engine turns Temporal off (internal/v8/library.go).
link_linux() {
  printf '{ global: az_*; local: *; };\n' > "$work/exports"
  {
    echo '#include <stdlib.h>'
    nm -u "$work/libv8.a" 2> /dev/null | grep -o 'temporal_rs_[A-Za-z0-9_]*' | sort -u | sed 's/.*/void &(void) { abort(); }/'
  } > "$work/temporal.c"
  "${CC:-cc}" -std=c11 -O2 -Wall -Wextra -Werror -fPIC -shared -o "$work/library" internal/v8/engine/engine.c "$work/temporal.c" "$work/libv8.a" \
    -static-libgcc -Wl,--no-undefined -Wl,--gc-sections -Wl,-s -Wl,--version-script="$work/exports" -lgcc_eh -lpthread -ldl -lm
}

# The archive is made for Microsoft's linker and C++ runtime, which goes in; C's own is the system's (ucrtbase.dll), like
# the rest of what it calls. The system's libraries say themselves what they have, so nothing of the SDK is needed.
link_windows() {
  local link tools library libraries=(ucrtbase kernel32 advapi32 dbghelp winmm bcrypt) imports=()
  link="$("$PROGRAMFILES (x86)/Microsoft Visual Studio/Installer/vswhere.exe" -all -products '*' -find 'VC\Tools\MSVC\*\bin\Hostx64\x64\link.exe' |
    tr -d '\r' | sort -V | tail -n 1)"
  [[ -n "$link" ]] || { echo "v8.sh: Visual Studio has no C++ tools here" >&2; exit 1; }
  tools="$(cygpath "$link")"
  tools="${tools%/bin/*}"
  for library in "${libraries[@]}"; do
    {
      echo "LIBRARY $library.dll"
      echo EXPORTS
      objdump -p "$(cygpath -S)/$library.dll" | awk '/\[Ordinal\/Name Pointer\] Table/ { on = 1; next } on && NF == 0 { exit } on && /\[ *[0-9]+\]/ { print $NF }'
    } > "$work/$library.def"
    "$tools/bin/Hostx64/x64/lib.exe" -nologo -machine:x64 "-def:$(cygpath -w "$work/$library.def")" "-out:$(cygpath -w "$work/$library.lib")" > /dev/null
    imports+=("$(cygpath -w "$work/$library.lib")")
  done
  # Besides Temporal: Deno's side of the inspector and of platforms of its own, which the engine never reaches.
  {
    echo '#include <stdlib.h>'
    nm "$work/libv8.a" 2> /dev/null | awk '
      NF == 2 && $1 == "U" { wanted[$2] }
      NF == 3 { defined[$3] }
      END { for (name in wanted) if (!(name in defined) && name ~ /^(temporal_rs|v8|v8_inspector|crdtp|rusty_v8)_/) print "void " name "(void) { abort(); }" }' | sort
  } > "$work/unreached.c"
  { echo EXPORTS; grep -o '\baz_[a-z_]*(' internal/v8/engine/engine.h | tr -d '(' | sort -u; } > "$work/exports.def"
  gcc -std=c11 -O2 -Wall -Wextra -Werror -c -o "$work/engine.obj" internal/v8/engine/engine.c
  gcc -std=c11 -O2 -c -o "$work/unreached.obj" "$work/unreached.c"
  "$tools/bin/Hostx64/x64/link.exe" -nologo -dll -machine:x64 -Brepro -opt:ref -opt:icf "-def:$(cygpath -w "$work/exports.def")" "-out:$(cygpath -w "$work/library")" \
    "$(cygpath -w "$work/engine.obj")" "$(cygpath -w "$work/unreached.obj")" "$(cygpath -w "$work/libv8.a")" \
    -nodefaultlib "-libpath:$(cygpath -w "$tools/lib/x64")" libcmt.lib libvcruntime.lib libcpmt.lib oldnames.lib "${imports[@]}" > /dev/null
}

"link_${target%_*}"
gzip -9 -n -c "$work/library" > "$packed"
ls -l "$packed"
