# Loops

A loop is a recipe. Open **Loops** on the Hub (`/admin/loops`, next to Skills). The page shows the flow as a zoomed-out canvas. Expand it for the full-page editor: pan and zoom, add a step from the left, edit the selected step on the right, then leave to return to the overview. It loads lane skeletons from `GET /api/loops/recipes` and the active lane from `GET /api/loops/recipes/:lane`. Skill steps come from `GET /api/registry/skills` summaries. `start_loop` uses this account's saved recipe for that lane when one exists, otherwise the shipped recipe in `server/internal/agentflow/recipes/`. **Save fork** writes this lane to the Hub after confirmation. **Download graph JSON** is the node/edge file. **Copy recipe**, inside the editor, is the compiled instruction for an agent. Reset, save, import, and delete ask first. The Hub does not score jobs, pick If branches, submit forms, or send mail.

## Recipe

The compiler turns the graph into one instruction document: goal, rules, caps, and numbered steps. An If names the condition and the two destinations. A back edge says to return to an earlier step. A steer on a step wins over that step's text.

Shipped recipes live in `server/internal/agentflow/recipes/{find,apply,outreach}.json`. Find, apply, and outreach are the three lanes. Forks keep the same shape.

Caps travel inside the recipe (`max_shortlist_per_cycle`, `max_applies_per_day`, `max_outreach_touches_per_person`). The agent applies them. A missing wire, browser, or mailbox ends that lane as blocked, with the exact missing thing named.

## Run vs definition

The recipe is the definition. The in-memory `Loop` row is the run: session, `running` / `done` / `blocked` / `ended`, and an optional note. Facts the Hub already knows (shortlist count, a pending job id) ride along as `context`. They do not select the next step.

A saved recipe is stored per account (`loop_recipe:{account}:{lane}`). Only an admin of that account can save, reset, or import it, and `start_loop` on that account uses it. Another account still gets the shipped recipe. `next_loop` and `end_loop` require the MCP session that started the run.

## MCP

On the human's message, call `route_ask` with `{text}` before hunting, applying, or emailing. Loops are the entry for vague work. A vague ask starts the matching loop. The human does not have to say "start the loop."

`route_ask` returns `lane` (`find` | `apply` | `outreach` | `""`), `enter_loop`, `ask_user`, `specific`, `question`, `skills_now` (one slug), `skills_later`, `mcps` (`[{slug, when, required, ask}]`), and `instruction`.

`enter_loop` true: do not ask which loop. `report_capabilities` if needed, `set_session_lanes` to include that lane, `evaluate_lane`, `start_loop`. "hey find me jobs", "get started", "search for roles", and "I need a job" enter find with no question. "apply to these" enters apply. "reach out to the hiring manager" enters outreach. Honor prohibitions first. Board reads and board administration use native board tools without a loop. Block ambiguous execution. Check get_capabilities and use list_runs and get_run for discovery progress. Routing never grants authority.

`ask_user` true (hi, thanks, or text that is not a job ask): ask the question `route_ask` returns — which of find, apply, or outreach — and wait. Do not pick for them. `ask_session_lanes` only then.

`specific` true (list jobs, update job, read a skill): use that tool. Do not start a loop.

`evaluate_lane` still gates the lane. Find and apply need a browser. Outreach needs a mailbox. If `evaluate_lane` returns `can` false, tell the human the missing thing and stop that lane. That question is allowed. Asking "should I start the find loop?" is not. If the candidate is not onboarded, stop and tell them to finish `/onboarding`. Do not invent a candidate.

`read_skill` only `skills_now` at the start (find: `job-discovery`, apply: `job-apply`, outreach: `job-outreach`). Load a `skills_later` skill only when that recipe step says so (catalog, deep-research, playwright-cli, draft-outreach). Then `record_use`. Do not load the other lanes' skills.

Call `list_mcps` / `get_mcp`. Find uses Indeed when it is adopted; if it needs a login, ask, then keep searching public pages. Outreach email uses Gmail; if it is not connected, ask before sending; attach the resume PDF. Apply has no extra MCP; it needs the browser. If a step needs a human answer (captcha, work auth, OTP, send-or-not), ask. Do not guess. Easy Apply stays off during find.

`start_loop` starts a run and returns:

- `loop_id`, `lane`, `status`
- `instruction` — the compiled recipe (also on `step.instruction`)
- `graph` — nodes and edges
- `context` — facts, not a chosen branch
- `tick` — memory write reminder for this connection

The agent follows `instruction`. It calls `read_skill` when a step says to load a skill, and the job, memory, steer, and people tools when a step names them. It decides every If. A skill step brings a run brief filled from the profile and from memory (how many, type, countries, time, counts, values). The profile is the base. Memory overrides the same field. If that brief is already locked for the run, the agent does not ask again.

`next_loop` requires `status`: `running`, `done`, or `blocked`. A blocked report also needs `note` naming the missing thing. The Hub stores that status and returns the same recipe with fresh context.

`end_loop` closes the run and returns `nudge`. Tell the human that one next step. Do not start it until they say so.

- find finished → nudge apply
- apply finished → nudge outreach
- outreach finished → nudge find, or apply if packets are still open
- blocked → ask for the missing piece; the nudge says what to do next (find if nothing to apply or nobody to write)

`read_steers` returns notes saved on `/connect`. Those are extra instructions for the run. A steer typed on a step is already inside the recipe.
