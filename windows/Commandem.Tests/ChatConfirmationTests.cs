using System.Net;
using System.Runtime.CompilerServices;
using System.Text;
using System.Text.Json;
using System.Threading.Channels;
using Commandem.Contract;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

// NOT YET RUN: written on a Mac with no .NET SDK. First run is on Windows.
//
// In-turn approvals. Before this change the client refused an Approve turn and
// had no route to api/chat/decision, so a chat that asked permission stopped
// at "Use a client that supports its confirmation channel". This file does not
// compile against that older code (no DecideChatConfirmationAsync,
// DecideConfirmationAsync, PendingConfirmations or ChatConfirmationCard); that
// is its red state. The behavioral red checks that compile on both sides are
// the two Approve tests in P2StreamTests.
public sealed class ChatConfirmationTests
{
    private const string Token = "synthetic-confirm-device-token-not-a-credential";
    private const string Eligible = "{\"ok\":true,\"device_scope\":\"dispatch\",\"allow_dispatch\":true}";
    private static readonly TimeSpan Limit = TimeSpan.FromSeconds(5);

    // ---- wire: POST api/chat/decision ----

    [Theory]
    [InlineData("allow")]
    [InlineData("deny")]
    public async Task ADecisionPostsOnlyTheTurnKeyTheConfirmIdAndTheDecision(string decision)
    {
        var methods = new List<string>();
        string? path = null, body = null;
        using var http = new HttpClient(new Handler(request =>
        {
            methods.Add(request.Method.Method);
            Assert.Equal("Bearer " + Token, request.Headers.Authorization!.ToString());
            if (request.Method == HttpMethod.Get) return Json(Eligible);
            path = request.RequestUri!.AbsolutePath;
            body = request.Content!.ReadAsStringAsync().GetAwaiter().GetResult();
            return Json("{\"ok\":true}");
        }));
        await Api(http).DecideChatConfirmationAsync("turn key / opaque", "confirm:1", decision);
        Assert.Equal(new[] { "GET", "POST" }, methods);
        Assert.Equal("/prefix/api/chat/decision", path);
        using var json = JsonDocument.Parse(body!);
        // Exactly three members. A remembered decision would need "scope" and
        // "pattern"; this client must never be able to send either.
        Assert.Equal(new[] { "confirm_id", "decision", "key" }, json.RootElement.EnumerateObject().Select(p => p.Name).Order());
        Assert.Equal("turn key / opaque", json.RootElement.GetProperty("key").GetString());
        Assert.Equal("confirm:1", json.RootElement.GetProperty("confirm_id").GetString());
        Assert.Equal(decision, json.RootElement.GetProperty("decision").GetString());
    }

    [Theory]
    [InlineData("", "confirm:1", "allow")]
    [InlineData("key", " ", "allow")]
    [InlineData("key", "confirm:1", "always")]
    [InlineData("key", "confirm:1", "session")]
    [InlineData("key", "confirm:1", "")]
    public async Task AnIncompleteOrRememberedDecisionNeverOpensHttp(string key, string confirmId, string decision)
    {
        int requests = 0;
        using var http = new HttpClient(new Handler(_ => { requests++; return Json(Eligible); }));
        await Assert.ThrowsAsync<ArgumentException>(() => Api(http).DecideChatConfirmationAsync(key, confirmId, decision));
        Assert.Equal(0, requests);
    }

    [Fact]
    public async Task AReadOnlyDeviceSendsNoDecision()
    {
        int posts = 0;
        using var http = new HttpClient(new Handler(request =>
        {
            if (request.Method == HttpMethod.Get) return Json("{\"ok\":true,\"device_scope\":\"read\",\"allow_dispatch\":true}");
            posts++; return Json("{\"ok\":true}");
        }));
        await Assert.ThrowsAsync<MutationAccessDeniedException>(() => Api(http).DecideChatConfirmationAsync("key", "confirm:1", "allow"));
        Assert.Equal(0, posts);
    }

    [Theory]
    [InlineData("{\"ok\":false}")]
    [InlineData("{}")]
    public async Task AnUnacknowledgedDecisionIsNotReportedAsDelivered(string receipt)
    {
        using var http = new HttpClient(new Handler(request => Json(request.Method == HttpMethod.Get ? Eligible : receipt)));
        await Assert.ThrowsAsync<InvalidDataException>(() => Api(http).DecideChatConfirmationAsync("key", "confirm:1", "deny"));
    }

    [Theory]
    [InlineData(404, "no pending approval turn for that key")]
    [InlineData(409, "the turn is no longer accepting decisions")]
    [InlineData(400, "scope requires an allow decision, a pattern, and session, project, or global")]
    public async Task AServerRefusalKeepsItsReasonAndIsNotRetried(int status, string reason)
    {
        int posts = 0;
        using var http = new HttpClient(new Handler(request =>
        {
            if (request.Method == HttpMethod.Get) return Json(Eligible);
            posts++; return Json("{\"error\":\"" + reason + "\"}", (HttpStatusCode)status);
        }));
        var error = await Assert.ThrowsAsync<ApiException>(() => Api(http).DecideChatConfirmationAsync("key", "confirm:1", "allow"));
        Assert.Equal((HttpStatusCode)status, error.Status);
        Assert.Equal(reason, error.Message);
        Assert.Equal(1, posts);
    }

    [Fact]
    public async Task AnApiWithoutADecisionChannelRefusesInsteadOfPretending()
    {
        ICommandemP2Api legacy = new NoDecisionChannel();
        await Assert.ThrowsAsync<NotSupportedException>(() => legacy.DecideChatConfirmationAsync("key", "confirm:1", "allow"));
    }

    // ---- controller: the pending card inside a running turn ----

    [Theory]
    [InlineData("", true)]
    [InlineData("default", true)]
    [InlineData("plan", false)]
    public async Task ADefaultModeTurnOpensTheDecisionChannel(string mode, bool approve)
    {
        var api = new FakeApi();
        using var chat = await Loaded(api);
        chat.SetDraft("Fixture prompt");
        await chat.SendAsync(mode);
        var turn = Assert.Single(api.Turns);
        Assert.Equal(approve ? (bool?)true : null, turn.Approve);
        Assert.Null(turn.Steering);
        Assert.False(string.IsNullOrWhiteSpace(turn.IdempotencyKey));
    }

    [Theory]
    [InlineData("allow", "Allowed once")]
    [InlineData("deny", "Denied")]
    public async Task AConfirmationRaisesACardAndAOneTimeDecisionLetsTheTurnFinish(string decision, string notice)
    {
        var rig = new Rig();
        using var chat = await Loaded(rig.Api);
        chat.SetDraft("Fixture prompt");
        var turn = chat.SendAsync();
        await rig.Emit(chat, new() { Event = "confirm", ConfirmId = "confirm:1", Tool = "Bash", ToolInput = "git push" });

        var waiting = chat.Snapshot.Value;
        Assert.True(waiting.IsSending);
        Assert.False(waiting.CanRetry);
        Assert.Equal("confirm:1", waiting.Confirmation!.ConfirmId);
        Assert.Null(waiting.Notice);
        Assert.Null(waiting.Error);

        await chat.DecideConfirmationAsync("confirm:1", decision);
        var sent = Assert.Single(rig.Api.ChatDecisions);
        Assert.Equal((waiting.AttemptKey!, "confirm:1", decision), sent);
        Assert.Equal(rig.Api.Turns[0].IdempotencyKey, sent.Key);
        Assert.Null(chat.Snapshot.Value.Confirmation);
        Assert.Null(chat.Snapshot.Value.DecidingConfirmId);
        Assert.StartsWith(notice, chat.Snapshot.Value.Notice);
        Assert.True(chat.Snapshot.Value.IsSending);

        rig.Events.Writer.TryWrite(new() { Event = "delta", Text = "done" });
        rig.Events.Writer.TryWrite(new() { Event = "result" });
        rig.Events.Writer.Complete();
        await turn.WaitAsync(Limit);
        var done = chat.Snapshot.Value;
        Assert.True(done.Completed);
        Assert.False(done.IsSending);
        Assert.Null(done.Notice);
        Assert.Equal("done", done.Messages[^1].Text);
        Assert.Single(rig.Api.Turns);
    }

    [Fact]
    public async Task SeveralRequestsQueueAndEachIsAnsweredByItsOwnId()
    {
        var rig = new Rig();
        using var chat = await Loaded(rig.Api);
        chat.SetDraft("Fixture prompt");
        var turn = chat.SendAsync();
        await rig.Emit(chat, new() { Event = "confirm", ConfirmId = "a", Tool = "Bash" });
        await rig.Emit(chat, new() { Event = "confirm", ConfirmId = "b", Tool = "Edit" });
        // The same id asked again replaces its card instead of stacking.
        await rig.Emit(chat, new() { Event = "confirm", ConfirmId = "a", Tool = "Bash", ToolInput = "updated" });
        Assert.Equal(new[] { "b", "a" }, chat.Snapshot.Value.PendingConfirmations.Select(item => item.ConfirmId));

        await chat.DecideConfirmationAsync("a", "deny");
        Assert.Equal(new[] { "b" }, chat.Snapshot.Value.PendingConfirmations.Select(item => item.ConfirmId));
        // An id that is not pending (already answered, or never asked) sends nothing.
        await chat.DecideConfirmationAsync("a", "allow");
        await chat.DecideConfirmationAsync("never-asked", "allow");
        Assert.Equal(new[] { "a" }, rig.Api.ChatDecisions.Select(sent => sent.ConfirmId));

        await rig.Finish(chat, turn);
    }

    [Fact]
    public async Task ARequestAnsweredElsewhereRemovesItsCardWithoutADecisionFromHere()
    {
        var rig = new Rig();
        using var chat = await Loaded(rig.Api);
        chat.SetDraft("Fixture prompt");
        var turn = chat.SendAsync();
        await rig.Emit(chat, new() { Event = "confirm", ConfirmId = "confirm:1", Tool = "Bash" });
        await rig.Emit(chat, new() { Event = "confirm_resolved", ConfirmId = "confirm:1" });
        Assert.Null(chat.Snapshot.Value.Confirmation);
        await chat.DecideConfirmationAsync("confirm:1", "allow");
        Assert.Empty(rig.Api.ChatDecisions);
        await rig.Finish(chat, turn);
    }

    [Fact]
    public async Task AFailedDecisionKeepsTheCardSoItCanBeAnsweredAgain()
    {
        var rig = new Rig();
        rig.Api.ChatDecision = (_, _, _, _) => Task.FromException(new ApiException(HttpStatusCode.BadGateway, "synthetic relay failure"));
        using var chat = await Loaded(rig.Api);
        chat.SetDraft("Fixture prompt");
        var turn = chat.SendAsync();
        await rig.Emit(chat, new() { Event = "confirm", ConfirmId = "confirm:1", Tool = "Bash" });
        await chat.DecideConfirmationAsync("confirm:1", "allow");
        var failed = chat.Snapshot.Value;
        Assert.Equal("confirm:1", failed.Confirmation!.ConfirmId);
        Assert.Null(failed.DecidingConfirmId);
        Assert.Contains("synthetic relay failure", failed.Error);
        Assert.Contains("not confirmed", failed.Error);
        Assert.True(failed.IsSending);

        rig.Api.ChatDecision = (_, _, _, _) => Task.CompletedTask;
        await chat.DecideConfirmationAsync("confirm:1", "allow");
        Assert.Null(chat.Snapshot.Value.Confirmation);
        Assert.Null(chat.Snapshot.Value.Error);
        Assert.Equal(2, rig.Api.ChatDecisions.Count);
        await rig.Finish(chat, turn);
    }

    [Fact]
    public async Task OnlyOneDecisionIsInFlightAtATime()
    {
        var rig = new Rig();
        var gate = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        rig.Api.ChatDecision = (_, _, _, _) => gate.Task;
        using var chat = await Loaded(rig.Api);
        chat.SetDraft("Fixture prompt");
        var turn = chat.SendAsync();
        await rig.Emit(chat, new() { Event = "confirm", ConfirmId = "confirm:1", Tool = "Bash" });
        var first = chat.DecideConfirmationAsync("confirm:1", "allow");
        Assert.Equal("confirm:1", chat.Snapshot.Value.DecidingConfirmId);
        await chat.DecideConfirmationAsync("confirm:1", "deny");
        Assert.Single(rig.Api.ChatDecisions);
        gate.SetResult();
        await first.WaitAsync(Limit);
        Assert.Equal("allow", Assert.Single(rig.Api.ChatDecisions).Decision);
        await rig.Finish(chat, turn);
    }

    [Fact]
    public async Task AStreamThatEndsWithACardStillOpenIsUncertainAndTheCardIsWithdrawn()
    {
        var rig = new Rig();
        using var chat = await Loaded(rig.Api);
        chat.SetDraft("Fixture prompt");
        var turn = chat.SendAsync();
        await rig.Emit(chat, new() { Event = "confirm", ConfirmId = "confirm:1", Tool = "Bash" });
        rig.Events.Writer.Complete();
        await turn.WaitAsync(Limit);
        var state = chat.Snapshot.Value;
        Assert.False(state.IsSending);
        Assert.True(state.CanRetry);
        Assert.False(state.Completed);
        Assert.Null(state.Confirmation);
        // The channel closed with the stream: a late click sends nothing.
        await chat.DecideConfirmationAsync("confirm:1", "allow");
        Assert.Empty(rig.Api.ChatDecisions);
    }

    [Fact]
    public async Task AnErrorEndsTheTurnAndWithdrawsItsCards()
    {
        var rig = new Rig();
        using var chat = await Loaded(rig.Api);
        chat.SetDraft("Fixture prompt");
        var turn = chat.SendAsync();
        await rig.Emit(chat, new() { Event = "confirm", ConfirmId = "confirm:1", Tool = "Bash" });
        rig.Events.Writer.TryWrite(new() { Event = "error", Message = "synthetic provider failure" });
        rig.Events.Writer.Complete();
        await turn.WaitAsync(Limit);
        Assert.Null(chat.Snapshot.Value.Confirmation);
        Assert.Equal("synthetic provider failure", chat.Snapshot.Value.Error);
        Assert.False(chat.Snapshot.Value.CanRetry);
    }

    [Fact]
    public async Task ARequestThatCannotBeAnsweredHereSendsNothing()
    {
        var rig = new Rig();
        using var chat = await Loaded(rig.Api);
        chat.SetDraft("Fixture prompt");
        var turn = chat.SendAsync();
        await rig.Emit(chat, new() { Event = "confirm", ConfirmId = "form:1", Tool = "MCP", Elicitation = new() });
        Assert.NotNull(chat.Snapshot.Value.Confirmation);
        await chat.DecideConfirmationAsync("form:1", "allow");
        Assert.Empty(rig.Api.ChatDecisions);
        await Assert.ThrowsAsync<ArgumentException>(() => chat.DecideConfirmationAsync("form:1", "always"));
        await rig.Finish(chat, turn);
    }

    // Control: a turn sent without Approve keeps the old lifecycle, where the
    // server stops at the confirmation. The state asserted here is unchanged.
    [Fact]
    public async Task ControlATurnWithoutApproveStillStopsAtItsConfirmation()
    {
        var api = new FakeApi { Stream = (_, _) => Events([new() { Event = "confirm", ConfirmId = "legacy" }]) };
        using var chat = await Loaded(api);
        chat.SetDraft("Fixture prompt");
        await chat.SendAsync("plan");
        var state = chat.Snapshot.Value;
        Assert.False(state.IsSending);
        Assert.False(state.CanRetry);
        Assert.NotNull(state.Confirmation);
        Assert.Contains("confirmation", state.Notice!, StringComparison.OrdinalIgnoreCase);
        await chat.DecideConfirmationAsync("legacy", "allow");
        Assert.Empty(api.ChatDecisions);
    }

    // ---- card presentation ----

    [Fact]
    public void TheCardNamesTheToolShowsThePreviewAndOffersOnlyOneTimeAnswers()
    {
        var card = ChatConfirmationCard.From(new() { Event = "confirm", ConfirmId = "confirm:1", Tool = " Edit ", ToolInput = "/tmp/a.txt", Diff = "-old\n+new", Pattern = "Edit" });
        Assert.Equal("confirm:1", card.ConfirmId);
        Assert.Equal("Edit needs your permission", card.Title);
        Assert.Equal("/tmp/a.txt\n\n-old\n+new", card.Preview);
        Assert.Null(card.Warning);
        Assert.True(card.CanDecide);
        Assert.Null(card.Unavailable);
        Assert.Equal("Allow once", ChatConfirmationCard.AllowOnceLabel);
        Assert.Equal("Deny", ChatConfirmationCard.DenyLabel);
    }

    [Fact]
    public void TheCardSaysWhyARequestIsUnusual()
    {
        Assert.Equal("This is normally blocked for agents. git push",
            ChatConfirmationCard.From(new() { Event = "confirm", ConfirmId = "c", Elevated = true, ElevatedNote = "git push" }).Warning);
        Assert.Equal("Your rules say to ask first.",
            ChatConfirmationCard.From(new() { Event = "confirm", ConfirmId = "c", PolicyAsk = true }).Warning);
        // The heaviest marker wins when several are set.
        Assert.StartsWith("This overrides a safety rule",
            ChatConfirmationCard.From(new() { Event = "confirm", ConfirmId = "c", Floor = true, Elevated = true, PolicyAsk = true }).Warning);
    }

    [Fact]
    public void TheCardHandlesMissingAndOversizedContent()
    {
        var bare = ChatConfirmationCard.From(new() { Event = "confirm", ConfirmId = "c" });
        Assert.Equal("A tool needs your permission", bare.Title);
        Assert.Equal("The server sent no preview for this request.", bare.Preview);

        var large = ChatConfirmationCard.From(new() { Event = "confirm", ConfirmId = "c", ToolInput = new string('x', ChatConfirmationCard.MaxPreviewCharacters + 500) });
        Assert.StartsWith(new string('x', ChatConfirmationCard.MaxPreviewCharacters) + "\n", large.Preview);
        Assert.True(large.Preview.Length < ChatConfirmationCard.MaxPreviewCharacters + 100);

        var noId = ChatConfirmationCard.From(new() { Event = "confirm", Tool = "Bash" });
        Assert.False(noId.CanDecide);
        Assert.Contains("on your Mac", noId.Unavailable);
        var form = ChatConfirmationCard.From(new() { Event = "confirm", ConfirmId = "c", Elicitation = new() });
        Assert.False(form.CanDecide);
        Assert.Contains("form", form.Unavailable);
    }

    [Fact]
    public void NoUserFacingCardTextUsesAnEmDash()
    {
        var card = ChatConfirmationCard.From(new() { Event = "confirm", Floor = true, ToolInput = new string('x', 9000) });
        foreach (string? text in new[] { card.Title, card.Warning, card.Preview, card.Unavailable, ChatConfirmationCard.AllowOnceLabel, ChatConfirmationCard.DenyLabel })
            Assert.DoesNotContain(((char)0x2014).ToString(), text ?? "");
    }

    // ---- fixtures ----

    private static CommandemApi Api(HttpClient http) => new(http, new Connection("https://example.invalid/prefix", Token));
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

    private static async Task<ChatController> Loaded(FakeApi api)
    {
        var chat = new ChatController(api);
        await chat.LoadSessionsAsync("Example");
        return chat;
    }

    private static async IAsyncEnumerable<ChatEvent> Events(IEnumerable<ChatEvent> events)
    {
        await Task.CompletedTask;
        foreach (var item in events) yield return item;
    }

    // One live turn whose events the test releases one at a time.
    private sealed class Rig
    {
        public Channel<ChatEvent> Events { get; } = Channel.CreateUnbounded<ChatEvent>();
        public FakeApi Api { get; }
        public Rig() => Api = new FakeApi { Stream = (_, token) => Read(Events, token) };

        private static async IAsyncEnumerable<ChatEvent> Read(Channel<ChatEvent> channel, [EnumeratorCancellation] CancellationToken token)
        {
            await foreach (var item in channel.Reader.ReadAllAsync(token)) yield return item;
        }

        // Waits until the controller has folded this event into a new snapshot.
        public async Task Emit(ChatController chat, ChatEvent item)
        {
            var folded = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
            long before = chat.Snapshot.Revision;
            void Seen(P2Snapshot<ChatState> snapshot) { if (snapshot.Revision > before) folded.TrySetResult(); }
            chat.Changed += Seen;
            try
            {
                Assert.True(Events.Writer.TryWrite(item));
                await folded.Task.WaitAsync(Limit);
            }
            finally { chat.Changed -= Seen; }
        }

        public async Task Finish(ChatController chat, Task turn)
        {
            Events.Writer.TryWrite(new() { Event = "result" });
            Events.Writer.TryComplete();
            await turn.WaitAsync(Limit);
            Assert.False(chat.Snapshot.Value.IsSending);
            Assert.Null(chat.Snapshot.Value.Confirmation);
        }
    }

    private sealed class FakeApi : ICommandemP2Api
    {
        public List<ChatTurnRequest> Turns { get; } = [];
        public List<(string Key, string ConfirmId, string Decision)> ChatDecisions { get; } = [];
        public Func<ChatTurnRequest, CancellationToken, IAsyncEnumerable<ChatEvent>> Stream = (_, _) => Events([new() { Event = "result" }]);
        public Func<string, string, string, CancellationToken, Task> ChatDecision = (_, _, _, _) => Task.CompletedTask;
        public Task<MutationAccess> GetMutationAccessAsync(CancellationToken cancellation = default) => Task.FromResult(new MutationAccess(true, null));
        public Task<SessionsResponse> GetSessionsAsync(string project, string provider = "claude", CancellationToken cancellation = default) => Task.FromResult(new SessionsResponse { Sessions = [] });
        public IAsyncEnumerable<ChatEvent> SendChatTurnAsync(ChatTurnRequest request, CancellationToken cancellation = default) { Turns.Add(request); return Stream(request, cancellation); }
        public Task DecideChatConfirmationAsync(string turnKey, string confirmId, string decision, CancellationToken cancellation = default)
        {
            ChatDecisions.Add((turnKey, confirmId, decision));
            return ChatDecision(turnKey, confirmId, decision, cancellation);
        }
        public Task<SessionMessagesResponse> GetSessionMessagesAsync(string project, string id, string provider = "claude", int? before = null, int? limit = null, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<ChatOptionsResponse> GetChatOptionsAsync(string? project = null, CancellationToken cancellation = default) => Task.FromResult(new ChatOptionsResponse());
        public Task<ApprovalsResponse> GetApprovalsAsync(CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<ApprovalDecisionResponse> DecideApprovalAsync(ApprovalDecisionRequest request, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<RoadmapResponse> GetRoadmapAsync(CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<StatusResponse> GetStatusAsync(CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<InboxResponse> GetInboxAsync(CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<QueueResponse> GetQueueAsync(int limit = 40, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<ProjectDetail> GetProjectAsync(string name, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<DispatchResponse> KillRunAsync(string runId, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<DispatchResponse> EnqueueAsync(string project, string task, CancellationToken cancellation = default) => throw new NotSupportedException();
    }

    // Implements everything except the in-turn decision, like a pre-existing fake.
    private sealed class NoDecisionChannel : ICommandemP2Api
    {
        public Task<MutationAccess> GetMutationAccessAsync(CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<SessionsResponse> GetSessionsAsync(string project, string provider = "claude", CancellationToken cancellation = default) => throw new NotSupportedException();
        public IAsyncEnumerable<ChatEvent> SendChatTurnAsync(ChatTurnRequest request, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<SessionMessagesResponse> GetSessionMessagesAsync(string project, string id, string provider = "claude", int? before = null, int? limit = null, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<ChatOptionsResponse> GetChatOptionsAsync(string? project = null, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<ApprovalsResponse> GetApprovalsAsync(CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<ApprovalDecisionResponse> DecideApprovalAsync(ApprovalDecisionRequest request, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<RoadmapResponse> GetRoadmapAsync(CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<StatusResponse> GetStatusAsync(CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<InboxResponse> GetInboxAsync(CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<QueueResponse> GetQueueAsync(int limit = 40, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<ProjectDetail> GetProjectAsync(string name, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<DispatchResponse> KillRunAsync(string runId, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<DispatchResponse> EnqueueAsync(string project, string task, CancellationToken cancellation = default) => throw new NotSupportedException();
    }
}
