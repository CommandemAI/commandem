# Local WSL core tests

`LocalCore` lists installed WSL distributions, stages a Linux core
inside the selected distro, and owns one foreground web launcher. The caller
supplies the artifact, trusted SHA-256, and release version. The installer
verifies the digest on both sides of the stream and checks the artifact's
version, Linux OS, and distro architecture before atomically promoting it
under `~/.local/share/commandem-wsl`.

The launcher binds `127.0.0.1` only. It holds the WSL process open and reports
when its private token and process identity are ready for launch. The caller
still checks HTTP readiness before pairing. Stop targets the recorded Linux
PID and start time, removes the private run token and leaves the distro and
its other processes running. The Local (WSL) connection UI is a separate
stage.

Build and run on the ARM64 VM using the serialization procedure in the
[Windows guide](../README.md). This fixture never calls the system WSL
executable.

```powershell
dotnet build windows/Commandem.WslFake/Commandem.WslFake.csproj -r win-arm64 -maxcpucount:2
$env:COMMANDEM_TEST_WSL_EXE = (Resolve-Path windows/Commandem.WslFake/bin/Debug/net9.0/win-arm64/wsl.exe).Path
try {
    dotnet test windows/Commandem.Tests/Commandem.Tests.csproj --arch arm64 -maxcpucount:2
} finally {
    Remove-Item Env:COMMANDEM_TEST_WSL_EXE
}
```

With no fixture executable configured, the process integration test is
skipped and the in-memory `LocalCoreTests` still run.
