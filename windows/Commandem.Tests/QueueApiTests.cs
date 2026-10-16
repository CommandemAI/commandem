using System.Net;
using System.Text;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

public sealed class QueueApiTests
{
    private const string Token = "synthetic-queue-device-token-not-a-credential";
    private const string Empty = """{"runs":[],"receipts":[],"readiness":{"status":"unknown"}}""";

    [Fact]
    public async Task ActualApiDecodesAllQueueMetadataAndUnknownFieldsWithOneReadOnlyRequest()
    {
        const string body = """
            {"runs":[{"run_id":"opaque /+?#日本:one","project":"same project","task":"same task","phase":"future_phase",
             "kind":"orchestrate","account":"synthetic-profile","err":"summary error","out_tokens":9007199254740991,
             "started_at":"2026-10-16T12:00:00Z","live":"summary live","node":"node:opaque","swarm_id":"swarm:opaque","swarm_worker":"worker:opaque","future_row":true}],
             "receipts":[{"project":"same project","task":"same task","kind":"autopilot","reason":"done","turns":2,
             "cost_usd":0.25,"duration_s":12,"branch":"branch:opaque","diff_stat":"2 files changed","finished_at":"2026-10-16T12:00:00Z","graded":"pass","future_receipt":true}],
             "readiness":{"status":"blocked","provider":"synthetic","reason":"not ready","observed_at":"2026-10-16T12:00:00Z"},
             "total":900,"counts":{"executing":5,"future_phase":1},"future_envelope":{"allowed":true}}
            """;
        int requests = 0;
        using var http = Http((request, _) =>
        {
            requests++; Assert.Equal(HttpMethod.Get, request.Method);
            Assert.Equal("/prefix/api/queue?limit=20", request.RequestUri!.PathAndQuery);
            Assert.Equal("Bearer " + Token, request.Headers.Authorization!.ToString());
            Assert.DoesNotContain(Token, request.RequestUri.AbsoluteUri); return Task.FromResult(Json(body));
        });
        var queue = await Api(http).GetQueueAsync(20);
        var row = Assert.Single(queue.Runs!);
        Assert.Equal("opaque /+?#日本:one", row.RunId); Assert.Equal("same project", row.Project); Assert.Equal("same task", row.Task);
        Assert.Equal("future_phase", row.Phase); Assert.Equal("orchestrate", row.Kind); Assert.Equal("synthetic-profile", row.Account);
        Assert.Equal("summary error", row.Err); Assert.Equal(9007199254740991L, row.OutTokens); Assert.Equal("2026-10-16T12:00:00Z", row.StartedAt);
        Assert.Equal("summary live", row.Live); Assert.Equal("node:opaque", row.Node); Assert.Equal("swarm:opaque", row.SwarmId); Assert.Equal("worker:opaque", row.SwarmWorker);
        var receipt = Assert.Single(queue.Receipts!);
        Assert.Equal("same project", receipt.Project); Assert.Equal("same task", receipt.Task); Assert.Equal("autopilot", receipt.Kind); Assert.Equal("done", receipt.Reason);
        Assert.Equal(2, receipt.Turns); Assert.Equal(0.25, receipt.CostUsd); Assert.Equal(12, receipt.DurationS);
        Assert.Equal("branch:opaque", receipt.Branch); Assert.Equal("2 files changed", receipt.DiffStat); Assert.Equal("pass", receipt.Graded);
        Assert.Equal(DateTimeOffset.Parse("2026-10-16T12:00:00Z"), receipt.FinishedAt);
        Assert.Equal("blocked", queue.Readiness.Status); Assert.Equal("synthetic", queue.Readiness.Provider);
        Assert.Equal("not ready", queue.Readiness.Reason); Assert.Equal("2026-10-16T12:00:00Z", queue.Readiness.ObservedAt);
        Assert.Equal(900, queue.Total); Assert.Equal(5, queue.Counts!["executing"]); Assert.Equal(1, queue.Counts["future_phase"]);
        Assert.Equal(1, requests);
    }

    [Theory]
    [InlineData(-1, 1)]
    [InlineData(0, 1)]
    [InlineData(20, 20)]
    [InlineData(40, 40)]
    [InlineData(500, 500)]
    [InlineData(501, 500)]
    [InlineData(int.MaxValue, 500)]
    public async Task ExistingQueueBuilderClampsOnlyTheRequestedTerminalLimit(int requested, int expected)
    {
        int requests = 0;
        using var http = Http((request, _) =>
        {
            requests++; Assert.Equal("/prefix/api/queue?limit=" + expected, request.RequestUri!.PathAndQuery);
            return Task.FromResult(Json(Empty));
        });
        await Api(http).GetQueueAsync(requested); Assert.Equal(1, requests);
    }

    [Fact]
    public async Task MissingOptionalsRemainUnknownAndExplicitZeroRemainsZero()
    {
        const string missing = """{"runs":[{"run_id":"one","project":"p","task":"t","phase":"queued"}],"receipts":[],"readiness":{"status":"unknown"}}""";
        using var missingHttp = Http((_, _) => Task.FromResult(Json(missing)));
        var queue = await Api(missingHttp).GetQueueAsync(20); var row = Assert.Single(queue.Runs!);
        Assert.Null(queue.Total); Assert.Null(queue.Counts); Assert.Null(row.OutTokens); Assert.Null(row.StartedAt);
        Assert.Null(row.Kind); Assert.Null(row.Account); Assert.Null(row.Err); Assert.Null(row.Live); Assert.Null(row.Node);
        Assert.Null(row.SwarmId); Assert.Null(row.SwarmWorker); Assert.Null(queue.Readiness.Provider); Assert.Null(queue.Readiness.Reason);
        using var zeroHttp = Http((_, _) => Task.FromResult(Json("""{"runs":[{"run_id":"one","project":"p","task":"t","phase":"queued","out_tokens":0}],"receipts":[],"readiness":{"status":"unknown"},"total":0,"counts":{}}""")));
        var zero = await Api(zeroHttp).GetQueueAsync(20);
        Assert.Equal(0, zero.Total); Assert.NotNull(zero.Counts); Assert.Empty(zero.Counts); Assert.Equal(0L, Assert.Single(zero.Runs!).OutTokens);
    }

    [Fact]
    public async Task LegalNullRunCollectionIsNotDecodedAsAnEmptyList()
    {
        using var http = Http((_, _) => Task.FromResult(Json("""{"runs":null,"receipts":null,"readiness":{"status":"unknown"}}""")));
        var queue = await Api(http).GetQueueAsync(20); Assert.Null(queue.Runs); Assert.Null(queue.Receipts);
    }

    [Theory]
    [InlineData("{}")]
    [InlineData("null")]
    [InlineData("[]")]
    [InlineData("{\"runs\":[],\"readiness\":{\"status\":\"unknown\"}}")]
    [InlineData("{\"runs\":{},\"receipts\":[],\"readiness\":{\"status\":\"unknown\"}}")]
    [InlineData("{\"runs\":[],\"receipts\":[],\"readiness\":{\"status\":\"unknown\"},\"total\":\"many\"}")]
    public async Task InvalidSuccessfulQueuePayloadDoesNotBecomeAnEmptyHistory(string body)
    {
        using var http = Http((_, _) => Task.FromResult(Json(body)));
        await Assert.ThrowsAsync<InvalidDataException>(() => Api(http).GetQueueAsync(20));
    }

    [Theory]
    [InlineData(401)]
    [InlineData(403)]
    [InlineData(503)]
    public async Task ActualHttpRefusalPreservesStatusAndRedactsTheBearerWithoutRetrying(int status)
    {
        int requests = 0;
        using var http = Http((_, _) =>
        {
            requests++; return Task.FromResult(Json("{\"error\":\"refused " + Token + "\"}", (HttpStatusCode)status));
        });
        var error = await Assert.ThrowsAsync<ApiException>(() => Api(http).GetQueueAsync(20));
        Assert.Equal((HttpStatusCode)status, error.Status); Assert.Equal("refused [redacted]", error.Message); Assert.Equal(1, requests);
    }

    [Fact]
    public async Task QueueCancellationSettlesTheActualHttpOperationWithoutRetryOrHealthProbe()
    {
        var started = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        var finished = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        int requests = 0;
        using var cancellation = new CancellationTokenSource();
        using var http = Http(async (request, token) =>
        {
            requests++; Assert.Equal("/prefix/api/queue?limit=20", request.RequestUri!.PathAndQuery); started.TrySetResult();
            try { await Task.Delay(Timeout.InfiniteTimeSpan, token); return Json(Empty); }
            finally { finished.TrySetResult(); }
        });
        var pending = Api(http).GetQueueAsync(20, cancellation.Token);
        try
        {
            await started.Task.WaitAsync(TimeSpan.FromSeconds(3)); cancellation.Cancel();
            await Assert.ThrowsAnyAsync<OperationCanceledException>(() => pending.WaitAsync(TimeSpan.FromSeconds(3)));
            await finished.Task.WaitAsync(TimeSpan.FromSeconds(3)); Assert.Equal(1, requests);
        }
        finally { cancellation.Cancel(); await finished.Task.WaitAsync(TimeSpan.FromSeconds(3)); }
    }

    private static CommandemApi Api(HttpClient http) => new(http, new Connection("https://example.invalid/prefix", Token));
    private static HttpClient Http(Func<HttpRequestMessage, CancellationToken, Task<HttpResponseMessage>> reply) => new(new Handler(reply));
    private static HttpResponseMessage Json(string body, HttpStatusCode status = HttpStatusCode.OK) =>
        new(status) { Content = new StringContent(body, Encoding.UTF8, "application/json") };
    private sealed class Handler(Func<HttpRequestMessage, CancellationToken, Task<HttpResponseMessage>> reply) : HttpMessageHandler
    {
        protected override Task<HttpResponseMessage> SendAsync(HttpRequestMessage request, CancellationToken cancellationToken) => reply(request, cancellationToken);
    }
}
