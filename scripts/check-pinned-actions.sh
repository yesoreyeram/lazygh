#!/usr/bin/env bash
# SEC-NFR-06: every third-party action in .github/ is pinned to a full commit SHA, with the
# version it resolves to in a trailing comment for Dependabot (uses: owner/repo@<40 hex> # v7).
# Local actions (uses: ./path) and docker:// images are out of scope.
set -euo pipefail

unpinned=$(grep -rnE '^[[:space:]-]*uses:[[:space:]]' .github --include='*.yml' --include='*.yaml' \
  | grep -vE 'uses:[[:space:]]+(\./|docker://)' \
  | grep -vE 'uses:[[:space:]]+[^@[:space:]]+@[0-9a-f]{40}[[:space:]]+#[[:space:]]*v[0-9]' || true)

if [[ -n "$unpinned" ]]; then
  echo "Actions must be pinned by commit SHA with a version comment (SEC-NFR-06):" >&2
  echo "$unpinned" >&2
  exit 1
fi
echo "all actions pinned by SHA"
