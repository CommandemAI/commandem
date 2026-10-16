using System.Net;
using Commandem.Contract;

namespace Commandem.Windows.Client;

// Local presentation rows omit server filesystem paths and action payloads.
public sealed record ProjectCatalogRow(string Name, string Summary, string Bucket);

public sealed record ProjectCatalogState
{
    public IReadOnlyList<ProjectCatalogRow> All { get; init; } = [];
    public IReadOnlyList<ProjectCatalogRow> Visible { get; init; } = [];
    public string Filter { get; init; } = "";
    public bool HasLoaded { get; init; }
    public bool IsLoading { get; init; }
    public bool IsStale { get; init; }
    public string? Error { get; init; }
}

// Discovery never selects a project or owns a ChatController. Only an explicit
// view action may change the conversation; filtering and polling are reads.
public sealed class ProjectCatalogController : P2Controller<ProjectCatalogState>
{
    private static readonly TimeSpan MaximumReadTimeout = TimeSpan.FromSeconds(30);
    private readonly TimeSpan readTimeout;

    public ProjectCatalogController(ICommandemP2Api? api = null, TimeSpan? readTimeout = null) : base(api, new())
    {
        this.readTimeout = readTimeout ?? MaximumReadTimeout;
        if (this.readTimeout <= TimeSpan.Zero || this.readTimeout > MaximumReadTimeout)
            throw new ArgumentOutOfRangeException(nameof(readTimeout), "Project reads require a positive deadline of at most 30 seconds.");
    }

    public void SetConnection(ICommandemP2Api? api) => Reset(new(), api, true);

    public void SetFilter(string filter)
    {
        ArgumentNullException.ThrowIfNull(filter);
        var scope = Capture();
        Update(scope.Generation, state => state with { Filter = filter, Visible = Filter(state.All, filter) });
    }

    // Retire the pending read when leaving the view, retaining its good list.
    // A transport that ignores cancellation cannot publish through this epoch.
    public void CancelRefresh()
    {
        lock (Sync) Reset(Snapshot.Value with { IsLoading = false });
    }

    public async Task RefreshAsync(CancellationToken cancellation = default)
    {
        var scope = Capture();
        lock (Sync)
        {
            if (scope.Api is null || cancellation.IsCancellationRequested ||
                Snapshot.Generation != scope.Generation || Snapshot.Value.IsLoading) return;
            Update(scope.Generation, state => state with { IsLoading = true });
        }
        using var linked = Link(scope, cancellation);
        linked.CancelAfter(readTimeout);
        try
        {
            var response = await scope.Api.GetStatusAsync(linked.Token).WaitAsync(linked.Token).ConfigureAwait(false);
            linked.Token.ThrowIfCancellationRequested();
            var projects = Rows(response);
            Update(scope.Generation, state => state with
            {
                All = projects, Visible = Filter(projects, state.Filter), HasLoaded = true,
                IsLoading = false, IsStale = response.Stale == true, Error = null
            });
        }
        catch (OperationCanceledException) when (scope.Token.IsCancellationRequested || cancellation.IsCancellationRequested)
        {
            Update(scope.Generation, state => state with { IsLoading = false });
        }
        catch (OperationCanceledException) when (linked.IsCancellationRequested)
        {
            Failed(scope.Generation, "The project list did not arrive before the read deadline. Refresh to try again.");
        }
        catch (Exception error)
        {
            string message = error switch
            {
                ApiException { Status: HttpStatusCode.Unauthorized } => "The server refused this connection. Check the saved connection before refreshing projects.",
                ApiException { Status: HttpStatusCode.Forbidden } => "This device is not allowed to read projects.",
                InvalidDataException => "The server returned an invalid project list. Refresh to try again.",
                _ => "Projects could not be read. Refresh to try again."
            };
            Failed(scope.Generation, message);
        }
        finally { linked.Cancel(); }
    }

    private void Failed(long generation, string message) => Update(generation,
        state => state with { IsLoading = false, IsStale = state.HasLoaded, Error = message });

    private static IReadOnlyList<ProjectCatalogRow> Rows(StatusResponse response)
    {
        if (response is null) throw new InvalidDataException("Missing project list.");
        var rows = new List<ProjectCatalogRow>();
        var names = new HashSet<string>(StringComparer.Ordinal);
        Add(response.Attention, "attention"); Add(response.Active, "active"); Add(response.Idle, "idle");
        return rows.ToArray();

        void Add(IEnumerable<StatusProject>? projects, string bucket)
        {
            if (projects is null) return;
            foreach (var project in projects)
            {
                if (project is null) throw new InvalidDataException("Invalid project row.");
                if (string.IsNullOrWhiteSpace(project.Name) || !names.Add(project.Name)) continue;
                rows.Add(new(project.Name, project.Summary ?? "", bucket));
            }
        }
    }

    private static IReadOnlyList<ProjectCatalogRow> Filter(IReadOnlyList<ProjectCatalogRow> projects, string filter)
    {
        string query = filter.Trim();
        return query.Length == 0 ? projects : projects.Where(project =>
            project.Name.Contains(query, StringComparison.OrdinalIgnoreCase)).ToArray();
    }
}
