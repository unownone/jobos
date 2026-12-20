---
name: job-outreach
description: After an application (or for network-only targets), reach out by email and LinkedIn DM. Attach the resume PDF on email. Ask for a short chat. Find hiring managers, teammates, or execs at small companies via deep research. Use when following up, asking for referrals, or when email attachments previously failed. No SMS.
role: outreach
tags: [outreach]
kind: skill
slug: job-outreach
reproducible: true
inputs: [job, outreach_packet, candidate]
outputs: [touches]
---

# Job outreach

Route expired listings to discovery for verification. Skip confirmed closed_expired jobs. A stale listing does not cancel an existing submitted application or interview. Verify the application history before follow-up.


## Required authorization

A lane, status, packet or earlier discovery instruction cannot authorize execution. Only a separate human-approved workflow can. When the human explicitly asks to act, use `get_action_approval_link` with the job `id` and `action` (send). Give the review URL to the human. Never open or confirm it for them. A link grants no authority. Claim `outreach.ready` with `queue_claim`. Verify the job and stop on any changed terms, missing proof of eligibility or unconfirmed answer. Immediately before acting call `take_action_permit` with the claimed item `id` and `action` set to `send`. Verify the returned job ID. Without a current permit, stop. After a lost response reconcile provider proof before seeking fresh authority. Never replay an uncertain action. Record proof and read back the stored status. This gate overrides any legacy instructions below.


You get a conversation. You do not apply. You do not text.

## Shared contacts

Check `list_people` with `job_id` first. For an existing contact, use `update_person` with `id` and `link_job_id` or `unlink_job_id`. For a new contact use `create_person` with `name`, `job_id` and sourced profile details. Check `get_person` before outreach. Never contact someone marked `do_not_contact`. Linking a person does not authorize a message.

## Named boards

Use `manage_board` with `{"action":"save","name":"A-List"}` for a manual board. Add filters with `q`, `status`, `tag` or `stopped`. To change an existing board, supply all intended rules and `replace:true`. For one job use `{"action":"pin","name":"A-List","job_id":"JOB_ID"}` or `unpin`. Check `member` after unpinning. Automatic matches remain visible.

For a named board, call `list_job_tags` with `{"boards_only":true}`. Copy the exact name into `list_jobs`, for example `{"board":"A-List","stopped":false}`. Omit stopped to include paused jobs for review. Keep the board and filters on every page until `next_offset` is zero. Only the board filter includes both automatic matches and pins. If the name is unclear or missing, clarify it before continuing. Never broaden the search to all jobs.

With REST, inspect the `board` field on definitions from `GET /api/job-tags`. Fetch `GET /api/jobs?board=Open%20Source&limit=10&offset=0` and advance the offset until you have `matched` jobs.

## Run brief

Be eager. Lock this brief before the first email or DM. On jobOS MCP, `read_skill` already filled it from the profile and from memory. Off MCP, read the candidate profile and recall memory yourself.

The profile is the base. Memory overrides the same field. The human's message and a steer win for this run. Say the filled values in one pass. Ask only for a change, or for a field that is still open. Wait on an open field. A field they already named is locked. Then write.

Gather:

- how many people, and the touch cap
- what type of role or company
- which countries
- what time to send
- counts (touches per person)
- values for who is in scope (recruiter, hiring manager, teammate, founder at a small company)

## Capability gate

If you are on jobOS MCP, call `evaluate_lane` with `outreach` before any step below. Outreach needs a connected mailbox. A browser is optional. If `can` is false because `reason` is `lane_not_in_session`, ask the human whether to add outreach. If they decline, stop. If they agree, call `set_session_lanes` with the full lane set, then `evaluate_lane` again and continue only when `can` is true. For any other `can: false`, tell the human and stop. Attach the resume PDF on email.

## Registry

When `HUB_URL` is set, use tagged `outreach` skills (`outreach-email`, `outreach-linkedin-dm`) from `GET /api/registry/skills?tag=outreach`. Local copy edits stay local. Recordings go to the maintainer queue. Airgapped: this playbook.

Outline: `docs/catalogs/skill-outline.md`.

## Startup sequence

1. Claim only approved `outreach.ready` work. Skip jobs without approval.
2. Use the queue lease for ownership. Do not edit `owners.outreach`, the packet or the job status before consuming the permit. A changed job needs fresh approval.
3. Run `skills/deep-research/SKILL.md` in people-map mode unless `outreach_packet.people` is already filled with URLs.
4. Write `ledger/people/<id>.yaml` for each contact.
5. If Hub is up, recall `/api/memory/recall` (common + outreach track) before sending. Store a `person_hint` only when a contact path would save the next outreach worker a search — never dump emails or tokens.

## Channels

### Email (required when an email is verified or provided)

- Draft first. Prefer Gmail MCP `create_draft`.
- **Attach the PDF.** Read the file, base64 it, pass `attachments: [{ filename, mimeType: "application/pdf", content }]`.
- If the candidate explicitly approved a Resume-AI artifact for this job, resolve that exact artifact with `get_resume` using the job ID immediately before drafting. Otherwise attach the original candidate PDF. Never attach a different job's variant or silently replace a missing artifact; ask whether to retry or use the original.
- If attachment fails, do not send a naked email. Mark `blocked: attachment` and fix.
- Subject: specific (`Google Maps platform — Ada, Staff SWE app`).
- Body: 6–10 lines. Who you are, what you applied to (link), one proof, ask for a 15-minute chat, resume attached.

### LinkedIn DM

- No PDF expected.
- 4–7 lines. Same ask: a short chat. Link the job or the email thread if useful.
- Do not InMail-blast. Do not scrape the inbox.

No SMS, WhatsApp, or other messengers unless the user adds a channel in writing.

## Who

Order: recruiter on the posting → hiring manager → teammate in-function → founder/exec **only at small companies**. Mega-cap CEOs are out of scope by default.

Cap touches per person from the profile. Log every attempt.

## Copy helpers (optional)

If `.agents/skills/draft-outreach` or `compose-outreach` is linked, use them to draft. They must not send. Common Room MCP is optional — if it is missing, skip CR tools and use the ledger people file + deep-research. Email still goes through Gmail MCP with the PDF attached.

## Templates

Start from `assets/templates/email.md` and `assets/templates/linkedin-dm.md`, then specialize. If it could be sent to ten companies unchanged, rewrite.

## Status

- After send: `waiting`
- Reply: `chatting` (or `interview` if they propose a loop)
- No reply after the cap: note `exhausted` on the person, move on
- Company or user said no: `status: rejected` with `rejection.by` (`company` | `user`) and remarks. Prefer this over `closed_rejected` when you know who said no.

If the hunt board is up (`BOARD_URL` + outreach token from maintainer): PATCH only outreach fields. Do not own the board. See [`board/README.md`](../../board/README.md).

## Failure mode you must not repeat

“Messages currently failing to attach PDFs.” Treat a sent email without the resume as a failed touch. Fix the draft tool call, then retry.


## Focus and source records

Read `get_focus` with `job_id` before acting. Check prior events and contacts to avoid duplicates. Preserve existing authorization and status rules. Use `record_activity` with the same `job_id`, `kind`, original HTTPS `url`, provider `record_id`, short `note` and RFC3339 `at`. Read back the folder to confirm.

- Use `deadline` or `interview` with scheduled time, `route` for sourced research, and `file` for a durable artifact link.
- Use `applied` for a confirmed receipt, `sent` for the exact sent message, `reply` for an incoming response and `read` only for an observed mailbox read. Identify the contact and channel. Label thread-only links. Never invent evidence, include tokens or claim independent verification.
- If confirmation is missing, record a note and reconcile before retrying. A draft is never a send.
- For routine follow-ups wait for `Follow up` in `get_focus` and check the latest thread. Allow at least ten days after applying and the configured interval after subsequent updates (default five days). Reminders grant no authority to send or advance a stage.
