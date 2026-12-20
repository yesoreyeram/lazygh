# Terminal UI and UX

## Functional requirements

| ID         | Requirement                                                                                          | Priority | Status |
| ---------- | ---------------------------------------------------------------------------------------------------- | -------- | ------ |
| TUI-FR-01  | Header with logo, host, login and API quota; footer with mode, breadcrumb and status or error.       | P0       | Done   |
| TUI-FR-02  | `:` command bar switches resources (`:inbox`, `:prs`, `:q`).                                         | P0       | Done   |
| TUI-FR-03  | `?` help overlay lists every key for the current screen.                                             | P0       | Done   |
| TUI-FR-04  | `esc` goes back; `q` quits from top-level screens; `ctrl+c` always quits.                            | P0       | Done   |
| TUI-FR-05  | `/` filters the current list.                                                                        | P1       | Done (#26) |
| TUI-FR-06  | Configurable key bindings and theme (`~/.config/lazygh/config.yaml`).                                | P2       | Todo   |
| TUI-FR-07  | `/` searches the job log and the diff: matches highlighted (not by colour alone), `n`/`N` next/previous match. | P2       | Todo   |

## Non-functional requirements

| ID          | Requirement                                                                     | Priority | Status |
| ----------- | ------------------------------------------------------------------------------- | -------- | ------ |
| TUI-NFR-01  | Usable at 80×24; tables truncate with `…` instead of wrapping.                  | P0       | Done   |
| TUI-NFR-02  | Meaning never by colour alone (glyphs ✓ ✗ ● ○); `NO_COLOR` respected.           | P0       | Done   |
| TUI-NFR-03  | `Update` never blocks; all I/O runs in commands with a visible loading state.   | P0       | Done   |
| TUI-NFR-04  | Text fields (comment, summary, `:` bar) receive pasted text and cursor blinks, and are sized to the area they are drawn in; side panels scroll to keep the selection visible. | P0 | Done |
| TUI-NFR-05  | Lists keep their scroll offset between frames: moving the selection inside the visible rows never scrolls the list, a group's first item shows its header, and page keys move by the visible height. | P1 | Done |
| TUI-NFR-06  | The footer keeps room for the status: when the breadcrumb and a status or error don't both fit, the breadcrumb is cut, never the status (the mode badge always shows). | P1 | Done (#29) |
