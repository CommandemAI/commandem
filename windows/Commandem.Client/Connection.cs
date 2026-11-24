using System.Text.Json;

namespace Commandem.Windows.Client;

// Local connection configuration, never a server payload. ToString omits the bearer.
public sealed class Connection
{
    public Uri Server { get; }
    public string Token { get; }
    public bool AllowHttp { get; }
    // Null for a pairing made before the Mac published a pin: system trust applies.
    public CertificatePin? Pin { get; }

    public Connection(string server, string token, bool allowHttp = false, CertificatePin? pin = null)
    {
        Server = NormalizeServerAddress(server, allowHttp);
        if (pin is not null && Server.Scheme != "https")
            throw new ArgumentException("A certificate pin requires an HTTPS server address.");
        Pin = pin;
        if (string.IsNullOrWhiteSpace(token) || token.Length > 4096 || token.Any(char.IsWhiteSpace))
            throw new ArgumentException("Enter a nonempty device token without whitespace (maximum 4096 characters).");
        Token = token;
        AllowHttp = allowHttp;
    }

    // Pairing validates an address before it has any bearer to construct.
    public static Uri NormalizeServerAddress(string server, bool allowHttp = false)
    {
        if (string.IsNullOrWhiteSpace(server) || !Uri.TryCreate(server.Trim(), UriKind.Absolute, out var uri) ||
            uri.Scheme is not ("https" or "http") || uri.Host.Length == 0 ||
            uri.UserInfo.Length != 0 || uri.Query.Length != 0 || uri.Fragment.Length != 0)
            throw new ArgumentException("Enter a server URL without credentials, query or fragment.");
        if (uri.Scheme == "http" && !allowHttp)
            throw new ArgumentException("Use HTTPS, or explicitly allow unencrypted HTTP to a Tailscale or loopback address.");
        // Consent alone is not enough: plain HTTP never leaves a private path.
        if (uri.Scheme == "http" && !TransportPolicy.IsPlainHttpHost(uri))
            throw new ArgumentException(TransportPolicy.PlainHttpRefusal);
        return new Uri(uri.AbsoluteUri.TrimEnd('/') + "/");
    }

    public override string ToString() => "Commandem connection (credential protected)";
}

public interface ITokenVault
{
    void Save(string resource, string token);
    string? Read(string resource);
    void Delete(string resource);
}

public interface IConnectionPersistence
{
    Connection? Load();
    void Save(Connection connection);
    void Forget();
}

// This reports a completed local reset with unresolved credential identity.
// No parser exception or supplied address is attached as an inner exception.
public sealed class SettingsResetException : IOException
{
    public SettingsResetException() : base("Local connection settings were reset; the saved credential could not be identified and was retained in Windows Credential Locker. Remove it using Windows Credential Manager if needed.") { }
}

// Only the server address, explicit HTTP choice and public certificate pin
// enter the settings file. Pin is additive: an older file reads as unpinned.
public sealed class ConnectionStore(string path, ITokenVault vault) : IConnectionPersistence
{
    private sealed record SavedConnection(string ServerUrl, bool AllowHttp, string? Pin = null);
    // An unpinned connection writes the same two members it always has.
    private static readonly JsonSerializerOptions SettingsJson = new() { DefaultIgnoreCondition = System.Text.Json.Serialization.JsonIgnoreCondition.WhenWritingNull };
    private static string Resource(Uri server) => "Commandem.Windows/" +
        Convert.ToHexString(System.Security.Cryptography.SHA256.HashData(System.Text.Encoding.UTF8.GetBytes(server.AbsoluteUri)));

    public void Save(Connection connection)
    {
        vault.Save(Resource(connection.Server), connection.Token);
        Directory.CreateDirectory(Path.GetDirectoryName(Path.GetFullPath(path))!);
        string temporary = path + "." + Guid.NewGuid().ToString("N") + ".tmp";
        try
        {
            File.WriteAllText(temporary, JsonSerializer.Serialize(new SavedConnection(connection.Server.AbsoluteUri, connection.AllowHttp, connection.Pin?.Value), SettingsJson));
            File.Move(temporary, path, true);
        }
        finally { if (File.Exists(temporary)) File.Delete(temporary); }
    }

    // Reading metadata does not retrieve the protected bearer. Only confirmed
    // file absence is treated as no configuration; other I/O failures propagate.
    private Connection? ReadAddress()
    {
        string json;
        try
        {
            if (new FileInfo(path).Length > 16 * 1024) throw new InvalidDataException("Connection settings are too large.");
            json = File.ReadAllText(path);
        }
        catch (FileNotFoundException) { return null; }
        catch (DirectoryNotFoundException) { return null; }
        var saved = JsonSerializer.Deserialize<SavedConnection>(json)
            ?? throw new InvalidDataException("Connection settings are unavailable.");
        // A stored pin that no longer parses fails the load; it never degrades to unpinned.
        return new Connection(saved.ServerUrl, "validation-placeholder", saved.AllowHttp,
            saved.Pin is null ? null : CertificatePin.Parse(saved.Pin));
    }

    public Connection? Load()
    {
        var address = ReadAddress();
        if (address is null) return null;
        var token = vault.Read(Resource(address.Server));
        return token is null ? null : new Connection(address.Server.AbsoluteUri, token, address.AllowHttp, address.Pin);
    }

    public void Forget()
    {
        Connection? address;
        try { address = ReadAddress(); }
        catch (Exception error) when (error is JsonException or ArgumentException or InvalidDataException)
        {
            // Invalid metadata cannot authorize selection of a vault entry.
            // Report reset only after deletion succeeds; a delete error remains
            // an unresolved ordinary failure, with no credential removal claim.
            File.Delete(path);
            throw new SettingsResetException();
        }
        if (address is not null) vault.Delete(Resource(address.Server));
        // A vault deletion failure exits above, retaining settings for retry.
        try { File.Delete(path); }
        catch (DirectoryNotFoundException) when (address is null)
        {
            // ReadAddress already established absent metadata. On Windows,
            // Delete still throws if its parent is absent; there is nothing
            // identified to remove. Other I/O and vault failures propagate.
        }
    }
}
