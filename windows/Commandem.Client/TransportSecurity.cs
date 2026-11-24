using System.Net;
using System.Net.Security;
using System.Net.Sockets;
using System.Security.Cryptography;
using System.Security.Cryptography.X509Certificates;

namespace Commandem.Windows.Client;

// The SHA-256 digest of a server certificate's SubjectPublicKeyInfo, written
// "sha256/<base64>". The Mac prints it in the pairing payload as
// "pin=sha256/<base64>". A pin is public data, not a credential.
public sealed class CertificatePin : IEquatable<CertificatePin>
{
    private const string Prefix = "sha256/";
    private const string Invalid = "Enter the certificate pin as sha256/ followed by the 44-character value shown on your Mac.";
    private readonly byte[] digest;

    private CertificatePin(byte[] digest) => this.digest = digest;

    public string Value => Prefix + Convert.ToBase64String(digest);

    public static CertificatePin Parse(string text)
    {
        string value = (text ?? "").Trim();
        if (value.StartsWith("pin=", StringComparison.Ordinal)) value = value[4..];
        if (!value.StartsWith(Prefix, StringComparison.Ordinal) || value.Any(char.IsWhiteSpace))
            throw new ArgumentException(Invalid);
        // Accept the URL-safe alphabet and missing padding: a pairing payload
        // travels inside a URL. A SHA-256 digest is always 43 significant characters.
        string encoded = value[Prefix.Length..].Replace('-', '+').Replace('_', '/').TrimEnd('=');
        if (encoded.Length != 43) throw new ArgumentException(Invalid);
        byte[] bytes;
        try { bytes = Convert.FromBase64String(encoded + "="); }
        catch (FormatException) { throw new ArgumentException(Invalid); }
        if (bytes.Length != SHA256.HashSizeInBytes) throw new ArgumentException(Invalid);
        return new(bytes);
    }

    public static CertificatePin FromCertificate(X509Certificate2 certificate)
    {
        ArgumentNullException.ThrowIfNull(certificate);
        return new(SHA256.HashData(certificate.PublicKey.ExportSubjectPublicKeyInfo()));
    }

    public bool Matches(X509Certificate2 certificate)
    {
        ArgumentNullException.ThrowIfNull(certificate);
        return CryptographicOperations.FixedTimeEquals(digest, SHA256.HashData(certificate.PublicKey.ExportSubjectPublicKeyInfo()));
    }

    public bool Equals(CertificatePin? other) => other is not null && CryptographicOperations.FixedTimeEquals(digest, other.digest);
    public override bool Equals(object? other) => Equals(other as CertificatePin);
    public override int GetHashCode() => BitConverter.ToInt32(digest, 0);
    public override string ToString() => Value;
}

// Which servers this client will talk to, and how it decides to trust them.
public static class TransportPolicy
{
    public const string PlainHttpRefusal = "Plain HTTP is only available for Tailscale or loopback addresses. Use HTTPS for this server.";

    // Plain HTTP is acceptable only where the network path is already private:
    // this computer itself, or a Tailscale address (100.64.0.0/10,
    // fd7a:115c:a1e0::/48) or MagicDNS name (*.ts.net). A LAN address is not.
    public static bool IsPlainHttpHost(Uri server)
    {
        ArgumentNullException.ThrowIfNull(server);
        if (!server.IsAbsoluteUri || server.Host.Length == 0) return false;
        if (server.IsLoopback) return true;
        if (server.HostNameType is UriHostNameType.IPv4 or UriHostNameType.IPv6)
            return IPAddress.TryParse(server.DnsSafeHost, out var address) && IsTailscaleAddress(address);
        string host = server.IdnHost.TrimEnd('.');
        const string suffix = ".ts.net";
        return host.Length > suffix.Length && host.EndsWith(suffix, StringComparison.OrdinalIgnoreCase);
    }

    public static bool IsTailscaleAddress(IPAddress address)
    {
        ArgumentNullException.ThrowIfNull(address);
        if (address.IsIPv4MappedToIPv6) address = address.MapToIPv4();
        byte[] bytes = address.GetAddressBytes();
        if (address.AddressFamily == AddressFamily.InterNetwork)
            return bytes[0] == 100 && (bytes[1] & 0xC0) == 64;
        return address.AddressFamily == AddressFamily.InterNetworkV6 &&
            bytes[0] == 0xFD && bytes[1] == 0x7A && bytes[2] == 0x11 && bytes[3] == 0x5C && bytes[4] == 0xA1 && bytes[5] == 0xE0;
    }

    // With a pin, the pin is the whole trust decision: the Mac's certificate is
    // self-signed, so chain and name errors are expected, and a certificate
    // that a public authority would accept is still refused when its key
    // differs. Without a pin (an older pairing) only the system's own
    // validation applies.
    public static bool IsTrustedCertificate(CertificatePin? pin, X509Certificate2? certificate, SslPolicyErrors errors)
    {
        if (pin is null) return errors == SslPolicyErrors.None;
        return certificate is not null && pin.Matches(certificate);
    }

    // The one production handler: no redirects, cookies or ambient credentials.
    public static HttpClientHandler CreateHandler(CertificatePin? pin)
    {
        var handler = new HttpClientHandler { AllowAutoRedirect = false, UseCookies = false, UseDefaultCredentials = false };
        if (pin is not null)
            handler.ServerCertificateCustomValidationCallback = (_, certificate, _, errors) => IsTrustedCertificate(pin, certificate, errors);
        return handler;
    }
}

// The text `commandem pair` prints or encodes on the Mac:
// commandem://pair?u=<server URL>&c=<one-time code>[&pin=sha256/<base64>].
// A class, not a record: a synthesized ToString would print the code.
public sealed class PairingPayload
{
    public string Server { get; }
    public string Code { get; }
    public CertificatePin? Pin { get; }

    private PairingPayload(string server, string code, CertificatePin? pin) { Server = server; Code = code; Pin = pin; }

    public static bool LooksLikePayload(string? text) =>
        (text ?? "").TrimStart().StartsWith("commandem://", StringComparison.OrdinalIgnoreCase);

    // A payload that names a pin it cannot parse is refused outright. Falling
    // back to an unpinned pairing would silently drop the protection it asked for.
    public static PairingPayload Parse(string text)
    {
        const string invalid = "Paste the whole pairing link from your Mac, starting with commandem://pair.";
        string value = (text ?? "").Trim();
        const string head = "commandem://pair?";
        if (!value.StartsWith(head, StringComparison.OrdinalIgnoreCase) || value.Contains('#') || value.Any(char.IsWhiteSpace))
            throw new ArgumentException(invalid);
        var fields = new Dictionary<string, string>(StringComparer.Ordinal);
        foreach (string item in value[head.Length..].Split('&', StringSplitOptions.RemoveEmptyEntries))
        {
            // Split at the first '=' only (base64 padding is '='), and never
            // read '+' as a space: both occur inside a pin.
            int at = item.IndexOf('=');
            if (at < 1 || !fields.TryAdd(item[..at], Uri.UnescapeDataString(item[(at + 1)..])))
                throw new ArgumentException(invalid);
        }
        if (!fields.TryGetValue("u", out var server) || string.IsNullOrWhiteSpace(server) ||
            !fields.TryGetValue("c", out var code) || string.IsNullOrWhiteSpace(code))
            throw new ArgumentException(invalid);
        CertificatePin? pin = fields.TryGetValue("pin", out var encoded) ? CertificatePin.Parse(encoded) : null;
        return new(server, code, pin);
    }

    public override string ToString() => "Commandem pairing link (code protected)";
}
