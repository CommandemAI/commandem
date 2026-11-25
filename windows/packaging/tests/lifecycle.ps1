# Run in a disposable Git worktree on the Windows VM, as the desktop user.
param([Parameter(Mandatory=$true)][string]$Root)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$Root = [IO.Path]::GetFullPath($Root)
$slug = Split-Path -Leaf $Root
if ($slug -cnotmatch '^commandem-a8-[a-f0-9]{12}$') { throw 'Expected a unique disposable A8 worktree' }
Set-Location $Root
$env:Path = [Environment]::GetEnvironmentVariable('Path','Machine') + ';' + [Environment]::GetEnvironmentVariable('Path','User')
$certs = @(Get-ChildItem Cert:\CurrentUser\My | Where-Object {
    $_.Subject -eq 'CN=Scarcrux' -and $_.Issuer -eq $_.Subject -and $_.HasPrivateKey -and
    $_.NotAfter -gt (Get-Date) -and (Test-Path ('Cert:\LocalMachine\TrustedPeople\' + $_.Thumbprint))
})
if ($certs.Count -ne 1) { throw 'Expected exactly one existing trusted development identity' }
$kit = 'C:/Program Files (x86)/Windows Kits/10/bin/10.0.26100.0/arm64/signtool.exe'
$first = 'Scarcrux.Commandem.Lifecycle.' + $slug.Substring(13)
$other = $first + '.Control'
$app = 'windows/Commandem.WinUI'
$manifest = "$app/Package.appxmanifest"
$appCode = "$app/App.xaml.cs"
$versionFile = 'release/version.env'
$original = @{}
foreach ($file in @($manifest,$appCode,$versionFile)) { $original[$file] = [IO.File]::ReadAllBytes((Join-Path $Root $file)) }
$before = @(Get-AppxPackage '*Commandem*' | Select-Object -ExpandProperty PackageFullName)
if (Get-AppxPackage $first) { throw 'Fixture identity is already installed' }
if (Get-AppxPackage $other) { throw 'Control identity is already installed' }
$utf8 = New-Object System.Text.UTF8Encoding($false)
function Write-Text([string]$File,[string]$Text) { [IO.File]::WriteAllText((Join-Path $Root $File),$Text,$utf8) }
function Build-Package([string]$Name,[int]$Beta,[string]$Label) {
    $base = $utf8.GetString($original[$manifest])
    $basedVersion = [regex]::Match($utf8.GetString($original[$versionFile]), '(?m)^MARKETING_VERSION=(\d+\.\d+\.\d+)-beta\.(\d+)')
    if (!$basedVersion.Success -or [int]$basedVersion.Groups[2].Value -ne 1) { throw 'Expected the beta.1 baseline' }
    $mapped = ([xml]$base).Package.Identity.Version.Split('.')
    $mapped[2] = ([int]$mapped[2] + ($Beta - 1)).ToString()
    $packageVersion = $mapped -join '.'
    $rendered = $base.Replace('Name="Scarcrux.Commandem.Windows"',('Name="' + $Name + '"'))
    $rendered = $rendered.Replace(('Version="' + ([xml]$base).Package.Identity.Version + '"'),('Version="' + $packageVersion + '"'))
    # The probe requires only app activation. Keep fixture packages from
    # registering the production COM activator or optional startup task.
    $rendered = [regex]::Replace($rendered,'(?s)\s*<Extensions>.*?</Extensions>','')
    Write-Text $manifest $rendered
    Write-Text $versionFile ($utf8.GetString($original[$versionFile]).Replace($basedVersion.Value, ('MARKETING_VERSION=' + $basedVersion.Groups[1].Value + "-beta.$Beta")))
    $out = Join-Path $Root "packages-$Label"
    dotnet publish "$app/Commandem.WinUI.csproj" -c Release -r win-arm64 -maxcpucount:2 -p:WindowsPackageType=MSIX -p:SelfContained=true -p:AppxPackageSigningEnabled=false -p:GenerateAppxPackageOnBuild=true -p:AppxBundle=Never -p:UapAppxPackageBuildMode=SideloadOnly "-p:AppxPackageDir=$out\" | Out-Host
    if ($LASTEXITCODE -ne 0) { throw "build failed: $Label" }
    $files = @(Get-ChildItem $out -Filter '*.msix' -Recurse | Where-Object Name -match '^Commandem.WinUI_')
    if ($files.Count -ne 1) { throw "expected one package: $Label" }
    & $kit sign /fd SHA256 /sha1 $certs[0].Thumbprint /s My $files[0].FullName | Out-Host
    if ($LASTEXITCODE -ne 0) { throw "development sign failed: $Label" }
    & $kit verify /pa $files[0].FullName | Out-Host
    if ($LASTEXITCODE -ne 0) { throw "signature check failed: $Label" }
    return $files[0].FullName
}
function Probe([string]$Name,[string]$Mode) {
    $pkg = Get-AppxPackage $Name
    if (!$pkg) { throw "missing fixture package: $Name" }
    Write-Text 'mode' $Mode
    if (Test-Path receipt.json) { Remove-Item -LiteralPath receipt.json }
    Start-Process explorer.exe "shell:AppsFolder\$($pkg.PackageFamilyName)!App"
    $deadline = [DateTime]::UtcNow.AddSeconds(30)
    while (!(Test-Path receipt.json) -and [DateTime]::UtcNow -lt $deadline) { Start-Sleep -Milliseconds 200 }
    if (!(Test-Path receipt.json)) { throw 'packaged fixture did not activate' }
    $row = Get-Content receipt.json -Raw | ConvertFrom-Json
    if ($row.error -or $row.family -ne $pkg.PackageFamilyName -or $row.version -ne $pkg.Version.ToString() -or $row.mode -ne $Mode) { throw ('invalid probe receipt ' + ($row | ConvertTo-Json -Compress)) }
    return $row
}
function Remove-Fixture([string]$Name) {
    Get-AppxPackage $Name | ForEach-Object { Remove-AppxPackage -Package $_.PackageFullName }
    if (Get-AppxPackage $Name) { throw "fixture package still installed: $Name" }
}
function Check-Retention($Row) {
    return $Row.settingsPresent -and $Row.settingsMatch -and $Row.tokenMatches -and $Row.lockerPresent -and !$Row.tokenInSettings
}

$matrix = [ordered]@{passed=$false; arm='arm64'}
try {
    Write-Text $appCode ((Get-Content 'windows/packaging/tests/LifecycleApp.cs' -Raw).Replace('__FIXTURE_ROOT__',$Root))
    $n = Build-Package $first 1 baseline
    $broken = Build-Package $other 2 changed
    $nPlus = Build-Package $first 2 successor

    Add-AppxPackage -Path $n
    $matrix.beforeSeed = Probe $first read
    if ($matrix.beforeSeed.settingsPresent -or $matrix.beforeSeed.lockerPresent) { throw 'fresh test namespace was already populated' }
    $matrix.fresh = Probe $first seed
    if (!(Check-Retention $matrix.fresh)) { throw 'fresh settings and Locker round trip failed' }

    Add-AppxPackage -Path $broken
    $matrix.changedIdentity = Probe $other read
    if ($matrix.changedIdentity.family -eq $matrix.fresh.family -or $matrix.changedIdentity.version -ne '1.2.2.0') {
        throw 'changed-identity probe did not run in the separate package'
    }
    # Packaged full-trust apps on the VM can share desktop settings and Locker.
    # Change the looked-up resource while holding the settings file fixed.
    $matrix.wrongResource = Probe $other wrong-resource
    if ((Check-Retention $matrix.wrongResource) -or !$matrix.wrongResource.settingsPresent -or
        $matrix.wrongResource.tokenMatches -or !$matrix.wrongResource.lockerPresent) {
        throw 'wrong Locker resource did not make the retention check fail'
    }
    Remove-Fixture $other

    Add-AppxPackage -Path $nPlus
    $matrix.upgrade = Probe $first read
    if (!(Check-Retention $matrix.upgrade) -or $matrix.upgrade.family -ne $matrix.fresh.family -or
        $matrix.fresh.version -ne '1.2.1.0' -or $matrix.upgrade.version -ne '1.2.2.0') { throw 'same-identity upgrade retention failed' }

    Remove-Fixture $first
    $matrix.removed = $true
    Add-AppxPackage -Path $nPlus
    $matrix.afterReinstall = Probe $first read
    $matrix.clear = Probe $first clear
    if ($matrix.clear.lockerPresent -or $matrix.clear.settingsPresent) { throw 'synthetic state cleanup failed' }
    Remove-Fixture $first
    $matrix.passed = $true
}
catch {
    $matrix.error = $_.Exception.Message
    throw
}
finally {
    try {
        if (Get-AppxPackage $first) {
            $null = Probe $first clear
            Remove-Fixture $first
        }
        Remove-Fixture $other
        $after = @(Get-AppxPackage '*Commandem*' | Select-Object -ExpandProperty PackageFullName)
        $matrix.existingPackagesUnchanged = @(Compare-Object ($before + @('sentinel')) ($after + @('sentinel'))).Count -eq 0
        if (!$matrix.existingPackagesUnchanged) { $matrix.passed = $false; throw 'preexisting package inventory changed' }
    }
    finally {
        foreach ($file in $original.Keys) { [IO.File]::WriteAllBytes((Join-Path $Root $file),$original[$file]) }
        Write-Text 'matrix.json' ($matrix | ConvertTo-Json -Depth 5)
    }
}
