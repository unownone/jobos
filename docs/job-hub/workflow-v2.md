# Discovery, execution approvals and native boards

## Incident replay and boundaries

Base commit 475835a. No private listings, account records, real providers or production migrations are needed for this replay.

1. In an isolated checkout of the base, copy the new TestDiscoveryConstraints function into the agentflow routing tests. From server run `go test ./internal/agentflow -run TestDiscoveryConstraints -v`. “Discovery only. No applications or outreach. Find 100 Apply Ready roles, Bengaluru onsite/hybrid or India-eligible remote, originally posted within 14 days, unpublished pay allowed. Parallel research, no recommendations before review.” selected Apply. “Create boards for my jobs: Remote, Fortune and Normal” selected Find. These are synthetic reconstructions. RouteAsk used firstLane and a generic jobs fallback. The new tests also cover a board read and an unresolved prohibition.
2. At the base run `go test ./internal/httpapi -run TestSignupOnboardJobQueueAndStream`. Its packet-complete PATCH previously allowed a worker to claim apply.ready with no separate approval. The updated test creates a human approval. TestWorkflowConnector checks denied queue pushes and permits via both transports. TestExecutionFailsClosed exercises a legacy queue record, a wrong worker and repeat consumption.
3. The old MCP start_loop uses an agent session. toolNextLoop rejects a loop with a different session ID while job storage is account scoped. This is a code path that explains the symptom. The original session history is unknown. A recipe loop remains session-local. Reconnect with list_runs and get_run, using the durable run ID rather than trying to reuse a missing loop ID.
4. The connected tool metadata inspected before implementation exposed list_jobs fields apply_url, dir, limit, offset, sort, sort_tag, status and tag. No board_id, list_boards, create_board, preview_board_assignment or assign_jobs_to_boards appeared. The base checkout had tag endpoints and no equivalent native board API. PRs #89 and #90 subsequently added saved boards, manage_board and board-aware reads on main. The reviewed connector lacked even those fields. This proves a capability gap. It does not establish which deployment or cache caused the reported discrepancy.
5. The existing shared OAuth backend serializes refresh token rotation and rejects replays. The synthetic test injects a reported oauth_409 at checkpoint time. No live connector was exercised. A dropped acknowledgement is simulated by discarding the first committed result and repeating the identical operation. A dead worker is simulated by advancing the clock past lease expiry. These tests exercise recovery contracts without killing a process or forcing an actual OAuth outage.

The SPA calls the HTTP API. MCP tools dispatch separately in callTool. Both use the same workflow commands and account-scoped store. Workers drive the recipe and take leases through these commands. The Hub does not launch autonomous search processes. Conflating saved jobs with readiness, reporting an old launch as current work and suggesting jobs prematurely are agent reporting errors. The original agent correctly avoided acting on the two wrong routes.

## Run contract

Use authenticated `GET /api/workflow/{operation}` for reads and `POST /api/workflow/{operation}` with the MCP argument object for writes and previews. Cookie writes require CSRF. Use `get_capabilities` and check the actual tools/list before using v2. Worked payloads are in [Discovery](../../skills/job-discovery/SKILL.md) and [Boards](../../skills/board-management/SKILL.md).

* Start once with start_run. Use list_runs, get_run and a stable operation_key for every logical write. Reusing a key with different arguments conflicts. After uncertain delivery repeat the identical request and read current state. A replayed receipt describes the earlier write, which can predate newer work.
* The discovery scope fixes research, staging and review permissions. Submit and send are false. Recommendations wait for completion. Each partition name represents one approved source or disjoint batch. The server verifies that the supplied evidence source equals the claimed partition. Workers must verify external evidence themselves.
* claim_partition returns the current epoch in partitions[source]. heartbeat_partition renews a two-minute lease. checkpoint_run checks ownership and epoch and commits evidence, decisions, job changes, per-job Hub events and the operation receipt together. A retry returns the receipt without duplicating events. Read GET /api/events?job_id=... for the transition history. Use failure=transient for a 1, 2, 4 second retry schedule, then a block. A connector 409 uses failure=oauth_409 and requires reconnect. While disconnected retain the last acknowledged cursor. Resolve the cause and use resume_run for a blocked or paused run. Expired work can be claimed directly. pause_run, cancel_run and revise_run invalidate leases.
* revise_run appends a brief, invalidates all previous decisions for current counters and exposes pending_ids. The conservative reassessment includes unaffected jobs. Read get_run with job_id for history and re-evaluate without searching again. Use reclassify=true and newer evidence for a new decision within a brief. Existing notes and downstream application statuses survive.
* A completed conditional decision maps to shortlisted. skipped preserves employer lifecycle. Only an explicit employer closure proves closure. Original dates are UTC calendar days, inclusive at the cutoff. Non-original or missing dates are held. Remote eligibility requires an explicit matching country code or worldwide. Pay publication is a separate filter. Usable means the worker checked the actual employer entry point. Never supply answers on the user's behalf.
* Read active for live ownership. A partition may retain a historical worker label after expiry. Counts and target refer to the run. leads_seen counts observations including repeated sightings, excluding write retries and ordinary review of staged rows. unique_saved counts canonical jobs in the run, including existing workspace matches. duplicates equals leads_seen minus unique_saved. reviewed equals apply_ready plus conditional plus skipped. pending equals unique_saved minus reviewed. A checkpoint with done=true saves the batch but keeps its partition open if any of its own rows still need review. Other partitions can finish independently. A run finishes when partitions are done and pending is zero. reason records queue_reviewed, sources_exhausted or target_met. A cancelled run records stopped_by_user. Board-wide totals use list_jobs or the All view.
* The current implementation stores JSONB workflow state under one lock per workspace and locks the workspace job rows for checkpoint or assignment writes. Research proceeds concurrently. This serializes commits and keeps receipts in the snapshot. Benchmark large, long-lived workspaces and plan receipt retention before scaling beyond the tested workload.

## Execution safety

A route, status, completed packet, or loop cannot enqueue executable work. On explicit request, get_action_approval_link returns a review URL bound to one job revision and action. The agent must give it to the human. Opening the page has no side effects. The signed-in administrator can cancel or explicitly approve. A stale link fails the If-Match check. An authenticated admin session must separately POST `/api/jobs/:id/authorize` with exactly one action, submit or send. This creates a job-version-specific approval. A changed job requires a new approval. JobOS workers claim the approved queue item and call take_action_permit or POST /api/queue/permit with the claimed id and action immediately before execution. The store checks claimant, account, lease, current job version, status and stop flag, then consumes the approval once. Lost responses require reconciliation. Legacy unapproved executable items cannot be claimed.

The repository delegates browser submissions and mailbox sends to external agents. The server enforces the jobOS authorization and queue boundary. It cannot prevent an independent browser or mail client from bypassing jobOS. Do not grant untrusted discovery workers independent send or submit credentials.

## Boards, demo and verification

Use list_boards, create_board, preview_board_assignment and assign_jobs_to_boards. They share the native job_tag_definitions and job_tags used by manage_board and the website. The board_id alias is the exact saved board name. Members in list_boards describe pins. Use list_jobs with board for the full view including automatic matches. The three-way exclusive classification requires boards without automatic filters. Create them with cleared filters or create_board. Filter GET /api/jobs or list_jobs with board_id. All has no filter. A manual removal clears a pin but automatic filters still apply. Preview returns the proposed names by job ID, changed IDs, unchanged count and unresolved arrays. An assignment must repeat the selection with the preview token. Concurrent membership changes invalidate a preview. Rules replace only rule memberships in the three named boards. Manual pins win. Multiple pins conflict. Explicitly remove an old pin to move it. Unknown mode or necessary public-listing evidence goes to exceptions. Native boards leave tags intact.

| Question | Earlier signal | Synthetic replay on /board |
|---|---|---|
| Who is working? | Worker launch or session loop | Piper working on A, then No active workers |
| What remains? | 243 saved | 168 reviewed, 75 pending, then 243 reviewed and zero pending |
| Did we hit 100? | Empty queue | Review complete, 26/100 Apply Ready, target not met |
| What happened to the last 75? | Batch completed | 1 ready, 21 conditional, 53 skipped |
| How did the boards reconcile? | Tag filters | All 243, Remote 81, Fortune 81, Normal 81 |

Run from the repository root with Go 1.22 or newer, the web dependencies, Python Playwright and Chromium available. For PostgreSQL use a fresh disposable local cluster with a Unix socket under /tmp, user jobos, database postgres and port 25439. Leave JOBOS_TEST_SOCKET unset to skip the two PostgreSQL tests. The browser runner starts its own memory-only server on a random loopback port.

```sh
(cd server && JOBOS_TEST_SOCKET=/tmp/jobpg go test ./...)
(cd server && go test -race ./...)
(cd web && npm test && npm run build)
(cd server && go build -o /tmp/jobos-final ./cmd/hub)
python3 e2e/discovery.py /tmp/jobos-final
```

The fixtures use a fixed 2026-12-14 clock for the Go replay and relative synthetic dates for HTTP and browser checks. The first 168 comprise 25 ready, 10 conditional and 133 skipped. The final totals are 26, 31 and 186. No submissions or outreach. TestWorkflowUpgradeLegacy runs v10 → v12 → v12 → v10 → v12 in its own disposable schema and checks historical notes and status after each step.

## Release checklist for an operator

No deployment or connector change is part of this branch. Back up first. Goose 00011 adds workflow_state and 00012 adds execution_receipts. Empty state requires no historical backfill. Apply both before starting the new Hub. Include the canonical skills directory and check the shared registry bodies, pack and any customized recipes. Version 1 shared GitHub seeds can refresh to version 2. Private forks require separate review.

Check a metadata-only export with `python3 scripts/check_connector.py /path/to/tools-list.json`. The reduced fixture in `e2e/fixtures/legacy-board-schema.json` contains only the observed board-related subset and should fail. TestWorkflowConnector runs both checks when Python is installed.

Republish the connector from the matching Hub version, refresh the client's tool cache, then inspect tools/list. Verify schema_version 2, list_jobs.board_id, native board tools, durable run operations and take_action_permit before enabling those instructions. Test readback in a disposable workspace. If any are missing, report the missing capability and use a compatible client. Never replace a native board with a tag.

For rollback disable executable workers and queue writes first. Prefer retaining additive tables and receipts. The legacy binary auto-enqueues on status changes and cannot safely run execution workers. The two down migrations drop the new tables and lose workflow history and consumed approvals. Only exercise those downs in a disposable environment or after exporting state and reconciling pending execution.
