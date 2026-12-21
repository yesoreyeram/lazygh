# lazygh

A k9s-style terminal UI for day-to-day GitHub work: triage notifications, work through your review
queue, review pull requests line by line, and approve or request changes without leaving the
terminal.

> Status: MVP on the `mvp` branch. Expect breaking changes.

## Install

```bash
go install github.com/yesoreyeram/lazygh/cmd/lazygh@mvp
```

Or build from source with [mise](https://mise.jdx.dev): `mise install && mise run build`.

## Sign in

lazygh reuses your existing credentials, in this order:

1. `LAZYGH_TOKEN`
2. `GH_TOKEN` / `GITHUB_TOKEN` (`GH_ENTERPRISE_TOKEN` for Enterprise Server)
3. The GitHub CLI's stored login (`gh auth login`)

The token needs the `repo`, `read:org` and `notifications` scopes. Fine-grained tokens can't read
notifications, so use `gh auth login` or a classic token. For GitHub Enterprise Server pass
`--host ghe.example.com` (or set `GH_HOST`), or switch hosts inside lazygh with `:ctx`.
`LAZYGH_TOKEN` is only used for the host lazygh starts on; other hosts use gh's login for them.

## Screens and keys

| Screen            | Open with             | Keys                                                                 |
| ----------------- | --------------------- | -------------------------------------------------------------------- |
| Notifications     | `:inbox` (start)      | `enter` review · `d` done · `r` read · `o` browser · `R` refresh     |
| Pull requests     | `:prs`                | `tab` review-requested / authored · `enter` review · `o` browser     |
| Diff review       | `enter` on a PR       | `j/k` line · `]`/`[` file · `c` comment · `s` suggest · `v` select lines (then `c`/`s` on the range) · `x` delete draft · `S` submit · `ctrl+s` saves a comment · `tab` in a comment inserts a tab (shown as `⇥`) |
| Submit review     | `S` in review         | `tab` cycle approve / request changes / comment · type a summary · `ctrl+s` send |
| Workflow runs     | `:runs` or `:runs owner/repo` | runs of the selected PR's head commit (or the repository) · `enter` jobs · `r` re-run (asks: failed or all jobs) · `o` browser · `R` refresh · `esc` back |
| Jobs and steps    | `enter` on a run              | jobs with their steps, state and duration · cursor starts on the failed step · `f`/`F` next/previous failure · `r` re-run the run or the selected job (asks first) · `enter` log · `o` browser at the step · `R` refresh · `esc` runs |
| Contexts          | `:ctx` or `:ctx host`         | the hosts gh is logged in to, the current one marked `● current` · `enter` switches lazygh to the host (every screen starts over; a pending review blocks it) · `R` refresh · `esc` back |
| Job log           | `enter` on a job or step      | the job's log, opened at the step's first error · a running job's log refreshes every 10 s and stays at its end (`G` resumes following) · errors `✗`, warnings `!`, groups `▸`, commands `$` · `n`/`N` next/previous error · `g`/`G` top/end · `o` browser · `R` refresh · `esc` jobs |

Everywhere: `:` command bar · `?` help · `esc` back · `q` or `:q` quit (both ask you to submit or
discard a pending review first; `:q!` quits anyway) · `ctrl+c` exit.

Lists (inbox, pull requests, runs, jobs): `/` filters as you type — every word must appear in a
row, case ignored · `enter` keeps the filter · `esc` clears it (a filtered list clears before it
goes back).

## Development

See [docs/development.md](docs/development.md), [docs/architecture.md](docs/architecture.md) and
[docs/requirements](docs/requirements/README.md). Contributors and coding agents start with
[AGENTS.md](AGENTS.md).
