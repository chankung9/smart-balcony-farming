$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

function Require($condition, [string]$message) {
    if (-not $condition) { throw $message }
}

function Run-Checked([string]$program, [string[]]$arguments, [string]$label, [string]$inputText = "") {
    if ($inputText) {
        $output = $inputText | & $program @arguments 2>&1 | Out-String
    } else {
        $output = & $program @arguments 2>&1 | Out-String
    }
    Require ($LASTEXITCODE -eq 0) "$label failed (command output withheld to protect credentials)"
    return $output.Trim()
}

function Query-Database([string]$sql) {
    return Run-Checked "docker" @(
        "compose", "exec", "-T", "postgres", "psql",
        "-U", $env:POSTGRES_USER, "-d", $env:POSTGRES_DB,
        "-v", "ON_ERROR_STOP=1", "-At"
    ) "PostgreSQL assertion query" $sql
}

function Check-Response($method, $path, $version, $bearer, $body, $status, $code = "") {
    $request = [System.Net.Http.HttpRequestMessage]::new(
        [System.Net.Http.HttpMethod]::new($method), "http://localhost:8080$path")
    $response = $null
    try {
        if ($version) { [void]$request.Headers.TryAddWithoutValidation("X-API-Versions", $version) }
        if ($bearer) {
            $request.Headers.Authorization = [System.Net.Http.Headers.AuthenticationHeaderValue]::new("Bearer", $bearer)
        }
        if ($body) {
            $request.Content = [System.Net.Http.StringContent]::new(
                $body, [System.Text.Encoding]::UTF8, "application/json")
        }
        $response = $client.SendAsync($request).GetAwaiter().GetResult()
        Require ([int]$response.StatusCode -eq $status) "Unexpected HTTP status"
        Require ($response.Content.Headers.ContentType.MediaType -eq "application/json") "Expected JSON response"
        $content = $response.Content.ReadAsStringAsync().GetAwaiter().GetResult() | ConvertFrom-Json
        if ($code) {
            Require ($content.error.code -eq $code) "Unexpected structured error code"
            Require (-not [string]::IsNullOrWhiteSpace($content.error.message)) "Missing structured error message"
        }
        if ($version -eq "1") {
            Require ($response.Headers.Contains("X-API-Versions")) "Missing response version"
            Require (($response.Headers.GetValues("X-API-Versions") -join ",") -eq "1") "Unexpected response version"
        }
        return $content
    } catch {
        throw "HTTP assertion failed: $method $path, expected $status $code (details withheld)"
    } finally {
        if ($response) { $response.Dispose() }
        $request.Dispose()
    }
}

Add-Type -AssemblyName System.Net.Http
$client = [System.Net.Http.HttpClient]::new()
$client.Timeout = [TimeSpan]::FromSeconds(5)

try {
    Require (Test-Path "compose.yml") "Run this script from the repository root"
    [void](Run-Checked "docker" @("info") "Docker availability")
    [void](Run-Checked "docker" @("compose", "version") "Compose availability")
    [void](Run-Checked "go" @("version") "Go availability")

    $env:COMPOSE_PROJECT_NAME = "sbf-stage1-check-" + [guid]::NewGuid().ToString("N")
    $env:POSTGRES_DB = "smart_balcony"
    $env:POSTGRES_USER = "smart"
    $env:POSTGRES_PASSWORD = [Convert]::ToHexString([System.Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).ToLowerInvariant()
    $env:STAGE1_BOOTSTRAP_ADMIN_TOKEN = [Convert]::ToHexString([System.Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).ToLowerInvariant()
    $env:COMPOSE_DATABASE_URL = "postgres://${env:POSTGRES_USER}:${env:POSTGRES_PASSWORD}@postgres:5432/${env:POSTGRES_DB}?sslmode=disable"
    $env:DATABASE_URL = "postgres://${env:POSTGRES_USER}:${env:POSTGRES_PASSWORD}@localhost:5432/${env:POSTGRES_DB}?sslmode=disable"
    Write-Output "Isolated Compose project: $env:COMPOSE_PROJECT_NAME"

    [void](Run-Checked "docker" @("compose", "up", "-d", "--wait", "--wait-timeout", "90", "postgres") "PostgreSQL startup")
    Require ((Query-Database "SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public';") -eq "0") "Database is not clean"
    Write-Output "PASS: PostgreSQL startup/readiness and clean database"

    [void](Run-Checked "docker" @("compose", "up", "--build", "-d", "backend") "Backend startup")
    $healthy = $false
    for ($attempt = 0; $attempt -lt 30; $attempt++) {
        try {
            $health = Check-Response GET /health $null $null $null 200
            Require ($health.status -eq "ok") "Unexpected health response"
            $healthy = $true
            break
        } catch {
            if ($attempt -eq 29) { throw }
            Start-Sleep -Seconds 2
        }
    }
    Require $healthy "Backend did not become healthy"
    Require ((Query-Database "SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public';") -eq "0") "Backend ran implicit migrations"
    Write-Output "PASS: backend starts without implicit migrations"

    $before = Run-Checked "go" @("run", "./cmd/migrate", "status") "Initial migration status"
    Require ($before -match "(?m)^version=none dirty=false\r?$") "Unexpected initial migration status"
    [void](Run-Checked "go" @("run", "./cmd/migrate", "up") "Explicit migration")
    $after = Run-Checked "go" @("run", "./cmd/migrate", "status") "Migration status"
    Require ($after -match "(?m)^version=1 dirty=false\r?$") "Unexpected migration version or dirty state"
    Require ((Query-Database "SELECT count(*) FROM devices;") -eq "0") "Expected empty devices table"
    $ready = Check-Response GET /ready $null $null $null 200
    Require ($ready.status -eq "ready" -and $ready.database -eq "ready") "Database readiness failed"
    Write-Output "PASS: explicit migration version 1 and PostgreSQL-backed readiness"

    $body = '{"name":"stage1-smoke-device"}'
    [void](Check-Response POST /management/devices 1 $null $body 401 "administrator_unauthorized")
    [void](Check-Response POST /management/devices 1 "invalid-admin" $body 401 "administrator_unauthorized")
    $registered = Check-Response POST /management/devices 1 $env:STAGE1_BOOTSTRAP_ADMIN_TOKEN $body 201
    $token = $registered.credential.token
    Require (-not [string]::IsNullOrWhiteSpace($token)) "Missing device credential"
    $id = [guid]::Parse($registered.device.id).ToString()
    $identity = Check-Response GET /devices/me 1 $token $null 200
    Require ($identity.device.id -eq $id) "Device identity mismatch"
    [void](Check-Response GET /devices/me 1 "invalid-token" $null 401 "device_unauthorized")
    [void](Check-Response GET /devices/me 1 $null $null 401 "device_unauthorized")
    [void](Check-Response GET /devices/me 1 $env:STAGE1_BOOTSTRAP_ADMIN_TOKEN $null 401 "device_unauthorized")
    [void](Check-Response POST /management/devices 1 $token '{"name":"forbidden"}' 401 "administrator_unauthorized")
    Write-Output "PASS: protected registration, device authentication/identity, credential rejection/separation"

    foreach ($invalidBody in @('{"name":""}', '{"name":" \t "}', '{"name":"bad\u0000name"}')) {
        [void](Check-Response POST /management/devices 1 $env:STAGE1_BOOTSTRAP_ADMIN_TOKEN $invalidBody 400 "invalid_device_name")
    }
    [void](Check-Response POST /management/devices 1 $env:STAGE1_BOOTSTRAP_ADMIN_TOKEN '{"name":123}' 400 "invalid_payload")
    [void](Check-Response POST /management/devices 1 $env:STAGE1_BOOTSTRAP_ADMIN_TOKEN $body 409 "device_conflict")
    Write-Output "PASS: invalid names return 400; duplicate identity returns 409"

    foreach ($case in @(
        @{ Version = $null; Code = "api_version_missing" },
        @{ Version = "one"; Code = "api_version_malformed" },
        @{ Version = "2"; Code = "api_version_unsupported" }
    )) {
        $errorBody = Check-Response GET /devices/me $case.Version $token $null 400 $case.Code
        Require (@($errorBody.error.supported_versions).Count -eq 1 -and $errorBody.error.supported_versions[0] -eq 1) "Unexpected supported versions"
    }
    Write-Output "PASS: API version 1, missing/malformed/unsupported versions and structured errors"

    $stored = Query-Database "SELECT encode(token_hash, 'hex') FROM device_credentials WHERE device_id = '$id';"
    $tokenBytes = [System.Text.Encoding]::UTF8.GetBytes($token)
    $expected = [Convert]::ToHexString([System.Security.Cryptography.SHA256]::HashData($tokenBytes)).ToLowerInvariant()
    Require ($stored.Length -eq 64 -and $stored -ceq $expected) "Stored credential is not the expected SHA-256 hash"
    Require ((Query-Database "SELECT count(*) FROM device_credentials;") -eq "1") "Unexpected credential count"
    $dump = Run-Checked "docker" @("compose", "exec", "-T", "postgres", "pg_dump", "-U", $env:POSTGRES_USER, "-d", $env:POSTGRES_DB, "--data-only") "Database plaintext inspection"
    foreach ($plaintextForm in @($token, [Convert]::ToHexString($tokenBytes).ToLowerInvariant(), [Convert]::ToBase64String($tokenBytes), $env:STAGE1_BOOTSTRAP_ADMIN_TOKEN)) {
        Require (-not $dump.Contains($plaintextForm)) "Plaintext credential found in database"
    }
    Write-Output "PASS: PostgreSQL stores the expected SHA-256 hash, not plaintext credentials"

    $logs = Run-Checked "docker" @("compose", "logs", "--no-color", "backend") "Application log inspection"
    Require (-not [string]::IsNullOrWhiteSpace($logs)) "No backend logs available for inspection"
    Require (-not $logs.Contains($token) -and -not $logs.Contains($env:STAGE1_BOOTSTRAP_ADMIN_TOKEN)) "Credential found in application logs"
    Write-Output "PASS: application logs contain neither device nor bootstrap credentials"
    Write-Output "Stage 1 runtime verification passed"
} catch {
    Write-Error "Stage 1 runtime verification failed: $($_.Exception.Message)"
    exit 1
} finally {
    $client.Dispose()
}
