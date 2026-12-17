# Process

## MCP identity and activity

Initialize a separate MCP session for each agent, including each subagent. Claim a stable, descriptive name with `identify` before work. For example, a subagent can send `{"name":"UK researcher","parent":"Lead finder","track":"discovery"}`. Keep the same name when changing tracks. Never reuse a parent’s session. Reconnect and claim again after a session ends. A parent label documents delegation and grants no permissions.

Use `list_agents` as admin for live sessions and `list_events` for the audit history. Each request records its operation, outcome, session and time. Successful work counts for five minutes. A heartbeat keeps a connection visible without counting as work. After five minutes without updates the session is stale. Send updates during actual work and disconnect when done.

## Listing expiry

Check the employer page and ATS for an application deadline, including JobPosting `validThrough`, `application_deadline` or `expiryDate`. Prefer direct employer evidence over a board timestamp. Record the source URL and check time in research. Send the verified deadline as `expires_at` with its UTC offset on create, update or checkpoint. A date alone includes that entire UTC day. Use the employer’s local closing time when known. Keep `posted_at` for original publication only. Omit unknown deadlines.

Read `freshness`, `expires_at` and `expiry_source`. Without an employer deadline the Hub estimates the earlier of 14 days from discovery and 30 days from publication. Prioritize expiring jobs (48 hours left or less) within the user’s fit requirements. Use `get_expiry_digest` for the next three hours and the last three hours. Browser alerts require the human to opt in under **Board → Expiry alerts**.

### Verify expired listings

1. Include `list_jobs` with `status: expired` in discovery review, including older rows outside the digest. Expiry pauses submission. It does not prove the position closed. Keep existing applications and interviews on their follow-up path.
2. Read `get_job`. Check the same requisition on the employer site and verify the application form is usable without submitting. Preserve existing notes and append the URL, check time and result. A login wall, network failure or broken link alone is inconclusive. Leave the job `expired`, record the blocker and retry later.
3. If still open, use find-lane `update_job` with `status: discovered` and a verified future `expires_at`. If no deadline is published, set `verified_open: true` with verification notes instead. The Hub schedules another check in seven days. Reassess fit and request fresh approval before submitting. Apply agents hand open roles back to discovery.
4. Only when the employer confirms closure, set `closed_expired` with evidence in notes, or checkpoint with `apply_check: closed`. This state is terminal. Verify the saved status with `get_job` and never create a duplicate to bypass a closure.


This is the contract. Skills implement slices of it. If a skill and this document disagree, fix the skill.

jobOS is the job harness. Agents curl `$HUB_URL/llms.txt` and `$HUB_URL/agents.txt` (not HTML) for identity and next steps. **Always use registry skills/MCPs** when Hub is up. If you use something outside, record it and add a memory fact. `review` and `resume` roles are coming soon — stubs only, not part of this contract’s owners. **Deployed agents** (advanced browser handling, cheaper hosted workers) are also coming soon — not shipped, not a claimable track.

## Feature coverage

Every feature includes MCP support unless explicitly excluded. For saved boards, use `manage_board`, `list_job_tags` and `list_jobs`. For shared contacts, use `create_person` and `update_person`. See the [MCP examples](job-hub/human.md#editing-boards-and-contacts-through-mcp).

## Preferred path

Each agent connects through its own MCP session. The human is the admin: they observe and steer. The agent is not locked to a single track. A vague ask is the trigger. `route_ask` picks the lane. The agent asks only when `route_ask` says `ask_user`, or a capability or onboarding fact is missing.

1. Admin logs in and opens `/connect`.
2. They add `{origin}/mcp` to their AI. The AI starts OAuth. The admin approves. Refresh keeps the connection up.
3. On the human's message, the agent calls `route_ask` with `{text}` before hunting, applying, or emailing. It returns `lane` (`find` | `apply` | `outreach` | `""`), `enter_loop`, `ask_user`, `specific`, `question`, `skills_now` (one slug), `skills_later`, `mcps` (`[{slug, when, required, ask}]`), and `instruction`. The human does not have to say "start the loop."
4. `enter_loop` true: do not ask which loop. `report_capabilities` if needed, `set_session_lanes` to include that lane, `evaluate_lane`, `start_loop`. "hey find me jobs", "get started", "search for roles", and "I need a job" enter find with no question. "apply to these" enters apply. "reach out to the hiring manager" enters outreach. Honor prohibitions first. Board reads and board administration use native board tools without a loop. Block ambiguous execution. Check get_capabilities and use list_runs and get_run for discovery progress. Routing never grants authority. `ask_user` true (hi, thanks, or text that is not a job ask): ask the question `route_ask` returns — which of find, apply, or outreach — and wait. Do not pick for them. `ask_session_lanes` only then. `specific` true (list jobs, update job, read a skill): use that tool. Do not start a loop.
5. Find and apply need a browser. Outreach needs a mailbox. If `evaluate_lane` returns `can` false, tell the human the missing thing and stop that lane. That question is allowed. Asking "should I start the find loop?" is not. If the candidate is not onboarded, stop and tell them to finish `/onboarding`. Do not invent a candidate.
6. Execute the recipe. `read_skill` only `skills_now` at the start (find: `job-discovery`, apply: `job-apply`, outreach: `job-outreach`). Load a `skills_later` skill only when that recipe step says so (catalog, deep-research, playwright-cli, draft-outreach). Then `record_use`. Do not load the other lanes' skills. Call `list_mcps` / `get_mcp`. Find uses Indeed when it is adopted; if it needs a login, ask, then keep searching public pages. Outreach email uses Gmail; if it is not connected, ask before sending; attach the resume PDF. Apply has no extra MCP; it needs the browser. If a step needs a human answer (captcha, work auth, OTP, send-or-not), ask. Do not guess. `next_loop` with `running`, `done`, or `blocked`. `end_loop` when finished. `end_loop` returns `nudge`. Tell the human that one next step. Do not start it until they say so. Find finished nudges apply. Apply finished nudges outreach. Outreach finished nudges find, or apply if packets are still open. Blocked: ask for the missing piece; the nudge says what to do next (find if nothing to apply or nobody to write). Easy Apply stays off during find.

Details: [`docs/job-hub/agent-flow.md`](job-hub/agent-flow.md). The older invite and role API still works. New sessions should use MCP.

## 0. Preconditions

- Hub: finish `/onboarding` so the tenant's `GET /api/candidate/status` has `onboarded: true`. Airgap export: `GET /api/export/ledger`. Never treat git `ledger/` as the live list when Hub is up.
- At least one resume PDF exists in the tenant BlobStore (`PUT /api/candidate/resume`).
- The operator has claimed a role (Hub directory / invites). Do not write claims into git `ledger/INDEX.md` as live state.
- If Hub is up, the operator recalled `GET /api/memory/recall` (worker + track + common) before the cycle. Do not skip it. Do not write memory until there is a durable fact.
- Discovery has a reasonably current `docs/catalogs/skills-and-mcps.md` (or the find recipe's catalog step refreshes it).
- Maintainer, when claimed, also keeps `skills/lists/` in sync with that catalog, and consumes Hub `skill.record`.
- Install/host: [`docs/install.md`](install.md). Cross-agent protocol: [`docs/job-hub/a2a.md`](job-hub/a2a.md). Skill registry contract: [`docs/catalogs/skill-outline.md`](catalogs/skill-outline.md).

## 1. Catalog pass

Goal: know which skills and MCPs this workspace can actually use.

The find loop loads [`job-discovery`](../skills/job-discovery/SKILL.md) now. Run this pass only when that recipe step says so.

1. Run [`skills/skill-and-mcp-catalog`](../skills/skill-and-mcp-catalog/SKILL.md).
2. Search more than one registry (skills.sh, Skills Hub, ClawHub, GitHub, mcp.so, Smithery).
3. Vet: license, auth, ToS, whether it applies vs discovers, whether it works airgapped, whether it needs a browser.
4. Write the chosen stack into `docs/catalogs/skills-and-mcps.md` with install notes.
5. If the pass is a platform/MCP coverage refresh, also update `docs/research/platform-mcp-build-plan.md`.
6. If the work is **updating the skill tree** (lists, pruning, example MCP config), load [`skills/skill-maintainer`](../skills/skill-maintainer/SKILL.md) and write `skills/lists/` — that is not a discovery cycle.
7. GitHub starters (`skills/starters/*.yaml` and role `SKILL.md`) plus adopted in-repo skills seed the Hub **skill** registry (`scope=shared`, `status=approved`, `origin=github`) on boot / pack rebuild / migrate. [`skills/lists/`](../skills/lists/) plus `mcp/mcp.example.json` seed the **MCP** registry (`GET /api/registry/mcps`). Lists remain the git inventory — live selection is the Hub DB.
8. When Hub is up, live selection is `GET /api/registry/skills`, not git. Do not install an auto-apply skill into the discovery bot.

## 2. Run brief

Goal: every bot hunts the same brief, and the human sees the numbers before the work starts.

When a skill is picked up, lock the brief before the first search, submit, or send. Be eager. The candidate profile is the base. Memory overrides the same field. The human's message and a steer win for this run. Say the filled values in one pass. Ask only for a change, or for a field that is still open. Wait on an open field. A field they already named is locked. Then start.

The standard fields:

- how many (this run; the profile caps are the base)
- what type (titles, seniority, domains)
- which countries (target locations; home is not a search country until they say so)
- what time (timezone, and the window for this run)
- counts (discover, shortlist, applies per day, touches per person)
- values (must-haves, deal-breakers, remote, company size, salary floor, work authorization)

On MCP, `get_started` and `read_skill` fill that brief from the profile and from memory. Off MCP, read the profile and recall memory yourself. Easy Apply stays off during discovery.

If the human changes the profile mid-cycle, finish in-flight packets, then re-score `discovered` and `enriching` jobs.

## 3. Discovery cycle

Goal: a shortlist with reproducible apply packets. **No applications.**

The find loop loads [`job-discovery`](../skills/job-discovery/SKILL.md) now. Load [`skill-and-mcp-catalog`](../skills/skill-and-mcp-catalog/SKILL.md) or a tagged source skill (`GET /api/registry/skills?tag=source`, and `platform` / URL as needed) only when that recipe step says so. Airgap falls back to the role skill plus `skills/starters/*.yaml` when that step says so. Do not load another bot’s local skill.

### 3.1 Coverage

Work [`docs/catalogs/discovery-rules.md`](catalogs/discovery-rules.md) in tier order, and the platform rows in [`docs/catalogs/platforms.md`](catalogs/platforms.md). Record the last completed source in the loop note so the next tick does not restart at the top. Named-company JSON comes before any aggregator.

1. Tier A, every cycle, no key: Greenhouse, Lever, and Ashby for named companies (`ats-jobs` or the public URL), then Work at a Startup, Remotive, Himalayas, and RemoteOK.
2. Tier B when the company host is already known, or the company is not on Greenhouse, Lever, or Ashby. Public company boards and dated feeds. See the sheet.
3. Tier C only after the human has connected it: Indeed MCP, Dice, Reed, USAJobs. If the key or OAuth session is missing, skip that source and say so. Indeed without OAuth is the human's browser on public search, not a scraper.
4. Tier D, browser: LinkedIn Jobs list only, Google dorks for a board that was not already fetched as JSON, Hiring Cafe, Wellfound, Weekday via `directJobLink`, then networks (`apply_kind: network`).

Do not start the cycle at Indeed or LinkedIn. Do not Easy Apply.

### 3.2 For every raw hit

1. Fetch the public JSON or call the official MCP. When the source has a `normalize_hit` adapter, pass one job object to `normalize_hit` with the starter's `source` string. Do not re-decide whether a timestamp is milliseconds. Work at a Startup has no `normalize_hit` source. Store that starter's direct payload. Use a real publish time when the payload has one, otherwise `date_quality: unknown`.
2. Dedup against Hub `GET /api/jobs?apply_url=` (and `company` / `title` / `location`). Feed rows also match on the employer URL when they have one, and store the board URL. Lists return 10 card rows. `POST /api/jobs` still 409s on a duplicate.
3. `create_job` (or `POST /api/jobs`) with the `normalize_hit` fields, or the Work at a Startup direct payload: `posted_at` only when `research.date_quality` is `employer_publish`, plus `pay`, `ats`, `research`, and `apply_packet`. Write that decision on create. Do not treat git `ledger/jobs/` as the live list.
4. If `date_quality` is `employer_publish` and `posted_at` is older than 30 days, and the company is not on the candidate's named list, set `skipped` with that reason. Do not run deep-research. Any other date quality stays eligible.
5. Otherwise enrich with [`deep-research`](../skills/deep-research/SKILL.md): posting still live, company real, team sketch, red flags. `update_job` may fill `research` after that.
6. Score 1–5 against the profile. Veto on deal-breakers.
7. If shortlisted, the packet is already started. Finish it until another bot could apply tomorrow. Status becomes `apply_ready` (or `shortlisted` if the human wants a manual gate). Copy Greenhouse questions from detail `?questions=true`. Read Ashby `applicationForm` without submitting.
8. If it is a talent network with no job URL, set `apply_kind: network` and still write the packet: how to apply to the network, plus an outreach seed.
9. If the company or the user already said no, set `status: rejected` with `rejection.by` (`company` | `user`) and remarks. Do not keep it in the open pipeline. `skipped` is still for “we passed during sourcing,” including the 30-day rule.

### 3.3 Apply packet bar

A packet is done only if another bot can apply tomorrow without this chat. Required fields are in [`handoffs/apply-packet.md`](../handoffs/apply-packet.md).

Especially:

- Exact apply URL
- ATS or portal name
- Account required? which email?
- Documents to upload
- Visible screening questions
- Step list (numbered, boring, reproducible)
- Why this role is on the shortlist (three lines, evidence-based)
- `do_not_apply_yet: true` stays true until apply claims it

### 3.4 Discovery stop conditions

Stop the cycle when:

- `max_shortlist_per_cycle` is hit, or
- Portals in scope were covered, or
- The user asks to freeze the list

Never “just knock out a few Easy Applies” to feel productive.

## 4. Apply cycle

Goal: submit a small number of high-quality applications.

The apply loop loads [`job-apply`](../skills/job-apply/SKILL.md) now. A tagged apply skill (`GET /api/registry/skills?tag=apply`, ATS / `url`) loads only when that recipe step says so. Airgap falls back to the role skill plus `skills/starters/*.yaml` when that step says so. Do not load another bot’s local skill.

### 4.1 Claim

Follow [`docs/catalogs/discovery-rules.md`](catalogs/discovery-rules.md). Claim `apply_ready` first by `posted_at` desc, then human-approved `shortlisted` the same way, still inside the cap of 5. Newest `employer_publish` first in each group. Undated rows come after those. `list_jobs` uses `sort=posted_at` and `dir=desc` for each status. The card includes `posted_at`, `ats`, `pay`, `score`, and `apply_kind`. Set `owners.apply` and `status: applying` before touching a portal. Open `apply_packet.url`. Do not POST Greenhouse's application endpoint or Lever's keyed apply endpoint.

### 4.2 Write

Use [`skills/job-apply`](../skills/job-apply/SKILL.md). Standard:

- Specific to this JD and this company
- Short enough to read on a phone
- Proof from the candidate profile / resume only
- One sentence that could only have been written for this company
- No templates that start with “I am writing to express”

If deep research found a real product or team detail, use it. If it is shaky, skip it.

### 4.3 Submit

Follow the packet steps. Do not improvise a different URL. If the employer confirms closure, record evidence and mark `closed_expired`. Route uncertain cases to discovery for verification.

Save proof in the job YAML:

- Timestamp
- Confirmation text or URL
- Screenshot path if you have one
- What was uploaded
- Exact message / answers submitted

Then set `status: applied` and seed `outreach_packet`.

### 4.4 Blocked

If a portal needs a human (captcha, government ID upload, unknown work-auth question), set `apply_blocked` with the exact blocker. Do not guess legal answers.

### 4.5 Rejected

Company emailed a no, or the user does not want this role: `status: rejected`. Set `rejection.by` to `company` or `user`, and put the text in `company_remarks` and/or `user_remarks`. Discovery, apply, and outreach may all do this (`PATCH /api/jobs/{id}`). Do not invent a reason.

## 5. Outreach cycle

Goal: a human conversation. Not a spray.

The outreach loop loads [`job-outreach`](../skills/job-outreach/SKILL.md) now. A tagged outreach skill (`GET /api/registry/skills?tag=outreach`) loads only when that recipe step says so. Airgap falls back to the role skill plus `skills/starters/*.yaml` when that step says so. Do not load another bot’s local skill.

### 5.1 When

Default: only after `applied`, or when `apply_kind: network` / `apply_kind: outreach_only`.

### 5.2 Who

Use deep research to name:

1. Hiring manager or recruiter on the posting
2. A teammate in the same function
3. Optionally a founder / exec at small companies — not at Amazon-scale unless the user asks

Cap: `max_outreach_touches_per_person` from the profile (default 2).

### 5.3 Channels

| Channel | How | Asset |
| --- | --- | --- |
| Email | Draft (prefer Gmail MCP) then send or leave for human | **Attach the PDF**. This is required. |
| LinkedIn DM | Short note, ask for a 15-minute chat | No PDF expected; include a link if you have one |

No SMS. No random other messengers.

If the email MCP cannot attach files, do not send a bare email and call it done. Write the draft locally, encode the PDF as base64 on `attachments`, or leave a blocked note. Gmail `create_draft` supports `attachments[{filename, mimeType, content}]`.

### 5.4 Ask

The ask is always: **a short chat**. Not “please hire me.” Not a novel.

### 5.5 Log

Every send is a touch on the Hub job (`PATCH /api/jobs/{id}`) and people row (`/api/people`). Status `waiting` until a reply, then `chatting` / `interview` / `offer`. Company or user said no: `rejected` with `rejection.by` (`company` | `user`) and remarks. `closed_rejected` remains valid for an outreach close without structured remarks.

## 6. Shared list hygiene

- Canonical jobs live in Hub Postgres, namespaced by `account_id`.
- Events append in Postgres (`GET /api/events`).
- `GET /api/export/ledger` writes a snapshot tarball when you need git/airgap files.
- Never delete another role’s packet to “clean up.”
- Discovery creates rows only; apply/outreach only advance their fields; **any patch role** may set `status: rejected` plus `rejection` remarks; admin stops/edits. **Maintainer** owns schema and hygiene — see [`board/README.md`](../board/README.md). Operator/agent Hub docs: [`docs/job-hub/human.md`](job-hub/human.md), [`docs/job-hub/agent.md`](job-hub/agent.md). Git `ledger/` is **export-only**, not the live list.

`rejected` is a shared close. It is not lane-scoped. Required: `rejection.by` = `company` | `user`. Optional: `company_remarks`, `user_remarks`. Shorthand: `{ "by": "company", "remarks": "filled internally" }` writes the text onto that party’s remarks field. `closed_rejected` still works for outreach; prefer `rejected` when you know who said no.

## 7. Quality gates

| Gate | Fail if |
| --- | --- |
| Discovery | Packet missing URL or steps; Easy Apply was clicked; duplicates in INDEX |
| Apply | Generic letter; no proof; submitted a different job than the packet |
| Outreach | Email without PDF; more than cap touches; DM that reads like a blast |

## 8. Cadence

Suggested, not mandatory:

- Discovery: 1–2 cycles per day, then freeze
- Apply: drip under `max_applies_per_day`
- Outreach: same day or next day after apply, then wait

## 9. Definition of done for a cycle

- INDEX.md matches the YAML files
- Every `apply_ready` job has a packet
- Every `applied` job has proof and an outreach seed
- Every outreach touch has a person record
- Catalog notes any tool that failed, so the next bot does not rediscover a dead MCP
- If Hub ran: memory was recalled this round; only durable facts were stored (see [`docs/job-hub/memory.md`](job-hub/memory.md)); track/common facts that should become skills were solidified
- If maintainer ran: `skills/lists/INDEX.md` matches the YAML lists
- If Hub is up: GitHub starters were seeded into the registry; no un-proctored shared skills from other bots

## 10. Maintainer pass (seldom)

Goal: keep the skill/MCP inventory true, keep the Hub registry honest, and keep the hunt board honest. **No job sourcing.**

1. Claim `maintainer` on `ledger/INDEX.md`.
2. Load [`skills/skill-maintainer`](../skills/skill-maintainer/SKILL.md).
3. Search at least two registries. Vet. Write `skills/lists/{adopted,wanted,rejected,by-platform,sources}.yaml`.
4. Update `skills/lists/INDEX.md` so it matches the YAML lists.
5. Patch `mcp/mcp.example.json` / `.cursor/environment.json` only for tools that moved to **adopted**.
6. **Skill registry:** claim `skill.record` (maintenance only). Proctor first against the [`skill-outline`](catalogs/skill-outline.md) rubric. Promote only on pass. Fail with a note; the submitter may keep the local copy. Memory facts that were solidified stay in this same queue (`origin=memory`).
7. Anyone (any track) may enqueue a recording (`POST /api/registry/recordings` or queue push `skill.record`). Only maintainer / admin **consumes**.
8. Seed / re-seed GitHub starters (`POST /api/registry/seed`) if needed. Does not overwrite promoted non-github shared slugs.
9. Append catalog workspace log + `ledger/events.jsonl`.
10. Hunt Hub (when this hunt uses one): `bash board/start.sh` (or Compose). Tokens mint into gitignored `board/.env` on first start. Import ledger history via admin `POST /api/import` if needed.

Do not start a discovery search from this pass.
