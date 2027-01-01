# Build a per-user Inno Setup installer from a previously verified binary.
[CmdletBinding()]
param(
    [Parameter(Mandatory)] [string] $Binary,
    [Parameter(Mandatory)] [string] $Tag,
    [Parameter(Mandatory)] [string] $Output
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

if ($Tag -notmatch '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-rc\.[1-9][0-9]?)?$') {
    throw 'Invalid installer version tag.'
}
if (-not (Test-Path -LiteralPath $Binary -PathType Leaf)) { throw 'Standalone binary is missing.' }
$compilerCommand = Get-Command ISCC.exe -ErrorAction SilentlyContinue
if ($compilerCommand) {
    $compiler = $compilerCommand.Source
} else {
    $compiler = Join-Path ${env:ProgramFiles(x86)} 'Inno Setup 6\ISCC.exe'
    if (-not (Test-Path -LiteralPath $compiler)) { throw 'Inno Setup compiler was not found.' }
}
$outputDirectory = Split-Path -Parent $Output
$outputName = [IO.Path]::GetFileNameWithoutExtension($Output)
New-Item -ItemType Directory -Force -Path $outputDirectory | Out-Null

& $compiler "/DAppTag=$Tag" "/DBinary=$((Resolve-Path -LiteralPath $Binary).Path)" "/O$outputDirectory" "/F$outputName" "$PSScriptRoot\Setup.iss"
if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath $Output -PathType Leaf)) {
    throw 'Inno Setup compilation failed.'
}
