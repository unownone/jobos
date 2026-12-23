# Deploy Job Hub on Cloud Run

GitHub is the source of truth (`git@github.com:unownone/jobos.git`). Push to `main` builds the root [`Dockerfile`](../Dockerfile) in Cloud Build, runs `hub migrate` as a Cloud Run Job, then updates the production Cloud Run service to the same image digest.

Both builds build the pinned Destiny archive from the pinned public source and verify its `package-lock.json` integrity in Docker. They do not fetch it from GitHub Packages or require `destiny-packages-read`.

The migrate job reads `DATABASE_URL` from Secret Manager (`database-url`). Cloud Build never sees that value. Pull-request CI ([`.github/workflows/ci.yml`](../.github/workflows/ci.yml)) stays on GitHub-hosted Ubuntu with no database. There is no preview Cloud Run service and no PR deploy trigger.

```
GitHub PR   ──► GitHub Actions CI (no database, no deploy)
GitHub main ──► Cloud Build (cloudbuild.yaml) ──► migrate prod DB ──► production Cloud Run
```

## What runs

| Piece | When | What |
| --- | --- | --- |
| [`.github/workflows/ci.yml`](../.github/workflows/ci.yml) | Pull request and `main` | Go tests, SPA build, image builds. No Postgres. |
| [`cloudbuild.yaml`](../cloudbuild.yaml) | Push to `main` (concurrency 1) | Kaniko build → update+execute `jobos-migrate` → update production service |

## Secrets

| Name | Who reads it | Used for |
| --- | --- | --- |
| `database-url` | Production Hub service + `jobos-migrate` runtime SA | `DATABASE_URL` |

Do not put `DATABASE_URL` in GitHub Actions secrets. Cloud Build must **not** have `secretmanager.secretAccessor` on `database-url`. Bind it on the Cloud Run Job and service:

```text
DATABASE_URL=database-url:latest
```

Copy the Hub service’s Cloud SQL attachment (`--set-cloudsql-instances` or the VPC connector) onto `jobos-migrate` once. The pipeline only swaps the image.

Keep `HUB_PUBLIC_URL` on production (for example `https://ikr.one`).

## One-time GCP setup

Fill project, region, and the live service name from the running Cloud Run service.

1. Artifact Registry Docker repo (for example `jobos`) in the same region as Cloud Run.
2. Secret Manager: `database-url` (the URL Hub already uses).
3. Runtime SA for Hub + `jobos-migrate`: `secretmanager.secretAccessor` on `database-url`, Cloud SQL client.
4. Cloud Build identity for the **`main` trigger only**: Artifact Registry write, `run.admin` on the Hub service and `jobos-migrate`, `roles/iam.serviceAccountUser` on that runtime SA. Concurrent builds **1**. No Secret Manager access to `database-url`.
5. Cloud Run Job `jobos-migrate`: same image family as Hub, args `migrate`, one task, no retries, timeout a few minutes, `--set-secrets=DATABASE_URL=database-url:latest`, Cloud SQL attachment.
6. 2nd-gen Cloud Build repository connection, **push to `main` only** → [`cloudbuild.yaml`](../cloudbuild.yaml). Substitutions match the Cloud Run GitHub trigger that already deploys `jobos-command`: `_AR_HOSTNAME` (`europe-west1-docker.pkg.dev`), `_AR_PROJECT_ID`, `_AR_REPOSITORY` (`cloud-run-source-deploy`), `_DEPLOY_REGION`, `_SERVICE_NAME`. Add `_MIGRATE_JOB` on this trigger only. That Cloud Run source-deploy trigger uses a Google-generated Dockerfile build and does **not** read this yaml; leave it as-is until this migrate pipeline is green, then disable it so two mains cannot race (source-deploy skips migrate). Do not add a pull-request trigger.

The production Cloud Build check should be required for `main`.

## Migrations

`hub migrate` applies goose versions (`goose_db_version`). `00001_baseline` is the Python→Go repair and cannot go down. `00002_skill_usage` is reversible. Round-2 username / skill-slug / a2a_peers repairs are `00003`–`00005`. `00008_drop_python_leftovers` drops unused Python tables and columns; it keeps `hub_blobs`. Later SQL files go in [`server/internal/store/migrations/`](../server/internal/store/migrations/).

```bash
DATABASE_URL='postgres://…' bash scripts/hub_migrate.sh
# hub migrate status
# hub migrate down 1
```

The API process does not migrate on boot unless `HUB_MIGRATE_ON_START=true`. LevelRail sets it, so each push to `main` migrates before the new version takes traffic; a failed migration leaves the previous version serving. Cloud Run keeps it unset and uses `jobos-migrate`. Production rollback is the previous Cloud Run revision, not `migrate down`. New migrations stay backward compatible with the revision still serving.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Build red, site still up | Expected until migrate+deploy finish. Read Cloud Build logs. |
| GitHub stays green while Cloud Build fails | Trigger is not a 2nd-gen GitHub repository connection, or the check is not required. |
| Migrate job fails | Job logs. Secret / Cloud SQL attachment on the **job**, not on Cloud Build. Username collisions in `00003` must be fixed by hand before retrying. |
| Intermittent image build | Root Dockerfile retries `npm ci`, `go mod download`, and `apt-get`. Kaniko cache is `hub-cache` in Artifact Registry. |
| `NAME_UNKNOWN: Repository "cloud-run-source-deploy" not found` on `us-central1-docker.pkg.dev` | The migrate trigger runs this yaml. The working Cloud Run source-deploy trigger does not. Yaml must use `_AR_HOSTNAME` / `_AR_PROJECT_ID` / `_DEPLOY_REGION`, not `_REGION`. |
