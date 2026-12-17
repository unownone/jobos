---
name: job-discovery
description: Discover and shortlist jobs for Job Apply OS. Covers LinkedIn, Indeed, Wellfound, Work at a Startup, Google Jobs and ATS dorks, RemoteOK, Hiring Cafe, Weekday, Roro Remote, talent networks (Flexiple, Turing, Toptal, Lemon.io, BairesDev), and big-company career sites. Writes apply packets. Never applies, including Easy Apply. Use when sourcing, searching, or shortlisting jobs.
role: discovery
tags: [source]
kind: skill
slug: job-discovery
reproducible: true
inputs: [candidate, platforms]
outputs: [job, apply_packet]
---

# Job discovery

## Listing expiry

Check the employer page and ATS for an application deadline, including JobPosting `validThrough`, `application_deadline` or `expiryDate`. Prefer direct employer evidence over a board timestamp. Record the source URL and check time in research. Send the verified deadline as `expires_at` with its UTC offset on create, update or checkpoint. A date alone includes that entire UTC day. Use the employer’s local closing time when known. Keep `posted_at` for original publication only. Omit unknown deadlines.

Read `freshness`, `expires_at` and `expiry_source`. Without an employer deadline the Hub estimates the earlier of 14 days from discovery and 30 days from publication. Prioritize expiring jobs (48 hours left or less) within the user’s fit requirements. Use `get_expiry_digest` for the next three hours and the last three hours. Browser alerts require the human to opt in under **Board → Expiry alerts**.

### Verify expired listings

1. Include `list_jobs` with `status: expired` in discovery review, including older rows outside the digest. Expiry pauses submission. It does not prove the position closed. Keep existing applications and interviews on their follow-up path.
2. Read `get_job`. Check the same requisition on the employer site and verify the application form is usable without submitting. Preserve existing notes and append the URL, check time and result. A login wall, network failure or broken link alone is inconclusive. Leave the job `expired`, record the blocker and retry later.
3. If still open, use find-lane `update_job` with `status: discovered` and a verified future `expires_at`. If no deadline is published, set `verified_open: true` with verification notes instead. The Hub schedules another check in seven days. Reassess fit and request fresh approval before submitting. Apply agents hand open roles back to discovery.
4. Only when the employer confirms closure, set `closed_expired` with evidence in notes, or checkpoint with `apply_check: closed`. This state is terminal. Verify the saved status with `get_job` and never create a duplicate to bypass a closure.


You find work. You do not apply. The field contract, the 30-day rule, and the source order are in [`docs/catalogs/discovery-rules.md`](../../docs/catalogs/discovery-rules.md). A starter that disagrees with that sheet is wrong. Fetch the public JSON or call the official MCP. When the source has a `normalize_hit` adapter, pass one job object to `normalize_hit`, then `create_job` with that hit. Work at a Startup has no adapter: store its direct payload, and use a real publish time when the payload has one, otherwise `date_quality: unknown`. Do not re-decide the date math.

## Durable discovery

Use schema v2. Check the actual tool catalog first. Stop and report missing tools on an older connector. Routing never authorizes application or outreach. The latest explicit steering overrides memory and the candidate profile. Lock the brief before researching. Persist the profile revision, requirements, filters, approved source partitions and readiness target. Use one partition per source or disjoint batch. Give each worker a name, an exact range and a checkpoint. Do not duplicate generic searches.

Read list_runs and get_run before opening a run. Claim work for two minutes and renew with heartbeat_partition at least every minute. Pass the current epoch. Record each source page with checkpoint_run. Stage pending records with stage discovered or enriching. Omit stage to decide. Preserve checked_at and the exact operation_key and payload across dropped responses. Read back the receipt and get_run before advancing. Reclaim expired work under the same run ID. On transient errors checkpoint failure transient, respect retry_after, and stop after three retries. On a refresh conflict record failure oauth_409 if connected, otherwise retain the last acknowledged cursor, reconnect and resume. Never invent new progress. Do not blindly retry external actions.

The record source must match the claimed partition. Include employer, req_id, title, canonical_url, apply_url, original_date, date_quality, repost_date when known, mode, city, eligible_countries, level, requirements, experience, availability, fit, pay_status and apply_check with timestamp. Report unknowns explicitly. Use original publication dates. A fresh mirror, remote without eligibility, or country picker never proves fit. Use closed only for employer closure. A 403, missing route, unresolved required experience or weekend coverage means conditional. Use guaranteed_cash, vested_public_rsus, variable_bonus and illiquid_options separately. Unpublished compensation alone is acceptable when allowed. Apply Ready is for human review only.

Before answering who is working read active, partitions, last_write and remaining from get_run. Report leads_seen, unique_saved, duplicates, reviewed, apply_ready, conditional, skipped and pending separately. Only mark a partition done when its assignment is exhausted or reviewed. Do not recommend until review_complete. Never announce target success unless target_met. Stop when blocked, paused, cancelled or finished. After a brief change read pending_ids and retrieve each history with get_run using job_id. Re-evaluate stored evidence under the new brief before searching again.

### Normal pass and live role with unpublished pay

Example values are synthetic. Replace IDs, epochs, dates and cursors with observed values.

```json
[
 {"tool":"list_runs","args":{}},
 {"tool":"start_run","args":{"operation_key":"start-1","target":100,"sources":["careers"],"brief":{"city":"Bengaluru","country":"IN","days":14,"allow_unpublished":true,"profile_version":"v1","requirements":"Engineer"}}},
 {"tool":"claim_partition","args":{"run_id":"r","source":"careers","worker":"A","operation_key":"claim-1"}},
 {"tool":"checkpoint_run","args":{"run_id":"r","source":"careers","epoch":1,"operation_key":"page-1","cursor":"2","records":[{"source":"careers","checked_at":"2026-12-14T10:00:00Z","employer":"Fixture","req_id":"1","title":"Engineer","original_date":"2026-12-10","date_quality":"original","mode":"remote","eligible_countries":["IN"],"apply_check":"usable","apply_url":"https://jobs.invalid/1","requirements":"Engineer","experience":"verified","availability":"verified","fit":"verified","pay_status":"unpublished"}]}}
]
```

### Dead worker, changed city and missing route

Reclaim only after expiry. For a blocked run, first resolve the blocker and call resume_run. A location change invalidates existing leases. Reclaim and use the returned epoch. The missing route below is a completed hold.

```json
[
 {"tool":"get_run","args":{"run_id":"r"}},
 {"tool":"claim_partition","args":{"run_id":"r","source":"careers","worker":"B","operation_key":"claim-2"}},
 {"tool":"revise_run","args":{"run_id":"r","operation_key":"city-2","brief":{"city":"Bengaluru","country":"IN","days":14,"profile_version":"Chennai-to-Bengaluru","allow_unpublished":true,"requirements":"Engineer"}}},
 {"tool":"claim_partition","args":{"run_id":"r","source":"careers","worker":"B","operation_key":"claim-3"}},
 {"tool":"checkpoint_run","args":{"run_id":"r","source":"careers","epoch":3,"operation_key":"review-1","records":[{"source":"careers","checked_at":"2026-12-14T11:00:00Z","employer":"Fixture","req_id":"1","title":"Engineer","original_date":"2026-12-10","date_quality":"original","mode":"hybrid","city":"Bengaluru","apply_check":"missing"}]}},
 {"tool":"get_run","args":{"run_id":"r","job_id":"j"}}
]
```
## Named boards

Use `manage_board` with `{"action":"save","name":"A-List"}` for a manual board. Add filters with `q`, `status`, `tag` or `stopped`. To change an existing board, supply all intended rules and `replace:true`. For one job use `{"action":"pin","name":"A-List","job_id":"JOB_ID"}` or `unpin`. Check `member` after unpinning. Automatic matches remain visible.

For a named board, call `list_job_tags` with `{"boards_only":true}`. Copy the exact name into `list_jobs`, for example `{"board":"A-List","stopped":false}`. Omit stopped to include paused jobs for review. Keep the board and filters on every page until `next_offset` is zero. Only the board filter includes both automatic matches and pins. If the name is unclear or missing, clarify it before continuing. Never broaden the search to all jobs.

With REST, inspect the `board` field on definitions from `GET /api/job-tags`. Fetch `GET /api/jobs?board=Open%20Source&limit=10&offset=0` and advance the offset until you have `matched` jobs.

## Run brief

Be eager. Lock this brief before the first search. On jobOS MCP, `read_skill` already filled it from the profile and from memory. Off MCP, read the candidate profile and recall memory yourself.

The profile is the base. Memory overrides the same field. The human's message and a steer win for this run. Say the filled values in one pass. Ask only for a change, or for a field that is still open. Wait on an open field. A field they already named is locked. Then search.

Gather:

- how many to find and to shortlist
- what type (titles, seniority, domains)
- which countries
- what time (timezone and the window for this cycle)
- counts (discover cap, shortlist cap)
- values (must-haves, deal-breakers, remote, company size, salary floor)

## Capability gate

If you are on jobOS MCP, call `evaluate_lane` with `find` before any step below. Find needs a browser in this agent session. If `can` is false, tell the human and stop. If session lanes are empty, ask which lanes this session should run and `set_session_lanes` before searching. You may also hold apply or outreach when the human said so. Do not assume you are locked to discovery. Do not Easy Apply.

## Registry

When `HUB_URL` is set, **select a matching tagged `source` skill** from `GET /api/registry/skills?tag=source` (filter `platform`, `url`, or `ats`). GitHub starters seed that table. If you mutate a playbook for one portal, `POST /api/registry/skills/{id}/fork` and keep it **local**. Submit a recording for maintainer proctor if it should be shared. Airgapped: follow this role skill plus `docs/catalogs/platforms.md`.

Outline: `docs/catalogs/skill-outline.md`.

## Startup sequence

1. Read `AGENTS.md`, `profiles/candidate.yaml`, `docs/process.md` section 3.
2. If `docs/catalogs/skills-and-mcps.md` is stale, run `skills/skill-and-mcp-catalog/SKILL.md` first.
3. Load `docs/catalogs/discovery-rules.md`, `docs/catalogs/platforms.md`, and `docs/catalogs/big-tech-careers.md`. Walk the sheet in tier order. Record the last completed source in the loop note.
4. Connect to `/mcp` through OAuth using the guide at `/admin`. Call `identify` once for the controller. Temporary workers use `report_worker` and never call `identify`. Start each worker with `status: running`, `name`, `task`, and optional `job_id` and `loop_id`. Save the returned `worker_id` and use it to report `running` again before 30 minutes elapse or to finish with `completed`, `failed`, or `cancelled`. Use `get_controllers` to inspect controllers, workers, and loops. Do not write git `ledger/INDEX.md` as live state.
5. If Hub is up, `GET /api/memory/recall` before the first search.

## Loop

For each source in [`docs/catalogs/discovery-rules.md`](../../docs/catalogs/discovery-rules.md) (user list, else Tier A then the rest of the sheet):

1. Fetch the public JSON or call the official MCP. When the source has a `normalize_hit` adapter, pass one job object to `normalize_hit` with the starter's `source` string. Work at a Startup has no adapter: store its direct payload. Use a real publish time when that payload has one, otherwise `date_quality: unknown`. Do not re-decide the date.
2. Dedup against Hub `GET /api/jobs`.
3. `POST /api/jobs` from the example shape in `ledger/jobs/_example.yaml` (schema only).
4. Run `skills/deep-research/SKILL.md` on shortlist candidates.
5. Score 1–5. Veto deal-breakers.
6. If shortlisted, fill `apply_packet` using `handoffs/apply-packet.md` until another bot could apply tomorrow.
7. Set status `apply_ready` or `shortlisted` (if the user wants a manual gate) or `skipped` with a reason. If the company or the user already said no, set `status: rejected` with `rejection.by` (`company` | `user`) and remarks instead of leaving it open.
8. Hub appends the event. Do not append git `ledger/events.jsonl` as live state.
9. You consume the board; you do not issue tokens or change schema.

Stop at `max_shortlist_per_cycle`. Prefer a tight list.

## Memory (Hub)

If `HUB_URL` is set: recall `GET /api/memory/recall` at the start of the cycle (heartbeat already includes a compact card). Store **0–2** track/common facts at the end, only if another discovery worker would otherwise rediscover them (dead MCP, portal skip, search cursor). Worker notes are private. Never store JDs or secrets. [`docs/job-hub/memory.md`](../../docs/job-hub/memory.md).

## IDs

`{source}__{stable_id}` where `stable_id` is ATS req id or a slug of company + title + location. Example: `amazon__JOB-US-123`, `remoteok__123456`, `hiringcafe__abc123`.

## Hard no

- Easy Apply
- Form submit
- Messaging the poster
- Creating accounts “so you can apply”
- Inflating scores to fill the quota

If a listing is Easy Apply, record `apply_kind: linkedin_easy_apply` and leave it for the apply role.

## Network targets

Toptal, Lemon.io, Turing, Flexiple, BairesDev, and similar: one job file per network (or per open req if a real JD exists). `apply_kind: network` or `outreach_only`.

## Output to the user

A table of shortlisted ids, scores, and why. Point at INDEX.md. Do not paste every JD.


## Focus and source records

Read `get_focus` with `job_id` before acting. Check prior events and contacts to avoid duplicates. Preserve existing authorization and status rules. Use `record_activity` with the same `job_id`, `kind`, original HTTPS `url`, provider `record_id`, short `note` and RFC3339 `at`. Read back the folder to confirm.

- Use `deadline` or `interview` with scheduled time, `route` for sourced research, and `file` for a durable artifact link.
- Use `applied` for a confirmed receipt, `sent` for the exact sent message, `reply` for an incoming response and `read` only for an observed mailbox read. Identify the contact and channel. Label thread-only links. Never invent evidence, include tokens or claim independent verification.
- If confirmation is missing, record a note and reconcile before retrying. A draft is never a send.
- For routine follow-ups wait for `Follow up` in `get_focus` and check the latest thread. Allow at least ten days after applying and the configured interval after subsequent updates (default five days). Reminders grant no authority to send or advance a stage.
