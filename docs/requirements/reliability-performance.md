# Reliability and performance

## Functional requirements

| ID         | Requirement                                                                                 | Priority | Status |
| ---------- | ------------------------------------------------------------------------------------------- | -------- | ------ |
| REL-FR-01  | Every API call has a timeout and a cancellable context.                                     | P0       | Done   |
| REL-FR-02  | API errors show in the footer; the app never crashes on a failed request.                   | P0       | Done   |
| REL-FR-03  | Header shows remaining API quota from `X-RateLimit-Remaining`.                              | P0       | Done   |
| REL-FR-04  | Back off and pause polling when the rate limit is low or a secondary limit is hit.          | P1       | Todo   |
| REL-FR-05  | A failed refresh keeps the loaded list (inbox, PRs, runs, jobs) and reports the error in the footer; a failed review load offers `R` to retry. | P0 | Done |

## Non-functional requirements

| ID          | Requirement                                                                     | Priority | Status |
| ----------- | ------------------------------------------------------------------------------- | -------- | ------ |
| PERF-NFR-01 | First frame within 300 ms; data loads asynchronously.                           | P1       | Partial (async loading; not measured) |
| PERF-NFR-02 | Local SQLite cache for lists and drafts; instant start with stale-while-revalidate. | P1   | Todo   |
| PERF-NFR-03 | Diffs over 5,000 lines render virtualised without lag.                          | P1       | Todo   |
| PERF-NFR-04 | Patch parsing reads only up to the row cap, and building a suggestion is linear in the line length. | P0       | Done   |
