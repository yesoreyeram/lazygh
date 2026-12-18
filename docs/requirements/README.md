# Requirements

Functional (FR) and non-functional (NFR) requirements for lazygh, split by area. Each requirement
has a stable ID, a priority and a status. GitHub epics link back to these IDs, and commits and pull
requests reference the IDs they implement.

**Goal.** Inbox zero to merged without leaving the terminal, across every repository you touch:
triage notifications, review pull requests line by line, approve or request changes, and unblock
your own PRs, all from one keyboard-first TUI.

| Area                          | Document                                                   | Epic label         |
| ----------------------------- | ---------------------------------------------------------- | ------------------ |
| Authentication and contexts   | [auth.md](auth.md)                                         | `area/auth`        |
| Notifications inbox           | [inbox.md](inbox.md)                                       | `area/inbox`       |
| Pull request lists            | [pull-requests.md](pull-requests.md)                       | `area/prs`         |
| Diff review                   | [review.md](review.md)                                     | `area/review`      |
| Actions runs and logs         | [actions.md](actions.md)                                   | `area/actions`     |
| Terminal UI and UX            | [tui-ux.md](tui-ux.md)                                     | `area/tui`         |
| Security                      | [security.md](security.md)                                 | `area/security`    |
| Reliability and performance   | [reliability-performance.md](reliability-performance.md)   | `area/reliability` |
| Testability and quality       | [testability.md](testability.md)                           | `area/testing`     |
| Build, CI and release         | [ci-release.md](ci-release.md)                             | `area/ci`          |

## Conventions

- **Priority:** `P0` is in the MVP, `P1` expected for v1.0, `P2` later.
- **Status:** `Done`, `Partial`, `Todo`.
- **Order of work:** red CI first; P0 for auth, inbox, prs, review, security and tui; then
  actions; then P1 everywhere.
- **Principles:** security first; clean, readable code; keyboard-first k9s-style UX; GitHub APIs
  through go-gh, never by parsing `gh` output; every behaviour change ships with tests.
