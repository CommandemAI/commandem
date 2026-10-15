using Commandem.Contract;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

// Presentation rows preserve message boundaries without duplicating wire DTOs.
public sealed class ChatPresentationTests
{
    [Fact]
    public void LoadedHistoryRetainsSeparateBodiesAndPlainSpeakerLabels()
    {
        var rows = Presentation.ChatMessages(new ChatState { Messages = [
            new ChatMessage { Role = "user", Text = "First synthetic message" },
            new ChatMessage { Role = "assistant", Text = "Second synthetic message" }] });
        Assert.Collection(rows,
            row => { Assert.Equal("You", row.Speaker); Assert.Equal("First synthetic message", row.Text); Assert.True(row.IsUser); },
            row => { Assert.Equal("Agent", row.Speaker); Assert.Equal("Second synthetic message", row.Text); Assert.False(row.IsUser); });
    }

    [Fact]
    public void AnUnsentDraftIsNotPresentedAsASentMessage()
    {
        Assert.Empty(Presentation.ChatMessages(new ChatState { Draft = "Not sent" }));
    }

    [Theory]
    [InlineData(true, false)]
    [InlineData(false, true)]
    public void StreamingAndUncertainAttemptsKeepExactlyOneTransientUserAndAssistantRow(bool sending, bool retry)
    {
        var state = new ChatState { IsSending = sending, CanRetry = retry, AttemptKey = "synthetic-logical-turn", Draft = "Synthetic prompt", AssistantText = "Partial synthetic response" };
        var rows = Presentation.ChatMessages(state);
        Assert.Collection(rows,
            row => { Assert.Equal("You", row.Speaker); Assert.Equal("Synthetic prompt", row.Text); },
            row => { Assert.Equal("Agent", row.Speaker); Assert.Equal("Partial synthetic response", row.Text); });
    }

    [Fact]
    public void CompletedHistoryDoesNotDuplicateTheRetainedStreamingBuffer()
    {
        var state = new ChatState { Completed = true, AttemptKey = "synthetic-logical-turn", AssistantText = "Completed synthetic response", Messages = [
            new ChatMessage { Role = "user", Text = "Synthetic prompt" },
            new ChatMessage { Role = "assistant", Text = "Completed synthetic response" }] };
        var rows = Presentation.ChatMessages(state);
        Assert.Equal(2, rows.Count);
        Assert.Single(rows, row => row.Text == "Completed synthetic response");
    }

    [Theory]
    [InlineData("system", "System")]
    [InlineData("tool", "Tool")]
    [InlineData("future_role", "Message")]
    public void AdditiveRolesKeepTheirActualContentWithoutRawRoleIdentifiers(string role, string speaker)
    {
        var row = Assert.Single(Presentation.ChatMessages(new ChatState { Messages = [new ChatMessage { Role = role, Text = "Synthetic <literal> content" }] }));
        Assert.Equal(speaker, row.Speaker); Assert.Equal("Synthetic <literal> content", row.Text);
    }
}
