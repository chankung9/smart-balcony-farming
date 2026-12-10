# Stage 4 Management API and Dashboard

## Management API

All management API routes use `X-API-Versions: 1` and an administrator
session. The existing device APIs continue to use separate device bearer
credentials. Mutating management requests require the session CSRF token in
`X-CSRF-Token`.

- `GET /management/csrf` creates a short-lived login CSRF token.
- `POST /management/session` logs in; `GET` reports the current session and
  `DELETE` revokes it.
- `GET|POST /management/devices` lists devices or registers one.
- `GET /management/devices/{deviceID}` returns identity and last-message
  freshness.
- `GET /management/devices/{deviceID}/observations/latest` and
  `/observations?limit=...` expose latest readings and history.
- `GET /management/devices/{deviceID}/events?limit=...` exposes actuator,
  safety, and other device events.
- `GET|PUT /management/devices/{deviceID}/desired-state` reads or publishes
  immutable policy/configuration state; `/desired-state/history` lists prior
  revisions.
- `GET /management/devices/{deviceID}/reported-state` and
  `/reconciliation` expose the device's last report and its comparison with
  desired state.

History limits default to 50 and accept 1–200. Freshness is derived from the
most recent server-ingested message: under 15 minutes is `recent_activity`,
older activity is `stale_data`, and no message is `no_data`. This is not a
live connectivity check, and stale/no data does not imply that local
automation has stopped.

## Administrator credentials and sessions

Configure one `ADMIN_USERNAME` and a bcrypt `ADMIN_PASSWORD_HASH`. Do not put
the plaintext password in `.env`, source, logs, or dashboard assets. Generate
a hash locally with:

```powershell
go run ./cmd/admin-password-hash
```

The command prompts without echo when attached to a terminal and prints only
the bcrypt hash. The server rejects hashes below bcrypt's default cost. The
session identifier is opaque and stored server-side in memory; sessions expire
after eight hours, and a backend restart invalidates them. Cookies are
HttpOnly, SameSite=Strict, scoped to `/management`, and Secure on HTTPS
requests. Login and state-changing management requests require a synchronizer
CSRF token. Use HTTPS for deployed access; HTTP cookies are not Secure and are
for local development only.

There is no registration flow for administrators, OAuth, SSO, RBAC, or
multi-tenancy. Device bearer credentials are not administrator credentials.
The Stage 1 bootstrap administrator bearer mechanism is removed.

## Dashboard

The Go binary embeds `internal/dashboard/static` with `go:embed`; it serves
`/`, `/app.js`, and `/styles.css`. The dashboard uses browser-native HTML,
CSS, and JavaScript and fetches the management REST APIs directly. Polling is
configurable from 5 to 300 seconds, with a manual refresh button.

The UI labels simulation data as synthetic, identifies observation provenance
and quality, shows observed and ingested timestamps, and marks freshness as a
derived assessment. It displays actuator/safety/fault events and desired
versus last-reported state. A command or simulated actuator outcome is not
confirmation of water delivery. There are no direct actuator controls.

## Persistence and verification

Stage 4 uses the existing PostgreSQL device, observation, event, policy,
configuration, desired-state, and reported-state tables; no new migration is
required. Backend startup still does not migrate automatically.

Run focused code checks and the integrated PostgreSQL/HTTP/dashboard
verification from the repository root:

```powershell
go test -count=1 ./...
go vet ./...
pwsh -NoProfile -File .\scripts\verify-stage2-3.ps1
```

The Stage 4 Actions run recorded the original focused checks on its assigned
feature branch. The final Stage 5 workflow reuses and extends the integration
harness with a continuous 480-step PostgreSQL/HTTP virtual-node run; see
[`STAGE5_ACCEPTANCE.md`](STAGE5_ACCEPTANCE.md) for the current workflow and
evidence mapping.
