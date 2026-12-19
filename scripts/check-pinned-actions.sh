#!/usr/bin/env bash
# SEC-NFR-06: every third-party action in .github/ is pinned to a full commit SHA, with the
# version it resolves to in a trailing comment for Dependabot (uses: owner/repo@<40 hex> # v7).
# Local actions (uses: ./path) and docker:// images are out of scope.
#
# Every line that holds a `uses` key in any YAML spelling (quoted, inside a flow mapping, value
# on the next line, anchors) must be in the canonical block form below; anything else fails,
# so syntax this check doesn't parse can't slip an unpinned action through.
set -euo pipefail

root=${1:-.github}

uses_key='(^|[[:space:]{,-])["'"'"']?uses["'"'"']?[[:space:]]*:'
canonical='^[[:space:]]*(-[[:space:]]+)?uses:[[:space:]]+'
pinned="${canonical}[^@[:space:]\"'{}#]+@[0-9a-f]{40}[[:space:]]+#[[:space:]]*v[0-9][^[:space:]]*[[:space:]]*$"
local_or_docker="${canonical}(\./|docker://)[^[:space:]]+([[:space:]]+#.*)?$"

unpinned=$(grep -rnE "$uses_key" "$root" --include='*.yml' --include='*.yaml' \
  | grep -vE '^[^:]+:[0-9]+:[[:space:]]*#' \
  | while IFS= read -r hit; do
      line=${hit#*:*:}
      if [[ $line =~ $pinned || $line =~ $local_or_docker ]]; then
        continue
      fi
      printf '%s\n' "$hit"
    done || true)

if [[ -n "$unpinned" ]]; then
  echo "Actions must be pinned by commit SHA with a version comment, one 'uses: owner/repo@<sha> # vN'" >&2
  echo "per line (SEC-NFR-06):" >&2
  echo "$unpinned" >&2
  exit 1
fi
echo "all actions pinned by SHA"
