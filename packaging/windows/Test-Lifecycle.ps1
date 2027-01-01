# Run on a disposable hosted Windows VM; setup and removal run as a fresh user.
[CmdletBinding()]
param(
    [string] $Package,
    [string] $PreviousPackage,
    [Parameter(Mandatory)] [string] $Tag,
    [Parameter(Mandatory)] [string] $PreviousTag,
    [string] $TestUser
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

if (-not $TestUser) {
    $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
    $admin = ([Security.Principal.WindowsPrincipal]::new($identity)).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
    if (-not $admin -or $env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted') {
        throw 'Installer lifecycle test requires a disposable hosted Windows runner.'
    }
    $user = 'scsetup' + [guid]::NewGuid().ToString('N').Substring(0, 10)
    $stage = Join-Path $env:ProgramData $user
    $secret = ConvertTo-SecureString ([guid]::NewGuid().ToString('N') + 'Z!7') -AsPlainText -Force
    $account = New-LocalUser -Name $user -Password $secret
    try {
    if ($account.SID.Value -notin (Get-LocalGroupMember -SID 'S-1-5-32-545').SID.Value) {
        Add-LocalGroupMember -SID 'S-1-5-32-545' -Member $account
    }
    New-Item -ItemType Directory -Path $stage | Out-Null
    icacls.exe $stage /inheritance:r /grant:r '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' "*$($account.SID):(OI)(CI)RX" | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'Failed to isolate setup inputs.' }
    New-Item -ItemType File -Path "$stage\result.txt" | Out-Null
    icacls.exe "$stage\result.txt" /grant:r "*$($account.SID):W" | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'Failed to grant diagnostic write access.' }
    Copy-Item -LiteralPath $PSCommandPath -Destination "$stage\check.ps1"
    Copy-Item -LiteralPath $Package -Destination "$stage\current.exe"
    Copy-Item -LiteralPath $PreviousPackage -Destination "$stage\previous.exe"
    $credential = [pscredential]::new("$env:COMPUTERNAME\$user", $secret)
    $child = Start-Process -FilePath "$env:SystemRoot\System32\WindowsPowerShell\v1.0\powershell.exe" -Credential $credential -LoadUserProfile -WorkingDirectory $stage -PassThru -Wait -ArgumentList @(
        '-NoProfile', '-NonInteractive', '-ExecutionPolicy', 'Bypass', '-File', ('"{0}\check.ps1"' -f $stage),
        '-TestUser', $user, '-Tag', $Tag, '-PreviousTag', $PreviousTag
    )
    if ($child.ExitCode -ne 0) {
        $detail = [IO.File]::ReadAllText("$stage\result.txt") -replace '[^a-zA-Z0-9 ._()-]', '_'
        throw "Per-user setup lifecycle failed at child script line $($child.ExitCode) $($detail.Substring(0, [Math]::Min(160, $detail.Length)))."
    }
    "Windows x64 per-user setup $PreviousTag -> $Tag passed install, upgrade, PATH preservation and uninstall." >> $env:GITHUB_STEP_SUMMARY
    } finally {
        Remove-LocalUser -SID $account.SID
        if (Test-Path $stage) { Remove-Item -LiteralPath $stage -Recurse -Force }
    }
    return
}

trap {
    if ($TestUser) {
        $line = $_.InvocationInfo.ScriptLineNumber
        $identifier = $_.FullyQualifiedErrorId.Split(',')[0]
        [IO.File]::WriteAllText("$PSScriptRoot\result.txt", "$line $identifier")
        exit $line
    }
    break
}

if (-not $TestUser -or [Security.Principal.WindowsIdentity]::GetCurrent().Name -ne "$env:COMPUTERNAME\$TestUser") {
    throw 'Expected the disposable standard user.'
}
$env:USERPROFILE = [Environment]::GetFolderPath('UserProfile')
$env:LOCALAPPDATA = Join-Path $env:USERPROFILE 'AppData\Local'
$env:APPDATA = Join-Path $env:USERPROFILE 'AppData\Roaming'
$env:TEMP = Join-Path $env:LOCALAPPDATA 'Temp'
$env:TMP = $env:TEMP
[void] [IO.Directory]::CreateDirectory($env:APPDATA)
[void] [IO.Directory]::CreateDirectory($env:TEMP)
Set-Location $env:TEMP
$destination = Join-Path $env:LOCALAPPDATA 'Programs\sc'
$exe = Join-Path $destination 'sc.exe'
$pathKey = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Environment')
$baseline = 'C:\setup-fixture\first;C:\setup-fixture\second'
$pathKey.SetValue('Path', $baseline, [Microsoft.Win32.RegistryValueKind]::ExpandString)

function Invoke-Setup([string] $Installer, [string] $InstallTag) {
    $log = Join-Path $env:TEMP "setup-$InstallTag.log"
    $process = Start-Process -FilePath $Installer -Wait -PassThru -ArgumentList @('/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART', "/DIR=$destination", "/LOG=$log")
    if ($process.ExitCode -ne 0) {
        $detail = if (Test-Path $log) { (Get-Content -LiteralPath $log | Select-Object -Last 12) -join ' ' } else { 'no setup log' }
        throw "Setup $InstallTag exited $($process.ExitCode): $detail"
    }
    if (-not (Test-Path -LiteralPath $exe)) { throw "Setup $InstallTag did not install sc.exe." }
    $version = & $exe --version
    if ($LASTEXITCODE -ne 0 -or $version -cne "sc version $InstallTag") { throw "Setup $InstallTag installed the wrong payload." }
}

Invoke-Setup "$PSScriptRoot\previous.exe" $PreviousTag
$installedPath = [string] $pathKey.GetValue('Path', '')
if ($installedPath -cne "$baseline;$destination") { throw 'Initial setup did not preserve PATH entries.' }
Invoke-Setup "$PSScriptRoot\current.exe" $Tag
$installedPath = [string] $pathKey.GetValue('Path', '')
if ($installedPath -cne "$baseline;$destination") { throw 'Upgrade changed unrelated PATH entries or duplicated its entry.' }
$uninstaller = Join-Path $destination 'unins000.exe'
$process = Start-Process -FilePath $uninstaller -Wait -PassThru -ArgumentList @('/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART')
if ($process.ExitCode -ne 0) { throw "Uninstall exited $($process.ExitCode)." }
if (Test-Path -LiteralPath $exe) { throw 'Uninstall left sc.exe behind.' }
if ([string] $pathKey.GetValue('Path', '') -cne $baseline) { throw 'Uninstall changed unrelated PATH entries.' }
