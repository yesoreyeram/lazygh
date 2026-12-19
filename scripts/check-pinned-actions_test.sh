#!/usr/bin/env bash
# Tests for check-pinned-actions.sh (SEC-NFR-06): each case is a workflow snippet and whether the
# check must accept it. Run by `mise run lint`.
set -euo pipefail

check="$(cd "$(dirname "$0")" && pwd)/check-pinned-actions.sh"
sha=0123456789abcdef0123456789abcdef01234567
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

failures=0
expect() {
  local want=$1 name=$2 snippet=$3
  rm -rf "$work/.github" && mkdir -p "$work/.github/workflows"
  printf 'jobs:\n  a:\n    steps:\n%s\n' "$snippet" >"$work/.github/workflows/w.yml"
  local got=pass
  "$check" "$work/.github" >/dev/null 2>&1 || got=fail
  if [[ $got != "$want" ]]; then
    echo "FAIL: $name: got $got, want $want" >&2
    failures=$((failures + 1))
  fi
}

expect pass "pinned with version comment" "      - uses: actions/checkout@$sha # v7.0.1"
expect pass "pinned, key on its own line" "      - name: x
        uses: actions/checkout@$sha # v7"
expect pass "local action" "      - uses: ./.github/actions/setup"
expect pass "docker image" "      - uses: docker://alpine:3.22"
expect pass "commented-out step" "      # - uses: actions/checkout@v7"
expect pass "reusable workflow pinned" "    uses: o/r/.github/workflows/x.yml@$sha # v1"

expect fail "tag" "      - uses: actions/checkout@v7"
expect fail "branch" "      - uses: actions/checkout@main"
expect fail "sha without version comment" "      - uses: actions/checkout@$sha"
expect fail "short sha" "      - uses: actions/checkout@0123456 # v7"
expect fail "flow mapping" "      - {uses: actions/checkout@v7}"
expect fail "flow mapping with pinned sha" "      - {uses: actions/checkout@$sha} # v7"
expect fail "double-quoted key" "      - \"uses\": actions/checkout@v7"
expect fail "single-quoted key" "      - 'uses': actions/checkout@v7"
expect fail "quoted value" "      - uses: \"actions/checkout@v7\""
expect fail "value on the next line" "      - uses:
          actions/checkout@v7"
expect fail "block scalar" "      - uses: >-
          actions/checkout@v7"
expect fail "alias" "      - uses: *checkout"
expect fail "key without space" "      - uses:actions/checkout@v7"

if ((failures > 0)); then
  exit 1
fi
echo "check-pinned-actions: all cases pass"
