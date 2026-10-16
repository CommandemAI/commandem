using Commandem.Contract;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

public sealed class ConnectionControllerTests
{
    private const string FirstToken = "synthetic-first-protected-token";
    private const string SecondToken = "synthetic-second-protected-token";
    private static Connection First() => new("https://first.invalid/prefix", FirstToken);
    private static Connection Second() => new("https://second.invalid/prefix", SecondToken);

    [Fact]
    public async Task PairExchangePreservesOldClientsUntilCurrentSecureCommit()
    {
        using var rig = new Rig(); await rig.Owner.SaveAsync(First());
        var old = rig.Active!; var reply = new TaskCompletionSource<PairingResult>(TaskCreationOptions.RunContinuationsAsynchronously);
        var pending = rig.Owner.PairAsync(new PairApi(_ => reply.Task), "https://second.invalid", "synthetic-code", "Synthetic device");
        Assert.Same(old, rig.Active); Assert.False(old.Disposed); Assert.Equal(1, rig.Store.Saves);
        reply.SetResult(Result(Second())); await pending;
        Assert.True(old.Disposed); Assert.NotSame(old, rig.Active); Assert.True(rig.Owner.Snapshot.IsConnected);
        Assert.Equal(2, rig.Store.Saves); Assert.Equal("Synthetic device", rig.Owner.Snapshot.DeviceName);
        Assert.True(rig.Events.LastIndexOf("detach") < rig.Events.LastIndexOf("save"));
        Assert.True(rig.Events.LastIndexOf("save") < rig.Events.LastIndexOf("attach"));
    }

    [Theory]
    [InlineData(false)]
    [InlineData(true)]
    public async Task ConfirmedRevokeSurvivesCanceledQueuedDeliveryForTheSameConnection(bool tokenOnly)
    {
        using var rig = new Rig(); await rig.Owner.SaveAsync(First()); var old = rig.Active!;
        var acknowledged = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        old.Revoke = _ => acknowledged.Task; rig.Delivery.Queued = true;
        using var cancellation = new CancellationTokenSource(); var revoke = rig.Owner.RevokeAsync(cancellation.Token);
        acknowledged.SetResult(); await rig.Delivery.NextQueued.Task;
        if (tokenOnly) cancellation.Cancel(); else rig.Owner.CancelPending();
        rig.Delivery.DrainOne(); await revoke;
        Assert.True(rig.Owner.Snapshot.RemoteRevocationConfirmed);
        Assert.False(rig.Owner.Snapshot.IsConnected); Assert.Null(rig.Active); Assert.True(old.Disposed);
        Assert.Equal(1, rig.Store.Forgets); Assert.False(rig.Owner.Snapshot.LocalCleanupPending);
    }

    [Fact]
    public async Task LateConfirmedRevokeCannotRemoveAReplacementConnection()
    {
        using var rig = new Rig(); await rig.Owner.SaveAsync(First()); var old = rig.Active!;
        var acknowledged = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        old.Revoke = _ => acknowledged.Task; var revoke = rig.Owner.RevokeAsync();
        rig.Owner.CancelPending(); await rig.Owner.SaveAsync(Second()); var replacement = rig.Active;
        acknowledged.SetResult(); await revoke;
        Assert.Same(replacement, rig.Active); Assert.False(replacement!.Disposed); Assert.Equal(SecondToken, rig.Store.Value!.Token);
        Assert.Equal(0, rig.Store.Forgets); Assert.False(rig.Owner.Snapshot.RemoteRevocationConfirmed);
    }

    [Fact]
    public async Task LocalForgetRetainsTheKnownConnectionWhenDeletionFails()
    {
        using var rig = new Rig(); await rig.Owner.SaveAsync(First()); var old = rig.Active!;
        rig.Store.ForgetAction = () =>
        {
            Assert.Same(old, rig.Active); Assert.False(old.Disposed);
            throw new IOException("synthetic deletion failure");
        };
        await rig.Owner.ForgetAsync();
        Assert.True(rig.Owner.Snapshot.IsConnected); Assert.Same(old, rig.Active); Assert.False(old.Disposed);
        Assert.True(rig.Owner.Snapshot.LocalCleanupPending); Assert.NotNull(rig.Store.Value);
        Assert.False(rig.Owner.Snapshot.RemoteRevocationConfirmed);
    }

    [Fact]
    public async Task ConfirmedRevokeDisconnectsEvenWhenLocalRemovalFails()
    {
        using var rig = new Rig(); await rig.Owner.SaveAsync(First()); var old = rig.Active!;
        rig.Store.ForgetAction = () => { Assert.Null(rig.Active); Assert.True(old.Disposed); throw new IOException(FirstToken); };
        await rig.Owner.RevokeAsync();
        Assert.True(rig.Owner.Snapshot.RemoteRevocationConfirmed); Assert.True(rig.Owner.Snapshot.LocalCleanupPending);
        Assert.False(rig.Owner.Snapshot.IsConnected); Assert.NotNull(rig.Store.Value);
        Assert.DoesNotContain(FirstToken, rig.Owner.Snapshot.Error!); Assert.Equal(1, old.Revokes);
        rig.Store.ForgetAction = null; await rig.Owner.ForgetAsync();
        Assert.Equal(1, old.Revokes); Assert.Null(rig.Store.Value); Assert.False(rig.Owner.Snapshot.LocalCleanupPending);
        Assert.True(rig.Owner.Snapshot.RemoteRevocationConfirmed);
    }

    [Fact]
    public async Task StaticTokenRevokeRefusalGivesSafeLocalRemovalGuidance()
    {
        using var rig = new Rig(); await rig.Owner.SaveAsync(First()); var old = rig.Active!;
        old.Revoke = _ => throw new ApiException(System.Net.HttpStatusCode.BadRequest, FirstToken);
        await rig.Owner.RevokeAsync();
        Assert.Same(old, rig.Active); Assert.False(old.Disposed); Assert.Equal(0, rig.Store.Forgets);
        Assert.False(rig.Owner.Snapshot.RemoteRevocationConfirmed);
        Assert.Contains("static", rig.Owner.Snapshot.Error!, StringComparison.OrdinalIgnoreCase);
        Assert.Contains("locally", rig.Owner.Snapshot.Error!, StringComparison.OrdinalIgnoreCase);
        Assert.DoesNotContain(FirstToken, rig.Owner.Snapshot.Error!);
    }

    [Fact]
    public async Task SuccessfulRefreshUpdatesDevicesWithoutHidingAnUnconfirmedRevoke()
    {
        using var rig = new Rig(); await rig.Owner.SaveAsync(First()); var old = rig.Active!;
        old.Revoke = _ => throw new IOException(FirstToken);
        await rig.Owner.RevokeAsync();
        string outcome = Assert.IsType<string>(rig.Owner.Snapshot.Error);
        var health = new HealthResponse { Ok=true, DeviceScope="read", Version="after-revoke" };
        var devices = new PairDevicesResponse { SchemaVersion=1, Devices=[] };
        old.Health = _ => Task.FromResult(health); old.Devices = _ => Task.FromResult(devices);
        var refreshed = new List<ConnectionSnapshot>(); rig.Owner.Changed += refreshed.Add;

        await rig.Owner.RefreshDevicesAsync();

        Assert.Equal(outcome, rig.Owner.Snapshot.Error);
        Assert.All(refreshed, state => Assert.Equal(outcome, state.Error));
        Assert.Same(health, rig.Owner.Snapshot.Health); Assert.Same(devices, rig.Owner.Snapshot.Devices);
        Assert.Same(old, rig.Active); Assert.True(rig.Owner.Snapshot.IsConnected);
        Assert.False(rig.Owner.Snapshot.RemoteRevocationConfirmed);
        Assert.Equal(1, old.Revokes); Assert.Equal(0, rig.Store.Forgets); Assert.Equal(1, rig.Store.Saves);
        Assert.DoesNotContain(FirstToken, outcome);

        old.Health = _ => throw new IOException(FirstToken);
        await rig.Owner.RefreshDevicesAsync();
        Assert.StartsWith(outcome, rig.Owner.Snapshot.Error!);
        Assert.Contains("may be stale", rig.Owner.Snapshot.Error!);
        Assert.DoesNotContain(FirstToken, rig.Owner.Snapshot.Error!);
        old.Health = _ => Task.FromResult(health);
        await rig.Owner.RefreshDevicesAsync();
        Assert.Equal(outcome, rig.Owner.Snapshot.Error);
    }

    [Fact]
    public async Task SuccessfulReadClearsAnEarlierTransientReadError()
    {
        using var rig = new Rig(); await rig.Owner.SaveAsync(First()); var old = rig.Active!;
        old.Health = _ => throw new IOException(FirstToken);
        await rig.Owner.RefreshDevicesAsync();
        Assert.NotNull(rig.Owner.Snapshot.Error); Assert.DoesNotContain(FirstToken, rig.Owner.Snapshot.Error!);
        var healthy = new HealthResponse { Ok=true, DeviceScope="read", Version="recovered" };
        old.Health = _ => Task.FromResult(healthy);

        await rig.Owner.RefreshDevicesAsync();

        Assert.Null(rig.Owner.Snapshot.Error); Assert.Same(healthy, rig.Owner.Snapshot.Health);
        Assert.Contains("refreshed", rig.Owner.Snapshot.Notice!);
        Assert.Same(old, rig.Active); Assert.True(rig.Owner.Snapshot.IsConnected);
    }

    [Fact]
    public async Task SuccessfulRefreshKeepsACanceledActionsUnknownServerOutcome()
    {
        using var rig = new Rig(); await rig.Owner.SaveAsync(First()); var old = rig.Active!;
        var response = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        old.Revoke = _ => response.Task;
        var pending = rig.Owner.RevokeAsync(); rig.Owner.CancelPending();
        string outcome = Assert.IsType<string>(rig.Owner.Snapshot.Notice);
        try
        {
            await rig.Owner.RefreshDevicesAsync();
            Assert.Equal(outcome, rig.Owner.Snapshot.Notice); Assert.Null(rig.Owner.Snapshot.Error);
            Assert.Same(old, rig.Active); Assert.False(rig.Owner.Snapshot.RemoteRevocationConfirmed);
            Assert.NotNull(rig.Owner.Snapshot.Health); Assert.NotNull(rig.Owner.Snapshot.Devices);
        }
        finally
        {
            response.SetException(new IOException(FirstToken)); await pending;
        }
        Assert.Equal(0, rig.Store.Forgets); Assert.Equal(1, old.Revokes);
    }

    [Fact]
    public async Task NewExplicitConnectionActionClearsThePriorFailedActionOutcome()
    {
        using var rig = new Rig(); await rig.Owner.SaveAsync(First()); var old = rig.Active!;
        old.Revoke = _ => throw new IOException(FirstToken);
        await rig.Owner.RevokeAsync(); Assert.NotNull(rig.Owner.Snapshot.Error);
        var updates = new List<ConnectionSnapshot>(); rig.Owner.Changed += updates.Add;

        await rig.Owner.SaveAsync(Second());

        Assert.All(updates, state => Assert.Null(state.Error));
        Assert.Null(rig.Owner.Snapshot.Error); Assert.True(rig.Owner.Snapshot.IsConnected);
        Assert.Equal(SecondToken, rig.Store.Value!.Token); Assert.True(old.Disposed);
        Assert.False(rig.Owner.Snapshot.RemoteRevocationConfirmed);
    }

    [Fact]
    public async Task CanceledQueuedPairCannotSaveOrActivateAfterManualReplacement()
    {
        using var rig = new Rig(); await rig.Owner.SaveAsync(First());
        var result = new TaskCompletionSource<PairingResult>(TaskCreationOptions.RunContinuationsAsynchronously);
        rig.Delivery.Queued = true;
        var pending = rig.Owner.PairAsync(new PairApi(_ => result.Task), "https://first.invalid", "synthetic-code", "Synthetic");
        result.SetResult(Result(new Connection("https://first.invalid", "synthetic-late-token")));
        await rig.Delivery.NextQueued.Task; rig.Owner.CancelPending(); rig.Delivery.Queued = false;
        await rig.Owner.SaveAsync(Second()); var active = rig.Active; int saves = rig.Store.Saves;
        rig.Delivery.DrainOne(); await pending;
        Assert.Equal(saves, rig.Store.Saves); Assert.Same(active, rig.Active); Assert.Equal(SecondToken, rig.Store.Value!.Token);
    }

    [Fact]
    public async Task DisposedControllerCannotPersistAResponseThatIgnoresCancellation()
    {
        var rig = new Rig(); var result = new TaskCompletionSource<PairingResult>(TaskCreationOptions.RunContinuationsAsynchronously);
        var pending = rig.Owner.PairAsync(new PairApi(_ => result.Task), "https://first.invalid", "synthetic-code", "Synthetic");
        rig.Dispose(); result.SetResult(Result(First())); await pending;
        Assert.Equal(0, rig.Store.Saves); Assert.Null(rig.Active);
    }

    [Fact]
    public async Task SameOriginAmbiguousSaveLeavesDisconnectedWithoutRollbackClaims()
    {
        using var rig = new Rig(); await rig.Owner.SaveAsync(First()); var old = rig.Active!;
        rig.Store.SaveAction = value => { rig.Store.Value = value; throw new IOException("synthetic metadata replace failure " + SecondToken); };
        await rig.Owner.SaveAsync(new Connection(First().Server.AbsoluteUri, SecondToken));
        Assert.Null(rig.Active); Assert.True(old.Disposed); Assert.False(rig.Owner.Snapshot.IsConnected);
        Assert.True(rig.Owner.Snapshot.PersistenceUncertain); Assert.True(rig.Owner.Snapshot.LocalCleanupPending);
        Assert.Equal(SecondToken, rig.Store.Value!.Token); Assert.Equal(0, rig.Store.Forgets);
        Assert.Contains("may have changed", rig.Owner.Snapshot.Error!); Assert.DoesNotContain(SecondToken, rig.Owner.Snapshot.Error!);
    }

    [Fact]
    public async Task FailedPairExchangeKeepsSuccessfulExistingConnection()
    {
        using var rig = new Rig(); await rig.Owner.SaveAsync(First()); var old = rig.Active;
        await rig.Owner.PairAsync(new PairApi(_ => throw new IOException(FirstToken)), "https://second.invalid", "synthetic-code", "Synthetic");
        Assert.Same(old, rig.Active); Assert.True(rig.Owner.Snapshot.IsConnected); Assert.Equal(1, rig.Store.Saves);
        Assert.DoesNotContain(FirstToken, rig.Owner.Snapshot.Error!);
    }

    [Fact]
    public async Task PublicSnapshotsAndDiagnosticsDoNotExposeEitherCredential()
    {
        using var rig = new Rig(); var events = new List<ConnectionSnapshot>(); rig.Owner.Changed += events.Add;
        await rig.Owner.SaveAsync(First()); await rig.Owner.PairAsync(new PairApi(_ => Task.FromResult(Result(Second()))), "https://second.invalid", "synthetic-code", "Synthetic");
        foreach (var state in events)
        {
            string serialized = System.Text.Json.JsonSerializer.Serialize(state);
            foreach (string secret in new[] { FirstToken, SecondToken, "synthetic-code" })
            { Assert.DoesNotContain(secret, serialized); Assert.DoesNotContain(secret, state.ToString()); }
        }
        Assert.DoesNotContain(SecondToken, rig.LastLease!.ToString());
    }

    private static PairingResult Result(Connection connection) => new(connection, "Synthetic device", "read", true);
    private sealed class PairApi(Func<CancellationToken, Task<PairingResult>> pair) : IPairingApi
    {
        public Task<PairingResult> PairAsync(string server, string code, string deviceName, bool allowHttp, CancellationToken cancellation = default) => pair(cancellation);
    }
    private sealed class Store(List<string> events) : IConnectionPersistence
    {
        public Connection? Value; public int Saves, Forgets;
        public Action<Connection>? SaveAction; public Action? ForgetAction;
        public Connection? Load() => Value;
        public void Save(Connection value) { Saves++; events.Add("save"); if (SaveAction is not null) SaveAction(value); else Value = value; }
        public void Forget() { Forgets++; events.Add("forget"); ForgetAction?.Invoke(); Value = null; }
    }
    private sealed class Delivery
    {
        public bool Queued; private readonly Queue<(Action Action, TaskCompletionSource Done)> queue = new();
        public TaskCompletionSource NextQueued { get; } = new(TaskCreationOptions.RunContinuationsAsynchronously);
        public Task Run(Action action)
        {
            if (!Queued) { action(); return Task.CompletedTask; }
            var done = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
            lock(queue) queue.Enqueue((action, done)); NextQueued.TrySetResult(); return done.Task;
        }
        public void DrainOne() { (Action Action, TaskCompletionSource Done) item; lock(queue) item=queue.Dequeue(); try { item.Action(); item.Done.SetResult(); } catch (Exception error) { item.Done.SetException(error); } }
    }
    private sealed class Rig : IDisposable
    {
        public readonly List<string> Events = []; public readonly Store Store; public readonly Delivery Delivery = new();
        public readonly ConnectionController Owner; public FakeClients? Active; public ConnectionLease? LastLease;
        public Rig()
        {
            Store = new(Events);
            Owner = new(Store, _ => { var fake = new FakeClients(); return LastLease = new(fake, fake, fake); }, lease => { Events.Add(lease is null ? "detach" : "attach"); Active = lease?.Devices as FakeClients; }, Delivery.Run);
        }
        public void Dispose() => Owner.Dispose();
    }
    private sealed class FakeClients : ICommandemP2Api, IDeviceManagementApi, IDisposable
    {
        public bool Disposed; public int Revokes;
        public Func<CancellationToken, Task> Revoke = _ => Task.CompletedTask;
        public Func<CancellationToken, Task<HealthResponse>> Health = _ => Task.FromResult(new HealthResponse { Ok=true, DeviceScope="read" });
        public Func<CancellationToken, Task<PairDevicesResponse>> Devices = _ => Task.FromResult(new PairDevicesResponse { SchemaVersion=1, Devices=[] });
        public void Dispose() => Disposed = true;
        public Task RevokeCurrentAsync(CancellationToken cancellation = default) { Revokes++; return Revoke(cancellation); }
        public Task<HealthResponse> GetHealthAsync(CancellationToken cancellation = default) => Health(cancellation);
        public Task<PairDevicesResponse> GetDevicesAsync(CancellationToken cancellation = default) => Devices(cancellation);
        public Task<StatusResponse> GetStatusAsync(CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<InboxResponse> GetInboxAsync(CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<MutationAccess> GetMutationAccessAsync(CancellationToken cancellation = default) => throw new NotSupportedException();
        public Task<QueueResponse> GetQueueAsync(int limit=40,CancellationToken cancellation=default)=>throw new NotSupportedException();
        public Task<ProjectDetail> GetProjectAsync(string name,CancellationToken cancellation=default)=>throw new NotSupportedException();
        public Task<SessionsResponse> GetSessionsAsync(string project,string provider="claude",CancellationToken cancellation=default)=>throw new NotSupportedException();
        public Task<SessionMessagesResponse> GetSessionMessagesAsync(string project,string id,string provider="claude",int? before=null,int? limit=null,CancellationToken cancellation=default)=>throw new NotSupportedException();
        public Task<ChatOptionsResponse> GetChatOptionsAsync(string? project=null,CancellationToken cancellation=default)=>throw new NotSupportedException();
        public IAsyncEnumerable<ChatEvent> SendChatTurnAsync(ChatTurnRequest request,CancellationToken cancellation=default)=>throw new NotSupportedException();
        public Task<ApprovalsResponse> GetApprovalsAsync(CancellationToken cancellation=default)=>throw new NotSupportedException();
        public Task<ApprovalDecisionResponse> DecideApprovalAsync(ApprovalDecisionRequest request,CancellationToken cancellation=default)=>throw new NotSupportedException();
        public Task<RoadmapResponse> GetRoadmapAsync(CancellationToken cancellation=default)=>throw new NotSupportedException();
        public Task<DispatchResponse> KillRunAsync(string runId,CancellationToken cancellation=default)=>throw new NotSupportedException();
        public Task<DispatchResponse> EnqueueAsync(string project,string task,CancellationToken cancellation=default)=>throw new NotSupportedException();
    }
}
