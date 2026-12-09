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

Docker, Compose, and Go are required for the following PowerShell verification.
Run it from the repository root in one shell. Do not record or print the shell
variables or the registration response. This uses URL-safe random local secrets;
if supplying your own, URL-encode URL components. The two database URLs must
refer to the same database and credentials, but use different hosts. The example
uses a new Compose project and volume; an existing PostgreSQL volume keeps its
original credentials even if the environment changes. No resources are deleted.

```powershell
$env:COMPOSE_PROJECT_NAME = "sbf-stage1-check-" + [guid]::NewGuid().ToString("N")
$env:POSTGRES_DB = "smart_balcony"
$env:POSTGRES_USER = "smart"
$env:POSTGRES_PASSWORD = [guid]::NewGuid().ToString("N") + [guid]::NewGuid().ToString("N")
$env:STAGE1_BOOTSTRAP_ADMIN_TOKEN = [guid]::NewGuid().ToString("N") + [guid]::NewGuid().ToString("N")
$env:COMPOSE_DATABASE_URL = "postgres://${env:POSTGRES_USER}:${env:POSTGRES_PASSWORD}@postgres:5432/${env:POSTGRES_DB}?sslmode=disable"
$env:DATABASE_URL = "postgres://${env:POSTGRES_USER}:${env:POSTGRES_PASSWORD}@localhost:5432/${env:POSTGRES_DB}?sslmode=disable"
docker compose up -d postgres
if ($LASTEXITCODE -ne 0) { throw "PostgreSQL startup failed" }
# Wait until docker compose ps shows postgres as healthy before migrating.
docker compose ps
go run ./cmd/migrate up
if ($LASTEXITCODE -ne 0) { throw "Migration failed" }
go run ./cmd/migrate status
if ($LASTEXITCODE -ne 0) { throw "Migration status failed" }
docker compose up --build -d backend
if ($LASTEXITCODE -ne 0) { throw "Backend startup failed" }
```

PostgreSQL is published only on the host loopback interface. The persistent
`postgres_data` volume is not removed by these commands. Secure the local
environment and do not commit `.env` or other credentials.

After startup, the following verifies health, readiness, registration, device
authentication, version errors, the stored hash and log redaction without
printing credentials or hashes. It aborts on a failed assertion. The `pg_dump`
check searches the complete dump in memory and does not print it.

```powershell
Add-Type -AssemblyName System.Net.Http
$client = [System.Net.Http.HttpClient]::new()
function Check-Response($method, $path, $version, $bearer, $body, $status, $code) {
    $request = [System.Net.Http.HttpRequestMessage]::new(
        [System.Net.Http.HttpMethod]::new($method), "http://localhost:8080$path")
    if ($version) { [void]$request.Headers.TryAddWithoutValidation("X-API-Versions", $version) }
    if ($bearer) { $request.Headers.Authorization = [System.Net.Http.Headers.AuthenticationHeaderValue]::new("Bearer", $bearer) }
    if ($body) { $request.Content = [System.Net.Http.StringContent]::new($body, [System.Text.Encoding]::UTF8, "application/json") }
    $response = $client.SendAsync($request).GetAwaiter().GetResult()
    $content = $response.Content.ReadAsStringAsync().GetAwaiter().GetResult() | ConvertFrom-Json
    if ([int]$response.StatusCode -ne $status) { throw "Unexpected status for $path" }
    if ($code -and $content.error.code -ne $code) { throw "Unexpected error code for $path" }
    if ($version -eq "1" -and -not $response.Headers.Contains("X-API-Versions")) { throw "Missing response version" }
    return $content
}
$health = Check-Response GET /health $null $null $null 200 $null
$ready = Check-Response GET /ready $null $null $null 200 $null
if ($health.status -ne "ok" -or $ready.database -ne "ready") { throw "Health or readiness failed" }
$registered = Check-Response POST /management/devices 1 $env:STAGE1_BOOTSTRAP_ADMIN_TOKEN '{"name":"stage1-smoke-device"}' 201 $null
$token = $registered.credential.token
if (-not $token -or -not $registered.device.id) { throw "Registration response incomplete" }
$identity = Check-Response GET /devices/me 1 $token $null 200 $null
if ($identity.device.id -ne $registered.device.id) { throw "Identity mismatch" }
[void](Check-Response POST /management/devices 1 "invalid-admin" '{"name":"other"}' 401 "administrator_unauthorized")
[void](Check-Response POST /management/devices 1 $env:STAGE1_BOOTSTRAP_ADMIN_TOKEN '{"name":" "}' 400 "invalid_device_name")
[void](Check-Response POST /management/devices 1 $env:STAGE1_BOOTSTRAP_ADMIN_TOKEN '{"name":"stage1-smoke-device"}' 409 "device_conflict")
[void](Check-Response GET /devices/me 1 "invalid-token" $null 401 "device_unauthorized")
[void](Check-Response GET /devices/me $null $null $null 400 "api_version_missing")
[void](Check-Response GET /devices/me "one" $null $null 400 "api_version_malformed")
$unsupported = Check-Response GET /devices/me 2 $null $null 400 "api_version_unsupported"
if ($unsupported.error.supported_versions -notcontains 1) { throw "Supported version missing" }
$sql = "SELECT encode(token_hash, 'base64') FROM device_credentials WHERE device_id = '$($registered.device.id)';"
$stored = $sql | docker compose exec -T postgres psql -U $env:POSTGRES_USER -d $env:POSTGRES_DB -At
if ($LASTEXITCODE -ne 0) { throw "Token hash query failed" }
$sha = [System.Security.Cryptography.SHA256]::Create()
$expected = [Convert]::ToBase64String($sha.ComputeHash([System.Text.Encoding]::UTF8.GetBytes($token)))
$sha.Dispose()
if (($stored | Out-String).Trim() -ne $expected) { throw "Token hash check failed" }
$dump = docker compose exec -T postgres pg_dump -U $env:POSTGRES_USER -d $env:POSTGRES_DB | Out-String
if ($LASTEXITCODE -ne 0 -or $dump.Contains($token)) { throw "Database plaintext check failed" }
$logs = docker compose logs --no-color backend | Out-String
if ($LASTEXITCODE -ne 0 -or $logs.Contains($token) -or $logs.Contains($env:STAGE1_BOOTSTRAP_ADMIN_TOKEN)) { throw "Log redaction check failed" }
"Stage 1 smoke checks passed"
```

Use a fresh project name for another run. If startup, migration, or a check fails,
stop and investigate rather than treating subsequent checks as passed. Retain or
remove the isolated resources according to the owner's cleanup policy.
