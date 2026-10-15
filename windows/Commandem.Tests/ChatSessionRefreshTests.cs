using System.Runtime.CompilerServices;
using System.Threading.Channels;
using Commandem.Contract;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

// A background list read cannot replace the selected or uncertain chat state.
public sealed class ChatSessionRefreshTests
{
    private static readonly TimeSpan Limit = TimeSpan.FromSeconds(3);
    private static readonly ChatSession A = new() { Id = "session-a", Provider = "claude", SourceProject = "Fixture", Title = "First chat" };
    private static readonly ChatSession B = new() { Id = "session-b", Provider = "claude", SourceProject = "Fixture", Title = "Second chat" };

    [Fact]
    public async Task RefreshRetainsSelectedHistoryAndTheDraftEditedDuringTheRead()
    {
        var api = new FakeApi(); using var controller = new ChatController(api);
        await controller.LoadSessionsAsync("Fixture"); await controller.SelectSessionAsync(A);
        controller.SetDraft("Before refresh");
        var reply = Reply<SessionsResponse>(); var started = Signal();
        api.Sessions = (_, _, _) => { started.TrySetResult(); return reply.Task; };
        var owned = controller.RefreshSessionsAsync();
        try
        {
            await started.Task.WaitAsync(Limit);
            controller.SetDraft("Edited while the list refreshed");
            reply.TrySetResult(new() { Sessions = [A, B] });
            await owned.WaitAsync(Limit);
            var state = controller.Snapshot.Value;
            Assert.Equal(A.Id, state.SessionId);
            Assert.Equal("History for session-a", Assert.Single(state.Messages).Text);
            Assert.Equal("Edited while the list refreshed", state.Draft);
            Assert.Equal(2, state.Sessions.Count);
            Assert.False(state.IsLoadingSessions);
        }
        finally { reply.TrySetResult(new() { Sessions = [A] }); await owned.WaitAsync(Limit); }
    }

    [Fact]
    public async Task SelectingAnotherSessionWhileRefreshFinishesCannotResetItsHistoryOrLeaveLoadingStuck()
    {
        var api = new FakeApi(); using var controller = new ChatController(api);
        await controller.LoadSessionsAsync("Fixture"); await controller.SelectSessionAsync(A);
        var reply = Reply<SessionsResponse>(); var started = Signal();
        api.Sessions = (_, _, _) => { started.TrySetResult(); return reply.Task; }; // Intentionally ignores cancellation.
        var owned = controller.RefreshSessionsAsync();
        try
        {
            await started.Task.WaitAsync(Limit);
            await controller.SelectSessionAsync(B);
            controller.SetDraft("Second chat draft");
            reply.TrySetResult(new() { Sessions = [A] });
            await owned.WaitAsync(Limit);
            var state = controller.Snapshot.Value;
            Assert.Equal(B.Id, state.SessionId);
            Assert.Equal("History for session-b", Assert.Single(state.Messages).Text);
            Assert.Equal("Second chat draft", state.Draft);
            Assert.False(state.IsLoadingSessions);
            Assert.False(state.IsLoadingTranscript);
        }
        finally { reply.TrySetResult(new() { Sessions = [A] }); await owned.WaitAsync(Limit); }
    }

    [Fact]
    public async Task LateListFromTheOldContextCannotPopulateANewProject()
    {
        var api = new FakeApi(); using var controller = new ChatController(api);
        await controller.LoadSessionsAsync("Fixture");
        var reply = Reply<SessionsResponse>(); var started = Signal();
        api.Sessions = (_, _, _) => { started.TrySetResult(); return reply.Task; };
        var owned = controller.RefreshSessionsAsync();
        try
        {
            await started.Task.WaitAsync(Limit);
            controller.SetContext("Replacement", "codex"); controller.SetDraft("New context draft");
            reply.TrySetResult(new() { Sessions = [A] }); await owned.WaitAsync(Limit);
            var state = controller.Snapshot.Value;
            Assert.Equal("Replacement", state.Project); Assert.Equal("codex", state.Provider);
            Assert.Equal("New context draft", state.Draft);
            Assert.Empty(state.Sessions); Assert.Empty(state.Messages);
            Assert.False(state.IsLoadingSessions);
        }
        finally { reply.TrySetResult(new() { Sessions = [A] }); await owned.WaitAsync(Limit); }
    }

    [Fact]
    public async Task BackgroundListFailureAndRecoveryDoNotEraseUncertainTurnIdentityOrError()
    {
        var api = new FakeApi(); using var controller = new ChatController(api);
        await controller.LoadSessionsAsync("Fixture"); await controller.SelectSessionAsync(A);
        controller.SetDraft("Synthetic uncertain message");
        api.Stream = (_, _) => Events(new ChatEvent { Event = "delta", Text = "Partial synthetic answer" });
        await controller.SendAsync();
        var uncertain = controller.Snapshot.Value;
        Assert.True(uncertain.CanRetry); Assert.NotNull(uncertain.AttemptKey); Assert.NotNull(uncertain.Error);
        api.Sessions = (_, _, _) => throw new InvalidDataException("Synthetic session-list failure");
        await controller.RefreshSessionsAsync();
        var failed = controller.Snapshot.Value;
        Assert.Equal(uncertain.Error, failed.Error); Assert.Equal(uncertain.AttemptKey, failed.AttemptKey);
        Assert.Equal(uncertain.Draft, failed.Draft); Assert.Equal(uncertain.AssistantText, failed.AssistantText);
        Assert.True(failed.CanRetry); Assert.Equal("Synthetic session-list failure", failed.SessionError);
        api.Sessions = (_, _, _) => Task.FromResult(new SessionsResponse { Sessions = [A, B] });
        await controller.RefreshSessionsAsync();
        var recovered = controller.Snapshot.Value;
        Assert.Null(recovered.SessionError); Assert.Equal(uncertain.Error, recovered.Error);
        Assert.Equal(uncertain.AttemptKey, recovered.AttemptKey); Assert.True(recovered.CanRetry);
        Assert.Equal(1, api.Turns);
    }

    [Fact]
    public async Task DuplicateRefreshDoesNotStartAnotherListRead()
    {
        var api = new FakeApi(); using var controller = new ChatController(api);
        await controller.LoadSessionsAsync("Fixture");
        var reply = Reply<SessionsResponse>(); var started = Signal();
        api.Sessions = (_, _, _) => { started.TrySetResult(); return reply.Task; };
        var owned = controller.RefreshSessionsAsync();
        try
        {
            await started.Task.WaitAsync(Limit);
            await controller.RefreshSessionsAsync().WaitAsync(Limit);
            Assert.Equal(2, api.SessionReads); // One initial read and one actual refresh.
            reply.TrySetResult(new() { Sessions = [A] }); await owned.WaitAsync(Limit);
        }
        finally { reply.TrySetResult(new() { Sessions = [A] }); await owned.WaitAsync(Limit); }
    }

    [Fact]
    public async Task ActiveSendSkipsBackgroundSessionRefresh()
    {
        var api = new FakeApi(); using var controller = new ChatController(api);
        await controller.LoadSessionsAsync("Fixture");
        var started = Signal(); var events = Channel.CreateUnbounded<ChatEvent>();
        api.Stream = (_, token) => WaitingEvents(events, started, token);
        controller.SetDraft("Synthetic message"); var owned = controller.SendAsync();
        try
        {
            await started.Task.WaitAsync(Limit);
            await controller.RefreshSessionsAsync().WaitAsync(Limit);
            Assert.Equal(1, api.SessionReads); Assert.True(controller.Snapshot.Value.IsSending);
            events.Writer.TryWrite(new() { Event = "delta", Text = "Synthetic answer" });
            events.Writer.TryWrite(new() { Event = "result" });
            await owned.WaitAsync(Limit);
        }
        finally { events.Writer.TryComplete(); controller.CancelReceiving(); await owned.WaitAsync(Limit); }
    }

    [Fact]
    public async Task LoadingTranscriptSkipsBackgroundSessionRefresh()
    {
        var api = new FakeApi(); using var controller = new ChatController(api);
        await controller.LoadSessionsAsync("Fixture");
        var reply = Reply<SessionMessagesResponse>(); var started = Signal();
        api.Transcript = (_, _, _, _) => { started.TrySetResult(); return reply.Task; };
        var owned = controller.SelectSessionAsync(A);
        try
        {
            await started.Task.WaitAsync(Limit);
            await controller.RefreshSessionsAsync().WaitAsync(Limit);
            Assert.Equal(1, api.SessionReads);
            reply.TrySetResult(new() { Id = A.Id, Messages = [] }); await owned.WaitAsync(Limit);
        }
        finally { reply.TrySetResult(new() { Id = A.Id, Messages = [] }); await owned.WaitAsync(Limit); }
    }

    [Fact]
    public async Task BlankContextDoesNotIssueAListRequest()
    {
        var api = new FakeApi(); using var controller = new ChatController(api);
        await controller.RefreshSessionsAsync();
        Assert.Equal(0, api.SessionReads);
    }

    [Theory]
    [InlineData(401)]
    [InlineData(403)]
    public async Task SessionEndpointRefusalRevokesCachedMutationAuthority(int status)
    {
        var api = new FakeApi(); using var controller = new ChatController(api);
        await controller.LoadSessionsAsync("Fixture");
        Assert.True(controller.Snapshot.Value.Access.CanMutate);
        string reason = "Synthetic session endpoint refusal " + status;
        api.Sessions = (_, _, _) => Task.FromException<SessionsResponse>(new ApiException((System.Net.HttpStatusCode)status, reason));
        await controller.RefreshSessionsAsync();
        Assert.False(controller.Snapshot.Value.Access.CanMutate);
        Assert.Equal(reason, controller.Snapshot.Value.Access.Reason);
        Assert.Equal(reason, controller.Snapshot.Value.SessionError);
    }

    [Fact]
    public async Task FreshPermissionDenialSurvivesAnIndependentSessionListFailure()
    {
        var api = new FakeApi(); using var controller = new ChatController(api);
        await controller.LoadSessionsAsync("Fixture");
        Assert.True(controller.Snapshot.Value.Access.CanMutate);
        var permission = Reply<MutationAccess>(); var started = Signal();
        api.Access = _ => { started.TrySetResult(); return permission.Task; };
        api.Sessions = (_, _, _) => Task.FromException<SessionsResponse>(new InvalidDataException("Synthetic session-list failure"));
        var owned = controller.RefreshSessionsAsync();
        try
        {
            await started.Task.WaitAsync(Limit);
            permission.TrySetResult(new(false, "Synthetic fresh permission denial"));
            await owned.WaitAsync(Limit);
            Assert.False(controller.Snapshot.Value.Access.CanMutate);
            Assert.Equal("Synthetic fresh permission denial", controller.Snapshot.Value.Access.Reason);
            Assert.Equal("Synthetic session-list failure", controller.Snapshot.Value.SessionError);
        }
        finally { permission.TrySetResult(MutationAccess.Unknown); await owned.WaitAsync(Limit); }
    }

    private static TaskCompletionSource Signal() => new(TaskCreationOptions.RunContinuationsAsynchronously);
    private static TaskCompletionSource<T> Reply<T>() => new(TaskCreationOptions.RunContinuationsAsynchronously);
    private static async IAsyncEnumerable<ChatEvent> Events(params ChatEvent[] items)
    {
        await Task.CompletedTask;
        foreach (var item in items) yield return item;
    }
    private static async IAsyncEnumerable<ChatEvent> WaitingEvents(Channel<ChatEvent> events, TaskCompletionSource started,
        [EnumeratorCancellation] CancellationToken cancellation)
    {
        started.TrySetResult();
        await foreach (var item in events.Reader.ReadAllAsync(cancellation)) yield return item;
    }

    private sealed class FakeApi : ICommandemP2Api
    {
        public int SessionReads, Turns;
        public Func<CancellationToken, Task<MutationAccess>> Access = _ => Task.FromResult(new MutationAccess(true, null));
        public Func<string, string, CancellationToken, Task<SessionsResponse>> Sessions = (_, _, _) => Task.FromResult(new SessionsResponse { Sessions = [A, B] });
        public Func<string, string, string, CancellationToken, Task<SessionMessagesResponse>> Transcript = (p, id, provider, _) => Task.FromResult(new SessionMessagesResponse
        { Project = p, Id = id, Provider = provider, Messages = [new() { Role = "assistant", Text = "History for " + id }] });
        public Func<ChatTurnRequest, CancellationToken, IAsyncEnumerable<ChatEvent>> Stream = (_, _) => Events(new ChatEvent { Event = "result" });
        public Task<MutationAccess> GetMutationAccessAsync(CancellationToken cancellation = default) => Access(cancellation);
        public Task<SessionsResponse> GetSessionsAsync(string project, string provider = "claude", CancellationToken cancellation = default)
        { Interlocked.Increment(ref SessionReads); return Sessions(project, provider, cancellation); }
        public Task<SessionMessagesResponse> GetSessionMessagesAsync(string project, string id, string provider = "claude", int? before = null, int? limit = null, CancellationToken cancellation = default)
            => Transcript(project, id, provider, cancellation);
        public IAsyncEnumerable<ChatEvent> SendChatTurnAsync(ChatTurnRequest request, CancellationToken cancellation = default)
        { Interlocked.Increment(ref Turns); return Stream(request, cancellation); }
        public Task<ApprovalsResponse> GetApprovalsAsync(CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<ApprovalDecisionResponse> DecideApprovalAsync(ApprovalDecisionRequest request, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<RoadmapResponse> GetRoadmapAsync(CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<StatusResponse> GetStatusAsync(CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<InboxResponse> GetInboxAsync(CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<QueueResponse> GetQueueAsync(int limit = 40, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<ProjectDetail> GetProjectAsync(string name, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<ChatOptionsResponse> GetChatOptionsAsync(string? project = null, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<DispatchResponse> KillRunAsync(string runId, CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<DispatchResponse> EnqueueAsync(string project, string task, CancellationToken cancellation = default) => throw new NotSupportedException();
    }
}
