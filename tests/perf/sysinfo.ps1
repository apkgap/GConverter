[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
Write-Output ("COMPUTER=" + $env:COMPUTERNAME)
Write-Output ("NUMCPU=" + [Environment]::ProcessorCount)
Write-Output ("LOCALAPPDATA=" + $env:LOCALAPPDATA)
$us = Join-Path $env:LOCALAPPDATA "FileConverter\Settings.user.xml"
Write-Output ("USERSETTINGS_EXISTS=" + (Test-Path $us))
if (Test-Path $us) {
    Write-Output ("USERSETTINGS_SHA=" + (Get-FileHash $us -Algorithm SHA256).Hash)
    Write-Output ("USERSETTINGS_SIZE=" + (Get-Item $us).Length)
    Write-Output ("USERSETTINGS_MTIME=" + (Get-Item $us).LastWriteTimeUtc.ToString("o"))
}
$dir = Join-Path $env:LOCALAPPDATA "FileConverter"
if (Test-Path $dir) {
    Get-ChildItem $dir -File | ForEach-Object {
        Write-Output ("USERDIR_FILE=" + $_.Name + "|" + $_.Length + "|" + (Get-FileHash $_.FullName -Algorithm SHA256).Hash)
    }
}
$fc = "C:\Program Files\File Converter\FileConverter.exe"
Write-Output ("ORIG_EXISTS=" + (Test-Path $fc))
if (Test-Path $fc) {
    Write-Output ("ORIG_SHA=" + (Get-FileHash $fc -Algorithm SHA256).Hash)
    Write-Output ("ORIG_SIZE=" + (Get-Item $fc).Length)
    $pd = Split-Path $fc -Parent
    Get-ChildItem $pd -Filter *.xml -File | ForEach-Object { Write-Output ("ORIGDIR_XML=" + $_.Name) }
    Write-Output ("ORIG_FFMPEG=" + (Test-Path (Join-Path $pd "ffmpeg.exe")))
    Write-Output ("ORIG_DEFAULTXML=" + (Test-Path (Join-Path $pd "Settings.default.xml")))
}
$cs = Get-CimInstance Win32_ComputerSystem
$os = Get-CimInstance Win32_OperatingSystem
$cpu = Get-CimInstance Win32_Processor
$gpu = Get-CimInstance Win32_VideoController | Select-Object -First 1
Write-Output ("MANUFACTURER=" + $cs.Manufacturer + " MODEL=" + $cs.Model)
Write-Output ("TOTALRAM_GB=" + [math]::Round($cs.TotalPhysicalMemory / 1GB, 2))
Write-Output ("FREERAM_GB=" + [math]::Round($os.FreePhysicalMemory / 1MB, 2))
Write-Output ("CPU_NAME=" + $cpu.Name)
Write-Output ("CPU_CORES=" + $cpu.NumberOfCores + " LOGICAL=" + $cpu.NumberOfLogicalProcessors)
if ($gpu) { Write-Output ("GPU=" + $gpu.Name) } else { Write-Output ("GPU=none") }
Write-Output ("OS=" + $os.Caption + " " + $os.Version)
$ps = Get-CimInstance Win32_PageFileUsage
foreach ($p in $ps) { Write-Output ("PAGEFILE=" + $p.Name + " " + $p.AllocatedBaseSize + "MB cur=" + $p.CurrentUsage + "MB") }
$disk = Get-CimInstance Win32_LogicalDisk -Filter "DeviceID='C:'"
Write-Output ("CDRIVE_FREE_GB=" + [math]::Round($disk.FreeSpace / 1GB, 1))
