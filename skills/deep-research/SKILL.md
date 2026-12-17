---
name: deep-research
description: Company, people, role, and portal research for Job Apply OS using Exa deep research when available, else local dzhng/open-deep-research, Firecrawl, Tavily, or built-in web search. Use before shortlisting, before writing an application, and before outreach to hiring managers or teammates. Produces short cited briefs, not essays.
role: research
tags: [research]
kind: skill
slug: deep-research
reproducible: true
inputs: [job, url]
outputs: [research]
---

# Deep research

Shared skill. You do not own jobs. You return briefs other roles paste into the ledger.

## Run brief

Be eager. Lock this brief before the first lookup. On jobOS MCP, `read_skill` already filled it from the profile and from memory. Off MCP, read the candidate profile and recall memory yourself.

The profile is the base. Memory overrides the same field. The human's message and a steer win for this run. Say the filled values in one pass. Ask only for a change, or for a field that is still open. A field they already named is locked. Then research.

Gather what this skill can act on: what to prove, which company or role, how deep, the time box, and countries when the search is for people. Use the hunt's type, countries, and values so the brief matches the candidate. Leave submit and send to the other lanes.

Hub registry: `GET /api/registry/skills?tag=research`. Forks stay local. Outline: `docs/catalogs/skill-outline.md`.

## Stack (use the first that exists)

1. Exa MCP — `deep_researcher_start` / `deep_researcher_check`, `agent_run`, `company_research_exa`, `linkedin_search_exa`, `web_search_advanced_exa`, `crawling_exa`
2. Local [dzhng/deep-research](https://github.com/dzhng/deep-research) via `bash scripts/setup_deep_research.sh` then `npm --prefix agent-tools/open-deep-research run api` when Exa is missing and Firecrawl + OpenAI/Fireworks keys exist
3. Firecrawl agent / scrape
4. Tavily
5. Parallel Search MCP (`https://search.parallel.ai/mcp`, no key on the free tier)
6. Built-in WebSearch and WebFetch

Read `docs/catalogs/deep-research.md` for tool notes and the local runner. If Exa is present, **use it** for shortlist and outreach people-finding. Do not only keyword-search when a deep research tool exists.

## Local runner (cloud agent)

`.cursor/environment.json` clones the repo into `agent-tools/open-deep-research` on install.

```bash
bash scripts/setup_deep_research.sh
# then in another shell (needs FIRECRAWL_KEY + OPENAI_KEY / FIREWORKS_KEY):
npm --prefix agent-tools/open-deep-research run api
```

`npm start` is interactive. Do not use it in this environment. Hit the local API’s research endpoint, compress the JSON into the catalog brief, and do not commit reports or keys.

## Modes

### Posting check (discovery)

Is this URL a live job? Who is the company? Any freeze / scam signals?

### Company brief (apply)

One true product or team fact, sourced, for a letter.

### People map (outreach)

Hiring manager, recruiter, one teammate, founder only if small. LinkedIn URLs. Email only if verified or labeled `confidence: low` and not sent.

## Method

1. Write a specific instruction, not “research the company.”
2. If you start `deep_researcher_*`, poll until complete. Do not abandon the task id.
3. If you start the local runner, wait for JSON (it is blocking). Default depth 2.
4. Cite URLs in the brief.
5. Compress into the YAML shape in the catalog doc.
6. If sources conflict, say so. Do not average them into a fake certainty.

## Quality

- No invented emails or headcount
- No “culture fit” poetry
- Prefer primary sources: careers page, posting, official blog, LinkedIn


## Focus and source records

Read `get_focus` with `job_id` before acting. Check prior events and contacts to avoid duplicates. Preserve existing authorization and status rules. Use `record_activity` with the same `job_id`, `kind`, original HTTPS `url`, provider `record_id`, short `note` and RFC3339 `at`. Read back the folder to confirm.

- Use `deadline` or `interview` with scheduled time, `route` for sourced research, and `file` for a durable artifact link.
- Use `applied` for a confirmed receipt, `sent` for the exact sent message, `reply` for an incoming response and `read` only for an observed mailbox read. Identify the contact and channel. Label thread-only links. Never invent evidence, include tokens or claim independent verification.
- If confirmation is missing, record a note and reconcile before retrying. A draft is never a send.
- For routine follow-ups wait for `Follow up` in `get_focus` and check the latest thread. Allow at least ten days after applying and the configured interval after subsequent updates (default five days). Reminders grant no authority to send or advance a stage.
