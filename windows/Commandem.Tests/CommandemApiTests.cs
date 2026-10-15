using System.Net;
using System.Text;
using System.Text.Json;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

public sealed class CommandemApiTests
{
    private const string Token = "test-device-token-not-a-real-credential";

    [Fact]
    public async Task ReadsStatusAndInboxWithBearerAndWithoutTokenInUrl()
    {
        var observed = new List<(string Method, string Url, string? Auth, string Accept)>();
        using var http = new HttpClient(new Handler(request =>
        {
            observed.Add((request.Method.Method, request.RequestUri!.AbsoluteUri,
                request.Headers.Authorization?.ToString(), request.Headers.Accept.ToString()));
            return Json(request.RequestUri.AbsolutePath.EndsWith("/status")
                ? "{\"attention\":[],\"active\":[],\"idle\":[]}"
                : "{\"items\":[],\"total\":0,\"by_kind\":{}}");
        }));
        var api = new ReadFacade(new CommandemTransport(http, new Connection("https://example.invalid/prefix", Token)));
        await api.GetStatusAsync();
        await api.GetInboxAsync();

        Assert.Equal(2, observed.Count);
        Assert.Equal("https://example.invalid/prefix/api/status", observed[0].Url);
        Assert.Equal("https://example.invalid/prefix/api/inbox", observed[1].Url);
        Assert.All(observed, item =>
        {
            Assert.Equal("GET", item.Method);
            Assert.Equal("Bearer " + Token, item.Auth);
            Assert.Contains("application/json", item.Accept);
            Assert.DoesNotContain(Token, item.Url);
        });
    }

    [Fact]
    public async Task ForbiddenPreservesTheServersDeviceScopeReason()
    {
        const string reason = "device token is read-scoped; this action requires write scope";
        using var http = new HttpClient(new Handler(_ => Json("{\"error\":\"" + reason + "\"}", HttpStatusCode.Forbidden)));
        var error = await Assert.ThrowsAsync<ApiException>(() => Api(http).GetStatusAsync());
        Assert.Equal(HttpStatusCode.Forbidden, error.Status);
        Assert.Equal(reason, error.Message);
    }

    [Fact]
    public async Task ForbiddenRedactsAnEchoedBearer()
    {
        using var http = new HttpClient(new Handler(_ => Json("{\"error\":\"refused " + Token + "\"}", HttpStatusCode.Forbidden)));
        var error = await Assert.ThrowsAsync<ApiException>(() => Api(http).GetStatusAsync());
        Assert.Equal("refused [redacted]", error.Message);
        Assert.DoesNotContain(Token, error.ToString());
    }

    [Fact]
    public async Task ServerErrorDetailsAreBounded()
    {
        using var http = new HttpClient(new Handler(_ => Json("{\"error\":\"" + new string('x', 4096) + "\"}", HttpStatusCode.Forbidden)));
        var error = await Assert.ThrowsAsync<ApiException>(() => Api(http).GetStatusAsync());
        Assert.Equal(2048, error.Message.Length);
    }

    [Fact]
    public async Task NonJsonErrorBecomesSafeHttpReason()
    {
        using var http = new HttpClient(new Handler(_ => Json("<html>" + Token + "</html>", HttpStatusCode.ServiceUnavailable)));
        var error = await Assert.ThrowsAsync<ApiException>(() => Api(http).GetStatusAsync());
        Assert.Equal(HttpStatusCode.ServiceUnavailable, error.Status);
        Assert.Contains("503", error.Message);
        Assert.DoesNotContain(Token, error.Message);
    }

    [Theory]
    [InlineData("[]")]
    [InlineData("null")]
    [InlineData("\"error as a JSON scalar\"")]
    [InlineData("{\"error\":{\"nested\":true}}")]
    public async Task UnexpectedErrorShapeStillPreservesHttpStatus(string body)
    {
        using var http = new HttpClient(new Handler(_ => Json(body, HttpStatusCode.Forbidden)));
        var error = await Assert.ThrowsAsync<ApiException>(() => Api(http).GetStatusAsync());
        Assert.Equal(HttpStatusCode.Forbidden, error.Status);
        Assert.Equal("The server refused this request (HTTP 403).", error.Message);
    }

    [Theory]
    [InlineData("not JSON")]
    [InlineData("null")]
    [InlineData("[]")]
    [InlineData("\"unexpected string\"")]
    [InlineData("1")]
    [InlineData("true")]
    public async Task InvalidSuccessPayloadIsRefused(string body)
    {
        using var http = new HttpClient(new Handler(_ => Json(body)));
        await Assert.ThrowsAsync<InvalidDataException>(() => Api(http).GetStatusAsync());
    }

    [Theory]
    [InlineData("../api/status")]
    [InlineData("https://other.invalid/api/status")]
    [InlineData("//other.invalid/api/status")]
    [InlineData("/api/status")]
    [InlineData("api/status?token=other")]
    [InlineData("api/approve")]
    public async Task InvalidRoutesAreRefusedBeforeAnyRequestCanCarryTheBearer(string route)
    {
        int requests = 0;
        using var http = new HttpClient(new Handler(_ =>
        {
            requests++;
            return Json("{}");
        }));
        var transport = new CommandemTransport(http, new Connection("https://example.invalid", Token));
        await Assert.ThrowsAsync<ArgumentException>(() => transport.GetAsync<JsonElement>(route));
        Assert.Equal(0, requests);
    }

    [Fact]
    public async Task DeclaredOversizedResponseIsRefused()
    {
        using var http = new HttpClient(new Handler(_ =>
        {
            var response = Json("{}");
            response.Content.Headers.ContentLength = CommandemTransport.MaxResponseBytes + 1;
            return response;
        }));
        await Assert.ThrowsAsync<InvalidDataException>(() => Api(http).GetStatusAsync());
    }

    [Fact]
    public async Task UndeclaredOversizedStreamIsRefused()
    {
        using var http = new HttpClient(new Handler(_ => new HttpResponseMessage(HttpStatusCode.OK)
        {
            Content = new StreamContent(new NonSeekableStream(new byte[CommandemTransport.MaxResponseBytes + 1]))
        }));
        await Assert.ThrowsAsync<InvalidDataException>(() => Api(http).GetStatusAsync());
    }

    [Fact]
    public async Task CancellationReachesTheHttpTransport()
    {
        using var cancellation = new CancellationTokenSource();
        cancellation.Cancel();
        using var http = new HttpClient(new Handler(_ => throw new InvalidOperationException("Cancelled request should not complete.")));
        await Assert.ThrowsAnyAsync<OperationCanceledException>(() => Api(http).GetStatusAsync(cancellation.Token));
    }

    [Fact]
    public async Task DeadlineAlsoCancelsAResponseBodyStalledAfterHeaders()
    {
        using var watchdog = new CancellationTokenSource(TimeSpan.FromSeconds(15));
        var stream = new StalledStream();
        using var http = new HttpClient(new Handler(_ => new HttpResponseMessage(HttpStatusCode.OK)
        {
            Content = new StreamContent(stream)
        }));
        var api = new ReadFacade(new CommandemTransport(http, new Connection("https://example.invalid", Token), TimeSpan.FromSeconds(1)));
        await Assert.ThrowsAnyAsync<OperationCanceledException>(() => api.GetStatusAsync(watchdog.Token));
        Assert.True(stream.ReadStarted);
        Assert.False(watchdog.IsCancellationRequested);
    }

    // A test facade selects the two public GET routes without defining wire DTOs.
    // These security tests run even before generated contract types are available.
    private sealed class ReadFacade(CommandemTransport transport)
    {
        public Task<JsonElement> GetStatusAsync(CancellationToken cancellation = default) =>
            transport.GetAsync<JsonElement>("api/status", cancellation);
        public Task<JsonElement> GetInboxAsync(CancellationToken cancellation = default) =>
            transport.GetAsync<JsonElement>("api/inbox", cancellation);
    }

    private static ReadFacade Api(HttpClient http) => new(new CommandemTransport(http, new Connection("https://example.invalid", Token)));
    private static HttpResponseMessage Json(string body, HttpStatusCode status = HttpStatusCode.OK) =>
        new(status) { Content = new StringContent(body, Encoding.UTF8, "application/json") };

    private sealed class Handler(Func<HttpRequestMessage, HttpResponseMessage> respond) : HttpMessageHandler
    {
        protected override Task<HttpResponseMessage> SendAsync(HttpRequestMessage request, CancellationToken cancellationToken)
        {
            cancellationToken.ThrowIfCancellationRequested();
            return Task.FromResult(respond(request));
        }
    }

    private sealed class NonSeekableStream(byte[] bytes) : MemoryStream(bytes)
    {
        public override bool CanSeek => false;
    }

    private sealed class StalledStream : MemoryStream
    {
        public bool ReadStarted { get; private set; }
        public override bool CanSeek => false;
        public override async ValueTask<int> ReadAsync(Memory<byte> buffer, CancellationToken cancellationToken = default)
        {
            ReadStarted = true;
            await Task.Delay(Timeout.InfiniteTimeSpan, cancellationToken);
            return 0;
        }
    }
}
