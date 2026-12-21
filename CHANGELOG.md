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
- `enter` on a job or step shows its log, opened at the step's first error, with errors,
  warnings, groups and commands marked by glyph and colour; `n`/`N` jump between errors
  (ACT-FR-03). Only the last 4 MiB of a very long log is kept, and the token never leaves the
  GitHub host when the log is fetched from storage (SEC-FR-09).
- `r` on a completed workflow run re-runs its failed jobs or all of its jobs; on the jobs screen
  it can also re-run just the selected job. A `CONFIRM` prompt asks first, `esc` cancels, a run
  that is still in progress is refused with a note, and the lists reload afterwards (ACT-FR-04).
- A running job's log follows the job: it refreshes every 10 s and stays at its end, the title
  says `● live, following` or `paused: G follows` once you scroll away, a log GitHub hasn't
  published yet shows a waiting note, and polling stops when the job completes (with a
  `job completed: …` note) or the log is left (ACT-FR-07).
- The runs of a pull request's head commit refresh every 15 s while any run is queued or in
  progress: the title says `● live, refreshing every 15s`, an `all runs completed` note (with
  the number that failed) appears when the last one finishes, and refreshing pauses while a
  run's jobs are open and catches up on return (ACT-FR-05, ACT-NFR-04, #25).
- `/` filters the inbox, the pull request lists, workflow runs and jobs as you type: every word
  must appear in a row (repository, number, title, author, reason, workflow, branch, state, job
  or step name), case ignored. `enter` keeps the filter, `esc` clears it, and the panel title
  shows how many rows match; refreshes keep the filter and every action works on the filtered
  rows (TUI-FR-05, #26).
- Repo standards: mise tasks, golangci-lint, CI, CodeQL, Dependabot, agent instructions,
  requirement docs.
- An organization that enforces SAML SSO no longer shows a raw 403: the screen says the token
  isn't authorized for it and shows the organization's authorization link, kept only when it is
  an `https://<host>/orgs/<org>/sso` page on the configured host (AUTH-FR-07).
- Fine-grained PATs and GitHub App tokens are detected (no `X-OAuth-Scopes`): the footer warns at
  sign-in and the inbox explains that notifications need a classic token (AUTH-FR-08).
- Multi-line comments: `v` in a review starts selecting lines (marked `┃`, footer `SELECT`),
  `j`/`k` extend the selection, `c` comments on the whole range and `s` suggests a replacement
  for every new line in it. The range stays inside one hunk and may run from removed to new
  lines; the draft's preview names its lines, and `esc` cancels the selection (REV-FR-06, #32).

- `:ctx` lists the hosts the GitHub CLI is logged in to and switches lazygh to the chosen one;
  `:ctx host` switches directly. `LAZYGH_TOKEN` is never sent to a host other than the one
  lazygh started on, and a pending review blocks the switch (AUTH-FR-06).

### Fixed

- A delayed close from a review you already left can no longer close a review opened since
  then and lose its draft (REV-NFR-08, #32).
- A very large pull request no longer holds more than 64 MiB of diff text: files past that limit
  keep their names and line counts, and the review says their diff passed lazygh's limit
  (SEC-FR-17, #31).
- `:q`, `:quit` and `:exit` now ask you to submit or discard a pending review, as `q` does;
  `:q!` quits anyway (REV-NFR-07, #31).
- Leaving a review while it loads and opening it again no longer lets the first load replace the
  new draft, and a double `enter` no longer traps you in the review (REV-NFR-08, #31).

- API requests no longer follow a redirect that leaves the GitHub API origin: a redirect from
  https to http, to a subdomain or to another host or port is refused, so the token can't be sent
  there (SEC-FR-13).
- An API response larger than 32 MiB fails with an error instead of exhausting memory
  (SEC-FR-14).
- A job log download that fails with an error body over 1 MiB now fails cleanly instead of
  reading the whole body into memory (SEC-FR-16, #30).
- Long status and error messages are no longer cut off in the footer at 80 columns; the
  breadcrumb gives way instead (TUI-NFR-06).
- Leaving a review with an unsent summary now asks first, as it does for pending comments
  (REV-NFR-07).
- Escape sequences in diff lines are shown instead of removed: `␛]0;evil()␇` appears as text,
  so a control string in a pull request can no longer hide its payload or the rest of its line
  from the reviewer. A suggestion on such a line is refused with a note (use `c` to comment)
  rather than silently dropping bytes the reviewer never saw (SEC-FR-12, #27).
- Diffs show the bytes the pull request actually holds: escaped control characters in a patch
  were turned into caret notation (`^[`) while the files were downloaded, so `␛` markers could
  never appear and a suggestion could be offered on altered source. Only the changed-files answer
  is decoded verbatim; every other answer is still sanitized on arrival (SEC-FR-15, #29).
- Pressing `R` on a run's jobs while an earlier request is still loading no longer lets the
  slower reply put stale jobs back (ACT-FR-02).
- The SHA-pinning check parses the workflow YAML instead of matching lines, so quoted or escaped
  `uses` keys, flow mappings, aliases, merge keys and complex keys can no longer hide an
  unpinned action (SEC-NFR-06).
- An invalid `--host`, `GH_HOST` or gh default host is refused without repeating its value,
  so credentials typed into it (`user:token@host`, `?access_token=…`) aren't printed (SEC-FR-08).
- Refreshing a pull request list twice, or right after submitting a review, no longer lets the
  older search answer put back a pull request the newer one dropped (PR-FR-01).
- With a jobs filter that hides a failed job's failing step, `f`/`F` stop on the failed job
  instead of reporting that nothing failed (TUI-FR-05).
- Marking a notification done or read while the inbox is refreshing no longer lets the
  refresh's older answer bring the thread back or mark it unread again (INBOX-FR-02).
- A job that completes before GitHub publishes its log no longer leaves the log screen claiming
  the job is running and checking every 10 s: it says the job completed, checks once more and
  then shows an error with `R` to retry (ACT-FR-07, #25).
- Pressing `R` while a log is loading no longer lets an older reply replace newer output or
  turn a completed job back into a running one (ACT-NFR-03, #25).
- Escape sequences that start with an 8-bit C1 code (for example U+009B instead of `ESC [`, or
  an OSC that starts with U+009D and ends with U+009C) are removed whole from remote text, so
  their parameters no longer appear as stray text such as `31m` (SEC-FR-11, #24).
- A step's log opens at that step's first error, not a later step's.
- Progress lines that redraw with carriage returns keep their timestamp, so steps are found in
  the log again.
- Job logs are parsed outside the UI loop and capped at 50,000 lines, so a huge log no longer
  freezes input or exhausts memory (ACT-NFR-02).
- After a failed first load of a run's jobs, `R` puts the cursor on the failed step again.
- Job logs stored on a subdomain of the GitHub host (for example `logs.ghe.example.com`) are
  fetched without the token: the storage redirect is followed with a request that carries no
  credentials (SEC-FR-09, #22).
- Re-running a workflow run or job no longer reports `unexpected end of JSON input` after GitHub
  has started it; the lists reload as intended (ACT-FR-04, #22).
- Bidirectional controls and invisible characters in titles, file names, diffs, comments and
  logs are shown as `<U+202E>`-style markers, so a pull request can't hide or reorder code on
  screen (Trojan Source, SEC-FR-10, #22).
- Lists (inbox, pull requests, runs, jobs) keep their scroll position: after scrolling down,
  `k` moves the selection up inside the visible rows instead of scrolling the list, scrolling up
  onto a group's first notification shows the group header, and `ctrl+d`/`ctrl+u` move by half
  the visible height (TUI-NFR-05, #20).
- A comment or suggestion that contains a literal `⇥` is saved as written instead of turning
  that character into a tab (REV-NFR-06, #18).

- Suggestions on tab-indented lines (Makefiles, Go) keep their tabs: the editor shows a tab as
  `⇥`, `tab` inserts one, and the suggestion is sent with real tabs (REV-NFR-06).
- Pasting into a comment, the review summary or the `:` command bar works; the text used to be
  dropped. Text areas now follow the terminal size, and the review's file list scrolls to the
  selected file (TUI-NFR-04).
- Very large patches and long backtick runs no longer cost time and memory beyond the row cap
  (PERF-NFR-04).
- `--host`, `GH_HOST` and gh's default host are validated before the token is used: a value such
  as `github.com@attacker.example` (userinfo), a query, a fragment or a non-http(s) scheme is
  refused with an error instead of reaching the API client (SEC-FR-08).
- `GH_DEBUG` no longer makes the API client print request logs, headers included, under the TUI
  (SEC-FR-07).
- `o` on discussion, release, CI and commit notifications opens the right page instead of a
  non-existent issue (INBOX-FR-07).
- A failed `R` refresh (inbox, pull requests, runs, jobs) keeps the list on screen and says what failed in the footer; a review that
  failed to load can be retried with `R` (REL-FR-05).
- A push while a pull request loads no longer pins the review to a commit whose diff wasn't shown
  (REV-NFR-05).
- A suggestion pre-filled from a patch line strips terminal escape sequences before it reaches
  the editor (SEC-FR-01).
- The missing-scope warning no longer asks for `notifications` when the token has `repo`, which
  the notifications API also accepts.
