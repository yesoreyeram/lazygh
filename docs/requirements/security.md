# Security

lazygh holds a token with `repo` scope and renders untrusted text (titles, bodies, diffs,
comments) in the user's terminal. Security requirements take priority over features.

## Threats

- Token leakage through logs, errors, crash output or files.
- Terminal escape injection: a PR title or diff line that moves the cursor, rewrites the screen,
  sets the window title, or writes hyperlinks or clipboard sequences (OSC 8/52).
- Host confusion: sending the token to a host taken from an API payload, or to a storage host
  that a redirect points at (go-gh authenticates every subdomain of the configured host).
- Deceptive text: Unicode bidirectional controls and invisible characters that make a diff read
  differently from the code it changes (Trojan Source, CVE-2021-42574).
- Supply chain: compromised dependencies or actions.

## Functional requirements

| ID         | Requirement                                                                                   | Priority | Status |
| ---------- | --------------------------------------------------------------------------------------------- | -------- | ------ |
| SEC-FR-01  | Strip ANSI, OSC, C0 and C1 control sequences from every remote string before rendering.      | P0       | Done   |
| SEC-FR-02  | Tokens never appear in logs, errors or output (AUTH-NFR-01).                                  | P0       | Done   |
| SEC-FR-03  | The API host comes only from flags, env or gh config; URLs in payloads are display-only.      | P0       | Done   |
| SEC-FR-04  | Rendered patches are capped (lines per file) to bound memory and render time.                 | P0       | Done   |
| SEC-FR-05  | Missing scopes degrade features with a clear message instead of failing (AUTH-FR-04).         | P0       | Done   |
| SEC-FR-06  | Repository names typed by the user or read from payloads are validated (`owner/name`, GitHub name characters, no `.`/`..`) before they reach an API path. | P0 | Done |
| SEC-FR-07  | Request logging is never written under the TUI: go-gh's `GH_DEBUG` logging (headers and bodies) is ignored. | P0 | Done |
| SEC-FR-08  | Configured hosts (`--host`, `GH_HOST`, gh's default) are validated: http(s) scheme, DNS name or IPv4 and optional port only; userinfo, query, fragment and backslash are rejected, and an invalid value is an error, never a fall-through. | P0 | Done |
| SEC-FR-09  | Job log downloads follow GitHub's redirect to log storage only over https (at most two hops) with new requests that carry no credentials, so no storage host, a subdomain of the configured host included, sees the token; at most the last 4 MiB is kept in memory. | P1 | Done |
| SEC-FR-10  | Unicode bidirectional controls and invisible format characters in remote text (U+061C, U+200B, U+200E/F, U+202A–U+202E, U+2060–U+2064, U+2066–U+2069, U+FEFF) are shown as a visible `<U+202E>` marker; line and paragraph separators become spaces. | P1 | Done |
| SEC-FR-11  | 8-bit C1 introducers (CSI U+009B, OSC U+009D, DCS U+0090, SOS U+0098, PM U+009E, APC U+009F), UTF-8 encoded or as raw bytes, are removed with their whole sequence like the ESC forms; control strings end at BEL, ESC `\` or ST (U+009C). | P0 | Done |
| SEC-FR-12  | Diff lines and suggestion prefills render control bytes visibly (for example `␛]0;` as a marker) instead of removing escape sequences, so a control string in source can neither hide its payload nor swallow the rest of the line from the reviewer; a suggestion on a line holding control or hidden characters is refused with a note, since it couldn't keep them unchanged. | P1 | Done |
| SEC-FR-13  | API requests follow redirects only on the origin (scheme, host and port) of the first request, at most five times; a redirect from https to http, to a subdomain or to another host or port is refused, because go-gh adds the token to every request for the host and its subdomains over any scheme. | P1 | Done (#29) |
| SEC-FR-14  | An API response body over 32 MiB fails with an error instead of being read into memory: a larger declared `Content-Length` is refused before the body is read and a streamed body is cut off at the limit. Job logs keep their own tail limit (SEC-FR-09). | P1 | Done (#29) |
| SEC-FR-15  | Patches keep their original bytes through JSON decoding: go-gh's response sanitizer must not turn escaped control bytes into printable caret notation before SEC-FR-12 renders them. Only the changed-files answer is decoded verbatim; every other answer stays sanitized by go-gh. | P1 | Done (#29) |
| SEC-FR-16  | An error answer to a job log download (from the API or from log storage) over 1 MiB fails with an error instead of being read into memory: go-gh reads a whole error body to find its message, and the log client is outside SEC-FR-14's cap. Successful logs keep their tail limit (SEC-FR-09). | P1 | Done (#30) |
| SEC-FR-17  | The patch text kept for one pull request is bounded to 64 MiB in total (SEC-FR-14 caps each page, but up to 30 pages are kept). Files past the budget keep their names and line counts, and the review says their diff passed lazygh's limit instead of blaming GitHub. | P1 | Done (#31) |

## Non-functional requirements

| ID          | Requirement                                                                         | Priority | Status |
| ----------- | ----------------------------------------------------------------------------------- | -------- | ------ |
| SEC-NFR-01  | gosec, govulncheck and CodeQL (Go and Actions) run in CI.                           | P0       | Done   |
| SEC-NFR-02  | Dependencies pinned in `go.sum`; Dependabot with a 5-day cooldown; actions updated by Dependabot (pinned by SHA, SEC-NFR-06). | P0 | Done |
| SEC-NFR-03  | `SECURITY.md` with a disclosure process.                                            | P0       | Done   |
| SEC-NFR-04  | Fuzz targets for the patch parser and the sanitizer.                                | P0       | Done   |
| SEC-NFR-05  | Release artifacts ship with checksums and build provenance attestations.            | P1       | Todo   |
| SEC-NFR-06  | Pin third-party actions by commit SHA with a version comment; `mise run lint` fails on an unpinned action. | P1 | Done |
