# run-stress-500.ps1 — Phase-3 stress gate runner (prompts/04 § Gate 2; GConverter build names).
# Runs the 550-file real-exe scenarios (2A webp + To Jpg scale/rotate), the IPC burst storm (2B)
# and the engine-level cancel/archive gates (2C/2D) against build/bin/*.exe with the bundled
# middleware resolved through docs/00 § 7.6 (never through the environment, so production
# resolution is what actually gets exercised).

$ErrorActionPreference = "Stop"
Set-Location (Join-Path $PSScriptRoot "..")

if (-not (Test-Path "build\bin\gconverter.exe")) {
    Write-Host "Building production binaries..." -ForegroundColor Cyan
    go build -trimpath -tags production -buildvcs=false -ldflags "-s -w -H windowsgui" -o build/bin/gconverter.exe .
    go build -trimpath -buildvcs=false -ldflags "-s -w -H windowsgui" -o build/bin/gconverter-launcher.exe ./cmd/shell-launcher
}

$env:FC_QA_STRESS = "1"
Write-Host "Running 550-file stress suite (expect tens of minutes; -race impossible on this toolchain)..." -ForegroundColor Cyan
go test -v -count=1 -timeout=90m ./tests/stress/...
$code = $LASTEXITCODE

# Dataset roots under %TEMP% (ทดสอบแปลงไฟล์ 550 รูป (Batch), fc-storm-2B-*, fc-cancel-2C-*,
# fc-archive-2D-*) are left in place on failure for inspection; remove manually after PASS.
exit $code
