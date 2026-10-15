using System.Net;
using System.Text;
using System.Text.Json.Nodes;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

public sealed class GeneratedApiTests
{
    [Theory]
    [InlineData("normal.json", "Commandem", "Pathem", "leakcheck")]
    [InlineData("unknown_fields.json", "Commandem", null, null)]
    [InlineData("missing_optionals.json", null, null, "research-notes")]
    public async Task CanonicalStatusFixturesDecodeThroughTheGeneratedApiAdapter(
        string fixture, string? attention, string? active, string? idle)
    {
        using var http = Reply(Fixture("status", fixture));
        var response = await Api(http).GetStatusAsync();
        Assert.Equal(attention is null ? Array.Empty<string>() : new[] { attention },
            Presentation.Projects(response.Attention).Select(project => project.Name));
        Assert.Equal(active is null ? Array.Empty<string>() : new[] { active },
            Presentation.Projects(response.Active).Select(project => project.Name));
        Assert.Equal(idle is null ? Array.Empty<string>() : new[] { idle },
            Presentation.Projects(response.Idle).Select(project => project.Name));
    }

    [Fact]
    public async Task InboxFixtureRetainsTypedZeroTimeThroughTheGeneratedApiAdapter()
    {
        using var http = Reply(Fixture("inbox", "zero_time.json"));
        var response = await Api(http).GetInboxAsync();
        Assert.Equal(1, response.Total);
        Assert.NotNull(response.ByKind);
        Assert.Equal(1, response.ByKind!["review"]);
        var item = Assert.Single(response.Items!);
        Assert.Equal("review", item.Kind);
        Assert.True(item.Created.HasValue);
        Assert.Equal(1, item.Created!.Value.Year);
        Assert.Equal("Time unavailable", Assert.Single(Presentation.Inbox(response)).When);
    }

    [Fact]
    public async Task UnknownInboxFieldsDoNotHideKnownItems()
    {
        var document = JsonNode.Parse(Fixture("inbox", "zero_time.json"))!;
        document["future_envelope_field"] = new JsonObject { ["enabled"] = true };
        document["items"]![0]!["future_item_field"] = "new metadata";
        using var http = Reply(document.ToJsonString());
        var response = await Api(http).GetInboxAsync();
        var item = Assert.Single(response.Items!);
        Assert.Equal("#412 add the API contract conformance suite", item.Title);
        Assert.Equal("Commandem", item.Project);
        Assert.Equal(1, response.Total);
    }

    [Fact]
    public async Task MissingOptionalFieldsRemainDistinctFromExplicitFalseAndZero()
    {
        string fixture = Fixture("status", "missing_optionals.json");
        using var missingHttp = Reply(fixture);
        var missing = Assert.Single((await Api(missingHttp).GetStatusAsync()).Idle!);
        Assert.Null(missing.GitDirty);
        Assert.Null(missing.GitAhead);

        var document = JsonNode.Parse(fixture)!;
        document["idle"]![0]!["git_dirty"] = false;
        document["idle"]![0]!["git_ahead"] = 0;
        using var presentHttp = Reply(document.ToJsonString());
        var present = Assert.Single((await Api(presentHttp).GetStatusAsync()).Idle!);
        Assert.True(present.GitDirty.HasValue);
        Assert.False(present.GitDirty!.Value);
        Assert.True(present.GitAhead.HasValue);
        Assert.Equal(0, present.GitAhead!.Value);
    }

    [Fact]
    public async Task PresentNullCollectionsAreLegalEmptyStatusAndInboxResponses()
    {
        var statusDocument = JsonNode.Parse(Fixture("status", "normal.json"))!;
        statusDocument["attention"] = null;
        statusDocument["active"] = null;
        statusDocument["idle"] = null;
        using var statusHttp = Reply(statusDocument.ToJsonString());
        var status = await Api(statusHttp).GetStatusAsync();
        Assert.Null(status.Attention);
        Assert.Null(status.Active);
        Assert.Null(status.Idle);
        Assert.Empty(Presentation.Projects(status.Attention));
        Assert.Empty(Presentation.Projects(status.Active));
        Assert.Empty(Presentation.Projects(status.Idle));

        var inboxDocument = JsonNode.Parse(Fixture("inbox", "zero_time.json"))!;
        inboxDocument["items"] = null;
        inboxDocument["by_kind"] = null;
        inboxDocument["total"] = 0;
        using var inboxHttp = Reply(inboxDocument.ToJsonString());
        var inbox = await Api(inboxHttp).GetInboxAsync();
        Assert.Null(inbox.Items);
        Assert.Null(inbox.ByKind);
        Assert.Equal(0, inbox.Total);
        Assert.Empty(Presentation.Inbox(inbox));
    }

    // These HTTP-200 failures must not deserialize to generated default values
    // and produce a misleading connected/empty status or inbox screen.
    [Theory]
    [InlineData("status", "{}")]
    [InlineData("status", "{\"error\":\"wrong endpoint returned an error envelope\"}")]
    [InlineData("inbox", "{}")]
    [InlineData("inbox", "{\"error\":\"wrong endpoint returned an error envelope\"}")]
    public async Task IncompleteSuccessfulEnvelopesAreRejected(string endpoint, string body)
    {
        using var http = Reply(body);
        var api = Api(http);
        await Assert.ThrowsAsync<InvalidDataException>(async () =>
        {
            if (endpoint == "status") await api.GetStatusAsync();
            else await api.GetInboxAsync();
        });
    }

    [Theory]
    [InlineData("status", "{\"attention\":\"not an array\",\"active\":[],\"idle\":[]}")]
    [InlineData("inbox", "{\"items\":\"not an array\",\"total\":0,\"by_kind\":{}}")]
    public async Task MalformedKnownWireTypesAreRejected(string endpoint, string body)
    {
        using var http = Reply(body);
        var api = Api(http);
        await Assert.ThrowsAsync<InvalidDataException>(async () =>
        {
            if (endpoint == "status") await api.GetStatusAsync();
            else await api.GetInboxAsync();
        });
    }

    private static string Fixture(string kind, string filename) =>
        File.ReadAllText(Path.Combine(AppContext.BaseDirectory, "Fixtures", kind, filename));

    private static CommandemApi Api(HttpClient http) =>
        new(http, new Connection("https://example.invalid", "synthetic-generated-api-token"));

    private static HttpClient Reply(string body) => new(new ReplyHandler(body));

    private sealed class ReplyHandler(string body) : HttpMessageHandler
    {
        protected override Task<HttpResponseMessage> SendAsync(HttpRequestMessage request, CancellationToken cancellationToken)
        {
            cancellationToken.ThrowIfCancellationRequested();
            return Task.FromResult(new HttpResponseMessage(HttpStatusCode.OK)
            {
                Content = new StringContent(body, Encoding.UTF8, "application/json")
            });
        }
    }
}
