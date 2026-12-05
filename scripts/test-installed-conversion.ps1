#Requires -Version 7.0
[CmdletBinding()]
param(
    [string]$ProgramDirectory = (Join-Path $PSScriptRoot '../build/bin/installer-payload'),
    [ValidateRange(10, 300)][int]$TimeoutSeconds = 60
)

$ErrorActionPreference = 'Stop'
if (Get-Process gconverter -ErrorAction SilentlyContinue) {
    throw 'Close GConverter before this test so Explorer IPC cannot forward the job to the running instance.'
}

$payload = (Resolve-Path -LiteralPath $ProgramDirectory).Path
$fixture = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '../frontend/src/assets/logo.png')).Path
$scratch = New-Item -ItemType Directory -Path (Join-Path ([IO.Path]::GetTempPath()) ("gconverter-smoke-" + [guid]::NewGuid().ToString('N')))
$program = New-Item -ItemType Directory -Path (Join-Path $scratch.FullName 'โปรแกรม ทดสอบ')
$images = New-Item -ItemType Directory -Path (Join-Path $scratch.FullName 'ทดสอบ รูปภาพ')
$profile = New-Item -ItemType Directory -Path (Join-Path $scratch.FullName 'user-profile')
$converter = Join-Path $program.FullName 'gconverter.exe'
$launcher = Join-Path $program.FullName 'gconverter-launcher.exe'
$ffmpeg = Join-Path $program.FullName 'ffmpeg.exe'
$input = Join-Path $images.FullName 'ไฟล์ ที่ 1.png'
$output = Join-Path $images.FullName 'ไฟล์ ที่ 1.webp'
$diagnostics = Join-Path $profile.FullName 'FileConverter/Diagnostics.log'

foreach ($file in 'gconverter.exe', 'gconverter-launcher.exe', 'ffmpeg.exe') {
    Copy-Item -LiteralPath (Join-Path $payload $file) -Destination $program.FullName
}
Copy-Item -LiteralPath $fixture -Destination $input

# Deny output creation in the copied program directory without touching Program Files or the real install.
$originalAcl = Get-Acl -LiteralPath $program.FullName
$protectedAcl = Get-Acl -LiteralPath $program.FullName
$currentUser = [Security.Principal.WindowsIdentity]::GetCurrent().User
$rights = [Security.AccessControl.FileSystemRights]'CreateFiles, CreateDirectories'
$deny = [Security.AccessControl.FileSystemAccessRule]::new($currentUser, $rights, 'Deny')
$protectedAcl.AddAccessRule($deny)
Set-Acl -LiteralPath $program.FullName -AclObject $protectedAcl

function Get-TestProcess([string]$name, [string]$path) {
    Get-Process -Name $name -ErrorAction SilentlyContinue | Where-Object Path -eq $path
}

try {
    $probe = Join-Path $program.FullName 'write-probe'
    try {
        [IO.File]::WriteAllText($probe, 'probe')
        throw 'The program directory write protection is not active.'
    } catch [UnauthorizedAccessException] {
        # Expected for a Program Files-style application directory.
    }

    $start = [Diagnostics.ProcessStartInfo]::new($launcher)
    $start.UseShellExecute = $false
    $start.CreateNoWindow = $true
    $start.WorkingDirectory = $images.FullName
    $start.Environment['LOCALAPPDATA'] = $profile.FullName
    $start.Environment['GCONVERTER_GROUP_OUTPUTS'] = '0'
    $start.Environment['GCONVERTER_NO_BATCH_FAN'] = '1'
    $null = $start.Environment.Remove('FILE_CONVERTER_GO_MIDDLEWARE')
    $null = $start.Environment.Remove('GCONVERTER_MIDDLEWARE')
    foreach ($argument in '--conversion-preset', 'To Webp', $input) {
        $start.ArgumentList.Add($argument)
    }

    $process = [Diagnostics.Process]::Start($start)
    try {
        if (!$process.WaitForExit(20000) -or $process.ExitCode -ne 0) {
            throw 'Explorer launcher did not exit successfully.'
        }
    } finally {
        if (!$process.HasExited) { $process.Kill() }
        $process.Dispose()
    }

    $deadline = [DateTime]::UtcNow.AddSeconds($TimeoutSeconds)
    $complete = $false
    do {
        $encoder = @(Get-TestProcess 'ffmpeg' $ffmpeg)
        if ($encoder | Where-Object MainWindowHandle -ne 0) {
            throw 'The bundled FFmpeg exposed a window.'
        }
        if (Test-Path -LiteralPath $diagnostics) {
            $log = Get-Content -LiteralPath $diagnostics -Raw -Encoding utf8
            $complete = $log -and $log.Contains("Execute command: $ffmpeg ") -and $log.Contains('Conversion Succeed!')
        }
        if ($complete -and !$encoder -and (Test-Path -LiteralPath $output)) { break }
        Start-Sleep -Milliseconds 100
    } while ([DateTime]::UtcNow -lt $deadline)

    if (!$complete) { throw "Conversion did not complete with the bundled FFmpeg. See $diagnostics" }
    if (Get-TestProcess 'ffmpeg' $ffmpeg) { throw 'Bundled FFmpeg is still running after conversion.' }
    $bytes = [IO.File]::ReadAllBytes($output)
    if ($bytes.Length -lt 12 -or [Text.Encoding]::ASCII.GetString($bytes, 0, 4) -cne 'RIFF' -or
        [Text.Encoding]::ASCII.GetString($bytes, 8, 4) -cne 'WEBP') {
        throw 'The output does not contain a non-empty RIFF/WebP image.'
    }
    Write-Output "PASS: $output ($($bytes.Length) bytes)"
    Write-Output 'Verified bundled FFmpeg, Unicode and spaces, a write-protected program directory, and no remaining test FFmpeg process.'
} finally {
    $testApps = @(Get-TestProcess 'gconverter' $converter)
    foreach ($app in $testApps) {
        if ($app.CloseMainWindow()) { $null = $app.WaitForExit(5000) }
    }
    Set-Acl -LiteralPath $program.FullName -AclObject $originalAcl
    Write-Output "Test artifacts: $($scratch.FullName)"
}
