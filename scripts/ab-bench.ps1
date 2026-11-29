# ab-bench.ps1 — run the A/B benchmark harness (tests/perf) against the ORIGINAL File Converter.
# Usage:
#   .\scripts\ab-bench.ps1                     # full: 550 files, 2 runs/side, both suites
#   .\scripts\ab-bench.ps1 -Count 100 -Runs 1  # quick pass
#   .\scripts\ab-bench.ps1 -WebpOnly           # skip the Scale 25% comparison
[CmdletBinding()]
param(
    [int]$Count = 550,
    [int]$Runs = 2,
    [int]$Pool = 0,          # 0 = NumCPU
    [switch]$WebpOnly,
    [int]$TimeoutMin = 25
)
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Push-Location $root
try {
    $env:FC_AB = "1"
    $env:FC_AB_COUNT = "$Count"
    $env:FC_AB_RUNS = "$Runs"
    if ($Pool -gt 0) { $env:FC_AB_POOL = "$Pool" }
    $env:FC_AB_TIMEOUT = "$TimeoutMin"
    if ($WebpOnly) { $env:FC_AB_SUITES = "" } else { $env:FC_AB_SUITES = "scale25" }
    $env:PYTHONIOENCODING = "utf-8"
    go test -timeout 180m -v ./tests/perf/ -run "TestAB"
    exit $LASTEXITCODE
} finally {
    Pop-Location
}
