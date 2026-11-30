[CmdletBinding()]
param(
    [switch]$Elevated
)

$ErrorActionPreference = 'Stop'
$root = $PSScriptRoot
$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$principal = New-Object Security.Principal.WindowsPrincipal($identity)
$isAdmin = $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)

if (-not $isAdmin) {
    if ($Elevated) {
        throw 'Administrator elevation failed; firewall rules were not installed.'
    }
    $arguments = @(
        '-NoProfile',
        '-ExecutionPolicy', 'Bypass',
        '-File', ('"{0}"' -f $PSCommandPath),
        '-Elevated'
    )
    Start-Process -FilePath 'powershell.exe' -Verb RunAs -ArgumentList $arguments
    Write-Host 'Requested administrator elevation. Approve it to install LumaShare rules.'
    exit
}

$programs = @(
    @{ Name = 'LumaShare App'; Path = (Join-Path $root 'LumaShare.exe') },
    @{ Name = 'LumaShare Engine'; Path = (Join-Path $root 'bin\goshs.exe') }
)

foreach ($program in $programs) {
    if (-not (Test-Path -LiteralPath $program.Path)) {
        throw "Program not found: $($program.Path)"
    }
    $displayName = $program.Name
    Get-NetFirewallRule -DisplayName $displayName -ErrorAction SilentlyContinue |
        Remove-NetFirewallRule
    New-NetFirewallRule `
        -DisplayName $displayName `
        -Direction Inbound `
        -Action Allow `
        -Program $program.Path `
        -Profile Private,Public `
        -Enabled True | Out-Null
    Write-Host "Allowed inbound program: $displayName"
}

Write-Host 'Firewall rules installed. Re-running is not needed when ports change.'
