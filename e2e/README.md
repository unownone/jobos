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
