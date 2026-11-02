using Commandem.Contract;
using Commandem.Windows.Client;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Documents;
using Microsoft.UI.Xaml.Media;
using Windows.UI.Text;

namespace Commandem.Windows;

// This is the production message body, also linked by the synthetic native
// fixture. Text is rendered with native elements; no HTML or web view runs.
internal sealed class ChatReplyView : UserControl
{
    private readonly StackPanel content = new() { Spacing = 8 };
    private readonly RichTextBlock body = new() { IsTextSelectionEnabled = true, TextWrapping = TextWrapping.Wrap };
    private readonly Button expand = new() { Content = "Show full message" };
    private readonly TextBlock omission = new() { TextWrapping = TextWrapping.Wrap, IsTextSelectionEnabled = true };
    private readonly StackPanel details = new() { Spacing = 6 };
    private readonly StackPanel choices = new() { Spacing = 5 };
    private readonly List<(DependencyObject Element, string Suffix)> identifiers = [];
    private readonly List<Control> choiceControls = [];
    private readonly HashSet<int> selected = [];
    private readonly Func<long, ChatMessage, IReadOnlyList<int>, bool> stage;
    private ChatMessageCard? rendered;
    private ChatDetail[] renderedDetails = [];
    private string? originalText;
    private long generation = -1;
    private int index;
    private bool expanded, choicesEnabled;
    private Button? useSelected;

    public ChatReplyView(Func<long, ChatMessage, IReadOnlyList<int>, bool> stage)
    {
        this.stage = stage;
        expand.Click += (_, _) => { expanded = true; RenderBody(); };
        content.Children.Add(body);
        content.Children.Add(expand);
        content.Children.Add(omission);
        content.Children.Add(details);
        content.Children.Add(choices);
        Content = content;
    }

    public void Update(ChatMessageCard card, long epoch, int messageIndex, bool canUseChoices)
    {
        string sourceText = card.Source?.Text ?? card.Text;
        bool changed = rendered is null || epoch != generation ||
            !ReferenceEquals(rendered.Source, card.Source) || originalText != sourceText ||
            rendered.Text != card.Text || rendered.IsAssistant != card.IsAssistant ||
            !renderedDetails.SequenceEqual(card.Details);
        rendered = card;
        originalText = sourceText;
        generation = epoch;
        index = messageIndex;
        choicesEnabled = canUseChoices && card.IsAssistant && card.Source is not null;
        if (changed)
        {
            expanded = false;
            selected.Clear();
            identifiers.Clear();
            choiceControls.Clear();
            renderedDetails = card.Details.ToArray();
            RenderBody();
            RenderDetails();
            RenderChoices();
        }
        UpdateIdentifiers();
        foreach (var control in choiceControls) control.IsEnabled = choicesEnabled;
        UpdateUseSelected();
    }

    private void RenderBody()
    {
        if (rendered is null) return;
        // Re-expansion must retain identifiers on choice/detail controls.
        identifiers.RemoveAll(entry => entry.Suffix.StartsWith("Block", StringComparison.Ordinal) ||
            entry.Suffix.StartsWith("Link", StringComparison.Ordinal));
        body.Blocks.Clear();
        string preview = ReplyFormatting.Preview(rendered.Text, expanded);
        var blocks = rendered.IsAssistant ? ReplyFormatting.ParseBlocks(preview)
            : new[] { new ReplyBlock(ReplyBlockKind.Paragraph, preview) };
        int blockIndex = 0, linkIndex = 0;
        foreach (var block in blocks)
        {
            var paragraph = new Paragraph();
            Identify(paragraph, "Block" + blockIndex++);
            switch (block.Kind)
            {
                case ReplyBlockKind.Code:
                    paragraph.FontFamily = new FontFamily("Consolas");
                    paragraph.FontSize = 13;
                    paragraph.Inlines.Add(new Run { Text = block.Text });
                    break;
                default:
                    if (block.Kind == ReplyBlockKind.Heading)
                    {
                        paragraph.FontSize = Math.Max(16, 27 - Math.Clamp(block.Level, 1, 6) * 2);
                        paragraph.FontWeight = Microsoft.UI.Text.FontWeights.SemiBold;
                    }
                    else if (block.Kind == ReplyBlockKind.Quote) paragraph.FontStyle = FontStyle.Italic;
                    if (block.Kind == ReplyBlockKind.UnorderedItem) paragraph.Inlines.Add(new Run { Text = "• " });
                    if (block.Kind == ReplyBlockKind.OrderedItem) paragraph.Inlines.Add(new Run { Text = Math.Max(1, block.Level) + ". " });
                    foreach (var part in rendered.IsAssistant ? ReplyFormatting.ParseInline(block.Text)
                        : new[] { new ReplyInline(ReplyInlineKind.Text, block.Text) })
                    {
                        Inline inline;
                        switch (part.Kind)
                        {
                            case ReplyInlineKind.Bold:
                                var bold = new Bold(); bold.Inlines.Add(new Run { Text = part.Text }); inline = bold;
                                break;
                            case ReplyInlineKind.Italic:
                                var italic = new Italic(); italic.Inlines.Add(new Run { Text = part.Text }); inline = italic;
                                break;
                            case ReplyInlineKind.Code:
                                inline = new Run { Text = part.Text, FontFamily = new FontFamily("Consolas") };
                                break;
                            case ReplyInlineKind.Link when ReplyFormatting.SafeLink(part.Target ?? "") is Uri target:
                                // NavigateUri acts only on the user's explicit link activation.
                                var link = new Hyperlink { NavigateUri = target };
                                link.Inlines.Add(new Run { Text = part.Text });
                                Identify(link, "Link" + linkIndex++);
                                AutomationProperties.SetName(link, part.Text + ", " + target.AbsoluteUri);
                                inline = link;
                                break;
                            default: inline = new Run { Text = part.Text }; break;
                        }
                        paragraph.Inlines.Add(inline);
                    }
                    break;
            }
            body.Blocks.Add(paragraph);
        }
        body.Visibility = preview.Length == 0 ? Visibility.Collapsed : Visibility.Visible;
        expand.Visibility = !expanded && rendered.Text.Length > ReplyFormatting.FoldThreshold ? Visibility.Visible : Visibility.Collapsed;
        UpdateIdentifiers();
    }

    private void RenderDetails()
    {
        details.Children.Clear();
        omission.Text = rendered?.EarlierStepsNotice ?? "";
        omission.Visibility = omission.Text.Length == 0 ? Visibility.Collapsed : Visibility.Visible;
        Identify(omission, "EarlierSteps");
        if (rendered is null) return;
        int groupIndex = 0;
        foreach (var group in rendered.ActivityGroups)
        {
            string suffix = "Activity" + groupIndex++;
            var text = new StackPanel { Spacing = 6 };
            if (group.Kind == "reasoning" && group.AllEmpty)
                text.Children.Add(Literal(group.Label + ". Reasoning text unavailable.", suffix));
            for (int member = 0; member < group.Details.Count; member++)
            {
                var detail = group.Details[member];
                string detailID = "Detail" + group.SourceIndexes[member];
                if (group.Kind == "tools") text.Children.Add(Literal(DetailTitle(detail), detailID + "Title"));
                if (detail.Failed) text.Children.Add(Literal("Failed", detailID + "Failure"));
                if (!string.IsNullOrEmpty(detail.Text)) text.Children.Add(Literal(detail.Text, detailID + "Text"));
                if (!string.IsNullOrEmpty(detail.Output)) text.Children.Add(Literal(detail.Output, detailID + "Output"));
                if (!string.IsNullOrEmpty(detail.FilePath)) text.Children.Add(Literal(detail.FilePath, detailID + "Path"));
            }
            // A single readable reasoning record stays visible without a tap.
            if (group.Kind == "reasoning" && !group.Expandable)
            {
                details.Children.Add(text);
                continue;
            }
            string title = group.Kind is "tools" or "reasoning" ? group.Label
                : DetailTitle(group.Details[0]) + (group.Details[0].Failed ? " (failed)" : "");
            var detailView = new Expander
            {
                Header = title, Content = text,
                IsExpanded = false, HorizontalAlignment = HorizontalAlignment.Stretch,
                HorizontalContentAlignment = HorizontalAlignment.Stretch
            };
            Identify(detailView, suffix);
            details.Children.Add(detailView);
        }
        details.Visibility = renderedDetails.Length == 0 ? Visibility.Collapsed : Visibility.Visible;
    }

    private static string DetailTitle(ChatDetail detail) => !string.IsNullOrWhiteSpace(detail.Title) ? detail.Title
        : detail.Kind == "thinking" ? "Reasoning" : detail.Kind == "tool" ? "Tool call" : "Activity";

    private void RenderChoices()
    {
        choices.Children.Clear();
        useSelected = null;
        if (rendered?.IsAssistant != true || rendered.Options is not ReplyOptions options)
        {
            choices.Visibility = Visibility.Collapsed;
            return;
        }
        choices.Visibility = Visibility.Visible;
        var label = Literal(options.IsMulti ? "Choose any, then edit your message below." : "Choose one to edit your message below.", "ChoiceHint");
        label.FontFamily = new FontFamily("Segoe UI");
        choices.Children.Add(label);
        long epoch = generation;
        ChatMessage? source = rendered.Source;
        bool IsCurrentChoice(Control control) => choicesEnabled && epoch == generation &&
            ReferenceEquals(source, rendered?.Source) && choiceControls.Contains(control);
        for (int optionIndex = 0; optionIndex < options.Options.Count; optionIndex++)
        {
            int selectedIndex = optionIndex;
            var caption = new TextBlock { Text = options.Options[optionIndex], TextWrapping = TextWrapping.Wrap };
            if (options.IsMulti)
            {
                var check = new CheckBox { Content = caption, HorizontalAlignment = HorizontalAlignment.Stretch };
                Identify(check, "Choice" + optionIndex);
                check.Checked += (_, _) => { if (IsCurrentChoice(check)) { selected.Add(selectedIndex); UpdateUseSelected(); } };
                check.Unchecked += (_, _) => { if (IsCurrentChoice(check)) { selected.Remove(selectedIndex); UpdateUseSelected(); } };
                choices.Children.Add(check); choiceControls.Add(check);
            }
            else
            {
                var choice = new Button { Content = caption, HorizontalAlignment = HorizontalAlignment.Stretch };
                Identify(choice, "Option" + optionIndex);
                choice.Click += (_, _) => { if (choicesEnabled && source is not null) stage(epoch, source, new[] { selectedIndex }); };
                choices.Children.Add(choice); choiceControls.Add(choice);
            }
        }
        if (options.IsMulti)
        {
            useSelected = new Button();
            Identify(useSelected, "Use");
            useSelected.Click += (_, _) =>
            {
                if (choicesEnabled && source is not null && selected.Count > 0) stage(epoch, source, selected.Order().ToArray());
            };
            choices.Children.Add(useSelected);
        }
    }

    private void UpdateUseSelected()
    {
        if (useSelected is null) return;
        useSelected.Content = "Use " + selected.Count + " selected";
        useSelected.IsEnabled = choicesEnabled && selected.Count > 0;
    }

    private TextBlock Literal(string value, string suffix)
    {
        var text = new TextBlock { Text = value, TextWrapping = TextWrapping.Wrap, IsTextSelectionEnabled = true, FontFamily = new FontFamily("Consolas"), FontSize = 13 };
        Identify(text, suffix);
        return text;
    }

    private void Identify(DependencyObject element, string suffix) => identifiers.Add((element, suffix));

    private void UpdateIdentifiers()
    {
        AutomationProperties.SetAutomationId(body, "P2MessageBody" + index);
        AutomationProperties.SetAutomationId(expand, "P2Reply" + index + "Expand");
        foreach (var (element, suffix) in identifiers) AutomationProperties.SetAutomationId(element, "P2Reply" + index + suffix);
    }
}
