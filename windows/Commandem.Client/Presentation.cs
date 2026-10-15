using Commandem.Contract;

namespace Commandem.Windows.Client;

// Presentation-only rows. Wire types come exclusively from the contract emitter.
public sealed record ProjectCard(string Name, string Summary, string Reason);
public sealed record InboxCard(string Title, string Project, string Detail, string Kind, string When);

public static class Presentation
{
    public const string ReadOnlyReason = "This Windows preview is read-only. Actions are unavailable.";
    public static IReadOnlyList<ProjectCard> Projects(IEnumerable<StatusProject>? projects) =>
        (projects ?? []).Select(p => new ProjectCard(p.Name ?? "Unnamed project", p.Summary ?? "", p.AttentionReason ?? "")).ToArray();
    public static IReadOnlyList<InboxCard> Inbox(InboxResponse response) =>
        (response.Items ?? []).Select(i => new InboxCard(i.Title ?? "Untitled item", i.Project ?? "", i.Detail ?? "", i.Kind ?? "", Time(i.Created))).ToArray();
    public static string Time(object? value)
    {
        if (value is null || !DateTimeOffset.TryParse(value.ToString(), out var date) || date.Year <= 1) return "Time unavailable";
        return date.ToLocalTime().ToString("g");
    }
}
