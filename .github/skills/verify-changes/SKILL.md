---
name: verify-changes
description: Run every check this repo's CI runs (lint, race tests, fuzz, security scans, build) and fix failures before committing. Use before any commit or push in lazygh.
---

# Verify changes

1. Install once: `mise install && mise run setup`. Without mise, use the commands in `mise.toml`
   directly with `GOTOOLCHAIN=go1.27.5` and `go install` the pinned golangci-lint, gosec and
   govulncheck versions.
2. Run `mise run ci`. It runs:
   - `lint` → `go vet ./...`, `golangci-lint run ./...`
   - `test` → `go test -race -count=1 -coverprofile=coverage.out ./...`
   - `security` → `gosec -quiet ./...`, `govulncheck ./...`
   - `build` → `go build ./cmd/lazygh`
3. For parser or sanitizer changes also run `mise run test:fuzz`.
4. For UI changes, run the app (`mise run run`) at 80×24 and at a large size and check every screen
   you touched.
5. Fix the cause of every failure. Do not disable lint rules or skip tests to get green.
6. `mise run fix` applies safe auto-fixes.
7. If `vuln.go.dev` or other hosts are unreachable in your environment, say so in your report; CI
   runs those checks.
