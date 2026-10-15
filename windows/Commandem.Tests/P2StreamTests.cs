using System.Net;
using System.Text;
using System.Text.Json;
using Commandem.Contract;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

public sealed class P2StreamTests
{
    private const string Token = "synthetic-stream-device-token-not-a-credential";
    private static ChatTurnRequest Turn => new() { Project = "lane project", Agent = "codex", Resume = "opaque/session", Message = "synthetic turn", IdempotencyKey = "same opaque key / unchanged" };

    [Fact]
    public async Task FragmentedUtf8AndCrLfPreserveGeneratedEventsAndSessionIdentity()
    {
        const string body = "\r\n{\"event\":\"hello\",\"session_id\":\"opaque/new\",\"future\":true}\r\n{\"event\":\"delta\",\"text\":\"snowman ☃\"}\n{\"event\":\"message\",\"role\":\"assistant\",\"text\":\"complete\"}\n{\"event\":\"result\",\"session_id\":\"opaque/new\"}\n";
        using var http = Http(new ChunkedStream(Encoding.UTF8.GetBytes(body), 1));
        var events = await Collect(Api(http).SendChatTurnAsync(Turn));
        Assert.Equal(new[] { "hello", "delta", "message", "result" }, events.Select(e => e.Event));
        Assert.Equal("opaque/new", events[0].SessionId);
        Assert.Equal("snowman ☃", events[1].Text);
        Assert.Equal("complete", events[2].Text);
    }

    [Fact]
    public async Task FinalServerErrorWithoutTimestampIsDelivered()
    {
        using var http = Http(Bytes("{\"event\":\"error\",\"message\":\"synthetic provider refusal\"}\n"));
        var item = Assert.Single(await Collect(Api(http).SendChatTurnAsync(Turn)));
        Assert.Equal("error", item.Event);
        Assert.Equal("synthetic provider refusal", item.Message);
        Assert.Equal("", item.Ts);
    }

    [Fact]
    public async Task FutureEventKindDoesNotHideTheTerminalResult()
    {
        using var http = Http(Bytes("{\"event\":\"future_event\",\"future_field\":1}\n{\"event\":\"result\"}\n"));
        var events = await Collect(Api(http).SendChatTurnAsync(Turn));
        Assert.Equal(new[] { "future_event", "result" }, events.Select(e => e.Event));
    }

    [Theory]
    [InlineData("")]
    [InlineData("{\"event\":\"delta\",\"text\":\"partial\"}\n")]
    [InlineData("{\"event\":\"result\"}")]
    [InlineData("{\"event\":\"result\"}\n{\"event\":")]
    [InlineData("not-json\n")]
    [InlineData("{}\n")]
    [InlineData("null\n")]
    public async Task IncompleteOrMalformedStreamsCannotReportSuccess(string body)
    {
        using var http = Http(Bytes(body));
        await Assert.ThrowsAsync<InvalidDataException>(() => Collect(Api(http).SendChatTurnAsync(Turn)));
    }

    [Fact]
    public async Task OversizedLineIsRejectedBeforeACompleteEventIsAllocated()
    {
        using var http = Http(Bytes(new string('x', CommandemTransport.MaxChatLineBytes + 1) + "\n"));
        var error = await Assert.ThrowsAsync<InvalidDataException>(() => Collect(Api(http).SendChatTurnAsync(Turn)));
        Assert.Contains("line limit", error.Message);
    }

    [Fact]
    public async Task UndeclaredOverallStreamLimitIsEnforced()
    {
        using var http = Http(new RepeatingBlankLinesStream(CommandemTransport.MaxChatBytes + 8192));
        var error = await Assert.ThrowsAsync<InvalidDataException>(() => Collect(Api(http).SendChatTurnAsync(Turn)));
        Assert.Contains("stream limit", error.Message);
    }

    [Fact]
    public async Task CancellationAfterHeadersClosesTheOwnedStream()
    {
        var stream = new StalledStream();
        using var http = Http(stream);
        using var cancellation = new CancellationTokenSource();
        var task = Collect(Api(http).SendChatTurnAsync(Turn, cancellation.Token));
        await stream.Started.Task.WaitAsync(TimeSpan.FromSeconds(15));
        cancellation.Cancel();
        await Assert.ThrowsAnyAsync<OperationCanceledException>(() => task);
        Assert.True(stream.Disposed);
    }

    [Fact]
    public async Task DeadlineBoundsAStalledBodyAfterHeaders()
    {
        var stream = new StalledStream();
        using var http = Http(stream);
        using var watchdog = new CancellationTokenSource(TimeSpan.FromSeconds(15));
        var api = new CommandemApi(http, Connection(), chatTimeout: TimeSpan.FromMilliseconds(150));
        await Assert.ThrowsAnyAsync<OperationCanceledException>(() => Collect(api.SendChatTurnAsync(Turn, watchdog.Token)));
        Assert.True(stream.Started.Task.IsCompleted);
        Assert.False(watchdog.IsCancellationRequested);
        Assert.True(stream.Disposed);
    }

    [Fact]
    public async Task DisposingAnEnumeratorEarlyClosesTheOwnedResponse()
    {
        var stream = Bytes("{\"event\":\"delta\",\"text\":\"first\"}\n{\"event\":\"result\"}\n");
        using var http = Http(stream);
        await using (var enumerator = Api(http).SendChatTurnAsync(Turn).GetAsyncEnumerator())
        {
            Assert.True(await enumerator.MoveNextAsync());
            Assert.Equal("delta", enumerator.Current.Event);
        }
        Assert.True(stream.Disposed);
    }

    [Fact]
    public async Task Duplicate409PreservesTheKeyAndNeverResends()
    {
        int posts = 0;
        using var http = new HttpClient(new Handler(request =>
        {
            if (request.Method == HttpMethod.Get) return Health();
            posts++;
            using var body = JsonDocument.Parse(request.Content!.ReadAsStringAsync().GetAwaiter().GetResult());
            Assert.Equal(Turn.IdempotencyKey, body.RootElement.GetProperty("idempotency_key").GetString());
            return new(HttpStatusCode.Conflict) { Content = new StringContent("{\"error\":\"duplicate turn\"}") };
        }));
        var error = await Assert.ThrowsAsync<ApiException>(() => Collect(Api(http).SendChatTurnAsync(Turn)));
        Assert.Equal(HttpStatusCode.Conflict, error.Status);
        Assert.Equal("duplicate turn", error.Message);
        Assert.Equal(1, posts);
    }

    [Theory]
    [InlineData("missing-key")]
    [InlineData("interactive-approval")]
    [InlineData("steering")]
    public async Task UnsupportedOrUnidentifiedTurnsNeverOpenHttp(string kind)
    {
        int requests = 0;
        using var http = new HttpClient(new Handler(_ => { requests++; return Health(); }));
        var request = kind switch
        {
            "missing-key" => Turn with { IdempotencyKey = "" },
            "interactive-approval" => Turn with { Approve = true },
            _ => Turn with { Steering = true }
        };
        await Assert.ThrowsAsync<ArgumentException>(() => Collect(Api(http).SendChatTurnAsync(request)));
        Assert.Equal(0, requests);
    }

    private static Commandem.Windows.Client.Connection Connection() => new("https://example.invalid/prefix", Token);
    private static CommandemApi Api(HttpClient http) => new(http, Connection());
    private static OwnedStream Bytes(string body) => new(Encoding.UTF8.GetBytes(body));
    private static HttpResponseMessage Health() => new(HttpStatusCode.OK) { Content = new StringContent("{\"ok\":true,\"device_scope\":\"dispatch\",\"allow_dispatch\":true}", Encoding.UTF8, "application/json") };
    private static HttpClient Http(Stream stream) => new(new Handler(request => request.Method == HttpMethod.Get ? Health() :
        new(HttpStatusCode.OK) { Content = new StreamContent(stream) }));
    private static async Task<List<ChatEvent>> Collect(IAsyncEnumerable<ChatEvent> stream)
    {
        var result = new List<ChatEvent>();
        await foreach (var item in stream) result.Add(item);
        return result;
    }
    private sealed class Handler(Func<HttpRequestMessage, HttpResponseMessage> respond) : HttpMessageHandler
    {
        protected override Task<HttpResponseMessage> SendAsync(HttpRequestMessage request, CancellationToken cancellation)
        {
            cancellation.ThrowIfCancellationRequested();
            return Task.FromResult(respond(request));
        }
    }
    private class OwnedStream(byte[] bytes) : MemoryStream(bytes)
    {
        public bool Disposed { get; private set; }
        public override bool CanSeek => false;
        protected override void Dispose(bool disposing) { Disposed = true; base.Dispose(disposing); }
    }
    private sealed class ChunkedStream(byte[] bytes, int chunk) : OwnedStream(bytes)
    {
        public override ValueTask<int> ReadAsync(Memory<byte> buffer, CancellationToken cancellation = default) => base.ReadAsync(buffer[..Math.Min(chunk, buffer.Length)], cancellation);
    }
    private sealed class StalledStream() : OwnedStream([])
    {
        public TaskCompletionSource Started { get; } = new(TaskCreationOptions.RunContinuationsAsynchronously);
        public override async ValueTask<int> ReadAsync(Memory<byte> buffer, CancellationToken cancellation = default)
        {
            Started.TrySetResult();
            await Task.Delay(Timeout.InfiniteTimeSpan, cancellation);
            return 0;
        }
    }
    private sealed class RepeatingBlankLinesStream(int remaining) : OwnedStream([])
    {
        public override ValueTask<int> ReadAsync(Memory<byte> buffer, CancellationToken cancellation = default)
        {
            cancellation.ThrowIfCancellationRequested();
            int count = Math.Min(buffer.Length, remaining);
            if (count == 0) return ValueTask.FromResult(0);
            buffer.Span[..count].Fill((byte)' ');
            buffer.Span[count - 1] = (byte)'\n';
            remaining -= count;
            return ValueTask.FromResult(count);
        }
    }
}
