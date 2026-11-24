using System.Net;
using System.Net.Security;
using System.Security.Cryptography;
using System.Security.Cryptography.X509Certificates;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

// NOT YET RUN: written on a Mac with no .NET SDK. First run is on Windows.
public sealed class TransportSecurityTests
{
    // A throwaway self-signed P-256 certificate (no private key kept). Its pin
    // was computed independently of this code:
    //   openssl x509 -in c.pem -pubkey -noout | openssl pkey -pubin -outform der
    //     | openssl dgst -sha256 -binary | base64
    private const string FixturePem = """
        -----BEGIN CERTIFICATE-----
        MIIBeDCCAR6gAwIBAgIUdDEE99uNfUyKSwsQ6Hq8OaCPavMwCgYIKoZIzj0EAwIw
        ITEfMB0GA1UEAwwWY29tbWFuZGVtLXRlc3QtZml4dHVyZTAgFw0yNjExMjQyMTI2
        NTNaGA8yMTI2MTAzMTIxMjY1M1owITEfMB0GA1UEAwwWY29tbWFuZGVtLXRlc3Qt
        Zml4dHVyZTBZMBMGByqGSM49AgEGCCqGSM49AwEHA0IABCdhttbtDE792+i4sdlQ
        qju4RTcGy8KkiZ0fx1HMSwkFAZ3vJDdbI4FB87E/NKu1Uem3KnvC86G5asoOX/En
        7p6jMjAwMB0GA1UdDgQWBBTsX/hMuaPyo+Zb81vOPMfoZdISqDAPBgNVHRMBAf8E
        BTADAQH/MAoGCCqGSM49BAMCA0gAMEUCIA1hQ81P7uI64/o+xTli+47gK1UivMba
        6jw3ITymrJugAiEAtfC3ln1kE68MYrRAIcY42HaVKSRJpFtUWKjhj/skNnI=
        -----END CERTIFICATE-----
        """;
    private const string FixturePin = "sha256/4d+n1u2JMcmL+WRj4vQM+pP+WqGscm8gPEnH6ZeKTWM=";
    private const SslPolicyErrors SelfSigned = SslPolicyErrors.RemoteCertificateChainErrors | SslPolicyErrors.RemoteCertificateNameMismatch;

    [Fact]
    public void ThePinIsTheSha256OfTheCertificatesSubjectPublicKeyInfo()
    {
        using var certificate = X509Certificate2.CreateFromPem(FixturePem);
        Assert.Equal(FixturePin, CertificatePin.FromCertificate(certificate).Value);
        Assert.True(CertificatePin.Parse(FixturePin).Matches(certificate));
    }

    [Theory]
    [InlineData("sha256/4d+n1u2JMcmL+WRj4vQM+pP+WqGscm8gPEnH6ZeKTWM=")]
    [InlineData("pin=sha256/4d+n1u2JMcmL+WRj4vQM+pP+WqGscm8gPEnH6ZeKTWM=")]
    [InlineData("  sha256/4d+n1u2JMcmL+WRj4vQM+pP+WqGscm8gPEnH6ZeKTWM=  ")]
    [InlineData("sha256/4d+n1u2JMcmL+WRj4vQM+pP+WqGscm8gPEnH6ZeKTWM")]
    [InlineData("sha256/4d-n1u2JMcmL-WRj4vQM-pP-WqGscm8gPEnH6ZeKTWM")]
    public void EveryAcceptedSpellingIsTheSamePin(string text)
    {
        var pin = CertificatePin.Parse(text);
        Assert.Equal(FixturePin, pin.Value);
        Assert.Equal(FixturePin, pin.ToString());
        Assert.Equal(CertificatePin.Parse(FixturePin), pin);
    }

    [Theory]
    [InlineData("")]
    [InlineData("   ")]
    [InlineData("4d+n1u2JMcmL+WRj4vQM+pP+WqGscm8gPEnH6ZeKTWM=")]
    [InlineData("SHA256/4d+n1u2JMcmL+WRj4vQM+pP+WqGscm8gPEnH6ZeKTWM=")]
    [InlineData("sha1/4d+n1u2JMcmL+WRj4vQM+pP+WqGscm8gPEnH6ZeKTWM=")]
    [InlineData("sha256/")]
    [InlineData("sha256/4d+n1u2JMcmL+WRj4vQM+pP+WqGscm8gPEnH6ZeKTW")]
    [InlineData("sha256/4d+n1u2JMcmL+WRj4vQM+pP+WqGscm8gPEnH6ZeKTWMAAAA")]
    [InlineData("sha256/4d+n1u2JMcmL+WRj4vQM+pP+WqGscm8gPEnH6ZeKT!M=")]
    [InlineData("sha256/4d+n1u2JMcmL+WRj4vQM +pP+WqGscm8gPEnH6ZeKTWM=")]
    public void AMalformedPinIsRefused(string text) =>
        Assert.Throws<ArgumentException>(() => CertificatePin.Parse(text));

    [Fact]
    public void APinnedConnectionTrustsExactlyTheKeyItNames()
    {
        using var mac = X509Certificate2.CreateFromPem(FixturePem);
        using var other = SelfSignedCertificate();
        var pin = CertificatePin.Parse(FixturePin);

        // The Mac's certificate is self-signed: chain and name errors are expected.
        Assert.True(TransportPolicy.IsTrustedCertificate(pin, mac, SelfSigned));
        Assert.True(TransportPolicy.IsTrustedCertificate(pin, mac, SslPolicyErrors.None));
        // A different key is refused, even when the system would accept it.
        Assert.False(TransportPolicy.IsTrustedCertificate(pin, other, SslPolicyErrors.None));
        Assert.False(TransportPolicy.IsTrustedCertificate(pin, other, SelfSigned));
        Assert.False(TransportPolicy.IsTrustedCertificate(pin, null, SslPolicyErrors.None));
        Assert.False(TransportPolicy.IsTrustedCertificate(pin, null, SslPolicyErrors.RemoteCertificateNotAvailable));
    }

    [Fact]
    public void AnUnpinnedConnectionKeepsOrdinarySystemTrust()
    {
        using var certificate = X509Certificate2.CreateFromPem(FixturePem);
        Assert.True(TransportPolicy.IsTrustedCertificate(null, certificate, SslPolicyErrors.None));
        Assert.False(TransportPolicy.IsTrustedCertificate(null, certificate, SelfSigned));
        Assert.False(TransportPolicy.IsTrustedCertificate(null, certificate, SslPolicyErrors.RemoteCertificateNameMismatch));
        Assert.False(TransportPolicy.IsTrustedCertificate(null, null, SslPolicyErrors.RemoteCertificateNotAvailable));
    }

    [Fact]
    public void TheProductionHandlerInstallsThePinCheckAndNeverFollowsRedirects()
    {
        using var certificate = X509Certificate2.CreateFromPem(FixturePem);
        using var other = SelfSignedCertificate();
        using var pinned = TransportPolicy.CreateHandler(CertificatePin.Parse(FixturePin));
        using var request = new HttpRequestMessage(HttpMethod.Get, "https://example.invalid/");
        Assert.NotNull(pinned.ServerCertificateCustomValidationCallback);
        Assert.True(pinned.ServerCertificateCustomValidationCallback!(request, certificate, null, SelfSigned));
        Assert.False(pinned.ServerCertificateCustomValidationCallback(request, other, null, SslPolicyErrors.None));
        Assert.False(pinned.AllowAutoRedirect);
        Assert.False(pinned.UseCookies);
        Assert.False(pinned.UseDefaultCredentials);

        using var unpinned = TransportPolicy.CreateHandler(null);
        Assert.Null(unpinned.ServerCertificateCustomValidationCallback);
        Assert.False(unpinned.AllowAutoRedirect);
        Assert.False(unpinned.UseCookies);
    }

    [Theory]
    [InlineData("http://localhost:7375/", true)]
    [InlineData("http://127.0.0.1:7375/", true)]
    [InlineData("http://127.8.9.10/", true)]
    [InlineData("http://[::1]:7375/", true)]
    [InlineData("http://100.64.0.0/", true)]
    [InlineData("http://100.100.100.100:7375/", true)]
    [InlineData("http://100.127.255.255/", true)]
    [InlineData("http://[fd7a:115c:a1e0:ab12::1]:7375/", true)]
    [InlineData("http://mac.tailnet.ts.net:7375/", true)]
    [InlineData("http://100.63.255.255/", false)]
    [InlineData("http://100.128.0.0/", false)]
    [InlineData("http://192.168.0.10/", false)]
    [InlineData("http://10.1.2.3/", false)]
    [InlineData("http://172.16.0.1/", false)]
    [InlineData("http://169.254.1.1/", false)]
    [InlineData("http://8.8.8.8/", false)]
    [InlineData("http://[fd7a:115c:a1e1::1]/", false)]
    [InlineData("http://[fe80::1]/", false)]
    [InlineData("http://example.com/", false)]
    [InlineData("http://ts.net/", false)]
    [InlineData("http://evil-ts.net/", false)]
    [InlineData("http://mac.ts.net.example.com/", false)]
    [InlineData("http://localhost.example.com/", false)]
    [InlineData("http://my-mac.local:7375/", false)]
    public void PlainHttpIsLimitedToLoopbackAndTailscale(string server, bool allowed) =>
        Assert.Equal(allowed, TransportPolicy.IsPlainHttpHost(new Uri(server)));

    [Theory]
    [InlineData("100.64.0.1", true)]
    [InlineData("::ffff:100.64.0.1", true)]
    [InlineData("fd7a:115c:a1e0::53", true)]
    [InlineData("::ffff:192.168.0.1", false)]
    [InlineData("101.64.0.1", false)]
    public void TailscaleRangesAreExact(string address, bool expected) =>
        Assert.Equal(expected, TransportPolicy.IsTailscaleAddress(IPAddress.Parse(address)));

    [Fact]
    public void APairingLinkYieldsItsAddressCodeAndPin()
    {
        var pinned = PairingPayload.Parse("commandem://pair?u=https://100.101.102.103:7375&c=001234567&pin=sha256/4d+n1u2JMcmL+WRj4vQM+pP+WqGscm8gPEnH6ZeKTWM=");
        Assert.Equal("https://100.101.102.103:7375", pinned.Server);
        Assert.Equal("001234567", pinned.Code);
        Assert.Equal(FixturePin, pinned.Pin!.Value);
        Assert.DoesNotContain("001234567", pinned.ToString());

        // The form older Macs print: no pin. It still pairs, unpinned.
        var legacy = PairingPayload.Parse("  commandem://pair?u=http://mac.tailnet.ts.net:7375&c=123456789  ");
        Assert.Equal("http://mac.tailnet.ts.net:7375", legacy.Server);
        Assert.Equal("123456789", legacy.Code);
        Assert.Null(legacy.Pin);

        var encoded = PairingPayload.Parse("commandem://pair?c=123456789&future=1&pin=sha256%2F4d%2Bn1u2JMcmL%2BWRj4vQM%2BpP%2BWqGscm8gPEnH6ZeKTWM%3D&u=https%3A%2F%2Fmac.tailnet.ts.net%3A7375");
        Assert.Equal("https://mac.tailnet.ts.net:7375", encoded.Server);
        Assert.Equal(FixturePin, encoded.Pin!.Value);
    }

    [Theory]
    [InlineData("")]
    [InlineData("https://mac.tailnet.ts.net:7375")]
    [InlineData("commandem://other?u=https://a.invalid&c=1")]
    [InlineData("commandem://pair?u=https://a.invalid")]
    [InlineData("commandem://pair?c=123456789")]
    [InlineData("commandem://pair?u=&c=123456789")]
    [InlineData("commandem://pair?u=https://a.invalid&c=1&c=2")]
    [InlineData("commandem://pair?u=https://a.invalid&c=1#x")]
    // A link that names a pin it cannot carry must not pair without one.
    [InlineData("commandem://pair?u=https://a.invalid&c=1&pin=")]
    [InlineData("commandem://pair?u=https://a.invalid&c=1&pin=sha256/short")]
    [InlineData("commandem://pair?u=https://a.invalid&c=1&pin=sha1/4d+n1u2JMcmL+WRj4vQM+pP+WqGscm8gPEnH6ZeKTWM=")]
    public void AMalformedPairingLinkIsRefused(string text) =>
        Assert.Throws<ArgumentException>(() => PairingPayload.Parse(text));

    [Fact]
    public void OnlyACommandemLinkIsTreatedAsAPairingLink()
    {
        Assert.True(PairingPayload.LooksLikePayload(" commandem://pair?u=x&c=1"));
        Assert.True(PairingPayload.LooksLikePayload("COMMANDEM://pair"));
        Assert.False(PairingPayload.LooksLikePayload("https://mac.tailnet.ts.net:7375"));
        Assert.False(PairingPayload.LooksLikePayload(null));
    }

    private static X509Certificate2 SelfSignedCertificate()
    {
        using var key = ECDsa.Create(ECCurve.NamedCurves.nistP256);
        var request = new CertificateRequest("CN=commandem-other-fixture", key, HashAlgorithmName.SHA256);
        return request.CreateSelfSigned(DateTimeOffset.UtcNow.AddDays(-1), DateTimeOffset.UtcNow.AddDays(1));
    }
}
