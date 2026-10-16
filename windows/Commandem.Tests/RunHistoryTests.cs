using System.Net;
using System.Runtime.CompilerServices;
using Commandem.Contract;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

public sealed class RunHistoryTests
{
    private static readonly TimeSpan Limit = TimeSpan.FromSeconds(3);
    private const string Secret = "synthetic-private-run-error";

    [Fact]
    public async Task QueueReadKeepsEveryPhaseAndOptionalFieldWithoutReadingMutationAuthority()
    {
        string[] phases = ["running", "planned", "executed", "failed", "queued", "planning", "awaiting-approval",
            "awaiting_context_review", "executing", "waiting_quota", "done", "killed", "future_phase"];
        var rows = phases.Select((phase, index) => Row("opaque /+?#日本:" + index, phase)).ToList();
        rows.AddRange(Enumerable.Range(0, 30).Select(index => Row("active:" + index, "executing")));
        var rich = rows[0] with
        {
            Kind = "orchestrate", Account = "synthetic-profile", Err = "summary error", OutTokens = 123,
            StartedAt = "2026-10-16T12:00:00Z", Live = "summary live", Node = "node:opaque",
            SwarmId = "swarm:opaque", SwarmWorker = "worker:opaque"
        };
        rows[0] = rich;
        var receipt = Receipt("receipt task") with { Turns = 2, CostUsd = 0.25, DurationS = 12,
            Branch = "branch:opaque", DiffStat = "2 files changed", Graded = "pass" };
        var readiness = new Readiness { Status = "unknown", Provider = "synthetic", Reason = "not checked", ObservedAt = "2026-10-16T12:00:00Z" };
        var response = new QueueResponse { Runs = rows, Receipts = [receipt], Total = 1234,
            Counts = new() { ["executing"] = 31, ["future_phase"] = 1 }, Readiness = readiness };
        var api = new FakeApi { Queue = (_, _) => Task.FromResult(response) };
        using var history = new RunHistoryController(api);
        await history.RefreshAsync();
        var state = history.Snapshot.Value;
        Assert.True(state.HasLoaded); Assert.False(state.IsLoading); Assert.False(state.IsStale); Assert.Null(state.Error);
        Assert.Equal(43, state.Queue!.Runs!.Count); Assert.Equal(phases, state.Queue.Runs.Take(phases.Length).Select(row => row.Phase));
        Assert.Same(rich, state.Queue.Runs[0]); Assert.Same(receipt, Assert.Single(state.Queue.Receipts!));
        Assert.Same(readiness, state.Queue.Readiness); Assert.Equal(1234, state.Queue.Total); Assert.Equal(1, state.Queue.Counts!["future_phase"]);
        Assert.NotSame(rows, state.Queue.Runs); Assert.NotSame(response.Counts, state.Queue.Counts);
        Assert.Equal([20], api.RequestedLimits); Assert.Equal(20, state.LoadedLimit);
        Assert.Equal(0, api.OtherReads); Assert.Equal(0, api.Mutations);
    }

    [Fact]
    public async Task NullCollectionsAndMissingMetadataStayDifferentFromAnAuthoritativeEmptyList()
    {
        var api = new FakeApi { Queue = (_, _) => Task.FromResult(new QueueResponse { Runs = null, Receipts = null }) };
        using var history = new RunHistoryController(api);
        Assert.False(history.Snapshot.Value.HasLoaded); Assert.Null(history.Snapshot.Value.Queue);
        await history.RefreshAsync(); var missing = history.Snapshot.Value;
        Assert.True(missing.HasLoaded); Assert.Null(missing.Queue!.Runs); Assert.Null(missing.Queue.Receipts);
        Assert.Null(missing.Queue.Total); Assert.Null(missing.Queue.Counts); Assert.Empty(missing.VisibleRuns); Assert.False(missing.CanLoadMore);
        api.Queue = (_, _) => Task.FromResult(new QueueResponse { Runs = [], Receipts = [], Total = 0 });
        await history.RefreshAsync(); var empty = history.Snapshot.Value;
        Assert.NotNull(empty.Queue!.Runs); Assert.Empty(empty.Queue.Runs); Assert.NotNull(empty.Queue.Receipts);
        Assert.Equal(0, empty.Queue.Total); Assert.Null(empty.Queue.Counts); Assert.False(empty.CanLoadMore);
    }

    [Fact]
    public async Task GrowingLimitReplacesSnapshotsInTwentyRunStepsAndStopsAtFiveHundred()
    {
        var api = new FakeApi { Queue = (limit, _) => Task.FromResult(Queue(Row("snapshot:" + limit), total: 900)) };
        using var history = new RunHistoryController(api); await history.RefreshAsync();
        while (history.Snapshot.Value.CanLoadMore) await history.LoadMoreAsync();
        Assert.Equal(Enumerable.Range(1, 25).Select(index => index * 20), api.RequestedLimits);
        var final = history.Snapshot.Value;
        Assert.Equal(500, final.Limit); Assert.Equal(500, final.LoadedLimit); Assert.False(final.CanLoadMore);
        Assert.Equal("snapshot:500", Assert.Single(final.Queue!.Runs!).RunId);
        await history.LoadMoreAsync(); Assert.Equal(25, api.RequestedLimits.Count);
        await history.RefreshAsync(); Assert.Equal(500, api.RequestedLimits[^1]);
    }

    [Fact]
    public async Task MissingTotalPermitsALargerBoundedRequestWithoutInventingARemainder()
    {
        var api = new FakeApi { Queue = (_, _) => Task.FromResult(Queue(Row("one"))) };
        using var history = new RunHistoryController(api); await history.RefreshAsync();
        Assert.True(history.Snapshot.Value.CanLoadMore); Assert.Null(history.Snapshot.Value.Queue!.Total);
        await history.LoadMoreAsync(); Assert.Equal([20, 40], api.RequestedLimits);
        Assert.Null(history.Snapshot.Value.Queue!.Total); Assert.Null(history.Snapshot.Value.Queue.Counts);
    }

    [Fact]
    public async Task NegativeOptionalTotalStaysUnknownForBoundedGrowthWithoutBecomingZero()
    {
        var api = new FakeApi { Queue = (_, _) => Task.FromResult(Queue(Row("one"), total: -1)) };
        using var history = new RunHistoryController(api); await history.RefreshAsync();
        Assert.Equal(-1, history.Snapshot.Value.Queue!.Total); Assert.True(history.Snapshot.Value.CanLoadMore);
        await history.LoadMoreAsync(); Assert.Equal([20, 40], api.RequestedLimits);
        Assert.Equal(40, history.Snapshot.Value.LoadedLimit); Assert.Equal(-1, history.Snapshot.Value.Queue!.Total);
    }

    [Fact]
    public async Task FailedLargerRequestKeepsItsLastSuccessfulLimitAndSnapshot()
    {
        var api = new FakeApi(); using var history = new RunHistoryController(api); await history.RefreshAsync();
        var queue = history.Snapshot.Value.Queue;
        api.Queue = (_, _) => throw new IOException(Secret);
        await history.LoadMoreAsync(); var state = history.Snapshot.Value;
        Assert.Equal(40, state.Limit); Assert.Equal(20, state.LoadedLimit); Assert.Same(queue, state.Queue);
        Assert.True(state.IsStale); Assert.DoesNotContain(Secret, state.Error!);
        api.Queue = (limit, _) => Task.FromResult(Queue(Row("recovered:" + limit), total: 999));
        await history.RefreshAsync(); Assert.Equal(40, history.Snapshot.Value.LoadedLimit);
        Assert.False(history.Snapshot.Value.IsStale); Assert.Null(history.Snapshot.Value.Error);
    }

    [Fact]
    public async Task DuplicateRefreshAndLoadMoreDoNotStartAnotherReadDuringTheSameOperation()
    {
        var reply = Reply<QueueResponse>(); var api = new FakeApi { Queue = (_, _) => reply.Task };
        using var history = new RunHistoryController(api); var pending = history.RefreshAsync();
        try
        {
            await api.Started.Task.WaitAsync(Limit);
            await history.RefreshAsync().WaitAsync(Limit); await history.LoadMoreAsync().WaitAsync(Limit);
            Assert.Equal([20], api.RequestedLimits); Assert.True(history.Snapshot.Value.IsLoading);
        }
        finally { reply.TrySetResult(Queue(Row("settled"))); await pending.WaitAsync(Limit); }
    }

    [Fact]
    public async Task ExactCurrentRunSelectionSurvivesReorderByUniqueOpaqueIdWithoutChoosingASameTaskNeighbor()
    {
        var first = Row("opaque/one?+", task: "same task"); var second = Row("opaque/two?+", task: "same task");
        var api = new FakeApi { Queue = (_, _) => Task.FromResult(new QueueResponse { Runs = [first, second], Receipts = [] }) };
        using var history = new RunHistoryController(api); await history.RefreshAsync(); var initial = history.Snapshot;
        Assert.False(history.SelectRun(first with { }, initial.Generation, api));
        Assert.False(history.SelectRun(first, initial.Generation - 1, api));
        Assert.False(history.SelectRun(first, initial.Generation, new FakeApi()));
        Assert.True(history.SelectRun(second, initial.Generation, api));
        var updatedSecond = second with { Live = "second marker" }; var updatedFirst = first with { Live = "first marker" };
        api.Queue = (_, _) => Task.FromResult(new QueueResponse { Runs = [updatedSecond, updatedFirst], Receipts = [] });
        await history.RefreshAsync(); var reordered = history.Snapshot;
        Assert.Same(updatedSecond, reordered.Value.SelectedRun); Assert.Null(reordered.Value.SelectedReceipt);
        Assert.False(history.SelectRun(second, reordered.Generation, api));
        api.Queue = (_, _) => Task.FromResult(Queue(updatedFirst)); await history.RefreshAsync();
        Assert.Null(history.Snapshot.Value.SelectedRun); Assert.Contains("absent", history.Snapshot.Value.SelectionNotice!);
    }

    [Fact]
    public async Task AmbiguousOpaqueIdsRemainVisibleButCannotAcquireSelection()
    {
        var row = Row("duplicate"); var api = new FakeApi { Queue = (_, _) => Task.FromResult(Queue(row)) };
        using var history = new RunHistoryController(api); await history.RefreshAsync();
        Assert.True(history.SelectRun(row, history.Snapshot.Generation, api));
        var duplicate = row with { Live = "different row" };
        api.Queue = (_, _) => Task.FromResult(new QueueResponse { Runs = [row, duplicate], Receipts = [] }); await history.RefreshAsync();
        Assert.Equal(2, history.Snapshot.Value.Queue!.Runs!.Count); Assert.Null(history.Snapshot.Value.SelectedRun);
        Assert.Contains("ambiguous", history.Snapshot.Value.SelectionNotice!);
        Assert.False(history.SelectRun(row, history.Snapshot.Generation, api));
        Assert.False(history.SelectRun(duplicate, history.Snapshot.Generation, api));
    }

    [Fact]
    public async Task ReceiptUsesOnlyCurrentObjectIdentityAndRefreshClearsItWithoutAttachingItToAMatchingRun()
    {
        var run = Row("exact-run", task: "same task"); var receipt = Receipt("same task");
        var api = new FakeApi { Queue = (_, _) => Task.FromResult(new QueueResponse { Runs = [run], Receipts = [receipt] }) };
        using var history = new RunHistoryController(api); await history.RefreshAsync(); var snapshot = history.Snapshot;
        Assert.True(history.SelectRun(run, snapshot.Generation, api));
        Assert.False(history.SelectReceipt(receipt with { }, snapshot.Generation, api));
        Assert.False(history.SelectReceipt(receipt, snapshot.Generation - 1, api));
        Assert.False(history.SelectReceipt(receipt, snapshot.Generation, new FakeApi()));
        Assert.True(history.SelectReceipt(receipt, snapshot.Generation, api));
        Assert.Same(receipt, history.Snapshot.Value.SelectedReceipt); Assert.Null(history.Snapshot.Value.SelectedRun);
        await history.RefreshAsync(); var next = history.Snapshot;
        Assert.Null(next.Value.SelectedReceipt); Assert.Null(next.Value.SelectedRun);
        Assert.Contains("no stable run identity", next.Value.SelectionNotice!);
        Assert.False(history.SelectReceipt(receipt, snapshot.Generation, api));
        Assert.True(history.SelectRun(run, next.Generation, api)); Assert.Null(history.Snapshot.Value.SelectedReceipt);
    }

    [Fact]
    public async Task ReceiptChosenFromTheDisplayedSnapshotDuringAReadIsAlsoClearedWhenThatReadCompletes()
    {
        var api = new FakeApi(); using var history = new RunHistoryController(api); await history.RefreshAsync();
        var receipt = history.Snapshot.Value.Queue!.Receipts![0]; var reply = Reply<QueueResponse>(); api.Queue = (_, _) => reply.Task;
        var pending = history.RefreshAsync();
        try
        {
            Assert.True(history.SelectReceipt(receipt, history.Snapshot.Generation, api));
            reply.SetResult(Queue(Row("refreshed"))); await pending.WaitAsync(Limit);
            Assert.Null(history.Snapshot.Value.SelectedReceipt); Assert.Null(history.Snapshot.Value.SelectedRun);
            Assert.Contains("no stable run identity", history.Snapshot.Value.SelectionNotice!);
            Assert.False(history.SelectReceipt(receipt, history.Snapshot.Generation, api));
        }
        finally { reply.TrySetResult(Queue()); await pending.WaitAsync(Limit); }
    }

    [Fact]
    public async Task BlankRunIdentityRemainsVisibleWithoutAcquiringSelectionOrStopAuthority()
    {
        var row = Row(" "); var api = new FakeApi { Queue = (_, _) => Task.FromResult(Queue(row)) };
        using var history = new RunHistoryController(api); await history.RefreshAsync();
        Assert.Same(row, Assert.Single(history.Snapshot.Value.VisibleRuns));
        Assert.False(history.SelectRun(row, history.Snapshot.Generation, api)); Assert.False(RunHistoryController.CanStopRun(row));
    }

    [Theory]
    [InlineData(false)]
    [InlineData(true)]
    public async Task CallerCancellationAndPageLeaveKeepTheGoodSnapshotAndRejectLateDelivery(bool leavePage)
    {
        var api = new FakeApi(); using var history = new RunHistoryController(api); await history.RefreshAsync();
        var selected = history.Snapshot.Value.Queue!.Runs![0]; history.SelectRun(selected, history.Snapshot.Generation, api);
        history.SetFilter("initial"); var good = history.Snapshot.Value;
        var reply = Reply<QueueResponse>(); api.Queue = (_, _) => reply.Task;
        using var cancellation = new CancellationTokenSource(); var pending = history.RefreshAsync(cancellation.Token);
        var operation = api.LastOperation!;
        try
        {
            if (leavePage) history.CancelRefresh(); else cancellation.Cancel();
            await pending.WaitAsync(Limit); var after = history.Snapshot;
            Assert.True(api.LastToken.IsCancellationRequested); Assert.Same(good.Queue, after.Value.Queue);
            Assert.Same(selected, after.Value.SelectedRun); Assert.Equal(good.Filter, after.Value.Filter);
            Assert.False(after.Value.IsLoading); Assert.Null(after.Value.Error);
            reply.SetResult(Queue(Row("late"))); await operation.WaitAsync(Limit); await Task.Yield();
            Assert.Same(after, history.Snapshot);
        }
        finally { reply.TrySetResult(Queue()); await operation.WaitAsync(Limit); await pending.WaitAsync(Limit); }
    }

    [Fact]
    public async Task CanceledLowerLimitOperationActuallySettlesWithoutReplacingTheHigherLimitSnapshot()
    {
        var api = new FakeApi(); using var history = new RunHistoryController(api); await history.RefreshAsync();
        var reply = Reply<QueueResponse>(); api.Queue = (_, _) => reply.Task;
        var pending = history.RefreshAsync(); var operation = api.LastOperation!;
        try
        {
            history.CancelRefresh(); await pending.WaitAsync(Limit);
            api.Queue = (limit, _) => Task.FromResult(Queue(Row("new-limit:" + limit), total: 999));
            await history.LoadMoreAsync(); var current = history.Snapshot;
            Assert.Equal(40, current.Value.LoadedLimit); Assert.Equal([20, 20, 40], api.RequestedLimits);
            reply.SetResult(Queue(Row("retired-limit:20"))); await operation.WaitAsync(Limit); await Task.Yield();
            Assert.Same(current, history.Snapshot); Assert.Equal("new-limit:40", Assert.Single(current.Value.Queue!.Runs!).RunId);
        }
        finally { reply.TrySetResult(Queue()); await operation.WaitAsync(Limit); await pending.WaitAsync(Limit); }
    }

    [Fact]
    public async Task OldApiIgnoringCancellationCannotReplaceTheNewConnectionsHealthyStateOrSelection()
    {
        var reply = Reply<QueueResponse>(); var old = new FakeApi { Queue = (_, _) => reply.Task }; var next = new FakeApi();
        using var history = new RunHistoryController(old); var pending = history.RefreshAsync(); var operation = old.LastOperation!;
        try
        {
            history.SetConnection(next); Assert.True(old.LastToken.IsCancellationRequested);
            Assert.False(history.Snapshot.Value.HasLoaded); Assert.Null(history.Snapshot.Value.Queue);
            Assert.Equal(20, history.Snapshot.Value.Limit); await history.RefreshAsync();
            var row = history.Snapshot.Value.Queue!.Runs![0]; history.SelectRun(row, history.Snapshot.Generation, next);
            var current = history.Snapshot; reply.SetResult(Queue(Row("old-api")));
            await operation.WaitAsync(Limit); await pending.WaitAsync(Limit);
            Assert.Same(current, history.Snapshot); Assert.Same(row, current.Value.SelectedRun);
            Assert.False(history.SelectRun(row, current.Generation, old));
        }
        finally { reply.TrySetResult(Queue()); await operation.WaitAsync(Limit); await pending.WaitAsync(Limit); }
    }

    [Theory]
    [InlineData(401)]
    [InlineData(403)]
    [InlineData(503)]
    public async Task RefusalRetainsStaleDataAndRecoveryClearsTheSanitizedError(int status)
    {
        var api = new FakeApi(); using var history = new RunHistoryController(api); await history.RefreshAsync();
        var good = history.Snapshot.Value.Queue; api.Queue = (_, _) => throw new ApiException((HttpStatusCode)status, Secret);
        await history.RefreshAsync(); var failed = history.Snapshot.Value;
        Assert.Same(good, failed.Queue); Assert.True(failed.HasLoaded); Assert.True(failed.IsStale); Assert.False(failed.IsLoading);
        Assert.DoesNotContain(Secret, failed.Error!);
        if (status == 401) Assert.Contains("connection", failed.Error!);
        else if (status == 403) Assert.Contains("not allowed", failed.Error!);
        else Assert.Contains("could not", failed.Error!);
        api.Queue = (_, _) => Task.FromResult(Queue(Row("recovered"))); await history.RefreshAsync();
        Assert.Equal("recovered", Assert.Single(history.Snapshot.Value.Queue!.Runs!).RunId);
        Assert.False(history.Snapshot.Value.IsStale); Assert.Null(history.Snapshot.Value.Error);
    }

    [Fact]
    public async Task InitialFailureIsNotAnEmptySnapshotAndUpstreamCancellationIsNotOurDeadline()
    {
        var api = new FakeApi { Queue = (_, token) =>
        {
            Assert.False(token.IsCancellationRequested);
            return Task.FromException<QueueResponse>(new OperationCanceledException(Secret));
        } };
        using var history = new RunHistoryController(api); await history.RefreshAsync(); var state = history.Snapshot.Value;
        Assert.False(state.HasLoaded); Assert.Null(state.Queue); Assert.False(state.IsLoading); Assert.False(state.IsStale);
        Assert.Contains("could not", state.Error!); Assert.DoesNotContain("deadline", state.Error!); Assert.DoesNotContain(Secret, state.Error!);
    }

    [Theory]
    [InlineData(false)]
    [InlineData(true)]
    public async Task NullRowsRefuseTheWholeSnapshotAndKeepTheLastGoodState(bool receipt)
    {
        var api = new FakeApi(); using var history = new RunHistoryController(api); await history.RefreshAsync(); var good = history.Snapshot.Value.Queue;
        api.Queue = (_, _) => Task.FromResult(receipt ? new QueueResponse { Runs = [], Receipts = [null!] }
            : new QueueResponse { Runs = [null!], Receipts = [] });
        await history.RefreshAsync(); Assert.Same(good, history.Snapshot.Value.Queue);
        Assert.True(history.Snapshot.Value.IsStale); Assert.Contains("invalid", history.Snapshot.Value.Error!);
    }

    [Fact]
    public async Task OwnDeadlineBoundsAnIgnoringApiAndTheActualOperationIsSettledSeparately()
    {
        var reply = Reply<QueueResponse>(); var api = new FakeApi { Queue = (_, _) => reply.Task };
        using var history = new RunHistoryController(api, TimeSpan.FromMilliseconds(25));
        try
        {
            await history.RefreshAsync().WaitAsync(Limit);
            Assert.True(api.LastToken.IsCancellationRequested); Assert.Equal([20], api.RequestedLimits);
            Assert.False(history.Snapshot.Value.HasLoaded); Assert.False(history.Snapshot.Value.IsLoading);
            Assert.Contains("deadline", history.Snapshot.Value.Error!);
        }
        finally { reply.TrySetResult(Queue()); await api.LastOperation!.WaitAsync(Limit); }
    }

    [Theory]
    [InlineData(0)]
    [InlineData(-1)]
    [InlineData(30001)]
    public void DeadlineMustBePositiveAndAtMostThirtySeconds(int milliseconds) =>
        Assert.Throws<ArgumentOutOfRangeException>(() => new RunHistoryController(readTimeout: TimeSpan.FromMilliseconds(milliseconds)));

    [Fact]
    public async Task DisposalCancelsTheReadAndLateActualSettlementPublishesNoEvents()
    {
        var reply = Reply<QueueResponse>(); var api = new FakeApi { Queue = (_, _) => reply.Task };
        var history = new RunHistoryController(api); var events = new List<P2Snapshot<RunHistoryState>>(); history.Changed += events.Add;
        var pending = history.RefreshAsync(); var operation = api.LastOperation!;
        try
        {
            history.Dispose(); int count = events.Count; Assert.True(api.LastToken.IsCancellationRequested);
            reply.SetResult(Queue(Row("disposed"))); await operation.WaitAsync(Limit); await pending.WaitAsync(Limit);
            Assert.Equal(count, events.Count); Assert.False(history.Snapshot.Value.HasLoaded);
        }
        finally { reply.TrySetResult(Queue()); await operation.WaitAsync(Limit); await pending.WaitAsync(Limit); history.Dispose(); }
    }

    [Fact]
    public async Task DisconnectedAndAlreadyCanceledReadsDoNotInventAnEmptySuccess()
    {
        using var history = new RunHistoryController(); await history.RefreshAsync(); await history.LoadMoreAsync();
        Assert.False(history.Snapshot.Value.HasLoaded); Assert.Null(history.Snapshot.Value.Queue);
        var api = new FakeApi(); history.SetConnection(api); using var cancellation = new CancellationTokenSource(); cancellation.Cancel();
        await history.RefreshAsync(cancellation.Token); Assert.Empty(api.RequestedLimits);
        await history.RefreshAsync(); history.SetConnection(null);
        Assert.Null(history.Snapshot.Value.Queue); Assert.Null(history.Snapshot.Value.SelectedRun); Assert.Null(history.Snapshot.Value.LoadedLimit);
    }

    [Theory]
    [InlineData("running", true)]
    [InlineData("planned", true)]
    [InlineData("queued", true)]
    [InlineData("planning", true)]
    [InlineData("awaiting-approval", true)]
    [InlineData("awaiting_context_review", true)]
    [InlineData("executing", true)]
    [InlineData("waiting_quota", true)]
    [InlineData("done", false)]
    [InlineData("failed", false)]
    [InlineData("killed", false)]
    [InlineData("executed", false)]
    [InlineData("future_phase", false)]
    [InlineData("EXECUTING", false)]
    [InlineData("", false)]
    public void StopEligibilityUsesOnlyKnownExactActivePhases(string phase, bool expected) =>
        Assert.Equal(expected, RunHistoryController.CanStopRun(Row("run", phase)));

    [Fact]
    public void BlankIdentityAndMissingRunCannotAcquireStopEligibility()
    {
        Assert.False(RunHistoryController.CanStopRun(null)); Assert.False(RunHistoryController.CanStopRun(Row(" ", "executing")));
    }

    [Fact]
    public async Task LocalFilterAndHistoryOperationsPreserveActualChatHistoryDraftAndUncertainRetryIdentity()
    {
        var api = new FakeApi { AllowSyntheticTurn = true }; using var chat = new ChatController(api);
        await chat.LoadSessionsAsync("Selected project");
        await chat.SelectSessionAsync(new ChatSession { Id = "session", Provider = "claude", SourceProject = "Actual workbench" });
        chat.SetDraft("Uncertain synthetic turn"); await chat.SendAsync(); var before = chat.Snapshot;
        Assert.True(before.Value.CanRetry); Assert.NotNull(before.Value.AttemptKey); Assert.Single(before.Value.Messages);
        int reads = api.OtherReads, mutations = api.Mutations;
        using var history = new RunHistoryController(api); await history.RefreshAsync(); var row = history.Snapshot.Value.Queue!.Runs![0];
        Assert.True(history.SelectRun(row, history.Snapshot.Generation, api)); history.SetFilter("no matches");
        Assert.Empty(history.Snapshot.Value.VisibleRuns); Assert.Same(row, history.Snapshot.Value.SelectedRun);
        history.SetFilter(" INITIAL "); Assert.Single(history.Snapshot.Value.VisibleRuns); await history.LoadMoreAsync();
        var receipt = history.Snapshot.Value.Queue!.Receipts![0]; history.SelectReceipt(receipt, history.Snapshot.Generation, api);
        await history.RefreshAsync(); Assert.Same(before, chat.Snapshot);
        Assert.Equal(reads, api.OtherReads); Assert.Equal(mutations, api.Mutations);
    }

    private static RunRow Row(string id, string phase = "executing", string task = "same task") =>
        new() { RunId = id, Project = "same project", Task = task, Phase = phase };
    private static ReceiptSummary Receipt(string task) => new()
    { Project = "same project", Task = task, Kind = "autopilot", Reason = "done", FinishedAt = DateTimeOffset.Parse("2026-10-16T12:00:00Z") };
    private static QueueResponse Queue(RunRow? row = null, int? total = null) => new()
    { Runs = row is null ? [] : [row], Receipts = [Receipt("same task")], Total = total };
    private static TaskCompletionSource<T> Reply<T>() => new(TaskCreationOptions.RunContinuationsAsynchronously);

    private sealed class FakeApi : ICommandemP2Api
    {
        public readonly List<int> RequestedLimits = [];
        public int OtherReads, Mutations;
        public bool AllowSyntheticTurn;
        public CancellationToken LastToken;
        public Task<QueueResponse>? LastOperation;
        public TaskCompletionSource Started = new(TaskCreationOptions.RunContinuationsAsynchronously);
        public Func<int, CancellationToken, Task<QueueResponse>> Queue = (_, _) => Task.FromResult(RunHistoryTests.Queue(Row("initial"), 999));
        public Task<QueueResponse> GetQueueAsync(int limit = 40, CancellationToken cancellation = default)
        { RequestedLimits.Add(limit); LastToken = cancellation; Started.TrySetResult(); return LastOperation = Queue(limit, cancellation); }
        public Task<MutationAccess> GetMutationAccessAsync(CancellationToken cancellation = default)
        { OtherReads++; return Task.FromResult(new MutationAccess(AllowSyntheticTurn, "Read-only synthetic device.")); }
        public Task<SessionsResponse> GetSessionsAsync(string project, string provider = "claude", CancellationToken cancellation = default)
        { OtherReads++; return Task.FromResult(new SessionsResponse { Sessions = [] }); }
        public Task<SessionMessagesResponse> GetSessionMessagesAsync(string project, string id, string provider = "claude", int? before = null, int? limit = null, CancellationToken cancellation = default)
        { OtherReads++; return Task.FromResult(new SessionMessagesResponse { Id = id, Messages = [new() { Role = "assistant", Text = "Existing history" }] }); }
        public async IAsyncEnumerable<ChatEvent> SendChatTurnAsync(ChatTurnRequest request, [EnumeratorCancellation] CancellationToken cancellation = default)
        { Mutations++; if (!AllowSyntheticTurn) throw new InvalidOperationException("Unexpected mutation."); await Task.CompletedTask; yield return new() { Event = "delta", Text = "Unfinished synthetic reply" }; }
        public Task<ApprovalDecisionResponse> DecideApprovalAsync(ApprovalDecisionRequest request, CancellationToken cancellation = default)
        { Mutations++; throw new InvalidOperationException("Unexpected mutation."); }
        public Task<DispatchResponse> KillRunAsync(string runId, CancellationToken cancellation = default)
        { Mutations++; throw new InvalidOperationException("Unexpected mutation."); }
        public Task<DispatchResponse> EnqueueAsync(string project, string task, CancellationToken cancellation = default)
        { Mutations++; throw new InvalidOperationException("Unexpected mutation."); }
        public Task<StatusResponse> GetStatusAsync(CancellationToken cancellation = default) => Unexpected<StatusResponse>();
        public Task<InboxResponse> GetInboxAsync(CancellationToken cancellation = default) => Unexpected<InboxResponse>();
        public Task<ProjectDetail> GetProjectAsync(string name, CancellationToken cancellation = default) => Unexpected<ProjectDetail>();
        public Task<ChatOptionsResponse> GetChatOptionsAsync(string? project = null, CancellationToken cancellation = default) => Unexpected<ChatOptionsResponse>();
        public Task<ApprovalsResponse> GetApprovalsAsync(CancellationToken cancellation = default) => Unexpected<ApprovalsResponse>();
        public Task<RoadmapResponse> GetRoadmapAsync(CancellationToken cancellation = default) => Unexpected<RoadmapResponse>();
        private Task<T> Unexpected<T>() { OtherReads++; throw new InvalidOperationException("Unexpected non-queue read."); }
    }
}
