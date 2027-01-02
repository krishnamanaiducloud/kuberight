# Identity and safe access

## Stress-test access

Keep recommend mode enabled. Reading HPA status does not require a new write permission. A CPU HPA needs a working resource metrics API. Metrics Server is a cluster administrator prerequisite for this test and is separate from the KubeRight chart. Prometheus is still required for historical sizing. Use synthetic data with demo identity only in an isolated test environment.


## Write boundaries

Review records and exports require the appropriate application role. A pull request additionally requires non-demo approval mode, an explicit request, approved evidence and a configured provider. Local administrators still lack Kubernetes write verbs. Never grant pods/resize merely to show API discovery.

Default access is anonymous read-only over a private Service. The viewer can also calculate a forecast or resolve a policy. The explicit demo profile permits anonymous decisions. Never enable it on a shared or Internet-facing installation. No role grants workload write RBAC. Keep unauthenticated health probes and metrics on a private network.

## Configure sign-in

Use the protected profile. The application reads a Secret file named `config.json` at startup. A local-only configuration contains a `Users` object keyed by username. Each entry requires a bcrypt `Hash` (cost 10 through 14) and a lowercase `Role`. Optionally set `TOTP` to a unique Base32 seed of at least 26 characters, provisioned into the user's authenticator through a secure channel. Generate hashes in a secure local tool. Never put a password in the file. Restart the replicas when changing this Secret. Changing its contents invalidates sessions. Protect and back up the Secret separately. Deprovision lost factors by revoking access, rotating the seed, rolling all pods and checking the old session.

For SSO, add `Issuer` (HTTPS discovery issuer), `ClientID`, `ClientSecret`, `Origin` (HTTPS scheme and authority only) and `Groups`, mapping exact group strings to roles. Register `Origin + basePath + /api/session/callback`. The issuer must return a signed ID token with a string array claim named `groups`. Configure a provider-specific mapper if necessary. Authorization code flow uses PKCE, state, nonce, signature, audience, issuer and expiry checks. A missing approved group fails closed. Multiple matches select the highest role. Logout revokes the portal session. Upstream logout and provider-specific defaults require separate testing.

| Role | Scope |
|---|---|
| viewer | Read inventory and evidence within the installation's Kubernetes scope, resolve policies and run forecasts. |
| operator | Viewer plus generated recommendations, review, 24-hour snooze, verification and fleet scans. |
| admin | Operator plus policy and schedule administration, imported sample calculations, notification replay and configured GitOps pull requests. |

Sessions use opaque 8-hour Secure, HttpOnly, SameSite=Lax cookies. PostgreSQL holds token digests, replay counters and sign-in events. Five attempts per five-minute window precede throttling. Use IP limits at the gateway too. State-changing browser requests require the same-origin request header `X-KubeRight-Request: 1` and cross-origin checks. Forward the original authority. The chart bypasses no workload safety checks.

An approval or rejection in protected mode requires a reason. Snooze holds the pending record for 24 hours and blocks simultaneous decisions. The reminder needs PostgreSQL. Only enter non-sensitive reasons. Audit readers can view review details. Runtime database roles need DML on the application tables, including kr_sessions, kr_signins, kr_identity_audit and kr_review_holds. Give creation privileges only to the migration role. Rotation, retention and deletion of external PostgreSQL data are operator responsibilities.
