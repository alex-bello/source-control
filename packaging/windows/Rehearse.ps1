# Build a release installer plus an older fixture; test lifecycle as a fresh user.
[CmdletBinding()]
param(
    [Parameter(Mandatory)] [string] $Standalone,
    [Parameter(Mandatory)] [string] $Destination,
    [Parameter(Mandatory)] [string] $Tag,
    [Parameter(Mandatory)] [string] $Name,
    [Parameter(Mandatory, ParameterSetName='Build')] [switch] $Build,
    [Parameter(Mandatory, ParameterSetName='Test')] [switch] $Test
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

if ($env:PROCESSOR_ARCHITECTURE -ne 'AMD64' -or ![Environment]::Is64BitProcess) {
    throw 'Windows installer rehearsal requires native Windows x64.'
}
if ($Name -cne "sc-$Tag-windows-amd64-setup.exe" -or $Name -cne [IO.Path]::GetFileName($Name)) {
    throw 'Unexpected Windows installer name in release plan.'
}
$binary = Join-Path $Standalone 'sc-windows-amd64.exe'
$hash = (Get-FileHash -LiteralPath $binary -Algorithm SHA256).Hash.ToLowerInvariant()
if ($hash -cne $env:WINDOWS_SHA -or
    [IO.File]::ReadAllText("$binary.sha256") -cne "$hash  sc-windows-amd64.exe`n") {
    throw 'Windows binary differs from the validated standalone artifact.'
}

$first = $Tag -eq 'v0.0.0-rc.1'
$fixtureTag = if ($first) { 'v0.0.0-rc.2' } else { 'v0.0.0-rc.1' }
$fixtureName = "sc-$fixtureTag-windows-amd64-setup.exe"
$package = Join-Path $Destination $Name
$fixture = Join-Path $Destination "fixture/$fixtureName"

if ($Test) {
    $items = @{ Package = $package; PreviousPackage = $fixture; Tag = $Tag; PreviousTag = $fixtureTag }
    if ($first) {
        $items.Package = $fixture
        $items.PreviousPackage = $package
        $items.Tag = $fixtureTag
        $items.PreviousTag = $Tag
    }
    $expected = (Get-FileHash -LiteralPath $package -Algorithm SHA256).Hash.ToLowerInvariant()
    if ([IO.File]::ReadAllText("$package.sha256") -cne "$expected  $Name`n") {
        throw 'Installer checksum or filename mismatch after artifact transfer.'
    }
    & "$PSScriptRoot/Test-Lifecycle.ps1" @items
    return
}

New-Item -ItemType Directory -Force -Path "$Destination/fixture" | Out-Null
$fixtureBinary = Join-Path $Destination 'fixture/previous.exe'
$env:VERSION = $fixtureTag
$env:CGO_ENABLED = '0'
Push-Location "$PSScriptRoot/../../go"
try {
    $fixturePlan = go run ./cmd/release plan | ConvertFrom-Json
    if ($LASTEXITCODE -ne 0) { throw 'Invalid installer fixture plan.' }
    $built = $false
    for ($attempt = 1; $attempt -le 3; $attempt++) {
        go build -ldflags "-s -w -X git.dageniusal.top/operator/source-control/go/internal/cli.Version=$fixtureTag" -o $fixtureBinary ./cmd/sc
        if ($LASTEXITCODE -eq 0) { $built = $true; break }
        if ($attempt -lt 3) { Start-Sleep -Seconds (5 * $attempt) }
    }
    if (-not $built) { throw 'Failed to build installer fixture after three attempts.' }
} finally {
    Pop-Location
}
& "$PSScriptRoot/Build.ps1" -Binary $binary -Tag $Tag -Output $package
& "$PSScriptRoot/Build.ps1" -Binary $fixtureBinary -Tag $fixtureTag -Output $fixture
$checksum = (Get-FileHash -LiteralPath $package -Algorithm SHA256).Hash.ToLowerInvariant()
[IO.File]::WriteAllText("$package.sha256", "$checksum  $Name`n")
"Windows x64 setup rehearsal: $Name ($Tag), binary SHA-256 $hash, setup SHA-256 $checksum" >> $env:GITHUB_STEP_SUMMARY
