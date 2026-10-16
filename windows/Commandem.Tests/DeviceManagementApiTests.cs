using System.Net;
using System.Text;
using System.Text.Json;
using System.Text.Json.Nodes;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

public sealed class DeviceManagementApiTests
{
    private const string Token = "test-old-bearer-not-real";
    private const string Roster = "{\"schema_version\":1,\"devices\":[{\"name\":\"Fixture device\",\"created\":\"2026-10-16T10:00:00Z\",\"scope\":\"read\"},{\"name\":\"Other device\",\"created\":\"2026-10-15T10:00:00Z\",\"last_seen\":\"2026-10-16T09:59:00Z\",\"scope\":\"dispatch\"}]}";

    [Fact]
    public async Task RosterUsesExactBearerRouteAndGeneratedRowsWithoutHealthGate()
    {
        int requests = 0;
        using var http = Reply(request =>
        {
            requests++;
            Assert.Equal(HttpMethod.Get, request.Method);
            Assert.Equal("https://fixture.invalid/gateway/api/pair/devices", request.RequestUri!.AbsoluteUri);
            Assert.Equal("Bearer " + Token, request.Headers.Authorization!.ToString());
            Assert.Null(request.Content);
            return Json(Roster);
        });
        var roster = await Api(http).GetDevicesAsync();
        Assert.Equal(1, requests);
        Assert.Equal(1, roster.SchemaVersion);
        Assert.Equal(2, roster.Devices!.Count);
        Assert.Equal("read", roster.Devices[0].Scope);
        Assert.Null(roster.Devices[0].LastSeen);
        Assert.Equal("dispatch", roster.Devices[1].Scope);
        Assert.Equal("2026-10-16T09:59:00Z", roster.Devices[1].LastSeen);
    }

    [Theory]
    [InlineData("{\"schema_version\":1,\"devices\":[]}")]
    [InlineData("{\"schema_version\":1,\"devices\":null}")]
    [InlineData("{\"schema_version\":1,\"devices\":[{\"name\":\"D\",\"created\":\"not a date\",\"scope\":\"future\",\"future\":true}],\"future\":{}}")]
    public async Task LegalEmptyOptionalAndAdditiveRosterPayloadsRemainAvailable(string body)
    {
        using var http = Reply(_ => Json(body));
        var roster = await Api(http).GetDevicesAsync();
        Assert.Equal(1, roster.SchemaVersion);
    }

    [Theory]
    [InlineData("{}")]
    [InlineData("[]")]
    [InlineData("{\"schema_version\":1}")]
    [InlineData("{\"devices\":[]}")]
    [InlineData("{\"schema_version\":\"1\",\"devices\":[]}")]
    [InlineData("{\"schema_version\":1,\"devices\":\"bad\"}")]
    [InlineData("{\"schema_version\":1,\"devices\":[null]}")]
    [InlineData("{\"schema_version\":1,\"devices\":[{}]}")]
    [InlineData("{\"schema_version\":1,\"devices\":[{\"name\":null,\"created\":\"now\",\"scope\":\"read\"}]}")]
    [InlineData("{\"schema_version\":1,\"devices\":[{\"name\":\"D\",\"created\":\"now\",\"scope\":\"read\",\"last_seen\":null}]}")]
    public async Task MalformedRosterCannotMasqueradeAsAnEmptyRoster(string body)
    {
        using var http = Reply(_ => Json(body));
        await Assert.ThrowsAsync<InvalidDataException>(() => Api(http).GetDevicesAsync());
    }

    [Theory]
    [InlineData("name")]
    [InlineData("created")]
    [InlineData("scope")]
    public async Task RosterRowRequiredMembersAreNotGeneratedDefaults(string field)
    {
        var document = JsonNode.Parse(Roster)!;
        document["devices"]![0]!.AsObject().Remove(field);
        using var http = Reply(_ => Json(document.ToJsonString()));
        await Assert.ThrowsAsync<InvalidDataException>(() => Api(http).GetDevicesAsync());
    }

    [Fact]
    public async Task SelfRevokeHasOneFixedDeleteAndNoReadScopeHealthGate()
    {
        int requests = 0;
        using var http = Reply(request =>
        {
            requests++;
            Assert.Equal(HttpMethod.Delete, request.Method);
            Assert.Equal("https://fixture.invalid/gateway/api/pair/current", request.RequestUri!.AbsoluteUri);
            Assert.Equal("Bearer " + Token, request.Headers.Authorization!.ToString());
            Assert.Null(request.Content);
            return Json("{\"ok\":true,\"name\":\"Fixture device\",\"future\":true}");
        });
        await Api(http).RevokeCurrentAsync();
        Assert.Equal(1, requests);
    }

    [Theory]
    [InlineData("{}")]
    [InlineData("null")]
    [InlineData("[]")]
    [InlineData("not JSON")]
    [InlineData("{\"ok\":false,\"name\":\"D\"}")]
    [InlineData("{\"ok\":\"true\",\"name\":\"D\"}")]
    [InlineData("{\"ok\":true}")]
    [InlineData("{\"ok\":true,\"name\":null}")]
    [InlineData("{\"ok\":true,\"name\":\" \"}")]
    [InlineData("{\"ok\":true,\"name\":2}")]
    public async Task FalseOrMissingRevokeAcknowledgementCannotClaimSuccess(string body)
    {
        using var http = Reply(_ => Json(body));
        await Assert.ThrowsAsync<InvalidDataException>(() => Api(http).RevokeCurrentAsync());
    }

    [Theory]
    [InlineData(204)]
    [InlineData(400)]
    [InlineData(401)]
    [InlineData(403)]
    [InlineData(429)]
    [InlineData(500)]
    public async Task RevokeFailurePreservesStatusAndRedactsCredentialWithoutRetry(int status)
    {
        int requests = 0;
        using var http = Reply(_ => { requests++; return Json("{\"error\":\"refused " + Token + "\"}", (HttpStatusCode)status); });
        var error = await Assert.ThrowsAsync<ApiException>(() => Api(http).RevokeCurrentAsync());
        Assert.Equal((HttpStatusCode)status, error.Status);
        Assert.DoesNotContain(Token, error.ToString());
        Assert.Equal(1, requests);
    }

    [Fact]
    public async Task StaticTokenReasonIsPreservedForLocalForgetChoice()
    {
        const string reason = "this connection uses a static server token; remove it locally or revoke it on the Mac";
        using var http = Reply(_ => Json("{\"error\":\"" + reason + "\"}", HttpStatusCode.BadRequest));
        var error = await Assert.ThrowsAsync<ApiException>(() => Api(http).RevokeCurrentAsync());
        Assert.Equal(reason, error.Message);
    }

    [Fact]
    public async Task HealthUsesTheGeneratedAuthenticatedCapabilityPayload()
    {
        using var http = Reply(request =>
        {
            Assert.Equal("/gateway/api/health", request.RequestUri!.AbsolutePath);
            Assert.Equal("Bearer " + Token, request.Headers.Authorization!.ToString());
            return Json("{\"ok\":true,\"app\":\"commandem\",\"version\":\"fixture\",\"now\":\"2026-10-16T10:00:00Z\",\"device_scope\":\"read\",\"allow_dispatch\":false,\"claude_auth\":{\"age_days\":0,\"configured\":false,\"kind\":\"none\",\"stale\":false,\"threshold_days\":30}}");
        });
        var health = await Api(http).GetHealthAsync();
        Assert.Equal("read", health.DeviceScope);
        Assert.False(health.AllowDispatch);
    }

    [Fact]
    public async Task MissingHealthEnvelopeCannotLookLikeConfirmedPermissions()
    {
        using var http = Reply(_ => Json("{}"));
        await Assert.ThrowsAsync<InvalidDataException>(() => Api(http).GetHealthAsync());
    }

    [Fact]
    public async Task RevokeNetworkFailureIsNotAutomaticallyRetried()
    {
        int requests = 0;
        using var http = Reply(_ => { requests++; throw new HttpRequestException("Synthetic connection failure."); });
        await Assert.ThrowsAsync<HttpRequestException>(() => Api(http).RevokeCurrentAsync());
        Assert.Equal(1, requests);
    }

    [Fact]
    public async Task CancelledRevokeDoesNotSend()
    {
        using var cancellation = new CancellationTokenSource();
        cancellation.Cancel();
        int requests = 0;
        using var http = Reply(_ => { requests++; return Json("{\"ok\":true,\"name\":\"D\"}"); });
        await Assert.ThrowsAnyAsync<OperationCanceledException>(() => Api(http).RevokeCurrentAsync(cancellation.Token));
        Assert.Equal(0, requests);
    }

    [Fact]
    public async Task ReturnedRosterMetadataCannotExposeTheCurrentBearer()
    {
        var document = JsonNode.Parse(Roster)!;
        foreach (var row in document["devices"]!.AsArray())
            foreach (string field in new[] { "name", "scope", "created", "last_seen" })
                row![field] = "Synthetic " + Token;
        using var http = Reply(_ => Json(document.ToJsonString()));
        var roster = await Api(http).GetDevicesAsync();
        Assert.DoesNotContain(Token, JsonSerializer.Serialize(roster));
        Assert.All(roster.Devices!, row => Assert.DoesNotContain(Token, row.ToString()));
        Assert.Equal(2, roster.Devices!.Count);
    }

    [Fact]
    public async Task ReturnedHealthMetadataCannotExposeTheCurrentBearer()
    {
        string body = "{\"ok\":true,\"app\":\"commandem\",\"version\":\"fixture\",\"now\":\"2026-10-16T10:00:00Z\",\"device_scope\":\"read\",\"allow_dispatch\":false,\"claude_auth\":{\"age_days\":0,\"configured\":false,\"kind\":\"none\",\"stale\":false,\"threshold_days\":30}}";
        var document = JsonNode.Parse(body)!;
        foreach (string field in new[] { "app", "version", "now", "device_scope" })
            document[field] = "Synthetic " + Token;
        document["claude_auth"]!["kind"] = "Synthetic " + Token;
        using var http = Reply(_ => Json(document.ToJsonString()));
        var health = await Api(http).GetHealthAsync();
        Assert.DoesNotContain(Token, JsonSerializer.Serialize(health));
        Assert.DoesNotContain(Token, health.ToString());
        Assert.False(health.AllowDispatch);
    }

    [Theory]
    [InlineData("health")]
    [InlineData("roster")]
    [InlineData("revoke")]
    public async Task TransportExceptionsCannotEchoTheCurrentBearer(string operation)
    {
        int requests = 0;
        using var http = Reply(_ => { requests++; throw new HttpRequestException("Synthetic " + Token); });
        var error = await Assert.ThrowsAsync<HttpRequestException>(() => Request(Api(http), operation));
        Assert.DoesNotContain(Token, error.ToString());
        Assert.Null(error.InnerException);
        Assert.Equal(1, requests);
    }

    [Theory]
    [InlineData("roster")]
    [InlineData("revoke")]
    public async Task CancellationReachesStalledDeviceResponseBody(string operation)
    {
        var stream = new StalledStream();
        using var cancellation = new CancellationTokenSource(TimeSpan.FromSeconds(15));
        int requests = 0;
        using var http = Reply(_ => { requests++; return new HttpResponseMessage(HttpStatusCode.OK) { Content = new StreamContent(stream) }; });
        var task = Request(Api(http), operation, cancellation.Token);
        await stream.Started.Task.WaitAsync(TimeSpan.FromSeconds(10));
        cancellation.Cancel();
        await Assert.ThrowsAnyAsync<OperationCanceledException>(() => task);
        Assert.Equal(1, requests);
        Assert.True(stream.Disposed);
    }

    [Fact]
    public async Task RevokeBodyDeadlineDoesNotBecomeAConfirmedRevocation()
    {
        var stream = new StalledStream();
        using var watchdog = new CancellationTokenSource(TimeSpan.FromSeconds(15));
        int requests = 0;
        using var http = Reply(_ => { requests++; return new HttpResponseMessage(HttpStatusCode.OK) { Content = new StreamContent(stream) }; });
        var api = new DeviceManagementApi(http, new Connection("https://fixture.invalid", Token), TimeSpan.FromSeconds(1));
        await Assert.ThrowsAnyAsync<OperationCanceledException>(() => api.RevokeCurrentAsync(watchdog.Token));
        Assert.True(stream.Started.Task.IsCompleted);
        Assert.True(stream.Disposed);
        Assert.False(watchdog.IsCancellationRequested);
        Assert.Equal(1, requests);
    }

    [Fact]
    public async Task RevokeOversizedSuccessIsRefusedBeforeAcknowledgement()
    {
        using var http = Reply(_ =>
        {
            var response = Json("{\"ok\":true,\"name\":\"D\"}");
            response.Content.Headers.ContentLength = CommandemTransport.MaxResponseBytes + 1;
            return response;
        });
        await Assert.ThrowsAsync<InvalidDataException>(() => Api(http).RevokeCurrentAsync());
    }

    private static Task Request(DeviceManagementApi api, string operation, CancellationToken cancellation = default) => operation switch
    {
        "health" => api.GetHealthAsync(cancellation),
        "roster" => api.GetDevicesAsync(cancellation),
        _ => api.RevokeCurrentAsync(cancellation)
    };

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

    private static DeviceManagementApi Api(HttpClient http) => new(http, new Connection("https://fixture.invalid/gateway", Token));
    private static HttpClient Reply(Func<HttpRequestMessage, HttpResponseMessage> reply) => new(new Handler(reply));
    private static HttpResponseMessage Json(string body, HttpStatusCode status = HttpStatusCode.OK) => new(status) { Content = new StringContent(body, Encoding.UTF8, "application/json") };
    private sealed class Handler(Func<HttpRequestMessage, HttpResponseMessage> send) : HttpMessageHandler
    {
        protected override Task<HttpResponseMessage> SendAsync(HttpRequestMessage request, CancellationToken cancellationToken)
        {
            cancellationToken.ThrowIfCancellationRequested();
            return Task.FromResult(send(request));
        }
    }
}
