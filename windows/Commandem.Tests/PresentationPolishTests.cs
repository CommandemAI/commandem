using System.Globalization;
using System.Text.Json;
using Commandem.Contract;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

public sealed class PresentationPolishTests
{
    private static readonly DateTimeOffset Now = DateTimeOffset.Parse("2026-10-15T12:00:00Z", CultureInfo.InvariantCulture);

    [Theory]
    [InlineData(0, "0 items")]
    [InlineData(1, "1 item")]
    [InlineData(2, "2 items")]
    public void CountsSelectSingularOnlyForOne(long total, string expected) =>
        Assert.Equal(expected, Presentation.Count(total, "item"));

    [Theory]
    [InlineData(0, "just now")]
    [InlineData(59, "just now")]
    [InlineData(60, "1 min ago")]
    [InlineData(119, "1 min ago")]
    [InlineData(120, "2 min ago")]
    [InlineData(3599, "59 min ago")]
    [InlineData(3600, "1 hr ago")]
    [InlineData(86399, "23 hr ago")]
    [InlineData(86400, "1 day ago")]
    [InlineData(172800, "2 days ago")]
    [InlineData(604799, "6 days ago")]
    [InlineData(604800, "2026-10-08 12:00:00 +00:00")]
    [InlineData(-1, "2026-10-15 12:00:01 +00:00")]
    public void ClockBoundariesUseRelativeRecentAndAbsoluteOldOrFuture(int secondsAgo, string expected)
    {
        var label = Presentation.Timestamp(Now.AddSeconds(-secondsAgo), Now, TimeZoneInfo.Utc);
        Assert.Equal(expected, label.Text);
        Assert.NotNull(label.Absolute);
    }

    [Fact]
    public void InboxCarriesRelativeTimeAndExactAbsoluteTooltip()
    {
        var response = new InboxResponse { Items = [new InboxItem { Title = "Synthetic review", Created = Now.AddMinutes(-2) }] };
        var item = Assert.Single(Presentation.Inbox(response, Now, TimeZoneInfo.Utc));
        Assert.Equal("2 min ago", item.When);
        Assert.Equal("2026-10-15 11:58:00 +00:00", item.WhenAbsolute);
    }

    [Fact]
    public void DisplayZoneChangesAbsoluteTooltipWithoutChangingElapsedAge()
    {
        var zone = TimeZoneInfo.CreateCustomTimeZone("FixtureFixed", TimeSpan.FromMinutes(330), "Fixture fixed", "Fixture fixed");
        var label = Presentation.Timestamp("2026-10-15T11:58:00Z", Now, zone);
        Assert.Equal("2 min ago", label.Text);
        Assert.Equal("2026-10-15 17:28:00 +05:30", label.Absolute);
    }

    [Theory]
    [InlineData("2026-10-15T17:28:00+05:30", "2 min ago")]
    [InlineData("2026-10-15t11:58:00z", "2 min ago")]
    [InlineData("2026-10-15T11:58:00.123456789+00:00", "1 min ago")]
    public void CompleteWireTimestampsKeepTheirActualOffset(string value, string relative)
    {
        var label = Presentation.Timestamp(value, Now, TimeZoneInfo.Utc);
        Assert.Equal(relative, label.Text);
        Assert.Equal("2026-10-15 11:58:00 +00:00", label.Absolute);
    }

    [Theory]
    [InlineData(null)]
    [InlineData("")]
    [InlineData("not a timestamp")]
    [InlineData("0001-01-01T00:00:00Z")]
    [InlineData("12:00")]
    [InlineData("2026-10-15")]
    [InlineData("10/15")]
    public void MissingInvalidAndZeroDatesHaveNoAbsoluteTooltip(string? value)
    {
        var label = Presentation.Timestamp(value, Now, TimeZoneInfo.Utc);
        Assert.Equal("Time unavailable", label.Text);
        Assert.Null(label.Absolute);
    }

    [Fact]
    public void NonStringJsonIsNotInventedAsATimestamp()
    {
        using var payload = JsonDocument.Parse("[null,123,true,{},\"2026-10-15T11:58:00Z\"]");
        foreach (var value in payload.RootElement.EnumerateArray().Take(4))
            Assert.Equal(new TimeLabel("Time unavailable", null), Presentation.Timestamp(value, Now, TimeZoneInfo.Utc));
        Assert.Equal(new TimeLabel("2 min ago", "2026-10-15 11:58:00 +00:00"),
            Presentation.Timestamp(payload.RootElement[4], Now, TimeZoneInfo.Utc));
    }

    [Theory]
    [InlineData("fr-FR")]
    [InlineData("ar-SA")]
    public void PresentationDoesNotDependOnMachineCulture(string culture)
    {
        var previous = CultureInfo.CurrentCulture;
        try
        {
            CultureInfo.CurrentCulture = CultureInfo.GetCultureInfo(culture);
            var label = Presentation.Timestamp("2026-10-15T11:58:00Z", Now, TimeZoneInfo.Utc);
            Assert.Equal(new TimeLabel("2 min ago", "2026-10-15 11:58:00 +00:00"), label);
            Assert.Equal("1 pending approval", Presentation.Count(1, "pending approval"));
            Assert.Equal("2 messages", Presentation.Count(2, "message"));
        }
        finally { CultureInfo.CurrentCulture = previous; }
    }
}
