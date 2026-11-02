using Commandem.Contract;

namespace Commandem.Windows.Client;

// Client-only projection of already-normalized wire details. Indexes, rather
// than text or correlation IDs, retain distinct equal records and their order.
public sealed record ChatActivityGroup(string Kind, IReadOnlyList<int> SourceIndexes,
    IReadOnlyList<ChatDetail> Details, long Steps, bool Expandable, bool AllEmpty)
{
    public string Label => Kind == "tools" ? "Ran " + Steps + " tools"
        : Steps + " reasoning step" + (Steps == 1 ? "" : "s");
}

public static class ChatActivity
{
    private static bool ToolCall(ChatDetail detail) => !(!string.IsNullOrEmpty(detail.Output) &&
        string.IsNullOrEmpty(detail.Title) && string.IsNullOrEmpty(detail.Text) && string.IsNullOrEmpty(detail.FilePath));

    public static IReadOnlyList<ChatActivityGroup> Group(IReadOnlyList<ChatDetail> details)
    {
        var groups = new List<ChatActivityGroup>();
        int start = 0;
        while (start < details.Count)
        {
            if (details[start].Kind is not ("tool" or "thinking"))
            {
                groups.Add(new("detail", [start], [details[start]], 1, true, false));
                start++;
                continue;
            }
            int end = start;
            while (end < details.Count && details[end].Kind is "tool" or "thinking") end++;
            var tools = Enumerable.Range(start, end - start).Where(i => details[i].Kind == "tool").ToArray();
            var reasoning = Enumerable.Range(start, end - start).Where(i => details[i].Kind == "thinking").ToArray();
            long toolSteps = tools.LongCount(i => ToolCall(details[i]));
            long reasoningSteps = reasoning.Sum(i => (long)Math.Max(1, details[i].StepCount ?? 1));
            bool allEmpty = reasoning.All(i => string.IsNullOrWhiteSpace(details[i].Text));
            bool emittedTools = false, emittedReasoning = false;
            for (int i = start; i < end; i++)
            {
                if (details[i].Kind == "tool" && toolSteps >= 2)
                {
                    if (!emittedTools) groups.Add(new("tools", tools, tools.Select(index => details[index]).ToArray(), toolSteps, true, false));
                    emittedTools = true;
                }
                else if (details[i].Kind == "thinking")
                {
                    if (!emittedReasoning) groups.Add(new("reasoning", reasoning,
                        reasoning.Select(index => details[index]).ToArray(), reasoningSteps, !allEmpty && reasoningSteps >= 2, allEmpty));
                    emittedReasoning = true;
                }
                else groups.Add(new("detail", [i], [details[i]], ToolCall(details[i]) ? 1 : 0, true, false));
            }
            start = end;
        }
        return groups;
    }
}
