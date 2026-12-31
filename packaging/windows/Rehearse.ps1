# The build and lifecycle jobs share the fixture layout but run on separate hosts.
[CmdletBinding()]
param(
    [Parameter(Mandatory)] [string] $Standalone,
    [Parameter(Mandatory)] [string] $Destination,
    [Parameter(Mandatory)] [string] $Tag,
    [Parameter(Mandatory)] [string] $Name,
    [Parameter(Mandatory, ParameterSetName='Build')] [string] $Version,
    [Parameter(Mandatory, ParameterSetName='Test')] [switch] $Test
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

if ($env:PROCESSOR_ARCHITECTURE -ne 'AMD64' -or ![Environment]::Is64BitProcess) {
    throw 'MSI testing requires native Windows x64.'
}
if ($Name -cne "sc-$Tag-windows-amd64.msi" -or $Name -cne [IO.Path]::GetFileName($Name)) {
    throw 'Unexpected Windows package name in release plan.'
}
$binary = Join-Path $Standalone 'sc-windows-amd64.exe'
$hash = (Get-FileHash -LiteralPath $binary -Algorithm SHA256).Hash.ToLowerInvariant()
if ($hash -cne $env:WINDOWS_SHA -or
    [IO.File]::ReadAllText("$binary.sha256") -cne "$hash  sc-windows-amd64.exe`n") {
    throw 'Windows binary differs from the validated standalone artifact.'
}

# The minimum supported RC has no predecessor. Exercise it on the lower
# side of the upgrade in that one case. Always stage the actual release MSI.
$first = $Tag -eq 'v0.0.0-rc.1'
$fixtureTag = if ($first) { 'v0.0.0-rc.2' } else { 'v0.0.0-rc.1' }
$fixtureName = "sc-$fixtureTag-windows-amd64.msi"
$package = Join-Path $Destination $Name
$fixture = Join-Path $Destination "fixture/$fixtureName"
$rollback = Join-Path $Destination ('rollback/' + $(if ($first) { $fixtureName } else { $Name }))

if ($Test) {
    $items = @{
        PreviousPackage = $fixture
        PreviousTag = $fixtureTag
        Package = $package
        Tag = $Tag
        RollbackPackage = $rollback
        Binary = $binary
    }
    if ($first) {
        $items.PreviousPackage = $package
        $items.PreviousTag = $Tag
        $items.Package = $fixture
        $items.Tag = $fixtureTag
        $items.Binary = Join-Path $Destination 'fixture/previous.exe'
    }
    $expected = (Get-FileHash -LiteralPath $package -Algorithm SHA256).Hash.ToLowerInvariant()
    if ([IO.File]::ReadAllText("$package.sha256") -cne "$expected  $Name`n") {
        throw 'MSI checksum or filename mismatch after artifact transfer.'
    }
    & "$PSScriptRoot/Test-Lifecycle.ps1" @items
    return
}

New-Item -ItemType Directory -Path "$Destination/fixture", "$Destination/rollback" | Out-Null
$fixtureBinary = Join-Path $Destination 'fixture/previous.exe'
$env:VERSION = $fixtureTag
$env:CGO_ENABLED = '0'
Push-Location "$PSScriptRoot/../../go"
try {
    $plan = go run ./cmd/release plan
    if ($LASTEXITCODE -ne 0) { throw 'Invalid fixture plan' }
    $fixtureVersion = ($plan | ConvertFrom-Json).versions.msi
    $built = $false
    for ($attempt = 1; $attempt -le 3; $attempt++) {
        go build -ldflags "-s -w -X git.dageniusal.top/operator/source-control/go/internal/cli.Version=$fixtureTag" -o $fixtureBinary ./cmd/sc
        if ($LASTEXITCODE -eq 0) {
            $built = $true
            break
        }
        if ($attempt -lt 3) { Start-Sleep -Seconds (5 * $attempt) }
    }
    if (-not $built) { throw 'Failed to build upgrade fixture after three attempts' }
} finally {
    Pop-Location
}
$release = @{ Binary = $binary; Tag = $Tag; Version = $Version }
$other = @{ Binary = $fixtureBinary; Tag = $fixtureTag; Version = $fixtureVersion }
& "$PSScriptRoot/Build.ps1" @release -Output $package
& "$PSScriptRoot/Build.ps1" @other -Output $fixture
$upgrade = if ($first) { $other } else { $release }
& "$PSScriptRoot/Build.ps1" @upgrade -Output $rollback -TestRollback
$checksum = (Get-FileHash -LiteralPath $package -Algorithm SHA256).Hash.ToLowerInvariant()
[IO.File]::WriteAllText("$package.sha256", "$checksum  $Name`n")
"Windows x64 rehearsal: $Name ($Version), binary SHA-256 $hash, MSI SHA-256 $checksum" >> $env:GITHUB_STEP_SUMMARY
