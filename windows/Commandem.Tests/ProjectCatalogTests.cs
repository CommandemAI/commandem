using System.Net;
using System.Runtime.CompilerServices;
using System.Text.Json;
using Commandem.Contract;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

public sealed class ProjectCatalogTests
{
    private static readonly TimeSpan Limit = TimeSpan.FromSeconds(3);
    private const string Secret = "synthetic-private-error-value";

    [Fact]
    public async Task DirectReadUsesAllBucketsAndPreservesCanonicalNamesWithoutPrivateFields()
    {
        var api = new FakeApi { Status = _ => Task.FromResult(new StatusResponse
        {
            Attention = [Project("  Space /+?#日本  ", "first"), Project("Same", "attention copy"), Project(" "), Project("")],
            Active = [Project("Same", "duplicate"), Project("same", "distinct case")],
            Idle = [Project("Idle", "last")]
        }) };
        using var catalog = new ProjectCatalogController(api);
        Assert.False(catalog.Snapshot.Value.HasLoaded);
        await catalog.RefreshAsync();
        var state = catalog.Snapshot.Value;
        Assert.Equal(["  Space /+?#日本  ", "Same", "same", "Idle"], state.All.Select(row => row.Name));
        Assert.Equal(["attention", "attention", "active", "idle"], state.All.Select(row => row.Bucket));
        Assert.Equal("attention copy", state.All[1].Summary);
        Assert.True(state.HasLoaded); Assert.False(state.IsLoading); Assert.False(state.IsStale); Assert.Null(state.Error);
        Assert.DoesNotContain(Secret, JsonSerializer.Serialize(state));
        Assert.Equal(1, api.StatusReads); Assert.Equal(0, api.SessionReads); Assert.Equal(0, api.OtherReads); Assert.Equal(0, api.Mutations);
    }

    [Fact]
    public async Task EmptyIsDifferentFromNotLoadedAndNoMatches()
    {
        var api = new FakeApi { Status = _ => Task.FromResult(new StatusResponse()) };
        using var catalog = new ProjectCatalogController(api);
        Assert.False(catalog.Snapshot.Value.HasLoaded);
        await catalog.RefreshAsync();
        Assert.True(catalog.Snapshot.Value.HasLoaded); Assert.Empty(catalog.Snapshot.Value.All); Assert.Null(catalog.Snapshot.Value.Error);
        api.Status = _ => Task.FromResult(Status("Project")); await catalog.RefreshAsync();
        catalog.SetFilter("No match");
        Assert.Single(catalog.Snapshot.Value.All); Assert.Empty(catalog.Snapshot.Value.Visible);
        catalog.SetFilter(" project "); Assert.Single(catalog.Snapshot.Value.Visible);
        Assert.Equal(2, api.StatusReads);
    }

    [Fact]
    public async Task FilterEditedDuringAReadAppliesToTheReturnedCatalog()
    {
        var response = Reply<StatusResponse>(); var api = new FakeApi { Status = _ => response.Task };
        using var catalog = new ProjectCatalogController(api);
        var pending = catalog.RefreshAsync();
        try
        {
            await api.Started.Task.WaitAsync(Limit);
            Assert.True(catalog.Snapshot.Value.IsLoading); Assert.False(catalog.Snapshot.Value.HasLoaded);
            catalog.SetFilter("SECOND");
            response.SetResult(Status("First", "Second")); await pending.WaitAsync(Limit);
            Assert.Equal("SECOND", catalog.Snapshot.Value.Filter);
            Assert.Equal("Second", Assert.Single(catalog.Snapshot.Value.Visible).Name);
            Assert.Equal(2, catalog.Snapshot.Value.All.Count); Assert.Equal(1, api.StatusReads);
        }
        finally { response.TrySetResult(Status()); await pending.WaitAsync(Limit); }
    }

    [Fact]
    public async Task DuplicateRefreshStartsOnlyOneStatusReadInTheSameGeneration()
    {
        var response = Reply<StatusResponse>(); var api = new FakeApi { Status = _ => response.Task };
        using var catalog = new ProjectCatalogController(api);
        var pending = catalog.RefreshAsync();
        try
        {
            await api.Started.Task.WaitAsync(Limit);
            await catalog.RefreshAsync().WaitAsync(Limit);
            Assert.Equal(1, api.StatusReads); Assert.True(catalog.Snapshot.Value.IsLoading);
        }
        finally { response.TrySetResult(Status("One")); await pending.WaitAsync(Limit); }
        Assert.Equal("One", Assert.Single(catalog.Snapshot.Value.All).Name);
    }

    [Theory]
    [InlineData(401)]
    [InlineData(403)]
    [InlineData(503)]
    public async Task RefusalRetainsAStaleCatalogWithoutEchoingServerErrorsAndHealthyRecoveryClearsIt(int status)
    {
        var api = new FakeApi(); using var catalog = new ProjectCatalogController(api);
        await catalog.RefreshAsync(); var previous = catalog.Snapshot.Value.All;
        api.Status = _ => throw new ApiException((HttpStatusCode)status, Secret);
        await catalog.RefreshAsync();
        Assert.Same(previous, catalog.Snapshot.Value.All); Assert.True(catalog.Snapshot.Value.HasLoaded);
        Assert.True(catalog.Snapshot.Value.IsStale); Assert.False(catalog.Snapshot.Value.IsLoading);
        Assert.DoesNotContain(Secret, catalog.Snapshot.Value.Error!);
        if (status == 401) Assert.Contains("connection", catalog.Snapshot.Value.Error!);
        else if (status == 403) Assert.Contains("not allowed", catalog.Snapshot.Value.Error!);
        else Assert.Contains("could not", catalog.Snapshot.Value.Error!);
        api.Status = _ => Task.FromResult(Status("Recovered")); await catalog.RefreshAsync();
        Assert.Equal("Recovered", Assert.Single(catalog.Snapshot.Value.All).Name);
        Assert.Null(catalog.Snapshot.Value.Error); Assert.False(catalog.Snapshot.Value.IsStale);
    }

    [Fact]
    public async Task InitialFailureIsNotAnAuthoritativeEmptyList()
    {
        var api = new FakeApi { Status = _ => throw new IOException(Secret) };
        using var catalog = new ProjectCatalogController(api); await catalog.RefreshAsync();
        var state = catalog.Snapshot.Value;
        Assert.False(state.HasLoaded); Assert.Empty(state.All); Assert.NotNull(state.Error);
        Assert.DoesNotContain(Secret, state.Error!); Assert.False(state.IsLoading);
    }

    [Fact]
    public async Task MalformedNullRowRefusesTheWholeReadAndKeepsTheLastGoodCatalog()
    {
        var api = new FakeApi(); using var catalog = new ProjectCatalogController(api);
        await catalog.RefreshAsync(); var good = catalog.Snapshot.Value.All;
        api.Status = _ => Task.FromResult(new StatusResponse { Attention = [null!] });
        await catalog.RefreshAsync();
        Assert.Same(good, catalog.Snapshot.Value.All); Assert.True(catalog.Snapshot.Value.IsStale);
        Assert.Contains("invalid", catalog.Snapshot.Value.Error!);
    }

    [Fact]
    public async Task ServerReportedStalenessIsKeptEvenForAnEmptySuccessfulRead()
    {
        var api = new FakeApi { Status = _ => Task.FromResult(new StatusResponse { Stale = true }) };
        using var catalog = new ProjectCatalogController(api); await catalog.RefreshAsync();
        Assert.True(catalog.Snapshot.Value.HasLoaded); Assert.True(catalog.Snapshot.Value.IsStale);
        Assert.Empty(catalog.Snapshot.Value.All); Assert.Null(catalog.Snapshot.Value.Error);
    }

    [Fact]
    public async Task OldApiIgnoringCancellationCannotReplaceTheNewConnectionsHealthyList()
    {
        var response = Reply<StatusResponse>(); var oldApi = new FakeApi { Status = _ => response.Task };
        var nextApi = new FakeApi { Status = _ => Task.FromResult(Status("New connection")) };
        using var catalog = new ProjectCatalogController(oldApi); var pending = catalog.RefreshAsync();
        try
        {
            await oldApi.Started.Task.WaitAsync(Limit);
            catalog.SetConnection(nextApi); Assert.True(oldApi.StatusToken.IsCancellationRequested);
            Assert.False(catalog.Snapshot.Value.HasLoaded); Assert.Empty(catalog.Snapshot.Value.All);
            await catalog.RefreshAsync(); var current = catalog.Snapshot;
            response.SetResult(Status("Retired connection")); await pending.WaitAsync(Limit);
            Assert.Same(current, catalog.Snapshot);
            Assert.Equal("New connection", Assert.Single(catalog.Snapshot.Value.All).Name);
            Assert.Equal(1, oldApi.StatusReads); Assert.Equal(1, nextApi.StatusReads);
        }
        finally { response.TrySetResult(Status()); await pending.WaitAsync(Limit); }
    }

    [Theory]
    [InlineData(false)]
    [InlineData(true)]
    public async Task CancelingAReadRetainsTheGoodFilteredListAndRejectsLateDelivery(bool leaveView)
    {
        var api = new FakeApi(); using var catalog = new ProjectCatalogController(api);
        await catalog.RefreshAsync(); catalog.SetFilter("Initial"); var good = catalog.Snapshot.Value;
        var response = Reply<StatusResponse>(); api.Status = _ => response.Task;
        using var cancellation = new CancellationTokenSource(); var pending = catalog.RefreshAsync(cancellation.Token);
        try
        {
            if (leaveView) catalog.CancelRefresh(); else cancellation.Cancel();
            await pending.WaitAsync(Limit); var current = catalog.Snapshot;
            Assert.True(api.StatusToken.IsCancellationRequested);
            Assert.Same(good.All, current.Value.All); Assert.Same(good.Visible, current.Value.Visible);
            Assert.Equal(good.Filter, current.Value.Filter); Assert.True(current.Value.HasLoaded); Assert.False(current.Value.IsLoading);
            Assert.Null(current.Value.Error);
            response.SetResult(Status("Too late")); await Task.Yield(); Assert.Same(current, catalog.Snapshot);
        }
        finally { response.TrySetResult(Status()); await pending.WaitAsync(Limit); }
    }

    [Fact]
    public async Task OwnDeadlineBoundsATransportThatIgnoresCancellationWithoutRetrying()
    {
        var response = Reply<StatusResponse>(); var api = new FakeApi { Status = _ => response.Task };
        using var catalog = new ProjectCatalogController(api, TimeSpan.FromMilliseconds(25));
        try
        {
            await catalog.RefreshAsync().WaitAsync(Limit);
            Assert.True(api.StatusToken.IsCancellationRequested); Assert.Equal(1, api.StatusReads);
            Assert.False(catalog.Snapshot.Value.HasLoaded); Assert.False(catalog.Snapshot.Value.IsLoading);
            Assert.Contains("deadline", catalog.Snapshot.Value.Error!);
        }
        finally { response.TrySetResult(Status()); }
    }

    [Fact]
    public async Task UpstreamCancellationWithoutOurCancellationIsNotReportedAsOurDeadline()
    {
        bool canceledAtFailure = true;
        var api = new FakeApi { Status = token =>
        {
            canceledAtFailure = token.IsCancellationRequested;
            return Task.FromException<StatusResponse>(new OperationCanceledException(Secret));
        } };
        using var catalog = new ProjectCatalogController(api); await catalog.RefreshAsync();
        Assert.False(canceledAtFailure);
        Assert.Contains("could not", catalog.Snapshot.Value.Error!);
        Assert.DoesNotContain("deadline", catalog.Snapshot.Value.Error!);
        Assert.DoesNotContain(Secret, catalog.Snapshot.Value.Error!);
    }

    [Theory]
    [InlineData(0)]
    [InlineData(-1)]
    [InlineData(30001)]
    public void DeadlineCannotBeDisabledOrExtendedBeyondThirtySeconds(int milliseconds) =>
        Assert.Throws<ArgumentOutOfRangeException>(() => new ProjectCatalogController(readTimeout: TimeSpan.FromMilliseconds(milliseconds)));

    [Fact]
    public async Task DisposalCancelsTheReadAndCannotPublishItsLateResult()
    {
        var response = Reply<StatusResponse>(); var api = new FakeApi { Status = _ => response.Task };
        var catalog = new ProjectCatalogController(api); var events = new List<P2Snapshot<ProjectCatalogState>>();
        catalog.Changed += events.Add; var pending = catalog.RefreshAsync();
        try
        {
            await api.Started.Task.WaitAsync(Limit); catalog.Dispose(); int count = events.Count;
            response.SetResult(Status("Disposed result")); await pending.WaitAsync(Limit);
            Assert.True(api.StatusToken.IsCancellationRequested); Assert.Equal(count, events.Count);
            Assert.False(catalog.Snapshot.Value.HasLoaded);
        }
        finally { response.TrySetResult(Status()); await pending.WaitAsync(Limit); catalog.Dispose(); }
    }

    [Fact]
    public async Task DisconnectedCatalogDoesNotReadOrInventASuccessfulEmptyResponse()
    {
        using var catalog = new ProjectCatalogController(); catalog.SetFilter("Local filter");
        await catalog.RefreshAsync(); Assert.False(catalog.Snapshot.Value.HasLoaded);
        Assert.Equal("Local filter", catalog.Snapshot.Value.Filter); Assert.Null(catalog.Snapshot.Value.Error);
        var api = new FakeApi(); catalog.SetConnection(api); await catalog.RefreshAsync();
        Assert.Equal(1, api.StatusReads); Assert.True(catalog.Snapshot.Value.HasLoaded);
        Assert.Equal("", catalog.Snapshot.Value.Filter); catalog.SetConnection(null);
        Assert.Empty(catalog.Snapshot.Value.All); Assert.False(catalog.Snapshot.Value.HasLoaded);
    }

    [Fact]
    public async Task CatalogReadsAndFilteringNeverChangeAnActualChatsDraftHistoryGenerationOrRetryIdentity()
    {
        var api = new FakeApi { AllowSyntheticTurn = true }; using var chat = new ChatController(api);
        await chat.LoadSessionsAsync("Selected project");
        await chat.SelectSessionAsync(new ChatSession { Id="session", Provider="claude", SourceProject="Actual workbench" });
        chat.SetDraft("Uncertain synthetic turn"); await chat.SendAsync();
        var before = chat.Snapshot;
        Assert.True(before.Value.CanRetry); Assert.NotNull(before.Value.AttemptKey); Assert.Single(before.Value.Messages);
        int sessions = api.SessionReads, reads = api.OtherReads, mutations = api.Mutations;
        using var catalog = new ProjectCatalogController(api); await catalog.RefreshAsync();
        catalog.SetFilter("No matches"); catalog.SetFilter("");
        api.Status = _ => Task.FromResult(Status("Other", "Selected project")); await catalog.RefreshAsync();
        api.Status = _ => Task.FromResult(Status("Selection removed")); await catalog.RefreshAsync();
        Assert.Same(before, chat.Snapshot); Assert.Equal(sessions, api.SessionReads);
        Assert.Equal(reads, api.OtherReads); Assert.Equal(mutations, api.Mutations);
        Assert.Equal("Actual workbench", api.TranscriptProject); Assert.Equal(3, api.StatusReads);
    }

    private static StatusProject Project(string name, string summary = "") => new()
    { Name=name, Summary=summary, Bucket="untrusted wire label", WorkingDir=Secret, Tags=Secret };
    private static StatusResponse Status(params string[] names) => new() { Idle = names.Select(name => Project(name)).ToList() };
    private static TaskCompletionSource<T> Reply<T>() => new(TaskCreationOptions.RunContinuationsAsynchronously);

    private sealed class FakeApi : ICommandemP2Api
    {
        public int StatusReads, SessionReads, OtherReads, Mutations;
        public bool AllowSyntheticTurn;
        public string? TranscriptProject;
        public CancellationToken StatusToken;
        public TaskCompletionSource Started = new(TaskCreationOptions.RunContinuationsAsynchronously);
        public Func<CancellationToken, Task<StatusResponse>> Status = _ => Task.FromResult(ProjectCatalogTests.Status("Initial"));
        public Task<StatusResponse> GetStatusAsync(CancellationToken cancellation = default)
        { Interlocked.Increment(ref StatusReads); StatusToken=cancellation; Started.TrySetResult(); return Status(cancellation); }
        public Task<MutationAccess> GetMutationAccessAsync(CancellationToken cancellation = default)
        { OtherReads++; return Task.FromResult(new MutationAccess(AllowSyntheticTurn, "Read-only synthetic device.")); }
        public Task<SessionsResponse> GetSessionsAsync(string project, string provider="claude", CancellationToken cancellation=default)
        { SessionReads++; return Task.FromResult(new SessionsResponse { Sessions=[] }); }
        public Task<SessionMessagesResponse> GetSessionMessagesAsync(string project, string id, string provider="claude", int? before=null, int? limit=null, CancellationToken cancellation=default)
        { OtherReads++; TranscriptProject=project; return Task.FromResult(new SessionMessagesResponse { Id=id, Messages=[new() { Role="assistant", Text="Existing history" }] }); }
        public async IAsyncEnumerable<ChatEvent> SendChatTurnAsync(ChatTurnRequest request, [EnumeratorCancellation] CancellationToken cancellation=default)
        { Mutations++; if (!AllowSyntheticTurn) throw new InvalidOperationException("Unexpected mutation."); await Task.CompletedTask; yield return new() { Event="delta", Text="Unfinished synthetic reply" }; }
        public Task<ApprovalDecisionResponse> DecideApprovalAsync(ApprovalDecisionRequest request,CancellationToken cancellation=default)
        { Mutations++; throw new InvalidOperationException("Unexpected mutation."); }
        public Task<DispatchResponse> KillRunAsync(string runId,CancellationToken cancellation=default)
        { Mutations++; throw new InvalidOperationException("Unexpected mutation."); }
        public Task<DispatchResponse> EnqueueAsync(string project,string task,CancellationToken cancellation=default)
        { Mutations++; throw new InvalidOperationException("Unexpected mutation."); }
        public Task<InboxResponse> GetInboxAsync(CancellationToken cancellation=default)=>throw new NotSupportedException();
        public Task<QueueResponse> GetQueueAsync(int limit=40,CancellationToken cancellation=default)=>throw new NotSupportedException();
        public Task<ProjectDetail> GetProjectAsync(string name,CancellationToken cancellation=default)=>throw new NotSupportedException();
        public Task<ChatOptionsResponse> GetChatOptionsAsync(string? project=null,CancellationToken cancellation=default)=>throw new NotSupportedException();
        public Task<ApprovalsResponse> GetApprovalsAsync(CancellationToken cancellation=default)=>throw new NotSupportedException();
        public Task<RoadmapResponse> GetRoadmapAsync(CancellationToken cancellation=default)=>throw new NotSupportedException();
    }
}
