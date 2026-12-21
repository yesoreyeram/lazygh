# Diff review

Comments are drafted locally and sent as one review on submit, mirroring GitHub's pending-review
model. Comments can only target lines inside the diff's hunks; they use `line` + `side`, not the
legacy `position`.

## Functional requirements

| ID         | Requirement                                                                                                  | Priority | Status |
| ---------- | ------------------------------------------------------------------------------------------------------------ | -------- | ------ |
| REV-FR-01  | Show the PR's changed files and a unified, coloured diff per file; `]`/`[` move between files.               | P0       | Done   |
| REV-FR-02  | `c` drafts a comment on the cursor line (added → `RIGHT`, removed → `LEFT`, context → `RIGHT`).              | P0       | Done   |
| REV-FR-03  | `s` drafts a suggestion pre-filled with a ```` ```suggestion ```` block of the cursor line.                  | P0       | Done   |
| REV-FR-04  | `S` opens the submit dialog: Approve, Request changes or Comment, plus a summary; sends one review.          | P0       | Done   |
| REV-FR-05  | Pending comments are marked in the gutter and listed; `x` deletes the draft on the cursor line.              | P0       | Done   |
| REV-FR-06  | Multi-line comments over a selected range (`start_line`/`start_side`).                                       | P1       | Done (#32) |
| REV-FR-07  | Show existing review threads inline; reply, resolve and unresolve.                                           | P1       | Todo   |
| REV-FR-08  | Mark files as viewed; side-by-side view; hide whitespace.                                                    | P1       | Todo   |
| REV-FR-09  | File-level comments (`subject_type: file`).                                                                  | P2       | Todo   |
| REV-FR-10  | Every row a drafted multi-line comment covers is marked, not only its last line, and `x` on any of them deletes it. | P2 | Todo |

## Non-functional requirements

| ID          | Requirement                                                                                  | Priority | Status |
| ----------- | -------------------------------------------------------------------------------------------- | -------- | ------ |
| REV-NFR-01  | Lines outside hunks (headers, "no newline" markers) can't be commented on.                   | P0       | Done   |
| REV-NFR-02  | Reviews are pinned to the head commit SHA that was reviewed (`commit_id`).                   | P0       | Done   |
| REV-NFR-03  | Drafts survive restarts (local store) and are never sent before submit.                      | P1       | Partial (never sent before submit; not persisted) |
| REV-NFR-04  | Files whose patch GitHub omits (binary or too large) show a clear placeholder.               | P0       | Done   |
| REV-NFR-05  | The head SHA is checked again after the files load; a push in between restarts the load, so `commit_id` always matches the diff shown. | P0 | Done |
| REV-NFR-06  | A suggestion reproduces the replaced line byte for byte, tabs included: the editor shows a tab as `⇥`, `tab` inserts one, and pasted tabs are kept; a literal `⇥` or `⧵` is escaped with `⧵` so every comment round-trips exactly. | P0 | Done |
| REV-NFR-07  | Leaving a review (`esc`, `q`, `:` commands including `:q`, `:quit` and `:exit`) with an unsent summary asks for confirmation, as it does for pending comments; `:q!` quits anyway. | P1 | Done (#29, #31) |
| REV-NFR-08  | A review ignores replies (load, submit) meant for an earlier visit of the same pull request, and a second open while a review is open is ignored, so a slow reply never replaces a newer draft and `esc` always leaves the review. A close names its visit too, so a delayed close never closes a newer review. | P1 | Done (#31, #32) |
