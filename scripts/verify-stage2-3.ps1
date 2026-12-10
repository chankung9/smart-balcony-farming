$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

function Require($condition, [string]$message) {
    if (-not $condition) { throw $message }
}

function Invoke-Checked([string]$program, [string[]]$arguments, [string]$label) {
    $output = & $program @arguments 2>&1 | Out-String
    Require ($LASTEXITCODE -eq 0) "$label failed (command output withheld)"
    return $output.Trim()
}

function Compose([string[]]$arguments, [string]$label) {
    return Invoke-Checked "docker" (@("compose") + $arguments) $label
}

function Query-Database([string]$sql) {
    return Invoke-Checked "docker" @(
        "compose", "exec", "-T", "postgres", "psql",
        "-U", $env:POSTGRES_USER, "-d", $env:POSTGRES_DB,
        "-v", "ON_ERROR_STOP=1", "-At", "-c", $sql
    ) "PostgreSQL assertion query"
}

function Send-Request([string]$method, [string]$path, [string]$token, [string]$body = "", [string]$version = "1", [string]$csrf = "") {
    $request = [System.Net.Http.HttpRequestMessage]::new(
        [System.Net.Http.HttpMethod]::new($method), "http://localhost:8080$path")
    $response = $null
    try {
        if ($null -ne $version) { [void]$request.Headers.TryAddWithoutValidation("X-API-Versions", $version) }
        if ($token) {
            $request.Headers.Authorization = [System.Net.Http.Headers.AuthenticationHeaderValue]::new("Bearer", $token)
        }
        if ($csrf) { [void]$request.Headers.TryAddWithoutValidation("X-CSRF-Token", $csrf) }
        if ($body) {
            $request.Content = [System.Net.Http.StringContent]::new(
                $body, [System.Text.Encoding]::UTF8, "application/json")
        }
        $response = $httpClient.SendAsync($request).GetAwaiter().GetResult()
        $content = $response.Content.ReadAsStringAsync().GetAwaiter().GetResult()
        $parsed = $null
        if ($content) {
            try { $parsed = $content | ConvertFrom-Json } catch { $parsed = $null }
        }
        $selectedVersion = ""
        if ($response.Headers.Contains("X-API-Versions")) {
            $selectedVersion = $response.Headers.GetValues("X-API-Versions") -join ","
        }
        return [PSCustomObject]@{
            Status = [int]$response.StatusCode
            Body = $parsed
            RawBody = $content
            Version = $selectedVersion
        }
    } catch {
        throw "HTTP request failed: $method $path (response details withheld)"
    } finally {
        if ($response) { $response.Dispose() }
        $request.Dispose()
    }
}

function Send-AdminRequest([string]$method, [string]$path, [string]$body = "") {
    $csrf = ""
    if ($method -in @("POST", "PUT", "PATCH", "DELETE")) { $csrf = $script:adminCsrf }
    return Send-Request $method $path "" $body "1" $csrf
}

function Login-Admin {
    $csrfResponse = Send-Request GET /management/csrf "" ""
    Require ($csrfResponse.Status -eq 200 -and $csrfResponse.Body.csrf_token) "Administrator login CSRF bootstrap failed"
    $credentials = @{ username = $env:ADMIN_USERNAME; password = $script:adminPassword } | ConvertTo-Json -Compress
    $login = Send-Request POST /management/session "" $credentials "1" $csrfResponse.Body.csrf_token
    Require ($login.Status -eq 200 -and $login.Body.csrf_token) "Administrator login failed"
    $script:adminCsrf = $login.Body.csrf_token
}

function Start-Backend {
    $stdout = Join-Path $workDirectory ("backend-" + [guid]::NewGuid().ToString("N") + ".log")
    $stderr = Join-Path $workDirectory ("backend-" + [guid]::NewGuid().ToString("N") + ".err")
    $process = Start-Process -FilePath $backendBinary -WorkingDirectory $repositoryRoot `
        -PassThru -RedirectStandardOutput $stdout -RedirectStandardError $stderr
    $script:backendProcess = $process
    $script:backendLogs += @($stdout, $stderr)
    $ready = $false
    for ($attempt = 0; $attempt -lt 30; $attempt++) {
        try {
            $health = Send-Request GET /health "" ""
            $readiness = Send-Request GET /ready "" ""
            if ($health.Status -eq 200 -and $readiness.Status -eq 200) {
                $ready = $true
                break
            }
        } catch { }
        if ($process.HasExited) { break }
        Start-Sleep -Seconds 1
    }
    Require $ready "Backend did not become ready"
}

function Stop-Backend {
    if ($script:backendProcess -and -not $script:backendProcess.HasExited) {
        Stop-Process -Id $script:backendProcess.Id
        $script:backendProcess.WaitForExit()
    }
    $script:backendProcess = $null
}

function Run-Node([int]$steps, [int]$delaySeconds, [string]$label) {
    $env:NODE_STEPS = [string]$steps
    $env:NODE_STEP_DELAY_SECONDS = [string]$delaySeconds
    $stdout = Join-Path $workDirectory ($label + ".log")
    $stderr = Join-Path $workDirectory ($label + ".err")
    $process = Start-Process -FilePath $nodeBinary -WorkingDirectory $repositoryRoot `
        -PassThru -RedirectStandardOutput $stdout -RedirectStandardError $stderr
    if (-not $process.WaitForExit(60000)) {
        Stop-Process -Id $process.Id
        throw "Virtual node did not finish its bounded integration run"
    }
    Require ($process.ExitCode -eq 0) "Virtual node integration process failed"
    $script:nodeLogs += @($stdout, $stderr)
}

$repositoryRoot = (Get-Location).Path
Require (Test-Path (Join-Path $repositoryRoot "compose.yml")) "Run this script from the repository root"
Add-Type -AssemblyName System.Net.Http
$cookieContainer = [System.Net.CookieContainer]::new()
$httpHandler = [System.Net.Http.HttpClientHandler]::new()
$httpHandler.CookieContainer = $cookieContainer
$httpClient = [System.Net.Http.HttpClient]::new($httpHandler)
$httpClient.Timeout = [TimeSpan]::FromSeconds(5)
$backendProcess = $null
$backendLogs = @()
$nodeLogs = @()
$workDirectory = Join-Path ([IO.Path]::GetTempPath()) ("sbf-stage23-" + [guid]::NewGuid().ToString("N"))
$null = New-Item -ItemType Directory -Path $workDirectory
$project = "sbf-stage23-" + [guid]::NewGuid().ToString("N")
$composeStarted = $false

try {
    [void](Invoke-Checked "docker" @("info") "Docker availability")
    [void](Invoke-Checked "docker" @("compose", "version") "Compose availability")
    [void](Invoke-Checked "go" @("version") "Go availability")
    $env:COMPOSE_PROJECT_NAME = $project
    $env:POSTGRES_DB = "smart_balcony"
    $env:POSTGRES_USER = "smart"
    $env:POSTGRES_PASSWORD = [Convert]::ToHexString([System.Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).ToLowerInvariant()
    $env:ADMIN_USERNAME = "stage4-integration-admin"
    $script:adminPassword = [Convert]::ToBase64String([System.Security.Cryptography.RandomNumberGenerator]::GetBytes(24)).TrimEnd("=").Replace("+", "-").Replace("/", "_")
    $env:ADMIN_PASSWORD_HASH = $script:adminPassword | & go run ./cmd/admin-password-hash 2>&1 | Out-String
    Require ($LASTEXITCODE -eq 0 -and $env:ADMIN_PASSWORD_HASH.Trim().StartsWith('$2')) "Administrator bcrypt hash generation failed"
    $env:ADMIN_PASSWORD_HASH = $env:ADMIN_PASSWORD_HASH.Trim()
    $script:adminCsrf = ""
    $env:COMPOSE_DATABASE_URL = "postgres://smart:$($env:POSTGRES_PASSWORD)@postgres:5432/smart_balcony?sslmode=disable"
    $env:DATABASE_URL = "postgres://smart:$($env:POSTGRES_PASSWORD)@localhost:5432/smart_balcony?sslmode=disable"

    $env:BACKEND_URL = "http://localhost:8080"
    $env:NODE_DATA_DIR = Join-Path $workDirectory "node-data"
    $null = Invoke-Checked "go" @("build", "-o", (Join-Path $workDirectory "backend"), "./cmd/backend") "Backend build"
    $backendBinary = Join-Path $workDirectory "backend"
    $null = Invoke-Checked "go" @("build", "-o", (Join-Path $workDirectory "virtual-node"), "./cmd/virtual-node") "Virtual node build"
    $nodeBinary = Join-Path $workDirectory "virtual-node"

    $composeStarted = $true
    [void](Compose @("up", "-d", "--wait", "--wait-timeout", "90", "postgres") "PostgreSQL startup")
    Require ((Query-Database "SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public';") -eq "0") "Expected a clean database"

    Start-Backend
    Require ((Query-Database "SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public';") -eq "0") "Backend startup ran implicit migrations"
    Stop-Backend
    Write-Output "PASS: clean PostgreSQL startup and no implicit migrations"

    $migrationStatus = Invoke-Checked "go" @("run", "./cmd/migrate", "status") "Migration status"
    Require ($migrationStatus -match "(?m)^version=none dirty=false\r?$") "Expected an unmigrated database"
    [void](Invoke-Checked "go" @("run", "./cmd/migrate", "up") "Explicit migrations")
    $migrationStatus = Invoke-Checked "go" @("run", "./cmd/migrate", "status") "Migration status"
    Require ($migrationStatus -match "(?m)^version=2 dirty=false\r?$") "Expected migration version 2"
    Start-Backend
    Write-Output "PASS: explicit PostgreSQL migrations 1-2 and HTTP/database readiness"

    $unauthorized = Send-Request GET /management/devices "untrusted-admin-token" ""
    Require ($unauthorized.Status -eq 401) "Legacy administrator bearer credential granted management access"
    Login-Admin
    $session = Send-AdminRequest GET /management/session
    Require ($session.Status -eq 200 -and $session.Body.username -eq $env:ADMIN_USERNAME) "Administrator session could not be queried"
    $csrfRejected = Send-Request POST /management/devices "" '{"name":"csrf-must-be-required"}'
    Require ($csrfRejected.Status -eq 403 -and $csrfRejected.Body.error.code -eq "csrf_failed") "Management mutation without CSRF was accepted"
    Write-Output "PASS: bcrypt administrator login, server-side session, bearer separation, and CSRF enforcement"

    foreach ($case in @(
        @{ Version = $null; Code = "api_version_missing" },
        @{ Version = "one"; Code = "api_version_malformed" },
        @{ Version = "2"; Code = "api_version_unsupported" }
    )) {
        $result = Send-Request GET /devices/me "" "" $case.Version
        Require ($result.Status -eq 400 -and $result.Body.error.code -eq $case.Code) "API version rejection failed"
    }
    $registration = Send-AdminRequest POST /management/devices '{"name":"stage23-virtual-node"}'
    Require ($registration.Status -eq 201) "Protected device registration failed"
    $deviceID = [guid]::Parse($registration.Body.device.id).ToString()
    $env:DEVICE_ID = $deviceID
    $env:DEVICE_TOKEN = $registration.Body.credential.token

    $policy = @{
        policy_id = "soil-moisture-watering"
        version = "1.0.0"
        parameters = @{ dry_threshold = 0.3; pump_duration_seconds = 120 }
        rules = @(@{
            id = "water-when-dry"
            condition = @{ metric = "soil_water_content"; operator = "<"; parameter = "dry_threshold" }
            actions = @(@{ actuator = "water_pump"; duration_parameter = "pump_duration_seconds" })
        })
    }
    $configuration = @{
        model = @{ volume_l = 10; area_m2 = 0.05; capacity_vwc = 0.45; saturation_vwc = 0.65; initial_vwc = 0.2 }
        step_minutes = 15; et_mm_day = 6; rain_mm_day = 0; flow_rate_l_per_minute = 0.6
        safety = @{ max_pump_duration_seconds = 120; max_daily_delivered_l = 1.2; minimum_cooldown_minutes = 60 }
        provider_id = "virtual-node"; site_id = "balcony"; spatial_support = "whole_container_soil_volume"
    }
    $desiredBody = @{ policy = $policy; configuration = $configuration } | ConvertTo-Json -Depth 20 -Compress
    $desired = Send-AdminRequest PUT "/management/devices/$deviceID/desired-state" $desiredBody
    Require ($desired.Status -eq 201 -and $desired.Body.revision -eq 1) "Desired policy/configuration publication failed"

    Run-Node 4 1 "node-online"
    $messageCount = [int](Query-Database "SELECT count(*) FROM ingested_messages WHERE device_id = '$deviceID';")
    $observationCount = [int](Query-Database "SELECT count(*) FROM observations WHERE device_id = '$deviceID';")
    $eventCount = [int](Query-Database "SELECT count(*) FROM device_events WHERE device_id = '$deviceID';")
    Require ($messageCount -ge 1 -and $observationCount -ge 1 -and $eventCount -ge 1) "Node did not persist observation and actuation event telemetry"
    $reported = Send-AdminRequest GET "/management/devices/$deviceID/reported-state"
    Require ($reported.Status -eq 200 -and $reported.Body.desired_revision -eq 1 -and
        $reported.Body.active_policy_version -eq "1.0.0") "Node did not report its actual active policy"
    Write-Output "PASS: real Go virtual node, HTTP ingestion, autonomous actuation, policy activation/reporting"

    $dashboard = Send-Request GET / "" ""
    $dashboardScript = Send-Request GET /app.js "" ""
    Require ($dashboard.Status -eq 200 -and $dashboard.RawBody.Contains("Administrator sign in")) "Embedded dashboard did not load"
    Require ($dashboardScript.Status -eq 200 -and $dashboardScript.RawBody.Contains("/management/devices?limit=100")) "Dashboard does not fetch management APIs"
    $managedDevices = Send-AdminRequest GET /management/devices
    Require ($managedDevices.Status -eq 200 -and @($managedDevices.Body.devices | Where-Object { $_.id -eq $deviceID }).Count -eq 1) "Dashboard device API did not return the registered device"
    $managedDevice = Send-AdminRequest GET "/management/devices/$deviceID"
    $managedDesired = Send-AdminRequest GET "/management/devices/$deviceID/desired-state"
    $managedLatest = Send-AdminRequest GET "/management/devices/$deviceID/observations/latest"
    $managedHistory = Send-AdminRequest GET "/management/devices/$deviceID/observations?limit=20"
    $managedEvents = Send-AdminRequest GET "/management/devices/$deviceID/events?limit=20"
    $reconciliation = Send-AdminRequest GET "/management/devices/$deviceID/reconciliation"
    $desiredHistory = Send-AdminRequest GET "/management/devices/$deviceID/desired-state/history?limit=20"
    Require ($managedDevice.Status -eq 200 -and $managedDevice.Body.freshness_assessment -eq "recent_activity") "Management device identity/freshness API returned unexpected data"
    Require ($managedDesired.Status -eq 200 -and $managedDesired.Body.revision -eq 1) "Management desired-state API did not return the published policy"
    $managedLatestObservations = @($managedLatest.Body.observations)
    Require ($managedLatest.Status -eq 200 -and $managedLatestObservations.Count -gt 0) "Management latest-observation API returned no data"
    Require ($managedLatestObservations[0].observation.source_type -eq "simulation") "Management latest-observation API did not return synthetic node data"
    Require ($managedHistory.Status -eq 200 -and @($managedHistory.Body.observations).Count -gt 0) "Management observation-history API returned no data"
    Require ($managedEvents.Status -eq 200 -and @($managedEvents.Body.events).Count -gt 0) "Management event-history API returned no data"
    Require ($reconciliation.Status -eq 200 -and $reconciliation.Body.status -eq "reconciled") "Management reconciliation API did not match desired/reported state"
    Require ($desiredHistory.Status -eq 200 -and @($desiredHistory.Body.states).Count -gt 0) "Policy/configuration history API returned no data"
    Write-Output "PASS: embedded dashboard and management APIs return persisted PostgreSQL-backed device, observation, event, policy, and reconciliation data"

    $storedBatch = Query-Database "SELECT json_build_object('messages', json_agg(payload ORDER BY device_sequence))::text FROM ingested_messages WHERE device_id = '$deviceID';"
    $replay = Send-Request POST /devices/me/telemetry $env:DEVICE_TOKEN $storedBatch
    Require ($replay.Status -eq 200 -and @($replay.Body.messages | Where-Object { $_.status -ne "duplicate" }).Count -eq 0) "Telemetry replay was not deduplicated"
    Require ([int](Query-Database "SELECT count(*) FROM observations WHERE device_id = '$deviceID';") -eq $observationCount) "Replay duplicated observations"
    Require ([int](Query-Database "SELECT count(*) FROM device_events WHERE device_id = '$deviceID';") -eq $eventCount) "Replay duplicated events"
    Write-Output "PASS: committed replay acknowledged duplicate without duplicating history"

    $latestBefore = Send-Request GET /devices/me/observations/latest $env:DEVICE_TOKEN
    Require ($latestBefore.Status -eq 200 -and @($latestBefore.Body.observations).Count -gt 0) "Latest observation query failed"
    $latestTimestamp = [DateTimeOffset]::Parse($latestBefore.Body.observations[0].timestamp)
    $olderTimestamp = $latestTimestamp.AddHours(-2).ToString("o")
    $oldValue = 0.05
    $delayed = @{
        messages = @(@{
            message_id = [guid]::NewGuid().ToString(); device_id = $deviceID; type = "telemetry"
            sequence = 1000; sent_at = [DateTimeOffset]::UtcNow.ToString("o")
            observations = @(@{
                metric = "soil_water_content"; value = $oldValue; unit = "m3/m3"; timestamp = $olderTimestamp
                provider_id = "virtual-node"; source_type = "simulation"; quality_status = "valid"
                spatial_context = @{ site_id = "balcony"; support = "whole_container_soil_volume" }
                temporal_resolution = "PT15M"
            })
        })
    } | ConvertTo-Json -Depth 20 -Compress
    $delayedResponse = Send-Request POST /devices/me/telemetry $env:DEVICE_TOKEN $delayed
    Require ($delayedResponse.Status -eq 200 -and $delayedResponse.Body.messages[0].status -eq "accepted") "Delayed observation was not retained"
    $latestAfter = Send-Request GET /devices/me/observations/latest $env:DEVICE_TOKEN
    Require ([DateTimeOffset]::Parse($latestAfter.Body.observations[0].timestamp) -eq $latestTimestamp) "Out-of-order message regressed latest observation"
    Write-Output "PASS: delayed observation persisted without latest-state regression"

    Stop-Backend
    $beforeOutage = [int](Query-Database "SELECT count(*) FROM ingested_messages WHERE device_id = '$deviceID';")
    Run-Node 2 1 "node-offline"
    Start-Backend
    Login-Admin
    Run-Node 1 0 "node-reconnect"
    $afterReconnect = [int](Query-Database "SELECT count(*) FROM ingested_messages WHERE device_id = '$deviceID';")
    Require ($afterReconnect -ge ($beforeOutage + 3)) "Buffered offline messages did not synchronize after reconnect"
    $reported = Send-AdminRequest GET "/management/devices/$deviceID/reported-state"
    Require ($reported.Status -eq 200 -and $reported.Body.desired_revision -eq 1) "Reported state was lost during reconnect"
    Write-Output "PASS: autonomous offline steps retained telemetry and backlog synchronized after reconnect"

    $expectedHash = [Convert]::ToHexString(
        [System.Security.Cryptography.SHA256]::HashData([System.Text.Encoding]::UTF8.GetBytes($env:DEVICE_TOKEN))
    ).ToLowerInvariant()
    Require ((Query-Database "SELECT encode(token_hash, 'hex') FROM device_credentials WHERE device_id = '$deviceID';") -ceq $expectedHash) "Device credential hash differs from SHA-256"
    $logs = ""
    foreach ($path in $backendLogs + $nodeLogs) {
        if (Test-Path $path) { $logs += Get-Content $path -Raw }
    }
    Require (-not $logs.Contains($env:DEVICE_TOKEN) -and -not $logs.Contains($script:adminPassword) -and
        -not $logs.Contains($env:ADMIN_PASSWORD_HASH)) "Credential found in process logs"
    Write-Output "PASS: registered credential stored as SHA-256 and secrets absent from logs"
    $logout = Send-AdminRequest DELETE /management/session
    Require ($logout.Status -eq 204) "Administrator logout failed"
    Require ((Send-Request GET /management/session "" "").Status -eq 401) "Administrator session remained valid after logout"
    Write-Output "PASS: administrator logout revokes the server-side session"
    Write-Output "Stage 2-4 integrated runtime verification passed"
} catch {
    Write-Error "Stage 2-4 runtime verification failed: $($_.Exception.Message)"
    exit 1
} finally {
    Stop-Backend
    $httpClient.Dispose()
    if ($composeStarted) {
        try { [void](Compose @("down", "--volumes", "--remove-orphans") "isolated Compose cleanup") } catch { }
    }
    if (Test-Path $workDirectory) {
        Remove-Item -LiteralPath $workDirectory -Recurse -Force
    }
}
