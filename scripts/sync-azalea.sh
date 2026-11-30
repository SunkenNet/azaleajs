#!/usr/bin/env bash
# Move vendor/azalea to an upstream azalea commit and reapply patches/azalea.
#
#   scripts/sync-azalea.sh <commit>
#
# <commit> is a full sha, or an abbreviated one reachable from upstream main.
#
# 1. reverse-applies patches/azalea/*.diff (newest first) so vendor/azalea
#    matches upstream again, and commits that if anything changed;
# 2. git subtree pull --prefix vendor/azalea <upstream> <commit> --squash;
# 3. git apply's each patch in order and commits the result.
#
# Fails loudly with a non-zero exit. If the pull fails, the branch is reset to
# where it started. If a patch doesn't apply, the pulled subtree stays and the
# patches before it are left applied but uncommitted: refresh that patch
# against the new upstream and `git apply` it and the rest by hand.
set -euo pipefail

UPSTREAM=https://github.com/azalea-rs/azalea
PREFIX=vendor/azalea

die() {
    echo "sync-azalea: error: $*" >&2
    exit 1
}

commit=${1:-}
[[ -n "$commit" ]] || die "usage: $0 <azalea commit>"

root=$(git rev-parse --show-toplevel)
cd "$root"

[[ -z "$(git status --porcelain)" ]] || die "the working tree is not clean; commit or stash first"
start=$(git rev-parse HEAD)

# GitHub only serves full shas, so expand an abbreviated one from main first
if [[ ! "$commit" =~ ^[0-9a-f]{40}$ ]]; then
    echo "sync-azalea: resolving $commit from $UPSTREAM main"
    git fetch --quiet "$UPSTREAM" main || die "fetching $UPSTREAM main failed"
    full=$(git rev-parse --verify --quiet "${commit}^{commit}") ||
        die "$commit is not a commit on $UPSTREAM main; pass the full sha"
    commit=$full
fi

shopt -s nullglob
patches=(patches/azalea/*.diff)
shopt -u nullglob
# the glob is sorted, so NNNN- prefixes give the order

# 1. take our patches off
unapplied=0
for ((i = ${#patches[@]} - 1; i >= 0; i--)); do
    p=${patches[i]}
    if git apply --check -R "$p" 2>/dev/null; then
        echo "sync-azalea: unapplying $p"
        git apply -R "$p"
        unapplied=1
    elif git apply --check "$p" 2>/dev/null; then
        echo "sync-azalea: $p is not applied, skipping"
    else
        die "$p neither applies nor reverts cleanly on the current $PREFIX; fix it first"
    fi
done
if [[ $unapplied == 1 ]]; then
    git add -A "$PREFIX"
    git commit -q -m "Unapply patches/azalea before syncing azalea to ${commit}"
fi

# 2. move the subtree
echo "sync-azalea: pulling $UPSTREAM $commit into $PREFIX"
if ! git subtree pull --prefix "$PREFIX" "$UPSTREAM" "$commit" --squash \
    -m "Sync vendor/azalea to azalea ${commit}"; then
    # the tree was clean when we started, so this only drops our own commits
    git merge --abort 2>/dev/null || true
    git reset --quiet --hard "$start"
    die "git subtree pull failed; reset back to $start"
fi

# 3. reapply the patches, in order
for p in "${patches[@]}"; do
    if ! git apply --check "$p"; then
        die "$p does not apply to azalea ${commit} (patches before it are applied but not committed). Refresh it against the new $PREFIX, then run: git apply $p"
    fi
    echo "sync-azalea: applying $p"
    git apply "$p"
done
if [[ -n "$(git status --porcelain -- "$PREFIX")" ]]; then
    git add -A "$PREFIX"
    git commit -q -m "Apply patches/azalea to azalea ${commit}"
fi

echo "sync-azalea: $PREFIX is at azalea ${commit} with ${#patches[@]} patch(es) applied"
