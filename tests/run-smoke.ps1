$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$env:PYTHONPATH = Join-Path $root '.tools\pydeps'

$python = Get-Command python -ErrorAction SilentlyContinue
if (-not $python) {
    throw 'Python 3 was not found.'
}

& $python.Source (Join-Path $PSScriptRoot 'smoke_test.py')
exit $LASTEXITCODE
