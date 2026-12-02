#!/usr/bin/env bash
# Rebuilds the `orbit` branch: main plus the built frontend, for hosts that only run `go build` from git.
# Usage: scripts/dalan/orbit-branch.sh [source-ref]   (default: origin/main)
set -euo pipefail

src="${1:-origin/main}"
cd "$(git rev-parse --show-toplevel)"

git fetch origin
git checkout -B orbit "$src"
(cd frontend && npm ci --no-audit --no-fund && npx vite build)
git add -f internal/web/dist
git commit -m "chore(orbit): built frontend for $(git rev-parse --short "$src")"
echo "Built orbit from $src. Push with: git push --force-with-lease origin orbit"
