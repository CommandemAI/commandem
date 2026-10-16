using System.Net;
using Commandem.Contract;

namespace Commandem.Windows.Client;

// The generated queue is a bounded server snapshot, not a full run log. Receipt
// summaries have no run ID and never supply metadata for a selected RunRow.
public sealed record RunHistoryState
{
    public QueueResponse? Queue { get; init; }
    public string Filter { get; init; } = "";
    public int Limit { get; init; } = RunHistoryController.InitialLimit;
    public int? LoadedLimit { get; init; }
    public bool HasLoaded { get; init; }
    public bool IsLoading { get; init; }
    public bool IsStale { get; init; }
    public string? Error { get; init; }
    public RunRow? SelectedRun { get; init; }
    public ReceiptSummary? SelectedReceipt { get; init; }
    public string? SelectionNotice { get; init; }

    public IReadOnlyList<RunRow> VisibleRuns
    {
        get
        {
            string query = Filter.Trim();
            return (Queue?.Runs ?? []).Where(run => query.Length == 0 ||
                run.RunId.Contains(query, StringComparison.OrdinalIgnoreCase) ||
                run.Project.Contains(query, StringComparison.OrdinalIgnoreCase) ||
                run.Task.Contains(query, StringComparison.OrdinalIgnoreCase)).ToArray();
        }
    }

    // An absent total stays unknown. A larger bounded request is still useful,
    // but the view must not describe an unknown remainder as a measured count.
    public bool CanLoadMore => !IsLoading && Queue?.Runs is { } rows &&
        Limit < RunHistoryController.MaximumLimit &&
        (Queue.Total is null || Queue.Total < 0 || Queue.Total > rows.Count);
}

public sealed class RunHistoryController : P2Controller<RunHistoryState>
{
    public const int InitialLimit = 20;
    public const int PageStep = 20;
    public const int MaximumLimit = 500;
    private static readonly TimeSpan MaximumReadTimeout = TimeSpan.FromSeconds(30);
    private readonly TimeSpan readTimeout;

    public RunHistoryController(ICommandemP2Api? api = null, TimeSpan? readTimeout = null) : base(api, new())
    {
        this.readTimeout = readTimeout ?? MaximumReadTimeout;
        if (this.readTimeout <= TimeSpan.Zero || this.readTimeout > MaximumReadTimeout)
            throw new ArgumentOutOfRangeException(nameof(readTimeout), "Run reads require a positive deadline of at most 30 seconds.");
    }

    public void SetConnection(ICommandemP2Api? api) => Reset(new(), api, true);

    public void SetFilter(string filter)
    {
        ArgumentNullException.ThrowIfNull(filter);
        var scope = Capture();
        Update(scope.Generation, state => state with { Filter = filter });
    }

    // Retain the snapshot while retiring this page's pending operation. Even a
    // supplied API that ignores cancellation cannot publish into the next epoch.
    public void CancelRefresh()
    {
        lock (Sync) Reset(Snapshot.Value with { IsLoading = false });
    }

    public Task RefreshAsync(CancellationToken cancellation = default) => ReadAsync(false, cancellation);
    public Task LoadMoreAsync(CancellationToken cancellation = default) => ReadAsync(true, cancellation);

    public bool SelectRun(RunRow row, long generation, ICommandemP2Api? expectedApi)
    {
        ArgumentNullException.ThrowIfNull(row);
        lock (Sync)
        {
            var scope = Capture();
            var state = Snapshot.Value;
            if (generation != scope.Generation || scope.Api is null || !ReferenceEquals(scope.Api, expectedApi) ||
                state.Queue?.Runs is not { } rows || !rows.Any(candidate => ReferenceEquals(candidate, row)) ||
                string.IsNullOrWhiteSpace(row.RunId) || rows.Count(candidate => candidate.RunId == row.RunId) != 1) return false;
            Update(generation, value => value with { SelectedRun = row, SelectedReceipt = null, SelectionNotice = null });
            return true;
        }
    }

    public bool SelectReceipt(ReceiptSummary row, long generation, ICommandemP2Api? expectedApi)
    {
        ArgumentNullException.ThrowIfNull(row);
        lock (Sync)
        {
            var scope = Capture();
            var state = Snapshot.Value;
            if (generation != scope.Generation || scope.Api is null || !ReferenceEquals(scope.Api, expectedApi) ||
                state.Queue?.Receipts is not { } rows || rows.Count(candidate => ReferenceEquals(candidate, row)) != 1) return false;
            Update(generation, value => value with { SelectedReceipt = row, SelectedRun = null, SelectionNotice = null });
            return true;
        }
    }

    // internal/agents/agents.go's known nonterminal legacy/runtime vocabulary.
    // Unknown future phases remain visible without acquiring mutation authority.
    public static bool CanStopRun(RunRow? row) => row is not null && !string.IsNullOrWhiteSpace(row.RunId) &&
        row.Phase is "running" or "planned" or "queued" or "planning" or "awaiting-approval" or
            "awaiting_context_review" or "executing" or "waiting_quota";

    private async Task ReadAsync(bool more, CancellationToken cancellation)
    {
        RequestScope scope;
        int limit;
        lock (Sync)
        {
            scope = Capture();
            var state = Snapshot.Value;
            if (scope.Api is null || cancellation.IsCancellationRequested || state.IsLoading || (more && !state.CanLoadMore)) return;
            limit = more ? Math.Min(state.Limit + PageStep, MaximumLimit) : state.Limit;
            scope = Reset(state with
            {
                Limit = limit, IsLoading = true, Error = null, SelectedReceipt = null,
                SelectionNotice = state.SelectedReceipt is null ? state.SelectionNotice :
                    "Receipt selection cleared for refresh. Receipts have no stable run identity."
            });
        }
        using var linked = Link(scope, cancellation);
        linked.CancelAfter(readTimeout);
        try
        {
            var response = await scope.Api!.GetQueueAsync(limit, linked.Token).WaitAsync(linked.Token).ConfigureAwait(false);
            linked.Token.ThrowIfCancellationRequested();
            var queue = Copy(response);
            Update(scope.Generation, state =>
            {
                RunRow? selected = null;
                string? selectionNotice = state.SelectedReceipt is null ? state.SelectionNotice :
                    "Receipt selection cleared for refresh. Receipts have no stable run identity.";
                if (state.SelectedRun is { } previous)
                {
                    var matches = (queue.Runs ?? []).Where(row => row.RunId == previous.RunId).ToArray();
                    if (matches.Length == 1) selected = matches[0];
                    else selectionNotice = matches.Length == 0
                        ? "The selected run is absent from the refreshed snapshot. Choose a current run."
                        : "The selected run ID is ambiguous in the refreshed snapshot. Choose a uniquely identified run.";
                }
                return state with
                {
                    Queue = queue, HasLoaded = true, LoadedLimit = limit, IsLoading = false, IsStale = false,
                    Error = null, SelectedRun = selected, SelectedReceipt = null, SelectionNotice = selectionNotice
                };
            });
        }
        catch (OperationCanceledException) when (scope.Token.IsCancellationRequested || cancellation.IsCancellationRequested)
        {
            Update(scope.Generation, state => state with { IsLoading = false });
        }
        catch (OperationCanceledException) when (linked.IsCancellationRequested)
        {
            Failed(scope.Generation, "Run history did not arrive before the read deadline. Refresh to try again.");
        }
        catch (Exception error)
        {
            string message = error switch
            {
                ApiException { Status: HttpStatusCode.Unauthorized } => "The server refused this connection. Check the saved connection before refreshing run history.",
                ApiException { Status: HttpStatusCode.Forbidden } => "This device is not allowed to read run history.",
                InvalidDataException => "The server returned an invalid run history snapshot. Refresh to try again.",
                _ => "Run history could not be read. Refresh to try again."
            };
            Failed(scope.Generation, message);
        }
        finally { linked.Cancel(); }
    }

    private void Failed(long generation, string message) => Update(generation,
        state => state with { IsLoading = false, IsStale = state.HasLoaded, Error = message });

    private static QueueResponse Copy(QueueResponse response)
    {
        if (response is null || response.Runs?.Any(row => row is null || row.RunId is null || row.Project is null || row.Task is null || row.Phase is null) == true ||
            response.Receipts?.Any(row => row is null) == true)
            throw new InvalidDataException("Invalid run snapshot.");
        return response with
        {
            Runs = response.Runs?.ToList(), Receipts = response.Receipts?.ToList(),
            Counts = response.Counts is null ? null : new(response.Counts, StringComparer.Ordinal)
        };
    }
}
