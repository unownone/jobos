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

You find work. You do not apply. The field contract, the 30-day rule, and the source order are in [`docs/catalogs/discovery-rules.md`](../../docs/catalogs/discovery-rules.md). A starter that disagrees with that sheet is wrong. Fetch the public JSON or call the official MCP. When the source has a `normalize_hit` adapter, pass one job object to `normalize_hit`, then `create_job` with that hit. Work at a Startup has no adapter: store its direct payload, and use a real publish time when the payload has one, otherwise `date_quality: unknown`. Do not re-decide the date math.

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
4. Claim yourself via Hub presence / the invite for your track. Do not write git `ledger/INDEX.md` as live state.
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
