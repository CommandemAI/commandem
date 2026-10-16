using Commandem.Contract;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

public sealed class ReplyFormattingTests
{
    [Theory]
    [InlineData("```options\nOne\nTwo\n```", false, "One|Two")]
    [InlineData("Before\n```options-multi  \t\r\n  First  \r\n\r\n Second\t\r\n```\t\r\nAfter", true, "First|Second")]
    [InlineData("   ```options\nSame\nSame\n```", false, "Same|Same")]
    [InlineData("```options\n- Keep this label\n1. Keep punctuation\n```", false, "- Keep this label|1. Keep punctuation")]
    [InlineData("```options\n日本語\nEmoji 🙂\n```", false, "日本語|Emoji 🙂")]
    public void CompleteOwnLineOptionsPreserveLabels(string raw, bool multi, string labels)
    {
        var options = Assert.IsType<ReplyOptions>(ReplyFormatting.ParseOptions(raw));
        Assert.Equal(multi, options.IsMulti);
        Assert.Equal(labels.Split('|'), options.Options);
        Assert.Contains("```options", raw[options.Start..options.End]);
        Assert.EndsWith("```", raw[options.Start..options.End].TrimEnd());
    }

    [Theory]
    [InlineData("")]
    [InlineData("Normal reply.")]
    [InlineData("Inline ```options\nOne\n``` text")]
    [InlineData("```Options\nOne\n```")]
    [InlineData("```options extra\nOne\n```")]
    [InlineData("~~~options\nOne\n~~~")]
    [InlineData("````options\nOne\n````")]
    [InlineData("    ```options\nOne\n    ```")]
    [InlineData("```options\nOne")]
    [InlineData("```options\n \t\n```")]
    [InlineData("```options\nOne\n``` not a closer")]
    [InlineData("```text\n```options\nOne\n```\n```")]
    [InlineData("````markdown\n```options\nOne\n```\n````")]
    [InlineData("~~~markdown\n```options\nOne\n```\n~~~")]
    [InlineData("```options\n\n```\n```options\nDo not activate later\n```")]
    public void NonDecisionExamplesStayLiteral(string raw)
    {
        Assert.Null(ReplyFormatting.ParseOptions(raw));
        Assert.Equal(raw, ReplyFormatting.StripOptions(raw));
    }

    [Fact]
    public void FirstDecisionOwnsItsSpanAndLaterFencesRemainVisible()
    {
        const string raw = "Before\n```options\nFirst\n```\nAfter\n```options-multi\nLater\n```";
        var parsed = Assert.IsType<ReplyOptions>(ReplyFormatting.ParseOptions(raw));
        Assert.False(parsed.IsMulti);
        Assert.Equal(new[] { "First" }, parsed.Options);
        Assert.Equal("```options\nFirst\n```", raw[parsed.Start..parsed.End]);
        const string expected = "Before\n\nAfter\n```options-multi\nLater\n```";
        Assert.Equal(expected, ReplyFormatting.StripOptions(raw));
        Assert.Equal(expected, ReplyFormatting.StripOptions(raw, parsed));
    }

    [Fact]
    public void OrdinaryCodeIsSkippedBeforeARealDecision()
    {
        const string raw = "````markdown\n```options\nLiteral\n```\n````\n```options\nReal\n```";
        var parsed = Assert.IsType<ReplyOptions>(ReplyFormatting.ParseOptions(raw));
        Assert.Equal(new[] { "Real" }, parsed.Options);
        Assert.StartsWith("````markdown\n```options\nLiteral\n```\n````", ReplyFormatting.StripOptions(raw));
    }

    [Theory]
    [InlineData("options")]
    [InlineData("options-multi")]
    public void EmptyDecisionFencesRemainVisibleAtTheRenderBoundary(string info)
    {
        string fence = "```" + info + "\n\n```";
        string raw = "Before\n" + fence + "\nAfter";
        Assert.Null(ReplyFormatting.ParseOptions(raw));
        var blocks = ReplyFormatting.ParseBlocks(ReplyFormatting.StripOptions(raw));
        Assert.Equal(fence, Assert.Single(blocks, block => block.Kind == ReplyBlockKind.Code).Text);
        Assert.Empty(ActiveInlineNodes(ReplyFormatting.StripOptions(raw)));
    }

    [Theory]
    [InlineData("options")]
    [InlineData("options-multi")]
    public void LaterUnconsumedDecisionFencesRetainTheirFullLiteralMarkers(string info)
    {
        string fence = "```" + info + "\nLater\n```";
        string raw = "Before\n```options\nFirst\n```\nBetween\n" + fence + "\nAfter";
        var first = Assert.IsType<ReplyOptions>(ReplyFormatting.ParseOptions(raw));
        Assert.Equal(new[] { "First" }, first.Options);
        string stripped = ReplyFormatting.StripOptions(raw, first);
        Assert.Equal(fence, Assert.Single(ReplyFormatting.ParseBlocks(stripped), block => block.Kind == ReplyBlockKind.Code).Text);
        Assert.Empty(ActiveInlineNodes(stripped));
    }

    [Theory]
    [InlineData("csharp")]
    [InlineData("text")]
    public void OrdinaryCodeRetainsItsBodyWhileHidingGenericFenceDelimiters(string language)
    {
        const string body = "[literal](https://example.invalid/code) **literal**";
        string raw = "```" + language + "\n" + body + "\n```";
        var code = Assert.Single(ReplyFormatting.ParseBlocks(raw));
        Assert.Equal(ReplyBlockKind.Code, code.Kind); Assert.Equal(body, code.Text); Assert.Equal(language, code.Language);
        Assert.Empty(ActiveInlineNodes(raw));
    }

    [Fact]
    public void MultiSelectionOrdersBySourceAndRetainsDuplicateLabels()
    {
        var options = Assert.IsType<ReplyOptions>(ReplyFormatting.ParseOptions("```options-multi\nSame\nOther\nSame\n```"));
        Assert.Equal("Same, Other, Same", options.Join([2, 0, 1]));
        Assert.Equal("Same, Same", options.Join([2, 0]));
        Assert.Null(options.Join([]));
        Assert.Null(options.Join([1, 1]));
        Assert.Null(options.Join([-1]));
        Assert.Null(options.Join([3]));
    }

    [Fact]
    public void SingleSelectionRequiresExactlyOneValidIndex()
    {
        var options = Assert.IsType<ReplyOptions>(ReplyFormatting.ParseOptions("```options\nFirst\nSecond\n```"));
        Assert.Equal("Second", options.Join([1]));
        Assert.Null(options.Join([])); Assert.Null(options.Join([0, 1]));
        Assert.Null(options.Join([1, 1])); Assert.Null(options.Join([-1])); Assert.Null(options.Join([2]));
    }

    [Theory]
    [InlineData("user")]
    [InlineData("system")]
    [InlineData("tool")]
    [InlineData("unknown")]
    public void OnlyAssistantHistoryGetsOptionsAndRichMetadata(string role)
    {
        const string raw = "Choose:\n```options\nFirst\n```";
        var source = new ChatMessage { Role = role, Text = raw };
        var card = Assert.Single(Presentation.ChatMessages(new ChatState { Messages = [source] }));
        Assert.Equal(raw, card.Text); Assert.Null(card.Options); Assert.False(card.IsAssistant); Assert.Same(source, card.Source);
    }

    [Fact]
    public void AssistantPresentationKeepsGeneratedSourceAndLiteralDetails()
    {
        var detail = new ChatDetail { Kind = "tool", Title = "Read", Text = "<input>", Output = "**literal output**", FilePath = "fixture.txt", Failed = true };
        var source = new ChatMessage { Role = "assistant", Text = "Choose:\n```options\nFirst\n```", Details = [detail] };
        var card = Assert.Single(Presentation.ChatMessages(new ChatState { Messages = [source] }));
        Assert.True(card.IsAssistant); Assert.False(card.IsUser); Assert.Same(source, card.Source);
        Assert.Equal("Choose:", card.Text); Assert.NotNull(card.Options); Assert.Same(detail, Assert.Single(card.Details));
        Assert.Contains("```options", source.Text);
    }

    [Fact]
    public void RichBlocksDistinguishHeadingsListsQuotesCodeAndPlainHtml()
    {
        const string raw = "# Heading\n\nParagraph one\ncontinued.\n\n> Quote\n- Bullet\n2. Ordered\n\n```csharp\n**literal**\n<script>alert(1)</script>\n```\n\n<div>literal HTML</div>";
        var blocks = ReplyFormatting.ParseBlocks(raw);
        Assert.Equal(new[] { ReplyBlockKind.Heading, ReplyBlockKind.Paragraph, ReplyBlockKind.Quote, ReplyBlockKind.UnorderedItem, ReplyBlockKind.OrderedItem, ReplyBlockKind.Code, ReplyBlockKind.Paragraph }, blocks.Select(b => b.Kind));
        Assert.Equal(1, blocks[0].Level); Assert.Equal("Paragraph one continued.", blocks[1].Text);
        Assert.Equal(2, blocks[4].Level); Assert.Equal("csharp", blocks[5].Language);
        Assert.Equal("**literal**\n<script>alert(1)</script>", blocks[5].Text);
        Assert.Equal("<div>literal HTML</div>", blocks[6].Text);
    }

    [Theory]
    [InlineData("```csharp\n**unfinished**")]
    [InlineData("~~~text\nunterminated")]
    public void IncompleteCodeRemainsVisibleText(string raw)
    {
        var block = Assert.Single(ReplyFormatting.ParseBlocks(raw));
        Assert.Contains(raw[(raw.IndexOf('\n') + 1)..], block.Text);
        Assert.Empty(ActiveInlineNodes(raw));
    }

    [Fact]
    public void InlineSubsetDistinguishesCodeFromFormatting()
    {
        var nodes = ReplyFormatting.ParseInline("**bold** *italic* _also italic_ `**code**` [docs](https://example.invalid/docs)");
        Assert.Equal("bold", Assert.Single(nodes, x => x.Kind == ReplyInlineKind.Bold).Text);
        Assert.Equal(new[] { "italic", "also italic" }, nodes.Where(x => x.Kind == ReplyInlineKind.Italic).Select(x => x.Text));
        Assert.Equal("**code**", Assert.Single(nodes, x => x.Kind == ReplyInlineKind.Code).Text);
        Assert.Equal("https://example.invalid/docs", Assert.Single(nodes, x => x.Kind == ReplyInlineKind.Link).Target);
    }

    [Theory]
    [InlineData("https://example.invalid/docs")]
    [InlineData("http://example.invalid:8080/a?b=c#part")]
    [InlineData("HTTPS://example.invalid/docs")]
    public void OnlyExplicitHealthyHttpLinksAreActionable(string target)
    {
        Assert.NotNull(ReplyFormatting.SafeLink(target));
        Assert.Equal(ReplyInlineKind.Link, Assert.Single(ReplyFormatting.ParseInline("[label](" + target + ")")).Kind);
    }

    [Theory]
    [InlineData("javascript:alert(1)")]
    [InlineData("data:text/html,synthetic")]
    [InlineData("file:///synthetic.txt")]
    [InlineData("commandem://dispatch/fixture")]
    [InlineData("mailto:fixture@example.invalid")]
    [InlineData("/relative/path")]
    [InlineData("https://")]
    [InlineData("https://user:password@example.invalid/")]
    [InlineData("https://example.invalid/space here")]
    public void UnsafeLinksRemainLiteralWithoutNavigation(string target)
    {
        Assert.Null(ReplyFormatting.SafeLink(target));
        string raw = "[label](" + target + ")";
        var nodes = ReplyFormatting.ParseInline(raw);
        Assert.DoesNotContain(nodes, node => node.Kind == ReplyInlineKind.Link);
        Assert.Equal(raw, string.Concat(nodes.Select(node => node.Text)));
    }

    [Theory]
    [InlineData("![label](https://example.invalid/image.png)")]
    [InlineData("Before ![label](https://example.invalid/image.png) after")]
    [InlineData("![**label**](https://example.invalid/image.png)")]
    public void UnsupportedImagesStayLiteral(string raw)
    {
        var nodes = ReplyFormatting.ParseInline(raw);
        Assert.DoesNotContain(nodes, node => node.Kind == ReplyInlineKind.Link);
        Assert.Equal(raw, string.Concat(nodes.Select(node => node.Text)));
    }

    [Theory]
    [InlineData(false)]
    [InlineData(true)]
    public void FoldedAndStreamingCodeNeverActivatesLinksOrEmphasis(bool fold)
    {
        const string body = "[literal link](https://example.invalid/code) **literal bold**\n";
        string raw = "```csharp\n" + body + (fold ? new string('x', 2100) + "\n```" : "");
        string shown = fold ? ReplyFormatting.Preview(raw, false) : raw;
        Assert.Empty(ActiveInlineNodes(shown));
        Assert.Contains("[literal link](https://example.invalid/code)", string.Join("\n", ReplyFormatting.ParseBlocks(shown).Select(block => block.Text)));
        if (fold) Assert.Equal(ReplyFormatting.FoldThreshold, shown.Length);
    }

    private static IEnumerable<ReplyInline> ActiveInlineNodes(string text) => ReplyFormatting.ParseBlocks(text)
        .Where(block => block.Kind != ReplyBlockKind.Code)
        .SelectMany(block => ReplyFormatting.ParseInline(block.Text))
        .Where(node => node.Kind is ReplyInlineKind.Link or ReplyInlineKind.Bold or ReplyInlineKind.Italic);

    [Fact]
    public void FoldingUsesUtf16BoundaryWithoutSplittingAnEmojiAndExpansionRestoresText()
    {
        string raw = new string('a', ReplyFormatting.FoldThreshold - 1) + "🙂" + "tail";
        Assert.Equal(ReplyFormatting.FoldThreshold - 1, ReplyFormatting.Preview(raw, false).Length);
        Assert.Equal(raw, ReplyFormatting.Preview(raw, true));
        string exact = new('x', ReplyFormatting.FoldThreshold);
        Assert.Equal(exact, ReplyFormatting.Preview(exact, false));
    }
}
