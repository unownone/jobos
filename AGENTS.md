# Agent operating rules

## MCP support

Every user-facing feature must be accessible through jobOS MCP unless the user explicitly requests an exception. Cover reads and writes, role checks, validation, and verification. Extend existing tools where practical. Update the advertised schemas, routing and relevant skills. Test the workflow through MCP, including the compact catalog when applicable.

You are working in **jobOS**, a job harness — the only harness you need to find a job. It can be distributed among multiple agents for an efficient loop and better recon.

If Hub is up, start with curl (not a browser):

```bash
curl -sS "$HUB_URL/llms.txt"
curl -sS "$HUB_URL/agents.txt"
```

Always use registry skills/MCPs (`GET /api/registry/skills` after join; lists are 10 summary rows — fetch `GET /api/registry/skills/:id` for the body). If you use something outside the registry, record it and add a memory fact. Maintainer owns `skill.record`.

## Preferred path

If you are connected to jobOS MCP (`/mcp`), you are one agent. You are not stuck in a single lane.

1. Call `identify` with your stable name and track. Every subagent needs its own session and name. Set `parent` to the lead name. Repeat with the same name on track changes.
2. Call `get_started`.
3. On the human's message, call `route_ask` with `{text}` before hunting, applying, or emailing. It returns `lane` (`find` | `apply` | `outreach` | `""`), `enter_loop`, `ask_user`, `specific`, `question`, `skills_now` (one slug), `skills_later`, `mcps` (`[{slug, when, required, ask}]`), and `instruction`. `enter_loop` true: do not ask which loop. `report_capabilities` if needed, `set_session_lanes` to include that lane, `evaluate_lane`. "hey find me jobs", "get started", "search for roles", and "I need a job" enter find with no question. "apply to these" enters apply. "reach out to the hiring manager" enters outreach. Honor prohibitions first. Board reads and board administration use native board tools without a loop. Block ambiguous execution. Check get_capabilities and use list_runs and get_run for discovery progress. Routing never grants authority. `ask_user` true (hi, thanks, or text that is not a job ask): ask the question `route_ask` returns — which of find, apply, or outreach — and wait. Do not pick for them. `ask_session_lanes` only then. `specific` true (list jobs, update job, read a skill): use that tool. Do not start a loop. Find and apply need a browser. Outreach needs a mailbox. If `evaluate_lane` returns `can` false, tell the human the missing thing and stop that lane. That question is allowed. Asking "should I start the find loop?" is not. If the candidate is not onboarded, stop and tell them to finish `/onboarding`. Do not invent a candidate.
4. `start_loop` returns a recipe. `read_skill` only `skills_now` at the start (find: `job-discovery`, apply: `job-apply`, outreach: `job-outreach`). Load a `skills_later` skill only when that recipe step says so (catalog, deep-research, playwright-cli, draft-outreach). Then `record_use`. Do not load the other lanes' skills. When a skill is picked up, lock the run brief first: the profile is the base, memory overrides the same field, and you confirm how many, type, countries, time, counts, and values. Ask only what is still open, then start. Call `list_mcps` / `get_mcp`. Find uses Indeed when it is adopted; if it needs a login, ask, then keep searching public pages. Outreach email uses Gmail; if it is not connected, ask before sending; attach the resume PDF. Apply has no extra MCP; it needs the browser. If a step needs a human answer (captcha, work auth, OTP, send-or-not), ask. Do not guess. Execute the recipe. Keep calling `next_loop` with status running, done, or blocked. Write a key fact each tick (or `memory_report.nothing_new`). Call `end_loop` when the run finishes. `end_loop` returns `nudge`. Tell the human that one next step. Do not start it until they say so. Find finished nudges apply. Apply finished nudges outreach. Outreach finished nudges find, or apply if packets are still open. Blocked: ask for the missing piece; the nudge says what to do next (find if nothing to apply or nobody to write). Easy Apply stays off during find.
5. Read `skills/agent-session/SKILL.md`.

The human observes and steers at `/connect`. The older invite-key lanes below still work when you joined that way. Prefer MCP when both are available. Contract: `docs/job-hub/agent-flow.md`.

## Identity

1. Read `profiles/candidate.yaml` **or** Hub `GET /api/candidate/public`. If it is missing / `present: false`, stop for the human to finish `/onboarding`. Copy `profiles/candidate.example.yaml` only as a template. Do not invent a candidate.
2. Read `docs/process.md` if you have not already this session.
3. Claim a role from `docs/roles.md`. Write the claim on Hub presence / invites, not git `ledger/INDEX.md`.
4. If Hub is live, `GET /api/memory/recall` (or read `memory` on the first heartbeat) before searching or claiming work.

If the user says you own everything, that vague ask enters one loop through `route_ask`. The next track starts only after `end_loop` returns `nudge` and the human agrees. Never Easy Apply during discovery. Do not invent a candidate. Maintainer is a fourth owner and is **seldom** used; run it when the skill/MCP inventory, the Hub registry, or the proctor queue is the work, not mid-search.

## Role picker

| If the user says | Load |
| --- | --- |
| discover, source, shortlist, find jobs | `skills/job-discovery/SKILL.md` |
| apply, submit, cover letter, easy apply | `skills/job-apply/SKILL.md` |
| outreach, email, LinkedIn DM, referral, hiring manager | `skills/job-outreach/SKILL.md` |
| find skills, find MCPs, skillhub, skills.sh | `skills/skill-and-mcp-catalog/SKILL.md` |
| research the company, find the hiring manager, deep research | `skills/deep-research/SKILL.md` |
| maintain, update skills, manage catalog, skill lists, hunt board, skill registry, proctor | `skills/skill-maintainer/SKILL.md` |
| review / resume | Coming soon. Do not load a skill. Do not claim. |

The find loop loads `job-discovery` now. Load `skill-and-mcp-catalog`, or a tagged source skill (`GET /api/registry/skills?tag=source`), only when that recipe step says so. The apply loop loads `job-apply` now; a tagged apply skill (`?tag=apply`, ATS / site) loads only when that recipe step says so. The outreach loop loads `job-outreach` now; a tagged outreach skill (`?tag=outreach`, channel) loads only when that recipe step says so. Airgap falls back to the role `SKILL.md` plus `skills/starters/` when that step says so.

If the work is **updating the skill tree itself** (lists, mcp.example.json, pruning dead tools), **operating the hunt board**, or **the skill registry + proctor queue** (`skill.record`), that is the seldom-used **maintainer** role, not discovery. Maintainer owns the registry and consumes `skill.record`.

**Coming soon (stubs only, do not claim):** `review` (feedback on profile/resume and shortlisted jobs) and `resume` (ATS-friendly tailoring). They are not owners and are not Hub invite tracks.

## Hard rules

- Do not fabricate experience, employers, dates, or metrics.
- Do not apply during discovery. Easy Apply counts as applying.
- Do not send SMS, WhatsApp, or InMail sequences unless the user explicitly adds that channel later. Default channels are **email** and **LinkedIn DMs**.
- Do not dump credentials into the ledger or the hunt board repo files. Put secrets in gitignored files (`board/.env`, `board/tokens.local.json`).
- Do not scrape authenticated pages you do not have an account for.
- Prefer official APIs, public JSON feeds, and public career pages.
- Attach PDFs on **email**. LinkedIn DMs usually cannot take a PDF; send a short note and ask for a chat, and point at a resume link if you have one.
- Every state change gets a Hub event (`POST`/`PATCH` jobs) and a row on the tenant job. Git `ledger/` is export-only.
- Any patch role (discovery, apply, outreach, admin) may set `status: rejected` with `rejection.by` (`company` | `user`) and remarks. Do not invent a reason.
- Local skills are **per-bot**. Do not load, copy, or promote another bot’s `scope=local` skill.
- Only maintainer consumes `skill.record` and promotes after proctor. Discovery / apply / outreach may enqueue recordings; they must not ack them into shared.
- If Hub is up (`HUB_URL` / `BOARD_URL`): **recall memory every round** (`GET /api/memory/recall` and the `memory` card on heartbeat / queue claim). Store only durable facts (portal quirks, blockers, dead tools). Do not dump transcripts, JDs, or secrets. Pods: worker (private) / track (shared on the lane) / common. Track/common facts that should become playbooks: `POST /api/memory/items/{id}/solidify`. Docs: [`docs/job-hub/memory.md`](docs/job-hub/memory.md).

## Ledger writes

Canonical record: Hub DB (`GET /api/jobs`). Git `ledger/jobs/<id>.yaml` is export-only.

- Create a new job through Hub APIs when discovering.
- Update in place for status, packets, and notes.
- Events append in Postgres (`/api/events`).
- `GET /api/export/ledger` writes a snapshot when you need git/airgap.

If two bots touched the same file, keep both packets, do not delete the other role’s fields, and leave a `conflicts` note.

## Voice

Applications and outreach should be specific, short, and worth reading. No “passionate synergistic self-starter.” Proof over adjectives. Match the company’s language only when it is already in the posting or in sourced research.

## When blocked

Write `apply_blocked` or a `blocked` note with the exact missing thing (login, work auth question, missing PDF, captcha, portal down). Do not pretend you submitted.

## Job Hub (if `HUB_URL` or `BOARD_URL` is set)

Use the Hub as the **live** job list (heartbeat, queue claim/ack, board APIs) and the **live skill registry** (`GET /api/registry/skills`). Do not treat git `ledger/` as a second live board for that run. Do not clone the hunt repo for skills — fetch `/api/onboarding` and the pack zip, then select tagged skills from the registry. Operator: [`docs/job-hub/human.md`](docs/job-hub/human.md). Agent: [`docs/job-hub/agent.md`](docs/job-hub/agent.md). **Maintainer ≠ discovery.** Maintainer consumes `skill.record` and promotes after proctor. Never Easy Apply on the discovery track. If `profiles/candidate.yaml` is missing, stop for the human; do not invent a candidate.
