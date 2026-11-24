using System.Runtime.CompilerServices;
using System.Threading.Channels;
using Commandem.Contract;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

public sealed class ReplyChoicesTests
{
    private static readonly TimeSpan Limit = TimeSpan.FromSeconds(5);
    private static readonly ChatSession Session = new() { Id = "fixture/session:choices", Provider = "codex", SourceProject = "Fixture" };
    private static ChatMessage Choice(bool multi = false) => new() { Role = "assistant", Text = "Choose:\n```options" + (multi ? "-multi" : "") + "\nFirst\nSecond\nFirst\n```" };

    [Fact]
    public async Task ChoiceStagesAnEditableDraftAndOnlyExplicitSendDispatchesIt()
    {
        var api = new FakeApi(); using var chat = await Loaded(api);
        var snapshot = chat.Snapshot; var source = Assert.Single(snapshot.Value.Messages);
        chat.SetDraft("Previous local draft");
        Assert.True(chat.TryUseReplyOptions(snapshot.Generation, source, [1]));
        Assert.Equal("Second", chat.Snapshot.Value.Draft); Assert.Empty(api.Turns);
        chat.SetDraft("Second, with my edit");
        Assert.Empty(api.Turns); await chat.SendAsync();
        var request = Assert.Single(api.Turns);
        Assert.Equal("Second, with my edit", request.Message); Assert.NotEmpty(request.IdempotencyKey);
        Assert.Equal(Session.Id, request.Resume); Assert.Equal("codex", request.Agent); Assert.Equal("Fixture", request.Project);
        Assert.True(chat.Snapshot.Value.Completed);
    }

    [Fact]
    public async Task ExplicitMultiUseKeepsSourceOrderAndDuplicateLabelsWithoutSending()
    {
        var api = new FakeApi { Current = Choice(true) }; using var chat = await Loaded(api);
        var snapshot = chat.Snapshot;
        // Merely computing/rendering a checkbox selection has no controller mutation.
        var card = Assert.Single(Presentation.ChatMessages(snapshot.Value));
        Assert.Equal("First, Second, First", card.Options!.Join([2, 0, 1]));
        Assert.Empty(chat.Snapshot.Value.Draft); Assert.Empty(api.Turns);
        Assert.True(chat.TryUseReplyOptions(snapshot.Generation, card.Source!, [2, 0]));
        Assert.Equal("First, First", chat.Snapshot.Value.Draft); Assert.Empty(api.Turns);
    }

    [Theory]
    [InlineData("read")]
    [InlineData("unknown")]
    [InlineData("revoked")]
    public async Task ScopeRefusalsAllowLocalChoiceEditingButNeverSend(string refusal)
    {
        var api = new FakeApi { Access = new(false, "Synthetic " + refusal + " scope refusal") }; using var chat = await Loaded(api);
        var snapshot = chat.Snapshot;
        Assert.True(chat.TryUseReplyOptions(snapshot.Generation, api.Current, [0]));
        Assert.Equal("First", chat.Snapshot.Value.Draft); chat.SetDraft("Edited locally");
        await chat.SendAsync(); Assert.Empty(api.Turns); Assert.False(chat.Snapshot.Value.CanSend);
        Assert.Equal(api.Access.Reason, chat.Snapshot.Value.Access.Reason);
    }

    [Fact]
    public async Task FreshRevocationAllowsLocalEditAndBlocksThePreviouslyAllowedSend()
    {
        var api = new FakeApi(); using var chat = await Loaded(api);
        var snapshot = chat.Snapshot; Assert.True(snapshot.Value.Access.CanMutate);
        api.Access = new(false, "Synthetic revoked device"); await chat.RefreshSessionsAsync();
        Assert.True(chat.TryUseReplyOptions(snapshot.Generation, api.Current, [1]));
        await chat.SendAsync(); Assert.Empty(api.Turns); Assert.Equal("Second", chat.Snapshot.Value.Draft);
        Assert.Equal("Synthetic revoked device", chat.Snapshot.Value.Access.Reason);
    }

    [Fact]
    public async Task InvalidSelectionAndClonedMessageNeverOverwriteTheDraft()
    {
        var api = new FakeApi(); using var chat = await Loaded(api);
        var snapshot = chat.Snapshot; chat.SetDraft("Preserve me");
        foreach (int[] indices in new int[][] { [], [-1], [3], [0, 1], [1, 1] })
            Assert.False(chat.TryUseReplyOptions(snapshot.Generation, api.Current, indices));
        Assert.False(chat.TryUseReplyOptions(snapshot.Generation, api.Current with { }, [0]));
        Assert.False(chat.TryUseReplyOptions(snapshot.Generation - 1, api.Current, [0]));
        Assert.Equal("Preserve me", chat.Snapshot.Value.Draft); Assert.Empty(api.Turns);
    }

    [Theory]
    [InlineData("context")]
    [InlineData("connection")]
    [InlineData("session")]
    public async Task ResetRejectsCallbacksEvenWhenSameBodyOrReferenceReappears(string reset)
    {
        var api = new FakeApi(); using var chat = await Loaded(api);
        var previous = chat.Snapshot;
        if (reset == "context") chat.SetContext("Other project", "codex");
        else if (reset == "connection") chat.SetConnection(api);
        else { api.Current = api.Current with { }; await chat.SelectSessionAsync(Session); }
        chat.SetDraft("New context draft");
        Assert.False(chat.TryUseReplyOptions(previous.Generation, Assert.Single(previous.Value.Messages), [0]));
        Assert.Equal("New context draft", chat.Snapshot.Value.Draft); Assert.Empty(api.Turns);
        if (reset == "session")
        {
            Assert.False(chat.TryUseReplyOptions(chat.Snapshot.Generation, Assert.Single(previous.Value.Messages), [0]));
            Assert.True(chat.TryUseReplyOptions(chat.Snapshot.Generation, api.Current, [0]));
        }
    }

    [Fact]
    public async Task OlderPrependAndSessionRefreshPreserveCurrentMessageIdentity()
    {
        var api = new FakeApi(); using var chat = await Loaded(api);
        var previous = chat.Snapshot; var source = api.Current;
        await chat.LoadOlderAsync(); await chat.RefreshSessionsAsync();
        Assert.Equal(previous.Generation, chat.Snapshot.Generation);
        Assert.Equal(new[] { "Earlier message", source.Text }, chat.Snapshot.Value.Messages.Select(m => m.Text));
        Assert.Same(source, chat.Snapshot.Value.Messages[1]);
        Assert.True(chat.TryUseReplyOptions(previous.Generation, source, [1]));
        Assert.Equal("Second", chat.Snapshot.Value.Draft); Assert.Empty(api.Turns);
    }

    [Theory]
    [InlineData("sessions")]
    [InlineData("older")]
    public async Task ActiveReadsRefuseChoiceCallbacksUntilTheyActuallyFinish(string read)
    {
        var api = new FakeApi(); using var chat = await Loaded(api);
        var snapshot = chat.Snapshot; chat.SetDraft("Keep while loading");
        var started = Signal(); var release = Signal();
        if (read == "sessions") api.BeforeSessions = async () => { started.TrySetResult(); await release.Task; };
        else api.BeforeOlder = async () => { started.TrySetResult(); await release.Task; };
        var owned = read == "sessions" ? chat.RefreshSessionsAsync() : chat.LoadOlderAsync();
        try
        {
            await started.Task.WaitAsync(Limit);
            Assert.False(chat.TryUseReplyOptions(snapshot.Generation, api.Current, [1]));
            Assert.Equal("Keep while loading", chat.Snapshot.Value.Draft); Assert.Empty(api.Turns);
        }
        finally { release.TrySetResult(); await owned.WaitAsync(Limit); }
        Assert.True(chat.TryUseReplyOptions(snapshot.Generation, api.Current, [1]));
    }

    [Fact]
    public async Task StreamingCallbacksRefuseReplacementAndIncompleteReplyNeverBecomesActionableHistory()
    {
        var api = new FakeApi(); using var chat = await Loaded(api);
        var snapshot = chat.Snapshot; var channel = Channel.CreateUnbounded<ChatEvent>(); var started = Signal();
        api.Stream = (_, token) => Waiting(channel, started, token);
        chat.SetDraft("Keep original prompt"); var owned = chat.SendAsync();
        try
        {
            await started.Task.WaitAsync(Limit);
            Assert.True(chat.Snapshot.Value.IsSending);
            Assert.False(chat.TryUseReplyOptions(snapshot.Generation, api.Current, [1]));
            Assert.Equal("Keep original prompt", chat.Snapshot.Value.Draft);
            channel.Writer.TryWrite(new() { Event = "delta", Text = "```options\nPartial" });
            channel.Writer.TryComplete(); await owned.WaitAsync(Limit);
            Assert.True(chat.Snapshot.Value.CanRetry);
            var live = Presentation.ChatMessages(chat.Snapshot.Value).Last();
            Assert.Null(live.Options); Assert.Null(live.Source);
            Assert.Single(chat.Snapshot.Value.Messages); Assert.Single(api.Turns);
            Assert.False(chat.TryUseReplyOptions(snapshot.Generation, api.Current, [0]));
        }
        finally { channel.Writer.TryComplete(); chat.CancelReceiving(); await owned.WaitAsync(Limit); }
    }

    [Theory]
    [InlineData("confirm")]
    [InlineData("uncertain")]
    public async Task ConfirmationAndUncertainRetryProtectTheirDraftAndAttemptIdentity(string outcome)
    {
        var api = new FakeApi(); using var chat = await Loaded(api);
        var snapshot = chat.Snapshot;
        api.Stream = (_, _) => FakeApi.Events(outcome == "confirm" ? [new() { Event = "confirm", ConfirmId = "fixture-confirm" }] : []);
        chat.SetDraft("Protected logical turn"); await chat.SendAsync();
        var attempt = chat.Snapshot.Value.AttemptKey;
        Assert.False(chat.TryUseReplyOptions(snapshot.Generation, api.Current, [1]));
        Assert.Equal("Protected logical turn", chat.Snapshot.Value.Draft); Assert.Equal(attempt, chat.Snapshot.Value.AttemptKey);
        Assert.Single(api.Turns);
        // A stream that ends at an unanswered confirmation is an uncertain
        // turn now (the decision channel closed with it), not a parked card.
        if (outcome == "confirm") { Assert.Null(chat.Snapshot.Value.Confirmation); Assert.True(chat.Snapshot.Value.CanRetry); }
        else
        {
            Assert.True(chat.Snapshot.Value.CanRetry);
            api.Stream = (_, _) => FakeApi.Events([new() { Event = "delta", Text = "Completed" }, new() { Event = "result" }]);
            await chat.RetryAsync(); Assert.Equal(2, api.Turns.Count); Assert.Equal(api.Turns[0], api.Turns[1]);
            Assert.True(chat.TryUseReplyOptions(snapshot.Generation, api.Current, [1]));
        }
    }

    [Fact]
    public async Task LiveToolsCorrelateByIdAndRetainThinkingInputOutputPathAndFailureOnCompletion()
    {
        var api = new FakeApi(); using var chat = await Loaded(api);
        api.Stream = (_, _) => FakeApi.Events([
            new() { Event = "thinking", Text = "Think " }, new() { Event = "thinking", Text = "carefully" },
            new() { Event = "tool", ToolId = "one", Tool = "Read", ToolInput = "<input one>", FilePath = "one.txt" },
            new() { Event = "tool", ToolId = "two", Tool = "Search", ToolInput = "<input two>" },
            new() { Event = "tool_result", ToolId = "one", Text = "**literal one**", ToolError = true },
            new() { Event = "tool_result", ToolId = "two", Text = "literal two", FilePath = "two.txt" },
            new() { Event = "delta", Text = "Choose:\n```options\nDone\n```" }, new() { Event = "result" }]);
        chat.SetDraft("Run synthetic tools"); await chat.SendAsync();
        var completed = chat.Snapshot.Value.Messages.Last(); Assert.Equal("assistant", completed.Role);
        var details = completed.Details!; Assert.Equal(3, details.Count);
        Assert.Equal("Think carefully", details[0].Text);
        Assert.Equal("one", details[1].CorrelationID); Assert.Equal("<input one>", details[1].Text);
        Assert.Equal("**literal one**", details[1].Output); Assert.True(details[1].Failed); Assert.Equal("one.txt", details[1].FilePath);
        Assert.Equal("two", details[2].CorrelationID); Assert.Equal("literal two", details[2].Output); Assert.Equal("two.txt", details[2].FilePath);
        var cards = Presentation.ChatMessages(chat.Snapshot.Value);
        Assert.Equal(3, cards.Count); // Old history, then exactly one user and one completed assistant.
        var card = cards.Last(); Assert.Equal("Choose:", card.Text); Assert.Same(completed, card.Source); Assert.Equal(3, card.Details.Count);
        Assert.Equal(new[] { "Done" }, card.Options!.Options); Assert.Single(api.Turns);
    }

    [Fact]
    public async Task UnknownToolResultIsRetainedAndMissingIdUsesOnlyAnUnresolvedIdlessTool()
    {
        var api = new FakeApi(); using var chat = await Loaded(api);
        api.Stream = (_, _) => FakeApi.Events([
            new() { Event = "tool", ToolId = "named", Tool = "Named", ToolInput = "named input" },
            new() { Event = "tool", Tool = "Idless", ToolInput = "idless input" },
            new() { Event = "tool_result", Text = "idless output" },
            new() { Event = "tool_result", ToolId = "unmatched", Tool = "Unknown", Text = "orphan output", ToolError = true },
            new() { Event = "result" }]);
        chat.SetDraft("Run tools"); await chat.SendAsync();
        var details = chat.Snapshot.Value.Messages.Last().Details!;
        Assert.Equal(3, details.Count); Assert.Null(details[0].Output); Assert.Equal("named", details[0].CorrelationID);
        Assert.Equal("idless input", details[1].Text); Assert.Equal("idless output", details[1].Output);
        Assert.Equal("unmatched", details[2].CorrelationID); Assert.Equal("orphan output", details[2].Output); Assert.True(details[2].Failed);
    }

    [Fact]
    public async Task DisposedControllerRefusesRetiredChoiceWithoutThrowingOrSending()
    {
        var api = new FakeApi(); var chat = await Loaded(api); var snapshot = chat.Snapshot;
        chat.Dispose(); Assert.False(chat.TryUseReplyOptions(snapshot.Generation, api.Current, [0])); Assert.Empty(api.Turns);
    }

    private static async Task<ChatController> Loaded(FakeApi api)
    {
        var chat = new ChatController(api); await chat.LoadSessionsAsync("Fixture", "codex"); await chat.SelectSessionAsync(Session); return chat;
    }
    private static TaskCompletionSource Signal() => new(TaskCreationOptions.RunContinuationsAsynchronously);
    private static async IAsyncEnumerable<ChatEvent> Waiting(Channel<ChatEvent> channel, TaskCompletionSource started, [EnumeratorCancellation] CancellationToken cancellation)
    {
        started.TrySetResult(); await foreach (var item in channel.Reader.ReadAllAsync(cancellation)) yield return item;
    }

    private sealed class FakeApi : ICommandemP2Api
    {
        public ChatMessage Current = Choice();
        public MutationAccess Access = new(true, null);
        public List<ChatTurnRequest> Turns { get; } = [];
        public Func<Task>? BeforeSessions, BeforeOlder;
        public Func<ChatTurnRequest, CancellationToken, IAsyncEnumerable<ChatEvent>> Stream = (_, _) => Events([new() { Event = "result" }]);
        public Task<MutationAccess> GetMutationAccessAsync(CancellationToken cancellation = default) => Task.FromResult(Access);
        public async Task<SessionsResponse> GetSessionsAsync(string project, string provider = "claude", CancellationToken cancellation = default)
        { if (BeforeSessions is not null) await BeforeSessions(); return new() { Project = project, Provider = provider, Sessions = [Session] }; }
        public async Task<SessionMessagesResponse> GetSessionMessagesAsync(string project, string id, string provider = "claude", int? before = null, int? limit = null, CancellationToken cancellation = default)
        {
            if (before is not null && BeforeOlder is not null) await BeforeOlder();
            return new() { Project = project, Id = id, Provider = provider, HasMore = before is null, NextBefore = before is null ? 7 : null,
                Messages = before is null ? [Current] : [new() { Role = "user", Text = "Earlier message" }] };
        }
        public IAsyncEnumerable<ChatEvent> SendChatTurnAsync(ChatTurnRequest request, CancellationToken cancellation = default)
        { Turns.Add(request); return Stream(request, cancellation); }
        public static async IAsyncEnumerable<ChatEvent> Events(IEnumerable<ChatEvent> events)
        { await Task.CompletedTask; foreach (var item in events) yield return item; }
        public Task<StatusResponse> GetStatusAsync(CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<InboxResponse> GetInboxAsync(CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<QueueResponse> GetQueueAsync(int limit = 40, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<ProjectDetail> GetProjectAsync(string name, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<ChatOptionsResponse> GetChatOptionsAsync(string? project = null, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<ApprovalsResponse> GetApprovalsAsync(CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<ApprovalDecisionResponse> DecideApprovalAsync(ApprovalDecisionRequest request, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<RoadmapResponse> GetRoadmapAsync(CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<DispatchResponse> KillRunAsync(string runId, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<DispatchResponse> EnqueueAsync(string project, string task, CancellationToken cancellation = default) => throw new NotSupportedException();
    }
}
