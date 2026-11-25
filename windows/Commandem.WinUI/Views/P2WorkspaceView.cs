using System.Net;
using Commandem.Contract;
using Commandem.Windows.Client;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;

namespace Commandem.Windows;

public enum WorkspacePage { Chat, Approvals, Roadmap, Actions }

// The native view receives an API, never a token or a settings path. The private
// UI fixture host links this same source and injects a synthetic API.
public sealed class P2WorkspaceView : UserControl, IDisposable
{
    private readonly ChatController chat = new();
    private readonly ApprovalsController approvals = new();
    private readonly RoadmapController roadmap = new();
    private readonly ProjectCatalogController catalog = new();
    private readonly RunHistoryController history = new();
    private readonly object renderSync = new();
    private bool renderQueued, rendering, disposed, actionBusy, active;
    private readonly ActiveRefreshLoop refreshLoop;
    private WorkspacePage selectedPage;
    private readonly Dictionary<WorkspacePage, FrameworkElement> screens = [];
    private sealed record MessageRow(ListViewItem Item, Border Frame, TextBlock Role, ChatReplyView Body)
    {
        public ChatMessage? Source { get; set; }
    }
    private readonly List<MessageRow> messageRows = [];
    private long connectionGeneration;
    private ICommandemP2Api? api;
    private ContentDialog? pendingDialog;
    private CancellationTokenSource lifetime = new();
    private MutationAccess actionAccess = MutationAccess.Unknown;
    private string? stopTargetNotice;
    private string? sessionsSignature, approvalsSignature;
    private long renderedRoadmapRevision = -1;
    private RoadmapDisplay? renderedRoadmap;
    private string? roadmapDisplayKey, roadmapProjectsListKey, roadmapMissionsListKey, renderedRoadmapListKey;
    private IReadOnlyList<ProjectCatalogRow> renderedProjects = [];
    private long renderedCatalogGeneration = -1;
    private QueueResponse? renderedRunQueue;
    private long renderedRunGeneration = -1;
    private string? renderedRunFilter;
    private bool renderingHistory;
    private sealed record RunChoice(RunRow Run, long Generation, ICommandemP2Api? Api);
    private sealed record ReceiptChoice(ReceiptSummary Receipt, long Generation, ICommandemP2Api? Api);

    private readonly TextBox project = Input("Project", "P2Project");
    private readonly Button changeProject = Button("Change project", "P2ChangeProject");
    private readonly TextBox projectFilter = Input("Filter projects", "P2ProjectFilter");
    private readonly ListView projectChoices = List("P2ProjectChoices", 180);
    private readonly TextBlock projectState = Text("Connect to discover projects.", "P2ProjectState");
    private readonly TextBlock missingProject = Text("", "P2ProjectMissing");
    private readonly Expander projectPicker = new() { Header = "Choose a project", IsExpanded = true, HorizontalAlignment = HorizontalAlignment.Stretch };
    private readonly ComboBox provider = new() { Header = "Chat provider", Width = 160 };
    private readonly ContentControl pages = new() { HorizontalContentAlignment = HorizontalAlignment.Stretch, VerticalContentAlignment = VerticalAlignment.Stretch };
    private readonly StackPanel context = new() { Spacing = 8 };
    private readonly TextBlock notice = Text("Connect a server to load your workspace.", "P2Notice");
    private readonly ListView sessions = List("P2Sessions", 96);
    private readonly ListView transcript = new() { SelectionMode = ListViewSelectionMode.None, HorizontalContentAlignment = HorizontalAlignment.Stretch };
    private readonly TextBox draft = Input("Message", "P2Draft");
    private readonly TextBlock chatNotice = Text("Choose a project to see its chats.", "P2ChatNotice");
    private readonly Button newChat = Button("New chat", "P2NewChat");
    private readonly Button older = Button("Load older messages", "P2Older");
    private readonly Button send = Button("Send", "P2Send");
    private readonly Button stop = Button("Stop receiving", "P2Stop");
    private readonly Button retry = Button("Retry same message", "P2Retry");
    // The pending approval card for a `confirm` inside the running turn. Its
    // two actions are one-time decisions; no remembered scope is offered.
    private readonly TextBlock confirmTitle = Text("", "P2ConfirmTitle");
    private readonly TextBlock confirmWarning = Text("", "P2ConfirmWarning");
    private readonly TextBox confirmPreview = Output("Request", "P2ConfirmPreview", 110);
    private readonly TextBlock confirmState = Text("", "P2ConfirmState");
    private readonly Button confirmAllow = Button(ChatConfirmationCard.AllowOnceLabel, "P2ConfirmAllowOnce");
    private readonly Button confirmDeny = Button(ChatConfirmationCard.DenyLabel, "P2ConfirmDeny");
    private readonly Border confirmCard = new()
    {
        BorderThickness = new Thickness(1), CornerRadius = new CornerRadius(6), Padding = new Thickness(12),
        BorderBrush = new SolidColorBrush(Microsoft.UI.Colors.Gray), Visibility = Visibility.Collapsed
    };
    private string? shownConfirmId;
    private readonly ListView approvalList = List("P2Approvals", 220);
    private readonly TextBox approvalPreview = Output("Selected request", "P2ApprovalPreview", 150);
    private readonly TextBlock approvalNotice = Text("No approval snapshot loaded.", "P2ApprovalNotice");
    private readonly Button allow = Button("Allow", "P2Allow");
    private readonly Button deny = Button("Deny", "P2Deny");
    private readonly ListView missionList = List("P2Missions", 430);
    private readonly TextBlock roadmapNotice = Text("No roadmap snapshot loaded.", "P2RoadmapNotice");
    private readonly TextBlock roadmapSummary = Text("", "P2RoadmapSummary");
    private readonly TextBlock roadmapViewNotice = Text("", "P2RoadmapViewNotice");
    private readonly ComboBox roadmapView = new() { Header = "Roadmap view", MinWidth = 180 };
    private readonly ListView runs = List("P2Runs", 220);
    private readonly ListView receipts = List("P2Receipts", 120);
    private readonly TextBox runFilter = Input("Filter returned runs", "P2RunFilter");
    private readonly TextBlock runNotice = Text("No run snapshot loaded.", "P2RunNotice");
    private readonly TextBlock runCounts = Text("", "P2RunCounts");
    private readonly TextBlock runReadiness = Text("Readiness not reported.", "P2RunReadiness");
    private readonly TextBlock receiptNotice = Text("No receipt snapshot loaded.", "P2ReceiptNotice");
    private readonly TextBlock runSelectionNotice = Text("Select a run or an independent receipt to inspect its snapshot.", "P2RunSelectionNotice");
    private readonly TextBox runDetail = Output("Selected snapshot · read-only", "P2RunDetail", 150);
    private readonly Button loadMoreRuns = Button("Load more finished runs", "P2RunsLoadMore");
    private readonly TextBox task = Input("Task description", "P2Task");
    private readonly TextBlock actionNotice = Text("Check permissions before sending actions.", "P2ActionNotice");
    private readonly Button kill = Button("Stop selected run", "P2Kill");
    private readonly Button enqueue = Button("Add task to queue", "P2Enqueue");

    public P2WorkspaceView() : this(null) { }

    public P2WorkspaceView(ICommandemP2Api? client)
    {
        refreshLoop = new ActiveRefreshLoop(RefreshActivePageAsync,
            error => { if (!disposed) notice.Text = Error(error); });
        AutomationProperties.SetAutomationId(this, "P2Workspace");
        AutomationProperties.SetAutomationId(provider, "P2Provider");
        AutomationProperties.SetAutomationId(pages, "P2Pages");
        AutomationProperties.SetAutomationId(transcript, "P2Transcript");
        AutomationProperties.SetName(transcript, "Messages");
        foreach (string name in new[] { "claude", "codex", "gemini" }) provider.Items.Add(name);
        provider.SelectedIndex = 0;
        project.PlaceholderText = "Choose a project below";
        project.IsReadOnly = true;
        project.Width = 300;
        AutomationProperties.SetAutomationId(projectPicker, "P2ProjectPicker");
        AutomationProperties.SetName(projectChoices, "Projects: choose one to open its chats");
        projectChoices.SelectionMode = ListViewSelectionMode.None;
        projectChoices.IsItemClickEnabled = true;
        projectPicker.Content = new StackPanel { Spacing = 6, Children = { projectFilter, projectState, projectChoices } };
        missingProject.Visibility = Visibility.Collapsed;
        draft.AcceptsReturn = true;
        draft.TextWrapping = TextWrapping.Wrap;
        draft.MinHeight = 64;
        draft.MaxHeight = 84;
        task.AcceptsReturn = true;
        task.TextWrapping = TextWrapping.Wrap;
        task.MinHeight = 64;
        task.MaxHeight = 96;
        sessions.MaxHeight = approvalList.MaxHeight = missionList.MaxHeight = runs.MaxHeight = receipts.MaxHeight = double.PositiveInfinity;
        runs.MinHeight = 90;
        receipts.MinHeight = 60;
        AutomationProperties.SetName(runs, "Returned runs");
        AutomationProperties.SetName(receipts, "Independent recent receipts");
        runDetail.Height = double.NaN;
        runDetail.MinHeight = 120;
        runDetail.VerticalAlignment = VerticalAlignment.Stretch;
        runDetail.VerticalContentAlignment = VerticalAlignment.Top;
        context.Children.Add(Row(project, provider, changeProject));
        context.Children.Add(missingProject);
        context.Children.Add(projectPicker);

        // Chat's transcript owns its scroll area; a surrounding ScrollViewer
        // would measure it unbounded and push the reply/composer out of view.
        var chats = Screen("P2ChatSessions", 1, newChat, sessions);
        AutomationProperties.SetAutomationId(confirmCard, "P2ConfirmCard");
        AutomationProperties.SetName(confirmCard, "Pending approval");
        confirmTitle.FontSize = 16;
        confirmCard.Child = new StackPanel { Spacing = 8, Children = { confirmTitle, confirmWarning, confirmPreview, Row(confirmAllow, confirmDeny), confirmState } };
        var conversation = Screen("P2Conversation", 1, older, transcript, confirmCard, draft, Row(send, stop, retry));
        var chatColumns = new Grid { ColumnSpacing = 14 };
        chatColumns.ColumnDefinitions.Add(new() { Width = new GridLength(220) });
        chatColumns.ColumnDefinitions.Add(new() { Width = new GridLength(1, GridUnitType.Star) });
        chatColumns.Children.Add(chats);
        Grid.SetColumn(conversation, 1); chatColumns.Children.Add(conversation);
        screens[WorkspacePage.Chat] = Screen("P2ChatPage", 1, chatNotice, chatColumns);
        screens[WorkspacePage.Approvals] = Screen("P2ApprovalsPage", 1,
            approvalNotice, approvalList, approvalPreview, Row(allow, deny));
        AutomationProperties.SetAutomationId(roadmapView, "P2RoadmapView");
        AutomationProperties.SetName(roadmapView, "Roadmap view");
        roadmapView.Items.Add("Projects");
        roadmapView.Items.Add("Missions");
        roadmapView.SelectedIndex = 0;
        missionList.SelectionMode = ListViewSelectionMode.None;
        missionList.HorizontalContentAlignment = HorizontalAlignment.Stretch;
        AutomationProperties.SetName(missionList, "Roadmap projects or missions");
        screens[WorkspacePage.Roadmap] = Screen("P2RoadmapPage", 4,
            roadmapSummary, roadmapView, roadmapNotice, roadmapViewNotice, missionList);
        // Each list and the read-only detail owns a bounded scroll region.
        // Direct Runs navigation must not depend on first collapsing Chat UI.
        var runList = Screen("P2RunListPanel", 1, Text("Returned runs", "P2RunListHeading"), runs);
        var receiptList = Screen("P2ReceiptListPanel", 1, receiptNotice, receipts);
        var historyLists = new Grid { RowSpacing = 8, MinHeight = 180 };
        historyLists.RowDefinitions.Add(new() { Height = new GridLength(2, GridUnitType.Star) });
        historyLists.RowDefinitions.Add(new() { Height = new GridLength(1, GridUnitType.Star) });
        historyLists.Children.Add(runList);
        Grid.SetRow(receiptList, 1); historyLists.Children.Add(receiptList);
        var detail = Screen("P2RunDetailPanel", 1, runSelectionNotice, runDetail);
        var historyColumns = new Grid { ColumnSpacing = 12, MinHeight = 200 };
        historyColumns.ColumnDefinitions.Add(new() { Width = new GridLength(3, GridUnitType.Star) });
        historyColumns.ColumnDefinitions.Add(new() { Width = new GridLength(2, GridUnitType.Star) });
        historyColumns.Children.Add(historyLists);
        Grid.SetColumn(detail, 1); historyColumns.Children.Add(detail);
        var paging = new Grid { ColumnSpacing = 10 };
        paging.ColumnDefinitions.Add(new() { Width = GridLength.Auto });
        paging.ColumnDefinitions.Add(new() { Width = new GridLength(1, GridUnitType.Star) });
        paging.Children.Add(loadMoreRuns);
        Grid.SetColumn(runCounts, 1); paging.Children.Add(runCounts);
        var staging = new Grid { ColumnSpacing = 10 };
        staging.ColumnDefinitions.Add(new() { Width = new GridLength(1, GridUnitType.Star) });
        staging.ColumnDefinitions.Add(new() { Width = GridLength.Auto });
        staging.Children.Add(task);
        enqueue.VerticalAlignment = VerticalAlignment.Bottom;
        Grid.SetColumn(enqueue, 1); staging.Children.Add(enqueue);
        screens[WorkspacePage.Actions] = Screen("P2ActionsPage", 4,
            runNotice, runReadiness, runFilter, paging, historyColumns,
            actionNotice, kill, Text("Adding a task to the queue does not start it.", "P2EnqueueExplanation"), staging);
        var root = new Grid { RowSpacing = 10 };
        root.RowDefinitions.Add(new() { Height = GridLength.Auto });
        root.RowDefinitions.Add(new() { Height = GridLength.Auto });
        root.RowDefinitions.Add(new() { Height = new GridLength(1, GridUnitType.Star) });
        root.Children.Add(context);
        Grid.SetRow(notice, 1); root.Children.Add(notice);
        Grid.SetRow(pages, 2); root.Children.Add(pages);
        Content = root;
        pages.Content = screens[WorkspacePage.Chat];

        chat.Changed += _ => QueueRender();
        catalog.Changed += _ => QueueRender();
        approvals.Changed += _ => QueueRender();
        roadmap.Changed += _ => QueueRender();
        roadmapView.SelectionChanged += (_, _) => { if (!disposed) RenderRoadmap(); };
        history.Changed += _ => QueueRender();
        provider.SelectionChanged += (_, _) => ContextChanged();
        projectFilter.TextChanged += (_, _) => { if (!rendering && !disposed) catalog.SetFilter(projectFilter.Text); };
        changeProject.Click += (_, _) => { projectPicker.IsExpanded = true; projectFilter.Focus(FocusState.Programmatic); };
        projectChoices.ItemClick += (_, args) => SelectClickedCatalogProject(args.ClickedItem);
        draft.TextChanged += (_, _) => { if (!rendering && !disposed) chat.SetDraft(draft.Text); };
        sessions.SelectionChanged += async (_, _) =>
        {
            if (!rendering && sessions.SelectedItem is ListViewItem { Tag: ChatSession selected })
                await Safe(() => chat.SelectSessionAsync(selected, lifetime.Token));
        };
        approvalList.SelectionChanged += (_, _) => RenderApprovals();
        runs.SelectionChanged += (_, _) => SelectRunSnapshot();
        receipts.SelectionChanged += (_, _) => SelectReceiptSnapshot();
        runFilter.TextChanged += (_, _) => { if (!rendering && !renderingHistory && !disposed) history.SetFilter(runFilter.Text); };
        loadMoreRuns.Click += async (_, _) =>
        {
            if (!disposed && active && selectedPage == WorkspacePage.Actions && loadMoreRuns.IsEnabled)
                await Safe(() => history.LoadMoreAsync(lifetime.Token));
        };
        task.TextChanged += (_, _) => RenderActions();
        newChat.Click += async (_, _) => await Safe(() => chat.LoadSessionsAsync(project.Text, Provider, lifetime.Token));
        older.Click += async (_, _) => await Safe(() => chat.LoadOlderAsync(lifetime.Token));
        send.Click += async (_, _) => await Safe(() => chat.SendAsync(cancellation: lifetime.Token));
        stop.Click += (_, _) => chat.CancelReceiving();
        retry.Click += async (_, _) => await Safe(() => chat.RetryAsync(lifetime.Token));
        confirmAllow.Click += async (_, _) => await DecideConfirmation("allow");
        confirmDeny.Click += async (_, _) => await DecideConfirmation("deny");
        allow.Click += async (_, _) => await Decide("allow");
        deny.Click += async (_, _) => await Decide("deny");
        kill.Click += async (_, _) => await Safe(KillSelected);
        enqueue.Click += async (_, _) => await Enqueue();
        SetConnection(client);
    }

    private string Provider => provider.SelectedItem as string ?? "claude";
    private sealed record ProjectChoice(string Name, long Generation, ICommandemP2Api? Api);

    private void SelectClickedCatalogProject(object? clickedItem)
    {
        if (disposed || clickedItem is null) return;
        ListViewItem? matched = null;
        foreach (var item in projectChoices.Items.OfType<ListViewItem>())
        {
            if (!ReferenceEquals(item, clickedItem) && !ReferenceEquals(item.Content, clickedItem)) continue;
            if (matched is not null) return;
            matched = item;
        }
        if (matched is not null) SelectCatalogProject(matched);
    }

    private void SelectCatalogProject(ListViewItem item)
    {
        if (!disposed && item.Tag is ProjectChoice choice &&
            choice.Generation == catalog.Snapshot.Generation && ReferenceEquals(choice.Api, api) &&
            projectChoices.Items.Contains(item)) SelectProject(choice.Name);
    }

    // Called only by explicit catalog invocation or the current Status card.
    // Discovery reads and filter edits never change the conversation context.
    public void SelectProject(string name)
    {
        if (disposed || api is null || string.IsNullOrWhiteSpace(name)) return;
        if (!string.Equals(project.Text, name, StringComparison.Ordinal))
        {
            project.Text = name;
            chat.SetContext(name, Provider);
            if (active && selectedPage == WorkspacePage.Chat) refreshLoop.Restart();
        }
        projectPicker.IsExpanded = false;
        RenderAll();
    }

    private void ContextChanged()
    {
        if (rendering || disposed) return;
        chat.SetContext(project.Text, Provider);
        RenderAll();
        if (active && selectedPage == WorkspacePage.Chat && api is not null)
            refreshLoop.Restart(TimeSpan.FromMilliseconds(350));
    }

    public void ShowPage(WorkspacePage page)
    {
        if (disposed) return;
        if (!screens.TryGetValue(page, out var screen)) throw new ArgumentOutOfRangeException(nameof(page));
        bool changed = selectedPage != page;
        selectedPage = page;
        pages.Content = screen;
        context.Visibility = page is WorkspacePage.Chat or WorkspacePage.Actions ? Visibility.Visible : Visibility.Collapsed;
        if (page == WorkspacePage.Actions) projectPicker.IsExpanded = false;
        else if (page == WorkspacePage.Chat && string.IsNullOrWhiteSpace(project.Text)) projectPicker.IsExpanded = true;
        if (changed)
        {
            if (page != WorkspacePage.Actions) history.CancelRefresh();
            chat.CancelReceiving();
            if (active && api is not null) refreshLoop.Restart();
        }
    }

    public void SetActive(bool value)
    {
        if (disposed || active == value) return;
        active = value;
        if (value && api is not null) refreshLoop.Restart();
        else { refreshLoop.Stop(); catalog.CancelRefresh(); history.CancelRefresh(); chat.CancelReceiving(); }
    }

    private async Task RefreshActivePageAsync(CancellationToken cancellation)
    {
        if (disposed || !active || api is null) return;
        using var linked = CancellationTokenSource.CreateLinkedTokenSource(lifetime.Token, cancellation);
        switch (selectedPage)
        {
            case WorkspacePage.Chat:
                await catalog.RefreshAsync(linked.Token);
                if (!linked.IsCancellationRequested) await chat.RefreshSessionsAsync(linked.Token);
                break;
            case WorkspacePage.Approvals:
                if (!approvals.Snapshot.Value.IsLoading && approvals.Snapshot.Value.PendingIds.Count == 0)
                    await approvals.RefreshAsync(linked.Token);
                break;
            case WorkspacePage.Roadmap: await roadmap.RefreshAsync(linked.Token); break;
            case WorkspacePage.Actions:
                await catalog.RefreshAsync(linked.Token);
                if (!linked.IsCancellationRequested) await RefreshActions(linked.Token);
                break;
        }
    }

    public void SetConnection(ICommandemP2Api? client)
    {
        requestedApproval = null;
        if (disposed) return;
        refreshLoop.Stop();
        connectionGeneration++;
        pendingDialog?.Hide();
        var previous = lifetime;
        lifetime = new();
        previous.Cancel(); previous.Dispose();
        api = client;
        project.Text = "";
        projectFilter.Text = "";
        projectPicker.IsExpanded = selectedPage != WorkspacePage.Actions;
        actionAccess = MutationAccess.Unknown;
        stopTargetNotice = null;
        actionBusy = false;
        runs.Items.Clear();
        actionNotice.Text = "Check permissions before sending actions.";
        chat.SetConnection(client);
        chat.SetContext(project.Text, Provider);
        catalog.SetConnection(client);
        approvals.SetConnection(client);
        roadmap.SetConnection(client);
        history.SetConnection(client);
        runFilter.Text = "";
        renderedRunQueue = null; renderedRunGeneration = -1; renderedRunFilter = null;
        sessionsSignature = approvalsSignature = null;
        renderedRoadmapRevision = -1; renderedRoadmap = null;
        roadmapDisplayKey = roadmapProjectsListKey = roadmapMissionsListKey = renderedRoadmapListKey = null;
        notice.Text = client is null ? "Connect a server to load your workspace." : "Updates automatically while this screen is open.";
        RenderAll();
        if (active && client is not null) refreshLoop.Restart();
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
        try { RenderCatalog(); RenderChat(); RenderApprovals(); RenderRoadmap(); RenderActions(); }
        finally { rendering = false; }
    }

    private void RenderCatalog()
    {
        var snapshot = catalog.Snapshot;
        var state = snapshot.Value;
        if (snapshot.Generation != renderedCatalogGeneration || !state.Visible.SequenceEqual(renderedProjects))
        {
            renderedCatalogGeneration = snapshot.Generation;
            renderedProjects = state.Visible.ToArray();
            projectChoices.Items.Clear();
            foreach (var row in state.Visible)
            {
                string bucket = row.Bucket switch { "attention" => "Needs attention", "active" => "Active", "idle" => "Idle", _ => "Project" };
                var item = Item(new ProjectChoice(row.Name, snapshot.Generation, api), row.Name,
                    bucket + (string.IsNullOrWhiteSpace(row.Summary) ? "" : " · " + row.Summary));
                AutomationProperties.SetName(item, "Open chat for " + row.Name);
                projectChoices.Items.Add(item);
            }
        }
        projectFilter.IsEnabled = api is not null;
        changeProject.IsEnabled = api is not null;
        if (projectFilter.Text != state.Filter) projectFilter.Text = state.Filter;
        projectState.Text = api is null ? "Connect to discover projects."
            : state.IsLoading ? (state.HasLoaded ? "Refreshing projects. Showing the previous list." : "Loading projects…")
            : state.Error is not null ? state.Error + (state.HasLoaded ? " Showing the previous list; it may be stale." : " No project list has been loaded.")
            : !state.HasLoaded ? "No project list loaded yet."
            : (state.All.Count == 0 ? "The server returned no projects."
                : state.Visible.Count == 0 ? "No projects match your filter."
                : Presentation.Count(state.Visible.Count, "project") + (state.Filter.Length == 0 ? "." : state.Visible.Count == 1 ? " matches your filter." : " match your filter.")) +
                (state.IsStale ? " The server reports this list may be stale." : "");
        missingProject.Visibility = state.HasLoaded && project.Text.Length != 0 &&
            !state.All.Any(row => string.Equals(row.Name, project.Text, StringComparison.Ordinal)) ? Visibility.Visible : Visibility.Collapsed;
        missingProject.Text = "The selected project is absent from the latest list. Your conversation and draft are kept; choose another project explicitly to switch.";
    }

    private void RenderChat()
    {
        var snapshot = chat.Snapshot;
        var s = snapshot.Value;
        string signature = string.Join("\n", s.Sessions.Select(x => x.Id + "|" + x.Provider + "|" + x.SourceProject + "|" + x.Title + "|" + x.Messages));
        if (signature != sessionsSignature)
        {
            sessionsSignature = signature;
            sessions.Items.Clear();
            foreach (var session in s.Sessions)
            {
                var row = Item(session, session.Title ?? "Untitled chat",
                    session.Provider + " · " + (session.SourceProject ?? s.Project) + " · " + Presentation.Count(session.Messages, "message"));
                row.Padding = new Thickness(4, 2, 4, 2);
                var labels = ((StackPanel)row.Content).Children.OfType<TextBlock>().ToArray();
                labels[0].FontSize = 14; labels[1].FontSize = 12;
                sessions.Items.Add(row);
            }
        }
        // Context can reset while the returned list is byte-for-byte identical.
        // Synchronize selection too, so the sole row can be selected again.
        var selectedRow = sessions.Items.Cast<ListViewItem>().FirstOrDefault(row => row.Tag is ChatSession session &&
            !string.IsNullOrEmpty(s.SessionId) && session.Id == s.SessionId &&
            (string.IsNullOrWhiteSpace(session.Provider) ? s.Provider : session.Provider) == s.Provider &&
            (string.IsNullOrWhiteSpace(session.SourceProject) ? s.Project : session.SourceProject) == s.SessionProject);
        if (!ReferenceEquals(sessions.SelectedItem, selectedRow)) sessions.SelectedItem = selectedRow;
        newChat.IsEnabled = api is not null && !string.IsNullOrWhiteSpace(project.Text) && !s.IsLoadingSessions && !s.IsSending;
        sessions.IsEnabled = !s.IsSending;
        older.IsEnabled = s.CanLoadOlder;
        older.Visibility = s.HasMore && s.NextBefore is not null ? Visibility.Visible : Visibility.Collapsed;
        send.IsEnabled = s.CanSend && !s.CanRetry;
        retry.IsEnabled = s.CanRetry && s.Access.CanMutate && !s.IsSending;
        stop.IsEnabled = s.IsSending;
        draft.IsEnabled = api is not null && !s.IsSending;
        if (draft.Text != s.Draft) draft.Text = s.Draft;
        RenderMessages(Presentation.ChatMessages(s), snapshot.Generation,
            api is not null && !s.IsSending && !s.IsLoadingTranscript && !s.IsLoadingSessions && !s.CanRetry && s.Confirmation is null);
        RenderConfirmation(s);
        chatNotice.Text = s.Error ?? s.SessionError ?? s.Notice ?? (s.Confirmation is not null
            ? "The agent is waiting for your decision below. The message has not completed."
            : s.IsSending ? "Receiving the reply. Stopping reception does not confirm whether server execution stopped."
            : s.Completed ? "Reply complete."
            : s.IsLoadingTranscript || s.IsLoadingSessions ? "Updating chats…"
            : string.IsNullOrWhiteSpace(s.Project) ? "Choose a project to see its chats."
            : s.Access.Reason ?? (s.Sessions.Count == 0 ? "No chats yet. Start a new chat below." : "Select a chat or start a new one."));
        if (s.CanRetry) chatNotice.Text += " Retry sends the same message again. It may run again if the server no longer remembers the first attempt.";
    }

    private bool StageReplyOptions(long generation, ChatMessage source, IReadOnlyList<int> indices)
    {
        if (disposed || !chat.TryUseReplyOptions(generation, source, indices)) return false;
        // Choice selection edits only the local composer. The existing Send
        // button remains the sole path to a permission-checked chat request.
        RenderAll();
        draft.Focus(FocusState.Programmatic);
        return true;
    }

    private void RenderMessages(IReadOnlyList<ChatMessageCard> cards, long generation, bool canUseChoices)
    {
        var next = new List<MessageRow>();
        var used = new HashSet<MessageRow>();
        for (int index = 0; index < cards.Count; index++)
        {
            var card = cards[index];
            // Older paging prepends rows. Preserve the actual native controls
            // for an unchanged generated message, including local selections
            // and expansion state, rather than transferring state by index.
            var row = card.Source is not null
                ? messageRows.FirstOrDefault(candidate => !used.Contains(candidate) && ReferenceEquals(candidate.Source, card.Source))
                : index < messageRows.Count && messageRows[index].Source is null && !used.Contains(messageRows[index]) ? messageRows[index] : null;
            if (row is null)
            {
                var role = Text("", "P2MessageRole" + index);
                role.FontSize = 12;
                var body = new ChatReplyView(StageReplyOptions);
                var frame = new Border
                {
                    Padding = new Thickness(14, 10, 14, 10), Margin = new Thickness(0, 2, 0, 6),
                    CornerRadius = new CornerRadius(10),
                    Child = new StackPanel { Spacing = 5, Children = { role, body } }
                };
                var item = new ListViewItem { Content = frame, HorizontalContentAlignment = HorizontalAlignment.Stretch, IsTabStop = false };
                row = new MessageRow(item, frame, role, body);
            }
            row.Source = card.Source;
            used.Add(row);
            next.Add(row);
            int previousIndex = transcript.Items.IndexOf(row.Item);
            if (previousIndex != index)
            {
                if (previousIndex >= 0) transcript.Items.RemoveAt(previousIndex);
                transcript.Items.Insert(index, row.Item);
            }
            AutomationProperties.SetAutomationId(row.Item, "P2Message" + index);
            AutomationProperties.SetAutomationId(row.Role, "P2MessageRole" + index);
            row.Role.Text = card.Speaker;
            row.Body.Update(card, generation, index, canUseChoices);
            row.Frame.HorizontalAlignment = card.IsUser ? HorizontalAlignment.Right : HorizontalAlignment.Stretch;
            string brush = card.IsUser ? "ControlFillColorSecondaryBrush" : "CardBackgroundFillColorDefaultBrush";
            if (Application.Current.Resources.TryGetValue(brush, out var background)) row.Frame.Background = background as Brush;
            AutomationProperties.SetName(row.Item, card.Speaker + " message");
        }
        while (transcript.Items.Count > cards.Count) transcript.Items.RemoveAt(transcript.Items.Count - 1);
        messageRows.Clear();
        messageRows.AddRange(next);
    }

    private string? requestedApproval;

    public void OpenApproval(string id)
    {
        requestedApproval = id;
        RenderApprovals();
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
        if (requestedApproval is { } requested)
        {
            var requestedRow = approvalList.Items.OfType<ListViewItem>()
                .FirstOrDefault(row => row.Tag is Approval item && item.Id == requested);
            if (requestedRow is not null)
            {
                requestedApproval = null;
                approvalList.SelectedItem = requestedRow;
                approvalList.ScrollIntoView(requestedRow);
            }
        }
        var selected = (approvalList.SelectedItem as ListViewItem)?.Tag as Approval;
        bool canDecide = selected is not null && s.Access.CanMutate && !s.PendingIds.Contains(selected.Id);
        allow.IsEnabled = deny.IsEnabled = canDecide;
        approvalPreview.Text = selected is null ? "Select a request to inspect it before deciding." : selected.Preview + (string.IsNullOrEmpty(selected.Diff) ? "" : "\n\n" + selected.Diff);
        approvalNotice.Text = s.Error ?? (s.IsLoading ? "Loading approvals…" : s.Access.Reason ?? (s.Items.Count == 0 ? "No pending approvals." : Presentation.Count(s.Items.Count, "pending approval") + "."));
    }

    private void RenderRoadmap()
    {
        if (disposed) return;
        var snapshot = roadmap.Snapshot;
        var state = snapshot.Value;
        // RenderAll also runs for chat deltas. Only a roadmap revision may
        // project its payload and serialize the complete displayed shape.
        // A revision observes due/note updates even if an API reuses a record.
        if (snapshot.Revision != renderedRoadmapRevision || renderedRoadmap is null)
        {
            var next = RoadmapPresentation.From(state.Roadmap);
            string nextKey = next.RenderKey;
            if (renderedRoadmap is null || nextKey != roadmapDisplayKey)
            {
                // Summary or hidden-view changes must not replace unchanged
                // visible rows and reset their scroll position.
                string projectsKey = System.Text.Json.JsonSerializer.Serialize(next.Projects);
                string missionsKey = System.Text.Json.JsonSerializer.Serialize(next.MissionGroups);
                renderedRoadmap = next;
                roadmapDisplayKey = nextKey;
                roadmapProjectsListKey = projectsKey;
                roadmapMissionsListKey = missionsKey;
            }
            renderedRoadmapRevision = snapshot.Revision;
        }
        var display = renderedRoadmap;
        bool missions = roadmapView.SelectedIndex == 1;
        string listKey = (missions ? "missions:" + roadmapMissionsListKey : "projects:" + roadmapProjectsListKey);
        if (listKey != renderedRoadmapListKey)
        {
            renderedRoadmapListKey = listKey;
            missionList.Items.Clear();
            if (missions)
            {
                int rowIndex = 0;
                foreach (var group in display.MissionGroups ?? [])
                {
                    string groupId = "P2RoadmapGroup_" + group.Label;
                    var heading = Text(group.Label + " · " + Presentation.Count(group.Missions.Count, "mission"), groupId + "Heading");
                    heading.FontSize = 18;
                    missionList.Items.Add(RoadmapRow(group, groupId, heading));
                    foreach (var mission in group.Missions)
                    {
                        string id = "P2RoadmapMission_" + rowIndex.ToString(System.Globalization.CultureInfo.InvariantCulture);
                        rowIndex++;
                        var title = Text(mission.Title, id + "Title");
                        title.FontSize = 16;
                        var content = new StackPanel { Spacing = 4 };
                        content.Children.Add(Text(mission.Project + " · " + mission.Status, id + "Context"));
                        content.Children.Add(title);
                        content.Children.Add(Text(mission.TaskProgress, id + "Progress"));
                        if (mission.Due is not null) content.Children.Add(Text("Due " + mission.Due, id + "Due"));
                        if (mission.Note is not null) content.Children.Add(Text(mission.Note, id + "Note"));
                        missionList.Items.Add(RoadmapRow(mission, id, content));
                    }
                }
            }
            else
            {
                int rowIndex = 0;
                foreach (var project in display.Projects ?? [])
                {
                    string id = "P2RoadmapProject_" + rowIndex.ToString(System.Globalization.CultureInfo.InvariantCulture);
                    rowIndex++;
                    var title = Text(project.Project, id + "Title");
                    title.FontSize = 16;
                    var content = new StackPanel { Spacing = 4, Children =
                    {
                        title, Text(project.Progress, id + "Progress"), Text(project.CurrentMission, id + "Current")
                    } };
                    missionList.Items.Add(RoadmapRow(project, id, content));
                }
            }
        }
        roadmapSummary.Text = display.Summary;
        roadmapNotice.Text = state.Error is not null
            ? state.Error + (state.IsStale ? " Previous snapshot may be stale." : "")
            : state.IsLoading ? "Loading roadmap…" + (state.IsStale ? " Showing the previous snapshot." : "")
            : state.IsStale ? "Previous snapshot may be stale." : "";
        roadmapNotice.Visibility = roadmapNotice.Text.Length == 0 ? Visibility.Collapsed : Visibility.Visible;
        string? viewNotice = state.Roadmap is null ? null : missions ? display.MissionNotice : display.ProjectNotice;
        roadmapViewNotice.Text = viewNotice ?? "";
        roadmapViewNotice.Visibility = viewNotice is null ? Visibility.Collapsed : Visibility.Visible;
    }

    private static ListViewItem RoadmapRow(object value, string id, FrameworkElement content)
    {
        var row = new ListViewItem
        {
            Tag = value, Content = content, Padding = new Thickness(8),
            HorizontalContentAlignment = HorizontalAlignment.Stretch, IsTabStop = false
        };
        AutomationProperties.SetAutomationId(row, id);
        return row;
    }

    private void RenderActions()
    {
        if (disposed) return;
        var snapshot = history.Snapshot;
        var state = snapshot.Value;
        renderingHistory = true;
        try
        {
            if (snapshot.Generation != renderedRunGeneration || !ReferenceEquals(state.Queue, renderedRunQueue) ||
                !string.Equals(state.Filter, renderedRunFilter, StringComparison.Ordinal))
            {
                renderedRunGeneration = snapshot.Generation; renderedRunQueue = state.Queue; renderedRunFilter = state.Filter;
                runs.Items.Clear(); receipts.Items.Clear();
                foreach (var run in state.VisibleRuns)
                {
                    var item = Item(new RunChoice(run, snapshot.Generation, api),
                        SnapshotText(run.Project) + " · " + RunPhase(run.Phase),
                        "Run ID: " + SnapshotText(run.RunId) + "\n" + SnapshotText(run.Task) +
                        (string.IsNullOrWhiteSpace(run.Live) ? "" : "\nActivity: " + run.Live) +
                        (string.IsNullOrWhiteSpace(run.Err) ? "" : "\nError summary: " + run.Err));
                    AutomationProperties.SetName(item, "Run " + SnapshotText(run.RunId));
                    runs.Items.Add(item);
                }
                foreach (var receipt in state.Queue?.Receipts ?? [])
                {
                    var item = Item(new ReceiptChoice(receipt, snapshot.Generation, api),
                        SnapshotText(receipt.Project) + " · " + SnapshotText(receipt.Reason),
                        "Independent receipt · " + Presentation.Time(receipt.FinishedAt) +
                        (string.IsNullOrWhiteSpace(receipt.Branch) ? "" : " · " + receipt.Branch));
                    AutomationProperties.SetName(item, "Receipt snapshot for " + SnapshotText(receipt.Project));
                    receipts.Items.Add(item);
                }
            }
            var selectedRuns = runs.Items.OfType<ListViewItem>().Where(item =>
                item.Tag is RunChoice choice && ReferenceEquals(choice.Run, state.SelectedRun)).ToArray();
            var selectedReceipts = receipts.Items.OfType<ListViewItem>().Where(item =>
                item.Tag is ReceiptChoice choice && ReferenceEquals(choice.Receipt, state.SelectedReceipt)).ToArray();
            runs.SelectedItem = selectedRuns.Length == 1 ? selectedRuns[0] : null;
            receipts.SelectedItem = selectedReceipts.Length == 1 ? selectedReceipts[0] : null;
        }
        finally { renderingHistory = false; }
        var returnedRuns = state.Queue?.Runs;
        string readState = !state.HasLoaded ? state.IsLoading ? "Loading runs…" : "No run snapshot loaded."
            : returnedRuns is null ? "The server did not supply a run list. An empty history is not confirmed."
            : returnedRuns.Count == 0 ? "No returned runs in this snapshot."
            : Presentation.Count(returnedRuns.Count, "run") + " returned.";
        if (!string.IsNullOrWhiteSpace(state.Filter) && state.Queue?.Runs is { } returned)
            readState += state.VisibleRuns.Count == 0 ? " No returned runs match this filter."
                : " Filter shows " + state.VisibleRuns.Count + " of " + returned.Count + " returned runs.";
        runNotice.Text = readState + (state.IsLoading && state.HasLoaded ? " Refreshing…" : "") +
            (state.IsStale ? " Retained snapshot may be stale." : "") + (state.Error is null ? "" : " " + state.Error);
        runCounts.Text = RunCounts(state);
        var readiness = state.Queue?.Readiness;
        runReadiness.Text = readiness is null ? "Readiness not reported." : "Readiness: " + SnapshotText(readiness.Status) +
            (string.IsNullOrWhiteSpace(readiness.Provider) ? "" : " · " + readiness.Provider) +
            (string.IsNullOrWhiteSpace(readiness.Reason) ? "" : " · " + readiness.Reason) +
            (string.IsNullOrWhiteSpace(readiness.ObservedAt) ? "" : " · Observed " + Presentation.Time(readiness.ObservedAt));
        receiptNotice.Text = !state.HasLoaded ? "Independent recent receipts: not loaded."
            : state.Queue?.Receipts is null ? "Independent recent receipts: list not supplied."
            : state.Queue.Receipts.Count == 0 ? "No recent receipts in this snapshot."
            : "Independent recent receipts · " + Presentation.Count(state.Queue.Receipts.Count, "receipt") + " (latest server batch, at most 15).";
        loadMoreRuns.Visibility = state.CanLoadMore ? Visibility.Visible : Visibility.Collapsed;
        loadMoreRuns.IsEnabled = active && selectedPage == WorkspacePage.Actions && api is not null && state.CanLoadMore;
        runSelectionNotice.Text = state.SelectionNotice ?? (state.SelectedRun is not null ? "Selected run snapshot · server-capped summaries, not full logs."
            : state.SelectedReceipt is not null ? "Independent receipt snapshot · no run ID or run association supplied."
            : "Select a run or an independent receipt to inspect its snapshot.");
        string selectedDetail = state.SelectedRun is not null ? RunSnapshot(state.SelectedRun)
            : state.SelectedReceipt is not null ? ReceiptSnapshot(state.SelectedReceipt) : "No snapshot selected.";
        if (!string.Equals(runDetail.Text, selectedDetail, StringComparison.Ordinal)) runDetail.Text = selectedDetail;
        kill.IsEnabled = pendingDialog is null && !actionBusy && !state.IsLoading && actionAccess.CanMutate && CurrentRunSelection() is { } selected && RunHistoryController.CanStopRun(selected);
        enqueue.IsEnabled = !actionBusy && actionAccess.CanMutate && !string.IsNullOrWhiteSpace(project.Text) && !string.IsNullOrWhiteSpace(task.Text);
    }

    private void SelectRunSnapshot()
    {
        if (disposed || rendering || renderingHistory || !active || selectedPage != WorkspacePage.Actions ||
            runs.SelectedItem is not ListViewItem { Tag: RunChoice choice } item ||
            !runs.Items.OfType<ListViewItem>().Any(current => ReferenceEquals(current, item))) return;
        if (history.SelectRun(choice.Run, choice.Generation, choice.Api))
        {
            stopTargetNotice = null;
            actionNotice.Text = actionAccess.Reason ?? "Select a run to stop, or stage a task. Every action checks permissions again.";
            RenderActions();
        }
    }

    private void SelectReceiptSnapshot()
    {
        if (disposed || rendering || renderingHistory || !active || selectedPage != WorkspacePage.Actions ||
            receipts.SelectedItem is not ListViewItem { Tag: ReceiptChoice choice } item ||
            !receipts.Items.OfType<ListViewItem>().Any(current => ReferenceEquals(current, item))) return;
        if (history.SelectReceipt(choice.Receipt, choice.Generation, choice.Api)) RenderActions();
    }

    private RunRow? CurrentRunSelection()
    {
        if (disposed || !active || selectedPage != WorkspacePage.Actions || api is null ||
            runs.SelectedItem is not ListViewItem { Tag: RunChoice choice } item ||
            !runs.Items.OfType<ListViewItem>().Any(current => ReferenceEquals(current, item))) return null;
        var snapshot = history.Snapshot;
        var current = snapshot.Value.Queue?.Runs;
        return choice.Generation == snapshot.Generation && ReferenceEquals(choice.Api, api) &&
            ReferenceEquals(choice.Run, snapshot.Value.SelectedRun) && current is not null &&
            current.Count(run => string.Equals(run.RunId, choice.Run.RunId, StringComparison.Ordinal)) == 1 &&
            current.Any(run => ReferenceEquals(run, choice.Run)) ? choice.Run : null;
    }

    private static string RunCounts(RunHistoryState state)
    {
        string count = state.Queue?.Runs is { } returned ? Presentation.Count(returned.Count, "run") + " returned" : "Returned run count unavailable";
        count += state.Queue?.Total is { } total && total >= 0 ? " of " + total.ToString(System.Globalization.CultureInfo.InvariantCulture) + " total" : "; total not reported";
        if (state.Queue?.Counts is { } phases && phases.Count != 0)
            count += " · " + string.Join(" · ", phases.OrderBy(pair => pair.Key, StringComparer.Ordinal).Select(pair => RunPhase(pair.Key) + ": " + pair.Value.ToString(System.Globalization.CultureInfo.InvariantCulture)));
        count += state.LoadedLimit is { } loaded ? " · Finished-run limit loaded: " + loaded : " · No history page loaded";
        if (state.LoadedLimit != state.Limit) count += " · Requested limit: " + state.Limit;
        if (state.Limit >= 500) count += " · History is bounded at 500 finished runs; other returned phases are not capped here.";
        return count;
    }

    private static string RunPhase(string? phase) => phase switch
    {
        "queued" => "Queued", "planning" => "Planning", "planned" => "Planned", "awaiting-approval" => "Awaiting your approval",
        "awaiting_context_review" => "Awaiting context review", "executing" or "running" => "Running", "waiting_quota" => "Waiting on quota",
        "executed" => "Finished a turn", "done" => "Finished", "failed" => "Failed", "killed" => "Stopped", _ => SnapshotText(phase)
    };
    private static string SnapshotText(string? value) => string.IsNullOrWhiteSpace(value) ? "Not reported" : value;
    private static string RunSnapshot(RunRow run) => BoundSnapshot(
        "Run ID: " + SnapshotText(run.RunId) + "\nProject: " + SnapshotText(run.Project) + "\nPhase: " + RunPhase(run.Phase) + " (" + SnapshotText(run.Phase) + ")" +
        "\nTask summary (server capped): " + SnapshotText(run.Task) + "\nActivity: " + SnapshotText(run.Live) +
        "\nError summary (server capped): " + SnapshotText(run.Err) + "\nKind: " + SnapshotText(run.Kind) +
        "\nAccount: " + SnapshotText(run.Account) + "\nStarted: " + Presentation.Time(run.StartedAt) +
        "\nOutput tokens: " + (run.OutTokens?.ToString(System.Globalization.CultureInfo.InvariantCulture) ?? "Not reported") +
        "\nNode: " + SnapshotText(run.Node) + "\nSwarm: " + SnapshotText(run.SwarmId) + "\nWorker: " + SnapshotText(run.SwarmWorker));
    private static string ReceiptSnapshot(ReceiptSummary receipt) => BoundSnapshot(
        "Independent receipt. The server supplies no run ID; this is not joined to a run.\nProject: " + SnapshotText(receipt.Project) +
        "\nTask: " + SnapshotText(receipt.Task) + "\nKind: " + SnapshotText(receipt.Kind) + "\nReason: " + SnapshotText(receipt.Reason) +
        "\nTurns: " + (receipt.Turns?.ToString(System.Globalization.CultureInfo.InvariantCulture) ?? "Not reported") +
        "\nCost USD: " + (receipt.CostUsd is { } cost && double.IsFinite(cost) ? cost.ToString("G", System.Globalization.CultureInfo.InvariantCulture) : "Not reported") +
        "\nDuration seconds: " + (receipt.DurationS?.ToString(System.Globalization.CultureInfo.InvariantCulture) ?? "Not reported") +
        "\nBranch: " + SnapshotText(receipt.Branch) + "\nDiff summary: " + SnapshotText(receipt.DiffStat) +
        "\nFinished: " + Presentation.Time(receipt.FinishedAt) + "\nGrade: " + SnapshotText(receipt.Graded));
    private static string BoundSnapshot(string text) => text.Length <= 12000 ? text : text[..12000] + "\nSnapshot display shortened at 12,000 characters.";

    // Shows the oldest pending request. The card is addressed by confirm_id,
    // so a click always answers the request that was on screen when it was made.
    private void RenderConfirmation(ChatState s)
    {
        var pending = s.IsSending ? s.Confirmation : null;
        if (pending is null)
        {
            shownConfirmId = null;
            confirmCard.Visibility = Visibility.Collapsed;
            return;
        }
        var card = ChatConfirmationCard.From(pending);
        shownConfirmId = card.CanDecide ? card.ConfirmId : null;
        confirmTitle.Text = card.Title;
        confirmWarning.Text = card.Warning ?? "";
        confirmWarning.Visibility = card.Warning is null ? Visibility.Collapsed : Visibility.Visible;
        if (confirmPreview.Text != card.Preview) confirmPreview.Text = card.Preview;
        bool deciding = s.DecidingConfirmId is not null;
        confirmAllow.IsEnabled = confirmDeny.IsEnabled = card.CanDecide && !deciding && s.Access.CanMutate;
        int waiting = s.PendingConfirmations.Count - 1;
        confirmState.Text = card.Unavailable
            ?? (deciding ? "Sending your decision."
            : !s.Access.CanMutate ? s.Access.Reason ?? "This device cannot answer requests."
            : "Your answer applies to this request only." + (waiting > 0 ? " " + Presentation.Count(waiting, "more request") + " waiting." : ""));
        confirmCard.Visibility = Visibility.Visible;
    }

    private async Task DecideConfirmation(string decision)
    {
        if (shownConfirmId is { } id)
            await Safe(() => chat.DecideConfirmationAsync(id, decision, lifetime.Token));
    }

    private async Task Decide(string decision)
    {
        if (approvalList.SelectedItem is ListViewItem { Tag: Approval selected })
            await Safe(() => approvals.DecideAsync(selected.Id, decision, lifetime.Token));
    }

    private async Task RefreshActions(CancellationToken cancellation = default)
    {
        if (api is null || actionBusy) return;
        var client = api; var generation = connectionGeneration;
        using var linked = CancellationTokenSource.CreateLinkedTokenSource(lifetime.Token, cancellation);
        var token = linked.Token;
        actionBusy = true; actionAccess = MutationAccess.Unknown; RenderActions();
        try
        {
            var permissions = ReadActionAccessAsync(client, token);
            var queue = history.RefreshAsync(token);
            await Task.WhenAll(permissions, queue);
            token.ThrowIfCancellationRequested();
            if (disposed || generation != connectionGeneration) return;
            actionAccess = await permissions;
            actionNotice.Text = actionAccess.Reason ?? stopTargetNotice ?? "Select a run to stop, or stage a task. Every action checks permissions again.";
        }
        catch (OperationCanceledException) when (token.IsCancellationRequested) { }
        catch (Exception error) { if (!disposed && generation == connectionGeneration) { actionAccess = MutationAccess.Unknown; actionNotice.Text = Error(error); } }
        finally { if (!disposed && generation == connectionGeneration) { actionBusy = false; RenderActions(); } }
    }

    private static async Task<MutationAccess> ReadActionAccessAsync(ICommandemP2Api client, CancellationToken token)
    {
        try { return await client.GetMutationAccessAsync(token); }
        catch (OperationCanceledException) when (token.IsCancellationRequested) { throw; }
        catch { return new(false, "Device permissions could not be checked. Actions remain unavailable."); }
    }

    private async Task KillSelected()
    {
        var selected = CurrentRunSelection();
        if (pendingDialog is not null || selected is null || !kill.IsEnabled || !RunHistoryController.CanStopRun(selected)) return;
        stopTargetNotice = null;
        actionNotice.Text = actionAccess.Reason ?? "Select a run to stop, or stage a task. Every action checks permissions again.";
        long selectedGeneration = history.Snapshot.Generation;
        var selectedApi = api;
        var dialog = new ContentDialog { XamlRoot = XamlRoot, Title = "Stop this run?", Content = selected.Project + "\n" + selected.Task,
            PrimaryButtonText = "Stop run", CloseButtonText = "Keep running", DefaultButton = ContentDialogButton.Close };
        long generation = connectionGeneration;
        pendingDialog = dialog;
        RenderActions();
        try
        {
            // Close/cancel makes no refusal claim. A primary confirmation whose
            // target retired needs an explicit explanation, never a dispatch.
            if (await dialog.ShowAsync() != ContentDialogResult.Primary || disposed) return;
            if (generation != connectionGeneration || selectedGeneration != history.Snapshot.Generation ||
                !ReferenceEquals(selectedApi, api) || !ReferenceEquals(selected, CurrentRunSelection()) ||
                !RunHistoryController.CanStopRun(selected))
            {
                stopTargetNotice = "The run snapshot or connection changed while confirmation was open. No stop request was sent. Select a current run and confirm again.";
                actionNotice.Text = stopTargetNotice;
                return;
            }
            await Action(async (client, token) => { await client.KillRunAsync(selected.RunId, token); return "Server acknowledged the stop request. The run list will update automatically."; });
        }
        finally { pendingDialog = null; if (!disposed) RenderActions(); }
    }

    private async Task Enqueue()
    {
        if (!enqueue.IsEnabled) return;
        stopTargetNotice = null;
        string target = project.Text, content = task.Text;
        await Action(async (client, token) => { await client.EnqueueAsync(target, content, token); return "Task added to the queue. It has not started."; });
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
    private static Grid Screen(string id, int scrollingRow, params FrameworkElement[] children)
    {
        var body = new Grid { RowSpacing = 8, Padding = new Thickness(0, 4, 12, 8) };
        AutomationProperties.SetAutomationId(body, id);
        for (int index = 0; index < children.Length; index++)
        {
            body.RowDefinitions.Add(new() { Height = index == scrollingRow ? new GridLength(1, GridUnitType.Star) : GridLength.Auto });
            Grid.SetRow(children[index], index);
            body.Children.Add(children[index]);
        }
        return body;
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
        refreshLoop.Dispose();
        lifetime.Cancel(); lifetime.Dispose();
        chat.Dispose(); catalog.Dispose(); approvals.Dispose(); roadmap.Dispose(); history.Dispose();
        GC.SuppressFinalize(this);
    }
}
