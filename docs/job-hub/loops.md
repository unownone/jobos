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

`evaluate_lane` still gates the lane. Find and apply need a browser. Outreach needs a mailbox.

`start_loop` starts a run and returns:

- `loop_id`, `lane`, `status`
- `instruction` — the compiled recipe (also on `step.instruction`)
- `graph` — nodes and edges
- `context` — facts, not a chosen branch
- `tick` — memory write reminder for this connection

The agent follows `instruction`. It calls `read_skill` when a step says to load a skill, and the job, memory, steer, and people tools when a step names them. It decides every If. A skill step brings a run brief filled from the profile and from memory (how many, type, countries, time, counts, values). The profile is the base. Memory overrides the same field. If that brief is already locked for the run, the agent does not ask again.

`next_loop` requires `status`: `running`, `done`, or `blocked`. A blocked report also needs `note` naming the missing thing. The Hub stores that status and returns the same recipe with fresh context.

`end_loop` still closes the run and may ask whether to skillify a new portal or apply flow.

`read_steers` returns notes saved on `/connect`. Those are extra instructions for the run. A steer typed on a step is already inside the recipe.
