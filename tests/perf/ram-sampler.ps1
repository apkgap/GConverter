# A/B RAM sampler: one persistent PowerShell loop polling Get-Process WorkingSet64 for
# the named processes every -IntervalMs milliseconds, appending CSV rows (flushed each tick):
#   unix_ms,core_bytes,web_bytes,procs
# core = sum of -Names; web = sum of msedgewebview2 (reported separately so the harness
# can show both "app+tools" and "incl. WebView2 runtime" peaks; legacy WPF has no webview).
# Stops when -StopFile exists or after -MaxSeconds.
param(
    [string]$Names = "gconverter,FileConverter,ffmpeg",
    [int]$IntervalMs = 200,
    [string]$Csv = "",
    [string]$StopFile = "",
    [int]$MaxSeconds = 1800
)
$nameList = $Names.Split(",") | ForEach-Object { $_.Trim() } | Where-Object { $_ }
$deadline = (Get-Date).AddSeconds($MaxSeconds)
$writer = $null
if ($Csv) {
    $writer = New-Object System.IO.StreamWriter($Csv, $false)
    $writer.AutoFlush = $true
    $writer.WriteLine("unix_ms,core_bytes,web_bytes,procs")
}
while ($true) {
    $core = 0
    $web = 0
    $count = 0
    foreach ($n in $nameList) {
        foreach ($p in (Get-Process -Name $n -ErrorAction SilentlyContinue)) {
            try { $core += $p.WorkingSet64; $count++ } catch {}
        }
    }
    foreach ($p in (Get-Process -Name "msedgewebview2" -ErrorAction SilentlyContinue)) {
        try { $web += $p.WorkingSet64 } catch {}
    }
    $nowMs = [long](([DateTime]::UtcNow - [DateTime]::new(1970,1,1)).TotalMilliseconds)
    if ($writer) { $writer.WriteLine(("{0},{1},{2},{3}" -f $nowMs, $core, $web, $count)) }
    if ($StopFile -and (Test-Path $StopFile)) { break }
    if ((Get-Date) -gt $deadline) { break }
    Start-Sleep -Milliseconds $IntervalMs
}
if ($writer) { $writer.Close() }
