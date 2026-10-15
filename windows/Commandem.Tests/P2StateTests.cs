using System.Runtime.CompilerServices;
using System.Threading.Channels;
using Commandem.Contract;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

public sealed class P2StateTests
{
    [Fact]
    public void UnknownDisconnectedStateNeverOffersSendOrApproval()
    {
        using var chat = new ChatController();
        using var approvals = new ApprovalsController();
        Assert.False(chat.Snapshot.Value.CanSend);
        Assert.False(chat.Snapshot.Value.Access.CanMutate);
        Assert.False(approvals.Snapshot.Value.Access.CanMutate);
        Assert.Null(chat.Snapshot.Value.AttemptKey);
    }

    [Fact]
    public async Task TranscriptKeepsSourceProjectProviderOpaqueIdentityAndPagingCursor()
    {
        var api = new FakeApi();
        var selected = new ChatSession { Id = "opaque:/+session", Provider = "codex", SourceProject = "Example-codex", Title = "Fixture chat" };
        api.Sessions = (_, _, _) => Task.FromResult(new SessionsResponse { Sessions = [selected] });
        api.Transcript = (project, id, provider, before, _) => Task.FromResult(new SessionMessagesResponse
        {
            Project = project, Id = id, Provider = provider, HasMore = before is null, NextBefore = before is null ? 8 : null,
            Messages = [new() { Role = "assistant", Text = before is null ? "newer" : "older" }]
        });
        using var controller = new ChatController(api);
        await controller.LoadSessionsAsync("Example", "codex");
        Assert.Single(controller.Snapshot.Value.Sessions);
        await controller.SelectSessionAsync(selected);
        Assert.Equal("Example-codex", controller.Snapshot.Value.SessionProject);
        Assert.Equal("opaque:/+session", controller.Snapshot.Value.SessionId);
        Assert.Equal("codex", controller.Snapshot.Value.Provider);
        Assert.Equal(8, controller.Snapshot.Value.NextBefore);
        await controller.LoadOlderAsync();
        Assert.Equal(new[] { "older", "newer" }, controller.Snapshot.Value.Messages.Select(x => x.Text));
        Assert.Equal(new[] { ("Example-codex", "opaque:/+session", "codex", (int?)null), ("Example-codex", "opaque:/+session", "codex", (int?)8) }, api.TranscriptCalls);
        controller.SetDraft("Continue the fixture");
        await controller.SendAsync();
        var request = Assert.Single(api.Turns);
        Assert.Equal("Example-codex", request.Project);
        Assert.Equal("opaque:/+session", request.Resume);
        Assert.Equal("codex", request.Agent);
    }

    [Fact]
    public async Task RetryRetainsLogicalAttemptKeyAndNextTurnUsesNewKey()
    {
        var api = new FakeApi();
        api.Stream = (_, _) => Events(api.Turns.Count == 1 ? [] : [new() { Event = "result" }]);
        using var controller = new ChatController(api);
        await controller.LoadSessionsAsync("Example");
        controller.SetDraft("First logical turn");
        await controller.SendAsync();
        Assert.Single(api.Turns);
        Assert.True(controller.Snapshot.Value.CanRetry);
        Assert.False(controller.Snapshot.Value.Completed);
        Assert.NotNull(controller.Snapshot.Value.Error);
        string key = api.Turns[0].IdempotencyKey;
        Assert.False(string.IsNullOrWhiteSpace(key));
        await controller.RetryAsync();
        Assert.Equal(key, api.Turns[1].IdempotencyKey);
        Assert.Equal(api.Turns[0], api.Turns[1]);
        Assert.True(controller.Snapshot.Value.Completed);
        controller.SetDraft("Next logical turn");
        await controller.SendAsync();
        Assert.Equal(3, api.Turns.Count);
        Assert.NotEqual(key, api.Turns[2].IdempotencyKey);
    }

    [Fact]
    public async Task TwoCompletedTurnsRetainEachUserAndAssistantExactlyOnce()
    {
        var api = new FakeApi
        {
            Stream = (request, _) => Events([
                new() { Event = "message", Role = "assistant", Text = "Reply to " + request.Message, SessionId = "fixture-native" },
                new() { Event = "result" }])
        };
        using var controller = new ChatController(api);
        await controller.LoadSessionsAsync("Example");
        controller.SetDraft("first prompt");
        await controller.SendAsync();
        controller.SetDraft("second prompt");
        await controller.SendAsync();
        Assert.Equal(2, api.Turns.Count);
        Assert.Equal("", api.Turns[0].Resume);
        Assert.Equal("fixture-native", api.Turns[1].Resume);
        Assert.Equal("Reply to second prompt", controller.Snapshot.Value.AssistantText);
        Assert.True(controller.Snapshot.Value.Completed);
        Assert.Equal(new[] { ("user", "first prompt"), ("assistant", "Reply to first prompt"),
            ("user", "second prompt"), ("assistant", "Reply to second prompt") },
            controller.Snapshot.Value.Messages.Select(m => (m.Role, m.Text)));
    }

    [Fact]
    public async Task UncertainAttemptCommitsOnlyOnceAfterRetryAndPreservesPreviousTurn()
    {
        var api = new FakeApi();
        api.Stream = (request, _) => Events(api.Turns.Count == 1
            ? [new() { Event = "message", Role = "assistant", Text = "Reply to " + request.Message, SessionId = "fixture-native" }]
            : [new() { Event = "message", Role = "assistant", Text = "Reply to " + request.Message, SessionId = "fixture-native" }, new() { Event = "result" }]);
        using var controller = new ChatController(api);
        await controller.LoadSessionsAsync("Example");
        controller.SetDraft("first prompt");
        await controller.SendAsync();
        Assert.True(controller.Snapshot.Value.CanRetry);
        Assert.Empty(controller.Snapshot.Value.Messages);
        string key = Assert.Single(api.Turns).IdempotencyKey;
        await controller.RetryAsync();
        Assert.Equal(key, api.Turns[1].IdempotencyKey);
        Assert.True(controller.Snapshot.Value.Completed);
        controller.SetDraft("second prompt");
        await controller.SendAsync();
        Assert.Equal(3, api.Turns.Count);
        Assert.NotEqual(key, api.Turns[2].IdempotencyKey);
        Assert.Equal(new[] { ("user", "first prompt"), ("assistant", "Reply to first prompt"),
            ("user", "second prompt"), ("assistant", "Reply to second prompt") },
            controller.Snapshot.Value.Messages.Select(m => (m.Role, m.Text)));
    }

    [Theory]
    [InlineData("result")]
    [InlineData("error")]
    [InlineData("confirm")]
    public async Task StreamReducerPreservesFullMessageAndDistinguishesTerminalOutcomes(string terminal)
    {
        var api = new FakeApi { Stream = (_, _) => Events([
            new() { Event = "delta", Text = "par" }, new() { Event = "delta", Text = "tial" },
            new() { Event = "message", Role = "user", Text = "must not become the reply" },
            new() { Event = "message", Role = "assistant", Text = "complete reply", SessionId = "new-native-id" },
            new() { Event = "future_event", Text = "ignored" },
            new() { Event = terminal, Message = "fixture failure", ConfirmId = "fixture-confirmation" }]) };
        using var controller = new ChatController(api);
        await controller.LoadSessionsAsync("Example");
        controller.SetDraft("Fixture prompt");
        await controller.SendAsync();
        Assert.Single(api.Turns);
        var state = controller.Snapshot.Value;
        Assert.Equal("complete reply", state.AssistantText);
        Assert.Equal("new-native-id", state.SessionId);
        Assert.False(state.IsSending);
        Assert.Equal(terminal == "result", state.Completed);
        Assert.Equal(terminal == "confirm", state.Confirmation is not null);
        if (terminal == "error") Assert.Equal("fixture failure", state.Error);
        if (terminal == "confirm") Assert.Contains("confirmation", state.Notice!, StringComparison.OrdinalIgnoreCase);
    }

    [Fact]
    public async Task ReceivingCancellationOwnsOneTurnAndDoesNotClaimRemoteTermination()
    {
        var started = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        var canceled = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        var channel = Channel.CreateUnbounded<ChatEvent>();
        var api = new FakeApi { Stream = (_, token) => WaitingEvents(channel, started, canceled, token) };
        using var controller = new ChatController(api);
        await controller.LoadSessionsAsync("Example");
        controller.SetDraft("Fixture prompt");
        var turn = controller.SendAsync();
        Assert.True(started.Task.IsCompleted);
        await controller.SendAsync();
        Assert.Single(api.Turns);
        controller.CancelReceiving();
        await turn.WaitAsync(TimeSpan.FromSeconds(5));
        Assert.True(canceled.Task.IsCompleted);
        Assert.False(controller.Snapshot.Value.IsSending);
        Assert.True(controller.Snapshot.Value.CanRetry);
        Assert.Contains("server", controller.Snapshot.Value.Notice!, StringComparison.OrdinalIgnoreCase);
        Assert.DoesNotContain("terminated", controller.Snapshot.Value.Notice!, StringComparison.OrdinalIgnoreCase);
    }

    [Fact]
    public async Task ChangingContextRejectsAStaleReadEvenWhenTransportIgnoresCancellation()
    {
        var old = new TaskCompletionSource<SessionsResponse>(TaskCreationOptions.RunContinuationsAsynchronously);
        var api = new FakeApi { Sessions = (project, _, _) => project == "Old" ? old.Task : Task.FromResult(new SessionsResponse { Sessions = [new() { Id = "current" }] }) };
        using var controller = new ChatController(api);
        var stale = controller.LoadSessionsAsync("Old");
        Assert.Equal("Old", controller.Snapshot.Value.Project);
        await controller.LoadSessionsAsync("Current", "codex");
        long revision = controller.Snapshot.Revision;
        old.SetResult(new() { Sessions = [new() { Id = "stale" }] });
        await stale;
        Assert.Equal("Current", controller.Snapshot.Value.Project);
        Assert.Equal("codex", controller.Snapshot.Value.Provider);
        Assert.Equal("current", Assert.Single(controller.Snapshot.Value.Sessions).Id);
        Assert.Equal(revision, controller.Snapshot.Revision);
    }

    [Fact]
    public async Task ConnectionChangeAndDisposalCancelReceivingAndDiscardLateEvents()
    {
        var started = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        var canceled = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        var channel = Channel.CreateUnbounded<ChatEvent>();
        var api = new FakeApi { Stream = (_, token) => WaitingEvents(channel, started, canceled, token) };
        using var controller = new ChatController(api);
        await controller.LoadSessionsAsync("Example");
        controller.SetDraft("Fixture prompt");
        var turn = controller.SendAsync();
        Assert.True(started.Task.IsCompleted);
        controller.SetConnection(null);
        await turn.WaitAsync(TimeSpan.FromSeconds(5));
        Assert.True(canceled.Task.IsCompleted);
        Assert.Empty(controller.Snapshot.Value.AssistantText);
        Assert.Empty(controller.Snapshot.Value.Project);
        Assert.False(controller.Snapshot.Value.Access.CanMutate);
        controller.SetConnection(api);
        await controller.LoadSessionsAsync("Example");
        controller.SetDraft("Another fixture prompt");
        var next = controller.SendAsync();
        int notifications = 0;
        controller.Changed += _ => notifications++;
        controller.Dispose();
        await next.WaitAsync(TimeSpan.FromSeconds(5));
        Assert.Equal(0, notifications);
    }

    [Fact]
    public async Task ReadScopeListsHistoryButSendsNoMutation()
    {
        var api = new FakeApi { Access = new(false, "Fixture read scope") };
        using var controller = new ChatController(api);
        await controller.LoadSessionsAsync("Example");
        Assert.Equal(1, api.SessionReads);
        controller.SetDraft("Cannot send");
        await controller.SendAsync();
        Assert.Empty(api.Turns);
        Assert.False(controller.Snapshot.Value.CanSend);
        Assert.Equal("Fixture read scope", controller.Snapshot.Value.Access.Reason);
    }

    [Theory]
    [InlineData("", "allow", true)]
    [InlineData("other-id", "allow", true)]
    [InlineData("gate", "deny", true)]
    [InlineData("gate", "allow", false)]
    public async Task ApprovalRowsSurviveUnconfirmedOrMismatchedReceipts(string id, string decision, bool ok)
    {
        var api = new FakeApi { Decision = (_, _) => Task.FromResult(new ApprovalDecisionResponse { Ok = ok, Id = id, Decision = decision }) };
        using var controller = new ApprovalsController(api);
        await controller.RefreshAsync();
        Assert.Equal(2, controller.Snapshot.Value.Items.Count);
        await controller.DecideAsync("gate", "allow");
        Assert.Equal(1, api.Decisions);
        Assert.Equal(2, controller.Snapshot.Value.Items.Count);
        Assert.Empty(controller.Snapshot.Value.PendingIds);
        Assert.NotNull(controller.Snapshot.Value.Error);
    }

    [Fact]
    public async Task ExactApprovalReceiptRemovesOnlyItsOwnRowAndReadScopeDenies()
    {
        var api = new FakeApi();
        using var controller = new ApprovalsController(api);
        await controller.RefreshAsync();
        await controller.DecideAsync("gate", "allow");
        Assert.Equal(1, api.Decisions);
        Assert.Equal("other", Assert.Single(controller.Snapshot.Value.Items).Id);
        api.Access = new(false, "Fixture read scope");
        await controller.RefreshAsync();
        await controller.DecideAsync("gate", "deny");
        Assert.Equal(1, api.Decisions);
        Assert.Equal(2, controller.Snapshot.Value.Items.Count);
    }

    [Theory]
    [InlineData(403)]
    [InlineData(401)]
    [InlineData(0)]
    public async Task SendRefusalRevokesPreviouslyVerifiedMutationAuthority(int status)
    {
        var error = AuthorityRefusal(status);
        var api = new FakeApi { Stream = (_, _) => throw error };
        using var controller = new ChatController(api);
        await controller.LoadSessionsAsync("Example");
        Assert.True(controller.Snapshot.Value.Access.CanMutate);
        controller.SetDraft("Fixture prompt");
        await controller.SendAsync();
        Assert.Single(api.Turns);
        Assert.Equal(error.Message, controller.Snapshot.Value.Error);
        Assert.False(controller.Snapshot.Value.Access.CanMutate);
        Assert.Equal(error.Message, controller.Snapshot.Value.Access.Reason);
        Assert.False(controller.Snapshot.Value.CanSend);
        await controller.RetryAsync();
        Assert.Single(api.Turns);
    }

    [Theory]
    [InlineData(403)]
    [InlineData(401)]
    [InlineData(0)]
    public async Task ApprovalRefusalRevokesPreviouslyVerifiedMutationAuthority(int status)
    {
        var error = AuthorityRefusal(status);
        var api = new FakeApi { Decision = (_, _) => throw error };
        using var controller = new ApprovalsController(api);
        await controller.RefreshAsync();
        Assert.True(controller.Snapshot.Value.Access.CanMutate);
        await controller.DecideAsync("gate", "allow");
        Assert.Equal(1, api.Decisions);
        Assert.Equal(error.Message, controller.Snapshot.Value.Error);
        Assert.Equal(2, controller.Snapshot.Value.Items.Count);
        Assert.Empty(controller.Snapshot.Value.PendingIds);
        Assert.False(controller.Snapshot.Value.Access.CanMutate);
        Assert.Equal(error.Message, controller.Snapshot.Value.Access.Reason);
        await controller.DecideAsync("gate", "deny");
        Assert.Equal(1, api.Decisions);
    }

    private static Exception AuthorityRefusal(int status) => status == 0
        ? new MutationAccessDeniedException("Fixture metadata revoked dispatch authority.")
        : new ApiException((System.Net.HttpStatusCode)status, "Fixture server refusal " + status + ".");

    [Fact]
    public async Task RoadmapKeepsFailedRefreshSnapshotStaleWithoutMutation()
    {
        var api = new FakeApi();
        using var controller = new RoadmapController(api);
        await controller.RefreshAsync();
        Assert.NotNull(controller.Snapshot.Value.Roadmap);
        api.Roadmap = _ => throw new InvalidDataException("Fixture bad response");
        await controller.RefreshAsync();
        Assert.True(controller.Snapshot.Value.IsStale);
        Assert.Equal("Fixture mission", Assert.Single(controller.Snapshot.Value.Roadmap!.Missions!).Title);
        Assert.Equal("Fixture bad response", controller.Snapshot.Value.Error);
        Assert.Empty(api.Turns);
        Assert.Equal(0, api.Decisions);
    }

    private static async IAsyncEnumerable<ChatEvent> Events(IEnumerable<ChatEvent> events)
    {
        await Task.CompletedTask;
        foreach (var item in events) yield return item;
    }

    private static async IAsyncEnumerable<ChatEvent> WaitingEvents(Channel<ChatEvent> channel, TaskCompletionSource started,
        TaskCompletionSource canceled, [EnumeratorCancellation] CancellationToken token)
    {
        using var registration = token.Register(() => canceled.TrySetResult());
        started.TrySetResult();
        await foreach (var item in channel.Reader.ReadAllAsync(token)) yield return item;
    }

    private sealed class FakeApi : ICommandemP2Api
    {
        public MutationAccess Access = new(true, null);
        public int SessionReads, Decisions;
        public List<ChatTurnRequest> Turns { get; } = [];
        public List<(string Project, string Id, string Provider, int? Before)> TranscriptCalls { get; } = [];
        public Func<string, string, CancellationToken, Task<SessionsResponse>> Sessions = (_, _, _) => Task.FromResult(new SessionsResponse { Sessions = [] });
        public Func<string, string, string, int?, CancellationToken, Task<SessionMessagesResponse>> Transcript = (p, id, provider, _, _) => Task.FromResult(new SessionMessagesResponse { Project = p, Id = id, Provider = provider, Messages = [] });
        public Func<ChatTurnRequest, CancellationToken, IAsyncEnumerable<ChatEvent>> Stream = (_, _) => Events([new() { Event = "result" }]);
        public Func<ApprovalDecisionRequest, CancellationToken, Task<ApprovalDecisionResponse>> Decision = (r, _) => Task.FromResult(new ApprovalDecisionResponse { Ok = true, Id = r.Id, Decision = r.Decision });
        public Func<CancellationToken, Task<RoadmapResponse>> Roadmap = _ => Task.FromResult(new RoadmapResponse { Missions = [new() { Title = "Fixture mission" }] });
        public Task<MutationAccess> GetMutationAccessAsync(CancellationToken cancellation = default) => Task.FromResult(Access);
        public Task<SessionsResponse> GetSessionsAsync(string project, string provider = "claude", CancellationToken cancellation = default) { SessionReads++; return Sessions(project, provider, cancellation); }
        public Task<SessionMessagesResponse> GetSessionMessagesAsync(string project, string id, string provider = "claude", int? before = null, int? limit = null, CancellationToken cancellation = default)
        { TranscriptCalls.Add((project, id, provider, before)); return Transcript(project, id, provider, before, cancellation); }
        public IAsyncEnumerable<ChatEvent> SendChatTurnAsync(ChatTurnRequest request, CancellationToken cancellation = default) { Turns.Add(request); return Stream(request, cancellation); }
        public Task<ApprovalsResponse> GetApprovalsAsync(CancellationToken cancellation = default) => Task.FromResult(new ApprovalsResponse { Approvals = [new() { Id = "gate" }, new() { Id = "other" }], Count = 2 });
        public Task<ApprovalDecisionResponse> DecideApprovalAsync(ApprovalDecisionRequest request, CancellationToken cancellation = default) { Decisions++; return Decision(request, cancellation); }
        public Task<RoadmapResponse> GetRoadmapAsync(CancellationToken cancellation = default) => Roadmap(cancellation);
        public Task<StatusResponse> GetStatusAsync(CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<InboxResponse> GetInboxAsync(CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<QueueResponse> GetQueueAsync(int limit = 40, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<ProjectDetail> GetProjectAsync(string name, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<ChatOptionsResponse> GetChatOptionsAsync(string? project = null, CancellationToken cancellation = default) => Task.FromResult(new ChatOptionsResponse());
        public Task<DispatchResponse> KillRunAsync(string runId, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<DispatchResponse> EnqueueAsync(string project, string task, CancellationToken cancellation = default) => throw new NotSupportedException();
    }
}
