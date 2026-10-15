# Windows PowerShell 5.1. This validates source; it does not install or launch the app.
$ErrorActionPreference = 'Stop'
$env:Path = [Environment]::GetEnvironmentVariable('Path', 'Machine') + ';' + [Environment]::GetEnvironmentVariable('Path', 'User')
$dotnetCommand = (Get-Command 'dotnet' -CommandType Application -ErrorAction Stop).Source

$resultDirectory = Join-Path $PSScriptRoot 'TestResults'
$runId = Get-Date -Format 'yyyyMMdd-HHmmss'
New-Item -ItemType Directory -Path $resultDirectory -Force | Out-Null

Push-Location $PSScriptRoot
try {
    # PowerShell 5.1 converts redirected native stderr into error records. Preserve
    # those in the log; the native exit code, not stderr text, decides success.
    $ErrorActionPreference = 'Continue'
    & $dotnetCommand test 'Commandem.Tests/Commandem.Tests.csproj' '-maxcpucount:2' `
        '--results-directory' $resultDirectory '--logger' "trx;LogFileName=tests-$runId.trx" `
        2>&1 | Tee-Object -FilePath (Join-Path $resultDirectory "tests-$runId.log")
    $testExitCode = $LASTEXITCODE
    $ErrorActionPreference = 'Stop'
    if ($testExitCode -ne 0) { exit $testExitCode }

    $ErrorActionPreference = 'Continue'
    & $dotnetCommand build 'Commandem.WinUI/Commandem.WinUI.csproj' '-c' 'Debug' '-r' 'win-arm64' '-maxcpucount:2' `
        2>&1 | Tee-Object -FilePath (Join-Path $resultDirectory "build-$runId.log")
    $buildExitCode = $LASTEXITCODE
    $ErrorActionPreference = 'Stop'
    if ($buildExitCode -ne 0) { exit $buildExitCode }
}
finally {
    $ErrorActionPreference = 'Stop'
    Pop-Location
}
exit 0
