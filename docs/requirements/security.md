# Security

lazygh holds a token with `repo` scope and renders untrusted text (titles, bodies, diffs,
comments) in the user's terminal. Security requirements take priority over features.

## Threats

- Token leakage through logs, errors, crash output or files.
- Terminal escape injection: a PR title or diff line that moves the cursor, rewrites the screen,
  sets the window title, or writes hyperlinks or clipboard sequences (OSC 8/52).
- Host confusion: sending the token to a host taken from an API payload.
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
| SEC-FR-09  | Job log downloads follow GitHub's redirect to log storage only over https (at most two hops), never send the token to the storage host, and keep at most the last 4 MiB in memory. | P1 | Done |

## Non-functional requirements

| ID          | Requirement                                                                         | Priority | Status |
| ----------- | ----------------------------------------------------------------------------------- | -------- | ------ |
| SEC-NFR-01  | gosec, govulncheck and CodeQL (Go and Actions) run in CI.                           | P0       | Done   |
| SEC-NFR-02  | Dependencies pinned in `go.sum`; Dependabot with a 5-day cooldown; actions pinned by major. | P0 | Done |
| SEC-NFR-03  | `SECURITY.md` with a disclosure process.                                            | P0       | Done   |
| SEC-NFR-04  | Fuzz targets for the patch parser and the sanitizer.                                | P0       | Done   |
| SEC-NFR-05  | Release artifacts ship with checksums and build provenance attestations.            | P1       | Todo   |
| SEC-NFR-06  | Pin third-party actions by commit SHA.                                              | P1       | Todo   |
