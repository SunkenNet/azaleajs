#!/usr/bin/env bash
# Moves the vendor/azalea submodule to another upstream azalea commit and reapplies patches/azalea on top.
#
#   scripts/sync-azalea.sh            # upstream main
#   scripts/sync-azalea.sh <commit>   # a sha (or anything `git rev-parse` resolves after fetching upstream)
#
# Stages the new submodule commit (`git add vendor/azalea`) and prints the upstream commits it takes in; commit it
# with the patches you had to refresh. Dependabot opens the same bump as a pull request every week, where CI runs
# scripts/patch-azalea.sh and the tests.
#
# When a patch no longer applies: the submodule is left at the new commit with the patches before it applied. Make the
# change by hand in vendor/azalea (or drop the patch if upstream now does the same), write the patch again with
# `git -C vendor/azalea diff > patches/azalea/<that patch>` (after reverting the earlier patches' changes, or by
# diffing only the files it touches), keep its `# Why:` header, and run scripts/patch-azalea.sh.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
sub=vendor/azalea
cd "$root"

die() {
    echo "sync-azalea: $*" >&2
    exit 1
}

target=${1:-main}
[[ -e "$sub/.git" ]] || git submodule update --init "$sub"
old=$(git -C "$sub" rev-parse HEAD)

git -C "$sub" fetch -q origin || die "fetching upstream azalea failed"
new=$(git -C "$sub" rev-parse --verify --quiet "origin/$target^{commit}" || git -C "$sub" rev-parse --verify --quiet "$target^{commit}") ||
    die "$target is not a branch or commit of upstream azalea"

git -C "$sub" reset -q --hard
git -C "$sub" clean -fdq
git -C "$sub" checkout -q --detach "$new"
git add "$sub"

if [[ "$old" == "$new" ]]; then
    echo "sync-azalea: azalea is already at ${new:0:8}"
else
    echo "sync-azalea: azalea ${old:0:8} -> ${new:0:8}:"
    git -C "$sub" log --oneline --no-decorate "$old..$new" | sed 's/^/  /'
fi
scripts/patch-azalea.sh
