---
name: work-on-requirement
description: Pick the next requirement from docs/requirements and the GitHub epics, implement it to the repo's standards, and close the loop (status, issue, PR). Use when iterating on lazygh without a specific task.
---

# Work on the next requirement

1. Read `docs/requirements/README.md` (priorities and order) and list open issues:
   `gh api "repos/yesoreyeram/lazygh/issues?state=open&per_page=100"`. Epics have the `epic`
   label and checklists of IDs.
2. If CI on `mvp` is red, fixing it comes first.
3. Pick the highest-priority unchecked ID you can finish in one session. Order: P0 for auth,
   inbox, prs, review, security, tui; then actions; then P1 everywhere.
4. Open a child issue (labels: area + priority, body links the epic) unless one exists.
5. Read the matching persona in `.github/agents/` (e.g. security-architect for SEC-*).
6. Implement with tests. Keep code readable and dependencies injected.
7. Run the `verify-changes` skill.
8. Update the ID's Status in the requirements doc; add new IDs for gaps you discovered (and to
   the epic checklist). Add a `CHANGELOG.md` line for user-visible changes.
9. Commit referencing the IDs and issue (`REV-FR-04: multi-line comments (#12)`), push to `mvp`,
   close the issue with a summary, tick the epic checklist.
