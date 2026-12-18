# lazygh — agent instructions

lazygh is a k9s-style terminal UI for day-to-day GitHub work: notifications triage, a PR review
queue, line-by-line review with batched comments, approvals and (later) Actions logs. It is written
in Go with Bubble Tea v2, Lip Gloss v2 and Bubbles v2 (`charm.land/*`), and talks to GitHub through
`github.com/cli/go-gh/v2` (REST + GraphQL clients and gh's auth/config). It does **not** shell out to
the `gh` binary for data.

## Read before changing code

1. This file, `README.md`, `docs/development.md` and `docs/architecture.md`.
2. The relevant `docs/requirements/<area>.md` (IDs like `REV-FR-03`).
3. The matching persona in `.github/agents/` for the area you touch.

## Commands (mise)

- `mise install && mise run setup` once.
- `mise run ci` before every push: lint, race tests, security (gosec, govulncheck), build.
- `mise run test:fuzz` after touching parsers (`internal/diff`, `internal/joblog`, `internal/github` headers), the sanitizer or the comment editor encoding.
- `mise run run` builds and starts the app.

Without mise, run the commands in `mise.toml` directly. Go is pinned to 1.27.5; without mise use
`GOTOOLCHAIN=go1.27.5` so the toolchain downloads through the module proxy.

## Layout

| Path                 | Responsibility                                                       |
| -------------------- | -------------------------------------------------------------------- |
| `cmd/lazygh`         | Entry point: flags, wiring, no logic                                 |
| `internal/auth`      | Token resolution (flag → env → gh config/keyring) and redaction      |
| `internal/github`    | `Client` interface + go-gh REST implementation; domain types         |
| `internal/diff`      | Unified patch parser that maps rows to `line`/`side` for comments     |
| `internal/joblog`    | Actions job log parser: timestamps, `##[error]`/`##[group]` markers   |
| `internal/review`    | Pending review state (draft comments, verdict) independent of the UI |
| `internal/ui`        | Bubble Tea models: app shell, inbox, PR list, diff review, submit    |
| `internal/ui/theme`  | Lip Gloss styles; the only place colours are defined                 |
| `internal/version`   | Build version injected by `-ldflags`                                 |

## Rules (mandatory)

- **Security first.** Tokens live in `auth.Token`, whose `String()`/`GoString()` redact. Never log,
  print, put in errors or persist a token. Only send it to the configured GitHub host.
- **Clean, readable code.** Small functions, intention-revealing names, wrapped errors
  (`fmt.Errorf("list notifications: %w", err)`), `context.Context` first, interfaces at the consumer,
  dependency injection (client, clock) for testability. No dead code, no TODO without an issue.
- **UI.** Keyboard-first and k9s-like: `:` command bar, `/` filter, `?` help, `esc` back. Colours
  only from `internal/ui/theme`. Every screen shows its key hints. Never block `Update`; do I/O in a
  `tea.Cmd`.
- **Tests.** Every behaviour change ships with table-driven tests; UI models are tested by sending
  messages to `Update` with a fake `github.Client`. Parsers get fuzz targets.
- **Requirements.** Reference requirement IDs in commits (`REV-FR-02: batch comments into one review`).
  Update the Status column of the IDs you finish; add new IDs for gaps you discover.
- Never disable lint rules, skip tests or weaken a security control to get green.
- Work happens on `mvp`; never push to `main` directly.

Reusable procedures live in `.github/skills/` (linked into `.claude/skills` and `.codex/skills`).
