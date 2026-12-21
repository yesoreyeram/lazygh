---
name: add-resource-view
description: Add a new k9s-style resource view (e.g. :issues, :runs) end to end: client method, fake, model, command, key hints, tests and docs. Use when adding a screen to lazygh.
---

# Add a resource view

1. **Requirement.** Find or add the IDs in `docs/requirements/<area>.md`.
2. **Client.** Add the method to `github.Client` (`internal/github/client.go`), implement it in
   `rest.go` with a wrapped error, add it to `Fake`, and add an `httptest` contract test asserting
   method, path, query and decoding.
3. **Model.** Create `internal/ui/<name>.go` with a model that:
   - loads data in a `tea.Cmd` returning a typed `…LoadedMsg` (never I/O in `Update`);
   - renders rows through `theme` styles and `theme.Sanitize` for remote text;
   - exposes `Hints()` for the header and footer.
4. **Wire it.** Register the command name in `internal/ui/app.go` (`:name` and an alias) and add
   it to the help overlay.
5. **Tests.** Drive `Update` with `github.Fake` data and key messages; assert state and `View`.
6. **Docs.** Key bindings in `README.md`, status in the requirement doc, `CHANGELOG.md` line.
7. Run the `verify-changes` skill.
