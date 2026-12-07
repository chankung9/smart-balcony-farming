$ErrorActionPreference = 'Stop'

$protocVersion = & protoc --version
if ($LASTEXITCODE -ne 0 -or $protocVersion.Trim() -ne 'libprotoc 29.3') {
    throw "Expected protoc 29.3, got '$protocVersion'"
}

go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.6
if ($LASTEXITCODE -ne 0) {
    throw 'Failed to install pinned protoc-gen-go'
}

$goBin = (go env GOBIN).Trim()
if ([string]::IsNullOrWhiteSpace($goBin)) {
    $goBin = Join-Path (go env GOPATH) 'bin'
}
$env:PATH = "$goBin;$env:PATH"
protoc --go_out=. --go_opt=module=compact-telemetry-poc proto/telemetry.proto
if ($LASTEXITCODE -ne 0) {
    throw 'Protobuf code generation failed'
}
