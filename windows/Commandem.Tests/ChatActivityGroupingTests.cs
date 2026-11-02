using System.Text.Json;
using Commandem.Contract;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

public sealed class ChatActivityGroupingTests
{
    private static JsonElement Corpus => JsonDocument.Parse(File.ReadAllText(Path.Combine(
        AppContext.BaseDirectory, "Fixtures", "transcript_presentation", "v1.json"))).RootElement;

    public static IEnumerable<object[]> Cases() => Corpus.GetProperty("cases").EnumerateArray()
        .Select(item => new object[] { item.GetProperty("id").GetString()! });

    // Read the actual presentation property without requiring a new API to
    // compile on the untreated source. Absence is a capability failure, never
    // a fabricated implementation of grouping inside the test.
    private static JsonElement Groups(ChatMessageCard card)
    {
        var property = card.GetType().GetProperty("ActivityGroups");
        Assert.NotNull(property);
        return JsonSerializer.SerializeToElement(property.GetValue(card));
    }

    [Theory]
    [MemberData(nameof(Cases))]
    public void SharedCorpusPreservesGroupingCountsTextAndMessageBoundaries(string id)
    {
        var fixture = Corpus.GetProperty("cases").EnumerateArray().Single(c => c.GetProperty("id").GetString() == id);
        var tools = new List<string>();
        var reasoning = new List<string>();
        var visible = new List<string>();
        var textById = new Dictionary<string, string>();
        foreach (var message in fixture.GetProperty("messages").EnumerateArray())
        {
            var source = message.Deserialize<ChatMessage>()!;
            string original = JsonSerializer.Serialize(source);
            var card = Assert.Single(Presentation.ChatMessages(new ChatState { Messages = [source] }));
            Assert.Same(source, card.Source);
            Assert.Equal(source.Text, card.Text);
            if (card.Text.Length > 0) visible.Add(message.GetProperty("id").GetString()!);
            var details = message.TryGetProperty("details", out var raw) ? raw.EnumerateArray().ToArray() : [];
            var seen = new List<int>();
            foreach (var group in Groups(card).EnumerateArray())
            {
                var indexes = group.GetProperty("SourceIndexes").EnumerateArray().Select(i => i.GetInt32()).ToArray();
                seen.AddRange(indexes);
                string[] members = indexes.Select(i => details[i].GetProperty("id").GetString()!).ToArray();
                var projected = group.GetProperty("Details").EnumerateArray().ToArray();
                Assert.Equal(indexes.Length, projected.Length);
                for (int i = 0; i < indexes.Length; i++)
                {
                    Assert.Equal(source.Details![indexes[i]], projected[i].Deserialize<ChatDetail>());
                    Assert.True(textById.TryAdd(members[i], projected[i].GetProperty("text").GetString()!));
                }
                string signature = string.Join(",", members) + ":" + group.GetProperty("Steps").GetInt64();
                if (group.GetProperty("Kind").GetString() == "tools") tools.Add(signature);
                if (group.GetProperty("Kind").GetString() == "reasoning" &&
                    (group.GetProperty("Expandable").GetBoolean() || group.GetProperty("AllEmpty").GetBoolean()))
                    reasoning.Add(signature + ":" + group.GetProperty("Expandable").GetBoolean());
            }
            Assert.Equal(Enumerable.Range(0, details.Length), seen.Order());
            Assert.Equal(original, JsonSerializer.Serialize(source));
            if (source.EarlierSteps is > 0)
                Assert.Equal(source.EarlierSteps + " earlier steps not shown", card.GetType().GetProperty("EarlierStepsNotice")?.GetValue(card));
        }
        var expected = fixture.GetProperty("expected");
        Assert.Equal(expected.GetProperty("tool_groups").EnumerateArray().Select(g => Members(g) + ":" + g.GetProperty("steps").GetInt64()), tools);
        Assert.Equal(expected.GetProperty("thinking_groups").EnumerateArray().Select(g => Members(g) + ":" +
            (g.TryGetProperty("steps", out var steps) ? steps.GetInt64() : g.GetProperty("members").GetArrayLength()) + ":" + g.GetProperty("expandable").GetBoolean()), reasoning);
        Assert.Equal(expected.GetProperty("visible_text_ids").EnumerateArray().Select(x => x.GetString()), visible);
        Assert.Equal(expected.GetProperty("detail_texts").EnumerateObject().OrderBy(x => x.Name).Select(x => (x.Name, x.Value.GetString())),
            textById.OrderBy(x => x.Key).Select(x => (x.Key, (string?)x.Value)));
    }

    private static string Members(JsonElement group) => string.Join(",", group.GetProperty("members").EnumerateArray().Select(x => x.GetString()));

    [Fact]
    public void EmptyLegacyMessageHasNoActivityOrOmission()
    {
        var card = Assert.Single(Presentation.ChatMessages(new ChatState { Messages = [new() { Role = "assistant", Text = "Answer" }] }));
        Assert.Empty(card.Details);
        Assert.Equal("Answer", card.Text);
        Assert.Null(card.GetType().GetProperty("EarlierStepsNotice")?.GetValue(card));
    }

    [Fact]
    public void UnknownKindsBreakRunsAndOutputOnlyDoesNotAddToolCalls()
    {
        var card = Card([new() { Kind = "tool", Title = "Read", Text = "a" },
            new() { Kind = "future-kind", Title = "Visible", Text = "b" }, new() { Kind = "tool", Title = "Read", Text = "c" }]);
        Assert.Equal(new[] { "detail", "detail", "detail" }, Groups(card).EnumerateArray().Select(g => g.GetProperty("Kind").GetString()));
        var group = Assert.Single(Groups(Card([new() { Kind = "tool", Title = "Read", Text = "a" },
            new() { Kind = "tool", Output = "orphan output" }, new() { Kind = "tool", Title = "Read", Text = "b" }])).EnumerateArray());
        Assert.Equal(2, group.GetProperty("Steps").GetInt64());
        Assert.Equal(3, group.GetProperty("Details").GetArrayLength());
    }

    [Fact]
    public void ReasoningNormalizesZeroAndCountsBeyondIntWithoutInventingReadableText()
    {
        var group = Assert.Single(Groups(Card([new() { Kind = "thinking", StepCount = int.MaxValue },
            new() { Kind = "thinking", StepCount = int.MaxValue }, new() { Kind = "thinking", StepCount = 0 }])).EnumerateArray());
        Assert.Equal(2L * int.MaxValue + 1, group.GetProperty("Steps").GetInt64());
        Assert.True(group.GetProperty("AllEmpty").GetBoolean());
        Assert.False(group.GetProperty("Expandable").GetBoolean());
    }

    private static ChatMessageCard Card(List<ChatDetail> details) => Assert.Single(Presentation.ChatMessages(
        new ChatState { Messages = [new() { Role = "assistant", Text = "Visible answer", Details = details }] }));
}
