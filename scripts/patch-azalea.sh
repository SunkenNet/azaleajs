#!/usr/bin/env bash
# Puts the vendor/azalea submodule at the commit this checkout records and applies patches/azalea/*.diff to it, in
# order. Cargo builds against the patched tree, so run it after cloning and after every pull that moves the submodule
# (CI and the release workflow run it too).
#
#   scripts/patch-azalea.sh            # init the submodule if needed; patch it unless it already is
#   scripts/patch-azalea.sh --check    # exit 0 when the tree is patched for the recorded commit, 1 otherwise
#
# Whether the tree is patched is a stamp in the submodule's git dir: the recorded commit and a hash of the patches. When
# it does not match, the submodule is reset to the recorded commit (discarding any edits in vendor/azalea) and every
# patch is applied again, so the result never depends on what was there before.
#
# A new patch: edit vendor/azalea, then `git -C vendor/azalea diff > patches/azalea/NNNN-what.diff` and put a
# `# Why:` comment at its top (git apply skips lines before the first diff). To move to a newer azalea, see
# scripts/sync-azalea.sh.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
sub=vendor/azalea
cd "$root"

die() {
    echo "patch-azalea: $*" >&2
    exit 1
}

if [[ ! -e "$sub/.git" ]]; then
    git submodule update --init "$sub" || die "could not check out the $sub submodule"
fi

# The commit the superproject's index records (so a sync's staged bump counts), not just HEAD's.
recorded=$(git ls-files -s "$sub" | awk '{print $2}')
[[ -n "$recorded" ]] || die "$sub is not a submodule of this checkout"

shopt -s nullglob
patches=(patches/azalea/*.diff)
shopt -u nullglob

hash_cmd=(sha256sum)
command -v sha256sum >/dev/null || hash_cmd=(shasum -a 256)
want="$recorded $(cat "${patches[@]}" | "${hash_cmd[@]}" | cut -d' ' -f1)"
stamp="$(git -C "$sub" rev-parse --absolute-git-dir)/azaleajs-patched"

if [[ -f "$stamp" && "$(cat "$stamp")" == "$want" && "$(git -C "$sub" rev-parse HEAD)" == "$recorded" ]]; then
    [[ "${1:-}" == --check ]] || echo "patch-azalea: $sub is patched (azalea ${recorded:0:8}, ${#patches[@]} patches)"
    exit 0
fi
[[ "${1:-}" == --check ]] && { echo "patch-azalea: $sub is not patched; run scripts/patch-azalea.sh" >&2; exit 1; }

rm -f "$stamp"
if [[ -n "$(git -C "$sub" status --porcelain)" ]]; then
    echo "patch-azalea: resetting $sub (its changes are the patches, or edits that are not in patches/azalea)"
fi
git -C "$sub" reset -q --hard
git -C "$sub" clean -fdq
if [[ "$(git -C "$sub" rev-parse HEAD)" != "$recorded" ]]; then
    git -C "$sub" checkout -q --detach "$recorded" 2>/dev/null ||
        { git -C "$sub" fetch -q origin && git -C "$sub" checkout -q --detach "$recorded"; } ||
        die "could not check out azalea $recorded"
fi

for p in "${patches[@]}"; do
    git -C "$sub" apply --check "$root/$p" 2>/dev/null ||
        die "$p does not apply to azalea ${recorded:0:8}: refresh it against that commit (scripts/sync-azalea.sh explains how)"
    git -C "$sub" apply "$root/$p"
done
echo "$want" > "$stamp"
echo "patch-azalea: applied ${#patches[@]} patches to azalea ${recorded:0:8}"
