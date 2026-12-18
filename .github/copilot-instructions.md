# Copilot instructions for lazygh

lazygh is a k9s-style terminal UI for GitHub (Go, Bubble Tea v2, go-gh v2). Before changing code,
read `AGENTS.md`, `docs/development.md` and the relevant `docs/requirements/<area>.md`.

## Commands (mise)

- `mise run setup` · `mise run ci` (lint, race tests, security, build)
- `mise run test` · `mise run test:fuzz` · `mise run fix` · `mise run run`

## Rules

- Tokens only in `auth.Token`; never log, print, persist or put them in errors.
- Never shell out to `gh` for data; use `internal/github.Client`.
- Never block Bubble Tea's `Update`; do I/O in commands. Colours only from `internal/ui/theme`.
- Every behaviour change has tests; reference requirement IDs (e.g. `REV-FR-03`) in commits.

Specialised agents live in `.github/agents/`; reusable procedures live in `.github/skills/`.
