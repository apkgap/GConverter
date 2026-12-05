param(
    [string]$MakeNsis = 'makensis.exe',
    [string]$FFmpegDirectory = ''
)

$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$previousCgo = $env:CGO_ENABLED
$previousGoOS = $env:GOOS
$previousGoArch = $env:GOARCH
Push-Location $root
try {
    $compiler = (Get-Command $MakeNsis -CommandType Application -ErrorAction Stop).Source
    $version = (Get-Content -Raw wails.json | ConvertFrom-Json).info.productVersion
    if ($version -notmatch '^\d+\.\d+\.\d+$') { throw "Invalid installer version: $version" }

    if ($FFmpegDirectory -eq '') { $FFmpegDirectory = "GConverter-$version-win64" }
    $ffmpeg = (Resolve-Path -LiteralPath (Join-Path $FFmpegDirectory 'ffmpeg.exe')).Path
    $ffmpegLicense = (Resolve-Path -LiteralPath (Join-Path $FFmpegDirectory 'ffmpeg-LICENSE.txt')).Path
    $bin = (New-Item -ItemType Directory -Force 'build/bin').FullName
    $payload = (New-Item -ItemType Directory -Force (Join-Path $bin 'installer-payload')).FullName

    Push-Location frontend
    try {
        npm install --no-audit --no-fund
        if ($LASTEXITCODE -ne 0) { throw 'Frontend dependency installation failed' }
        npm run build
        if ($LASTEXITCODE -ne 0) { throw 'Frontend build failed' }
    } finally {
        Pop-Location
    }

    $env:CGO_ENABLED = '0'
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $buildFlags = @('-trimpath', '-buildvcs=false', '-ldflags', '-s -w -H windowsgui')
    go build @buildFlags -tags production -o (Join-Path $payload 'gconverter.exe') .
    if ($LASTEXITCODE -ne 0) { throw 'GConverter build failed' }
    go build @buildFlags -o (Join-Path $payload 'gconverter-launcher.exe') ./cmd/shell-launcher
    if ($LASTEXITCODE -ne 0) { throw 'Explorer launcher build failed' }

    $wails = go list -m -f '{{.Dir}}' github.com/wailsapp/wails/v2
    if ($LASTEXITCODE -ne 0 -or !$wails) { throw 'Wails module location unavailable' }
    $bootstrap = (Resolve-Path -LiteralPath (Join-Path $wails 'internal/webview2runtime/MicrosoftEdgeWebview2Setup.exe')).Path

    Copy-Item -LiteralPath $ffmpeg,$ffmpegLicense -Destination $payload -Force
    Copy-Item -LiteralPath 'LICENSE' -Destination (Join-Path $payload 'LICENSE.md') -Force
    Copy-Item -LiteralPath 'documentation/licensing/THIRD_PARTY.md' -Destination $payload -Force
    $setup = Join-Path $bin 'GConverter-Setup-x64.exe'
    & $compiler /WX "/DPRODUCT_VERSION=$version" "/DSETUP_EXE=$setup" "/DPAYLOAD=$payload" "/DPRODUCT_ICON=$root\build\windows\icon.ico" "/DWEBVIEW_SETUP=$bootstrap" 'build/windows/installer/gconverter.nsi'
    if ($LASTEXITCODE -ne 0) { throw 'NSIS compilation failed' }
    Get-Item -LiteralPath $setup
} finally {
    $env:CGO_ENABLED = $previousCgo
    $env:GOOS = $previousGoOS
    $env:GOARCH = $previousGoArch
    Pop-Location
}
