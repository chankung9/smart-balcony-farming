# Stage 1 Backend Foundation

## Scope

Stage 1 implements the modular Go backend boundary, PostgreSQL foundation,
API version middleware, bootstrap administrator registration, and per-device
bearer authentication. It does not implement telemetry ingestion, synchronization,
policy management, dashboard sessions, or reconciliation.

## Packages

- `internal/contracts`: transport-independent normalized observation, device, and message contracts.
- `internal/app`: transport-independent registration and authentication application services.
- `internal/db`: pgx/v5 PostgreSQL and isolated repository-double implementations.
- `internal/httpapi`: net/http routes and middleware.
- `migrations`: explicit golang-migrate SQL migrations.

No `/v1` or `/v2` URL paths are used. Versioned operations use
`X-API-Versions: 1`.

## Contract reuse

The normalized observation contract preserves the provider-independent fields
and validation semantics used by the closed-loop and virtual-device POCs:
metric, value, unit, timestamp, provider, source type, quality status, spatial
context, and temporal resolution. Existing experiment packages are not modified.

## API boundaries

- Management: `/management/devices`
- Device: `/devices/me`
- Process health: `/health`
- Database readiness: `/ready`

The registration operation requires both `X-API-Versions: 1` and an administrator
bearer credential supplied through `STAGE1_BOOTSTRAP_ADMIN_TOKEN`. It is a Stage
1 bootstrap mechanism only. The full I01 dashboard login/session replaces it in
Stage 4.

## Authentication

Device registration generates 32 cryptographically random bytes and encodes the
opaque token with URL-safe base64. PostgreSQL stores only the SHA-256 token
hash. The plaintext token is returned once in the registration response and is
never logged or persisted by the backend.

## Structured errors

Missing, malformed, and unsupported API versions return HTTP 400 JSON errors.
Unsupported responses include `supported_versions: [1]`. Authentication failures
return HTTP 401 JSON errors; invalid device names return HTTP 400, duplicate
names return HTTP 409, and unexpected database failures return HTTP 500. The
`X-API-Versions` response header is present only after version validation succeeds,
including on subsequent error responses.

## PostgreSQL and migrations

The migration creates the nine approved core entities. Normal backend startup
does not run migrations. `DATABASE_URL` is required for the backend and migration
command. Run `go run ./cmd/migrate up` explicitly, and use
`go run ./cmd/migrate status` to inspect the migration version. `go run
./cmd/migrate down` reverses one migration and is destructive; do not run it
against data you need.

Observations and device events are append-only through database triggers.
`ingested_messages` provides a central `(device_id, message_id)` uniqueness
identity. Latest-observation lookup is ordered by observed time, ingested time,
and UUID descending.

## Local Compose

Docker Engine, Compose v2 with `up --wait`, Go (see `go.mod`), and PowerShell 7.4+
are required for the automated verification. Run the same script used by CI
from the repository root:

```powershell
pwsh -NoProfile -File .\scripts\verify-stage1.ps1
```

The script uses the existing Compose file, a unique project/volume, and
cryptographically random temporary credentials held only in its process.
Ports 5432 and 8080 must be free; PostgreSQL is published on loopback only.
It waits for PostgreSQL, starts the backend against the clean database, proves
startup did not create tables, then explicitly runs migration `up` and checks
`status`. It verifies health/readiness, protected registration, device identity,
credential separation/rejection, invalid names/duplicates, API version behavior,
the actual stored SHA-256 token hash, absence of plaintext credentials in a
database dump, and secret-free application logs. Captured responses, hashes,
dumps and command logs stay in memory and are not printed or uploaded.
Any mandatory failure exits nonzero; only assertion summaries are printed.

The [Stage 1 runtime workflow](../../.github/workflows/stage1-runtime.yml) runs
this procedure on relevant pushes to `feature/phase6-stage1-foundation`, and
supports manual dispatch once GitHub exposes it (normally after the workflow is
present on the default branch). It uses a GitHub-hosted Ubuntu runner with a
15-minute timeout. No deployment or additional test suites run.

No cleanup commands delete resources. CI resources disappear with the disposable
hosted VM. Local runs retain their named Compose project and volume; obtain owner
approval before destructive cleanup. The prior `sbf-stage1-pm-review` project is
never targeted. Do not enable shell tracing or print environment variables.
