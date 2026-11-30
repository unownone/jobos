# Deploy Job Hub on Cloud Run

GitHub is the source of truth (`git@github.com:unownone/jobos.git`). Push to `main` builds the root [`Dockerfile`](../Dockerfile) in Cloud Build, runs `hub migrate` as a Cloud Run Job, then updates the production Cloud Run service to the same image digest.

The migrate job reads `DATABASE_URL` from Secret Manager (`database-url`). Cloud Build never sees that value. Pull-request CI ([`.github/workflows/ci.yml`](../.github/workflows/ci.yml)) stays on GitHub-hosted Ubuntu with no database.

```
GitHub PR  ──► Cloud Build (cloudbuild.preview.yaml) ──► migrate preview DB ──► tag URL on jobos-preview
GitHub main ──► Cloud Build (cloudbuild.yaml) ──► migrate prod DB ──► production Cloud Run
cloud-builds Pub/Sub ──► email notifier on FAILURE
```

## What runs

| Piece | When | What |
| --- | --- | --- |
| [`.github/workflows/ci.yml`](../.github/workflows/ci.yml) | Pull request and `main` | Go tests, SPA build, image builds. No Postgres. |
| [`cloudbuild.yaml`](../cloudbuild.yaml) | Push to `main` (concurrency 1) | Kaniko build → update+execute `jobos-migrate` in one step → update production service |
| [`cloudbuild.preview.yaml`](../cloudbuild.preview.yaml) | Same-repo pull request | Same image, preview migrate job, `--tag=pr-N --no-traffic` on `jobos-preview` |
| [`.github/workflows/preview-comment.yml`](../.github/workflows/preview-comment.yml) | Same-repo PR opened/synced | Comments the tag URL with `GITHUB_TOKEN` |
| [`.github/workflows/preview-close.yml`](../.github/workflows/preview-close.yml) | Same-repo PR closed | `--remove-tags=pr-N` via WIF (2nd-gen Cloud Build does not start on close) |
| [`cloudbuild.preview-close.yaml`](../cloudbuild.preview-close.yaml) | Manual `gcloud builds submit` | Same tag removal if you need it without Actions |
| [`deploy/notifiers/email.yaml`](../deploy/notifiers/email.yaml) | Any Cloud Build `FAILURE` | Email via the `cloud-builds` topic |

Preview is a **second** Cloud Run service. Do not tag production: tags on one service share its secrets and Cloud SQL attachment.

Two open migration PRs share the preview database.

## Secrets

| Name | Who reads it | Used for |
| --- | --- | --- |
| `database-url` | Production service + `jobos-migrate` runtime SA | `DATABASE_URL` |
| `database-url-preview` | Preview service + `jobos-migrate-preview` runtime SA | `DATABASE_URL` |
| `smtp-password` | Notifier service | Failure email |

Do not put `github-pr-comment` (or any GitHub token) in Secret Manager for Cloud Build. Preview comments use the workflow `GITHUB_TOKEN`.

Cloud Build service accounts must **not** have `secretmanager.secretAccessor` on `database-url` or `database-url-preview`. Bind those secrets on the Cloud Run Job and service:

```text
DATABASE_URL=database-url:latest
```

Copy the production Cloud SQL attachment (`--set-cloudsql-instances` or the VPC connector) onto both migrate jobs once. Pipelines only swap the image.

Production keeps `HUB_PUBLIC_URL` (for example `https://ikr.one`). Leave it unset on `jobos-preview` so invite and MCP links follow the request host.

Do not restore a production dump into the preview database.

## One-time GCP setup

Fill project, region, and the live service name from the running Cloud Run service. Do not invent them here.

1. Artifact Registry Docker repo (for example `jobos`) in the same region as Cloud Run.
2. Secret Manager: `database-url`, `database-url-preview` (a second database on the instance), `smtp-password`.
3. Runtime service accounts: production Hub + `jobos-migrate` can read `database-url` and talk to Cloud SQL. Preview Hub + `jobos-migrate-preview` can read **only** `database-url-preview`.
4. Two Cloud Build identities (do not share them):
   - **Production** (`main` trigger): Artifact Registry write, `run.admin` on the production service and `jobos-migrate`, `roles/iam.serviceAccountUser` on the **production** runtime SA. Concurrent builds **1**.
   - **Preview** (PR trigger): Artifact Registry write, `run.admin` on `jobos-preview` and `jobos-migrate-preview` only, `roles/iam.serviceAccountUser` on the **preview** runtime SA. No production deploy. Same-repo PRs only; do not enable fork builds.
5. Cloud Run Job `jobos-migrate`: image from Artifact Registry, args `migrate`, one task, no retries, timeout a few minutes, `--set-secrets=DATABASE_URL=database-url:latest`, Cloud SQL attachment. Same for `jobos-migrate-preview` with `database-url-preview`.
6. Service `jobos-preview`: allow unauthenticated invoke, scale to zero, no `HUB_PUBLIC_URL`, preview secret + Cloud SQL.
7. 2nd-gen Cloud Build repository connection:
   - `main` → `cloudbuild.yaml`, substitutions `_REGION`, `_SERVICE`, `_MIGRATE_JOB`, `_AR_REPOSITORY`, concurrent builds 1
   - pull request (opened / synchronized / reopened, same repository) → `cloudbuild.preview.yaml`, `_PR_NUMBER: $(pull_request.number)`, **preview** SA
8. GitHub repository variables: `JOBOS_PREVIEW_URL_SUFFIX` (Cloud Run host after `pr-N---`), `GCP_WIF_PROVIDER`, `GCP_PREVIEW_SA`, `GCP_REGION`, `JOBOS_PREVIEW_SERVICE`. Preview comment and close workflows no-op until those are set.
9. Email notifier from [`deploy/notifiers/email.yaml`](../deploy/notifiers/email.yaml) subscribed to `cloud-builds`, filter `FAILURE`. Edit sender/recipients and the `PROJECT_ID` in the secret resource name.

The production Cloud Build check should be required for `main`. A PR-built image still runs against the **preview** database; that is why the preview SA must not be able to deploy production.

Triggers report a GitHub check on the commit.

## Migrations

`hub migrate` applies goose versions (`goose_db_version`). `00001_baseline` is the idempotent Python→Go repair and cannot go down. `00002_skill_usage` is reversible. Later changes are SQL files under [`server/internal/store/migrations/`](../server/internal/store/migrations/).

```bash
DATABASE_URL='postgres://…' bash scripts/hub_migrate.sh
# hub migrate status
# hub migrate down 1
```

The API process does not migrate on boot. Production rollback is the previous Cloud Run revision, not `migrate down`. New migrations stay backward compatible with the revision still serving.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Build red, site still up | Expected until migrate+deploy finish. Read Cloud Build logs; the email notifier fires on `FAILURE`. |
| GitHub stays green while Cloud Build fails | Trigger is not a 2nd-gen GitHub repository connection, or the check is not required. |
| Migrate job fails | Job logs. Schema missing → `hub migrate` did not reach this image. Secret / Cloud SQL attachment on the **job**, not on Cloud Build. |
| Preview 404 after merge | `.github/workflows/preview-close.yml` removes `pr-N` (needs WIF vars). Re-open the PR to rebuild. |
| Invites on preview point at production | `HUB_PUBLIC_URL` is set on `jobos-preview`; clear it. |
| Intermittent image build | Root Dockerfile retries `npm ci`, `go mod download`, and `apt-get`. Kaniko cache is `hub-cache` in Artifact Registry. |
