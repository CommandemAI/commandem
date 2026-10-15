using System.Net;
using System.Text;
using System.Text.Json;
using Commandem.Contract;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

public sealed class P2ApiTests
{
    private const string Token = "synthetic-p2-device-token-not-a-credential";

    [Fact]
    public async Task CurrentTransportCanProbeHealth()
    {
        int requests = 0;
        using var http = new HttpClient(new Handler(request =>
        {
            requests++;
            Assert.Equal("/prefix/api/health", request.RequestUri!.AbsolutePath);
            Assert.Equal("Bearer " + Token, request.Headers.Authorization!.ToString());
            return Json("{\"ok\":true,\"device_scope\":\"dispatch\",\"allow_dispatch\":true}");
        }));
        var transport = new CommandemTransport(http, new Connection("https://example.invalid/prefix", Token));
        var health = await transport.GetAsync<HealthResponse>("api/health");
        Assert.True(health.Ok);
        Assert.True(health.AllowDispatch);
        Assert.Equal("dispatch", health.DeviceScope);
        Assert.Equal(1, requests);
    }

    private const string Eligible = "{\"ok\":true,\"device_scope\":\"dispatch\",\"allow_dispatch\":true}";
    private static readonly string[] Operations = ["kill", "enqueue", "approval", "chat"];
    public static IEnumerable<object[]> DeniedCases =>
        from body in new[] {
            "{\"ok\":true,\"device_scope\":\"read\",\"allow_dispatch\":true}",
            "{\"ok\":true,\"device_scope\":\"future\",\"allow_dispatch\":true}",
            "{\"ok\":true,\"allow_dispatch\":true}",
            "{\"ok\":true,\"device_scope\":null,\"allow_dispatch\":true}",
            "{\"ok\":true,\"device_scope\":\"dispatch\",\"allow_dispatch\":false}",
            "{\"ok\":true,\"device_scope\":\"dispatch\"}",
            "{\"device_scope\":\"dispatch\",\"allow_dispatch\":true}",
            "{\"ok\":false,\"device_scope\":\"dispatch\",\"allow_dispatch\":true}",
            "{}", "not JSON", "null", "[]" }
        from operation in Operations select new object[] { body, operation };

    [Theory]
    [MemberData(nameof(DeniedCases))]
    public async Task UnverifiedPermissionsSendZeroPosts(string body, string operation)
    {
        int gets = 0, posts = 0;
        using var http = new HttpClient(new Handler(request =>
        {
            if (request.Method == HttpMethod.Get) { gets++; return Json(body); }
            posts++; return Success(operation);
        }));
        var error = await Assert.ThrowsAsync<MutationAccessDeniedException>(() => Mutate(Api(http), operation));
        Assert.False(string.IsNullOrWhiteSpace(error.Message));
        Assert.Equal(1, gets);
        Assert.Equal(0, posts);
        Assert.DoesNotContain("HTTP403", error.Message);
    }

    [Theory]
    [InlineData("kill")]
    [InlineData("enqueue")]
    [InlineData("approval")]
    [InlineData("chat")]
    public async Task EligibleHealthDeliversExactGeneratedPostOnce(string operation)
    {
        var methods = new List<string>();
        string? body = null, path = null;
        using var http = new HttpClient(new Handler(request =>
        {
            methods.Add(request.Method.Method);
            Assert.Equal("Bearer " + Token, request.Headers.Authorization!.ToString());
            Assert.DoesNotContain(Token, request.RequestUri!.AbsoluteUri);
            if (request.Method == HttpMethod.Get) return Json(Eligible);
            body = request.Content!.ReadAsStringAsync().GetAwaiter().GetResult();
            path = request.RequestUri.AbsolutePath;
            return Success(operation);
        }));
        await Mutate(Api(http), operation);
        Assert.Equal(new[] { "GET", "POST" }, methods);
        using var json = JsonDocument.Parse(body!);
        var value = json.RootElement;
        if (operation is "kill" or "enqueue")
        {
            Assert.Equal("/prefix/api/dispatch", path);
            Assert.Equal(operation, value.GetProperty("action").GetString());
            Assert.Equal(operation == "kill" ? "run:synthetic" : "synthetic task", value.GetProperty("flags").GetProperty(operation == "kill" ? "run" : "task").GetString());
        }
        if (operation == "approval")
        {
            Assert.Equal("/prefix/api/approvals/decision", path);
            Assert.Equal("approval:synthetic", value.GetProperty("id").GetString());
            Assert.Equal("allow", value.GetProperty("decision").GetString());
        }
        if (operation == "chat")
        {
            Assert.Equal("/prefix/api/chat", path);
            Assert.Equal("opaque-key / unchanged", value.GetProperty("idempotency_key").GetString());
            Assert.Equal("lane project", value.GetProperty("project").GetString());
            Assert.Equal("opaque/session?x", value.GetProperty("resume").GetString());
            Assert.False(value.TryGetProperty("approve", out _));
            Assert.False(value.TryGetProperty("steering", out _));
        }
    }

    [Theory]
    [InlineData("kill")]
    [InlineData("enqueue")]
    [InlineData("approval")]
    [InlineData("chat")]
    public async Task EarlierEligibleProbeCannotAuthorizeARevokedMutation(string operation)
    {
        int health = 0, posts = 0;
        using var http = new HttpClient(new Handler(request =>
        {
            if (request.Method == HttpMethod.Post) { posts++; return Success(operation); }
            return Json(++health == 1 ? Eligible : "{\"ok\":true,\"device_scope\":\"read\",\"allow_dispatch\":true}");
        }));
        var api = Api(http);
        Assert.True((await api.GetMutationAccessAsync()).CanMutate);
        await Assert.ThrowsAsync<MutationAccessDeniedException>(() => Mutate(api, operation));
        Assert.Equal(2, health);
        Assert.Equal(0, posts);
    }

    [Theory]
    [InlineData("kill")]
    [InlineData("enqueue")]
    [InlineData("approval")]
    [InlineData("chat")]
    public async Task ActualForbiddenPreservesRedactedServerReasonAndDoesNotRetry(string operation)
    {
        int posts = 0;
        using var http = new HttpClient(new Handler(request =>
        {
            if (request.Method == HttpMethod.Get) return Json(Eligible);
            posts++;
            return Json(JsonSerializer.Serialize(new Dictionary<string, string> { ["error"] = "scope revoked: " + Token }), HttpStatusCode.Forbidden);
        }));
        var error = await Assert.ThrowsAsync<ApiException>(() => Mutate(Api(http), operation));
        Assert.Equal(HttpStatusCode.Forbidden, error.Status);
        Assert.Equal("scope revoked: [redacted]", error.Message);
        Assert.Equal(1, posts);
    }

    [Fact]
    public async Task FailedHealthKeepsItsActualHttpReasonAndSendsNoPost()
    {
        int requests = 0;
        using var http = new HttpClient(new Handler(_ => { requests++; return Json("{\"error\":\"device was revoked\"}", HttpStatusCode.Unauthorized); }));
        var error = await Assert.ThrowsAsync<ApiException>(() => Api(http).KillRunAsync("run:synthetic"));
        Assert.Equal(HttpStatusCode.Unauthorized, error.Status);
        Assert.Equal("device was revoked", error.Message);
        Assert.Equal(1, requests);
    }

    [Theory]
    [InlineData("{}")]
    [InlineData("{\"ok\":false,\"id\":\"approval:synthetic\",\"decision\":\"allow\"}")]
    [InlineData("{\"ok\":true,\"decision\":\"allow\"}")]
    [InlineData("{\"ok\":true,\"id\":null,\"decision\":\"allow\"}")]
    [InlineData("{\"ok\":true,\"id\":\"other\",\"decision\":\"allow\"}")]
    [InlineData("{\"ok\":true,\"id\":\" \",\"decision\":\"allow\"}")]
    [InlineData("{\"ok\":true,\"id\":\"approval:synthetic\"}")]
    [InlineData("{\"ok\":true,\"id\":\"approval:synthetic\",\"decision\":null}")]
    [InlineData("{\"ok\":true,\"id\":\"approval:synthetic\",\"decision\":\"deny\"}")]
    [InlineData("{\"ok\":true,\"id\":\"approval:synthetic\",\"decision\":\" \"}")]
    public async Task ApprovalReceiptMustConfirmTheExactDecision(string receipt)
    {
        int posts = 0;
        using var http = new HttpClient(new Handler(request =>
        {
            if (request.Method == HttpMethod.Get) return Json(Eligible);
            posts++; return Json(receipt);
        }));
        await Assert.ThrowsAsync<InvalidDataException>(() => Api(http).DecideApprovalAsync(new ApprovalDecisionRequest { Id = "approval:synthetic", Decision = "allow" }));
        Assert.Equal(1, posts);
    }

    [Theory]
    [InlineData("kill")]
    [InlineData("enqueue")]
    public async Task DispatchHttp200StillRequiresOkTrue(string operation)
    {
        using var http = new HttpClient(new Handler(request => request.Method == HttpMethod.Get ? Json(Eligible) : Json("{\"ok\":false,\"error\":\"worker refused\"}")));
        var error = await Assert.ThrowsAsync<InvalidDataException>(() => Mutate(Api(http), operation));
        Assert.Equal("worker refused", error.Message);
    }

    [Fact]
    public async Task GeneratedSessionsAndTranscriptPreserveLaneIdentityAndPaging()
    {
        var paths = new List<string>();
        using var http = new HttpClient(new Handler(request =>
        {
            paths.Add(request.RequestUri!.PathAndQuery);
            return request.RequestUri.AbsolutePath.EndsWith("/sessions")
                ? Json("{\"project\":\"base\",\"provider\":\"codex\",\"sessions\":[{\"id\":\"opaque/session?x\",\"provider\":\"codex\",\"messages\":2,\"source_project\":\"lane project\"}],\"future\":true}")
                : Json("{\"project\":\"lane project\",\"provider\":\"codex\",\"id\":\"opaque/session?x\",\"model\":\"test-model\",\"effort\":\"low\",\"messages\":[],\"has_more\":true,\"next_before\":7}");
        }));
        var api = Api(http);
        var sessions = await api.GetSessionsAsync("base", "codex");
        var chosen = Assert.Single(sessions.Sessions!);
        var detail = await api.GetSessionMessagesAsync(chosen.SourceProject!, chosen.Id, chosen.Provider, 9, 2);
        Assert.Equal("lane project", detail.Project);
        Assert.Equal(chosen.Id, detail.Id);
        Assert.True(detail.HasMore);
        Assert.Equal(7, detail.NextBefore);
        Assert.Equal("/prefix/api/sessions?project=base&provider=codex", paths[0]);
        Assert.Equal("/prefix/api/session?project=lane%20project&id=opaque%2Fsession%3Fx&provider=codex&before=9&limit=2", paths[1]);
    }

    [Theory]
    [InlineData("chat_sessions")]
    [InlineData("chat_session_messages")]
    [InlineData("chat_options")]
    [InlineData("approvals")]
    [InlineData("roadmap")]
    public async Task CanonicalP2FixturesDecodeThroughTheApi(string kind)
    {
        string data = File.ReadAllText(Path.Combine(AppContext.BaseDirectory, "Fixtures", kind, "normal.json"));
        int requests = 0;
        using var http = new HttpClient(new Handler(_ => { requests++; return Json(data); }));
        await Read(Api(http), kind);
        Assert.Equal(1, requests);
    }

    [Theory]
    [InlineData("chat_sessions")]
    [InlineData("chat_session_messages")]
    [InlineData("chat_options")]
    [InlineData("approvals")]
    [InlineData("roadmap")]
    [InlineData("queue")]
    [InlineData("project")]
    public async Task MissingSuccessfulEnvelopeDoesNotBecomeAnEmptyScreen(string kind)
    {
        using var http = new HttpClient(new Handler(_ => Json("{}")));
        await Assert.ThrowsAsync<InvalidDataException>(() => Read(Api(http), kind));
    }

    private static async Task Read(CommandemApi api, string kind)
    {
        switch (kind)
        {
            case "chat_sessions": await api.GetSessionsAsync("example", "codex"); break;
            case "chat_session_messages": await api.GetSessionMessagesAsync("example", "opaque", "codex"); break;
            case "chat_options": await api.GetChatOptionsAsync("example"); break;
            case "approvals": await api.GetApprovalsAsync(); break;
            case "roadmap": await api.GetRoadmapAsync(); break;
            case "queue": await api.GetQueueAsync(); break;
            case "project": await api.GetProjectAsync("example"); break;
            default: throw new ArgumentException(nameof(kind));
        }
    }
    private static CommandemApi Api(HttpClient http) => new(http, new Connection("https://example.invalid/prefix", Token));
    private static ChatTurnRequest Turn => new() { Project = "lane project", Agent = "codex", Resume = "opaque/session?x", Message = "synthetic turn", IdempotencyKey = "opaque-key / unchanged" };
    private static async Task Mutate(CommandemApi api, string operation)
    {
        switch (operation)
        {
            case "kill": await api.KillRunAsync("run:synthetic"); break;
            case "enqueue": await api.EnqueueAsync("synthetic project", "synthetic task"); break;
            case "approval": await api.DecideApprovalAsync(new ApprovalDecisionRequest { Id = "approval:synthetic", Decision = "allow" }); break;
            case "chat": await foreach (var _ in api.SendChatTurnAsync(Turn)) { } break;
            default: throw new ArgumentException(nameof(operation));
        }
    }
    private static HttpResponseMessage Success(string operation) => operation == "chat" ? Json("{\"event\":\"result\",\"session_id\":\"opaque-result\"}\n") :
        operation == "approval" ? Json("{\"ok\":true,\"id\":\"approval:synthetic\",\"decision\":\"allow\"}") : Json("{\"ok\":true}");

    private static HttpResponseMessage Json(string value, HttpStatusCode status = HttpStatusCode.OK) =>
        new(status) { Content = new StringContent(value, Encoding.UTF8, "application/json") };

    private sealed class Handler(Func<HttpRequestMessage, HttpResponseMessage> respond) : HttpMessageHandler
    {
        protected override Task<HttpResponseMessage> SendAsync(HttpRequestMessage request, CancellationToken cancellation)
        {
            cancellation.ThrowIfCancellationRequested();
            return Task.FromResult(respond(request));
        }
    }
}
