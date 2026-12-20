# Resume-AI in jobOS

Implementation and deployment notes

The bridge is disabled by default. The hosted jobOS MCP handles account linking and agent calls. Standalone Resume-AI MCP setup is optional. This first release runs on **one Hub replica**. Pending OAuth transactions, owner locks and refresh serialization are process-local. Restarting during linking requires a fresh attempt. Use shared transactions and distributed locking before scaling out.

## Enable on staging

1. Deploy the matching Resume-AI changes first. Verify that D1 has the new oauth_account_labels table from server/oauth.sql. Configure JOBOS_RESUME_TRANSFER_ORIGINS with exact comma-separated HTTPS jobOS origins. Set JOBOS_RESUME_TRANSFER_SECRET to an independent high-entropy secret of at least 32 bytes on both services. Keep secrets in deployment secret storage.
2. Configure the Hub with HUB_PUBLIC_URL set to the exact HTTPS origin and RESUME_AI_ORIGIN set to the provider origin. Set RESUME_AI_SECRET_KEY to a separate base64-encoded 32-byte key for encrypted OAuth records. Persist the Hub blob store and back up its encryption key securely. Dynamic registration is supported. For pre-registration set RESUME_AI_CLIENT_ID and allow the callback path below.
3. Set RESUME_AI_ENABLED=true. Rebuild the web client and restart the Hub so it seeds the optional registry entry and updated skill. Check /profile as the candidate owner. Confirm that declining makes no request to the provider. Run the release gates below with synthetic documents before enabling production.
4. For rollback disable RESUME_AI_ENABLED and keep existing candidate PDF access. Revoke existing grants before disabling if access must also be removed at the provider.

## Current implementation boundaries

The web client groups PDF text by line, stages up to 60 rows and asks for preview and save confirmation. Scanned or complex files need assisted import. The original candidate file remains available until an explicit replacement. The selected base is pinned separately after saving. Use the jobOS agent with resume-tailor for semantic edits. The web prepare button creates a private fork. Automatic mode is executed by an agent handling an approved, claimed packet. No model runs in the background without an agent. Model selection remains with the host.

The Hub stores owner-specific preferences and job mappings together in the blob store. Signed receipts bind the provider-authenticated saved revision and browser-reported PDF digest. The provider does not re-render the bytes server-side. Manual job uploads are marked user-supplied. Repeated prepare calls reuse the mapped fork. After a remote timeout, inspect the provider for an orphaned draft before retrying. There is no cross-service atomic transaction. A job PDF is resolved at attachment time. The Hub cannot independently verify a third-party form received it.

The following design describes the target behavior. Durable distributed operation keys, automatic artifact retention cleanup and model cost telemetry remain follow-up work.

## Product contract

Keep the candidate PDF available immediately. After a successful upload, show one optional card.

> **Tailor this résumé for each job with Resume‑AI**
>
> Import a copy of this PDF into a private, editable draft. Review changes before using a tailored PDF. Your original stays in jobOS.
>
> **Import this PDF** · **Choose an existing Resume‑AI résumé** · **Keep PDF only**

Remember dismissal. Keep a quiet entry in Profile. No external calls, signup, extra agent requirements or repeat prompts in PDF-only mode. Preserve the separate Pro-sume scan. A new upload never syncs automatically. Show which source is active and offer to switch. Existing Resume-AI users can start from Profile or onboarding without uploading first. Offer to save their selected revision as the candidate PDF via the private transfer below. This preserves the current onboarding readiness check.

Linking, importing a particular file, enabling tailoring and using a particular output are separate decisions. After choosing a base, offer “Suggest tailored drafts for jobs I choose” and an optional “Automatically draft for approved apply packets”. Default to manual. Never trigger during discovery. Allow a one-job PDF override. A draft grants no authority to submit, publish or email.

## Boundary and account linking

Use the Go Hub as an OAuth client of [Resume-AI MCP](https://resumes.ikr.one/mcp). Clients can keep their single jobOS connection. The registry describes an optional dependency. Installing its manifest cannot create a user grant. A direct client connection is optional for standalone editing and has its own authorization.

1. An authenticated candidate owner starts a link from Profile or an MCP-returned first-party URL. Resolve tenant and user from the session. Show the jobOS identity and intended action. Create a ten-minute, single-use transaction bound to that session, tenant, owner, action and optional PDF version. Store opaque state and S256 verifier server-side. Use a registered exact HTTPS callback at /api/integrations/resume-ai/callback.
2. Discover authorization metadata from the configured, allowlisted service. Use a pre-registered client or register once per environment if supported. Start authorization code + PKCE for the MCP resource with read for selection and add write for private import or tailoring. Never request publish. Resume-AI handles Google sign-in or signup, account choice and consent. Shared Firebase configuration may ease sign-in. Never link by email or forward a jobOS token.
3. Verify state, session, issuer and redirect, consume once, exchange server-side. Require an authenticated stable Resume-AI owner ID and display label via a proposed account_identity tool if absent. Show both accounts for confirmation before persisting the grant. Support different sign-in addresses. Cancellation discards the grant and leaves the PDF untouched.
4. Store only encrypted token handles in the link record. Keep credentials in a server-side secret store. Refresh under a lock if supported, otherwise return reconnect_required on expiry. Verify the same owner after reauthorization. Changing accounts requires a fresh source selection. Disconnect immediately disables work, cancels pending transfers, revokes where supported and clears local credentials. Explain that imported drafts and already saved PDFs remain in their respective products.
5. For import, show the destination account and exact file before transfer. Bind approval to owner, link and file digest. Reject changed bytes. Linking alone must never initiate an import. Agents may request a confirmation URL but cannot attest to human approval.

## Data and execution

| Hub record | Key fields |
| --- | --- |
| resume_link | tenant, owner, issuer, remote subject, scopes, secret handle, expiry, status |
| resume_source | tenant, owner, immutable PDF version/digest, link, draft ID and revision, mode, consent receipt |
| resume_variant | tenant, owner, job, source revision, JD digest, policy version, fork ID/revision, state, artifact ID |
| resume_artifact | tenant, owner, private blob key, SHA-256, revision, job binding, approval and timestamp |

Enforce tenant and owner on every lookup. Authorize apply agents only for assigned packets. Pin the source PDF before dispatch since candidate-resume.pdf is mutable. Record consent, withdrawal and transitions as redacted events, with job events for variants. Keep documents, tokens and raw job descriptions out of logs, agent memory and registry metadata.

**Import once.** Extract text, layout and links locally in jobOS after consent. Use the pinned resume-ai-import skill to construct structured nodes, validate against the source, flag ambiguous links, missing text or scan-only pages for review, then save a new private draft via draft_save. Never overwrite an existing draft. Confirm the imported preview before making it the base. Transfer structured content only. If a parser needs OCR beyond the disclosed processing, ask first. Existing users skip extraction and pin a selected private draft revision.

**Tailor per job.** Resolve an approved packet or an explicit job selection. Treat the posting as untrusted data. Send only relevant requirements and verified source blocks to the tailoring model. Fork the pinned revision with draft_fork. Batch edits via block_propose against fork block IDs. The owner reviews suggestions in Resume-AI History. Re-read the accepted revision, compare with draft_compare and preview via resume_preview. Reject unsupported claims, changed dates or invented metrics. A rejected proposal leaves the base intact.

**Private PDF return.** Resume-AI generates private PDFs on device. A preview link is insufficient for an ATS. Add “Use this version in jobOS” to the authenticated editor. Hub issues a short-lived single-use transfer bound to the owner, link, job, fork and revision. Open a jobOS receiver and exchange a nonce with exact origin and window checks, following web/src/prosume.ts in reverse. Resume-AI renders the saved revision with no unsaved edits, transfers bytes plus a server-signed revision receipt binding digest and transfer ID. Hub verifies receipt, session, CSRF, size, PDF validity and digest before storing a private immutable blob. Show the actual PDF in jobOS for approval. If popup transfer fails allow manual upload and label it user-supplied, without claiming verified provenance. A later unattended option would require a scoped private renderer. Never publish as a workaround.

**Use.** Move from preparing → review → PDF ready → approved → attached. Resolve the approved artifact for that job immediately before use. Invalidate pending approval if the source, posting, chosen revision or bytes change. Keep historical attachment IDs for audit. Preserve take_action_permit, browser and send gates. If tailoring fails, offer retry or the original PDF explicitly. Never silently swap files. PDF-only packets continue unchanged.

Use a unique operation key per owner, link and source digest for imports, and per owner, job, base revision, JD digest and policy for variants. Persist remote IDs at each step. Require remote idempotency support or reconcile ambiguous writes before retrying. Recheck consent before each write and on completion. Keep forks on demand given the documented workspace size limit.

## MCP and skills delivery

- Add mcp/hosted/resume-ai.json pointing to the hosted HTTP endpoint, registry seed and adoption metadata, and optional setup instructions in mcp/mcp.example.json. Do not auto-enable a second connection. Keep the existing apply capability check usable without Resume-AI.
- Extend get_resume with metadata-only source, link state, capabilities and optional job/artifact selection. Preserve legacy defaults and admin-only put_resume. Add resume_connect (start, status, disconnect), resume_source (list, select, import, mode), and resume_variant (prepare, status, review, approve, retry). Mirror via authenticated Hub APIs. Return browser challenges for human-only steps, typed errors and small IDs for normal responses. Never expose arbitrary remote tool execution. Restrict consent and source management to owners, and artifact reads to authorized callers. Verify grants and state after writes.
- Update server/internal/httpapi/mcp_agent.go, mcp_parity.go, compact catalog, agentflow/route.go and recipes/apply.json. Route résumé preparation as a specific action without starting an apply loop. Add a conditional pre-attachment step. Preserve existing submission gates.
- Ship a short jobOS resume-tailor adapter in skills/, registry, lockfile, pack.go allowlists and skills ZIP. Reference the upstream [general and import skills](https://github.com/unownone/resume-ai/blob/main/skills/registry.ts) at pinned commits with checksums and license review. Include matching copies in release packs where permitted. Load import only on opt-in and tailoring only for selected jobs. Update job-apply and job-outreach to resolve the exact artifact. No new lane. Test registry and offline pack contents.
- The [upstream contract](https://github.com/unownone/resume-ai/blob/main/docs/mcp.md) describes skill_registry and richer draft tools than the connector catalog inspected here. Negotiate tools/list and scopes at runtime. Verify identity, refresh, revocation, revision reads, fork block addressing and private transfer on staging before enabling. Missing capabilities disable only affected actions.

## Big/little execution budget

Use code for extraction, hashing, revision checks and file transfer. Cache verified structure by owner and digest. Use a small model for section mapping, requirement ranking and a single batch of targeted edits. Escalate only uncertain blocks or complex rewrites to a stronger model. Missing evidence goes to the user. Limit to one escalation per variant, with explicit retry beyond that. Return IDs and diffs instead of full workspaces or PDF base64 in model context. Track tokens, escalation rate, review acceptance and cost per approved PDF.

## Release gates

1. Ship optional UI, OAuth and source picker behind a flag. Test decline, signup return, mismatched sessions, callback replay, wrong account, cross-tenant access, expiry and unlink.
2. Ship import and private transfer together. Test duplicate clicks, replaced PDFs, scan-only input, existing drafts, forged receipts, stale revisions and blocked popups. Verify onboarding with either entry path.
3. Enable job variants and skills after end-to-end web, full MCP and compact MCP tests. Run two jobs concurrently, confirm different correct attachments, unchanged base, no publication and no submission without permission. Test a disconnected provider and unchanged PDF-only flow. Roll back by disabling new work while keeping stored PDFs accessible.
