using System.Globalization;
using System.Text.RegularExpressions;

namespace Commandem.Windows.Client;

// Derived presentation data only; the wire contract remains message.text.
public sealed record ReplyOptions(bool IsMulti, IReadOnlyList<string> Options, int Start, int End)
{
    public string? Join(IReadOnlyList<int> selected)
    {
        if (selected.Count == 0 || (!IsMulti && selected.Count != 1) ||
            selected.Any(index => index < 0 || index >= Options.Count) ||
            selected.Distinct().Count() != selected.Count) return null;
        return string.Join(", ", selected.Order().Select(index => Options[index]));
    }
}

public enum ReplyBlockKind { Paragraph, Heading, Quote, UnorderedItem, OrderedItem, Code }
public sealed record ReplyBlock(ReplyBlockKind Kind, string Text, int Level = 0, string? Language = null);
public enum ReplyInlineKind { Text, Bold, Italic, Code, Link }
public sealed record ReplyInline(ReplyInlineKind Kind, string Text, string? Target = null);

public static class ReplyFormatting
{
    public const int FoldThreshold = 2000;
    private static readonly Regex InlinePattern = new(
        @"(?<image>!\[[^\]\r\n]*\]\([^)\r\n]*\))|`(?<code>[^`\r\n]+)`|\[(?<label>[^\]\r\n]+)\]\((?<target>[^)\s]+)\)|\*\*(?<bold>[^*\r\n]+)\*\*|\*(?<italic>[^*\r\n]+)\*|_(?<underscore>[^_\r\n]+)_",
        RegexOptions.CultureInvariant | RegexOptions.NonBacktracking);

    // Match only an own-line, complete decision fence outside ordinary code.
    // The first recognized fence owns the decision; an empty one is not a
    // reason to silently activate a later choice instead.
    public static ReplyOptions? ParseOptions(string text)
    {
        var lines = Lines(text);
        for (int index = 0; index < lines.Count; index++)
        {
            var line = lines[index];
            if (!Fence(line.Text, out char marker, out int length, out string info)) continue;
            bool choice = marker == '`' && length == 3 && info is "options" or "options-multi";
            int close = index + 1;
            while (close < lines.Count && !Closes(lines[close].Text, marker, length)) close++;
            if (close == lines.Count) return null;
            if (choice)
            {
                var options = lines.Skip(index + 1).Take(close - index - 1)
                    .Select(value => value.Text.Trim()).Where(value => value.Length != 0).ToArray();
                return options.Length == 0 ? null
                    : new(info == "options-multi", options, line.Start, lines[close].End);
            }
            index = close;
        }
        return null;
    }

    public static string StripOptions(string text) => ParseOptions(text) is { } options ? StripOptions(text, options) : text;

    public static string StripOptions(string text, ReplyOptions options) =>
        Regex.Replace(text[..options.Start] + text[options.End..], @"(?:\r?\n){3,}", "\n\n",
            RegexOptions.CultureInvariant | RegexOptions.NonBacktracking).Trim();

    public static string Preview(string text, bool expanded)
    {
        if (expanded || text.Length <= FoldThreshold) return text;
        int end = FoldThreshold;
        if (char.IsHighSurrogate(text[end - 1]) && char.IsLowSurrogate(text[end])) end--;
        return text[..end];
    }

    public static Uri? SafeLink(string target) =>
        Uri.TryCreate(target, UriKind.Absolute, out var uri) &&
        uri.Scheme is "http" or "https" && !string.IsNullOrEmpty(uri.Host) &&
        string.IsNullOrEmpty(uri.UserInfo) && uri.IsWellFormedOriginalString() ? uri : null;

    public static IReadOnlyList<ReplyInline> ParseInline(string text)
    {
        var result = new List<ReplyInline>();
        int offset = 0;
        foreach (Match match in InlinePattern.Matches(text))
        {
            if (match.Index > offset) result.Add(new(ReplyInlineKind.Text, text[offset..match.Index]));
            if (match.Groups["image"].Success) result.Add(new(ReplyInlineKind.Text, match.Value));
            else if (match.Groups["code"].Success) result.Add(new(ReplyInlineKind.Code, match.Groups["code"].Value));
            else if (match.Groups["bold"].Success) result.Add(new(ReplyInlineKind.Bold, match.Groups["bold"].Value));
            else if (match.Groups["italic"].Success || match.Groups["underscore"].Success)
                result.Add(new(ReplyInlineKind.Italic, match.Groups["italic"].Success
                    ? match.Groups["italic"].Value : match.Groups["underscore"].Value));
            else
            {
                string target = match.Groups["target"].Value;
                result.Add(SafeLink(target) is not null
                    ? new(ReplyInlineKind.Link, match.Groups["label"].Value, target)
                    : new(ReplyInlineKind.Text, match.Value));
            }
            offset = match.Index + match.Length;
        }
        if (offset < text.Length) result.Add(new(ReplyInlineKind.Text, text[offset..]));
        return result;
    }

    // Native allowlist, not HTML or a browser. Code stays literal and every
    // other block is rendered from safe inline nodes. This is a small Markdown
    // subset, not a CommonMark implementation.
    public static IReadOnlyList<ReplyBlock> ParseBlocks(string text)
    {
        var lines = Lines(text);
        var result = new List<ReplyBlock>();
        int index = 0;
        while (index < lines.Count)
        {
            string line = lines[index].Text;
            if (string.IsNullOrWhiteSpace(line)) { index++; continue; }
            if (Fence(line, out char marker, out int length, out string info))
            {
                int close = index + 1;
                while (close < lines.Count && !Closes(lines[close].Text, marker, length)) close++;
                if (close == lines.Count)
                {
                    // A streamed/unclosed fence is still literal visible text.
                    result.Add(new(ReplyBlockKind.Code,
                        string.Join("\n", lines.Skip(index).Select(value => value.Text))));
                    break;
                }
                // A recognized decision fence that survived StripOptions is
                // empty or belongs to a later decision. Keep the whole fence
                // literal, rather than hiding an empty block or later choice.
                bool literalDecision = marker == '`' && length == 3 && info is "options" or "options-multi";
                int first = literalDecision ? index : index + 1;
                int count = literalDecision ? close - index + 1 : close - index - 1;
                result.Add(new(ReplyBlockKind.Code,
                    string.Join("\n", lines.Skip(first).Take(count).Select(value => value.Text)),
                    Language: info));
                index = close + 1;
                continue;
            }
            if (Special(line) is { } special)
            {
                result.Add(special); index++; continue;
            }
            var paragraph = new List<string> { line };
            index++;
            while (index < lines.Count && !string.IsNullOrWhiteSpace(lines[index].Text) &&
                !Fence(lines[index].Text, out _, out _, out _) && Special(lines[index].Text) is null)
                paragraph.Add(lines[index++].Text);
            result.Add(new(ReplyBlockKind.Paragraph, string.Join(" ", paragraph)));
        }
        return result;
    }

    private static ReplyBlock? Special(string line)
    {
        var heading = Regex.Match(line, @"^ {0,3}(#{1,6})[ \t]+(.+)$", RegexOptions.CultureInvariant);
        if (heading.Success) return new(ReplyBlockKind.Heading, heading.Groups[2].Value, heading.Groups[1].Length);
        var quote = Regex.Match(line, @"^ {0,3}>[ \t]?(.*)$", RegexOptions.CultureInvariant);
        if (quote.Success) return new(ReplyBlockKind.Quote, quote.Groups[1].Value);
        var bullet = Regex.Match(line, @"^ {0,3}[-*+][ \t]+(.+)$", RegexOptions.CultureInvariant);
        if (bullet.Success) return new(ReplyBlockKind.UnorderedItem, bullet.Groups[1].Value);
        var ordered = Regex.Match(line, @"^ {0,3}([0-9]{1,9})[.)][ \t]+(.+)$", RegexOptions.CultureInvariant);
        if (ordered.Success && int.TryParse(ordered.Groups[1].Value, NumberStyles.None, CultureInfo.InvariantCulture, out int number))
            return new(ReplyBlockKind.OrderedItem, ordered.Groups[2].Value, number);
        return null;
    }

    private static bool Fence(string line, out char marker, out int length, out string info)
    {
        marker = '\0'; length = 0; info = "";
        int indent = 0;
        while (indent < line.Length && line[indent] == ' ') indent++;
        if (indent > 3 || indent == line.Length || line[indent] is not ('`' or '~')) return false;
        marker = line[indent];
        int end = indent;
        while (end < line.Length && line[end] == marker) end++;
        length = end - indent;
        if (length < 3) return false;
        info = line[end..].Trim(' ', '\t');
        return marker != '`' || !info.Contains('`');
    }

    private static bool Closes(string line, char marker, int length) =>
        Fence(line, out char actual, out int count, out string info) &&
        actual == marker && count >= length && info.Length == 0;

    private readonly record struct SourceLine(string Text, int Start, int End);
    private static List<SourceLine> Lines(string text)
    {
        var result = new List<SourceLine>();
        int offset = 0;
        while (offset < text.Length)
        {
            int end = text.IndexOf('\n', offset);
            if (end < 0) end = text.Length;
            int contentEnd = end > offset && text[end - 1] == '\r' ? end - 1 : end;
            result.Add(new(text[offset..contentEnd], offset, end));
            offset = end < text.Length ? end + 1 : end;
        }
        return result;
    }
}
