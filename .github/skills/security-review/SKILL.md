---
name: security-review
description: Review a change or the codebase for token leakage, host confusion, terminal escape injection and supply-chain issues, and fix what is found. Use before merging changes to auth, the GitHub client, rendering or dependencies.
---

# Security review

1. Scope: `git diff origin/main...HEAD` or the files named.
2. Run `mise run security` and `golangci-lint run ./...` (includes gosec rules).
3. Walk the checklist in `.github/agents/security-architect.agent.md` (tokens, host confusion,
   terminal injection, least privilege, limits, supply chain).
4. Grep for risky patterns: `fmt.Print.*[Tt]oken`, `%v` / `%+v` on structs holding tokens,
   `os.WriteFile` near auth code, rendering of `Title`/`Body`/`Patch` without `theme.Sanitize`.
5. For each finding: severity, file:line, how it is exploited, fix. Fix with a regression test.
6. Update `docs/requirements/security.md` statuses and add IDs for new controls.
7. Never paste real tokens into code, tests, logs, issues or PRs.
