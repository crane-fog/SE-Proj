param([Parameter(Mandatory)][ValidateSet('windows','linux')][string]$Target)
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
Push-Location "$root/src/frontend"
try {
    pnpm install --frozen-lockfile
    if ($LASTEXITCODE) { throw 'pnpm install failed' }
    pnpm build --outDir ../backend/internal/api/static --emptyOutDir
    if ($LASTEXITCODE) { throw 'Vue build failed' }
} finally {
    Pop-Location
}

$output = if ($Target -eq 'windows') { 'simple-ops.exe' } else { 'simple-ops-linux-amd64' }
New-Item -ItemType Directory -Force "$root/bin" | Out-Null
$prior = $env:GOOS, $env:GOARCH, $env:CGO_ENABLED
Push-Location "$root/src/backend"
try {
    $env:GOOS = $Target
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '0'
    go build -trimpath -ldflags '-s -w' -o "../../bin/$output" .
    if ($LASTEXITCODE) { throw 'Go build failed' }
} finally {
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $prior
    Pop-Location
}
