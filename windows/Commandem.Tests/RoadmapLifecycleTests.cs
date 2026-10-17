using Commandem.Contract;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

// Expected positive controls of the existing controller. These do not establish
// a native feature RED for the new roadmap views or claim UI delivery.
public sealed class RoadmapLifecycleTests
{
    private static readonly TimeSpan Limit = TimeSpan.FromSeconds(3);

    [Fact]
    public async Task LateOldApiIgnoringCancellationCannotOverwriteTheClearedNewConnection()
    {
        var late = Reply<RoadmapResponse>();
        var previousResponse = Response("Previously loaded old connection");
        var oldApi = new RoadmapOnlyApi { Read = _ => Task.FromResult(previousResponse) };
        var nextResponse = Response("New connection");
        var nextApi = new RoadmapOnlyApi { Read = _ => Task.FromResult(nextResponse) };
        using var controller = new RoadmapController(oldApi);
        await controller.RefreshAsync().WaitAsync(Limit);
        Assert.Same(previousResponse, controller.Snapshot.Value.Roadmap);
        oldApi.Read = _ => late.Task;
        oldApi.Started = new(TaskCreationOptions.RunContinuationsAsynchronously);
        var pending = controller.RefreshAsync();
        try
        {
            await oldApi.Started.Task.WaitAsync(Limit);
            Assert.False(late.Task.IsCompleted); Assert.False(pending.IsCompleted);
            Assert.True(controller.Snapshot.Value.IsLoading);
            Assert.Same(previousResponse, controller.Snapshot.Value.Roadmap);
            controller.SetConnection(nextApi);
            Assert.True(oldApi.LastToken.IsCancellationRequested);
            Assert.Null(controller.Snapshot.Value.Roadmap);
            Assert.False(controller.Snapshot.Value.IsLoading);
            await controller.RefreshAsync().WaitAsync(Limit);
            Assert.Same(nextResponse, controller.Snapshot.Value.Roadmap);
            var current = controller.Snapshot;
            late.SetResult(Response("Retired connection"));
            await late.Task.WaitAsync(Limit); await pending.WaitAsync(Limit);
            Assert.True(oldApi.LastOperation!.IsCompletedSuccessfully);
            Assert.Same(current, controller.Snapshot);
            Assert.Equal(2, oldApi.Reads); Assert.Equal(1, nextApi.Reads);
            AssertRoadmapOnly(oldApi); AssertRoadmapOnly(nextApi);
        }
        finally
        {
            late.TrySetResult(Response("Cleanup"));
            await late.Task.WaitAsync(Limit); await pending.WaitAsync(Limit);
        }
    }

    [Fact]
    public async Task DisposedPendingReadCancelsItsTokenAndCannotPublishAfterActualSettlement()
    {
        var late = Reply<RoadmapResponse>();
        var api = new RoadmapOnlyApi { Read = _ => late.Task };
        var controller = new RoadmapController(api);
        int notifications = 0;
        controller.Changed += _ => Interlocked.Increment(ref notifications);
        var pending = controller.RefreshAsync();
        try
        {
            await api.Started.Task.WaitAsync(Limit);
            Assert.False(late.Task.IsCompleted); Assert.False(pending.IsCompleted);
            var before = controller.Snapshot;
            int beforeNotifications = Volatile.Read(ref notifications);
            controller.Dispose();
            Assert.True(api.LastToken.IsCancellationRequested);
            late.SetResult(Response("After disposal"));
            await late.Task.WaitAsync(Limit); await pending.WaitAsync(Limit);
            Assert.True(api.LastOperation!.IsCompletedSuccessfully);
            Assert.Same(before, controller.Snapshot);
            Assert.Equal(beforeNotifications, Volatile.Read(ref notifications));
            AssertRoadmapOnly(api);
        }
        finally
        {
            late.TrySetResult(Response("Cleanup"));
            await late.Task.WaitAsync(Limit); await pending.WaitAsync(Limit);
            controller.Dispose();
        }
    }

    [Fact]
    public async Task FailedReadRetainsTheExactStaleSnapshotThenRecoveryPreservesNullAndEmptyDistinctions()
    {
        var original = Response("Original");
        var api = new RoadmapOnlyApi { Read = _ => Task.FromResult(original) };
        using var controller = new RoadmapController(api);
        await controller.RefreshAsync().WaitAsync(Limit);
        Assert.True(api.LastOperation!.IsCompletedSuccessfully);
        Assert.Same(original, controller.Snapshot.Value.Roadmap);
        api.Read = _ => Task.FromException<RoadmapResponse>(new InvalidDataException("Synthetic invalid roadmap."));
        await controller.RefreshAsync().WaitAsync(Limit);
        Assert.True(api.LastOperation!.IsFaulted);
        var failed = controller.Snapshot.Value;
        Assert.Same(original, failed.Roadmap); Assert.True(failed.IsStale);
        Assert.False(failed.IsLoading); Assert.Equal("Synthetic invalid roadmap.", failed.Error);

        var missing = new RoadmapResponse { Projects = null, Missions = null, Campaigns = null };
        api.Read = _ => Task.FromResult(missing);
        await controller.RefreshAsync().WaitAsync(Limit);
        Assert.True(api.LastOperation!.IsCompletedSuccessfully);
        var recovered = controller.Snapshot.Value;
        Assert.Same(missing, recovered.Roadmap); Assert.False(recovered.IsLoading);
        Assert.False(recovered.IsStale); Assert.Null(recovered.Error);
        Assert.Null(recovered.Roadmap!.Projects); Assert.Null(recovered.Roadmap.Missions); Assert.Null(recovered.Roadmap.Campaigns);

        var empty = new RoadmapResponse { Projects = [], Missions = [], Campaigns = [] };
        api.Read = _ => Task.FromResult(empty);
        await controller.RefreshAsync().WaitAsync(Limit);
        Assert.True(api.LastOperation!.IsCompletedSuccessfully);
        var authoritativeEmpty = controller.Snapshot.Value;
        Assert.Same(empty, authoritativeEmpty.Roadmap);
        Assert.NotNull(authoritativeEmpty.Roadmap!.Projects); Assert.Empty(authoritativeEmpty.Roadmap.Projects);
        Assert.NotNull(authoritativeEmpty.Roadmap.Missions); Assert.Empty(authoritativeEmpty.Roadmap.Missions);
        Assert.NotNull(authoritativeEmpty.Roadmap.Campaigns); Assert.Empty(authoritativeEmpty.Roadmap.Campaigns);
        Assert.False(authoritativeEmpty.IsStale); Assert.Null(authoritativeEmpty.Error);
        Assert.Equal(4, api.Reads); AssertRoadmapOnly(api);
    }

    [Fact]
    public async Task RealPendingReadPublishesLoadingThenItsOwnResultWithoutPermissionOrOtherEndpointCalls()
    {
        var reply = Reply<RoadmapResponse>();
        var api = new RoadmapOnlyApi { Read = _ => reply.Task };
        using var controller = new RoadmapController(api);
        var pending = controller.RefreshAsync();
        try
        {
            await api.Started.Task.WaitAsync(Limit);
            Assert.False(reply.Task.IsCompleted); Assert.False(pending.IsCompleted);
            Assert.True(controller.Snapshot.Value.IsLoading); Assert.Null(controller.Snapshot.Value.Roadmap);
            var response = Response("Settled roadmap");
            reply.SetResult(response);
            await reply.Task.WaitAsync(Limit); await pending.WaitAsync(Limit);
            Assert.True(api.LastOperation!.IsCompletedSuccessfully);
            Assert.Same(response, controller.Snapshot.Value.Roadmap);
            Assert.False(controller.Snapshot.Value.IsLoading); Assert.False(controller.Snapshot.Value.IsStale);
            Assert.Null(controller.Snapshot.Value.Error);
            Assert.Equal(1, api.Reads); AssertRoadmapOnly(api);
        }
        finally
        {
            reply.TrySetResult(Response("Cleanup"));
            await reply.Task.WaitAsync(Limit); await pending.WaitAsync(Limit);
        }
    }

    private static void AssertRoadmapOnly(RoadmapOnlyApi api)
    {
        Assert.Equal(0, api.PermissionReads); Assert.Equal(0, api.OtherReads); Assert.Equal(0, api.Mutations);
    }
    private static RoadmapResponse Response(string title) => new()
    {
        Active = 1, MissionsDone = 0, MissionsTotal = 1,
        Projects = [new() { Project = "Synthetic project", Now = title, MissionsDone = 0, MissionsTotal = 1 }],
        Missions = [new() { Project = "Synthetic project", Id = title, Title = title, Status = "now" }], Campaigns = []
    };
    private static TaskCompletionSource<T> Reply<T>() => new(TaskCreationOptions.RunContinuationsAsynchronously);

    private sealed class RoadmapOnlyApi : ICommandemP2Api
    {
        public int Reads, PermissionReads, OtherReads, Mutations;
        public CancellationToken LastToken;
        public Task<RoadmapResponse>? LastOperation;
        public TaskCompletionSource Started = new(TaskCreationOptions.RunContinuationsAsynchronously);
        public Func<CancellationToken, Task<RoadmapResponse>> Read = _ => Task.FromResult(Response("Default synthetic"));
        public Task<RoadmapResponse> GetRoadmapAsync(CancellationToken cancellation = default)
        {
            Reads++; LastToken = cancellation; LastOperation = Read(cancellation);
            Started.TrySetResult(); return LastOperation;
        }
        public Task<MutationAccess> GetMutationAccessAsync(CancellationToken cancellation = default)
        { PermissionReads++; throw new InvalidOperationException("Unexpected permission probe."); }
        public Task<StatusResponse> GetStatusAsync(CancellationToken cancellation = default) => Other<StatusResponse>();
        public Task<InboxResponse> GetInboxAsync(CancellationToken cancellation = default) => Other<InboxResponse>();
        public Task<QueueResponse> GetQueueAsync(int limit = 40, CancellationToken cancellation = default) => Other<QueueResponse>();
        public Task<ProjectDetail> GetProjectAsync(string name, CancellationToken cancellation = default) => Other<ProjectDetail>();
        public Task<SessionsResponse> GetSessionsAsync(string project, string provider = "claude", CancellationToken cancellation = default) => Other<SessionsResponse>();
        public Task<SessionMessagesResponse> GetSessionMessagesAsync(string project, string id, string provider = "claude", int? before = null, int? limit = null, CancellationToken cancellation = default) => Other<SessionMessagesResponse>();
        public Task<ChatOptionsResponse> GetChatOptionsAsync(string? project = null, CancellationToken cancellation = default) => Other<ChatOptionsResponse>();
        public Task<ApprovalsResponse> GetApprovalsAsync(CancellationToken cancellation = default) => Other<ApprovalsResponse>();
        public IAsyncEnumerable<ChatEvent> SendChatTurnAsync(ChatTurnRequest request, CancellationToken cancellation = default)
        { Mutations++; throw new InvalidOperationException("Unexpected chat turn."); }
        public Task<ApprovalDecisionResponse> DecideApprovalAsync(ApprovalDecisionRequest request, CancellationToken cancellation = default) => Mutation<ApprovalDecisionResponse>();
        public Task<DispatchResponse> KillRunAsync(string runId, CancellationToken cancellation = default) => Mutation<DispatchResponse>();
        public Task<DispatchResponse> EnqueueAsync(string project, string task, CancellationToken cancellation = default) => Mutation<DispatchResponse>();
        private Task<T> Other<T>() { OtherReads++; throw new InvalidOperationException("Unexpected non-roadmap read."); }
        private Task<T> Mutation<T>() { Mutations++; throw new InvalidOperationException("Unexpected mutation."); }
    }
}
