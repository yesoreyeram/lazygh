# Notifications inbox

## Functional requirements

| ID           | Requirement                                                                                     | Priority | Status |
| ------------ | ----------------------------------------------------------------------------------------------- | -------- | ------ |
| INBOX-FR-01  | List unread notifications across repositories, grouped by reason (review requested, mention, CI, …). | P0  | Done   |
| INBOX-FR-02  | `d` marks a thread done; `r` marks it read. The list updates without a full reload.             | P0       | Done   |
| INBOX-FR-03  | `enter` on a pull request notification opens the diff review.                                   | P0       | Done   |
| INBOX-FR-04  | `o` opens the thread in the browser.                                                            | P0       | Done   |
| INBOX-FR-05  | `m` mutes (unsubscribes from) a thread.                                                         | P1       | Todo   |
| INBOX-FR-06  | Toggle read notifications and filter by repository or reason.                                   | P1       | Todo   |
| INBOX-FR-07  | `o` opens the page matching the subject type (pull, issue, discussion, releases, actions, commits), built from trusted parts. | P0 | Done |

## Non-functional requirements

| ID           | Requirement                                                                                            | Priority | Status |
| ------------ | ------------------------------------------------------------------------------------------------------ | -------- | ------ |
| INBOX-NFR-01 | Background refresh uses `If-Modified-Since` and honours `X-Poll-Interval` (304s don't cost rate limit). | P1      | Todo   |
