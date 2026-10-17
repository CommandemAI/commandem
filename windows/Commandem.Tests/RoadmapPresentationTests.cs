using System.Globalization;
using Commandem.Contract;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

public sealed class RoadmapPresentationTests
{
    [Fact]
    public void RootSummaryUsesReportedTotalsInsteadOfProjectSumsOrVisibleMissions()
    {
        var display = RoadmapPresentation.From(Fixture());
        Assert.Equal("12 of 30 missions done. 7 active projects. Read-only.", display.Summary);
        var projects = Assert.IsAssignableFrom<IReadOnlyList<RoadmapProjectCard>>(display.Projects);
        Assert.Equal(["Harbor", "Lantern"], projects.Select(row => row.Project));
        Assert.Equal(["2 of 8 missions done", "3 of 5 missions done"], projects.Select(row => row.Progress));
        Assert.Equal("Current: Ship native roadmap", projects[0].CurrentMission);
        Assert.Equal("Current mission not reported.", projects[1].CurrentMission);
    }

    [Fact]
    public void NoSnapshotNullCollectionsAndEmptyCollectionsAreDistinct()
    {
        var none = RoadmapPresentation.From(null);
        var missing = RoadmapPresentation.From(new RoadmapResponse());
        var empty = RoadmapPresentation.From(new RoadmapResponse { Projects = [], Missions = [] });
        Assert.Equal("No roadmap snapshot loaded. Read-only.", none.Summary);
        Assert.Equal("Project rollups unavailable.", missing.ProjectNotice);
        Assert.Equal("Missions unavailable.", missing.MissionNotice);
        Assert.Equal("No project rollups returned.", empty.ProjectNotice);
        Assert.Equal("No missions returned.", empty.MissionNotice);
        Assert.NotEqual(none.RenderKey, missing.RenderKey);
        Assert.NotEqual(missing.RenderKey, empty.RenderKey);
        Assert.Equal("0 of 0 missions done. 0 active projects. Read-only.", empty.Summary);
    }

    [Fact]
    public void MissingProjectRollupsDoNotHideValidMissionsAndViceVersa()
    {
        var response = Fixture();
        var missionsOnly = RoadmapPresentation.From(response with { Projects = null });
        Assert.Null(missionsOnly.Projects);
        Assert.Equal(6, missionsOnly.MissionGroups!.Sum(group => group.Missions.Count));
        var projectsOnly = RoadmapPresentation.From(response with { Missions = null });
        Assert.Null(projectsOnly.MissionGroups);
        Assert.Equal(2, projectsOnly.Projects!.Count);
    }

    [Fact]
    public void KnownGroupsHavePlainLabelsAndStableWithinGroupOrderWhileUnknownsRemainVisible()
    {
        var display = RoadmapPresentation.From(Fixture());
        var groups = Assert.IsAssignableFrom<IReadOnlyList<RoadmapMissionGroup>>(display.MissionGroups);
        Assert.Equal(["Now", "Next", "Later", "Done", "Other"], groups.Select(group => group.Label));
        Assert.Equal(["Now", "Next", "Later", "Done", "review_hold", "Status unavailable"],
            groups.SelectMany(group => group.Missions).Select(row => row.Status));
        Assert.Equal(["Unknown mission", "Missing status mission"], groups.Last().Missions.Select(row => row.Title));
    }

    [Fact]
    public void CaseVariantsOfKnownStatusesRemainVisibleAsOriginalUnknownValues()
    {
        var response = new RoadmapResponse { Missions = [Mission("1", "NOW"), Mission("2", " now ")] };
        var group = Assert.Single(RoadmapPresentation.From(response).MissionGroups!);
        Assert.Equal("Other", group.Label);
        Assert.Equal(["NOW", " now "], group.Missions.Select(row => row.Status));
    }

    [Theory]
    [InlineData(null, null, "Task progress unavailable.")]
    [InlineData(null, 3, "Tasks done unavailable; 3 tasks total.")]
    [InlineData(1, null, "1 task done; total unavailable.")]
    [InlineData(0, null, "0 tasks done; total unavailable.")]
    [InlineData(null, 0, "Tasks done unavailable; 0 tasks total.")]
    [InlineData(0, 0, "0 of 0 tasks done.")]
    [InlineData(0, 1, "0 of 1 task done.")]
    [InlineData(1, 3, "1 of 3 tasks done.")]
    [InlineData(-1, 3, "Task progress unavailable (invalid reported count).")]
    [InlineData(1, -3, "Task progress unavailable (invalid reported count).")]
    public void OptionalTaskCountsKeepMissingZeroAndInvalidReportedValuesDistinct(int? done, int? total, string expected)
    {
        var response = new RoadmapResponse { Missions = [Mission("1", "now") with { TasksDone = done, TasksTotal = total }] };
        Assert.Equal(expected, OnlyMission(RoadmapPresentation.From(response)).TaskProgress);
    }

    [Fact]
    public void DueAndNoteRemainLiteralServerTextWithoutDateInferenceOrMarkupInterpretation()
    {
        var response = new RoadmapResponse { Missions = [Mission("1", "now") with
        {
            Due = "2026-11-20", Note = "<script>synthetic</script> [review](https://invalid.example)"
        }] };
        var row = OnlyMission(RoadmapPresentation.From(response));
        Assert.Equal("2026-11-20", row.Due);
        Assert.Equal("<script>synthetic</script> [review](https://invalid.example)", row.Note);
        response = response with { Missions = [response.Missions![0] with { Due = "server future format", Note = "  kept text  " }] };
        row = OnlyMission(RoadmapPresentation.From(response));
        Assert.Equal("server future format", row.Due);
        Assert.Equal("  kept text  ", row.Note);
    }

    [Fact]
    public void APreviousDisplayDoesNotChangeWhenTheSourceListsAreReplacedOrCleared()
    {
        var response = Fixture();
        var display = RoadmapPresentation.From(response);
        var key = display.RenderKey;
        response.Projects![0] = response.Projects[0] with { Project = "replacement" };
        response.Missions![0] = response.Missions[0] with { Title = "replacement" };
        response.Projects.Clear(); response.Missions.Clear();
        Assert.Equal("Harbor", display.Projects![0].Project);
        Assert.Contains(display.MissionGroups!.SelectMany(group => group.Missions), row => row.Title == "Now mission");
        Assert.Equal(key, display.RenderKey);
    }

    [Fact]
    public void DueOnlyAndNoteOnlyChangesInvalidateTheCompleteDisplayKey()
    {
        var first = new RoadmapResponse { Missions = [Mission("1", "now") with { Due = "2026-11-20", Note = "first note" }] };
        var second = first with { Missions = [first.Missions![0] with { Due = "2026-11-21" }] };
        var third = second with { Missions = [second.Missions![0] with { Note = "second note" }] };
        var a = RoadmapPresentation.From(first); var b = RoadmapPresentation.From(second); var c = RoadmapPresentation.From(third);
        Assert.NotEqual(a.RenderKey, b.RenderKey); Assert.NotEqual(b.RenderKey, c.RenderKey);
        Assert.Equal("2026-11-21", OnlyMission(b).Due);
        Assert.Equal("second note", OnlyMission(c).Note);
    }

    [Fact]
    public void TextContainingOldSignatureDelimitersCannotCollideAcrossDisplayedFields()
    {
        var a = new RoadmapResponse { Missions = [Mission("id", "now") with { Project = "A|B", Title = "C\nD" }] };
        var b = new RoadmapResponse { Missions = [Mission("id", "now") with { Project = "A", Title = "B|C\nD" }] };
        Assert.NotEqual(RoadmapPresentation.From(a).RenderKey, RoadmapPresentation.From(b).RenderKey);
    }

    [Fact]
    public void EquivalentDisplayedContentHasTheSameKeyDespiteUndisplayedWireMetadataChanges()
    {
        var a = Fixture();
        var b = a with { Missions = a.Missions!.Select(mission => mission with { Issue = 123, WorkingDir = "ignored path" }).ToList(),
            Campaigns = [new() { Title = "Outside this view" }] };
        Assert.Equal(RoadmapPresentation.From(a).RenderKey, RoadmapPresentation.From(b).RenderKey);
    }

    [Fact]
    public void RootTotalsCurrentMissionAndWithinGroupOrderAreAllPartOfTheDisplayKey()
    {
        var a = Fixture();
        string key = RoadmapPresentation.From(a).RenderKey;
        Assert.NotEqual(key, RoadmapPresentation.From(a with { Active = 8 }).RenderKey);
        Assert.NotEqual(key, RoadmapPresentation.From(a with { MissionsDone = 13 }).RenderKey);
        Assert.NotEqual(key, RoadmapPresentation.From(a with { MissionsTotal = 31 }).RenderKey);
        Assert.NotEqual(key, RoadmapPresentation.From(a with { Projects = [a.Projects![0] with { Now = "Changed" }, a.Projects[1]] }).RenderKey);
        var order = a with { Missions = [Mission("1", "now"), Mission("2", "now")] };
        Assert.NotEqual(RoadmapPresentation.From(order).RenderKey,
            RoadmapPresentation.From(order with { Missions = order.Missions!.AsEnumerable().Reverse().ToList() }).RenderKey);
    }

    [Fact]
    public void InvalidRootOrProjectCountsAreUnavailableAndNeverClampedToZero()
    {
        var display = RoadmapPresentation.From(new RoadmapResponse
        {
            Active = -1, MissionsDone = -1, MissionsTotal = 3,
            Projects = [new() { Project = "Harbor", MissionsDone = 1, MissionsTotal = -3 }]
        });
        Assert.Equal("Mission progress unavailable (invalid reported count). Active project count unavailable. Read-only.", display.Summary);
        Assert.Equal("Mission progress unavailable (invalid reported count)", Assert.Single(display.Projects!).Progress);
    }

    [Theory]
    [InlineData("fr-FR")]
    [InlineData("ar-SA")]
    public void FormattingIsIndependentOfMachineCulture(string culture)
    {
        var previous = CultureInfo.CurrentCulture;
        var expectedKey = RoadmapPresentation.From(Fixture()).RenderKey;
        try
        {
            CultureInfo.CurrentCulture = CultureInfo.GetCultureInfo(culture);
            var display = RoadmapPresentation.From(Fixture());
            Assert.Equal("12 of 30 missions done. 7 active projects. Read-only.", display.Summary);
            Assert.Equal("1 of 3 tasks done.", display.MissionGroups![0].Missions[0].TaskProgress);
            Assert.Equal(expectedKey, display.RenderKey);
        }
        finally { CultureInfo.CurrentCulture = previous; }
    }

    private static RoadmapMissionCard OnlyMission(RoadmapDisplay display) => Assert.Single(Assert.Single(display.MissionGroups!).Missions);
    private static RoadmapMission Mission(string id, string status) => new() { Id = id, Project = "Harbor", Title = id, Status = status };
    private static RoadmapResponse Fixture() => new()
    {
        Active = 7, MissionsDone = 12, MissionsTotal = 30,
        Projects = [new() { Project = "Harbor", MissionsDone = 2, MissionsTotal = 8, Now = "Ship native roadmap" },
            new() { Project = "Lantern", MissionsDone = 3, MissionsTotal = 5 }],
        Missions = [Mission("other", "review_hold") with { Title = "Unknown mission" },
            Mission("next", "next") with { Title = "Next mission" },
            Mission("done", "done") with { Title = "Done mission" },
            Mission("now", "now") with { Title = "Now mission", TasksDone = 1, TasksTotal = 3, Due = "2026-11-20", Note = "Awaiting synthetic review" },
            Mission("later", "later") with { Title = "Later mission" },
            Mission("blank", " ") with { Title = "Missing status mission" }]
    };
}
