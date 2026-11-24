using System.Net;
using System.Net.Http.Headers;
using System.Text.Json;
using Commandem.Contract;

namespace Commandem.Windows.Client;

public interface IPairingApi
{
    Task<PairingResult> PairAsync(string server, string code, string deviceName, bool allowHttp, CancellationToken cancellation = default);

    // Pinned pairing. An implementation that cannot enforce a pin refuses a
    // pinned request instead of pairing without the check.
    Task<PairingResult> PairAsync(string server, string code, string deviceName, bool allowHttp, CertificatePin? pin, CancellationToken cancellation = default) =>
        pin is null ? PairAsync(server, code, deviceName, allowHttp, cancellation)
            : throw new NotSupportedException("This pairing client cannot verify a certificate pin.");
}

// Local connection state, not a wire record. Never synthesize diagnostics from
// the generated PairResponse record: its default ToString includes the bearer.
public sealed class PairingResult(Connection connection, string deviceName, string scope, bool allowDispatch)
{
    public Connection Connection { get; } = connection;
    public string DeviceName { get; } = deviceName;
    public string Scope { get; } = scope;
    public bool AllowDispatch { get; } = allowDispatch;
    public override string ToString() => "Commandem pairing result (credential protected)";
}

// This client is deliberately independent of every authenticated connection.
// An injected handler is owned by this instance and is a fake-transport seam;
// production never forwards cookies, ambient credentials, or redirects.
public sealed class PairingApi : IPairingApi, IDisposable
{
    private readonly HttpClient http;
    private readonly bool ownsTransport;
    private readonly TimeSpan timeout;
    private static readonly Action<JsonElement> ValidateEnvelope = ContractEnvelope.RequiredMembers("Commandem.Client.Schema.pair_response.v1.json");

    public PairingApi(HttpMessageHandler? handler = null, TimeSpan? timeout = null)
    {
        this.timeout = timeout ?? TimeSpan.FromSeconds(20);
        if (this.timeout <= TimeSpan.Zero || this.timeout.TotalMilliseconds > uint.MaxValue - 1)
            throw new ArgumentOutOfRangeException(nameof(timeout));
        ownsTransport = handler is null;
        http = new HttpClient(handler ?? TransportPolicy.CreateHandler(null)) { Timeout = Timeout.InfiniteTimeSpan };
    }

    public Task<PairingResult> PairAsync(string server, string code, string deviceName, bool allowHttp, CancellationToken cancellation = default) =>
        PairAsync(server, code, deviceName, allowHttp, null, cancellation);

    public async Task<PairingResult> PairAsync(string server, string code, string deviceName, bool allowHttp, CertificatePin? pin, CancellationToken cancellation = default)
    {
        var address = Connection.NormalizeServerAddress(server, allowHttp);
        if (pin is not null && address.Scheme != "https")
            throw new ArgumentException("A certificate pin requires an HTTPS server address.");
        if (string.IsNullOrWhiteSpace(code) || code.Length > 4096)
            throw new ArgumentException("Enter the one-time code shown on your Mac.");
        if (deviceName is null || deviceName.Length > 4096)
            throw new ArgumentException("Use a device name of at most 4096 characters.");
        cancellation.ThrowIfCancellationRequested();
        using var deadline = CancellationTokenSource.CreateLinkedTokenSource(cancellation);
        deadline.CancelAfter(timeout);
        using var body = new MemoryStream();
        using (var writer = new Utf8JsonWriter(body))
        {
            writer.WriteStartObject();
            writer.WriteString("code", code.Trim());
            writer.WriteString("name", deviceName.Trim());
            writer.WriteEndObject();
        }
        // The first contact carries the one-time code, so it is pinned too. An
        // injected handler is a test seam and owns its own trust decision.
        using var pinned = pin is not null && ownsTransport
            ? new HttpClient(TransportPolicy.CreateHandler(pin)) { Timeout = Timeout.InfiniteTimeSpan } : null;
        var client = pinned ?? http;
        using var request = new HttpRequestMessage(HttpMethod.Post, new Uri(address, "api/pair"));
        request.Headers.Accept.Add(new MediaTypeWithQualityHeaderValue("application/json"));
        request.Content = new ByteArrayContent(body.ToArray());
        request.Content.Headers.ContentType = new MediaTypeHeaderValue("application/json") { CharSet = "utf-8" };
        try
        {
            // Exactly one exchange. The server consumes the code before token
            // minting, so a timeout or failed read can never justify a resend.
            using var response = await client.SendAsync(request, HttpCompletionOption.ResponseHeadersRead, deadline.Token);
            byte[] bytes = await CommandemTransport.ReadBoundedAsync(response, deadline.Token);
            if (response.StatusCode != HttpStatusCode.OK) throw Refused(response.StatusCode);
            try
            {
                using var document = JsonDocument.Parse(bytes);
                if (document.RootElement.ValueKind != JsonValueKind.Object)
                    throw new InvalidDataException("The pairing response must be an API object. The code may have been consumed; create a new code on your Mac.");
                ValidateEnvelope(document.RootElement);
                var wire = document.RootElement.Deserialize<PairResponse>()
                    ?? throw new InvalidDataException("The pairing response is empty.");
                if (wire.Name is null || wire.Scope is null)
                    throw new InvalidDataException("The pairing response is missing device metadata.");
                var connection = new Connection(address.AbsoluteUri, wire.Token, allowHttp, pin);
                // Unknown scope remains explicit metadata; only the ordinary
                // fresh health check can authorize actions on this connection.
                return new PairingResult(connection, Redact(wire.Name, wire.Token, code.Trim()), Redact(wire.Scope, wire.Token, code.Trim()), wire.AllowDispatch);
            }
            catch (Exception error) when (error is JsonException or InvalidDataException or ArgumentException)
            {
                throw new InvalidDataException("The pairing response did not match the API contract. The code may have been consumed; create a new code on your Mac.");
            }
        }
        catch (OperationCanceledException)
        {
            if (cancellation.IsCancellationRequested)
                throw new OperationCanceledException("Pairing was cancelled. The code may have been consumed; no request was retried.", cancellation);
            throw new OperationCanceledException("Pairing timed out. The code may have been consumed; no request was retried.", deadline.Token);
        }
        catch (HttpRequestException)
        {
            throw new HttpRequestException("The pairing connection failed. The code may have been consumed; no request was retried.");
        }
        catch (InvalidDataException)
        {
            throw new InvalidDataException("The pairing response could not be accepted. The code may have been consumed; no request was retried. Create a new code on your Mac.");
        }
        catch (IOException)
        {
            throw new IOException("The pairing response could not be read. The code may have been consumed; no request was retried.");
        }
    }

    private static string Redact(string value, string token, string code) =>
        value.Replace(token, "[redacted]", StringComparison.Ordinal).Replace(code, "[redacted]", StringComparison.Ordinal);

    private static ApiException Refused(HttpStatusCode status) => new(status, status switch
    {
        HttpStatusCode.BadRequest => "The server refused the pairing request. Check the code and device name on your Mac.",
        HttpStatusCode.Forbidden => "Pairing failed. Create a new one-time code on your Mac and try again.",
        HttpStatusCode.TooManyRequests => "Too many requests. Wait before creating and trying a new pairing code.",
        _ => "The server refused pairing (HTTP " + (int)status + "). The code may have been consumed; no request was retried."
    });

    public void Dispose() => http.Dispose();
}
