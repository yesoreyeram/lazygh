# Build, CI and release

| ID         | Requirement                                                                                   | Priority | Status |
| ---------- | --------------------------------------------------------------------------------------------- | -------- | ------ |
| CI-FR-01   | CI on push to `main`/`mvp` and on PRs: lint, race tests (3 OSes), fuzz, security, build.      | P0       | Done   |
| CI-FR-02   | CodeQL for Go and GitHub Actions, weekly and on every push.                                   | P0       | Done   |
| CI-FR-03   | Cross-compiled binaries (linux, darwin, windows × amd64, arm64) uploaded as artifacts.        | P0       | Done   |
| CI-FR-04   | `mise` pins every tool; CI and developers run the same tasks.                                 | P0       | Done   |
| CI-FR-05   | Tagged releases with GoReleaser: archives, checksums, changelog.                              | P1       | Todo   |
| CI-FR-06   | Installable as a gh extension (`gh extension install yesoreyeram/lazygh`).                    | P1       | Todo   |
| CI-FR-07   | Homebrew tap and `go install` instructions.                                                   | P2       | Todo   |
