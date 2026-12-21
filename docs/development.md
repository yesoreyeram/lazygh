# Development workflow

All tooling runs through [mise](https://mise.jdx.dev): it pins Go, golangci-lint, gosec and
govulncheck (`mise.toml`), and CI calls the same tasks.

```bash
mise install && mise run setup     # tools and dependencies
mise tasks                         # list tasks
mise run ci                        # lint, race tests, security, build
```

| Task          | What it runs                                                              |
| ------------- | ------------------------------------------------------------------------- |
| `lint`        | `go vet`, golangci-lint (incl. gosec, revive, gocritic rules), SHA-pinned actions check (`scripts/checkpins`, parses the workflow YAML) |
| `fix`         | golangci-lint auto-fixes and formatting                                   |
| `test`        | `go test -race` with coverage                                             |
| `test:fuzz`   | Go fuzz targets (`FUZZTIME`, default 30s)                                 |
| `security`    | gosec, govulncheck                                                        |
| `build`       | `./bin/lazygh` for this platform                                          |
| `build:all`   | Cross-compiled binaries in `./dist`                                       |
| `run`         | Build and start the app                                                   |

Without mise, run the commands in `mise.toml` directly. Go is 1.27.5; `GOTOOLCHAIN=go1.27.5`
downloads that toolchain through the Go module proxy.

## CI

`.github/workflows/ci.yml`: lint, race tests on Linux/macOS/Windows plus fuzzing, security (gosec
SARIF, govulncheck) and cross-compiled builds. `codeql.yml` scans Go and workflows.
`copilot-setup-steps.yml` prepares the Copilot coding agent.

## AI agents

- `AGENTS.md` (and `CLAUDE.md`, `GEMINI.md`, `.github/copilot-instructions.md`): repo-wide rules.
- `.github/agents/*.agent.md`: system design, security, TUI/UX, code quality, testing and docs
  specialists.
- `.github/skills/*/SKILL.md` (linked into `.claude/skills` and `.codex/skills`): verify-changes,
  work-on-requirement, security-review, add-resource-view.

## Working on an item

Follow the `work-on-requirement` skill: pick the highest-priority open requirement, implement it
with tests, `mise run ci`, update the requirement status, commit with the requirement ID, push to
`mvp`.
