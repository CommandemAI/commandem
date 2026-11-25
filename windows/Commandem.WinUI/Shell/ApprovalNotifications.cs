using Commandem.Contract;
using Commandem.Windows.Client;
using Microsoft.UI.Dispatching;
using Microsoft.Windows.AppNotifications;
using Microsoft.Windows.AppNotifications.Builder;

namespace Commandem.Windows;

internal sealed class ApprovalNotifications : IDisposable
{
    private readonly AppNotificationManager manager = AppNotificationManager.Default;
    private readonly DispatcherQueue dispatcher;
    private readonly Action<NoticeTarget> open;
    private readonly Dictionary<NoticeTarget, uint> posted = [];
    private ApprovalWatch watch = new();
    private bool registered;

    public ApprovalNotifications(DispatcherQueue dispatcher, Action<NoticeTarget> open)
    {
        this.dispatcher = dispatcher;
        this.open = open;
        manager.NotificationInvoked += OnInvoked;
        try { manager.Register(); registered = true; }
        catch (Exception error) when (error is InvalidOperationException or System.Runtime.InteropServices.COMException)
        {
            manager.NotificationInvoked -= OnInvoked;
        }
    }

    public bool Available => registered;

    public async Task ObserveAsync(InboxResponse snapshot, bool foreground)
    {
        if (!registered || snapshot.Complete == false) return;
        var items = (snapshot.Items ?? []).Where(item => !string.IsNullOrWhiteSpace(item.Ref))
            .Select(item => item.Kind == "approval"
                ? new NoticeTarget("approval", item.Ref)
                : new NoticeTarget("inbox", item.Kind + ":" + item.Ref));
        var changes = watch.Observe(items, foreground);
        foreach (var target in changes.Raise)
        {
            var toast = new AppNotificationBuilder()
                .AddArgument("section", target.Section)
                .AddArgument("id", target.Id)
                .AddText(target.Section == "approval" ? "Approval requested" : "Commandem needs your review")
                .AddText("Open Commandem to review this item.")
                .BuildNotification();
            manager.Show(toast);
            posted[target] = toast.Id;
        }
        foreach (var target in changes.Withdraw)
            if (posted.Remove(target, out uint id))
                await manager.RemoveByIdAsync(id);
    }

    public async Task ResetAsync()
    {
        watch = new ApprovalWatch();
        var ids = posted.Values.ToArray();
        posted.Clear();
        foreach (uint id in ids) await manager.RemoveByIdAsync(id);
    }

    private void OnInvoked(AppNotificationManager sender, AppNotificationActivatedEventArgs args) => HandleActivation(args);

    public void HandleActivation(AppNotificationActivatedEventArgs args)
    {
        if (!args.Arguments.TryGetValue("section", out var section) || section is not ("approval" or "inbox") ||
            !args.Arguments.TryGetValue("id", out var id) || string.IsNullOrWhiteSpace(id)) return;
        dispatcher.TryEnqueue(() => { if (registered) open(new NoticeTarget(section, id)); });
    }

    public void Dispose()
    {
        if (!registered) return;
        registered = false;
        manager.NotificationInvoked -= OnInvoked;
        manager.Unregister();
    }
}
