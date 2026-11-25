using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

public sealed class ApprovalWatchTests
{
    private static readonly NoticeTarget Pending = new("approval", "fixture-approval");
    private static readonly NoticeTarget NeedsYou = new("inbox", "fixture-review");

    [Fact]
    public void NewItemsNotifyOnceAndDismissWhenDecided()
    {
        var watch = new ApprovalWatch();
        var incoming = watch.Observe([Pending, NeedsYou], foreground: false);
        Assert.Equal(new[] { Pending, NeedsYou }, incoming.Raise);
        var repeat = watch.Observe([Pending, NeedsYou], foreground: false);
        Assert.Empty(repeat.Raise);
        Assert.Empty(repeat.Withdraw);
        var decision = watch.Observe([NeedsYou], foreground: false);
        Assert.Equal(new[] { Pending }, decision.Withdraw);
        Assert.Empty(decision.Raise);
    }

    [Fact]
    public void ForegroundDoesNotCreateToastsAndReturningWithdrawsResolvedItems()
    {
        var watch = new ApprovalWatch();
        Assert.Empty(watch.Observe([Pending], foreground: true).Raise);
        Assert.Empty(watch.Observe([Pending], foreground: false).Raise);
        Assert.Equal(new[] { NeedsYou }, watch.Observe([Pending, NeedsYou], foreground: false).Raise);
        Assert.Equal(new[] { NeedsYou }, watch.Observe([Pending], foreground: true).Withdraw);
    }
}
