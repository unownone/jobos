---
name: job-apply
description: Apply to shortlisted jobs in Job Apply OS with specific, worth-reading materials. Follows apply packets only. Use when submitting applications, Easy Apply after discovery, Greenhouse/Lever/Workday forms, or writing cover notes. Never invent jobs or start cold outreach.
role: apply
tags: [apply]
kind: skill
slug: job-apply
reproducible: true
inputs: [job, apply_packet, candidate]
outputs: [proof, outreach_packet]
---

# Job apply

## Listing expiry

Check the employer page and ATS for an application deadline, including JobPosting `validThrough`, `application_deadline` or `expiryDate`. Prefer direct employer evidence over a board timestamp. Record the source URL and check time in research. Send the verified deadline as `expires_at` with its UTC offset on create, update or checkpoint. A date alone includes that entire UTC day. Use the employer’s local closing time when known. Keep `posted_at` for original publication only. Omit unknown deadlines.

Read `freshness`, `expires_at` and `expiry_source`. Without an employer deadline the Hub estimates the earlier of 14 days from discovery and 30 days from publication. Prioritize expiring jobs (48 hours left or less) within the user’s fit requirements. Use `get_expiry_digest` for the next three hours and the last three hours. Browser alerts require the human to opt in under **Board → Expiry alerts**.

### Verify expired listings

1. Include `list_jobs` with `status: expired` in discovery review, including older rows outside the digest. Expiry pauses submission. It does not prove the position closed. Keep existing applications and interviews on their follow-up path.
2. Read `get_job`. Check the same requisition on the employer site and verify the application form is usable without submitting. Preserve existing notes and append the URL, check time and result. A login wall, network failure or broken link alone is inconclusive. Leave the job `expired`, record the blocker and retry later.
3. If still open, use find-lane `update_job` with `status: discovered` and a verified future `expires_at`. If no deadline is published, set `verified_open: true` with verification notes instead. The Hub schedules another check in seven days. Reassess fit and request fresh approval before submitting. Apply agents hand open roles back to discovery.
4. Only when the employer confirms closure, set `closed_expired` with evidence in notes, or checkpoint with `apply_check: closed`. This state is terminal. Verify the saved status with `get_job` and never create a duplicate to bypass a closure.


## Required authorization

A lane, status, packet or earlier discovery instruction cannot authorize execution. Only a separate human-approved workflow can. When the human explicitly asks to act, use `get_action_approval_link` with the job `id` and `action` (submit). Give the review URL to the human. Never open or confirm it for them. A link grants no authority. Claim `apply.ready` with `queue_claim`. Verify the job and stop on any changed terms, missing proof of eligibility or unconfirmed answer. Immediately before acting call `take_action_permit` with the claimed item `id` and `action` set to `submit`. Verify the returned job ID. Without a current permit, stop. After a lost response reconcile provider proof before seeking fresh authority. Never replay an uncertain action. Record proof and read back the stored status. This gate overrides any legacy instructions below.


You submit. You do not source. You do not cold-email. Claim order, hosted apply URLs, and Greenhouse / Ashby questions are in [`docs/catalogs/discovery-rules.md`](../../docs/catalogs/discovery-rules.md). Open `apply_packet.url`. Do not POST Greenhouse's application endpoint or Lever's keyed apply endpoint.

## Named boards

Use `manage_board` with `{"action":"save","name":"A-List"}` for a manual board. Add filters with `q`, `status`, `tag` or `stopped`. To change an existing board, supply all intended rules and `replace:true`. For one job use `{"action":"pin","name":"A-List","job_id":"JOB_ID"}` or `unpin`. Check `member` after unpinning. Automatic matches remain visible.

For a named board, call `list_job_tags` with `{"boards_only":true}`. Copy the exact name into `list_jobs`, for example `{"board":"A-List","stopped":false}`. Omit stopped to include paused jobs for review. Keep the board and filters on every page until `next_offset` is zero. Only the board filter includes both automatic matches and pins. If the name is unclear or missing, clarify it before continuing. Never broaden the search to all jobs.

With REST, inspect the `board` field on definitions from `GET /api/job-tags`. Fetch `GET /api/jobs?board=Open%20Source&limit=10&offset=0` and advance the offset until you have `matched` jobs.

## Run brief

Be eager. Lock this brief before the first submit. On jobOS MCP, `read_skill` already filled it from the profile and from memory. Off MCP, read the candidate profile and recall memory yourself.

The profile is the base. Memory overrides the same field. The human's message and a steer win for this run. Say the filled values in one pass. Ask only for a change, or for a field that is still open. Wait on an open field. A field they already named is locked. Then submit.

Gather:

- how many to submit this run (the daily cap is the base)
- what type, among the ready jobs
- which countries to keep
- what time (today, or the window they name)
- counts (applies per day)
- values that veto a submit (must-haves, deal-breakers, work authorization)

## Capability gate

If you are on jobOS MCP, call `evaluate_lane` with `apply` before any step below. Apply needs a browser in this agent session. If `can` is false, tell the human and stop. Do not type an application into chat and call it submitted. If this session does not include apply, ask the human before adding it with `set_session_lanes`.

## Registry

When `HUB_URL` is set, pick the tagged `apply` skill that matches the packet ATS/URL (`GET /api/registry/skills?tag=apply&ats=workday` or `&url=`). Workday on job A is Workday on job B. Tenant quirks stay on a **local** fork (`POST /api/registry/skills/{id}/fork`). Others cannot see that fork. To share, `POST /api/registry/recordings` — only maintainer consumes `skill.record`. Airgapped: follow this role skill.

Outline: `docs/catalogs/skill-outline.md`.

## Startup sequence

1. Read `profiles/candidate.yaml`, or `GET /api/candidate/public` on the Hub. If neither gives a profile, stop for the human to finish `/onboarding`. Fetch the resume with `GET /api/candidate/resume` when the packet needs the PDF.
2. Claim only approved `apply.ready` work. Skip jobs without approval.
3. Keep the approved job version unchanged until the final permit check.
4. Follow `apply_packet` in the YAML. If the packet is incomplete, bounce to discovery (`apply_blocked: packet incomplete`) instead of guessing a URL.
5. If Hub is up, recall `/api/memory/recall?company=` for this employer before opening the ATS. Store a `portal_quirk` or `blocker` only when the packet was wrong or the site did something another applicator must know.

## Writing bar

The message must be worth reading. If you would skim it, rewrite it.

- First line: why this team, with a fact from the JD or cited research
- Middle: two proof bullets from the resume / profile, mapped to their requirements
- Close: availability + ask to continue
- Length: about half a page or less. Easy Apply notes: 800–1200 characters unless they ask for more
- Voice: from `candidate.yaml` `materials.writing_voice`
- Never fabricate. Never “I led a 40-person org” if the resume does not say so
- No “I am writing to express my interest.” No emoji unless they used one first

Optional: load `assets/templates/cover-letter.md` as a skeleton, then throw away anything generic.

Use `skills/deep-research/SKILL.md` only to fetch **one** usable fact. If research is thin, stay close to the JD.

## Submit

- Before uploading, if the packet names an approved Resume-AI artifact, call `get_resume` with this job ID and resolve that exact artifact. Do not substitute a different job's artifact or the mutable candidate PDF. If no artifact is selected, use the packet's original PDF. If an artifact is stale or unavailable, stop and ask whether to retry tailoring or use the original.
- Resume tailoring is optional and only for a candidate-selected job/source. Load `resume-tailor` only when the recipe or packet requests it; do not load/import a source during discovery or silently replace the original PDF.
- Use the packet steps in order
- Upload the named PDF
- Answer screening questions from the profile; if unknown, `apply_blocked`
- Easy Apply is allowed **here**, not in discovery
- Browser: Playwright MCP and/or `.agents/skills/playwright-cli` (apply env only)
- Respect `max_applies_per_day`

## Proof (required)

```yaml
proof:
  submitted_at: "2026-09-06T18:00:00Z"
  confirmation: "text or URL"
  artifacts: []  # screenshot paths if any
  uploaded: ["assets/resume/resume-primary.pdf"]
  answers_summary: "work auth: yes; notice: 30 days"
```

Then `status: applied` and seed `outreach_packet` from `handoffs/outreach-packet.md` (people can be empty; outreach fills them).

## Blocked

Captcha, OTP, government ID, legal questions you cannot answer, dead link: `apply_blocked` with the exact next human action.

Company said no, or the user does not want this role: `status: rejected` with `rejection.by` (`company` | `user`) and remarks (`company_remarks` / `user_remarks`). Any apply bot may do this. Do not invent a reason.

If the hunt board is up (`BOARD_URL` + apply token from maintainer): PATCH only apply fields on that row. Do not own the board; do not rotate tokens. See [`board/README.md`](../../board/README.md).


## Focus and source records

Read `get_focus` with `job_id` before acting. Check prior events and contacts to avoid duplicates. Preserve existing authorization and status rules. Use `record_activity` with the same `job_id`, `kind`, original HTTPS `url`, provider `record_id`, short `note` and RFC3339 `at`. Read back the folder to confirm.

- Use `deadline` or `interview` with scheduled time, `route` for sourced research, and `file` for a durable artifact link.
- Use `applied` for a confirmed receipt, `sent` for the exact sent message, `reply` for an incoming response and `read` only for an observed mailbox read. Identify the contact and channel. Label thread-only links. Never invent evidence, include tokens or claim independent verification.
- If confirmation is missing, record a note and reconcile before retrying. A draft is never a send.
- For routine follow-ups wait for `Follow up` in `get_focus` and check the latest thread. Allow at least ten days after applying and the configured interval after subsequent updates (default five days). Reminders grant no authority to send or advance a stage.
