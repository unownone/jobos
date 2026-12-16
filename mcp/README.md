# MCP config

Copy [`mcp.example.json`](mcp.example.json) into your client's MCP file. **Setup instructions (local vs hosted):** [`SETUP.md`](SETUP.md).

On `get_started`, Jobos may include an optional account migration prompt when Firebase migration is configured and the account owner has not linked Firebase. It points to `/login`; choosing to migrate is not required to use MCP.

Local no-key servers are launched with `bash scripts/mcp/*.sh` (`uvx` pins; job-scout clones to gitignored `agent-tools/`). Pins: [`vendor/mcp/PINNED.txt`](../vendor/mcp/PINNED.txt). Hosted snippets live in [`hosted/`](hosted/).

## Discovery (do not put Playwright or send-mail here)

1. **Exa** — deep research (strongly recommended)
2. **Firecrawl / Tavily / Parallel Search** — fallbacks (`https://search.parallel.ai/mcp` needs no key on the free tier)
3. **Indeed** — official OAuth MCP if your client can add the Indeed connector (`https://mcp.indeed.com/claude/mcp`, historically Claude). Dice (`https://mcp.dice.com/mcp`) is the same kind of opt-in: skip it when the human has not connected it.
4. **Himalayas** — `https://mcp.himalayas.app/mcp` (no key; an optional free key raises the limit)
5. **4dayweek** — `https://4dayweek.io/api/mcp`
6. **workatastartup-mcp** — `bash scripts/mcp/workatastartup.sh` (`uvx` pin)
7. **ats-jobs-mcp** — `bash scripts/mcp/ats-jobs.sh` (`uvx` pin; directory.json is in the wheel)
8. **job-scout-mcp** — `bash scripts/mcp/job-scout.sh` (clone to `agent-tools/` on first run). Do not send Adzuna through it unless the human has accepted those terms.
9. **Hiring Cafe** — public hiringcafe.com pages (not an MCP)

Local recursive research is **not** an MCP: `.cursor/environment.json` clones [dzhng/deep-research](https://github.com/dzhng/deep-research) and operators run `npm --prefix agent-tools/open-deep-research run api`. See [`docs/catalogs/deep-research.md`](../docs/catalogs/deep-research.md).

## Outreach

1. **Gmail** — drafts with PDF attachments. Cursor Cloud may already attach a Gmail MCP; otherwise Google remote `https://gmailmcp.googleapis.com/mcp/v1`
2. **Google Drive** — optional ledger overlay
3. **Google Calendar** — interview times after a real reply
4. **Hunter** — verify emails (`https://mcp.hunter.io/mcp`, `X-API-Key`)
5. **Apollo** — optional people/enrichment. Do not enable sequence tools unless the user adds that channel

## Apply only

1. **Playwright MCP** — `npx @playwright/mcp@latest` for ATS and LinkedIn Easy Apply after a packet exists

Auth stays on the machine that owns the portal (usually discovery for Indeed/Exa, outreach for Gmail). Airgapped apply bots do not need those keys.

Indeed notes: https://docs.indeed.com/mcp/
Exa notes: https://github.com/exa-labs/exa-mcp-server
Google Workspace MCP: https://developers.google.com/workspace/guides/configure-mcp-servers
Hunter MCP: https://hunter.io/mcp
Apollo MCP: https://docs.apollo.io/docs/apollo-mcp
Parallel Search MCP: https://docs.parallel.ai/integrations/mcp/search-mcp

Lists (maintainer): [`skills/lists/INDEX.md`](../skills/lists/INDEX.md).
Full inventory: [`docs/catalogs/skills-and-mcps.md`](../docs/catalogs/skills-and-mcps.md).
