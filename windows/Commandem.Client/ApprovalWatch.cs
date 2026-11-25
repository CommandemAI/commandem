namespace Commandem.Windows.Client;

public sealed record NoticeTarget(string Section, string Id);
public sealed record NoticeChanges(IReadOnlyList<NoticeTarget> Raise, IReadOnlyList<NoticeTarget> Withdraw);

// Feed only complete snapshots. An unsuccessful fetch cannot resolve an item.
public sealed class ApprovalWatch
{
    private HashSet<NoticeTarget> pending = [];
    private readonly HashSet<NoticeTarget> posted = [];

    public NoticeChanges Observe(IEnumerable<NoticeTarget> items, bool foreground)
    {
        var next = items.ToHashSet();
        var withdrawn = posted.Where(item => !next.Contains(item)).ToArray();
        posted.ExceptWith(withdrawn);
        var raised = foreground ? [] : next.Where(item => !pending.Contains(item)).ToArray();
        posted.UnionWith(raised);
        pending = next;
        return new(raised, withdrawn);
    }
}
