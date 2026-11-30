# Deploy Job Hub on Cloud Run

GitHub is the source of truth (`git@github.com:unownone/jobos.git`). Push to `main` builds the root [`Dockerfile`](../Dockerfile) in Cloud Build, runs `hub migrate` as a Cloud Run Job, then updates the production Cloud Run service to the same image digest.

The migrate job reads `DATABASE_URL` from Secret Manager (`database-url`). Cloud Build never sees that value. Pull-request CI ([`.github/workflows/ci.yml`](../.github/workflows/ci.yml)) stays on GitHub-hosted Ubuntu with no database. There is no preview Cloud Run service and no PR deploy trigger.

```
GitHub PR   ──► GitHub Actions CI (no database, no deploy)
GitHub main ──► Cloud Build (cloudbuild.yaml) ──► migrate prod DB ──► production Cloud Run
cloud-builds Pub/Sub ──► email notifier on FAILURE
```

## What runs

| Piece | When | What |
| --- | --- | --- |
| [`.github/workflows/ci.yml`](../.github/workflows/ci.yml) | Pull request and `main` | Go tests, SPA build, image builds. No Postgres. |
| [`cloudbuild.yaml`](../cloudbuild.yaml) | Push to `main` (concurrency 1) | Kaniko build → update+execute `jobos-migrate` → update production service |
| [`deploy/notifiers/email.yaml`](../deploy/notifiers/email.yaml) | Any Cloud Build `FAILURE` | Email via the `cloud-builds` topic |

## Secrets

| Name | Who reads it | Used for |
| --- | --- | --- |
| `database-url` | Production Hub service + `jobos-migrate` runtime SA | `DATABASE_URL` |
| `smtp-password` | Notifier service (optional) | Failure email |

Do not put `DATABASE_URL` in GitHub Actions secrets. Cloud Build must **not** have `secretmanager.secretAccessor` on `database-url`. Bind it on the Cloud Run Job and service:

```text
DATABASE_URL=database-url:latest
```

Copy the Hub service’s Cloud SQL attachment (`--set-cloudsql-instances` or the VPC connector) onto `jobos-migrate` once. The pipeline only swaps the image.

Keep `HUB_PUBLIC_URL` on production (for example `https://ikr.one`).

## One-time GCP setup

Fill project, region, and the live service name from the running Cloud Run service.

1. Artifact Registry Docker repo (for example `jobos`) in the same region as Cloud Run.
2. Secret Manager: `database-url` (the URL Hub already uses). Optional: `smtp-password`.
3. Runtime SA for Hub + `jobos-migrate`: `secretmanager.secretAccessor` on `database-url`, Cloud SQL client.
4. Cloud Build identity for the **`main` trigger only**: Artifact Registry write, `run.admin` on the Hub service and `jobos-migrate`, `roles/iam.serviceAccountUser` on that runtime SA. Concurrent builds **1**. No Secret Manager access to `database-url`.
5. Cloud Run Job `jobos-migrate`: same image family as Hub, args `migrate`, one task, no retries, timeout a few minutes, `--set-secrets=DATABASE_URL=database-url:latest`, Cloud SQL attachment.
6. 2nd-gen Cloud Build repository connection, **push to `main` only** → [`cloudbuild.yaml`](../cloudbuild.yaml). Substitutions: `_REGION`, `_SERVICE`, `_MIGRATE_JOB`, `_AR_REPOSITORY`. Do not add a pull-request trigger.
7. Optional: email notifier from [`deploy/notifiers/email.yaml`](../deploy/notifiers/email.yaml) on `cloud-builds`, filter `FAILURE`.

The production Cloud Build check should be required for `main`.

## Migrations

`hub migrate` applies goose versions (`goose_db_version`). `00001_baseline` is the Python→Go repair and cannot go down. `00002_skill_usage` is reversible. Round-2 username / skill-slug / a2a_peers repairs are `00003`–`00005`. Later SQL files go in [`server/internal/store/migrations/`](../server/internal/store/migrations/).

```bash
DATABASE_URL='postgres://…' bash scripts/hub_migrate.sh
# hub migrate status
# hub migrate down 1
```

The API process does not migrate on boot. Production rollback is the previous Cloud Run revision, not `migrate down`. New migrations stay backward compatible with the revision still serving.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Build red, site still up | Expected until migrate+deploy finish. Read Cloud Build logs. |
| GitHub stays green while Cloud Build fails | Trigger is not a 2nd-gen GitHub repository connection, or the check is not required. |
| Migrate job fails | Job logs. Secret / Cloud SQL attachment on the **job**, not on Cloud Build. Username collisions in `00003` must be fixed by hand before retrying. |
| Intermittent image build | Root Dockerfile retries `npm ci`, `go mod download`, and `apt-get`. Kaniko cache is `hub-cache` in Artifact Registry. |
