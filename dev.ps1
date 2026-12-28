[CmdletBinding()]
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
    $exe = [IO.Path]::GetFullPath((Join-Path $out 'WeTerm.exe'))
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
    # Keep the running desktop intact until the new binary is ready.
    $staged = Join-Path $out ([IO.Path]::GetRandomFileName())
    try {
        & $go build -ldflags '-H=windowsgui' -o $staged ./cmd/weterm
        CheckExit
        foreach ($app in (Get-Process -Name WeTerm -ErrorAction SilentlyContinue)) {
            if ($app.Path -and [IO.Path]::GetFullPath($app.Path) -eq $exe) {
                Write-Host "Stopping $exe (PID $($app.Id))"
                Stop-Process -InputObject $app -Force
                if (!$app.WaitForExit(10000)) { throw "Timed out stopping $exe" }
            }
        }
        Move-Item -LiteralPath $staged -Destination $exe -Force
    } finally {
        if (Test-Path -LiteralPath $staged) { Remove-Item -LiteralPath $staged }
    }
    if ($Smoke) {
        & $go run ./cmd/weterm --smoke
        CheckExit
        & $go test -tags=mcpintegration -count=1 -run '^TestDesktopMCP$' -v ./cmd/weterm
        CheckExit
    } elseif (!$BuildOnly) { & $exe }
} finally { Pop-Location }
