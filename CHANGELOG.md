# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [Unreleased]

### Added

- Notifications inbox grouped by reason, with mark done, mark read and open in browser.
- Pull request lists: review requested and authored by you.
- Diff review with line comments, suggestions and a submit dialog (approve, request changes,
  comment) that sends all drafts as one review.
- Token resolution from `LAZYGH_TOKEN`, `GH_TOKEN`/`GITHUB_TOKEN` and the GitHub CLI login.
- A token without a needed scope no longer breaks a screen: the inbox, PR lists and review say
  which scope is missing and the `gh auth refresh -s …` command to add it, a refused review keeps
  its draft, and the PR list notes when only public repositories can be shown (SEC-FR-05).
- `:runs` lists GitHub Actions workflow runs for the selected pull request's head commit, the
  selected notification's repository, or `:runs owner/repo`, with state shown as glyph and word
  (ACT-FR-01).
- `enter` on a workflow run shows its jobs and steps with state and duration; the cursor starts on
  the failed step, `f`/`F` jump between failures and `o` opens the job at that step (ACT-FR-02).
- Repo standards: mise tasks, golangci-lint, CI, CodeQL, Dependabot, agent instructions,
  requirement docs.

### Fixed

- The missing-scope warning no longer asks for `notifications` when the token has `repo`, which
  the notifications API also accepts.
