using Commandem.Contract;

namespace Commandem.Windows.Client;

// What the pending approval card shows for one `confirm` event. Presentation
// only: the decision the card offers is always one-time (allow once or deny).
public sealed record ChatConfirmationCard(string ConfirmId, string Title, string? Warning, string Preview, bool CanDecide, string? Unavailable)
{
    // A render cap, separate from any server read cap on the preview fields.
    public const int MaxPreviewCharacters = 8000;
    public const string AllowOnceLabel = "Allow once";
    public const string DenyLabel = "Deny";

    public static ChatConfirmationCard From(ChatEvent item)
    {
        ArgumentNullException.ThrowIfNull(item);
        string tool = string.IsNullOrWhiteSpace(item.Tool) ? "A tool" : item.Tool.Trim();
        string? warning =
            item.Floor == true ? Note("This overrides a safety rule that normally blocks agents.", item.FloorNote)
            : item.Elevated == true ? Note("This is normally blocked for agents.", item.ElevatedNote)
            : item.PolicyAsk == true ? Note("Your rules say to ask first.", item.PolicyAskNote)
            : null;
        string preview = string.Join("\n\n", new[] { item.ToolInput, item.Diff }.Where(part => !string.IsNullOrWhiteSpace(part)));
        if (preview.Length > MaxPreviewCharacters)
            preview = preview[..MaxPreviewCharacters] + "\n(Preview shortened. See the full request on your Mac.)";
        // A form cannot be answered with allow or deny, and a card with no
        // identity has no decision channel. Both are answered on the Mac.
        string? unavailable =
            item.Elicitation is not null ? "This request needs a form. Answer it on your Mac."
            : string.IsNullOrWhiteSpace(item.ConfirmId) ? "This request can only be answered on your Mac."
            : null;
        return new(item.ConfirmId ?? "", tool + " needs your permission", warning,
            preview.Length == 0 ? "The server sent no preview for this request." : preview, unavailable is null, unavailable);
    }

    private static string Note(string lead, string? note) => string.IsNullOrWhiteSpace(note) ? lead : lead + " " + note.Trim();
}
