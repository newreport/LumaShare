[CmdletBinding()]
param(
    [switch]$Restart
)

$ErrorActionPreference = 'Stop'
$root = $PSScriptRoot
$isWindows = [System.Runtime.InteropServices.RuntimeInformation]::IsOSPlatform(
    [System.Runtime.InteropServices.OSPlatform]::Windows
)
$exeSuffix = if ($isWindows) { '.exe' } else { '' }
$localGo = Join-Path $root (Join-Path '.tools\go\go\bin' ('go' + $exeSuffix))
$go = $localGo

if (-not (Test-Path -LiteralPath $localGo)) {
    $systemGo = Get-Command go -ErrorAction SilentlyContinue
    if (-not $systemGo) {
        throw 'Go toolchain not found. Restore .tools\go or install Go 1.27 or newer.'
    }
    $go = $systemGo.Source
} else {
    $env:GOROOT = Join-Path $root '.tools\go\go'
}

$env:GOPATH = Join-Path $root '.tools\gopath'
$env:GOCACHE = Join-Path $root '.tools\gocache'
$env:GOMODCACHE = Join-Path $root '.tools\gomodcache'
$env:CGO_ENABLED = '0'

$managerName = if ($isWindows) { 'LumaShare.exe' } else { 'lumashare' }
$engineName = 'goshs' + $exeSuffix
$processName = if ($isWindows) { 'LumaShare' } else { 'lumashare' }
$version = if ($env:LUMASHARE_VERSION) { $env:LUMASHARE_VERSION } else { '1.0.0' }
$guiFlags = if ($isWindows) { ' -H=windowsgui' } else { '' }
$appLdflags = "-s -w$guiFlags -X main.appVersion=$version"

$running = Get-Process -Name $processName -ErrorAction SilentlyContinue
if ($running) {
    Write-Host 'Stopping running LumaShare...'
    & (Join-Path $root $managerName) -stop
    Start-Sleep -Seconds 2
}

New-Item -ItemType Directory -Path (Join-Path $root 'bin') -Force | Out-Null

Write-Host 'Building protocol engine goshs...'
Push-Location (Join-Path $root 'third_party\goshs')
try {
    & $go build -trimpath -ldflags '-s -w' -o (Join-Path $root "bin\$engineName") .
    if ($LASTEXITCODE -ne 0) { throw 'goshs build failed' }
} finally {
    Pop-Location
}

Write-Host 'Checking and building LumaShare...'
Push-Location $root
try {
    & $go fmt ./...
    if ($LASTEXITCODE -ne 0) { throw 'go fmt failed' }
    & $go vet ./...
    if ($LASTEXITCODE -ne 0) { throw 'go vet failed' }
    & $go build -trimpath -ldflags $appLdflags -o (Join-Path $root $managerName) .
    if ($LASTEXITCODE -ne 0) { throw 'LumaShare build failed' }
} finally {
    Pop-Location
}

Write-Host "Build complete: $managerName and bin\$engineName"
if ($Restart) {
    $startArgs = @{
        FilePath         = Join-Path $root $managerName
        WorkingDirectory = $root
    }
    if ($isWindows) {
        $startArgs.WindowStyle = 'Hidden'
    }
    Start-Process @startArgs
    Write-Host 'LumaShare started.'
}
