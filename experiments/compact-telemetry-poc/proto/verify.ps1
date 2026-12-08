param(
    [Parameter(Mandatory = $true)][string]$Protoc,
    [Parameter(Mandatory = $true)][string]$Plugin
)

$ErrorActionPreference = 'Stop'
$protocPath = (Resolve-Path $Protoc).Path
$pluginPath = (Resolve-Path $Plugin).Path
if ((& $protocPath --version).Trim() -ne 'libprotoc 29.3' -or $LASTEXITCODE -ne 0) {
    throw 'Expected protoc 29.3'
}
if ((& $pluginPath --version).Trim() -ne 'protoc-gen-go.exe v1.36.6' -and
    (& $pluginPath --version).Trim() -ne 'protoc-gen-go v1.36.6') {
    throw 'Expected protoc-gen-go v1.36.6'
}
$moduleRoot = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$temp = Join-Path ([System.IO.Path]::GetTempPath()) ('telemetry-proto-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $temp | Out-Null
$oldGoWork = $env:GOWORK
try {
    & $protocPath "--proto_path=$PSScriptRoot" "--plugin=protoc-gen-go=$pluginPath" "--go_out=$temp" '--go_opt=paths=source_relative' 'telemetry.proto'
    if ($LASTEXITCODE -ne 0) { throw 'protoc generation failed' }
    Copy-Item (Join-Path $PSScriptRoot 'conformance_test.go') (Join-Path $temp 'conformance_test.go')
    Push-Location $temp
    try {
        $env:GOWORK = 'off'
        go mod init telemetry-conformance
        if ($LASTEXITCODE -ne 0) { throw 'go mod init failed' }
        go mod edit '-require=compact-telemetry-poc@v0.0.0' '-require=google.golang.org/protobuf@v1.36.6' "-replace=compact-telemetry-poc=$moduleRoot"
        if ($LASTEXITCODE -ne 0) { throw 'go mod edit failed' }
        go mod tidy
        if ($LASTEXITCODE -ne 0) { throw 'go mod tidy failed' }
        go test -count=1 -tags protoconformance -v .
        if ($LASTEXITCODE -ne 0) { throw 'generated protobuf conformance failed' }
    } finally {
        Pop-Location
    }
} finally {
    $env:GOWORK = $oldGoWork
    Remove-Item -LiteralPath $temp -Recurse -Force
}
