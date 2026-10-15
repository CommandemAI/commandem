namespace Commandem.Windows.Client;

public sealed class RoadmapController(ICommandemP2Api? api = null) : P2Controller<RoadmapState>(api, new())
{
    public void SetConnection(ICommandemP2Api? api) => Reset(new(), api, true);

    public async Task RefreshAsync(CancellationToken cancellation = default)
    {
        var previous = Snapshot.Value;
        var scope = Reset(previous with { IsLoading = true, IsStale = previous.Roadmap is not null, Error = null });
        if (scope.Api is null) { Update(scope.Generation, s => s with { IsLoading = false }); return; }
        using var linked = Link(scope, cancellation);
        try
        {
            var response = await scope.Api.GetRoadmapAsync(linked.Token).ConfigureAwait(false);
            linked.Token.ThrowIfCancellationRequested();
            Update(scope.Generation, s => s with { Roadmap = response, IsLoading = false, IsStale = false });
        }
        catch (Exception error) { Update(scope.Generation, s => s with { IsLoading = false, Error = Describe(error) }); }
    }
}
