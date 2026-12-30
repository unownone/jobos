# Google sign-in rollout

## P0 ownership and checks

| Workstream | Acceptance check |
| --- | --- |
| Database | Migration 13 adds identities. Creating and linking are transactional. A collision leaves no orphan account. |
| Firebase verification | Accept only recent, signed Google sign-ins with a verified email for the configured project. |
| Dashboard | Show Google first. An unknown identity must explicitly choose linking or creation. |
| Hub | Require legacy credentials and Google proof together for linking. Keep the same user, account, jobs and session format. |
| MCP | Keep OAuth. Show a sign-in link in `get_started` until linking succeeds. Never request a password or ID token in chat. |
| Integration | Check old OAuth grants after restart, user IDs after linking, closed signup, duplicate identities and rollback. |

The Google sign-in screen uses the Hub’s registration policy. If signup is open, a new identity can explicitly create an account with a generated username. Existing users can link with their original credentials either way. The Google name and account email prefill a blank onboarding form. Existing profile data takes precedence. OAuth authorization requests return to the consent screen.

Only Google sign-ins with a verified email pass server verification. Adding another Firebase provider requires a client sign-in method, server verification changes, account-linking tests and corresponding Firestore rules if sync is enabled.

## Cloud Run service identity

Enable the Firebase Management API and grant the Cloud Run **runtime** service account access to list web apps and read their configuration in the Firebase project. Firebase Viewer is a starting role. Use a dedicated account and narrow its permissions where possible. No service account JSON or external WIF pool is needed.

Set `FIREBASE_AUTH_ENABLED=true` on the Hub service for automatic discovery. Leave `FIREBASE_API_KEY` unset. The process reads the project ID from the metadata server unless `FIREBASE_PROJECT_ID` selects a different project. When there are several web apps, specify `FIREBASE_WEB_APP_ID` from Firebase Project Settings. A complete manual project and key pair always takes precedence.

Discovery runs once per instance before serving traffic, with a 15-second deadline. Check revision startup logs if the API is disabled, access is denied, or the configuration is ambiguous. Failed discovery stops the revision before it can accept password-only sign-ins. Roll out a fresh revision after rotating the web key. The browser still receives the public Firebase web key. The service account access token stays on the server.

## Enable in staging first

1. Back up PostgreSQL. Apply `hub migrate` and check `hub migrate status` through version 14. With the default Compose project use `docker compose --profile migrate run --rm migrate`. Keep Firebase authentication settings unset for the initial deployment.
2. Register a Firebase web app, enable the Google sign-in provider, and authorize the dashboard hostname. Use the project's default `PROJECT_ID.firebaseapp.com` auth domain. Allow the Hub to reach Google's Secure Token public certificates at `www.googleapis.com`. Use HTTPS in production.
3. Set `HUB_PUBLIC_URL` to the dashboard origin. Enable Cloud Run discovery as above or provide `FIREBASE_PROJECT_ID` and `FIREBASE_API_KEY` (the Firebase web key) manually. Both Firebase values are public web configuration. Never supply a service account key. Deploy the same settings to every Hub replica. Partial configuration blocks new sign-ins.
4. Verify `GET /api/auth/firebase` reports the intended project and `signupOpen: true` by default when Firebase Auth is enabled. Check the popup with a real Google account. New Google signups are open by default; private self-hosts can set `OPEN_SIGNUP=false` to restrict registration after the first account. Existing users can link while signup is closed.
5. Test a legacy user without email. Choose **Connect an existing account** and verify both proofs, then compare the user ID and saved jobs. Sign out and back in with Google. Check OAuth consent redirects and `get_started` before and after. Existing browser sessions continue until expiry. New password-only login, bootstrap and registration are blocked while enabled.
6. Monitor `firebase_link`, `firebase_create` and `firebase_login` events and HTTP errors. A collision requires returning to the correct Google account or recovering the original legacy credentials. Never merge by matching email. Linking writes the verified Google email to the user record. A changed Google email or lost Google account requires operator review. The Hub verifies JWTs locally and does not check Firebase revocation on every request. Disable access in jobOS when needed.

## Rollback and recovery

Keep the identity table and the original Firebase project. Unsetting `FIREBASE_AUTH_ENABLED`, `FIREBASE_PROJECT_ID` and `FIREBASE_API_KEY` restores the original password routes, including password access for linked legacy accounts. Google-only users have no password and cannot start a new session during that rollback. Prefer restoring a working Firebase configuration once Google-only accounts exist. A database downgrade drops the identity mappings. Do not downgrade a populated table without a tested backup and recovery plan.

## P1 optional cross-replica board synchronization

The dashboard keeps the existing event stream, refreshes on reconnect and visibility changes, and reconciles visible boards every minute or every 15 seconds while the stream is down. Successful authentication changes clear the API memory cache. Login and logout continue to use the Hub cookie and CSRF header.

Migration 14 adds a PostgreSQL outbox with one revision counter per linked account. A job insert, update or deletion increments the counter inside the same transaction. Linking also queues an initial refresh. Acknowledged counters are retained so the next revision always increases. The table coalesces updates even when publishing is off.

With publishing enabled, the Hub leases pending accounts every three seconds. A failed publish is eligible for retry after 30 seconds. The Firestore document at `jobosBoardSignals/{firebaseUid}` contains only the maximum revision. An authenticated dashboard listener uses that signal to re-read filtered jobs and metrics through the existing API. PostgreSQL remains authoritative. No jobs, passwords, OAuth grants or Hub tokens are copied to Firestore. Separate environments should use separate Firebase projects.

### Enable independently

1. Complete the P0 checks. Use PostgreSQL and a Google Cloud runtime with a dedicated service account available through the metadata server. Allow access to the Firestore API and grant the service account permission to create and update documents in the default database. This implementation requires metadata credentials. Leave publishing off on other hosts.
2. Create a Firestore Native mode default database. Review [the rules](../firestore.rules) and merge the collection rule into any existing rules. Check for broader wildcard grants. Test that a verified Google user can get only their own document and that client writes, collection listing, anonymous reads and another user's reads fail.
3. Set `FIRESTORE_BOARD_SYNC=true` on Hub replicas. Sign in again. Only this mode retains Firebase authentication in the current browser tab for the listener. The Hub session still controls all job reads. If the Firebase identity differs from the Hub-linked UID, the listener stays off.
4. In staging, use MCP to update a job on a different replica. Check the revision increases, the outbox clears its pending timestamp and the dashboard refreshes without losing filters. Interrupt Firestore access and verify job changes still commit, then restore access and check the newest revision arrives. Monitor delayed delivery warnings, pending row age, and Firebase usage.
5. For rollback, turn off `FIRESTORE_BOARD_SYNC` across replicas. Leave both migrations applied. The original stream and API polling remain available. A database restored to an older snapshot may have lower counter values than Firestore. Reconcile those counters before resuming publishing.
