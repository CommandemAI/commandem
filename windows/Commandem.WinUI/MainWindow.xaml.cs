using System.Net;
using System.Net.Http;
using System.Reflection;
using Commandem.Contract;
using Commandem.Windows.Client;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.Windows.AppLifecycle;
using Microsoft.Windows.AppNotifications;

namespace Commandem.Windows;

public sealed partial class MainWindow : Window
{
    private readonly IConnectionPersistence? store;
    private readonly ICommandemP2Api? suppliedApi;
    private readonly IPairingApi? pairingApi;
    private readonly IDisposable? ownedPairingApi;
    private readonly ConnectionController? connectionOwner;
    private readonly TimeProvider clock;
    private ActiveRefreshLoop? overviewRefresh;
    private ActiveRefreshLoop? deviceRefresh;
    private ActiveRefreshLoop? noticeRefresh;
    private ApprovalNotifications? notifications;
    private TrayIcon? tray;
    private NoticeTarget? inboxNotice;
    private NoticeTarget? openingNotice;
    private bool initialConnectionLoaded;
    private global::Windows.ApplicationModel.StartupTask? startupTask;
    private bool syncingStartup;
    private bool quitting;
    private ICommandemApi? api;
    private CancellationTokenSource? refresh;
    private ContentDialog? unpairDialog;
    private bool unpairDialogOpen;
    private bool collapseSetupAfterAdoption;
    private long renderedConnectionRevision = -1;
    private long connectionActionVersion;
    private string previousSection = "Status";
    private bool closed;
    private bool statusLoaded;
    private bool inboxLoaded;
    private string? snapshotGeneratedAt;
    private DateTimeOffset? snapshotReceivedAt;
    private DateTimeOffset? inboxReceivedAt;
    private InboxResponse? inboxSnapshot;
    private int inboxItemCount;
    private string snapshotPrefix = "";
    private string inboxPrefix = "";

    public MainWindow() : this(CreateConnectionStore(), new PairingApi(), CreateConnectedClients, null, null, true) { }

    // Existing read/workspace fixtures have no settings or credential store.
    internal MainWindow(ICommandemP2Api client, TimeProvider? clock = null)
        : this(null, null, null, client ?? throw new ArgumentNullException(nameof(client)), clock) { }

    // Pairing fixtures supply every dependency, including the factory used after
    // a successful save. This path never falls back to the production vault or HTTP.
    internal MainWindow(IConnectionPersistence store, IPairingApi pairing,
        Func<Connection, ConnectionLease> createClients, TimeProvider? clock = null)
        : this(store ?? throw new ArgumentNullException(nameof(store)),
            pairing ?? throw new ArgumentNullException(nameof(pairing)),
            createClients ?? throw new ArgumentNullException(nameof(createClients)), null, clock) { }

    private static ConnectionStore CreateConnectionStore() => new(
        Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "Commandem", "connection.json"), new Locker());

    private static ConnectionLease CreateConnectedClients(Connection connection)
    {
        // Trust follows the connection: its pin when it has one, system trust otherwise.
        var client = new HttpClient(TransportPolicy.CreateHandler(connection.Pin))
        {
            Timeout = TimeSpan.FromSeconds(45)
        };
        try
        {
            return new(new CommandemApi(client, connection), new DeviceManagementApi(client, connection), client);
        }
        catch { client.Dispose(); throw; }
    }

    private MainWindow(IConnectionPersistence? connectionStore, IPairingApi? pairing,
        Func<Connection, ConnectionLease>? createClients, ICommandemP2Api? client,
        TimeProvider? clock = null, bool ownsPairing = false)
    {
        store = connectionStore;
        suppliedApi = client;
        pairingApi = pairing;
        ownedPairingApi = ownsPairing ? pairing as IDisposable : null;
        this.clock = clock ?? TimeProvider.System;
        InitializeComponent();
        var version = typeof(MainWindow).Assembly.GetCustomAttribute<AssemblyInformationalVersionAttribute>();
        AboutVersion.Text = version?.InformationalVersion ?? "Version unavailable";
        if (store is not null)
        {
            connectionOwner = new ConnectionController(store,
                createClients ?? throw new ArgumentNullException(nameof(createClients)), UseClients, DeliverAsync);
            connectionOwner.Changed += ConnectionChanged;
        }
        ReadOnlyMessage.Text = "Needs you is read-only. Chat and run actions follow this device's permissions.";
        overviewRefresh = new(RefreshAsync, error =>
        {
            if (closed) return;
            ConnectionError.Message = DescribeError(error);
            ConnectionError.IsOpen = true;
            ConnectionState.Text = "Refresh failed. Automatic refresh will try again.";
        });
        deviceRefresh = new(cancellation => connectionOwner?.RefreshDevicesAsync(cancellation) ?? Task.CompletedTask,
            _ =>
            {
                if (!closed && CurrentSection == "Connection")
                    DeviceListState.Text = "Device information could not be refreshed. Automatic refresh will try again.";
            });
        RootNavigation.SelectedItem = NavStatus;
        if (store is null) SetupPanel.Visibility = Visibility.Collapsed;
        ServerBox.TextChanged += (_, _) => SetBusy(refresh is not null);
        PairCodeBox.PasswordChanged += (_, _) => SetBusy(refresh is not null);
        TokenBox.PasswordChanged += (_, _) => SetBusy(refresh is not null);
        SetBusy(false);
        Closed += (_, _) =>
        {
            closed = true;
            connectionActionVersion++;
            unpairDialog?.Hide();
            overviewRefresh?.Dispose();
            deviceRefresh?.Dispose();
            noticeRefresh?.Dispose();
            notifications?.Dispose();
            tray?.Dispose();
            refresh?.Cancel();
            if (connectionOwner is not null)
            {
                connectionOwner.Changed -= ConnectionChanged;
                connectionOwner.Dispose();
            }
            WorkspaceView.Dispose();
            ownedPairingApi?.Dispose();
            ClearSecretFields();
        };
        ((FrameworkElement)Content).Loaded += OnLoaded;
    }

    internal async Task StartShellAsync()
    {
        nint handle = WinRT.Interop.WindowNative.GetWindowHandle(this);
        tray = new TrayIcon(handle, ShowFromTray, QuitFromTray);
        if (tray.Available)
        {
            AppWindow.Closing += (_, args) =>
            {
                if (quitting) return;
                args.Cancel = true;
                AppWindow.Hide();
            };
        }
        notifications = new ApprovalNotifications(DispatcherQueue, OpenNotice);
        // App SDK registration must precede reading the activation arguments.
        var activation = AppInstance.GetCurrent().GetActivatedEventArgs();
        if (activation.Data is AppNotificationActivatedEventArgs notification)
            notifications.HandleActivation(notification);
        Activate();
        if (activation.Kind == ExtendedActivationKind.StartupTask && tray.Available) AppWindow.Hide();
        if (notifications.Available)
        {
            noticeRefresh = new(async cancellation =>
            {
                var client = api;
                if (client is null) return;
                var snapshot = await client.GetInboxAsync(cancellation);
                cancellation.ThrowIfCancellationRequested();
                if (ReferenceEquals(api, client))
                    await notifications.ObserveAsync(snapshot,
                        TrayIcon.IsWindowVisible(handle) && TrayIcon.GetForegroundWindow() == handle);
            }, error => System.Diagnostics.Debug.WriteLine(error.GetType().Name), TimeSpan.FromSeconds(10));
            noticeRefresh.Restart();
        }

        try
        {
            _ = global::Windows.ApplicationModel.Package.Current.Id;
            startupTask = await global::Windows.ApplicationModel.StartupTask.GetAsync("CommandemStartup");
            if (!closed) RenderStartup();
        }
        catch (Exception error) when (error is InvalidOperationException or System.Runtime.InteropServices.COMException)
        {
            // The unpackaged preview cannot register an MSIX startup task.
        }
    }

    private void RenderStartup()
    {
        if (startupTask is null) return;
        syncingStartup = true;
        StartupToggle.Visibility = Visibility.Visible;
        StartupToggle.IsOn = startupTask.State is global::Windows.ApplicationModel.StartupTaskState.Enabled
            or global::Windows.ApplicationModel.StartupTaskState.EnabledByPolicy;
        StartupToggle.IsEnabled = startupTask.State is global::Windows.ApplicationModel.StartupTaskState.Enabled
            or global::Windows.ApplicationModel.StartupTaskState.Disabled;
        StartupHelp.Text = StartupToggle.IsEnabled ? "" : "Change startup access in Windows Settings.";
        syncingStartup = false;
    }

    private async void StartupToggle_Toggled(object sender, RoutedEventArgs args)
    {
        if (syncingStartup || startupTask is null) return;
        StartupToggle.IsEnabled = false;
        bool failed = false;
        try
        {
            if (StartupToggle.IsOn) await startupTask.RequestEnableAsync();
            else startupTask.Disable();
        }
        catch (Exception error) when (error is InvalidOperationException or System.Runtime.InteropServices.COMException)
        {
            failed = true;
        }
        if (closed) return;
        RenderStartup();
        if (failed) StartupHelp.Text = "Windows could not change the startup setting.";
    }

    private void ShowFromTray()
    {
        if (closed) return;
        AppWindow.Show();
        Activate();
        TrayIcon.SetForegroundWindow(WinRT.Interop.WindowNative.GetWindowHandle(this));
    }

    private void QuitFromTray()
    {
        if (closed) return;
        quitting = true;
        Close();
    }

    private void OpenNotice(NoticeTarget target)
    {
        if (closed) return;
        if (!initialConnectionLoaded)
        {
            openingNotice = target;
            return;
        }
        ShowFromTray();
        if (target.Section == "approval")
        {
            RootNavigation.SelectedItem = NavApprovals;
            WorkspaceView.OpenApproval(target.Id);
        }
        else
        {
            inboxNotice = target;
            RootNavigation.SelectedItem = NavNeedsYou;
            SelectInboxNotice();
            overviewRefresh?.Restart();
        }
    }

    private void SelectInboxNotice()
    {
        if (inboxNotice is not { } target || CurrentSection != "NeedsYou") return;
        var row = InboxItems.Items.OfType<InboxCard>().FirstOrDefault(item => item.Kind + ":" + item.Ref == target.Id);
        if (row is null) return;
        InboxItems.SelectedItem = row;
        InboxItems.ScrollIntoView(row);
        inboxNotice = null;
    }

    private Task DeliverAsync(Action action)
    {
        if (DispatcherQueue.HasThreadAccess)
        {
            action();
            return Task.CompletedTask;
        }
        var completion = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        if (!DispatcherQueue.TryEnqueue(() =>
        {
            try { action(); completion.TrySetResult(); }
            catch (Exception error) { completion.TrySetException(error); }
        })) completion.TrySetException(new OperationCanceledException("The window is no longer available."));
        return completion.Task;
    }

    private async void OnLoaded(object sender, RoutedEventArgs args)
    {
        ((FrameworkElement)Content).Loaded -= OnLoaded;
        if (suppliedApi is not null)
        {
            api = suppliedApi;
            WorkspaceView.SetConnection(suppliedApi);
            ConnectionState.Text = "Connected. Data refreshes while you use a section.";
            ActivateSection();
            FinishInitialConnection();
            return;
        }
        if (connectionOwner is null) return;
        await RunConnectionAction(() => connectionOwner.LoadAsync());
        if (closed) return;
        var snapshot = connectionOwner.Snapshot;
        if (snapshot.IsConnected)
        {
            ServerBox.Text = snapshot.ServerAddress ?? "";
            HttpConsent.IsChecked = Uri.TryCreate(snapshot.ServerAddress, UriKind.Absolute, out var server) && server.Scheme == "http";
            SetupPanel.IsExpanded = false;
        }
        else RootNavigation.SelectedItem = NavConnection;
        ActivateSection();
        FinishInitialConnection();
    }

    private void FinishInitialConnection()
    {
        initialConnectionLoaded = true;
        if (openingNotice is not { } target) return;
        openingNotice = null;
        OpenNotice(target);
    }

    private async void PairConnection_Click(object sender, RoutedEventArgs args)
    {
        if (connectionOwner is null || pairingApi is null || connectionOwner.Snapshot.IsBusy || unpairDialogOpen) return;
        string server = ServerBox.Text, code = PairCodeBox.Password;
        PairCodeBox.Password = "";
        CertificatePin? pin;
        try
        {
            if (PairingPayload.LooksLikePayload(server))
            {
                // A pasted pairing link carries the address, code and pin.
                // Replace it at once so the one-time code does not stay on screen.
                var payload = PairingPayload.Parse(server);
                server = payload.Server; code = payload.Code; pin = payload.Pin;
                ServerBox.Text = server;
                PinBox.Text = pin?.Value ?? "";
            }
            else pin = string.IsNullOrWhiteSpace(PinBox.Text) ? null : CertificatePin.Parse(PinBox.Text);
        }
        catch (ArgumentException error) { ShowConnectionError(error.Message); return; }
        await RunConnectionAction(() => connectionOwner.PairAsync(pairingApi, server, code,
            DeviceNameBox.Text, HttpConsent.IsChecked == true, pin: pin));
    }

    private async void SaveConnection_Click(object sender, RoutedEventArgs args)
    {
        if (connectionOwner is null || connectionOwner.Snapshot.IsBusy || unpairDialogOpen) return;
        try
        {
            var pin = string.IsNullOrWhiteSpace(PinBox.Text) ? null : CertificatePin.Parse(PinBox.Text);
            var next = new Connection(ServerBox.Text, TokenBox.Password, HttpConsent.IsChecked == true, pin);
            TokenBox.Password = "";
            await RunConnectionAction(() => connectionOwner.SaveAsync(next));
        }
        catch (ArgumentException error) { ShowConnectionError(error.Message); }
        finally { ClearSecretFields(); }
    }

    private async void ForgetConnection_Click(object sender, RoutedEventArgs args)
    {
        if (connectionOwner is null || connectionOwner.Snapshot.IsBusy || unpairDialogOpen) return;
        await RunConnectionAction(() => connectionOwner.ForgetAsync());
    }

    private void CancelConnection_Click(object sender, RoutedEventArgs args)
    {
        connectionActionVersion++;
        connectionOwner?.CancelPending();
        ClearSecretFields();
        if (!closed) ActivateSection();
    }

    private async void UnpairConnection_Click(object sender, RoutedEventArgs args)
    {
        if (connectionOwner is null || !connectionOwner.Snapshot.IsConnected || connectionOwner.Snapshot.IsBusy || unpairDialogOpen) return;
        deviceRefresh?.Stop();
        long epoch = connectionOwner.Snapshot.Epoch;
        unpairDialogOpen = true;
        SetBusy(refresh is not null);
        var dialog = unpairDialog = new ContentDialog
        {
            XamlRoot = ((FrameworkElement)Content).XamlRoot,
            Title = "Unpair this device?",
            Content = "This revokes this connection's paired token on the server. You will need a new pairing code to connect again. Other devices are not affected.",
            PrimaryButtonText = "Unpair this device",
            CloseButtonText = "Cancel",
            DefaultButton = ContentDialogButton.Close
        };
        Microsoft.UI.Xaml.Automation.AutomationProperties.SetAutomationId(dialog, "UnpairConfirmation");
        try
        {
            var result = await dialog.ShowAsync();
            if (result == ContentDialogResult.Primary && !closed &&
                connectionOwner.Snapshot.Epoch == epoch && connectionOwner.Snapshot.IsConnected && !connectionOwner.Snapshot.IsBusy)
                await RunConnectionAction(() => connectionOwner.RevokeAsync());
        }
        catch (Exception)
        {
            if (!closed) ShowConnectionError("The unpair request could not be completed. Remote revocation has not been confirmed.");
        }
        finally
        {
            unpairDialog = null;
            unpairDialogOpen = false;
            if (!closed) ActivateSection();
        }
    }

    private async Task RunConnectionAction(Func<Task> action)
    {
        long version = ++connectionActionVersion;
        ClearSecretFields();
        deviceRefresh?.Stop();
        try { await action(); }
        catch (Exception)
        {
            if (!closed && version == connectionActionVersion)
                ShowConnectionError("The connection request could not be completed. No remote or local cleanup success is being claimed.");
        }
        finally
        {
            if (!closed && version == connectionActionVersion)
            {
                ClearSecretFields();
                if (connectionOwner is not null) RenderConnection(connectionOwner.Snapshot);
                ActivateSection();
            }
        }
    }

    private void UseClients(ConnectionLease? lease)
    {
        overviewRefresh?.Stop();
        deviceRefresh?.Stop();
        refresh?.Cancel();
        WorkspaceView.SetConnection(null);
        api = null;
        inboxNotice = null;
        if (notifications is not null) _ = notifications.ResetAsync();
        collapseSetupAfterAdoption = false;
        ClearData();
        if (lease is not null)
        {
            api = lease.Workspace;
            WorkspaceView.SetConnection(lease.Workspace);
            collapseSetupAfterAdoption = true;
        }
    }

    private void ConnectionChanged(ConnectionSnapshot snapshot)
    {
        if (closed) return;
        if (DispatcherQueue.HasThreadAccess) RenderConnection(snapshot);
        else DispatcherQueue.TryEnqueue(() => { if (!closed) RenderConnection(snapshot); });
    }

    private void RenderConnection(ConnectionSnapshot snapshot)
    {
        if (snapshot.Revision < renderedConnectionRevision) return;
        renderedConnectionRevision = snapshot.Revision;
        CurrentServer.Text = !snapshot.IsConnected ? "No active connection."
            : "Connected to " + snapshot.ServerAddress + (snapshot.CertificatePinned ? " (certificate pinned)" : "");
        if (snapshot.IsConnected && snapshot.Health is { } health)
        {
            DevicePermissionMessage.Text = health.DeviceScope switch
            {
                "read" => "Read-only. This device can view status and conversations, but cannot approve, send messages or stop runs.",
                "dispatch" => "This device has permission to approve, send messages and stop runs when the server enables actions.",
                _ => "This device's permissions have not been verified. Actions remain unavailable."
            };
            DispatchCeilingMessage.Text = !health.AllowDispatch
                ? "Actions are off on the server. No device can send actions until the server enables them."
                : !health.Ok ? "The server has not confirmed that actions are currently available." : "";
        }
        else
        {
            DevicePermissionMessage.Text = snapshot.IsConnected
                ? "Current device permissions have not been checked. Actions remain unavailable until verified."
                : "Connect to check this device's permissions.";
            DispatchCeilingMessage.Text = "";
        }
        DispatchCeilingMessage.Visibility = DispatchCeilingMessage.Text.Length == 0 ? Visibility.Collapsed : Visibility.Visible;
        var devices = snapshot.IsConnected ? snapshot.Devices?.Devices : null;
        var now = clock.GetUtcNow();
        DeviceItems.ItemsSource = (devices ?? []).Select(device =>
        {
            var lastSeen = Presentation.Timestamp(device.LastSeen, now);
            var created = Presentation.Timestamp(device.Created, now);
            return new DevicePresentationRow(string.IsNullOrWhiteSpace(device.Name) ? "Unnamed device" : device.Name,
                device.Scope switch
                {
                    "read" => "Read-only",
                    "dispatch" => "Can approve, send messages and stop runs",
                    _ => "Permissions not recognized"
                },
                string.IsNullOrWhiteSpace(device.LastSeen) ? "Last seen: not available" : "Last seen: " + lastSeen.Text,
                lastSeen.Absolute, "Paired: " + created.Text, created.Absolute);
        }).ToArray();
        DeviceListState.Text = !snapshot.IsConnected ? "Connect to see paired devices."
            : devices is null ? "Paired devices have not been loaded."
            : devices.Count == 0 ? "No paired devices reported."
            : Presentation.Count(devices.Count, "paired device");
        if (snapshot.Error is not null && devices is not null) DeviceListState.Text += " The previous list may be stale.";
        ForgetButton.Content = snapshot.LocalCleanupPending ? "Retry local credential cleanup" : "Forget connection on this computer";
        if (snapshot.RemoteRevocationConfirmed)
            CredentialMessage.Text = snapshot.LocalCleanupPending
                ? "Server access was revoked. The saved local credential could not be removed; retry local cleanup."
                : "Server access was revoked and the saved local connection was removed.";
        else if (snapshot.PersistenceUncertain)
            CredentialMessage.Text = "Secure local persistence could not be confirmed. Review the message before retrying.";
        else CredentialMessage.Text = snapshot.IsConnected
            ? "Windows has a saved device token. A new pairing code or token replaces this connection."
            : "Windows stores the device token securely. It is never saved in the connection settings file.";
        if (snapshot.Error is not null)
        {
            ConnectionError.Message = snapshot.Error;
            ConnectionError.IsOpen = true;
        }
        else ConnectionError.IsOpen = false;
        if (CurrentSection == "Connection")
            ConnectionState.Text = snapshot.Notice ?? (snapshot.IsConnected
                ? "Connected. Device information refreshes automatically while this section is open."
                : "Pair this device to connect to your server.");
        if (!snapshot.IsConnected) SetupPanel.IsExpanded = true;
        else if (collapseSetupAfterAdoption)
        {
            collapseSetupAfterAdoption = false;
            ServerBox.Text = snapshot.ServerAddress ?? "";
            HttpConsent.IsChecked = Uri.TryCreate(snapshot.ServerAddress, UriKind.Absolute, out var server) && server.Scheme == "http";
            SetupPanel.IsExpanded = false;
            ManualTokenPanel.IsExpanded = false;
        }
        SetBusy(refresh is not null);
    }

    private void ClearSecretFields()
    {
        PairCodeBox.Password = "";
        TokenBox.Password = "";
    }

    private string CurrentSection => (RootNavigation.SelectedItem as NavigationViewItem)?.Tag as string ?? "Status";
    private bool IsOverview => CurrentSection is "Status" or "NeedsYou";

    private void Refresh_Click(object sender, RoutedEventArgs args) => overviewRefresh?.Restart();
    private void Navigation_SelectionChanged(NavigationView sender, NavigationViewSelectionChangedEventArgs args)
    {
        string next = CurrentSection;
        bool leavingConnection = previousSection == "Connection" && next != "Connection";
        previousSection = next;
        if (leavingConnection)
        {
            connectionActionVersion++;
            ClearSecretFields();
            // Leaving setup retires only its pending pairing attempt. An
            // in-flight self-revoke must still process a confirmed receipt.
            if (connectionOwner?.Snapshot.Operation == "pair") connectionOwner.CancelPending();
        }
        ActivateSection();
    }

    private void ActivateSection()
    {
        // XAML can select its first item before construction has finished.
        if (overviewRefresh is null || closed) return;
        string section = CurrentSection;
        bool overview = IsOverview;
        bool devices = section == "Connection";
        RootNavigation.Header = (RootNavigation.SelectedItem as NavigationViewItem)?.Content ?? "Status";
        StatusPage.Visibility = section == "Status" ? Visibility.Visible : Visibility.Collapsed;
        NeedsYouPage.Visibility = section == "NeedsYou" ? Visibility.Visible : Visibility.Collapsed;
        ConnectionPage.Visibility = devices ? Visibility.Visible : Visibility.Collapsed;
        WorkspaceView.Visibility = overview || devices ? Visibility.Collapsed : Visibility.Visible;
        if (section == "Status") PresentStatus();
        if (section == "NeedsYou") PresentInbox();
        if (!overview && !devices)
        {
            overviewRefresh.Stop();
            WorkspaceView.ShowPage(section switch
            {
                "Approvals" => WorkspacePage.Approvals,
                "Roadmap" => WorkspacePage.Roadmap,
                "Actions" => WorkspacePage.Actions,
                _ => WorkspacePage.Chat
            });
        }
        WorkspaceView.SetActive(!overview && !devices && api is not null);
        if (overview && api is not null) overviewRefresh.Restart();
        else overviewRefresh.Stop();
        if (devices && connectionOwner is not null)
        {
            RenderConnection(connectionOwner.Snapshot);
            if (api is not null && !connectionOwner.Snapshot.IsBusy && !unpairDialogOpen) deviceRefresh?.Restart();
            else deviceRefresh?.Stop();
        }
        else deviceRefresh?.Stop();
        RefreshButton.Visibility = overview ? Visibility.Visible : Visibility.Collapsed;
        SetBusy(refresh is not null);
    }
    private void Cancel_Click(object sender, RoutedEventArgs args) => refresh?.Cancel();

    private void OpenProjectChat_Click(object sender, RoutedEventArgs args)
    {
        if (closed || CurrentSection != "Status" || api is not ICommandemP2Api ||
            sender is not Button { DataContext: ProjectCard card } || string.IsNullOrWhiteSpace(card.Name)) return;
        // A queued callback from a removed/old-connection card has no authority.
        bool current = new[] { AttentionItems, ActiveItems, IdleItems }
            .Any(items => items.ItemsSource is IEnumerable<ProjectCard> rows && rows.Any(row => ReferenceEquals(row, card)));
        if (!current) return;
        WorkspaceView.SelectProject(card.Name);
        RootNavigation.SelectedItem = NavChat;
    }

    private async Task RefreshAsync(CancellationToken cancellationToken)
    {
        if (api is null || refresh is not null || closed || !IsOverview) return;
        var client = api;
        bool statusPage = CurrentSection == "Status";
        using var cancellation = CancellationTokenSource.CreateLinkedTokenSource(cancellationToken);
        cancellation.CancelAfter(TimeSpan.FromSeconds(30));
        refresh = cancellation;
        SetBusy(true);
        ConnectionError.IsOpen = false;
        if (statusPage) StatusError.IsOpen = false; else InboxError.IsOpen = false;
        ConnectionState.Text = statusPage ? "Loading status…" : "Loading items that need you…";
        if (statusPage && statusLoaded) PresentStatus("Refreshing. Showing the previous snapshot. ");
        if (!statusPage && inboxLoaded) PresentInbox("Refreshing. Showing the previous items. ");
        try
        {
            bool loaded = statusPage
                ? await LoadStatusAsync(client, cancellation.Token)
                : await LoadInboxAsync(client, cancellation.Token);
            if (!closed && ReferenceEquals(client, api) && !cancellation.IsCancellationRequested)
                ConnectionState.Text = loaded
                    ? "Connected. This section refreshes automatically every 30 seconds while open."
                    : "Refresh incomplete. Previous data may be stale; see the message below.";
        }
        catch (OperationCanceledException)
        {
            if (!closed && ReferenceEquals(client, api) && !cancellationToken.IsCancellationRequested)
            {
                ConnectionState.Text = "Refresh canceled. Any previously loaded data may be stale.";
                if (statusLoaded) PresentStatus("May be stale after cancellation. ");
                if (inboxLoaded) PresentInbox("May be stale after cancellation. ");
            }
        }
        finally
        {
            refresh = null;
            if (!closed) SetBusy(false);
        }
    }

    private async Task<bool> LoadStatusAsync(ICommandemApi client, CancellationToken cancellation)
    {
        try
        {
            var status = await client.GetStatusAsync(cancellation);
            cancellation.ThrowIfCancellationRequested();
            if (closed || !ReferenceEquals(client, api)) return false;
            var attention = Presentation.Projects(status.Attention);
            var active = Presentation.Projects(status.Active);
            var idle = Presentation.Projects(status.Idle);
            AttentionItems.ItemsSource = attention;
            ActiveItems.ItemsSource = active;
            IdleItems.ItemsSource = idle;
            SetBucket(AttentionHeading, AttentionEmpty, "Needs attention", attention.Count);
            SetBucket(ActiveHeading, ActiveEmpty, "Active", active.Count);
            SetBucket(IdleHeading, IdleEmpty, "Idle", idle.Count);
            statusLoaded = true;
            snapshotGeneratedAt = status.GeneratedAt;
            snapshotReceivedAt = clock.GetUtcNow();
            PresentStatus(status.Stale == true ? "Server reports a stale snapshot. " : "");
            return true;
        }
        catch (OperationCanceledException) when (cancellation.IsCancellationRequested) { throw; }
        catch (Exception error)
        {
            if (closed || cancellation.IsCancellationRequested || !ReferenceEquals(client, api)) return false;
            StatusError.Message = DescribeError(error);
            StatusError.IsOpen = true;
            PresentStatus(statusLoaded ? "Stale: status refresh failed. " : "");
            return false;
        }
    }

    private async Task<bool> LoadInboxAsync(ICommandemApi client, CancellationToken cancellation)
    {
        try
        {
            var response = await client.GetInboxAsync(cancellation);
            cancellation.ThrowIfCancellationRequested();
            if (closed || !ReferenceEquals(client, api)) return false;
            var now = clock.GetUtcNow();
            var items = Presentation.Inbox(response, now);
            InboxItems.ItemsSource = items;
            SelectInboxNotice();
            InboxEmpty.Visibility = items.Count == 0 ? Visibility.Visible : Visibility.Collapsed;
            InboxEmpty.Text = "Nothing needs your review.";
            inboxLoaded = true;
            inboxSnapshot = response;
            inboxItemCount = items.Count;
            inboxReceivedAt = now;
            PresentInbox("");
            return true;
        }
        catch (OperationCanceledException) when (cancellation.IsCancellationRequested) { throw; }
        catch (Exception error)
        {
            if (closed || cancellation.IsCancellationRequested || !ReferenceEquals(client, api)) return false;
            InboxError.Message = DescribeError(error);
            InboxError.IsOpen = true;
            PresentInbox(inboxLoaded ? "Previous items may be stale. " : "");
            return false;
        }
    }

    // Cache source instants, never relative phrases such as "just now". A failed
    // read, cancellation or return to a section must age the last good receipt.
    private void PresentStatus(string? prefix = null)
    {
        if (prefix is not null) snapshotPrefix = prefix;
        if (!statusLoaded)
        {
            SnapshotState.Text = "No status snapshot loaded.";
            ToolTipService.SetToolTip(SnapshotState, null);
            return;
        }
        var now = clock.GetUtcNow();
        var generated = Presentation.Timestamp(snapshotGeneratedAt, now);
        var received = Presentation.Timestamp(snapshotReceivedAt, now);
        SnapshotState.Text = snapshotPrefix + "Snapshot: " + generated.Text + ". Received: " + received.Text + ".";
        ToolTipService.SetToolTip(SnapshotState, generated.Absolute is null
            ? "Received: " + received.Absolute
            : "Snapshot: " + generated.Absolute + "\nReceived: " + received.Absolute);
    }

    private void PresentInbox(string? prefix = null)
    {
        if (prefix is not null) inboxPrefix = prefix;
        if (!inboxLoaded)
        {
            InboxState.Text = "No review items loaded.";
            ToolTipService.SetToolTip(InboxState, null);
            return;
        }
        var now = clock.GetUtcNow();
        if (inboxSnapshot is not null) InboxItems.ItemsSource = Presentation.Inbox(inboxSnapshot, now);
        var received = Presentation.Timestamp(inboxReceivedAt, now);
        InboxState.Text = inboxPrefix + Presentation.Count(inboxItemCount, "item") + ". Received: " + received.Text + ".";
        ToolTipService.SetToolTip(InboxState, received.Absolute);
    }

    private static void SetBucket(TextBlock heading, TextBlock empty, string title, int count)
    {
        heading.Text = title + " (" + count + ")";
        empty.Text = "No projects in this bucket.";
        empty.Visibility = count == 0 ? Visibility.Visible : Visibility.Collapsed;
    }

    private static string DescribeError(Exception error) => error switch
    {
        ApiException refused when refused.Status == HttpStatusCode.Forbidden => "Server refused this device (403): " + refused.Message,
        ApiException refused => "Server response (" + (int)refused.Status + "): " + refused.Message,
        OperationCanceledException => "The server request timed out. Refresh to try again.",
        InvalidDataException => "The server response could not be read as the supported API contract.",
        HttpRequestException => "The server could not be reached securely. Check the address, network, and certificate pin.",
        _ => "The request failed. Check the connection and refresh to try again."
    };

    private void SetBusy(bool busy)
    {
        bool connectionBusy = connectionOwner?.Snapshot.IsBusy == true;
        bool editable = store is not null && !busy && !connectionBusy && !unpairDialogOpen;
        bool hasServer = !string.IsNullOrWhiteSpace(ServerBox.Text);
        PairButton.IsEnabled = editable && hasServer && (PairCodeBox.Password.Length != 0 || PairingPayload.LooksLikePayload(ServerBox.Text));
        SaveButton.IsEnabled = editable && hasServer && TokenBox.Password.Length != 0;
        ForgetButton.IsEnabled = editable;
        UnpairButton.IsEnabled = editable && connectionOwner?.Snapshot.IsConnected == true;
        ServerBox.IsEnabled = editable;
        PairCodeBox.IsEnabled = editable;
        DeviceNameBox.IsEnabled = editable;
        TokenBox.IsEnabled = editable;
        HttpConsent.IsEnabled = editable;
        PinBox.IsEnabled = editable;
        bool canCancelPair = connectionBusy && connectionOwner?.Snapshot.Operation == "pair";
        CancelConnectionButton.Visibility = canCancelPair ? Visibility.Visible : Visibility.Collapsed;
        CancelConnectionButton.IsEnabled = canCancelPair && !unpairDialogOpen;
        RefreshButton.IsEnabled = !busy && api is not null && IsOverview;
        CancelButton.Visibility = busy && IsOverview ? Visibility.Visible : Visibility.Collapsed;
        LoadingBar.Visibility = busy && IsOverview ? Visibility.Visible : Visibility.Collapsed;
    }

    private void ShowConnectionError(string message)
    {
        ConnectionError.Message = message;
        ConnectionError.IsOpen = true;
        SetupPanel.IsExpanded = true;
        if (store is not null) RootNavigation.SelectedItem = NavConnection;
    }

    private void ClearData()
    {
        statusLoaded = inboxLoaded = false;
        AttentionItems.ItemsSource = null;
        ActiveItems.ItemsSource = null;
        IdleItems.ItemsSource = null;
        InboxItems.ItemsSource = null;
        foreach (var empty in new[] { AttentionEmpty, ActiveEmpty, IdleEmpty })
        {
            empty.Text = "No snapshot loaded.";
            empty.Visibility = Visibility.Visible;
        }
        AttentionHeading.Text = "Needs attention (0)";
        ActiveHeading.Text = "Active (0)";
        IdleHeading.Text = "Idle (0)";
        InboxEmpty.Text = "Connect to see items that need review.";
        InboxEmpty.Visibility = Visibility.Visible;
        snapshotGeneratedAt = null;
        snapshotReceivedAt = inboxReceivedAt = null;
        inboxSnapshot = null;
        inboxItemCount = 0;
        snapshotPrefix = inboxPrefix = "";
        PresentStatus();
        PresentInbox();
        StatusError.IsOpen = InboxError.IsOpen = false;
    }
}

// Native presentation rows, never an alternative wire payload.
public sealed record DevicePresentationRow(string Name, string Permission, string LastSeen,
    string? LastSeenAbsolute, string Created, string? CreatedAbsolute);
