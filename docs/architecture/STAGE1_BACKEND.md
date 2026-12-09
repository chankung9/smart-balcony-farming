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
return HTTP 401 JSON errors; identity conflicts return HTTP 409.

## PostgreSQL and migrations

The migration creates the nine approved core entities. Normal backend startup
does not run migrations. Execute migrations explicitly:

```powershell
$env:DATABASE_URL="postgres://smart:smart@localhost:5432/smart_balcony?sslmode=disable"
go run ./cmd/migrate up
go run ./cmd/migrate status
go run ./cmd/migrate down
```

Observations and device events are append-only through database triggers.
`ingested_messages` provides a central `(device_id, message_id)` uniqueness
identity. Latest-observation lookup is ordered by observed time, ingested time,
and UUID descending.

## Local Compose

Docker and Compose are optional local verification tools. Set a bootstrap token
in the shell and start the stack:

```powershell
$env:STAGE1_BOOTSTRAP_ADMIN_TOKEN="replace-with-a-local-random-token"
docker compose up --build
```

The PostgreSQL volume `postgres_data` persists data. The normal backend startup
still does not execute migrations; run `go run ./cmd/migrate up` against the
database after Compose starts.
