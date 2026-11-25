using Commandem.Contract;
using System.Globalization;
using System.Text.Json;
using System.Text.RegularExpressions;

namespace Commandem.Windows.Client;

// Presentation-only rows. Wire types come exclusively from the contract emitter.
public sealed record ProjectCard(string Name, string Summary, string Reason)
{
    public string OpenChatLabel => "Open chat for " + Name;
}
public sealed record InboxCard(string Title, string Project, string Detail, string Kind, string When, string? WhenAbsolute = null)
{
    public string Ref { get; init; } = "";
}
public sealed record ChatMessageCard(string Speaker, string Text, bool IsUser)
{
    public bool IsAssistant { get; init; }
    public ReplyOptions? Options { get; init; }
    public ChatMessage? Source { get; init; }
    public IReadOnlyList<ChatDetail> Details { get; init; } = [];
    public IReadOnlyList<ChatActivityGroup> ActivityGroups => ChatActivity.Group(Details);
    public string? EarlierStepsNotice => Source?.EarlierSteps is > 0
        ? Source.EarlierSteps + " earlier steps not shown" : null;
}
public sealed record TimeLabel(string Text, string? Absolute);

public static class Presentation
{
    public const string ReadOnlyReason = "This Windows preview is read-only. Actions are unavailable.";
    public static IReadOnlyList<ProjectCard> Projects(IEnumerable<StatusProject>? projects) =>
        (projects ?? []).Select(p => new ProjectCard(p.Name ?? "Unnamed project", p.Summary ?? "", p.AttentionReason ?? "")).ToArray();
    public static IReadOnlyList<InboxCard> Inbox(InboxResponse response, DateTimeOffset? now = null, TimeZoneInfo? zone = null)
    {
        var observedAt = now ?? DateTimeOffset.UtcNow;
        return (response.Items ?? []).Select(i =>
        {
            var when = Timestamp(i.Created, observedAt, zone);
            return new InboxCard(i.Title ?? "Untitled item", i.Project ?? "", i.Detail ?? "", i.Kind ?? "", when.Text, when.Absolute) { Ref = i.Ref };
        }).ToArray();
    }
    public static string Count(long count, string singular, string? plural = null) =>
        count.ToString(CultureInfo.InvariantCulture) + " " + (count == 1 ? singular : plural ?? singular + "s");
    public static IReadOnlyList<ChatMessageCard> ChatMessages(ChatState state)
    {
        var rows = state.Messages.Select(message => MessageCard(message.Role, message.Text ?? "", message, message.Details)).ToList();
        if (!state.Completed && state.AttemptKey is not null)
        {
            rows.Add(MessageCard("user", state.Draft));
            if (state.AssistantText.Length != 0 || state.AssistantDetails.Count != 0)
                rows.Add(MessageCard("assistant", state.AssistantText, details: state.AssistantDetails));
        }
        return rows;
    }

    private static ChatMessageCard MessageCard(string role, string text, ChatMessage? source = null,
        IReadOnlyList<ChatDetail>? details = null)
    {
        var options = role == "assistant" ? ReplyFormatting.ParseOptions(text) : null;
        return new(role switch
        {
            "user" => "You", "assistant" => "Agent", "system" => "System", "tool" => "Tool", _ => "Message"
        }, options is null ? text : ReplyFormatting.StripOptions(text, options), role == "user")
        {
            IsAssistant = role == "assistant", Options = options, Source = source, Details = details?.ToArray() ?? []
        };
    }
    public static string Time(object? value) => Timestamp(value).Text;

    public static TimeLabel Timestamp(object? value, DateTimeOffset? now = null, TimeZoneInfo? zone = null)
    {
        DateTimeOffset date;
        if (value is DateTimeOffset instant) date = instant;
        else
        {
            string? text = value switch
            {
                string s => s,
                JsonElement { ValueKind: JsonValueKind.String } element => element.GetString(),
                _ => null
            };
            // Wire timestamps include the full date, time and offset. A general
            // parser would invent missing components from the machine's date.
            if (text is null || !Regex.IsMatch(text,
                @"\A[0-9]{4}-[0-9]{2}-[0-9]{2}[Tt][0-9]{2}:[0-9]{2}:[0-9]{2}(?:\.[0-9]{1,9})?(?:[Zz]|[+-][0-9]{2}:[0-9]{2})\z",
                RegexOptions.CultureInvariant) ||
                !DateTimeOffset.TryParse(text.Replace('t', 'T').Replace('z', 'Z'), CultureInfo.InvariantCulture,
                    DateTimeStyles.None, out date))
                return new("Time unavailable", null);
        }
        if (date.Year <= 1) return new("Time unavailable", null);
        string absolute = TimeZoneInfo.ConvertTime(date, zone ?? TimeZoneInfo.Local)
            .ToString("yyyy-MM-dd HH:mm:ss zzz", CultureInfo.InvariantCulture);
        var age = (now ?? DateTimeOffset.UtcNow) - date;
        string label = age.TotalSeconds < 0 || age.TotalDays >= 7 ? absolute
            : age.TotalSeconds < 60 ? "just now"
            : age.TotalMinutes < 60 ? Count((long)age.TotalMinutes, "min", "min") + " ago"
            : age.TotalHours < 24 ? Count((long)age.TotalHours, "hr", "hr") + " ago"
            : Count((long)age.TotalDays, "day") + " ago";
        return new(label, absolute);
    }
}
