param([switch]$BuildOnly,[switch]$Smoke)
$ErrorActionPreference = 'Stop'
function CheckExit { if ($LASTEXITCODE -ne 0) { throw "Command failed: $LASTEXITCODE" } }
Push-Location $PSScriptRoot
try {
    $localGo = Join-Path $PSScriptRoot '.tools/go/bin/go.exe'
    $go = if (Test-Path $localGo) { $localGo } else { 'go' }
    $frontend = Join-Path $PSScriptRoot 'cmd/weterm/frontend'
    $out = Join-Path $PSScriptRoot 'dist'
    New-Item -ItemType Directory -Force $out | Out-Null
    if (!(Test-Path (Join-Path $frontend 'dist/index.html'))) {
        New-Item -ItemType Directory -Force (Join-Path $frontend 'dist') | Out-Null
        Copy-Item (Join-Path $frontend 'index.html') (Join-Path $frontend 'dist/index.html')
    }
    $oldGenerate = $env:MYGO_GENERATE
    try {
        $env:MYGO_GENERATE = Join-Path $frontend 'adapter.ts'
        & $go run ./cmd/weterm
        CheckExit
    } finally { $env:MYGO_GENERATE = $oldGenerate }
    Push-Location $frontend
    try {
        if (!(Test-Path 'node_modules/.bin/vite.cmd')) { npm.cmd ci --no-audit --no-fund; CheckExit }
        npm.cmd run build
        CheckExit
    } finally { Pop-Location }
    & $go test ./...
    CheckExit
    & $go build -o (Join-Path $out 'weterm-mcp.exe') ./cmd/weterm-mcp
    CheckExit
    & $go build -o (Join-Path $out 'weterm-demo.exe') ./cmd/weterm-demo
    CheckExit
    & $go build -ldflags '-H=windowsgui' -o (Join-Path $out 'WeTerm.exe') ./cmd/weterm
    CheckExit
    if ($Smoke) {
        & $go run ./cmd/weterm --smoke
        CheckExit
        & $go test -tags=mcpintegration -count=1 -run '^TestDesktopMCP$' -v ./cmd/weterm
        CheckExit
    } elseif (!$BuildOnly) { & (Join-Path $out 'WeTerm.exe') }
} finally { Pop-Location }