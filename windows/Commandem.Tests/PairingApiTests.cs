using System.Net;
using System.Text;
using System.Text.Json;
using System.Text.Json.Nodes;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

public sealed class PairingApiTests
{
    private const string Code = "001234567";
    private const string Token = "test-new-bearer-not-real";
    private const string Valid = "{\"token\":\"test-new-bearer-not-real\",\"name\":\"Fixture Windows device\",\"scope\":\"read\",\"allow_dispatch\":false}";

    [Fact]
    public async Task ExchangeIsCredentialFreeAndPreservesCodeAndGeneratedFields()
    {
        int requests = 0;
        using var api = new PairingApi(new Handler(async (request, cancellation) =>
        {
            requests++;
            Assert.Equal(HttpMethod.Post, request.Method);
            Assert.Equal("https://fixture.invalid/gateway/api/pair", request.RequestUri!.AbsoluteUri);
            Assert.Null(request.Headers.Authorization);
            Assert.False(request.Headers.Contains("Cookie"));
            Assert.Contains("application/json", request.Headers.Accept.ToString());
            Assert.Equal("application/json", request.Content!.Headers.ContentType!.MediaType);
            using var body = JsonDocument.Parse(await request.Content.ReadAsByteArrayAsync(cancellation));
            Assert.Equal(2, body.RootElement.EnumerateObject().Count());
            Assert.Equal(Code, body.RootElement.GetProperty("code").GetString());
            Assert.Equal("Fixture Windows device", body.RootElement.GetProperty("name").GetString());
            return Json(Valid);
        }));
        var result = await api.PairAsync("https://fixture.invalid/gateway", " " + Code + " ", " Fixture Windows device ", false);
        Assert.Equal(1, requests);
        Assert.Equal(Token, result.Connection.Token);
        Assert.Equal("https://fixture.invalid/gateway/", result.Connection.Server.AbsoluteUri);
        Assert.Equal("Fixture Windows device", result.DeviceName);
        Assert.Equal("read", result.Scope);
        Assert.False(result.AllowDispatch);
        Assert.DoesNotContain(Token, result.ToString());
        Assert.DoesNotContain(Code, result.ToString());
        Assert.DoesNotContain(Token, result.Connection.ToString());
    }

    [Fact]
    public async Task OpaqueTokenUnknownScopeAndAdditionalFieldsRemainMetadata()
    {
        using var api = Reply("{\"token\":\"opaque-not64hex\",\"name\":\"Device\",\"scope\":\"future-scope\",\"allow_dispatch\":false,\"future\":{\"enabled\":true}}");
        var result = await Pair(api);
        Assert.Equal("opaque-not64hex", result.Connection.Token);
        Assert.Equal("future-scope", result.Scope);
        Assert.False(result.AllowDispatch);
    }

    [Fact]
    public async Task ReturnedMetadataCannotEchoCodeOrIssuedBearerIntoPublicState()
    {
        var document = JsonNode.Parse(Valid)!;
        document["name"] = "Fixture " + Token + " " + Code;
        document["scope"] = "future " + Code + " " + Token;
        using var api = Reply(document.ToJsonString());
        var result = await Pair(api);
        Assert.DoesNotContain(Token, result.DeviceName);
        Assert.DoesNotContain(Code, result.DeviceName);
        Assert.DoesNotContain(Token, result.Scope);
        Assert.DoesNotContain(Code, result.Scope);
        Assert.Equal(Token, result.Connection.Token);
    }

    [Theory]
    [InlineData("token")]
    [InlineData("name")]
    [InlineData("scope")]
    [InlineData("allow_dispatch")]
    public async Task MissingRequiredPairMemberCannotBecomeAConfiguredDefault(string property)
    {
        var document = JsonNode.Parse(Valid)!;
        document.AsObject().Remove(property);
        using var api = Reply(document.ToJsonString());
        await Assert.ThrowsAsync<InvalidDataException>(() => Pair(api));
    }

    [Theory]
    [InlineData("{}")]
    [InlineData("null")]
    [InlineData("[]")]
    [InlineData("\"scalar\"")]
    [InlineData("not JSON")]
    [InlineData("{\"token\":null,\"name\":\"D\",\"scope\":\"read\",\"allow_dispatch\":false}")]
    [InlineData("{\"token\":12,\"name\":\"D\",\"scope\":\"read\",\"allow_dispatch\":false}")]
    [InlineData("{\"token\":\"token\",\"name\":null,\"scope\":\"read\",\"allow_dispatch\":false}")]
    [InlineData("{\"token\":\"token\",\"name\":\"D\",\"scope\":null,\"allow_dispatch\":false}")]
    [InlineData("{\"token\":\"token\",\"name\":\"D\",\"scope\":\"read\",\"allow_dispatch\":\"false\"}")]
    [InlineData("{\"token\":\"token\",\"name\":\"D\",\"scope\":\"read\",\"allow_dispatch\":null}")]
    public async Task MalformedSuccessDoesNotExposeCodeOrCredential(string payload)
    {
        using var api = Reply(payload);
        var error = await Assert.ThrowsAsync<InvalidDataException>(() => Pair(api));
        Assert.DoesNotContain(Token, error.ToString());
        Assert.DoesNotContain(Code, error.ToString());
        Assert.Contains("may have been consumed", error.Message);
    }

    [Theory]
    [InlineData("")]
    [InlineData(" ")]
    [InlineData("one two")]
    [InlineData("one\r\ntwo")]
    public async Task InvalidReturnedBearerIsRefused(string token)
    {
        var document = JsonNode.Parse(Valid)!;
        document["token"] = token;
        using var api = Reply(document.ToJsonString());
        await Assert.ThrowsAsync<InvalidDataException>(() => Pair(api));
    }

    [Fact]
    public async Task OversizedReturnedBearerIsRefused()
    {
        var document = JsonNode.Parse(Valid)!;
        document["token"] = new string('x', 4097);
        using var api = Reply(document.ToJsonString());
        await Assert.ThrowsAsync<InvalidDataException>(() => Pair(api));
    }

    [Theory]
    [InlineData("https://user:password@fixture.invalid")]
    [InlineData("https://fixture.invalid/?token=secret")]
    [InlineData("https://fixture.invalid/#secret")]
    [InlineData("http://fixture.invalid")]
    [InlineData("file:///settings")]
    [InlineData("/relative")]
    public async Task UnsafeAddressIsRefusedBeforeAnyExchange(string address)
    {
        int requests = 0;
        using var api = new PairingApi(new Handler((_, _) => { requests++; return Task.FromResult(Json(Valid)); }));
        await Assert.ThrowsAsync<ArgumentException>(() => api.PairAsync(address, Code, "Device", false));
        Assert.Equal(0, requests);
    }

    [Fact]
    public async Task ExplicitHttpConsentIsRetained()
    {
        using var api = Reply(Valid);
        var result = await api.PairAsync("http://100.101.102.103:7375", Code, "Device", true);
        Assert.True(result.Connection.AllowHttp);
    }

    [Theory]
    [InlineData("http://fixture.invalid")]
    [InlineData("http://192.168.1.20:7375")]
    public async Task HttpConsentCannotSendAPairingCodeBeyondTailscaleOrLoopback(string address)
    {
        int requests = 0;
        using var api = new PairingApi(new Handler((_, _) => { requests++; return Task.FromResult(Json(Valid)); }));
        var error = await Assert.ThrowsAsync<ArgumentException>(() => api.PairAsync(address, Code, "Device", true));
        Assert.Equal(TransportPolicy.PlainHttpRefusal, error.Message);
        Assert.Equal(0, requests);
    }

    private static readonly CertificatePin Pin = CertificatePin.Parse("sha256/4d+n1u2JMcmL+WRj4vQM+pP+WqGscm8gPEnH6ZeKTWM=");

    [Fact]
    public async Task APinFromThePairingLinkStaysWithTheNewConnection()
    {
        using var api = Reply(Valid);
        var result = await api.PairAsync("https://fixture.invalid", Code, "Device", false, Pin);
        Assert.Equal(Pin, result.Connection.Pin);
        Assert.Null((await Reply(Valid).PairAsync("https://fixture.invalid", Code, "Device", false)).Connection.Pin);
    }

    [Fact]
    public async Task APinOverPlainHttpIsRefusedBeforeAnyExchange()
    {
        int requests = 0;
        using var api = new PairingApi(new Handler((_, _) => { requests++; return Task.FromResult(Json(Valid)); }));
        await Assert.ThrowsAsync<ArgumentException>(() => api.PairAsync("http://127.0.0.1:7375", Code, "Device", true, Pin));
        Assert.Equal(0, requests);
    }

    [Fact]
    public async Task APairingClientThatCannotCheckAPinRefusesAPinnedRequest()
    {
        IPairingApi legacy = new UnpinnedOnly();
        Assert.NotNull(await legacy.PairAsync("https://fixture.invalid", Code, "Device", false, null));
        await Assert.ThrowsAsync<NotSupportedException>(() => legacy.PairAsync("https://fixture.invalid", Code, "Device", false, Pin));
    }

    private sealed class UnpinnedOnly : IPairingApi
    {
        public Task<PairingResult> PairAsync(string server, string code, string deviceName, bool allowHttp, CancellationToken cancellation = default) =>
            Task.FromResult(new PairingResult(new Connection(server, Token, allowHttp), deviceName, "read", false));
    }

    [Theory]
    [InlineData(400)]
    [InlineData(403)]
    [InlineData(429)]
    [InlineData(500)]
    [InlineData(302)]
    public async Task RejectionHasOneAttemptAndNoEchoedSecrets(int status)
    {
        int requests = 0;
        using var api = new PairingApi(new Handler((_, _) =>
        {
            requests++;
            var response = Json("{\"error\":\"" + Code + " " + Token + " test-old-bearer-not-real\"}", (HttpStatusCode)status);
            response.Headers.Location = new Uri("https://other.invalid/pair");
            return Task.FromResult(response);
        }));
        var error = await Assert.ThrowsAsync<ApiException>(() => Pair(api));
        Assert.Equal((HttpStatusCode)status, error.Status);
        Assert.Equal(1, requests);
        Assert.DoesNotContain(Code, error.ToString());
        Assert.DoesNotContain(Token, error.ToString());
        Assert.DoesNotContain("test-old-bearer-not-real", error.ToString());
    }

    [Fact]
    public async Task NetworkFailureIsUncertainSanitizedAndNeverRetried()
    {
        int requests = 0;
        using var api = new PairingApi(new Handler((_, _) =>
        {
            requests++;
            throw new HttpRequestException(Code + Token);
        }));
        var error = await Assert.ThrowsAsync<HttpRequestException>(() => Pair(api));
        Assert.Equal(1, requests);
        Assert.Contains("may have been consumed", error.Message);
        Assert.DoesNotContain(Code, error.ToString());
        Assert.DoesNotContain(Token, error.ToString());
        Assert.Null(error.InnerException);
    }

    [Fact]
    public async Task PreCancelledExchangeNeverSends()
    {
        using var cancellation = new CancellationTokenSource();
        cancellation.Cancel();
        int requests = 0;
        using var api = new PairingApi(new Handler((_, _) => { requests++; return Task.FromResult(Json(Valid)); }));
        await Assert.ThrowsAnyAsync<OperationCanceledException>(() => Pair(api, cancellation.Token));
        Assert.Equal(0, requests);
    }

    [Fact]
    public async Task CancellationReachesBodyAfterHeadersWithoutRetry()
    {
        var stream = new StalledStream();
        using var cancellation = new CancellationTokenSource(TimeSpan.FromSeconds(15));
        int requests = 0;
        using var api = new PairingApi(new Handler((_, _) =>
        {
            requests++;
            return Task.FromResult(new HttpResponseMessage(HttpStatusCode.OK) { Content = new StreamContent(stream) });
        }));
        var task = Pair(api, cancellation.Token);
        await stream.Started.Task.WaitAsync(TimeSpan.FromSeconds(10));
        cancellation.Cancel();
        await Assert.ThrowsAnyAsync<OperationCanceledException>(() => task);
        Assert.Equal(1, requests);
        Assert.True(stream.Disposed);
    }

    [Fact]
    public async Task WholeOperationDeadlineCancelsStalledBodyWithoutRetry()
    {
        var stream = new StalledStream();
        using var watchdog = new CancellationTokenSource(TimeSpan.FromSeconds(15));
        int requests = 0;
        using var api = new PairingApi(new Handler((_, _) =>
        {
            requests++;
            return Task.FromResult(new HttpResponseMessage(HttpStatusCode.OK) { Content = new StreamContent(stream) });
        }), TimeSpan.FromSeconds(1));
        var error = await Assert.ThrowsAnyAsync<OperationCanceledException>(() => Pair(api, watchdog.Token));
        Assert.True(stream.Started.Task.IsCompleted);
        Assert.True(stream.Disposed);
        Assert.False(watchdog.IsCancellationRequested);
        Assert.Contains("timed out", error.Message);
        Assert.Equal(1, requests);
    }

    [Fact]
    public async Task OversizedBodyIsRefusedBeforeDecode()
    {
        using var api = new PairingApi(new Handler((_, _) =>
        {
            var response = Json(Valid);
            response.Content.Headers.ContentLength = CommandemTransport.MaxResponseBytes + 1;
            return Task.FromResult(response);
        }));
        var error = await Assert.ThrowsAsync<InvalidDataException>(() => Pair(api));
        Assert.Contains("may have been consumed", error.Message);
        Assert.Contains("no request was retried", error.Message);
    }

    private static Task<PairingResult> Pair(PairingApi api, CancellationToken cancellation = default) =>
        api.PairAsync("https://fixture.invalid/gateway", Code, "Fixture Windows device", false, cancellation);
    private static PairingApi Reply(string body) => new(new Handler((_, _) => Task.FromResult(Json(body))));
    private static HttpResponseMessage Json(string body, HttpStatusCode status = HttpStatusCode.OK) =>
        new(status) { Content = new StringContent(body, Encoding.UTF8, "application/json") };

    private sealed class Handler(Func<HttpRequestMessage, CancellationToken, Task<HttpResponseMessage>> send) : HttpMessageHandler
    {
        protected override Task<HttpResponseMessage> SendAsync(HttpRequestMessage request, CancellationToken cancellationToken) => send(request, cancellationToken);
    }
    private sealed class StalledStream : MemoryStream
    {
        public TaskCompletionSource Started { get; } = new(TaskCreationOptions.RunContinuationsAsynchronously);
        public bool Disposed { get; private set; }
        public override bool CanSeek => false;
        public override async ValueTask<int> ReadAsync(Memory<byte> buffer, CancellationToken cancellationToken = default)
        {
            Started.TrySetResult();
            await Task.Delay(Timeout.InfiniteTimeSpan, cancellationToken);
            return 0;
        }
        protected override void Dispose(bool disposing) { Disposed = true; base.Dispose(disposing); }
    }
}
