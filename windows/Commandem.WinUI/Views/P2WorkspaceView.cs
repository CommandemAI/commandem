using System.Net;
using Commandem.Contract;
using Commandem.Windows.Client;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;

namespace Commandem.Windows;

// The native view receives an API, never a token or a settings path. The private
// UI fixture host links this same source and injects a synthetic API.
public sealed class P2WorkspaceView : UserControl, IDisposable
{
    private readonly ChatController chat = new();
    private readonly ApprovalsController approvals = new();
    private readonly RoadmapController roadmap = new();
    private readonly object renderSync = new();
    private bool renderQueued, rendering, disposed, actionBusy;
    private long connectionGeneration;
    private ICommandemP2Api? api;
    private ContentDialog? pendingDialog;
    private CancellationTokenSource lifetime = new();
    private MutationAccess actionAccess = MutationAccess.Unknown;
    private string? sessionsSignature, approvalsSignature, roadmapSignature;

    private readonly TextBox project = Input("Project", "P2Project");
    private readonly ComboBox provider = new() { Header = "Chat provider", Width = 180 };
    private readonly Pivot pages = new();
    private readonly TextBlock notice = Text("Connect a server to load your workspace.", "P2Notice");
    private readonly ListView sessions = List("P2Sessions", 160);
    private readonly TextBox transcript = Output("Transcript", "P2Transcript", 220);
    private readonly TextBox draft = Input("Message", "P2Draft");
    private readonly TextBlock chatNotice = Text("Load chats to check this device's permissions.", "P2ChatNotice");
    private readonly Button loadChats = Button("Load chats", "P2LoadChats");
    private readonly Button newChat = Button("New chat", "P2NewChat");
    private readonly Button older = Button("Load older messages", "P2Older");
    private readonly Button send = Button("Send turn", "P2Send");
    private readonly Button stop = Button("Stop receiving", "P2Stop");
    private readonly Button retry = Button("Retry same turn", "P2Retry");
    private readonly ListView approvalList = List("P2Approvals", 220);
    private readonly TextBox approvalPreview = Output("Selected request", "P2ApprovalPreview", 150);
    private readonly TextBlock approvalNotice = Text("No approval snapshot loaded.", "P2ApprovalNotice");
    private readonly Button loadApprovals = Button("Refresh approvals", "P2LoadApprovals");
    private readonly Button allow = Button("Allow", "P2Allow");
    private readonly Button deny = Button("Deny", "P2Deny");
    private readonly ListView missionList = List("P2Missions", 430);
    private readonly TextBlock roadmapNotice = Text("No roadmap snapshot loaded.", "P2RoadmapNotice");
    private readonly Button loadRoadmap = Button("Refresh roadmap", "P2LoadRoadmap");
    private readonly ListView runs = List("P2Runs", 220);
    private readonly TextBox task = Input("Task to stage for this project", "P2Task");
    private readonly TextBlock actionNotice = Text("Check permissions before sending actions.", "P2ActionNotice");
    private readonly Button loadActions = Button("Refresh runs and permissions", "P2LoadActions");
    private readonly Button kill = Button("Stop selected run", "P2Kill");
    private readonly Button enqueue = Button("Enqueue task", "P2Enqueue");

    public P2WorkspaceView() : this(null) { }

    public P2WorkspaceView(ICommandemP2Api? client)
    {
        AutomationProperties.SetAutomationId(this, "P2Workspace");
        AutomationProperties.SetAutomationId(provider, "P2Provider");
        AutomationProperties.SetAutomationId(pages, "P2Pages");
        foreach (string name in new[] { "claude", "codex", "gemini" }) provider.Items.Add(name);
        provider.SelectedIndex = 0;
        project.PlaceholderText = "Choose a project by name";
        project.Width = 300;
        draft.AcceptsReturn = true;
        draft.TextWrapping = TextWrapping.Wrap;
        draft.MinHeight = 72;
        task.AcceptsReturn = true;
        task.TextWrapping = TextWrapping.Wrap;
        task.MinHeight = 72;

        pages.Items.Add(Page("Chat", "P2ChatPage", loadChats, newChat, chatNotice, sessions, older, transcript,
            draft, Row(send, stop, retry)));
        pages.Items.Add(Page("Approvals", "P2ApprovalsPage", loadApprovals, approvalNotice, approvalList,
            approvalPreview, Row(allow, deny)));
        pages.Items.Add(Page("Roadmap", "P2RoadmapPage", loadRoadmap, roadmapNotice, missionList));
        pages.Items.Add(Page("Actions", "P2ActionsPage", loadActions, actionNotice, runs, kill,
            Text("Enqueue stages a task; it does not start execution.", "P2EnqueueExplanation"), task, enqueue));
        var root = new Grid { RowSpacing = 10 };
        root.RowDefinitions.Add(new() { Height = GridLength.Auto });
        root.RowDefinitions.Add(new() { Height = GridLength.Auto });
        root.RowDefinitions.Add(new() { Height = new GridLength(1, GridUnitType.Star) });
        root.Children.Add(Row(project, provider));
        Grid.SetRow(notice, 1); root.Children.Add(notice);
        Grid.SetRow(pages, 2); root.Children.Add(pages);
        Content = root;

        chat.Changed += _ => QueueRender();
        approvals.Changed += _ => QueueRender();
        roadmap.Changed += _ => QueueRender();
        project.TextChanged += (_, _) => ContextChanged();
        provider.SelectionChanged += (_, _) => ContextChanged();
        draft.TextChanged += (_, _) => { if (!rendering && !disposed) chat.SetDraft(draft.Text); };
        sessions.SelectionChanged += async (_, _) =>
        {
            if (!rendering && sessions.SelectedItem is ListViewItem { Tag: ChatSession selected })
                await Safe(() => chat.SelectSessionAsync(selected, lifetime.Token));
        };
        approvalList.SelectionChanged += (_, _) => RenderApprovals();
        runs.SelectionChanged += (_, _) => RenderActions();
        task.TextChanged += (_, _) => RenderActions();
        loadChats.Click += async (_, _) => await Safe(() => chat.LoadSessionsAsync(project.Text.Trim(), Provider, lifetime.Token));
        newChat.Click += async (_, _) => await Safe(() => chat.LoadSessionsAsync(project.Text.Trim(), Provider, lifetime.Token));
        older.Click += async (_, _) => await Safe(() => chat.LoadOlderAsync(lifetime.Token));
        send.Click += async (_, _) => await Safe(() => chat.SendAsync(cancellation: lifetime.Token));
        stop.Click += (_, _) => chat.CancelReceiving();
        retry.Click += async (_, _) => await Safe(() => chat.RetryAsync(lifetime.Token));
        loadApprovals.Click += async (_, _) => await Safe(() => approvals.RefreshAsync(lifetime.Token));
        allow.Click += async (_, _) => await Decide("allow");
        deny.Click += async (_, _) => await Decide("deny");
        loadRoadmap.Click += async (_, _) => await Safe(() => roadmap.RefreshAsync(lifetime.Token));
        loadActions.Click += async (_, _) => await RefreshActions();
        kill.Click += async (_, _) => await Safe(KillSelected);
        enqueue.Click += async (_, _) => await Enqueue();
        pages.SelectionChanged += (_, e) => { if (!rendering && ReferenceEquals(e.OriginalSource, pages)) chat.CancelReceiving(); };
        SetConnection(client);
    }

    private string Provider => provider.SelectedItem as string ?? "claude";
    private void ContextChanged()
    {
        if (rendering || disposed) return;
        chat.SetContext(project.Text.Trim(), Provider);
        RenderAll();
    }

    public void SetConnection(ICommandemP2Api? client)
    {
        if (disposed) return;
        connectionGeneration++;
        pendingDialog?.Hide();
        var previous = lifetime;
        lifetime = new();
        previous.Cancel(); previous.Dispose();
        api = client;
        actionAccess = MutationAccess.Unknown;
        actionBusy = false;
        runs.Items.Clear();
        actionNotice.Text = "Check permissions before sending actions.";
        chat.SetConnection(client);
        chat.SetContext(project.Text.Trim(), Provider);
        approvals.SetConnection(client);
        roadmap.SetConnection(client);
        sessionsSignature = approvalsSignature = roadmapSignature = null;
        notice.Text = client is null ? "Connect a server to load your workspace." : "Choose a project and load a screen. Actions require verified dispatch permission.";
        RenderAll();
    }

    public void CancelReceiving() => chat.CancelReceiving();

    // Read the latest snapshots on the UI thread; queued notifications never
    // carry a stale connection's state. Coalesce deltas to one pending render.
    private void QueueRender()
    {
        lock (renderSync)
        {
            if (disposed || renderQueued) return;
            renderQueued = true;
        }
        if (!DispatcherQueue.TryEnqueue(() =>
        {
            lock (renderSync) renderQueued = false;
            if (!disposed) RenderAll();
        })) { lock (renderSync) renderQueued = false; }
    }

    private void RenderAll()
    {
        if (disposed) return;
        rendering = true;
        try { RenderChat(); RenderApprovals(); RenderRoadmap(); RenderActions(); }
        finally { rendering = false; }
    }

    private void RenderChat()
    {
        var s = chat.Snapshot.Value;
        string signature = string.Join("\n", s.Sessions.Select(x => x.Id + "|" + x.Provider + "|" + x.SourceProject + "|" + x.Title));
        if (signature != sessionsSignature)
        {
            sessionsSignature = signature;
            sessions.Items.Clear();
            foreach (var session in s.Sessions)
                sessions.Items.Add(Item(session, session.Title ?? "Untitled chat",
                    session.Provider + " · " + (session.SourceProject ?? s.Project) + " · " + session.Messages + " messages"));
        }
        // Context can reset while the returned list is byte-for-byte identical.
        // Synchronize selection too, so the sole row can be selected again.
        var selectedRow = sessions.Items.Cast<ListViewItem>().FirstOrDefault(row => row.Tag is ChatSession session &&
            !string.IsNullOrEmpty(s.SessionId) && session.Id == s.SessionId &&
            (string.IsNullOrWhiteSpace(session.Provider) ? s.Provider : session.Provider) == s.Provider &&
            (string.IsNullOrWhiteSpace(session.SourceProject) ? s.Project : session.SourceProject) == s.SessionProject);
        if (!ReferenceEquals(sessions.SelectedItem, selectedRow)) sessions.SelectedItem = selectedRow;
        loadChats.IsEnabled = newChat.IsEnabled = api is not null && !string.IsNullOrWhiteSpace(project.Text) && !s.IsLoadingSessions && !s.IsSending;
        sessions.IsEnabled = !s.IsSending;
        older.IsEnabled = s.CanLoadOlder;
        send.IsEnabled = s.CanSend && !s.CanRetry;
        retry.IsEnabled = s.CanRetry && s.Access.CanMutate && !s.IsSending;
        stop.IsEnabled = s.IsSending;
        draft.IsEnabled = api is not null && !s.IsSending;
        if (draft.Text != s.Draft) draft.Text = s.Draft;
        string history = string.Join("\n\n", s.Messages.Select(m => m.Role + ":\n" + m.Text));
        string text = history + (s.Completed || s.AssistantText.Length == 0 ? "" : "\n\nAssistant:\n" + s.AssistantText);
        if (transcript.Text != text) transcript.Text = text;
        chatNotice.Text = s.Error ?? s.Notice ?? (s.Confirmation is not null
            ? "The server is waiting for confirmation. The turn has not completed."
            : s.IsSending ? "Receiving the turn. Stopping reception does not confirm whether server execution stopped."
            : s.Completed ? "Turn completed."
            : s.IsLoadingTranscript || s.IsLoadingSessions ? "Loading chats…"
            : s.Access.Reason ?? "Ready. Each send checks device permissions again.");
        if (s.CanRetry) chatNotice.Text += " Retry same turn preserves its idempotency key; a duplicate response is not a transcript replay.";
    }

    private void RenderApprovals()
    {
        if (disposed) return;
        var s = approvals.Snapshot.Value;
        string? selectedId = (approvalList.SelectedItem as ListViewItem)?.Tag is Approval a ? a.Id : null;
        string signature = string.Join("\n", s.Items.Select(x => x.Id + "|" + x.Project + "|" + x.Tool + "|" + x.Preview + "|" + x.Diff));
        if (signature != approvalsSignature)
        {
            approvalsSignature = signature;
            approvalList.Items.Clear();
            foreach (var item in s.Items)
            {
                var row = Item(item, item.Tool + " · " + item.Project, item.Preview);
                approvalList.Items.Add(row);
                if (item.Id == selectedId) approvalList.SelectedItem = row;
            }
        }
        var selected = (approvalList.SelectedItem as ListViewItem)?.Tag as Approval;
        bool canDecide = selected is not null && s.Access.CanMutate && !s.PendingIds.Contains(selected.Id);
        allow.IsEnabled = deny.IsEnabled = canDecide;
        loadApprovals.IsEnabled = api is not null && !s.IsLoading;
        approvalPreview.Text = selected is null ? "Select a request to inspect it before deciding." : selected.Preview + (string.IsNullOrEmpty(selected.Diff) ? "" : "\n\n" + selected.Diff);
        approvalNotice.Text = s.Error ?? (s.IsLoading ? "Loading approvals…" : s.Access.Reason ?? (s.Items.Count == 0 ? "No pending approvals." : s.Items.Count + " pending approvals."));
    }

    private void RenderRoadmap()
    {
        var s = roadmap.Snapshot.Value;
        var missions = s.Roadmap?.Missions;
        string signature = missions is null ? "" : string.Join("\n", missions.Select(x => x.Project + "|" + x.Id + "|" + x.Title + "|" + x.Status + "|" + x.TasksDone + "|" + x.TasksTotal));
        if (signature != roadmapSignature)
        {
            roadmapSignature = signature;
            missionList.Items.Clear();
            foreach (var m in missions ?? []) missionList.Items.Add(Item(m, m.Title,
                m.Project + " · " + m.Status + (m.TasksTotal is > 0 ? " · " + m.TasksDone + "/" + m.TasksTotal + " tasks" : "")));
        }
        loadRoadmap.IsEnabled = api is not null && !s.IsLoading;
        roadmapNotice.Text = s.Error ?? (s.IsLoading ? "Loading roadmap…" : s.Roadmap is null ? "No roadmap snapshot loaded."
            : s.Roadmap.MissionsDone + "/" + s.Roadmap.MissionsTotal + " missions done. Read-only." + (s.IsStale ? " Previous snapshot may be stale." : ""));
    }

    private void RenderActions()
    {
        if (disposed) return;
        loadActions.IsEnabled = api is not null && !actionBusy;
        kill.IsEnabled = pendingDialog is null && !actionBusy && actionAccess.CanMutate && runs.SelectedItem is ListViewItem { Tag: RunRow };
        enqueue.IsEnabled = !actionBusy && actionAccess.CanMutate && !string.IsNullOrWhiteSpace(project.Text) && !string.IsNullOrWhiteSpace(task.Text);
    }

    private async Task Decide(string decision)
    {
        if (approvalList.SelectedItem is ListViewItem { Tag: Approval selected })
            await Safe(() => approvals.DecideAsync(selected.Id, decision, lifetime.Token));
    }

    private async Task RefreshActions()
    {
        if (api is null || actionBusy) return;
        var client = api; var generation = connectionGeneration; var token = lifetime.Token;
        actionBusy = true; actionAccess = MutationAccess.Unknown; RenderActions();
        try
        {
            var permissions = client.GetMutationAccessAsync(token);
            var queue = client.GetQueueAsync(cancellation: token);
            await Task.WhenAll(permissions, queue);
            if (disposed || generation != connectionGeneration) return;
            actionAccess = await permissions;
            runs.Items.Clear();
            foreach (var run in (await queue).Runs ?? [])
                if (!string.IsNullOrWhiteSpace(run.RunId) && run.Phase is not ("done" or "failed" or "killed" or "executed"))
                    runs.Items.Add(Item(run, run.Task, run.Project + " · " + run.Phase));
            actionNotice.Text = actionAccess.Reason ?? "Select a run to stop, or stage a task. Every action checks permissions again.";
        }
        catch (Exception error) { if (!disposed && generation == connectionGeneration) { actionAccess = MutationAccess.Unknown; actionNotice.Text = Error(error); } }
        finally { if (!disposed && generation == connectionGeneration) { actionBusy = false; RenderActions(); } }
    }

    private async Task KillSelected()
    {
        if (pendingDialog is not null || runs.SelectedItem is not ListViewItem { Tag: RunRow selected } || !kill.IsEnabled) return;
        var dialog = new ContentDialog { XamlRoot = XamlRoot, Title = "Stop this run?", Content = selected.Project + "\n" + selected.Task,
            PrimaryButtonText = "Stop run", CloseButtonText = "Keep running", DefaultButton = ContentDialogButton.Close };
        long generation = connectionGeneration;
        pendingDialog = dialog;
        RenderActions();
        try
        {
            if (await dialog.ShowAsync() != ContentDialogResult.Primary || disposed || generation != connectionGeneration) return;
            await Action(async (client, token) => { await client.KillRunAsync(selected.RunId, token); return "Server acknowledged the stop request. Refresh runs to check its outcome."; });
        }
        finally { pendingDialog = null; if (!disposed) RenderActions(); }
    }

    private async Task Enqueue()
    {
        if (!enqueue.IsEnabled) return;
        string target = project.Text.Trim(), content = task.Text;
        await Action(async (client, token) => { await client.EnqueueAsync(target, content, token); return "Task staged. This action did not start execution."; });
    }

    private async Task Action(Func<ICommandemP2Api, CancellationToken, Task<string>> operation)
    {
        if (api is null || actionBusy || !actionAccess.CanMutate) return;
        var client = api; long generation = connectionGeneration; var token = lifetime.Token;
        actionBusy = true; RenderActions();
        try
        {
            string result = await operation(client, token);
            if (!disposed && generation == connectionGeneration) actionNotice.Text = result;
        }
        catch (Exception error)
        {
            if (!disposed && generation == connectionGeneration)
            { actionNotice.Text = Error(error); if (error is MutationAccessDeniedException || error is ApiException { Status: HttpStatusCode.Forbidden or HttpStatusCode.Unauthorized }) actionAccess = MutationAccess.Unknown; }
        }
        finally { if (!disposed && generation == connectionGeneration) { actionBusy = false; RenderActions(); } }
    }

    private async Task Safe(Func<Task> operation)
    {
        long generation = connectionGeneration;
        try { await operation(); }
        catch (Exception error) { if (!disposed && generation == connectionGeneration) notice.Text = Error(error); }
    }

    private static string Error(Exception error) => error switch
    {
        ApiException server => server.Message,
        MutationAccessDeniedException denied => denied.Message,
        OperationCanceledException => "Stopped receiving. The server outcome may be unconfirmed; refresh before retrying.",
        _ => "The request could not be completed. Refresh to check the server state."
    };
    private static TextBlock Text(string value, string id) { var x = new TextBlock { Text = value, TextWrapping = TextWrapping.Wrap }; AutomationProperties.SetAutomationId(x, id); return x; }
    private static TextBox Input(string header, string id) { var x = new TextBox { Header = header }; AutomationProperties.SetAutomationId(x, id); return x; }
    private static TextBox Output(string header, string id, double height) { var x = Input(header, id); x.IsReadOnly = true; x.AcceptsReturn = true; x.TextWrapping = TextWrapping.Wrap; x.Height = height; return x; }
    private static ListView List(string id, double height) { var x = new ListView { MaxHeight = height, SelectionMode = ListViewSelectionMode.Single }; AutomationProperties.SetAutomationId(x, id); return x; }
    private static Button Button(string text, string id) { var x = new Button { Content = text }; AutomationProperties.SetAutomationId(x, id); return x; }
    private static StackPanel Row(params UIElement[] children) { var p = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 10 }; foreach (var c in children) p.Children.Add(c); return p; }
    private static PivotItem Page(string title, string id, params UIElement[] children)
    {
        var body = new StackPanel { Spacing = 10, Padding = new Thickness(0, 8, 12, 20) };
        foreach (var child in children) body.Children.Add(child);
        var page = new PivotItem { Header = title, Content = new ScrollViewer { Content = body, VerticalScrollBarVisibility = ScrollBarVisibility.Auto } };
        AutomationProperties.SetAutomationId(page, id); return page;
    }
    private static ListViewItem Item(object value, string title, string detail) => new()
    {
        Tag = value, HorizontalContentAlignment = HorizontalAlignment.Stretch,
        Content = new StackPanel { Spacing = 4, Children = { new TextBlock { Text = title, TextWrapping = TextWrapping.Wrap, FontSize = 16 }, new TextBlock { Text = detail, TextWrapping = TextWrapping.Wrap } } }
    };
    public void Dispose()
    {
        if (disposed) return;
        disposed = true; connectionGeneration++;
        lifetime.Cancel(); lifetime.Dispose();
        chat.Dispose(); approvals.Dispose(); roadmap.Dispose();
        GC.SuppressFinalize(this);
    }
}
