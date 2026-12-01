# MCP-first product

**Date:** 2026-12-01
**Status:** Design agreed in conversation. This file is the spec. No implementation is authorized by this document alone.

## Goal

A person can paste the jobOS MCP URL into their own AI and run the whole product from that chat. jobOS stores the knowledge. Their model does the talking. The board is an optional client of the same records.

One MCP connection is one job seeker's account. A partner is another AI app connected to that same account. Two apps on one account see the same jobs.

## Non-goals

- jobOS does not ship a model and does not write interview questions on the server.
- This design does not add a fourth lane. Lanes stay find, apply, and outreach.
- `review` and `resume` stay stubs.
- This design does not include a scheduler. A later slice can run these same MCP tools on a schedule the person sets, and a send still waits for their yes.
- Emailed password reset is in that same later bucket. This design adds no product mailer.
- This design has no offer-negotiation skill and does not draft counteroffers.
- Passwords are never accepted as MCP tool arguments.

## Account

The first call to `/mcp` with no token opens the OAuth page that client already uses. That page creates an account or logs an existing one in. The password is typed only on that page.

Signup is open on the hosted product. One login identifier has one account. A person may create another account with a different identifier. This design does not verify an inbox and does not merge accounts. A private self-host can still close signup with `OPEN_SIGNUP`.

The page accepts an email or a username as the account identifier. Later logins use that same identifier. An email used to create the account is copied into the profile email when that field is empty. A username leaves the profile email empty until apply or outreach needs it.

There is no inbox confirmation in front of the first session. Access-token and refresh-token lifetimes stay as they are.

When the account is created, the page shows a recovery code once. The server stores a hash of the code. The code stays valid until the person rotates it on that same page. Rotation shows the new code once and the previous code stops working. Entering the current code on that page logs them in. Using the code does not consume it.

## Current clients

People who already connected `/mcp` keep that URL and those OAuth grants. They do not reinstall the server, create a second account, or pass through signup again. An account that already has a real profile is onboarded. The next `get_started` is the brief. It does not ask the gate fields again.

This server handles one POST at a time and tells clients `tools.listChanged` is false, so an open connection does not learn about new tools until it calls `initialize` or `tools/list` again. Shipping therefore follows two rules:

- Every behavior an already-connected client must get is added to a tool that client already calls. `get_started` returns the brief, the next missing field, and an instruction that replaces "finish `/onboarding`." `route_ask` returns prep as a specific skill. `read_skill` returns the `interview-prep` body. `start_loop` refuses with the next missing field. `end_loop` returns the nudge in this spec. New response fields are additive. Existing tools gain no new required argument, so a client holding an old tool schema can still call them.
- A new tool name is only a convenience. Prep works through `route_ask` and `read_skill` before a client refreshes its tool list. The next chat, or any client that lists tools again, sees the new names. The initialize instructions string is updated so a fresh connection agrees with those tool results.

Existing jobs, profile fields, and grants stay. No grant is revoked to force a reconnect. A recovery code is created the next time that person completes the OAuth page. Until then their password and their current refresh token are what keep them in. `get_started` never returns the recovery code.

If a deploy finds two running loops in the same lane on one account, the newer loop stays and the older one ends. The next call from the older client joins the loop that stayed.

## Onboarding

The human's message is the script. Classify it in this order:

1. A question is open (the lane question, a profile field, a run-brief field, or a prep question). The message is the answer. Save it and ask the next gap, even when the answer names no lane. "Jane Doe" after a name question is the name.
2. The message contains "prep me" or "interview me". Load `interview-prep`. Do not ask the lane question and do not start a lane, even when a lane word is also present.
3. Otherwise `route_ask` is unchanged. A greeting (`hi`, `hey`, `hello`, `thanks`, `thank you`, `ok`, `okay`) asks which of find, apply, or outreach. A message that names a lane enters that lane, and the lane named first wins. "Get started", "help me get a job", "I need a job", "job hunt", "start hunting", and a generic job word such as "jobs" or "roles" enter find. Any other message that names no lane asks which lane.

No profile field is asked until step 1 or step 3 has produced a lane, or step 2 has started prep. For a lane, the server then returns exactly one missing field, plus how many required fields remain after it. The agent asks that field and saves the answer before asking the next.
- Each answer is saved immediately. A new chat resumes at the next gap.
- The board shows the full remaining list on one form and saves the same fields.
- A client that can show a native form may show the current field. The server still stores one field at a time. A native form is optional.

| Lane | Required before the lane can start |
| --- | --- |
| Find | A real name, one title, one location |
| Apply | Those, plus an email and a resume PDF |
| Outreach | Those, plus an email and a resume PDF |

The example names and the example email already rejected by the profile check stay rejected. The server refuses `start_loop` for a lane until that lane's required fields are stored. `create_job` enforces the find gate. Moving a job to `applying` or `applied` enforces the apply gate. An outreach send enforces the outreach gate. The refusal includes the next missing field, so the agent asks it and continues the same request. The agent does not invent a candidate.

The resume PDF arrives as a chat attachment when the host can pass the file to a tool. When it cannot, the tool returns an unguessable upload URL bound to the account. The 15 minutes start when the URL is minted. The URL accepts only a PDF under the existing 8MB limit. Opening it does not require a board login. A successful store consumes the URL. A rejected body does not. The agent can mint a new URL when the old one is consumed or expired. The board upload stores the same PDF.

Gmail, Indeed, and portal logins are asked when a lane reaches them. They are outside the profile gate. A question that belongs to a portal, including work authorization, is asked at that portal. Easy Apply stays off during find.

An empty board states the next profile gap, or that there are no jobs, and waits. A loop starts when the person asks for one.

## Run brief

The profile gate and the run brief are different.

After the lane's required fields are saved, the existing run brief is still said back and locked before the first search, submit, or send: how many, type, countries, time, caps, and values. A field they already filled is locked. An open field waits. Prep does not use this brief.

Answers given while locking the brief are written onto the profile:

| Brief field | Profile home |
| --- | --- |
| How many, and the caps | `constraints.max_discovers_per_cycle`, `max_shortlist_per_cycle`, `max_applies_per_day`, `max_outreach_touches_per_person`, for the caps the lane uses |
| Type | `target.titles`, `target.seniority`, `target.domains` |
| Countries | `target.locations`. Home is not a search country until they say so |
| Timezone | `identity.timezone` |
| Search window | `constraints.search_window`, a standing default. This field is new. The brief says it back on later runs |
| Values | The existing value fields: must-haves, deal-breakers, remote, company size, salary floor |

"Just this run" keeps that answer off the profile and out of memory. Before `start_loop`, it sits on the session for the lane being locked, and it expires if that session ends with no loop started. Once the loop has started, the value lives on that loop. A client that joins the loop sees it, and that client's advances use the loop's values, including a cap. The profile default does not replace them. The value expires at `end_loop`. Ending the session that captured it does not drop the value and does not end the loop.

## Opening brief

`get_started` returns a short brief. The full board is available from `list_jobs` when they ask, and on the website.

Counts:

| Group | Statuses |
| --- | --- |
| In motion | `discovered`, `enriching`, `shortlisted`, `apply_ready`, `applying`, `applied`, `outreach_ready`, `outreaching` |
| Needs you | `apply_blocked`, `chatting`, `interview`, `offer` |
| Waiting on them | `waiting` |
| Passed | `skipped` |
| Closed | `rejected`, `closed_rejected`, `closed_withdrawn`, `closed_expired` |
| Paused | Any stopped job. A stopped job is left out of in motion, needs you, waiting, passed, and closed, whatever its status is |

A shortlisted job stays in motion, including when the person wants a manual gate. The apply loop's existing claim order is unchanged. The brief does not name shortlisted jobs.

Named rows are needs-you jobs only, at most five. Each row is company, title, status, and one next step. Order is `offer`, then `interview`, then `apply_blocked`, then `chatting`. Inside a band, newest first. The brief states how many needs-you jobs were left off the five.

The default next step is:

| Status | Step the brief names |
| --- | --- |
| `apply_blocked` | Clear the blocker already written on the job |
| `chatting` | Draft the next message in that conversation |
| `interview` | Prep this round |
| `offer` | Walk through the terms stored on the job. If none are stored, ask the person to paste the offer |

They can still say "interview me" on a `chatting` job, and the skill runs. The brief keeps the default step.

One extra line names a running loop's lane and status. The paused group contributes a count.

## Loops and nudges

One loop runs per lane per account. Find, apply, and outreach may run at the same time as each other. A second client that starts a lane that is already running attaches to that loop, receives its status, and continues the same loop. The server does not create a second loop for that lane. Advances of one loop are processed one at a time. A call that arrives during an advance receives the loop status after that advance finishes, and its stale payload is not applied.

Prep is not a loop. It runs alongside any of them.

When a loop ends and a needs-you job exists, the agent speaks two sentences, in this order, and starts neither until the person agrees:

1. The top needs-you job in the order above, and its default step.
2. The lane nudge that already exists: find toward apply, apply toward outreach, outreach toward find, or toward apply when packets are still open.

When no needs-you job exists, only the lane sentence is spoken. When the loop is blocked on that same job, one sentence names the stored blocker.

Find, apply, and outreach follow the message order in Onboarding. A prep phrase is the exception stated there: that turn loads `interview-prep` and does not start a lane.

## Interview prep

`interview-prep` is one skill with two modes. "Prep me" builds the pack. "Interview me" mocks from that pack.

The person names a job, at any status, once the scraped posting text is stored on it. If they name none and exactly one job is in `chatting`, `interview`, or `offer`, that job is used. If several are there, the agent asks which. Missing posting text blocks prep until it is stored. The round type is read from the job. When the job has none, the agent asks, saves one of `screen`, `onsite`, or `later` on the job, and continues.

The tool returns excerpts from the stored posting, the matching profile lines, and the gaps between them. The host model phrases at most six questions, and only from those excerpts. "Keep going" starts another sitting of at most six. At the end of a sitting the model writes a debrief, and the server appends it to the debrief already on the job. The pack and the debrief are saved on the job. The server stores no score of the person.

The skill may also draft one forward step: confirm the interview, send a thank-you, or ask for the next conversation. The job holds the latest unsent draft. A new draft replaces the body. The draft is sent only after the person says so, from the connected AI, under the existing outreach send rules. A successful send clears the unsent draft and logs the touch the way a send already does. A failed send leaves the draft unsent.

The offer step summarizes stored terms against the profile. It does not draft a counteroffer.

Two clients saving the same job's pack: the last save wins.

## Board

The board can read and write the records a person edits: profile, resume, jobs, the prep pack, the debrief, and the unsent draft. It can show the onboarding gaps and the opening brief. It is never required to create an account, finish onboarding, start a lane, or run prep. The send stays in the connected AI. Maintainer tools stay on their existing paths.

## Implementation slices

The decisions above are one product. Build them as two slices so a plan stays reviewable:

1. Account, onboarding, the opening brief, one loop per lane, and the end-of-loop nudge.
2. `interview-prep`, the saved pack and debrief, and the unsent draft.

Slice 2 uses the brief and the nudge from slice 1. Neither slice includes the scheduler or emailed reset.

## Later

- Scheduled runs of these same MCP tools, with a send still waiting for an explicit yes.
- Emailed password reset.

## Unchanged

- The profile is the base, memory overrides the same field, and a steer or the human's message wins for the run.
- Discovery does not apply. Easy Apply stays off during find.
- The agent does not invent employers, dates, metrics, or reasons for a rejection.
- Portal work, captcha, and work-auth answers wait for the person.
- Git `ledger/` stays export-only. Hub remains the live job list.
