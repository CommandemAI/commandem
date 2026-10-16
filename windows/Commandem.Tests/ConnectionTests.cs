using System.Text.Json;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

public sealed class ConnectionTests
{
    [Fact]
    public void BootstrapAndAuthenticatedConnectionsShareAddressNormalization()
    {
        var address = Connection.NormalizeServerAddress("  https://example.invalid/prefix///  ");
        Assert.Equal("https://example.invalid/prefix/", address.AbsoluteUri);
        Assert.Equal(address, new Connection("https://example.invalid/prefix///", Token).Server);
        Assert.Equal("http://example.invalid/prefix/", Connection.NormalizeServerAddress("http://example.invalid/prefix", allowHttp: true).AbsoluteUri);
    }

    [Theory]
    [InlineData("http://example.invalid")]
    [InlineData("https://user:private@example.invalid")]
    [InlineData("https://example.invalid?token=private")]
    public void BootstrapAddressValidationRejectsUnsafeRoutesBeforeASecretExists(string address)
    {
        var error = Assert.Throws<ArgumentException>(() => Connection.NormalizeServerAddress(address));
        Assert.DoesNotContain("private", error.Message);
    }

    [Fact]
    public void AFailedMetadataSaveDoesNotProveTheProtectedVaultWasUnchanged()
    {
        using var directory = new TemporaryDirectory();
        string blockedParent = Path.Combine(directory.Path, "blocked-parent");
        File.WriteAllText(blockedParent, "synthetic file blocks metadata directory");
        var vault = new MemoryVault();
        var store = new ConnectionStore(Path.Combine(blockedParent, "connection.json"), vault);

        // Actual existing Save writes the protected vault first. This is a
        // failure-outcome control, not a claim of atomic storage or a new fix.
        Assert.ThrowsAny<IOException>(() => store.Save(new Connection("https://example.invalid", Token)));
        Assert.Equal(Token, Assert.Single(vault.Values).Value);
        Assert.Equal(0, vault.DeleteCount);
    }

    private const string Token = "test-device-token-not-a-real-credential";

    [Theory]
    [InlineData("file:///settings")]
    [InlineData("ftp://example.invalid")]
    [InlineData("https://user:password@example.invalid")]
    [InlineData("https://example.invalid/?token=secret")]
    [InlineData("https://example.invalid/#secret")]
    [InlineData("/relative")]
    public void RefusesUnsafeServerAddresses(string server) =>
        Assert.Throws<ArgumentException>(() => new Connection(server, Token));

    [Fact]
    public void HttpRequiresAnExplicitChoice()
    {
        Assert.Throws<ArgumentException>(() => new Connection("http://example.invalid", Token));
        var connection = new Connection("http://example.invalid/gateway", Token, allowHttp: true);
        Assert.Equal("http://example.invalid/gateway/", connection.Server.AbsoluteUri);
        Assert.True(connection.AllowHttp);
    }

    [Theory]
    [InlineData("")]
    [InlineData(" ")]
    [InlineData("one two")]
    [InlineData("one\r\ntwo")]
    public void RefusesInvalidBearerValues(string token) =>
        Assert.Throws<ArgumentException>(() => new Connection("https://example.invalid", token));

    [Fact]
    public void RefusesOversizedBearer() => Assert.Throws<ArgumentException>(() =>
        new Connection("https://example.invalid", new string('a', 4097)));

    [Fact]
    public void ConnectionDiagnosticNeverContainsTheToken()
    {
        var connection = new Connection("https://example.invalid", Token);
        Assert.DoesNotContain(Token, connection.ToString());
    }

    [Fact]
    public void PersistenceKeepsTheBearerOnlyInTheVault()
    {
        using var directory = new TemporaryDirectory();
        var path = Path.Combine(directory.Path, "settings", "connection.json");
        var vault = new MemoryVault();
        var store = new ConnectionStore(path, vault);
        store.Save(new Connection("https://example.invalid/prefix", Token));

        string saved = File.ReadAllText(path);
        Assert.DoesNotContain(Token, saved);
        using var document = JsonDocument.Parse(saved);
        Assert.Equal(2, document.RootElement.EnumerateObject().Count());
        Assert.Equal("https://example.invalid/prefix/", document.RootElement.GetProperty("ServerUrl").GetString());
        Assert.False(document.RootElement.GetProperty("AllowHttp").GetBoolean());
        Assert.Equal(Token, Assert.Single(vault.Values).Value);
        Assert.DoesNotContain(Token, Assert.Single(vault.Values).Key);
        Assert.Empty(Directory.GetFiles(Path.GetDirectoryName(path)!, "*.tmp"));

        var loaded = Assert.IsType<Connection>(store.Load());
        Assert.Equal(Token, loaded.Token);
        Assert.Equal("https://example.invalid/prefix/", loaded.Server.AbsoluteUri);

        store.Forget();
        Assert.False(File.Exists(path));
        Assert.Empty(vault.Values);
        Assert.Null(store.Load());
    }

    [Fact]
    public void MissingVaultCredentialRequiresSetupAgain()
    {
        using var directory = new TemporaryDirectory();
        string path = Path.Combine(directory.Path, "connection.json");
        var vault = new MemoryVault();
        var store = new ConnectionStore(path, vault);
        store.Save(new Connection("https://example.invalid", Token));
        vault.Values.Clear();
        Assert.Null(store.Load());
    }

    [Fact]
    public void InvalidSavedAddressIsRejectedBeforeVaultLookup()
    {
        using var directory = new TemporaryDirectory();
        string path = Path.Combine(directory.Path, "connection.json");
        File.WriteAllText(path, "{\"ServerUrl\":\"https://user:secret@example.invalid\",\"AllowHttp\":false}");
        var vault = new MemoryVault();
        Assert.Throws<ArgumentException>(() => new ConnectionStore(path, vault).Load());
        Assert.Equal(0, vault.ReadCount);
    }

    [Fact]
    public void OversizedSettingsAreRefusedBeforeVaultLookup()
    {
        using var directory = new TemporaryDirectory();
        string path = Path.Combine(directory.Path, "connection.json");
        File.WriteAllText(path, new string(' ', 16 * 1024 + 1));
        var vault = new MemoryVault();
        Assert.Throws<InvalidDataException>(() => new ConnectionStore(path, vault).Load());
        Assert.Equal(0, vault.ReadCount);
    }

    [Theory]
    [InlineData("{not-valid-json")]
    [InlineData("{\"ServerUrl\":\"https://user:secret@example.invalid\",\"AllowHttp\":false}")]
    public void ForgetInvalidSettingsResetsOnlyLocalConfigurationAndReportsRetainedCredential(string invalidSettings)
    {
        using var directory = new TemporaryDirectory();
        string path = Path.Combine(directory.Path, "connection.json");
        var vault = new MemoryVault();
        var store = new ConnectionStore(path, vault);
        store.Save(new Connection("https://example.invalid", Token));
        var originalCredential = Assert.Single(vault.Values);
        File.WriteAllText(path, invalidSettings);

        // An exception distinguishes a local reset from confirmed credential
        // deletion. Invalid metadata cannot identify which vault resource to use.
        var error = Assert.ThrowsAny<Exception>(() => store.Forget());
        Assert.False(File.Exists(path));
        Assert.Equal(originalCredential, Assert.Single(vault.Values));
        Assert.Equal(0, vault.ReadCount);
        Assert.Equal(0, vault.DeleteCount);
        Assert.Contains("reset", error.Message, StringComparison.OrdinalIgnoreCase);
        Assert.Contains("retained", error.Message, StringComparison.OrdinalIgnoreCase);
        Assert.DoesNotContain(Token, error.Message);
        Assert.Null(store.Load());
    }

    [Fact]
    public void ForgetFailedVaultDeletionPreservesKnownSettingsForRetry()
    {
        using var directory = new TemporaryDirectory();
        string path = Path.Combine(directory.Path, "connection.json");
        var failure = new IOException("Synthetic vault deletion failure.");
        var vault = new MemoryVault { DeleteError = failure };
        var store = new ConnectionStore(path, vault);
        store.Save(new Connection("https://example.invalid", Token));
        string originalSettings = File.ReadAllText(path);
        var originalCredential = Assert.Single(vault.Values);

        Assert.Same(failure, Assert.Throws<IOException>(() => store.Forget()));
        Assert.Equal(originalSettings, File.ReadAllText(path));
        Assert.Equal(originalCredential, Assert.Single(vault.Values));
        Assert.Equal(1, vault.DeleteCount);
    }

    private sealed class MemoryVault : ITokenVault
    {
        public Dictionary<string, string> Values { get; } = new();
        public int ReadCount { get; private set; }
        public int DeleteCount { get; private set; }
        public Exception? DeleteError { get; init; }
        public void Save(string resource, string token) => Values[resource] = token;
        public string? Read(string resource)
        {
            ReadCount++;
            return Values.GetValueOrDefault(resource);
        }
        public void Delete(string resource)
        {
            DeleteCount++;
            if (DeleteError is not null) throw DeleteError;
            Values.Remove(resource);
        }
    }

    private sealed class TemporaryDirectory : IDisposable
    {
        public string Path { get; } = System.IO.Path.Combine(System.IO.Path.GetTempPath(), "commandem-windows-test-" + Guid.NewGuid().ToString("N"));
        public TemporaryDirectory() => Directory.CreateDirectory(Path);
        public void Dispose() => Directory.Delete(Path, recursive: true);
    }
}
