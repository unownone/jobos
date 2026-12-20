# Browser e2e stack

The Hub is a Go API plus the React SPA under `web/`. Python Playwright suites
were removed with the Python board.

## Bring the stack up

From repo root:

```bash
bash scripts/e2e_browser.sh
```

That builds `docker-compose.e2e.yml` and waits until
`http://127.0.0.1:18787` answers. Tear down with:

```bash
docker compose -f docker-compose.e2e.yml -p jobos-e2e down -v
```

Operator flows to walk manually are listed in [`FLOWS.md`](FLOWS.md).
Automated coverage lives in `server/` (`go test ./...`) and the `web` CI build.

## Named boards over REST and MCP

The Go tests start an HTTP Hub, sign up and onboard a test account, create saved boards and pins over REST, then connect an OAuth MCP client. They check skill guidance, board discovery, filtering, pagination, missing names, linked contacts and status changes.

Run the in-memory flow and unit tests from `server/`.

```sh
go test ./internal/agentflow ./internal/store ./internal/httpapi -run 'Board'
```

To also exercise migrations and SQL, use a disposable PostgreSQL server. Set `JOBOS_TEST_POSTGRES` to a PostgreSQL connection string for a role with permission to create databases. The test creates a uniquely named database and drops it during cleanup. Without this variable the PostgreSQL test skips.

```sh
go test -count=1 -v ./internal/httpapi -run '^TestBoardPostgresE2E$'
```

## Resume-AI integration

Use Node 24, Go 1.22 and a sibling Resume-AI checkout containing the
account_identity and private transfer changes. From the jobOS root run

```bash
(cd ../resume-ai && npm ci)
(cd server && RESUME_AI_TEST_ROOT="$(cd ../../resume-ai && pwd)" go test -count=1 -v -run '^TestResumeAIRealWorker$' ./internal/httpapi)
(cd web && npm ci && npm test -- src/ResumeAI.test.tsx src/resume-import.test.ts src/onboarding-pending.test.tsx)
```

The Go test starts a loopback TLS bridge to the real TypeScript Worker with
in-memory SQLite. It exercises OAuth code exchange, consent, import staging,
private draft creation, reviewed edits, signed transfer, attachment isolation
and unlinking. A synthetic owner replaces Firebase login. PDF bytes and
extracted rows are fixtures. The web tests cover extraction and popup messages
separately. No accounts, provider credentials or deployed services are needed.

The ordinary Go suite skips the cross-repository test when RESUME_AI_TEST_ROOT
is unset. The mock comparison regression and web tests run in regular CI.
To enable the extra integration job, set the jobOS Actions repository variable
RESUME_AI_TEST_REF to a published, reviewed commit SHA of unownone/resume-ai
that includes the provider changes. Update the pin when upgrading the provider.
