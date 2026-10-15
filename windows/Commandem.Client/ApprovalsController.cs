using Commandem.Contract;

namespace Commandem.Windows.Client;

public sealed class ApprovalsController(ICommandemP2Api? api = null) : P2Controller<ApprovalsState>(api, new())
{
    public void SetConnection(ICommandemP2Api? api) => Reset(new(), api, true);

    public async Task RefreshAsync(CancellationToken cancellation = default)
    {
        var scope = Reset(Snapshot.Value with { IsLoading = true, Access = MutationAccess.Unknown, PendingIds = [], Error = null });
        if (scope.Api is null) { Update(scope.Generation, s => s with { IsLoading = false }); return; }
        using var linked = Link(scope, cancellation);
        try
        {
            var access = ReadAccessAsync(scope.Api, linked.Token);
            var approvals = scope.Api.GetApprovalsAsync(linked.Token);
            await Task.WhenAll(access, approvals).ConfigureAwait(false);
            var response = await approvals.ConfigureAwait(false);
            var permissions = await access.ConfigureAwait(false);
            linked.Token.ThrowIfCancellationRequested();
            Update(scope.Generation, s => s with { Items = response.Approvals?.ToArray() ?? [], Access = permissions, IsLoading = false });
        }
        catch (Exception error) { Update(scope.Generation, s => s with { IsLoading = false, Error = Describe(error) }); }
        finally { linked.Cancel(); }
    }

    public async Task DecideAsync(string id, string decision, CancellationToken cancellation = default)
    {
        if (string.IsNullOrWhiteSpace(id) || decision is not ("allow" or "deny")) throw new ArgumentException("Choose an approval and allow or deny.");
        var scope = Capture();
        lock (Sync)
        {
            var state = Snapshot.Value;
            if (Snapshot.Generation != scope.Generation || scope.Api is null || !state.Access.CanMutate ||
                state.IsLoading || state.PendingIds.Contains(id) || !state.Items.Any(x => x.Id == id)) return;
            Update(scope.Generation, s => s with { PendingIds = [.. s.PendingIds, id], Error = null });
        }
        using var linked = Link(scope, cancellation);
        try
        {
            linked.Token.ThrowIfCancellationRequested();
            var result = await scope.Api.DecideApprovalAsync(new() { Id = id, Decision = decision }, linked.Token).ConfigureAwait(false);
            linked.Token.ThrowIfCancellationRequested();
            if (!result.Ok || string.IsNullOrWhiteSpace(result.Id) || result.Id != id || result.Decision != decision)
                throw new InvalidDataException("The server did not confirm the requested approval decision.");
            Update(scope.Generation, s => s with { Items = s.Items.Where(x => x.Id != id).ToArray() });
        }
        catch (Exception error) { Update(scope.Generation, s => s with { Error = Describe(error), Access = AccessAfterError(s.Access, error) }); }
        finally { Update(scope.Generation, s => s with { PendingIds = s.PendingIds.Where(x => x != id).ToArray() }); }
    }
}
