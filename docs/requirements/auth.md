# Authentication and contexts

lazygh reuses existing credentials before asking the user to sign in. The notifications API only
accepts classic-scope tokens (classic PATs or OAuth app tokens such as gh's), not fine-grained PATs
or GitHub App tokens.

## Functional requirements

| ID          | Requirement                                                                                                                   | Priority | Status |
| ----------- | ----------------------------------------------------------------------------------------------------------------------------- | -------- | ------ |
| AUTH-FR-01  | Resolve a token per host in order: `LAZYGH_TOKEN`, then go-gh (`GH_TOKEN`/`GITHUB_TOKEN`, `GH_ENTERPRISE_TOKEN`, gh config, keyring). No token flag (it would leak into shell history). | P0 | Done |
| AUTH-FR-02  | `--host` flag and `GH_HOST` select github.com or a GitHub Enterprise Server host.                                             | P0       | Done   |
| AUTH-FR-03  | Validate the token on start (`GET /user`), show the login in the header, and fail with an actionable message.                 | P0       | Done   |
| AUTH-FR-04  | Read granted scopes (`X-OAuth-Scopes`) and warn when `repo`, `read:org` or `notifications` is missing.                       | P0       | Done   |
| AUTH-FR-05  | OAuth device flow login inside the TUI when no token is found.                                                                | P1       | Todo   |
| AUTH-FR-06  | `:ctx` view to switch between hosts; `LAZYGH_TOKEN` is never sent to a host other than the one lazygh started on.           | P1       | Done (#33) |
| AUTH-FR-07  | Detect SAML SSO enforcement (`X-GitHub-SSO`) and show the authorization link.                                                 | P1       | Done (#28) |
| AUTH-FR-08  | Detect fine-grained PATs and GitHub App tokens (no `X-OAuth-Scopes` header) and explain that the inbox needs a classic token. | P1       | Done (#28) |
| AUTH-FR-09  | `o` on an SSO refusal opens the validated authorization link in the browser (long links are cut off at 80 columns).           | P2       | Todo   |
| AUTH-FR-10  | Note in PR lists when results are hidden by SAML SSO (`X-GitHub-SSO: partial-results`).                                       | P1       | Todo   |
| AUTH-FR-11  | `:ctx` also switches between several gh accounts logged in to one host.                                                       | P2       | Todo   |

## Non-functional requirements

| ID          | Requirement                                                                                    | Priority | Status |
| ----------- | ---------------------------------------------------------------------------------------------- | -------- | ------ |
| AUTH-NFR-01 | Tokens are held in a type whose `String`, `GoString` and `Format` redact the value.           | P0       | Done   |
| AUTH-NFR-02 | Tokens obtained by lazygh (device flow) are stored only in the OS keyring.                     | P1       | Todo   |
