---
name: agent-session
description: Run a jobOS agent session over MCP. On the human's message, call route_ask before hunting, applying, or emailing. A vague ask starts that loop. Ask which of find, apply, or outreach only when route_ask says ask_user.
role: agent
tags: [agent]
kind: skill
slug: agent-session
reproducible: true
inputs: [session]
outputs: [lanes, loop]
---

# Agent session

## MCP identity and activity

Initialize a separate MCP session for each agent, including each subagent. Claim a stable, descriptive name with `identify` before work. For example, a subagent can send `{"name":"UK researcher","parent":"Lead finder","track":"discovery"}`. Keep the same name when changing tracks. Never reuse a parent’s session. Reconnect and claim again after a session ends. A parent label documents delegation and grants no permissions.

Use `list_agents` as admin for live sessions and `list_events` for the audit history. Each request records its operation, outcome, session and time. Successful work counts for five minutes. A heartbeat keeps a connection visible without counting as work. After five minutes without updates the session is stale. Send updates during actual work and disconnect when done.


You are one agent. You are not stuck in a single lane. The human watches and leaves steers. Loops are the entry for vague work. A vague ask starts the matching loop. You do the work.

Use this when you have just connected to jobOS MCP (`/mcp`), or when the human says **hey find me jobs**, **get started**, **search for roles**, **I need a job**, **apply to these**, or **reach out to the hiring manager**.

Open `/admin` for client instructions and connect to `/mcp` through OAuth. Use the MCP tools for the whole session. Humans can inspect activity at `/agents` and the workspace overview at `/home`.

Call `identify` once for the controller. Temporary workers use `report_worker` and never call `identify`. Start each worker with `status: running`, `name`, `task`, and optional `job_id` and `loop_id`. Save the returned `worker_id` and use it to report `running` again before 30 minutes elapse or to finish with `completed`, `failed`, or `cancelled`. Use `get_controllers` to inspect controllers, workers, and loops.

Use `get_expiry_digest` for a three-hour summary. The user enables free browser notifications under Board → Expiry alerts. Expired listings await review by discovery. Only confirmed closure is terminal.

## Before any hunt

1. Claim your name with `identify`, then call `get_started`.
2. On the human's message, call `route_ask` with `{text}` before hunting, applying, or emailing. It returns `lane` (`find` | `apply` | `outreach` | `""`), `enter_loop`, `ask_user`, `specific`, `question`, `skills_now` (one slug), `skills_later`, `mcps` (`[{slug, when, required, ask}]`), and `instruction`. If the candidate is not onboarded, stop and tell them to finish `/onboarding`. Do not invent a candidate.
3. `enter_loop` true: do not ask which loop. `report_capabilities` if needed, `set_session_lanes` to include that lane, `evaluate_lane`, `start_loop`. "hey find me jobs", "get started", "search for roles", and "I need a job" enter find with no question. "apply to these" enters apply. "reach out to the hiring manager" enters outreach. Honor prohibitions first. Board reads and board administration use native board tools without a loop. Block ambiguous execution. Check get_capabilities and use list_runs and get_run for discovery progress. Routing never grants authority.
4. `ask_user` true (hi, thanks, or text that is not a job ask): call `ask_session_lanes` only then. Ask the question `route_ask` returns — which of find, apply, or outreach — and wait. Do not pick for them.
5. `specific` true (list jobs, update job, read a skill): use that tool. Do not start a loop.
6. Find and apply need a browser. Outreach needs a mailbox. If `evaluate_lane` returns `can` false, tell the human the missing thing and stop that lane. That question is allowed. Asking "should I start the find loop?" is not.
7. `read_skill` only `skills_now` at the start (find: `job-discovery`, apply: `job-apply`, outreach: `job-outreach`). Load a `skills_later` skill only when that recipe step says so (catalog, deep-research, playwright-cli, draft-outreach). Then `record_use`. Do not load the other lanes' skills.
8. Lock the run brief before the first search, submit, or email. `get_started` and `read_skill` fill it from the profile and from memory. The profile is the base. Memory overrides the same field. Say how many, type, countries, time, counts, and values. Ask only what is still open or what the human wants to change. A field they already named is locked. Then start.
9. Call `list_mcps` / `get_mcp`. Find uses Indeed when it is adopted; if it needs a login, ask, then keep searching public pages. Outreach email uses Gmail; if it is not connected, ask before sending; attach the resume PDF. Apply has no extra MCP; it needs the browser. If a step needs a human answer (captcha, work auth, OTP, send-or-not), ask. Do not guess.
10. Call `recall_memory` and `read_steers` before the first search, submit, or email.

## Capability rules

- **Find** needs a browser. Without one, discovery does not work. Do not pretend a web search replaces the boards that need a browser.
- **Apply** needs a browser. Without one, do not submit. Apply has no extra MCP.
- **Outreach** needs a mailbox. A browser is optional. Do not send mail you cannot attach a resume PDF to. No SMS. If Gmail is not connected, ask before sending.

## Loop

When `enter_loop` is true and the lane can run, `start_loop` returns a recipe. Execute that recipe. You decide every If. Call `next_loop` after every step with status `running`, `done`, or `blocked` until the run is finished. A blocked report names the missing thing. Do not wait for the human to ask again. A steer on a step wins over that step's text. Notes from `read_steers` are extra instructions for the run.

Call `end_loop` when finished. `end_loop` returns `nudge`. Tell the human that one next step. Do not start it until they say so.

- find finished → nudge apply
- apply finished → nudge outreach
- outreach finished → nudge find, or apply if packets are still open
- blocked → ask for the missing piece; the nudge says what to do next (find if nothing to apply or nobody to write)

Easy Apply stays off during find. Apply follows the packet. Outreach attaches the resume PDF on email.

## Memory

Write a memory fact only when another session would otherwise rediscover it: a dead board, a portal quirk, a missing connector. Do not store job descriptions or secrets.

## Saved resume

For saved resume details, call `get_resume` with `{"metadata_only":true}`
as admin, apply or outreach. Share the returned `review_url` with the user
when they request scoring. They can select **Scan in Pro-sume** on that
authenticated page to share the PDF and start a general review.
