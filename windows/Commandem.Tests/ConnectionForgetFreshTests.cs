using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

public sealed class ConnectionForgetFreshTests
{
    [Theory]
    [InlineData(false)]
    [InlineData(true)]
    public void ForgetMissingMetadataIsIdempotentWithoutTouchingUnrelatedCredentials(bool parentExists)
    {
        using var fixture = new Fixture(parentExists);
        Assert.Equal(parentExists, Directory.Exists(fixture.Parent));
        Assert.False(File.Exists(fixture.Path));

        var error = Record.Exception(() => { fixture.Store.Forget(); fixture.Store.Forget(); });

        Assert.Null(error);
        Assert.Equal(parentExists, Directory.Exists(fixture.Parent));
        Assert.False(File.Exists(fixture.Path));
        Assert.Null(fixture.Store.Load());
        fixture.AssertVaultUntouched();
    }

    [Theory]
    [InlineData(false)]
    [InlineData(true)]
    public async Task ActualControllerForgetsMissingMetadataWithoutClaimingUnresolvedCleanup(bool parentExists)
    {
        using var fixture = new Fixture(parentExists);
        var attached = new List<ConnectionLease?>();
        using var owner = new ConnectionController(fixture.Store,
            _ => throw new InvalidOperationException("Absent settings must never create API clients."), attached.Add);
        await owner.LoadAsync();
        long before = owner.Snapshot.Revision;

        await owner.ForgetAsync();

        var state = owner.Snapshot;
        Assert.True(state.Revision > before);
        Assert.False(state.IsConnected);
        Assert.False(state.IsBusy);
        Assert.False(state.LocalCleanupPending);
        Assert.False(state.RemoteRevocationConfirmed);
        Assert.Null(state.Error);
        Assert.Equal("Disconnected locally.", state.Notice);
        Assert.All(attached, Assert.Null);
        Assert.Equal(parentExists, Directory.Exists(fixture.Parent));
        Assert.False(File.Exists(fixture.Path));
        fixture.AssertVaultUntouched();
    }

    [Fact]
    public void DirectoryAtSettingsPathRemainsAGenuineCleanupFailure()
    {
        using var fixture = new Fixture(parentExists: true);
        Directory.CreateDirectory(fixture.Path);
        string sentinel = System.IO.Path.Combine(fixture.Path, "owned-sentinel.txt");
        File.WriteAllText(sentinel, "synthetic-owned-content");

        var error = Record.Exception(fixture.Store.Forget);

        Assert.NotNull(error);
        Assert.True(Directory.Exists(fixture.Path));
        Assert.Equal("synthetic-owned-content", File.ReadAllText(sentinel));
        fixture.AssertVaultUntouched();
    }

    private sealed class Fixture : IDisposable
    {
        private readonly string root = System.IO.Path.Combine(System.IO.Path.GetTempPath(),
            "commandem-forget-owned-" + Guid.NewGuid().ToString("N"));
        private readonly Vault vault = new();
        public string Parent { get; }
        public string Path { get; }
        public ConnectionStore Store { get; }

        public Fixture(bool parentExists)
        {
            Directory.CreateDirectory(root);
            Parent = System.IO.Path.Combine(root, "never-saved", "settings");
            Path = System.IO.Path.Combine(Parent, "connection.json");
            if (parentExists) Directory.CreateDirectory(Parent);
            Store = new ConnectionStore(Path, vault);
        }

        public void AssertVaultUntouched()
        {
            Assert.Equal(0, vault.Reads);
            Assert.Equal(0, vault.Deletes);
            Assert.Equal(0, vault.Saves);
            var entry = Assert.Single(vault.Values);
            Assert.Equal("synthetic-unrelated-resource", entry.Key);
            Assert.Equal("synthetic-unrelated-credential", entry.Value);
        }
        public void Dispose() => Directory.Delete(root, recursive: true);
    }

    private sealed class Vault : ITokenVault
    {
        public Dictionary<string, string> Values { get; } = new()
        { ["synthetic-unrelated-resource"] = "synthetic-unrelated-credential" };
        public int Reads { get; private set; }
        public int Deletes { get; private set; }
        public int Saves { get; private set; }
        public void Save(string resource, string token) { Saves++; Values[resource] = token; }
        public string? Read(string resource) { Reads++; return Values.GetValueOrDefault(resource); }
        public void Delete(string resource) { Deletes++; Values.Remove(resource); }
    }
}
