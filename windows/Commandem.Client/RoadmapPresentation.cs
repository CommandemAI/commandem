using System.Globalization;
using System.Text.Json;
using System.Text.Json.Serialization;
using Commandem.Contract;

namespace Commandem.Windows.Client;

// Presentation records only. The API continues to use generated contract types.
public sealed record RoadmapProjectCard(string Project, string Progress, string CurrentMission);
public sealed record RoadmapMissionCard(string Project, string Title, string Status,
    string TaskProgress, string? Due, string? Note);
public sealed record RoadmapMissionGroup(string Label, IReadOnlyList<RoadmapMissionCard> Missions);
public sealed record RoadmapDisplay(string Summary, IReadOnlyList<RoadmapProjectCard>? Projects,
    IReadOnlyList<RoadmapMissionGroup>? MissionGroups)
{
    public string? ProjectNotice => Projects is null ? "Project rollups unavailable."
        : Projects.Count == 0 ? "No project rollups returned." : null;
    public string? MissionNotice => MissionGroups is null ? "Missions unavailable."
        : MissionGroups.Count == 0 ? "No missions returned." : null;

    // Serialize the complete displayed shape, rather than concatenating text
    // with separators that can occur in server titles, dates or notes. Ignore
    // this property itself to avoid recursion. Lists retain their display order.
    [JsonIgnore]
    public string RenderKey => JsonSerializer.Serialize(this);
}

public static class RoadmapPresentation
{
    private static readonly string[] GroupOrder = ["Now", "Next", "Later", "Done", "Other"];

    public static RoadmapDisplay From(RoadmapResponse? response)
    {
        if (response is null) return new("No roadmap snapshot loaded. Read-only.", null, null);
        var projects = response.Projects?.Select(project => new RoadmapProjectCard(
            Name(project.Project, "Unnamed project"), Progress(project.MissionsDone, project.MissionsTotal),
            string.IsNullOrWhiteSpace(project.Now) ? "Current mission not reported." : "Current: " + project.Now)).ToArray();
        var groups = response.Missions is null ? null : GroupOrder.Select(label => new RoadmapMissionGroup(label,
            response.Missions.Where(mission => Group(mission.Status) == label).Select(mission => new RoadmapMissionCard(
                Name(mission.Project, "Unnamed project"), Name(mission.Title, "Untitled mission"), Status(mission.Status),
                Tasks(mission.TasksDone, mission.TasksTotal), Present(mission.Due), Present(mission.Note))).ToArray()))
            .Where(group => group.Missions.Count != 0).ToArray();
        var active = response.Active < 0 ? "Active project count unavailable."
            : Presentation.Count(response.Active, "active project") + ".";
        return new(Progress(response.MissionsDone, response.MissionsTotal) + ". " + active + " Read-only.", projects, groups);
    }

    private static string Group(string? status) => status switch
    {
        "now" => "Now", "next" => "Next", "later" => "Later", "done" => "Done", _ => "Other"
    };

    private static string Status(string? status) => status switch
    {
        "now" => "Now", "next" => "Next", "later" => "Later", "done" => "Done",
        _ => string.IsNullOrWhiteSpace(status) ? "Status unavailable" : status
    };

    private static string Progress(int done, int total) => done < 0 || total < 0
        ? "Mission progress unavailable (invalid reported count)"
        : Number(done) + " of " + Presentation.Count(total, "mission") + " done";

    private static string Tasks(int? done, int? total)
    {
        if (done is < 0 || total is < 0) return "Task progress unavailable (invalid reported count).";
        if (done is null && total is null) return "Task progress unavailable.";
        if (done is null) return "Tasks done unavailable; " + Presentation.Count(total!.Value, "task") + " total.";
        if (total is null) return Presentation.Count(done.Value, "task") + " done; total unavailable.";
        return Number(done.Value) + " of " + Presentation.Count(total.Value, "task") + " done.";
    }

    private static string Number(int value) => value.ToString(CultureInfo.InvariantCulture);
    private static string Name(string? value, string fallback) => string.IsNullOrWhiteSpace(value) ? fallback : value;
    private static string? Present(string? value) => string.IsNullOrWhiteSpace(value) ? null : value;
}
