using System.Security.Cryptography;
using System.Text;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

public sealed class LocalCoreTests
{
    private const string Version = "1.0.0-beta.1";
    private const string Distro = "Fixture Ubuntu";

    [Fact]
    public async Task DetectInstallStartHoldAndStopUseTheSelectedDistro()
    {
        var fake = new FixtureWsl();
        await using var core = new LocalCore(fake);
        Assert.Equal(new[] { Distro }, await core.DetectAsync());
        using var binary = new MemoryStream("synthetic"u8.ToArray());
        string digest = Convert.ToHexString(SHA256.HashData(binary.ToArray()));
        await core.InstallAsync(Distro, binary, digest, Version);
        var endpoint = await core.StartAsync(Distro, Version, 7376);
        Assert.Equal("http://127.0.0.1:7376/", endpoint.AbsoluteUri);
        Assert.True(core.IsRunning);
        Assert.False(fake.Server.Stopped);
        await core.StopAsync();
        Assert.False(core.IsRunning);
        Assert.True(fake.Server.Stopped);
        Assert.Equal(new[] { "list", "stage", "promote", "start", "stop" }, fake.Actions);
    }

    [Theory]
    [InlineData("1.0.0-beta.2", "linux", "arm64")]
    [InlineData(Version, "windows", "arm64")]
    [InlineData(Version, "linux", "amd64")]
    public async Task VersionOSOrArchitectureMismatchNeverPromotes(string reported, string os, string arch)
    {
        var fake = new FixtureWsl { Reported = reported, OS = os, Arch = arch };
        await using var core = new LocalCore(fake);
        using var binary = new MemoryStream("synthetic"u8.ToArray());
        string digest = Convert.ToHexString(SHA256.HashData(binary.ToArray()));
        await Assert.ThrowsAsync<InvalidDataException>(() => core.InstallAsync(Distro, binary, digest, Version));
        Assert.Equal(new[] { "stage", "discard" }, fake.Actions);
        Assert.False(core.IsRunning);
    }

    [Fact]
    public async Task BadDigestNeverStartsWsl()
    {
        var fake = new FixtureWsl();
        await using var core = new LocalCore(fake);
        using var binary = new MemoryStream("synthetic"u8.ToArray());
        await Assert.ThrowsAsync<InvalidDataException>(() => core.InstallAsync(Distro, binary, new string('a', 64), Version));
        Assert.Empty(fake.Actions);
    }

    [NativeWslFakeFact]
    public async Task NativeFakeWslExercisesWindowsProcessAndStreams()
    {
        string executable = Environment.GetEnvironmentVariable("COMMANDEM_TEST_WSL_EXE")!;
        string fixture = Directory.CreateTempSubdirectory("commandem-wsl-test-").FullName;
        const string fixtureKey = "COMMANDEM_WSL_FIXTURE_ROOT";
        string? previous = Environment.GetEnvironmentVariable(fixtureKey);
        Environment.SetEnvironmentVariable(fixtureKey, fixture);
        try
        {
            await using var core = new LocalCore(new WslProcess(executable));
            Assert.Equal(new[] { Distro }, await core.DetectAsync());
            using var binary = new MemoryStream("synthetic"u8.ToArray());
            string digest = Convert.ToHexString(SHA256.HashData(binary.ToArray()));
            await core.InstallAsync(Distro, binary, digest, Version);
            await core.StartAsync(Distro, Version, 7376);
            Assert.True(core.IsRunning);
            await core.StopAsync();
            Assert.False(core.IsRunning);
            Assert.Equal(File.ReadAllText(Path.Combine(fixture, "running")), File.ReadAllText(Path.Combine(fixture, "stop")));
        }
        finally
        {
            Environment.SetEnvironmentVariable(fixtureKey, previous);
            Directory.Delete(fixture, recursive: true);
        }
    }

    public sealed class NativeWslFakeFactAttribute : FactAttribute
    {
        public NativeWslFakeFactAttribute()
        {
            if (string.IsNullOrEmpty(Environment.GetEnvironmentVariable("COMMANDEM_TEST_WSL_EXE")))
                Skip = "Set COMMANDEM_TEST_WSL_EXE to the built fake wsl.exe.";
        }
    }

    private sealed class FixtureWsl : IWslProcess
    {
        public List<string> Actions { get; } = [];
        public Running Server { get; } = new();
        public string Reported { get; init; } = Version;
        public string OS { get; init; } = "linux";
        public string Arch { get; init; } = "arm64";

        public async Task<string> RunAsync(IReadOnlyList<string> args, Stream? input, CancellationToken cancellation)
        {
            if (args.SequenceEqual(new[] { "--list", "--quiet" }))
            {
                Actions.Add("list");
                return "Fixture Ubuntu\r\n";
            }
            Assert.Equal(new[] { "--distribution", Distro, "--exec", "/bin/sh", "-c" }, args.Take(5));
            if (args[5].StartsWith("# stage", StringComparison.Ordinal))
            {
                Actions.Add("stage");
                using var supplied = new MemoryStream();
                await input!.CopyToAsync(supplied, cancellation);
                Assert.Equal("synthetic", Encoding.UTF8.GetString(supplied.ToArray()));
                return "aarch64\n" + System.Text.Json.JsonSerializer.Serialize(new { version = Reported, os = OS, arch = Arch });
            }
            if (args[5].StartsWith("# promote", StringComparison.Ordinal)) Actions.Add("promote");
            else if (args[5].StartsWith("# discard", StringComparison.Ordinal)) Actions.Add("discard");
            else if (args[5].StartsWith("# stop", StringComparison.Ordinal))
            {
                Assert.Equal(Server.RunID, args[7]);
                Actions.Add("stop");
                Server.Stopped = true;
            }
            else throw new InvalidOperationException("Unknown fixture command");
            return "";
        }

        public Task<IWslRunning> StartAsync(IReadOnlyList<string> args, Stream input, CancellationToken cancellation)
        {
            Assert.Equal(new[] { "--distribution", Distro, "--exec", "/bin/sh", "-c" }, args.Take(5));
            Assert.StartsWith("# start", args[5]);
            Assert.Contains("127.0.0.1", args[5]);
            Assert.Equal(Version, args[7]);
            Assert.Equal("7376", args[8]);
            Server.RunID = args[9];
            Actions.Add("start");
            return Task.FromResult<IWslRunning>(Server);
        }

        public sealed class Running : IWslRunning
        {
            public string? RunID { get; set; }
            public bool Stopped { get; set; }
            public bool HasExited => Stopped;
            public ValueTask DisposeAsync() { Assert.True(Stopped); return ValueTask.CompletedTask; }
        }
    }
}
