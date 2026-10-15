using System.Text.Json;
using Commandem.Contract;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

public sealed class ContractFixtureTests
{
    [Fact]
    public void NormalStatusRetainsTheAttentionBuckets()
    {
        var status = Read<StatusResponse>("status", "normal.json");
        Assert.Equal("Commandem", Assert.Single(Presentation.Projects(status.Attention)).Name);
        Assert.Equal("Pathem", Assert.Single(Presentation.Projects(status.Active)).Name);
        Assert.Equal("leakcheck", Assert.Single(Presentation.Projects(status.Idle)).Name);
        Assert.Equal("2 checks failing", Assert.Single(Presentation.Projects(status.Attention)).Summary);
    }

    [Fact]
    public void UnknownFieldsDoNotHideKnownProjects()
    {
        var status = Read<StatusResponse>("status", "unknown_fields.json");
        Assert.Equal("Commandem", Assert.Single(Presentation.Projects(status.Attention)).Name);
        Assert.Empty(Presentation.Projects(status.Active));
        Assert.Empty(Presentation.Projects(status.Idle));
    }

    [Fact]
    public void MissingOptionalProjectPropertiesHaveUsablePresentationDefaults()
    {
        var status = Read<StatusResponse>("status", "missing_optionals.json");
        Assert.Empty(Presentation.Projects(status.Attention));
        Assert.Empty(Presentation.Projects(status.Active));
        var project = Assert.Single(Presentation.Projects(status.Idle));
        Assert.Equal("research-notes", project.Name);
        Assert.Equal("no commands configured", project.Summary);
        Assert.Equal("", project.Reason);
    }

    [Fact]
    public void ZeroTimeInboxDoesNotPresentYearOneAsARealTimestamp()
    {
        var response = Read<InboxResponse>("inbox", "zero_time.json");
        var item = Assert.Single(Presentation.Inbox(response));
        Assert.Equal("#412 add the API contract conformance suite", item.Title);
        Assert.Equal("review", item.Kind);
        Assert.Equal("Time unavailable", item.When);
    }

    [Fact]
    public void NullCollectionsProduceAnEmptyScreenInsteadOfAnException()
    {
        var response = JsonSerializer.Deserialize<InboxResponse>("{\"items\":null,\"total\":0,\"by_kind\":null}")!;
        Assert.Empty(Presentation.Inbox(response));
        Assert.Empty(Presentation.Projects(null));
    }

    private static T Read<T>(string kind, string file) =>
        JsonSerializer.Deserialize<T>(File.ReadAllText(Path.Combine(AppContext.BaseDirectory, "Fixtures", kind, file)))
        ?? throw new InvalidDataException("Contract fixture returned null.");
}
