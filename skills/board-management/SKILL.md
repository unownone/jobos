---
name: Board management
role: maintenance
tags: [board]
kind: skill
slug: board-management
reproducible: true
---

# Native boards

A board read is read-only. Board administration never starts a search. Inspect the actual connector catalog for schema v2 and the following tools. If absent, report the missing capability and request a connector refresh. Never substitute tags.

List boards and use their exact names as IDs to filter jobs. Native board reads include automatic matches and pins. Use boards with no automatic filters for exclusive classification. All is the full workspace. Use a stable operation key per write. Preview the exact selection and disclose exceptions, unmatched IDs, conflicts and ambiguous rows. Confirm the preview token against the same selection. On conflict, preview again. After commit, read back memberships and compare with All. Manual assignments pin a job. Remove a pin with remove=true before reclassifying. Unrelated boards and tags survive.

For the three-board task, create Remote, Fortune and Normal. Run classify=true against a run_id. Manual pins precede confirmed remote, then remaining verified large publicly listed employers, then remaining verified jobs. Resolve uncertain evidence or get explicit pins first. Fortune is a user category.

## Example

Replace example IDs and tokens with returned values. Read-only steps can run independently.

```json
[
 {"tool":"get_capabilities","args":{}},
 {"tool":"list_boards","args":{}},
 {"tool":"create_board","args":{"name":"Remote","operation_key":"board-remote"}},
 {"tool":"preview_board_assignment","args":{"board_id":"Remote","job_ids":["j"]}},
 {"tool":"assign_jobs_to_boards","args":{"board_id":"Remote","job_ids":["j"],"preview":"token","operation_key":"pin-j"}},
 {"tool":"list_jobs","args":{"board_id":"Remote","limit":10,"offset":0}}
]
```


## Focus and source records

Read `get_focus` with `job_id` before acting. Check prior events and contacts to avoid duplicates. Preserve existing authorization and status rules. Use `record_activity` with the same `job_id`, `kind`, original HTTPS `url`, provider `record_id`, short `note` and RFC3339 `at`. Read back the folder to confirm.

- Use `deadline` or `interview` with scheduled time, `route` for sourced research, and `file` for a durable artifact link.
- Use `applied` for a confirmed receipt, `sent` for the exact sent message, `reply` for an incoming response and `read` only for an observed mailbox read. Identify the contact and channel. Label thread-only links. Never invent evidence, include tokens or claim independent verification.
- If confirmation is missing, record a note and reconcile before retrying. A draft is never a send.
- For routine follow-ups wait for `Follow up` in `get_focus` and check the latest thread. Allow at least ten days after applying and the configured interval after subsequent updates (default five days). Reminders grant no authority to send or advance a stage.
