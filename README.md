<p align="center">
  <img src="web/public/jobos.svg" width="80" alt="jobOS beetle mark" />
</p>

<h1 align="center">jobOS</h1>

<p align="center"><strong>Job search, coordinated by your AI.</strong></p>
<p align="center">An open-source, MCP-native workspace for finding the right roles, preparing thoughtful applications and managing follow-ups. Bring your own AI and keep the entire job search in one place.</p>

<p align="center">
  <a href="https://jobs.ikr.one/"><strong>Open jobOS</strong></a> ·
  <a href="https://ikr.one/jobos/">Product overview</a> ·
  <a href="#self-host-jobos">Self-host</a> ·
  <a href="#connect-your-ai">Connect your AI</a>
</p>

<p align="center">
  <a href="https://github.com/unownone/jobos/actions/workflows/ci.yml"><img src="https://github.com/unownone/jobos/actions/workflows/ci.yml/badge.svg" alt="CI status" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="MIT License" /></a>
  <a href="https://jobs.ikr.one/mcp"><img src="https://img.shields.io/badge/MCP-OAuth-2f6e57" alt="MCP with OAuth" /></a>
</p>

## Why jobOS?

Finding a job involves more than searching job boards. You need to understand a role, decide whether it's a fit, prepare an application, submit it, and remember who to follow up with. Individual AI chats lose that context.

jobOS gives your AI agents a shared workspace, a candidate profile, a live job pipeline, and reusable playbooks. The agent does the work with tools you authorize; the Hub coordinates it and preserves the state. Your next session can pick up where another left off.

- **Bring your own AI.** Connect a compatible Model Context Protocol (MCP) client. The Hub coordinates work; your client supplies the model and the connected tools.
- **Discover roles that fit.** Research openings, check the candidate's requirements, shortlist opportunities and prepare an application packet before submission.
- **Apply with intent.** Pick up an application from its packet, tailor the writing, record submission evidence and surface blockers instead of blindly auto-applying.
- **Follow up deliberately.** Prepare relevant email or LinkedIn outreach, attach the appropriate résumé when authorized, and track touches and replies.
- **Coordinate multiple agents.** Claim work from shared queues, use expiring leases, report worker status, and see what is running or blocked.
- **Keep the search organized.** Review your board, candidate profile, job statuses, agent activity, reusable skills and durable memory in one workspace.

The goal is quality and continuity, not sending the highest number of applications. Discovery never submits an application; agents must not invent candidate details or treat routing as authority to act.

## Get started

1. Open [jobs.ikr.one](https://jobs.ikr.one/) and sign in or create an account.
2. Complete onboarding with your actual background, preferences, target roles and résumé.
3. Open [AI integrations](https://jobs.ikr.one/admin) and connect your MCP client.
4. Tell your AI what you want it to do. Example prompts:

   - “Find 15 backend engineering roles that match my preferences. Save a shortlist, but don't apply.”
   - “Review my application-ready jobs and apply to the ones I approve. Record confirmation or tell me what's blocking each one.”
   - “Show me applications that would benefit from a follow-up. Draft a short message for each.”

5. Follow progress in your [workspace](https://jobs.ikr.one/home), [job board](https://jobs.ikr.one/board) and [agent activity](https://jobs.ikr.one/agents).

The workspace and candidate information require sign-in. A brand-new installation also has a one-time first-operator bootstrap process.

## Connect your AI

**Remote MCP:** `https://jobs.ikr.one/mcp`

The integrations screen provides configuration snippets for Cursor, Claude, Grok and Codex. Add the remote URL in an MCP-capable client that supports OAuth, sign in when prompted and approve the connection. Don't paste access tokens into the configuration or commit credentials to a repository.

For example, the server entry for a compatible JSON-based MCP client is:

```json
{
  "mcpServers": {
    "jobos": {
      "url": "https://jobs.ikr.one/mcp"
    }
  }
}
```

Different clients use different configuration formats. Use the matching snippet in [AI integrations](https://jobs.ikr.one/admin). Browser-enabled discovery/application work requires a browser tool in the agent's environment; email outreach requires an authorized mailbox. Connecting MCP alone does not grant either capability.

### For agents

The live Hub publishes the protocol and the agent playbook. Fetch these instead of scraping the workspace UI or cloning a second copy of the job state.

```sh
export HUB_URL=https://jobs.ikr.one
curl -fsS "$HUB_URL/llms.txt"
curl -fsS "$HUB_URL/agents.txt"
```

After OAuth, follow the [agent integration guide](docs/job-hub/agent.md): identify the controller, route the user's request, evaluate capabilities, load only the relevant skills, claim work, and report outcomes. The live skills and MCP registry is authoritative; the files in this repository are its starting material.

## The job search pipeline

```mermaid
flowchart LR
    A["Candidate profile"] --> D["Discover & research"]
    D --> S["Shortlist"]
    S --> P["Application-ready packet"]
    P --> X["Apply & record proof"]
    X --> O["Outreach & follow-up"]
    O --> I["Interviews & outcomes"]
    X -. blocker .-> B["Needs attention"]
    B -. resolved .-> P
```

One agent can run the workflow sequentially, or several can take distinct parts of the same pipeline.

| Role | What it owns |
| --- | --- |
| Discovery | Finding, enriching and scoring roles; shortlists and application packets. No application submission. |
| Application | Preparing and submitting from a packet, recording evidence, reporting blockers. |
| Outreach | Email and LinkedIn follow-up using the approved context. No SMS or unsolicited bulk spam. |
| Maintenance | Tool and skill registry, shared playbooks, Hub and queue hygiene; not job sourcing. |

**Current boundaries:** dedicated deployed agents, review and résumé-specialist tracks are future work, not shipped independent roles. The client supplies the model and execution environment. Read the [workflow contract](docs/process.md) and [role guide](docs/roles.md) for ownership, permitted actions and status transitions.

## Résumés and applications

Keep your candidate PDF available for application and outreach agents. [Resume AI](https://resumes.ikr.one/) is our companion open-source project for building and managing editable résumés; [learn more](https://ikr.one/resume/) or [explore its source](https://github.com/unownone/resume-ai).

jobOS also includes an optional, deployment-configured Resume AI integration. When enabled, it supports account linking and private résumé forks, selection and explicit user approval before use. No external sync is required to keep using an ordinary PDF. See the [integration guide](docs/job-hub/resume-ai.md) for setup and current implementation boundaries.

## Architecture

```mermaid
flowchart TD
    U["Candidate / operator"] --> W["Web workspace · React + TypeScript"]
    C["AI client · browser / mailbox / research tools"] -->|"OAuth + MCP"| H["jobOS Hub · Go API"]
    W --> H
    H --> P[("PostgreSQL · jobs, queues, registry, memory")]
    H --> F["Blob store · résumé and artifacts"]
    H -. exports .-> Y["YAML ledger snapshot"]
```

The Hub is the source of truth. Jobs, queue leases, registry entries and memory are namespaced by account; files use the configured blob storage. PostgreSQL provides durable live state, with filesystem or S3-compatible blob storage and optional cache configuration. The Git ledger is an export snapshot, not a second live database. Agents don't need a working copy of this repository.

Read [architecture](docs/architecture.md), [runtime](docs/runtime.md), [multi-tenant design](docs/job-hub/multi-tenant.md) and [agent-to-agent communication](docs/job-hub/a2a.md).

## Self-host jobOS

The simplest way to try jobOS is the [hosted workspace](https://jobs.ikr.one/). Run your own Hub if you prefer to control hosting, data, integrations and deployment configuration.

Prerequisites: Git, Docker Engine/Desktop and Compose v2.

```sh
git clone https://github.com/unownone/jobos.git
cd jobos
export HUB_PUBLIC_URL=http://127.0.0.1:8787

# Start PostgreSQL and apply the schema before starting the Hub.
docker compose --profile migrate run --rm migrate
docker compose up -d --build
```

Open [http://127.0.0.1:8787](http://127.0.0.1:8787). Check the logs for the one-time admin signup URL on a fresh instance, then finish onboarding. This root Compose file serves the web workspace and API together on port 8787 with bundled PostgreSQL and named volumes. For a split development setup, use `docker-compose.split.yml` (web 8080, API 8081) and configure its data services.

```sh
curl -fsS http://127.0.0.1:8787/health
docker compose logs -f hub
```

For an internet-facing installation, configure HTTPS, strong database credentials, an exact public origin, secure deployment secrets and backups before exposing it. The default development credentials are not suitable for production.

- [Installation and hosting](docs/install.md): deployment options, databases and first-run setup.
- [Coolify](docs/coolify.md): persistent Compose hosting.
- [Cloud Run](docs/deploy.md): Cloud Build and migration job.
- [Runtime configuration](docs/runtime.md): storage drivers and deployment modes.

## Develop and contribute

The Hub is written in Go 1.22, with a TypeScript/React client and the [Destiny](https://github.com/unownone/destiny) design system.

```sh
# API tests
make test

# Web build and tests, from the repository root
sh web/scripts/fetch-destiny.sh
cd web
npm ci
npm run build
npm test
npx playwright install chromium
npm run test:destiny
```

Use Node 24.24.0 and npm 11.21.3 to rebuild the pinned Destiny package. The fetch script checks the public source and package integrity against pinned digests; Docker builds include the same process. See [DESIGN.md](DESIGN.md) for the exact build and UI verification requirements.

| Location | Purpose |
| --- | --- |
| [`server/`](server/) | Go API, MCP endpoints, queues and persistence |
| [`web/`](web/) | React workspace and Destiny component integration |
| [`skills/`](skills/) | Role playbooks and registry seed content |
| [`docs/`](docs/) | Architecture, installation, agent and operator guides |
| [`mcp/`](mcp/) | Connector examples and setup |
| [`handoffs/`](handoffs/) | Application and outreach packet templates |
| [`ledger/`](ledger/) | Air-gapped/export-only workflow |

See open [issues](https://github.com/unownone/jobos/issues) for ways to contribute. For agent changes, start with [AGENTS.md](AGENTS.md), [agent playbooks](docs/job-hub/agent.md) and the [operator guide](docs/job-hub/human.md). Use synthetic candidates and test data in contributions; do not commit private résumés, credentials, live job ledgers or contact details.

## Explore the ecosystem

| Project | Live product | Learn more |
| --- | --- | --- |
| jobOS — AI-coordinated job search | [jobs.ikr.one](https://jobs.ikr.one/) | [ikr.one/jobos](https://ikr.one/jobos/) |
| Resume AI — MCP-native résumé builder | [resumes.ikr.one](https://resumes.ikr.one/) | [ikr.one/resume](https://ikr.one/resume/) |

jobOS is released under the [MIT License](LICENSE). Built by [Imon Kalyan Roy](https://ikr.one/) and contributors.
