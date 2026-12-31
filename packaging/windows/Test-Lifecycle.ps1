# Run only on a fresh GitHub-hosted Windows x64 VM. The elevated job stages
# read-only fixtures; installation, credential checks and removal run as a
# separate, unprivileged local user with its own profile.
[CmdletBinding(DefaultParameterSetName = 'Runner')]
param(
    [Parameter(Mandatory, ParameterSetName = 'Runner')] [string] $Package,
    [Parameter(Mandatory, ParameterSetName = 'Runner')] [string] $PreviousPackage,
    [Parameter(Mandatory, ParameterSetName = 'Runner')] [string] $RollbackPackage,
    [Parameter(Mandatory, ParameterSetName = 'Runner')] [string] $Binary,
    [Parameter(Mandatory)] [string] $Tag,
    [Parameter(Mandatory)] [string] $PreviousTag,
    [Parameter(Mandatory, ParameterSetName = 'User')] [string] $TestUser
)
$ErrorActionPreference = 'Stop'

# Return one bounded diagnostic through a dedicated file. The child has
# no permission to modify the script, installers or standalone fixture.
function Write-Diagnostic([string] $Message) {
    [IO.File]::WriteAllText("$PSScriptRoot\result.txt", $Message)
}

function Assert-True([bool] $Condition, [string] $Reason) {
    if (-not $Condition) {
        if ($TestUser) {
            Write-Diagnostic "assertion $Reason"
            exit $MyInvocation.ScriptLineNumber
        }
        throw $Reason
    }
}

function Get-MsiVersion([string] $Value) {
    if ($Value -notmatch '^v(\d+)\.(\d+)\.(\d+)(?:-rc\.(\d+))?$') { throw 'Invalid fixture tag' }
    $rank = if ($Matches[4]) { [int] $Matches[4] } else { 99 }
    return [version] "$($Matches[1]).$($Matches[2]).$(100 * [int] $Matches[3] + $rank)"
}

function Test-Credential([string] $Target) {
    $found = cmdkey.exe "/list:$Target" 2>$null
    if ($LASTEXITCODE -ne 0) { throw 'Credential lookup failed' }
    return ($found -join "`n") -cmatch ('(?m)(?:^|\s)(?:LegacyGeneric:target=)?' + [regex]::Escape($Target) + '\s*$')
}

function New-FixtureCredential([string] $Target) {
    # This is literal dummy data, never a GitHub or Forgejo token.
    cmdkey.exe "/generic:$Target" /user:fixture /pass:fixture 2>$null | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'Could not seed dummy Windows credential' }
    Assert-True (Test-Credential $Target) 'Could not find seeded credential'
}

$current = Get-MsiVersion $Tag
$older = Get-MsiVersion $PreviousTag
Assert-True ($older -lt $current) 'Expected strictly increasing MSI versions'
Assert-True ($env:PROCESSOR_ARCHITECTURE -eq 'AMD64' -and [Environment]::Is64BitProcess) 'Native AMD64 required'
$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$admin = ([Security.Principal.WindowsPrincipal]::new($identity)).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)

if ($PSCmdlet.ParameterSetName -eq 'Runner') {
    Assert-True ($admin -and $env:GITHUB_ACTIONS -eq 'true' -and $env:RUNNER_ENVIRONMENT -eq 'github-hosted') 'Use a disposable hosted Windows runner'
    $user = 'scmsi' + [guid]::NewGuid().ToString('N').Substring(0, 10)
    $stage = Join-Path $env:ProgramData $user
    $secret = ConvertTo-SecureString ([guid]::NewGuid().ToString('N') + 'Z!7') -AsPlainText -Force
    # Server defaults can block unmanaged per-user packages (MSI 1625).
    # Model a desktop only on this disposable VM. Do not override an explicit
    # policy or enable elevated installs for the standard account.
    $policy = 'HKLM:\SOFTWARE\Policies\Microsoft\Windows\Installer'
    $desktopDefault = $false
    $server = (Get-CimInstance Win32_OperatingSystem).ProductType -ne 1
    $account = New-LocalUser -Name $user -Password $secret
    $sentinel = "source-control:github@https://$user.invalid"
    try {
        if ($account.SID.Value -notin (Get-LocalGroupMember -SID 'S-1-5-32-545').SID.Value) {
            Add-LocalGroupMember -SID 'S-1-5-32-545' -Member $account
        }
        New-Item -ItemType Directory -Path $stage | Out-Null
        icacls.exe $stage /inheritance:r /grant:r '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' "*$($account.SID):(OI)(CI)RX" | Out-Null
        if ($LASTEXITCODE -ne 0) { throw 'Failed to isolate test inputs' }
        New-Item -ItemType File -Path "$stage\result.txt" | Out-Null
        icacls.exe "$stage\result.txt" /grant:r "*$($account.SID):W" | Out-Null
        if ($LASTEXITCODE -ne 0) { throw 'Failed to grant diagnostic write access' }
        Copy-Item -LiteralPath $PSCommandPath -Destination "$stage\check.ps1"
        Copy-Item -LiteralPath $Package -Destination "$stage\current.msi"
        Copy-Item -LiteralPath $PreviousPackage -Destination "$stage\older.msi"
        Copy-Item -LiteralPath $RollbackPackage -Destination "$stage\rollback.msi"
        Copy-Item -LiteralPath $Binary -Destination "$stage\standalone.exe"
        New-FixtureCredential $sentinel
        $credential = [pscredential]::new("$env:COMPUTERNAME\$user", $secret)
        if ($server) {
            $setting = if (Test-Path $policy) { (Get-Item $policy).GetValue('DisableMSI') }
            if ($null -eq $setting) {
                if (-not (Test-Path $policy)) { New-Item -Path $policy -Force | Out-Null }
                New-ItemProperty -LiteralPath $policy -Name DisableMSI -PropertyType DWord -Value 0 | Out-Null
                $desktopDefault = $true
            } elseif ($setting -ne 0) {
                throw 'Runner policy disallows unmanaged per-user MSI packages'
            }
        }
        $child = Start-Process -FilePath "$env:SystemRoot\System32\WindowsPowerShell\v1.0\powershell.exe" -Credential $credential -LoadUserProfile -WorkingDirectory $stage -PassThru -Wait -ArgumentList @(
            '-NoProfile', '-NonInteractive', '-ExecutionPolicy', 'Bypass', '-File', ('"{0}\check.ps1"' -f $stage),
            '-TestUser', $user, '-Tag', $Tag, '-PreviousTag', $PreviousTag
        )
        Assert-True (Test-Credential $sentinel) 'Another user credential was removed'
        if ($child.ExitCode -ne 0) {
            $detail = [IO.File]::ReadAllText("$stage\result.txt") -replace '[^a-zA-Z0-9 ._()-]', '_'
            throw "MSI lifecycle failed at child script line $($child.ExitCode) $($detail.Substring(0, [Math]::Min(180, $detail.Length)))"
        }
        "Windows AMD64 per-user MSI $PreviousTag -> $Tag ($older -> $current): passed clean install, fresh shells, conflict, rollback, upgrade, downgrade rejection, PATH ownership, removal and credential cleanup." >> $env:GITHUB_STEP_SUMMARY
    } finally {
        if ($desktopDefault) { Remove-ItemProperty -LiteralPath $policy -Name DisableMSI }
        cmdkey.exe "/delete:$sentinel" 2>$null | Out-Null
        Remove-LocalUser -SID $account.SID
        if (Test-Path $stage) { Remove-Item -LiteralPath $stage -Recurse -Force }
    }
    return
}

# Only emit exception identifiers, never native stderr, credential data or MSI logs.
trap {
    if ($PSCmdlet.ParameterSetName -eq 'User') {
        $line = $_.InvocationInfo.ScriptLineNumber
        Write-Diagnostic "$($_.Exception.GetType().Name) $($_.FullyQualifiedErrorId.Split(',')[0])"
        exit $line
    }
    break
}
Assert-True (-not $admin -and $TestUser -cmatch '^scmsi[a-f0-9]{10}$' -and $identity.Name -eq "$env:COMPUTERNAME\$TestUser") 'Expected the disposable standard user'
Remove-Item Env:GITHUB_TOKEN, Env:GH_TOKEN, Env:FORGEJO_TOKEN -ErrorAction SilentlyContinue
# A first logon without Explorer can have an initialized profile but no
# AppData folders yet. Never inherit the parent runner's temp or data paths.
$env:USERPROFILE = [Environment]::GetFolderPath('UserProfile')
Assert-True ((Split-Path $env:USERPROFILE -Leaf) -eq $TestUser) 'Wrong profile loaded'
$env:LOCALAPPDATA = Join-Path $env:USERPROFILE 'AppData\Local'
$env:APPDATA = Join-Path $env:USERPROFILE 'AppData\Roaming'
$env:TEMP = Join-Path $env:LOCALAPPDATA 'Temp'
[void] [IO.Directory]::CreateDirectory($env:APPDATA)
$env:TMP = $env:TEMP
[void] [IO.Directory]::CreateDirectory($env:TEMP)
Set-Location $env:TEMP
$destination = Join-Path $env:LOCALAPPDATA 'Programs\sc'
$exe = Join-Path $destination 'sc.exe'
$marker = 'HKCU:\Software\SourceControlCLI\Installer'
# The parent uses PowerShell 7. The disposable account runs Windows
# PowerShell 5.1 and must load its own inbox modules, including Get-FileHash.
$env:PSModulePath = "$PSHOME\Modules;$env:ProgramFiles\WindowsPowerShell\Modules"
$originalHash = (Get-FileHash "$PSScriptRoot\standalone.exe").Hash
$machinePath = [Environment]::GetEnvironmentVariable('Path', 'Machine')
$env:Path = $machinePath
$environmentKey = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Environment')
# Read product identities from the input packages, then ask Windows Installer
# about each code. This also checks the rollback-only fixture for stale state.
$productCodes = @()

function Get-UserPath {
    return $environmentKey.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
}

function Set-UserPath([string] $Value) {
    $environmentKey.SetValue('Path', $Value, [Microsoft.Win32.RegistryValueKind]::ExpandString)
}

# Enumerate only this user's unmanaged MSI context. Pass the SID explicitly:
# COM interop can throw when ProductsEx receives a null SID. Keep each Product
# object so InstallProperty retains the SID and context needed to query MSI.
function Get-Products([string] $ProductCode = '') {
    $userUnmanaged = 2
    $userSid = $identity.User.Value
    foreach ($code in $productCodes) {
        if ($ProductCode -and $code -ne $ProductCode) { continue }
        foreach ($entry in $inspector.ProductsEx($code, $userSid, $userUnmanaged)) {
            $entry
        }
    }
}

function Invoke-Msi([string] $InputFile, [string] $Failure = '', [switch] $UninstallPackage) {
    $script:msiInvocation++
    $log = Join-Path $env:TEMP 'installation.log'
    # ProductCode comes back through COM interop as a string that may carry
    # surrounding whitespace. Normalize it before deciding whether this is an
    # uninstall; otherwise msiexec treats the GUID as an MSI filename (1619).
    $inputValue = $InputFile.Trim()
    $productCode = [guid]::Empty
    $isProductCode = [guid]::TryParse($inputValue, [ref] $productCode)
    $mode = if ($isProductCode -or $UninstallPackage) { '/x' } else { '/i' }
    $target = if ($isProductCode) { $productCode.ToString('B') } else { $inputValue }
    $targetKind = if ($isProductCode) { 'product code' } else { 'package path' }
    $arguments = "$mode ""$target"" /qn /norestart /L*v ""$log"""
    $process = Start-Process msiexec.exe -Wait -PassThru -ArgumentList $arguments
    $exitCode = $process.ExitCode
    # Export only action names, numeric codes and the fixture path. Installer logs contain
    # environment data and stay inside the disposable account.
    $action = 'unknown'
    if ($exitCode -ne 0 -and (Test-Path $log)) {
        $details = Select-String -LiteralPath $log -Pattern @(
            '^Action ended [0-9:]+: ([A-Za-z0-9_]+)\. Return value 3\.',
            'CustomAction (\w+) returned actual error code (\d+)',
            'Error (\d{3,5})\.',
            'Property\([SC]\): InstallDir = ([A-Za-z]:\\[a-zA-Z0-9_. \\-]+)$'
        ) | ForEach-Object { $_.Matches[0].Groups | Select-Object -Skip 1 -ExpandProperty Value }
        if ($details) { $action = ($details | Select-Object -Unique) -join ' ' }
    }
    if ($Failure) {
        $failureFound = (Test-Path $log) -and (Select-String -LiteralPath $log -SimpleMatch $Failure -Quiet)
        Assert-True ($exitCode -eq 1603 -and $failureFound) "MSI call $script:msiInvocation ($mode, $targetKind) expected exit 1603 and failure marker, got exit $exitCode, marker $failureFound, action $action"
    } else {
        Assert-True ($exitCode -eq 0) "MSI call $script:msiInvocation ($mode, $targetKind) returned $exitCode, action $action"
    }
}

function Assert-Installed([version] $Expected, [string] $ExpectedTag, [int] $Owned) {
    $expectedCode = if ($ExpectedTag -ceq $Tag) { $productCodes[0] } elseif ($ExpectedTag -ceq $PreviousTag) { $productCodes[1] } else { throw 'Unexpected MSI version under test' }
    $products = @(Get-Products $expectedCode)
    $registeredInfo = ($productCodes | ForEach-Object { $inspector.ProductState($_) }) -join ','
    Assert-True ($products.Count -eq 1) "Expected registration $expectedCode for $ExpectedTag, found $($products.Count), states $registeredInfo, binary $(Test-Path $exe), marker $(Test-Path $marker)"
    $product = $products[0]
    Assert-True ($product.InstallProperty('AssignmentType') -eq '0') 'Expected per-user registration'
    Assert-True ($product.InstallProperty('ProductName') -eq 'Source Control CLI') 'Incorrect Installed apps name'
    $owner = Get-ItemProperty $marker
    Assert-True ($owner.InstallDir.TrimEnd('\') -eq $destination -and $owner.PathOwned -eq $Owned) 'Incorrect installation or PATH ownership'
    Assert-True ((Get-Acl $exe).Owner -eq $identity.Name) 'Expected current-user file ownership'
    $installedHash = (Get-FileHash -LiteralPath $exe -Algorithm SHA256).Hash
    Assert-True ($owner.PayloadSHA256 -ceq $installedHash) "Unexpected payload ownership digest for $ExpectedTag; marker $($owner.PayloadSHA256), executable $installedHash"
    $version = & $exe --version
    Assert-True ($LASTEXITCODE -eq 0 -and $version -ceq "sc version $ExpectedTag") 'Installed version mismatch'
    # The Windows Installer COM ProductCode member is callable in PowerShell.
    # Invoke it to get the GUID used by msiexec /x.
    return ([guid]::Parse(([string] $product.ProductCode()).Trim())).ToString('B')
}

function Assert-Removed([string] $ExpectedPath) {
    $remainingHash = if (Test-Path -LiteralPath $exe) { (Get-FileHash -LiteralPath $exe -Algorithm SHA256).Hash } else { '' }
    Assert-True (-not $remainingHash) "MSI call $script:msiInvocation left an executable; hash $remainingHash, expected PATH $ExpectedPath"
    Assert-True (-not (Get-ItemProperty $marker -Name InstallDir, PathOwned, PayloadSHA256 -ErrorAction SilentlyContinue)) 'Stale installer ownership'
    Assert-True ((Get-UserPath) -ceq $ExpectedPath) 'Uninstall changed unrelated PATH entries'
    Assert-True ([Environment]::GetEnvironmentVariable('Path','Machine') -ceq $machinePath) 'Machine PATH changed'
}

function Remove-ResidualPreviousProduct([string] $ProductCode) {
    if ($inspector.ProductState($ProductCode) -ne -1) {
        Invoke-Msi "$PSScriptRoot\older.msi" -UninstallPackage
    }
}

function Test-FreshShells {
    # Windows ships System32\sc.exe. Resolve the installed copy explicitly
    # before using a session-local override, leaving persisted PATH untouched.
    $env:Path = $machinePath + ';' + [Environment]::GetEnvironmentVariable('Path', 'User')
    $probe = @'
$apps = @(Get-Command sc.exe -All -CommandType Application | Select-Object -ExpandProperty Source)
if ($apps -notcontains "$env:SystemRoot\System32\sc.exe" -or $apps -notcontains "$env:LOCALAPPDATA\Programs\sc\sc.exe") { exit 1 }
$env:Path = "$env:LOCALAPPDATA\Programs\sc;$env:Path"
if ((Get-Command sc.exe).Source -ne "$env:LOCALAPPDATA\Programs\sc\sc.exe") { exit 2 }
sc.exe --help | Out-Null
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
sc.exe --version
exit $LASTEXITCODE
'@
    $encoded = [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($probe))
    $version = powershell.exe -NoProfile -NonInteractive -EncodedCommand $encoded
    Assert-True ($LASTEXITCODE -eq 0 -and $version -ceq "sc version $Tag") 'Fresh PowerShell resolution failed'
    $cmd = Join-Path $env:TEMP 'resolve.cmd'
    @'
@echo off
where.exe sc.exe | findstr.exe /i /l /x /c:"%LOCALAPPDATA%\Programs\sc\sc.exe" >nul || exit /b 1
set "PATH=%LOCALAPPDATA%\Programs\sc;%PATH%"
for %%i in (sc.exe) do if /i not "%%~$PATH:i"=="%LOCALAPPDATA%\Programs\sc\sc.exe" exit /b 2
sc.exe --help >nul || exit /b 3
sc.exe --version
'@ | Set-Content -Encoding Ascii -LiteralPath $cmd
    $version = cmd.exe /d /c resolve.cmd
    Assert-True ($LASTEXITCODE -eq 0 -and $version -ceq "sc version $Tag") 'Fresh cmd resolution failed'
}

function Assert-Retained {
    Assert-True ((Get-Content -Raw $unrelated) -ceq 'keep') 'Unrelated file changed'
    Assert-True ((Get-FileHash "$PSScriptRoot\standalone.exe").Hash -ceq $originalHash) 'Manual copy changed'
    Assert-True ((Get-Content -Raw $settings) -ceq 'retain') 'User data changed'
    Assert-True (Test-Credential $github) 'Stored GitHub fixture was lost'
    Assert-True (Test-Credential $forgejo) 'Stored Forgejo fixture was lost'
}

$latest = "$PSScriptRoot\current.msi"
$previous = "$PSScriptRoot\older.msi"
$script:msiInvocation = 0
$inspector = New-Object -ComObject WindowsInstaller.Installer
$packageVersions = @()
foreach ($msi in @($latest, $previous, "$PSScriptRoot\rollback.msi")) {
    $db = $inspector.OpenDatabase($msi, 0)
    $query = $db.OpenView("SELECT ``Value`` FROM ``Property`` WHERE ``Property`` = 'ProductCode'")
    $query.Execute()
    $row = $query.Fetch()
    $productCodes += $row.StringData(1)
    $query.Close()
    $versionQuery = $db.OpenView("SELECT ``Value`` FROM ``Property`` WHERE ``Property`` = 'ProductVersion'")
    $versionQuery.Execute()
    $versionRow = $versionQuery.Fetch()
    $packageVersions += $versionRow.StringData(1)
    $versionQuery.Close()
    foreach ($item in @($row, $query, $db)) {
        [void] [Runtime.InteropServices.Marshal]::FinalReleaseComObject($item)
    }
    foreach ($item in @($versionRow, $versionQuery)) {
        [void] [Runtime.InteropServices.Marshal]::FinalReleaseComObject($item)
    }
    $summary = $inspector.SummaryInformation($msi, 0)
    Assert-True ($summary.Property(7) -match '^x64;') 'MSI SummaryInformation does not declare x64'
    [void] [Runtime.InteropServices.Marshal]::FinalReleaseComObject($summary)
}
Assert-True (@($productCodes | Select-Object -Unique).Count -eq 3) 'Expected distinct current, previous and rollback products'
Assert-True (([version] $packageVersions[0]) -eq $current) 'Current MSI ProductVersion mismatch'
Assert-True (([version] $packageVersions[1]) -eq $older) 'Previous MSI ProductVersion mismatch'
$baseline = "$env:USERPROFILE\bin"
Set-UserPath $baseline
New-Item -ItemType Directory $destination | Out-Null
$unrelated = Join-Path $destination 'unrelated.txt'
[IO.File]::WriteAllText($unrelated, 'keep')
[IO.File]::WriteAllText($exe, 'unmanaged')
Invoke-Msi $latest "Unmanaged destination: $exe"
Assert-True ((Get-Content -Raw $exe) -ceq 'unmanaged') 'Unmanaged executable overwritten'
Remove-Item $exe
Assert-Removed $baseline

# A failure after PATH was appended must restore the exact value and type.
$rollback = "$PSScriptRoot\rollback.msi"
$failure = 'Intentional failure after staging the test payload.'
$literal = '%LOCALAPPDATA%\Programs\sc'
$environmentKey.SetValue('Path', $literal, [Microsoft.Win32.RegistryValueKind]::String)
Invoke-Msi $rollback $failure
Assert-Removed $literal
Assert-True ($environmentKey.GetValueKind('Path') -eq 'String') 'Rollback changed PATH type'

# REG_SZ does not expand variables. The literal entry cannot resolve sc.exe.
Invoke-Msi $latest
$code = Assert-Installed $current $Tag 1
Assert-True ((Get-UserPath) -ceq "$literal;$destination" -and $environmentKey.GetValueKind('Path') -eq 'String') 'Literal PATH treated as expanded'
Invoke-Msi $code
Assert-Removed $literal
Assert-True ($environmentKey.GetValueKind('Path') -eq 'String') 'Removal changed PATH type'

Set-UserPath $baseline
Invoke-Msi $previous
$previousCode = Assert-Installed $older $PreviousTag 1
$oldHash = (Get-FileHash $exe).Hash
Assert-True ($oldHash -ne $originalHash) 'Upgrade fixture uses the same bytes'
$managed = "$baseline;$destination"
Assert-True ((Get-UserPath) -ceq $managed) 'Expected exactly one appended entry'
$settings = Join-Path $env:APPDATA 'unrelated-settings.txt'
[IO.File]::WriteAllText($settings, 'retain')
$github = 'source-control:github@https://api.github.com'
$forgejo = 'source-control:forgejo@https://fixture.invalid'
New-FixtureCredential $github
New-FixtureCredential $forgejo

$extra = "$env:USERPROFILE\additional"
Set-UserPath "$managed;$extra"
# Replace a managed executable with a manual copy. Do not execute it.
$backup = Join-Path $env:TEMP 'managed-backup.exe'
Move-Item -LiteralPath $exe -Destination $backup
Copy-Item -LiteralPath "$PSScriptRoot\standalone.exe" -Destination $exe
foreach ($attempt in @($previousCode, $latest)) {
    Invoke-Msi $attempt "Unmanaged destination: $exe"
    Assert-True ((Get-FileHash $exe).Hash -eq $originalHash) 'Manual replacement changed'
    $registered = @(Get-Products)
    Assert-True ($registered.Count -eq 1 -and $registered[0].ProductCode() -eq $previousCode) 'Conflict changed product registration'
    $state = Get-ItemProperty $marker
    Assert-True ($state.PayloadSHA256 -eq $oldHash -and $state.PathOwned -eq 1) 'Conflict changed ownership'
    Assert-True ((Get-UserPath) -ceq "$managed;$extra") 'Conflict changed PATH'
    Assert-Retained
}
Move-Item -LiteralPath $backup -Destination $exe -Force
$null = Assert-Installed $older $PreviousTag 1

Invoke-Msi $rollback $failure
Assert-True ((Assert-Installed $older $PreviousTag 1) -eq $previousCode) 'Rollback lost previous product'
Assert-True ((Get-FileHash $exe).Hash -eq $oldHash -and (Get-UserPath) -ceq "$managed;$extra") 'Rollback changed binary or PATH'
Assert-Retained

Invoke-Msi $latest
$code = Assert-Installed $current $Tag 1
Assert-True ($code -ne $previousCode) 'Upgrade reused old product code'
Invoke-Msi $previous 'A newer version of Source Control CLI is installed'
Assert-True ((Assert-Installed $current $Tag 1) -eq $code) 'Downgrade replaced the current registration'
Assert-True ((Get-FileHash $exe).Hash -eq $originalHash) 'Payload differs from standalone binary'
Assert-True ((Get-UserPath) -ceq "$managed;$extra") 'Upgrade altered PATH entries'
Test-FreshShells
Invoke-Msi $code
Remove-ResidualPreviousProduct $previousCode
Assert-Removed "$baseline;$extra"
Assert-Retained

# A normalized, user-supplied entry must survive install, upgrade and removal.
$existing = $baseline + ';"%LOCALAPPDATA%\Programs\SC\";' + $extra
Set-UserPath $existing
Invoke-Msi $previous
$null = Assert-Installed $older $PreviousTag 0
Assert-True ((Get-UserPath) -ceq $existing) 'Clean install changed an equivalent PATH entry'
Invoke-Msi $latest
$code = Assert-Installed $current $Tag 0
Assert-True ((Get-UserPath) -ceq $existing) 'Installer modified an equivalent PATH entry'
Assert-Retained

# Opt in to cleanup while installed, as the owning user. The Go CLI has no
# on-disk config directory. Neither logout nor removal owns other app files.
$env:GITHUB_TOKEN = 'fixture'
& $exe auth logout --provider github 2>$null | Out-Null
Assert-True ($LASTEXITCODE -eq 0 -and -not (Test-Credential $github) -and (Test-Credential $forgejo)) 'GitHub cleanup was not isolated'
Assert-True ($env:GITHUB_TOKEN -ceq 'fixture') 'Environment changed'
Remove-Item Env:GITHUB_TOKEN
$status = & $exe auth status --provider github 2>$null
Assert-True ($LASTEXITCODE -eq 0 -and ($status | ConvertFrom-Json).authenticated -eq $false) 'GitHub credential remains'
& $exe auth logout --provider forgejo --host https://fixture.invalid 2>$null | Out-Null
Assert-True ($LASTEXITCODE -eq 0 -and -not (Test-Credential $forgejo)) 'Forgejo cleanup failed'
$status = & $exe auth status --provider forgejo --host https://fixture.invalid 2>$null
Assert-True ($LASTEXITCODE -eq 0 -and ($status | ConvertFrom-Json).authenticated -eq $false) 'Forgejo credential remains'
Invoke-Msi $code
Remove-ResidualPreviousProduct $previousCode
Assert-Removed $existing
Assert-True ((Get-Content -Raw $settings) -ceq 'retain' -and (Get-Content -Raw $unrelated) -ceq 'keep') 'Cleanup touched unrelated user data'
