# Architecture

```
cmd/lazygh            flags → auth.Resolve → github.NewREST → ui.New → tea.Program
   │
internal/ui           Bubble Tea models (app shell, inbox, prs, review, submit, runs, jobs, log, help)
   │  tea.Cmd → typed messages; Update never does I/O
internal/review       pending review: draft comments keyed by file/line/side, verdict, body
internal/diff         unified patch → rows with old/new line numbers and commentable side
internal/joblog       Actions job log → lines with timestamp and kind (error, warning, group…)
   │
internal/github       Client interface (consumer-facing) · REST implementation (go-gh) · Fake
   │  rate-limit and scope headers captured by a RoundTripper
internal/auth         token resolution and the redacting Token type
```

## Key decisions

- **GitHub APIs through go-gh, not the gh binary.** One process, shared HTTP client, typed
  responses, control over headers and caching. go-gh also gives gh's auth and host config.
- **Local drafts, one submit.** Comments are kept in `review.Draft` and sent in a single
  `POST /repos/{o}/{r}/pulls/{n}/reviews` with `commit_id`, `event`, `body` and `comments[]`
  (`path`, `line`, `side`). Nothing reaches GitHub before submit, so a network drop can't leave a
  half-sent review.
  The head SHA is fetched again after the files; if a push moved it, the load restarts (up to
  three times), so `commit_id` is always the commit whose diff was shown.
- **Commentable lines come from the parser.** `diff.Parse` marks hunk headers and
  "no newline" markers as non-commentable, maps added lines to `RIGHT`/new line numbers, removed
  lines to `LEFT`/old line numbers and context lines to `RIGHT`.
- **Missing scopes degrade, they don't fail.** `REST.do` turns a 403/404 whose
  `X-Accepted-OAuth-Scopes` the token lacks into a `github.ScopeError`; the inbox, PR lists and
  review show the scope and the `gh auth refresh -s …` command instead of a raw API error, a
  refused submit keeps the draft, and the PR list notes "public repos only" without `repo`.
  A 403 with `X-GitHub-SSO: required` becomes a `github.SSOError` whose link is rebuilt from
  validated parts (`https://<host>/orgs/<org>/sso`) and only displayed, never requested; a 403 on
  the notifications endpoints without `X-OAuth-Scopes` becomes a `github.ClassicTokenError`.
  `Client.TokenKind` reads the token kind from successful responses (AUTH-FR-07, AUTH-FR-08).
- **No request logging.** go-gh's `GH_DEBUG` logging is disabled (`LogIgnoreEnv`): it would print
  request headers, the token included, underneath the TUI.
- **Sanitise at the edge of rendering.** Every remote string passes through `theme.Sanitize`
  before it is styled. Source under review (diff rows) uses `theme.SanitizeSource` instead, which
  shows each control character as a marker (`␛`, `<U+009D>`) and keeps the bytes after it, so an
  escape sequence can't hide code; suggestions are only prefilled from lines that
  `theme.SanitizesCleanly` (SEC-FR-12).
- **Patches arrive verbatim.** go-gh sanitizes every JSON answer before decoding, turning escaped
  control bytes into caret notation (`^[`), which would alter source under review before
  SEC-FR-12 shows it. `PullRequestFiles` marks its requests with `withVerbatimJSON`, and the
  `verbatimJSON` transport beneath go-gh relabels their successful answers so the sanitizer passes
  them through; error answers and every other endpoint keep go-gh's sanitizing (SEC-FR-15). Only
  a caller that renders every decoded string through `theme` may opt in.
- **Job logs: redirects without credentials.** `GET …/actions/jobs/{id}/logs` answers with a
  redirect to short-lived log storage. go-gh adds the token to every request for the configured
  host *and its subdomains*, so the log client's transport (`storageRedirects`) follows the
  redirect itself with a new request that carries no header of the API request, only over https
  and for at most two hops. The body is read with a bounded tail buffer (4 MiB): failures are at
  the end of a log.
- **Job logs: capped error bodies.** The log client is outside the 32 MiB API cap because logs
  are read through a tail-keeping reader. Its non-2xx answers, from the API or log storage, are
  capped at 1 MiB, since go-gh reads a whole error body to find its message (SEC-FR-16).
- **API redirects stay on the origin; bodies are capped.** The API client's `CheckRedirect`
  (`sameOriginRedirects`) follows a redirect only when scheme, host and port match the first
  request, so neither an https→http downgrade nor a subdomain receives the token (SEC-FR-13).
  Its transport (`limitedBodies`) refuses a body over `MaxResponseBytes` (32 MiB), checked
  against `Content-Length` before reading and while streaming, because go-gh reads whole bodies
  before decoding (SEC-FR-14).
- **Following a running log polls, bounded.** While a job runs, the log screen fetches the job
  and then its log every 10 s through a `tea.Tick` tagged with the visit and a poll generation,
  so stale ticks and replies are dropped and only one chain runs; the app drops ticks once the
  log screen is left. A 404 for a running job means GitHub hasn't published the log yet. Logs
  are parsed inside the load command and capped at `joblog.MaxLines`.
- **Every refresh has a generation.** The runs list, the jobs screen and the log number their requests; a reply
  to a superseded request is dropped, and a manual `R` also cancels the waiting poll tick. A
  PR's runs poll every 15 s while one is queued or in progress, only while the list is on
  screen; returning from a run's jobs refreshes once. A log 404 for a job that was running when
  the request started is "not published yet" even if the job completed meanwhile, so one more
  check runs before it is reported.
- **Filters are views, not fetches.** `/` (TUI-FR-05) is edited in the app's footer and pushed
  to the screen's `setFilter`; each list model keeps every row it loaded (`all`) and derives the
  shown rows (`items`) from it, so loads, polls and actions update `all` and re-apply the filter,
  and decisions about the whole list (is a run still live, how many failed) look at `all`.
  Matching runs on sanitised, lower-cased text, so escape sequences can't make a row match.
- **Bodiless answers aren't decoded.** Requests without a response target (re-runs answer
  `201` with no body, mark-read `205`) only drain the body; go-gh would fail to decode it.
- **Switching hosts restarts the program.** `:ctx` (AUTH-FR-06) resolves the chosen host's token
  in a `tea.Cmd` (gh's config and the keyring are I/O), then the app quits with `App.Next()` set
  and `main` starts a fresh program on the new client. Nothing survives the switch, so a reply
  from the previous host can never land in the new session. `auth.Resolver.ResolveSwitch` uses
  `LAZYGH_TOKEN` only for the start host; other hosts get gh's per-host token or an error.
  Hosts from gh's config pass `auth.ParseHost`, and invalid entries are dropped.
- **Hidden characters are made visible.** `theme.Sanitize` also replaces bidirectional controls
  and invisible format characters with `<U+XXXX>` markers, so a diff can't reorder or hide code.
