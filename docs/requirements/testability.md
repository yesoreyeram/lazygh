# Testability and quality

| ID          | Requirement                                                                                    | Priority | Status |
| ----------- | ---------------------------------------------------------------------------------------------- | -------- | ------ |
| TEST-NFR-01 | `go test -race` on Linux, macOS and Windows in CI.                                             | P0       | Done   |
| TEST-NFR-02 | GitHub client contract tests against `httptest` servers (method, path, query, body).           | P0       | Done   |
| TEST-NFR-03 | UI models tested through `Update`/`View` with `github.Fake`; no terminal, no network.          | P0       | Done   |
| TEST-NFR-04 | Fuzz targets for parsers run in CI.                                                            | P0       | Done   |
| TEST-NFR-05 | golangci-lint (incl. gosec, revive, gocritic) passes with zero issues.                         | P0       | Done   |
| TEST-NFR-06 | Golden-file snapshots of screens at fixed sizes.                                               | P1       | Todo   |
| TEST-NFR-07 | Coverage ≥ 80% for non-UI packages, reported on PRs.                                           | P1       | Partial (coverage artifact; no gate) |
