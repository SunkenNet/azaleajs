#!/usr/bin/env bash
# Type-checks js/types/azaleajs.d.ts with a sample script and the bundled example scripts (strict TypeScript).
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT/tests/types"
npx -y -p typescript@5.6.3 tsc -p tsconfig.json
echo "types: ok"
