# Agent flow

This is the path to use. The older invite and role API stays as a fallback.

One admin. No team collaboration is required. Agents read, find, and add skills, MCPs, and memories for the lane `route_ask` starts. Humans observe, leave steers, and do not have to re-prompt each step.

## Connect (MCP-first)

**Preferred — one OAuth MCP URL**

1. Admin opens Invites and copies the short prompt: use `{HUB_PUBLIC_URL}/mcp`, sign in if asked, name yourself, pick a track.
2. Paste a URL-only client block (Cursor, Claude, Grok, or Codex). There is no `Authorization` header and no Hub API key in MCP config.
3. The client POSTs `/mcp` without a token, gets `401` plus `WWW-Authenticate` pointing at `/.well-known/oauth-protected-resource/mcp`, and starts OAuth.
4. If the admin is already signed in, `GET /oauth/authorize` 302s to the client `redirect_uri` with a code (loopback and app schemes auto-complete; public `https` redirect URIs need one Approve click). If they are signed out, Hub sends them to `/login?next=…` and the same authorize URL finishes after login.
5. `POST /oauth/token` returns an access token (10 minutes, `expires_in: 600`) and a refresh token (30 days). Refresh rotates. Reusing an old refresh token revokes the grant. After the refresh expires, the client must send the user through `/oauth/authorize` again.
6. Browser login is a 30-day sliding session so a signed-in admin can approve agents without logging in every time. Idle 30 days means sign in again.
7. Call `identify` with a name and track, then `get_started`. Switch tracks on this same connection.

Set `HUB_PUBLIC_URL=https://ikr.one` (or `HUB_PUBLIC_HOST=ikr.one`) in production so paste snippets use the public host, not `*.run.app`.

Hub REST API keys (`jh_agt_…` / `jh_own_…`) stay for HTTP. Pasting them into MCP returns `401`. Join (`/join/{id}?s=…`) remains an HTTP fallback and is not what the Invites page offers.

## Session

One grant is one MCP connection. The agent names itself; two names on one grant mark that token as shared (delegated). Connect separately instead of sharing a refresh token.

- `identify` — name and track. Call from `get_started` and again when the track changes.
- `set_session_lanes` — include the lane `route_ask` returned (`find`, `apply`, and/or `outreach`). Switch without a human gate. `ask_session_lanes` only when `route_ask` says `ask_user`.
- `report_capabilities` — `browser` and `email`, honestly. Find and apply need a browser. Outreach needs a mailbox.
- `evaluate_lane` — if `can` is false, tell the human the missing thing and stop that lane. Unreported capabilities cannot pass. A lane that is not currently set is still allowed once capabilities pass.

## Work

`get_started` is the first tool. On the human's message, call `route_ask` with `{text}` before hunting, applying, or emailing. Loops are the entry for vague work. A vague ask starts the matching loop. The human does not have to say "start the loop." `get_started` also returns the run brief filled from the profile and from memory. The profile is the base. Memory overrides the same field. The agent says how many, type, countries, time, counts, and values, asks what is still open, and then starts.

`route_ask` returns `lane` (`find` | `apply` | `outreach` | `""`), `enter_loop`, `ask_user`, `specific`, `question`, `skills_now` (one slug), `skills_later`, `mcps` (`[{slug, when, required, ask}]`), and `instruction`.

`enter_loop` true: do not ask which loop. `report_capabilities` if needed, `set_session_lanes` to include that lane, `evaluate_lane`, `start_loop`. "hey find me jobs", "get started", "search for roles", and "I need a job" enter find with no question. "apply to these" enters apply. "reach out to the hiring manager" enters outreach. Honor prohibitions first. Board reads and board administration use native board tools without a loop. Block ambiguous execution. Check get_capabilities and use list_runs and get_run for discovery progress. Routing never grants authority.

`ask_user` true (hi, thanks, or text that is not a job ask): ask the question `route_ask` returns — which of find, apply, or outreach — and wait. Do not pick for them. `ask_session_lanes` only then.

`specific` true (list jobs, update job, read a skill): use that tool. Do not start a loop.

Find and apply need a browser. Outreach needs a mailbox. If `evaluate_lane` returns `can` false, tell the human the missing thing and stop that lane. That question is allowed. Asking "should I start the find loop?" is not. If the candidate is not onboarded, stop and tell them to finish `/onboarding`. Do not invent a candidate.

`read_skill` only `skills_now` at the start (find: `job-discovery`, apply: `job-apply`, outreach: `job-outreach`). Load a `skills_later` skill only when that recipe step says so (catalog, deep-research, playwright-cli, draft-outreach). Then `record_use`. Do not load the other lanes' skills. Call `list_mcps` / `get_mcp`. Find uses Indeed when it is adopted; if it needs a login, ask, then keep searching public pages. Outreach email uses Gmail; if it is not connected, ask before sending; attach the resume PDF. Apply has no extra MCP; it needs the browser. If a step needs a human answer (captcha, work auth, OTP, send-or-not), ask. Do not guess.

`start_loop` returns the recipe for that lane. The agent executes it and decides every If. `next_loop` reports `running`, `done`, or `blocked` (a blocked report names the missing thing). Each `next_loop` needs a `write_memory` since the last tick or `memory_report.nothing_new`. Call `end_loop` when the run is finished. `end_loop` returns `nudge`. Tell the human that one next step. Do not start it until they say so. Find finished nudges apply. Apply finished nudges outreach. Outreach finished nudges find, or apply if packets are still open. Blocked: ask for the missing piece; the nudge says what to do next (find if nothing to apply or nobody to write). Easy Apply stays off during find. See [`loops.md`](loops.md).

`read_skill` prefixes the playbook with the capability gate. `record_use` stores which skill or MCP the agent actually used. `recall_memory` / `write_memory` are the memory pods. `read_steers` returns notes the admin saved on `/connect`.

Parity tools (mirror Hub HTTP): jobs (`list`/`get`/`create`/`update`/`delete`/`stop`/`pause`/`resume`), queue (`push`/`claim`/`ack`/`nack`/`mine`/`list`), memory (`recall`/`list`/`write`/`patch`/`move`/`delete`/`solidify`/`pods`), candidate (`get`/`put`/`status`/`resume get|put`), invites (`list`/`create`/`revoke`), agents (`list`/`create`/`rotate_agent_key`/`disable`), users (`list_users`), dashboard, registry (`skills` list/get/create/patch/fork, `mcps` list/get, recordings list/get/create/proctor/promote/decline, `seed_registry`), people (`list`/`create`/`get`/`update`), messages (`list`/`create`/`read`), presence (`list`/`get`/`heartbeat`), hygiene (`hygiene`/`vacuum`/`import_jobs`), packs (`skills_zip`/`rebuild_pack`), metrics (`add_token_burn`/`list_token_burns`/`token_burn_summary`), A2A (`a2a_directory`/`list_peers`/`create_peer`/`send_peer`), streams (`poll_events` ≈ `/ws` + `/api/stream`), events, meta, export_ledger, whoami, onboarding.

## Human page

`/connect` is admin-only. It shows the MCP URL, connected clients, lanes, capabilities, loops, skill use, and a steer box. Revoke drops the grant.

`GET /api/agent/status`, `POST /api/agent/steers`, `POST /api/agent/grants/{id}/revoke`.
