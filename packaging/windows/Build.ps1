# Build one MSI from a previously verified standalone release binary.
[CmdletBinding()]
param(
    [Parameter(Mandatory)] [string] $Binary,
    [Parameter(Mandatory)] [ValidatePattern('^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$')] [string] $Tag,
    [Parameter(Mandatory)] [ValidatePattern('^[0-9]+\.[0-9]+\.[0-9]+$')] [string] $Version,
    [Parameter(Mandatory)] [string] $Output,
    [switch] $TestRollback
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$Binary = (Resolve-Path -LiteralPath $Binary).Path
$Output = [IO.Path]::GetFullPath($Output)
$expected = (Get-FileHash -LiteralPath $Binary -Algorithm SHA256).Hash
$wixVersion = wix --version
if ($LASTEXITCODE -ne 0 -or ($wixVersion -split '\+')[0] -ne '5.0.2') {
    throw 'Install WiX with dotnet tool install --global wix --version 5.0.2'
}
Write-Host "WiX $wixVersion. MSI $Version for $Tag."
$vswhere = Join-Path ${env:ProgramFiles(x86)} 'Microsoft Visual Studio\Installer\vswhere.exe'
$vc = & $vswhere -latest -products '*' -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath
if (!$vc) { throw 'Visual Studio C++ x64 build tools are required.' }

# Repeat builds of the same release identify the same product. Keep the
# intentionally broken test fixture distinct even if its version is identical.
$identity = "Source Control CLI Windows amd64 $Tag rollback=$TestRollback"
$hash = [Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes($identity))
$productCode = [guid]::new([byte[]]$hash[0..15]).ToString('B').ToUpperInvariant()
$componentIdentity = "Source Control CLI Windows amd64 component $Tag"
$componentHash = [Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes($componentIdentity))
$componentCode = [guid]::new([byte[]]$componentHash[0..15]).ToString('B').ToUpperInvariant()

$temp = New-Item -ItemType Directory -Path (Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString()))
Push-Location $temp.FullName
try {
    Copy-Item -LiteralPath "$PSScriptRoot\Actions.cpp" -Destination .
    $flags = if ($TestRollback) { '/DTEST_ROLLBACK' } else { '' }
    $env:SC_VCVARS = Join-Path $vc 'VC\Auxiliary\Build\vcvars64.bat'
    @"
@echo off
call "%SC_VCVARS%" || exit /b 1
cl /nologo /std:c++17 /EHsc /O2 /W4 /MT /LD /DUNICODE /D_UNICODE $flags Actions.cpp msi.lib advapi32.lib user32.lib bcrypt.lib /link /OUT:Actions.dll
"@ | Set-Content -LiteralPath compile.cmd -Encoding ascii
    & .\compile.cmd
    if ($LASTEXITCODE -ne 0) { throw 'Failed to build MSI actions.' }

    wix build -arch x64 -pdbtype none -d "Version=$Version" -d "Tag=$Tag" -d "ProductCode=$productCode" -d "ComponentCode=$componentCode" `
        -d "PayloadSHA256=$expected" -d "Binary=$Binary" -d "Actions=$PWD\Actions.dll" -d "TestRollback=$([int]$TestRollback.IsPresent)" `
        "$PSScriptRoot\Installer.wxs" -o package.msi
    if ($LASTEXITCODE -ne 0) { throw 'WiX build failed.' }

    # Administrative extraction runs AdminExecuteSequence, outside all
    # InstallExecuteSequence user-state actions, even for the rollback fixture.
    $image = Join-Path $PWD 'image'
    $extract = Start-Process msiexec.exe -ArgumentList "/a `"$PWD\package.msi`" /qn TARGETDIR=`"$image`"" -Wait -PassThru
    if ($extract.ExitCode -ne 0) { throw "Administrative extraction failed ($($extract.ExitCode))." }
    $files = @(Get-ChildItem -LiteralPath $image -File -Recurse -Force | Where-Object Extension -ne '.msi')
    if ($files.Count -ne 1 -or $files[0].Name -cne 'sc.exe' -or (Get-FileHash -LiteralPath $files[0].FullName).Hash -ne $expected) {
        throw 'Extracted MSI payload differs from the verified standalone executable.'
    }
    Write-Host "Extracted sc.exe SHA-256 $expected"
    New-Item -ItemType Directory -Force -Path (Split-Path $Output) | Out-Null
    Copy-Item -LiteralPath package.msi -Destination $Output
} finally {
    Pop-Location
    Remove-Item -LiteralPath $temp.FullName -Recurse -Force
}
