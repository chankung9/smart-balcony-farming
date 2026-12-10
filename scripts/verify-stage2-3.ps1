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

function New-CryptoBytes([int]$length) {
    $bytes = New-Object byte[] $length
    $generator = [System.Security.Cryptography.RandomNumberGenerator]::Create()
    try { $generator.GetBytes($bytes) } finally { $generator.Dispose() }
    return ,$bytes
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

function Wait-ReportedRevision([int64]$revision, [string]$policyVersion) {
    for ($attempt = 0; $attempt -lt 30; $attempt++) {
        $reported = Send-AdminRequest GET "/management/devices/$env:DEVICE_ID/reported-state"
        if ($reported.Status -eq 200 -and $reported.Body.desired_revision -eq $revision -and
            $reported.Body.active_policy_version -eq $policyVersion) {
            return $reported.Body
        }
        Start-Sleep -Seconds 1
    }
    throw "Device did not report desired revision $revision with policy $policyVersion"
}

function New-TelemetryMessage([int64]$sequence, [double]$value, [string]$timestamp = "") {
    if (-not $timestamp) { $timestamp = [DateTimeOffset]::UtcNow.ToString("o") }
    return @{
        message_id = [guid]::NewGuid().ToString()
        device_id = $env:DEVICE_ID
        type = "telemetry"
        sequence = $sequence
        sent_at = [DateTimeOffset]::UtcNow.ToString("o")
        observations = @(@{
            metric = "soil_water_content"; value = $value; unit = "m3/m3"; timestamp = $timestamp
            provider_id = "virtual-node"; source_type = "simulation"; quality_status = "valid"
            spatial_context = @{ site_id = "balcony"; support = "whole_container_soil_volume" }
            temporal_resolution = "PT15M"
        })
    }
}

function Publish-Policy([string]$version, [double]$threshold, [int]$duration, [int64]$revision) {
    $policy = @{
        policy_id = "soil-moisture-watering"
        version = $version
        parameters = @{ dry_threshold = $threshold; pump_duration_seconds = $duration }
        rules = @(@{
            id = "water-when-dry"
            condition = @{ metric = "soil_water_content"; operator = "<"; parameter = "dry_threshold" }
            actions = @(@{ actuator = "water_pump"; duration_parameter = "pump_duration_seconds" })
        })
    }
    $body = @{ policy = $policy; configuration = $script:configuration } | ConvertTo-Json -Depth 20 -Compress
    $response = Send-AdminRequest PUT "/management/devices/$env:DEVICE_ID/desired-state" $body
    Require ($response.Status -eq 201 -and $response.Body.revision -eq $revision) `
        "Desired policy revision $revision was not published"
    return $response.Body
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

function Start-FinalNode {
    $env:NODE_STEPS = "480"
    $env:NODE_STEP_DELAY_SECONDS = "1"
    $env:NODE_START_AT = $script:logicalStart
    $stdout = Join-Path $workDirectory "stage5-node.log"
    $stderr = Join-Path $workDirectory "stage5-node.err"
    $script:nodeLogPath = $stdout
    $process = Start-Process -FilePath $nodeBinary -WorkingDirectory $repositoryRoot `
        -PassThru -RedirectStandardOutput $stdout -RedirectStandardError $stderr
    Require ($null -ne $process) "Virtual node process did not start"
    $script:nodeProcess = $process
    $script:nodeLogs += @($stdout, $stderr)
}

function Get-NodeProgress {
    if (-not (Test-Path $script:nodeLogPath)) { return -1 }
    $steps = @()
    foreach ($line in (Get-Content -LiteralPath $script:nodeLogPath -Tail 20)) {
        if ($line -match '"step":\s*(\d+)') { $steps += [int64]$Matches[1] }
    }
    if ($steps.Count -eq 0) { return -1 }
    return ($steps | Measure-Object -Maximum).Maximum
}

function Wait-NodeStep([int]$step, [int]$timeoutSeconds = 120) {
    for ($attempt = 0; $attempt -lt $timeoutSeconds; $attempt++) {
        if ($script:nodeProcess.HasExited) {
            throw "Virtual node exited before logical step $step"
        }
        if ((Get-NodeProgress) -ge $step) { return }
        Start-Sleep -Seconds 1
    }
    throw "Virtual node did not reach logical step $step within $timeoutSeconds seconds"
}

function Read-NodeTrace {
    $trace = @()
    foreach ($line in (Get-Content -LiteralPath $script:nodeLogPath)) {
        try {
            $entry = $line | ConvertFrom-Json
            if ($entry.msg -eq "autonomous interval completed") { $trace += $entry }
        } catch {
            throw "Virtual node emitted a malformed structured log record"
        }
    }
    return ,$trace
}

function Complete-FinalNode {
    if (-not $script:nodeProcess.WaitForExit(900000)) {
        Stop-Process -Id $script:nodeProcess.Id
        throw "480-step virtual node run exceeded its 15-minute bound"
    }
    Require ($script:nodeProcess.ExitCode -eq 0) "480-step virtual node run failed"
    $trace = Read-NodeTrace
    $script:nodeProcess = $null
    return ,$trace
}

function Stop-Node {
    if ($script:nodeProcess -and -not $script:nodeProcess.HasExited) {
        Stop-Process -Id $script:nodeProcess.Id
        $script:nodeProcess.WaitForExit()
    }
    $script:nodeProcess = $null
}

function Wait-Postgres {
    for ($attempt = 0; $attempt -lt 90; $attempt++) {
        try {
            if ((Query-Database "SELECT 1;") -eq "1") { return }
        } catch { }
        Start-Sleep -Seconds 1
    }
    throw "PostgreSQL did not become ready after restart"
}

function Send-ConcurrentTelemetryPair([string]$body) {
    $requests = @()
    $tasks = @()
    try {
        foreach ($index in 1..2) {
            $request = [System.Net.Http.HttpRequestMessage]::new(
                [System.Net.Http.HttpMethod]::Post, "http://localhost:8080/devices/me/telemetry")
            [void]$request.Headers.TryAddWithoutValidation("X-API-Versions", "1")
            $request.Headers.Authorization = [System.Net.Http.Headers.AuthenticationHeaderValue]::new(
                "Bearer", $env:DEVICE_TOKEN)
            $request.Content = [System.Net.Http.StringContent]::new(
                $body, [System.Text.Encoding]::UTF8, "application/json")
            $requests += $request
            $tasks += $httpClient.SendAsync($request)
        }
        [System.Threading.Tasks.Task]::WaitAll([System.Threading.Tasks.Task[]]$tasks)
        $results = @()
        foreach ($task in $tasks) {
            $response = $task.GetAwaiter().GetResult()
            try {
                $content = $response.Content.ReadAsStringAsync().GetAwaiter().GetResult()
                $results += [PSCustomObject]@{
                    Status = [int]$response.StatusCode
                    Body = $content | ConvertFrom-Json
                }
            } finally {
                $response.Dispose()
            }
        }
        return ,$results
    } finally {
        foreach ($request in $requests) { $request.Dispose() }
    }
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
$nodeProcess = $null
$backendLogs = @()
$nodeLogs = @()
$workDirectory = Join-Path ([IO.Path]::GetTempPath()) ("sbf-stage5-" + [guid]::NewGuid().ToString("N"))
$null = New-Item -ItemType Directory -Path $workDirectory
$project = "sbf-stage5-" + [guid]::NewGuid().ToString("N")
$composeStarted = $false

try {
    [void](Invoke-Checked "docker" @("info") "Docker availability")
    [void](Invoke-Checked "docker" @("compose", "version") "Compose availability")
    [void](Invoke-Checked "go" @("version") "Go availability")
    $env:COMPOSE_PROJECT_NAME = $project
    $env:POSTGRES_DB = "smart_balcony"
    $env:POSTGRES_USER = "smart"
    $env:POSTGRES_PASSWORD = [BitConverter]::ToString((New-CryptoBytes 32)).Replace("-", "").ToLowerInvariant()
    $env:ADMIN_USERNAME = "stage5-integration-admin"
    $script:adminPassword = [Convert]::ToBase64String((New-CryptoBytes 24)).TrimEnd("=").Replace("+", "-").Replace("/", "_")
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
    $registration = Send-AdminRequest POST /management/devices '{"name":"stage5-virtual-node"}'
    Require ($registration.Status -eq 201) "Protected device registration failed"
    $deviceID = [guid]::Parse($registration.Body.device.id).ToString()
    $env:DEVICE_ID = $deviceID
    $env:DEVICE_TOKEN = $registration.Body.credential.token

    $script:configuration = @{
        model = @{ volume_l = 10; area_m2 = 0.05; capacity_vwc = 0.45; saturation_vwc = 0.65; initial_vwc = 0.4 }
        step_minutes = 15; et_mm_day = 6; rain_mm_day = 0; flow_rate_l_per_minute = 0.6
        safety = @{ max_pump_duration_seconds = 120; max_daily_delivered_l = 1.2; minimum_cooldown_minutes = 60 }
        provider_id = "virtual-node"; site_id = "balcony"; spatial_support = "whole_container_soil_volume"
    }
    $script:logicalStart = [DateTimeOffset]::UtcNow.AddDays(-5).ToString("o")
    Publish-Policy "1.0.0" 0.3 120 1 | Out-Null
    $deviceIdentity = Send-Request GET /devices/me $env:DEVICE_TOKEN
    Require ($deviceIdentity.Status -eq 200 -and $deviceIdentity.Body.device.id -eq $deviceID) "Registered device identity could not authenticate"
    Write-Output "PASS S01: device registration, identity, and separate device bearer authentication"

    Start-FinalNode
    Wait-NodeStep 19
    Require ([int](Query-Database "SELECT count(*) FROM ingested_messages WHERE device_id = '$deviceID' AND device_sequence BETWEEN 1 AND 20;") -eq 20) `
        "Virtual node did not persist the first 20 telemetry steps"
    Wait-ReportedRevision 1 "1.0.0" | Out-Null
    Write-Output "PASS S02: live node telemetry and reported initial desired state persist over HTTP/PostgreSQL"

    Wait-NodeStep 39
    $invalidPolicy = @{
        policy_id = "soil-moisture-watering"; version = "invalid"
        parameters = @{ dry_threshold = 1.1; pump_duration_seconds = 120 }
        rules = @(@{
            id = "water-when-dry"
            condition = @{ metric = "soil_water_content"; operator = "<"; parameter = "dry_threshold" }
            actions = @(@{ actuator = "water_pump"; duration_parameter = "pump_duration_seconds" })
        })
    }
    $invalidDesiredBody = @{ policy = $invalidPolicy; configuration = $script:configuration } |
        ConvertTo-Json -Depth 20 -Compress
    $invalidDesired = Send-AdminRequest PUT "/management/devices/$deviceID/desired-state" $invalidDesiredBody
    $retainedDesired = Send-AdminRequest GET "/management/devices/$deviceID/desired-state"
    Require ($invalidDesired.Status -eq 422 -and $invalidDesired.Body.error.code -eq "invalid_desired_state" -and
        $retainedDesired.Status -eq 200 -and $retainedDesired.Body.revision -eq 1 -and
        $retainedDesired.Body.policy.version -eq "1.0.0") "Invalid desired policy replaced or obscured the last valid revision"
    Write-Output "PASS S07: invalid policy rejected without changing the last valid desired revision"

    Wait-NodeStep 59
    Stop-Backend
    Wait-NodeStep 69
    Start-Backend
    Require ((Send-AdminRequest GET /management/session).Status -eq 401) "Backend restart retained an in-memory administrator session"
    Login-Admin
    Wait-ReportedRevision 1 "1.0.0" | Out-Null
    $backendMarker = Query-Database "SELECT message_id::text FROM ingested_messages WHERE device_id = '$deviceID' AND device_sequence = 10;"
    Require ((Query-Database "SELECT count(*) FROM ingested_messages WHERE device_id = '$deviceID' AND message_id = '$backendMarker';") -eq "1") `
        "Backend restart lost a previously committed telemetry message"
    Write-Output "PASS: backend restart invalidates its session and preserves committed PostgreSQL data"

    Wait-NodeStep 119
    Publish-Policy "1.1.0" 0.99 30 2 | Out-Null
    Wait-ReportedRevision 2 "1.1.0" | Out-Null
    Wait-NodeStep 130
    $policyTrace = Read-NodeTrace
    $beforePolicyChange = @($policyTrace | Where-Object { $_.step -ge 100 -and $_.step -lt 120 })
    $afterPolicyChange = @($policyTrace | Where-Object {
        $_.step -ge 120 -and $_.step -lt 130 -and $_.policy_revision -eq 2 -and $_.requested_water_l -gt 0
    })
    Require ($beforePolicyChange.Count -eq 20 -and
        @($beforePolicyChange | Where-Object { $_.requested_water_l -gt 0 }).Count -eq 0 -and
        $afterPolicyChange.Count -gt 0) "Policy change did not measurably change requested actuator behavior"
    Require ([math]::Abs([double]$beforePolicyChange[-1].soil_water_content -
        [double]$afterPolicyChange[0].soil_water_content) -lt 0.01) `
        "Policy behavior comparison did not use a sufficiently similar observed soil state"
    Write-Output "PASS S06: desired revision 2 converges to the node's reported active state"
    Write-Output "PASS S13: policy revision 2 measurably changes behavior from the same running node state"

    Wait-NodeStep 199 180
    Stop-Backend
    $messagesBeforePostgresRestart = [int](Query-Database "SELECT count(*) FROM ingested_messages WHERE device_id = '$deviceID';")
    Require ($messagesBeforePostgresRestart -ge 100) "Insufficient committed telemetry before PostgreSQL restart"
    $postgresMarker = Query-Database "SELECT message_id::text FROM ingested_messages WHERE device_id = '$deviceID' AND device_sequence = 100;"
    Wait-NodeStep 205 20
    [void](Compose @("restart", "postgres") "PostgreSQL restart")
    Wait-Postgres
    Require ((Query-Database "SELECT count(*) FROM ingested_messages WHERE device_id = '$deviceID';") -eq [string]$messagesBeforePostgresRestart) `
        "PostgreSQL restart changed the committed message count"
    Require ((Query-Database "SELECT count(*) FROM ingested_messages WHERE device_id = '$deviceID' AND message_id = '$postgresMarker';") -eq "1") `
        "PostgreSQL restart lost a previously committed message"
    Start-Backend
    Require ((Send-AdminRequest GET /management/session).Status -eq 401) "PostgreSQL/backend restart retained an administrator session"
    Login-Admin
    $restartedDesired = Send-AdminRequest GET "/management/devices/$deviceID/desired-state"
    Require ($restartedDesired.Status -eq 200 -and $restartedDesired.Body.revision -eq 2) `
        "PostgreSQL restart lost the latest desired policy revision"
    Wait-ReportedRevision 2 "1.1.0" | Out-Null
    Write-Output "PASS S10: backend and PostgreSQL restart preserve telemetry and desired/reported state"

    Wait-NodeStep 229
    Publish-Policy "1.2.0" 0.99 180 3 | Out-Null
    Wait-ReportedRevision 3 "1.2.0" | Out-Null
    Wait-NodeStep 249
    $safetyTrace = @(Read-NodeTrace | Where-Object {
        $_.step -ge 230 -and $_.step -lt 250 -and $_.policy_revision -eq 3 -and
            $_.requested_water_l -gt 0 -and $_.actual_delivered_water_l -eq 0
    })
    Require ($safetyTrace.Count -gt 0) "Node did not independently reject pump duration beyond its local safety limit"
    Require ([int](Query-Database "SELECT count(*) FROM device_events WHERE device_id = '$deviceID' AND event_type = 'safety_rejection';") -gt 0) `
        "Local safety rejection events were not persisted"
    Write-Output "PASS S12: local actuator safety rejects an unsafe requested duration; no physical delivery is inferred"

    Wait-NodeStep 259
    Publish-Policy "1.3.0" 0.99 30 4 | Out-Null
    Wait-ReportedRevision 4 "1.3.0" | Out-Null
    Wait-NodeStep 269

    Wait-NodeStep 419 180
    Stop-Backend
    $offlineCount = [int](Query-Database "SELECT count(*) FROM ingested_messages WHERE device_id = '$deviceID';")
    $offlineStartStep = Get-NodeProgress
    $offlineTargetStep = [int]$offlineStartStep + 10
    Wait-NodeStep $offlineTargetStep 20
    $offlineEndStep = Get-NodeProgress
    Require ($offlineEndStep -ge ($offlineStartStep + 10)) "Virtual node did not continue its logical steps while the backend was offline"
    Require ([int](Query-Database "SELECT count(*) FROM ingested_messages WHERE device_id = '$deviceID';") -eq $offlineCount) `
        "Telemetry was written to PostgreSQL while the backend was unavailable"
    Write-Output "PASS S08: autonomous logical progress continues during a bounded backend outage"
    Start-Backend
    Require ((Send-AdminRequest GET /management/session).Status -eq 401) "Backend restart retained an administrator session"
    Login-Admin
    Wait-ReportedRevision 4 "1.3.0" | Out-Null
    $trace = Complete-FinalNode

    Require ($trace.Count -eq 480) "Virtual node trace does not contain exactly 480 completed steps"
    Require ($script:configuration.step_minutes -eq 15) "Virtual node configuration did not use 15-minute logical steps"
    $traceStart = [DateTimeOffset]::Parse($trace[0].logical_time)
    $previousLogicalTime = $traceStart
    for ($index = 0; $index -lt 480; $index++) {
        Require ([int64]$trace[$index].step -eq $index) "Virtual node trace has a missing, repeated, or out-of-order logical step"
        Require ($trace[$index].logical_time -and $trace[$index].policy_revision -ge 1) "Logical step trace is missing time or active policy revision"
        $logicalTime = [DateTimeOffset]::Parse($trace[$index].logical_time)
        if ($index -gt 0) {
            Require (($logicalTime - $previousLogicalTime).TotalMinutes -eq 15) "Logical timestamps are not spaced exactly 15 minutes apart"
        }
        $previousLogicalTime = $logicalTime
    }
    Require (($previousLogicalTime - $traceStart).TotalMinutes -eq (479 * 15)) `
        "480 logical steps did not span five logical days at 15-minute intervals"
    $nodeMessageCount = [int](Query-Database "SELECT count(*) FROM ingested_messages WHERE device_id = '$deviceID' AND device_sequence BETWEEN 1 AND 480;")
    $nodeSequenceCount = [int](Query-Database "SELECT count(DISTINCT device_sequence) FROM ingested_messages WHERE device_id = '$deviceID' AND device_sequence BETWEEN 1 AND 480;")
    $nodeObservationCount = [int](Query-Database "SELECT count(*) FROM observations o JOIN ingested_messages m ON o.ingested_message_id = m.id WHERE m.device_id = '$deviceID' AND m.device_sequence BETWEEN 1 AND 480;")
    Require ($nodeMessageCount -eq 480 -and $nodeSequenceCount -eq 480 -and $nodeObservationCount -eq 480) `
        "Five-day telemetry persistence has missing or repeated messages, sequences, or observations"
    Write-Output "PASS S16: ordered 480-step trace and exactly 480 distinct persisted node messages/observations"

    Require ([int](Query-Database "SELECT count(*) FROM ingested_messages WHERE device_id = '$deviceID' AND device_sequence BETWEEN 1 AND 480;") -eq 480) `
        "Offline telemetry backlog was not completely synchronized after reconnect"
    Write-Output "PASS S09: buffered offline telemetry backlog synchronized after backend reconnection"
    Write-Output "PASS S15: local telemetry remains buffered during the outage and is synchronized after reconnect"
    Write-Output "PASS S02: all 480 logical-step observations are persisted in PostgreSQL"

    $nodeRangeFeedback = Query-Database "SELECT (CASE WHEN min(o.value) < 0.4 THEN 'true' ELSE 'false' END) || '|' || (CASE WHEN max(o.value) > 0.4 THEN 'true' ELSE 'false' END) FROM observations o JOIN ingested_messages m ON o.ingested_message_id = m.id WHERE m.device_id = '$deviceID' AND m.device_sequence BETWEEN 1 AND 480;"
    Require ($nodeRangeFeedback -eq "true|true") "Observed soil-water content did not show both environmental drying and irrigation feedback"
    Write-Output "PASS S14: simulated environmental observations show drying and subsequent irrigation feedback"

    $createRollbackTrigger = @'
CREATE OR REPLACE FUNCTION sbf_stage5_rollback_probe() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.sensor_source_id = 'stage5-rollback-probe' THEN
        RAISE EXCEPTION 'stage5 transaction rollback probe';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER sbf_stage5_rollback_probe
BEFORE INSERT ON observations
FOR EACH ROW EXECUTE FUNCTION sbf_stage5_rollback_probe();
'@
    try {
        [void](Query-Database $createRollbackTrigger)
        $beforeRollbackMessages = [int](Query-Database "SELECT count(*) FROM ingested_messages WHERE device_id = '$deviceID';")
        $beforeRollbackObservations = [int](Query-Database "SELECT count(*) FROM observations WHERE device_id = '$deviceID';")
        $rollbackMessage = New-TelemetryMessage 10005 0.41
        $rollbackMessage.observations[0].provider_id = "stage5-rollback-probe"
        $rollbackBody = @{ messages = @($rollbackMessage) } | ConvertTo-Json -Depth 20 -Compress
        $rollbackResponse = Send-Request POST /devices/me/telemetry $env:DEVICE_TOKEN $rollbackBody
        Require ($rollbackResponse.Status -eq 200 -and $rollbackResponse.Body.messages[0].status -eq "retryable") `
            "Injected PostgreSQL observation failure did not produce a retryable acknowledgement"
        Require ([int](Query-Database "SELECT count(*) FROM ingested_messages WHERE device_id = '$deviceID';") -eq $beforeRollbackMessages -and
            [int](Query-Database "SELECT count(*) FROM observations WHERE device_id = '$deviceID';") -eq $beforeRollbackObservations) `
            "PostgreSQL transaction failure left an idempotency row or observation partially committed"
        Write-Output "PASS T14: real PostgreSQL rolls back both idempotency and observation rows on an injected mid-transaction failure"
    } finally {
        [void](Query-Database "DROP TRIGGER IF EXISTS sbf_stage5_rollback_probe ON observations; DROP FUNCTION IF EXISTS sbf_stage5_rollback_probe();")
    }

    $beforeConcurrent = [int](Query-Database "SELECT count(*) FROM ingested_messages WHERE device_id = '$deviceID';")
    $beforeConcurrentObservations = [int](Query-Database "SELECT count(*) FROM observations WHERE device_id = '$deviceID';")
    $concurrentMessage = New-TelemetryMessage 10001 0.41
    $concurrentBody = @{ messages = @($concurrentMessage) } | ConvertTo-Json -Depth 20 -Compress
    $concurrentResponses = Send-ConcurrentTelemetryPair $concurrentBody
    $concurrentStatuses = @($concurrentResponses | ForEach-Object { $_.Body.messages[0].status })
    Require (@($concurrentResponses | Where-Object { $_.Status -eq 200 }).Count -eq 2 -and
        $concurrentStatuses -contains "accepted" -and $concurrentStatuses -contains "duplicate") `
        "Concurrent duplicate requests did not produce exactly one acceptance and one duplicate acknowledgement"
    Require ([int](Query-Database "SELECT count(*) FROM ingested_messages WHERE device_id = '$deviceID';") -eq ($beforeConcurrent + 1)) `
        "Concurrent duplicate requests created more than one message row"
    Require ([int](Query-Database "SELECT count(*) FROM observations WHERE device_id = '$deviceID';") -eq ($beforeConcurrentObservations + 1)) `
        "Concurrent duplicate requests created duplicate observation rows"
    Write-Output "PASS S03: concurrent duplicate delivery commits one message and acknowledges the other as duplicate"

    $beforePartialMessages = [int](Query-Database "SELECT count(*) FROM ingested_messages WHERE device_id = '$deviceID';")
    $beforePartialObservations = [int](Query-Database "SELECT count(*) FROM observations WHERE device_id = '$deviceID';")
    $validPartial = New-TelemetryMessage 10003 0.44
    $invalidPartial = New-TelemetryMessage 10004 1.1
    $partialBody = @{ messages = @($validPartial, $invalidPartial) } | ConvertTo-Json -Depth 20 -Compress
    $partialResponse = Send-Request POST /devices/me/telemetry $env:DEVICE_TOKEN $partialBody
    Require ($partialResponse.Status -eq 200 -and
        $partialResponse.Body.messages[0].status -eq "accepted" -and
        $partialResponse.Body.messages[1].status -eq "rejected") "Valid/invalid grouped telemetry did not receive independent acknowledgements"
    Require ([int](Query-Database "SELECT count(*) FROM ingested_messages WHERE device_id = '$deviceID';") -eq ($beforePartialMessages + 1) -and
        [int](Query-Database "SELECT count(*) FROM observations WHERE device_id = '$deviceID';") -eq ($beforePartialObservations + 1)) `
        "Rejected telemetry partially persisted or valid telemetry was lost"
    Write-Output "PASS S05: invalid telemetry rejected without partial persistence while valid batch member commits"

    $latestBefore = Send-Request GET /devices/me/observations/latest $env:DEVICE_TOKEN
    Require ($latestBefore.Status -eq 200 -and @($latestBefore.Body.observations).Count -gt 0) "Latest observation query failed"
    $latestTimestamp = [DateTimeOffset]::Parse($latestBefore.Body.observations[0].timestamp)
    $beforeDelayedObservations = [int](Query-Database "SELECT count(*) FROM observations WHERE device_id = '$deviceID';")
    $delayed = New-TelemetryMessage 10000 0.05 $latestTimestamp.AddHours(-2).ToString("o")
    $delayedBody = @{ messages = @($delayed) } | ConvertTo-Json -Depth 20 -Compress
    $delayedResponse = Send-Request POST /devices/me/telemetry $env:DEVICE_TOKEN $delayedBody
    Require ($delayedResponse.Status -eq 200 -and $delayedResponse.Body.messages[0].status -eq "accepted") `
        "Delayed observation was not retained"
    $latestAfter = Send-Request GET /devices/me/observations/latest $env:DEVICE_TOKEN
    Require ([DateTimeOffset]::Parse($latestAfter.Body.observations[0].timestamp) -eq $latestTimestamp) `
        "Out-of-order message regressed latest observation"
    Require ([int](Query-Database "SELECT count(*) FROM observations o JOIN ingested_messages m ON o.ingested_message_id = m.id WHERE m.device_id = '$deviceID' AND m.message_id = '$($delayed.message_id)' AND o.value = 0.05;") -eq 1) `
        "Out-of-order observation was not retained in history"
    Write-Output "PASS S04: out-of-order observation remains in history without regressing latest state"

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
    $managedEvents = Send-AdminRequest GET "/management/devices/$deviceID/events?limit=200"
    $reconciliation = Send-AdminRequest GET "/management/devices/$deviceID/reconciliation"
    $desiredHistory = Send-AdminRequest GET "/management/devices/$deviceID/desired-state/history?limit=20"
    $finalReported = Send-AdminRequest GET "/management/devices/$deviceID/reported-state"
    Require ($managedDevice.Status -eq 200 -and $managedDevice.Body.freshness_assessment -eq "recent_activity") "Management device identity/freshness API returned unexpected data"
    Require ($managedDesired.Status -eq 200 -and $managedDesired.Body.revision -eq 4 -and
        $managedDesired.Body.policy.version -eq "1.3.0") "Management desired-state API did not return the final policy"
    $managedLatestObservations = @($managedLatest.Body.observations)
    Require ($managedLatest.Status -eq 200 -and $managedLatestObservations.Count -gt 0) "Management latest-observation API returned no data"
    Require ($managedLatestObservations[0].observation.source_type -eq "simulation") "Management latest-observation API did not identify synthetic node data"
    Require ($managedHistory.Status -eq 200 -and @($managedHistory.Body.observations).Count -gt 0) "Management observation-history API returned no data"
    Require ($managedEvents.Status -eq 200 -and @($managedEvents.Body.events).Count -gt 0) "Management event-history API returned no data"
    Require ($reconciliation.Status -eq 200 -and $reconciliation.Body.status -eq "reconciled" -and
        $finalReported.Status -eq 200 -and $finalReported.Body.desired_revision -eq 4 -and
        $finalReported.Body.active_policy_version -eq "1.3.0") "Management reconciliation did not reflect the final reported state"
    Require ($desiredHistory.Status -eq 200 -and @($desiredHistory.Body.states).Count -eq 4) `
        "Desired-state history contains missing revisions or the invalid candidate"
    Require (@($managedEvents.Body.events | Where-Object { $_.event_type -eq "safety_rejection" }).Count -gt 0) `
        "Dashboard event API omitted local safety events"
    Require ([int](Query-Database "SELECT count(*) FROM device_events WHERE device_id = '$deviceID' AND event_type = 'actuation_simulated';") -gt 0) `
        "Simulated actuator outcomes were not persisted as events"
    Write-Output "PASS S11: dashboard APIs expose persisted observations, history, safety events, policy, and reconciled desired/reported state"
    Write-Output "PASS S07: only the four valid immutable policy revisions appear in desired-state history"

    $sha256 = [System.Security.Cryptography.SHA256]::Create()
    try {
        $expectedHash = [BitConverter]::ToString(
            $sha256.ComputeHash([System.Text.Encoding]::UTF8.GetBytes($env:DEVICE_TOKEN))
        ).Replace("-", "").ToLowerInvariant()
    } finally { $sha256.Dispose() }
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
    Write-Output "PASS S01-S16: Stage 5 five-day integrated acceptance completed; simulation does not establish physical-device behavior"
} catch {
    $failure = $_
    Write-Error "Stage 5 integrated acceptance failed at line $($failure.InvocationInfo.ScriptLineNumber): $($failure.Exception.Message)"
    exit 1
} finally {
    Stop-Node
    Stop-Backend
    $httpClient.Dispose()
    if ($composeStarted) {
        try { [void](Compose @("down", "--volumes", "--remove-orphans") "isolated Compose cleanup") }
        catch { Write-Warning "Isolated Compose cleanup failed: $($_.Exception.Message)" }
    }
    if (Test-Path $workDirectory) {
        Remove-Item -LiteralPath $workDirectory -Recurse -Force
    }
}
