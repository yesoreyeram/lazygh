# Actions runs and logs

## Functional requirements

| ID         | Requirement                                                                          | Priority | Status |
| ---------- | ------------------------------------------------------------------------------------ | -------- | ------ |
| ACT-FR-01  | `:runs` lists workflow runs for a repository or a PR's head commit.                  | P1       | Done   |
| ACT-FR-02  | Jobs and steps with status and duration; jump to the failed step.                    | P1       | Done   |
| ACT-FR-03  | Logs with error highlighting and `n` for next error; opens at the selected step.     | P1       | Done   |
| ACT-FR-04  | Re-run failed jobs or the whole run.                                                 | P1       | Done   |
| ACT-FR-05  | Runs of a PR's head commit refresh while any run is queued or in progress.           | P1       | Done   |
| ACT-FR-06  | Filter runs by workflow, branch and status (`/` and `:runs` arguments).              | P2       | Partial (`/` filters by workflow, branch, state; `:runs` arguments todo) |
| ACT-FR-07  | Follow a running job's log: refresh while the job runs and stay at the end.          | P1       | Done   |
| ACT-FR-08  | Collapse and expand `##[group]` sections of a log.                                   | P2       | Todo   |

## Non-functional requirements

| ID          | Requirement                                                                                                  | Priority | Status |
| ----------- | ------------------------------------------------------------------------------------------------------------ | -------- | ------ |
| ACT-NFR-01  | Actions that start CI (re-runs) ask for confirmation first and are only offered when GitHub accepts them (completed runs and jobs). | P1 | Done |
| ACT-NFR-02  | Job logs are parsed off the UI goroutine and keep at most the last 50,000 lines, so a huge or blank-line log can't stall input or exhaust memory. | P1 | Done |
| ACT-NFR-03  | Following a running log costs at most two requests every 10 s, only while the log screen is open; polling stops when the job completes (after one more check if its final log isn't published yet) or the screen is left. Replies to superseded requests are dropped, so an older answer can't replace a newer log. | P1 | Done |
| ACT-NFR-04  | Following a PR's runs costs one request every 15 s, only while the runs list is on screen and a run is queued or in progress; returning from a run's jobs refreshes once, and replies to superseded requests are dropped. | P1 | Done |
