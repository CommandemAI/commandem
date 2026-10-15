using System.Net;
using System.Net.Http;
using Commandem.Contract;
using Commandem.Windows.Client;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;

namespace Commandem.Windows;

public sealed partial class MainWindow : Window
{
    private readonly ConnectionStore? store;
    private readonly ICommandemP2Api? suppliedApi;
    private readonly TimeProvider clock;
    private ActiveRefreshLoop? overviewRefresh;
    private HttpClient? http;
    private ICommandemApi? api;
    private CancellationTokenSource? refresh;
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

    public MainWindow() : this(CreateConnectionStore(), null) { }

    // Hosts may supply an already configured client. This shares the production
    // shell without opening local settings or creating a credential vault.
    internal MainWindow(ICommandemP2Api client, TimeProvider? clock = null)
        : this(null, client ?? throw new ArgumentNullException(nameof(client)), clock) { }

    private static ConnectionStore CreateConnectionStore() => new(
        Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "Commandem", "connection.json"), new Locker());

    private MainWindow(ConnectionStore? connectionStore, ICommandemP2Api? client, TimeProvider? clock = null)
    {
        store = connectionStore;
        suppliedApi = client;
        this.clock = clock ?? TimeProvider.System;
        InitializeComponent();
        ReadOnlyMessage.Text = "Needs you is read-only. Chat and run actions follow this device's permissions.";
        overviewRefresh = new(RefreshAsync, error =>
        {
            if (closed) return;
            ConnectionError.Message = DescribeError(error);
            ConnectionError.IsOpen = true;
            ConnectionState.Text = "Refresh failed. Automatic refresh will try again.";
        });
        RootNavigation.SelectedItem = NavStatus;
        if (store is null) SetupPanel.Visibility = Visibility.Collapsed;
        SetBusy(false);
        Closed += (_, _) =>
        {
            closed = true;
            overviewRefresh?.Dispose();
            refresh?.Cancel();
            WorkspaceView.Dispose();
            http?.Dispose();
            TokenBox.Password = "";
        };
        // Root.Loaded runs after XAML is attached; a connection failure leaves setup usable.
        ((FrameworkElement)Content).Loaded += OnLoaded;
    }

    private void OnLoaded(object sender, RoutedEventArgs args)
    {
        ((FrameworkElement)Content).Loaded -= OnLoaded;
        try
        {
            if (suppliedApi is not null)
            {
                api = suppliedApi;
                WorkspaceView.SetConnection(suppliedApi);
                ConnectionState.Text = "Connected. Data refreshes while you use a section.";
                ActivateSection();
                return;
            }
            var saved = store?.Load();
            if (saved is null) return;
            UseConnection(saved);
            ServerBox.Text = saved.Server.AbsoluteUri;
            HttpConsent.IsChecked = saved.AllowHttp;
            CredentialMessage.Text = "Windows has a saved device token. Enter a new token to replace the connection.";
            SetupPanel.IsExpanded = false;
            ActivateSection();
        }
        catch
        {
            ShowConnectionError("The saved connection could not be read from Windows settings or Credential Locker. Enter a server URL and token to reconnect.");
        }
    }

    private void SaveConnection_Click(object sender, RoutedEventArgs args)
    {
        if (store is null || refresh is not null) return;
        try
        {
            var next = new Connection(ServerBox.Text, TokenBox.Password, HttpConsent.IsChecked == true);
            store.Save(next);
            UseConnection(next);
            ClearData();
            SetupPanel.IsExpanded = false;
            ConnectionError.IsOpen = false;
            CredentialMessage.Text = "Windows has a saved device token. Enter a new token to replace the connection.";
        }
        catch (ArgumentException error)
        {
            ShowConnectionError(error.Message);
            return;
        }
        catch
        {
            ShowConnectionError("The connection could not be saved securely. Check that Windows Credential Locker and local app settings are available.");
            return;
        }
        finally
        {
            // Never repopulate this field with the protected saved credential.
            TokenBox.Password = "";
        }
        ActivateSection();
    }

    private void UseConnection(Connection next)
    {
        http?.Dispose();
        http = new HttpClient(new HttpClientHandler { AllowAutoRedirect = false }) { Timeout = TimeSpan.FromSeconds(45) };
        api = new CommandemApi(http, next);
        WorkspaceView.SetConnection((ICommandemP2Api)api);
        RefreshButton.IsEnabled = true;
        ConnectionState.Text = "Connection saved. Loading your data…";
    }

    private void ForgetConnection_Click(object sender, RoutedEventArgs args)
    {
        if (store is null || refresh is not null) return;
        string? resetWarning = null;
        try { store.Forget(); }
        catch (SettingsResetException reset)
        {
            // Local settings are gone, but an unidentified credential remains.
            // Disconnect locally while preserving that explicit partial outcome.
            resetWarning = reset.Message;
        }
        catch
        {
            ShowConnectionError("Removal could not be completed in Windows settings or Credential Locker. Credential removal is unresolved; the current connection remains configured for retry.");
            return;
        }
        overviewRefresh?.Stop();
        http?.Dispose();
        http = null;
        api = null;
        WorkspaceView.SetConnection(null);
        TokenBox.Password = "";
        ServerBox.Text = "";
        HttpConsent.IsChecked = false;
        CredentialMessage.Text = resetWarning is null
            ? "No connection is configured. Credentials not identified by this connection were not changed."
            : "The unidentified saved credential remains in Windows Credential Locker.";
        ConnectionError.IsOpen = false;
        SetupPanel.IsExpanded = true;
        RefreshButton.IsEnabled = false;
        ConnectionState.Text = "Disconnected — add a server connection to load your projects.";
        ClearData();
        if (resetWarning is not null) ShowConnectionError(resetWarning);
    }

    private string CurrentSection => (RootNavigation.SelectedItem as NavigationViewItem)?.Tag as string ?? "Status";
    private bool IsOverview => CurrentSection is "Status" or "NeedsYou";

    private void Refresh_Click(object sender, RoutedEventArgs args) => overviewRefresh?.Restart();
    private void Navigation_SelectionChanged(NavigationView sender, NavigationViewSelectionChangedEventArgs args) => ActivateSection();

    private void ActivateSection()
    {
        // XAML can select its first item before construction has finished.
        if (overviewRefresh is null || closed) return;
        string section = CurrentSection;
        bool overview = IsOverview;
        RootNavigation.Header = (RootNavigation.SelectedItem as NavigationViewItem)?.Content ?? "Status";
        StatusPage.Visibility = section == "Status" ? Visibility.Visible : Visibility.Collapsed;
        NeedsYouPage.Visibility = section == "NeedsYou" ? Visibility.Visible : Visibility.Collapsed;
        WorkspaceView.Visibility = overview ? Visibility.Collapsed : Visibility.Visible;
        if (section == "Status") PresentStatus();
        if (section == "NeedsYou") PresentInbox();
        if (!overview)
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
        WorkspaceView.SetActive(!overview && api is not null);
        if (overview && api is not null) overviewRefresh.Restart();
        else overviewRefresh.Stop();
        RefreshButton.Visibility = overview ? Visibility.Visible : Visibility.Collapsed;
        SetBusy(refresh is not null);
    }
    private void Cancel_Click(object sender, RoutedEventArgs args) => refresh?.Cancel();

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
            PresentStatus(statusLoaded ? "Stale — status refresh failed. " : "");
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
        HttpRequestException => "The server could not be reached securely. Check the address, network, and certificate.",
        _ => "The request failed. Check the connection and refresh to try again."
    };

    private void SetBusy(bool busy)
    {
        SaveButton.IsEnabled = store is not null && !busy;
        ForgetButton.IsEnabled = store is not null && !busy;
        ServerBox.IsEnabled = store is not null && !busy;
        TokenBox.IsEnabled = store is not null && !busy;
        HttpConsent.IsEnabled = store is not null && !busy;
        RefreshButton.IsEnabled = !busy && api is not null && IsOverview;
        CancelButton.Visibility = busy && IsOverview ? Visibility.Visible : Visibility.Collapsed;
        LoadingBar.Visibility = busy && IsOverview ? Visibility.Visible : Visibility.Collapsed;
    }

    private void ShowConnectionError(string message)
    {
        ConnectionError.Message = message;
        ConnectionError.IsOpen = true;
        SetupPanel.IsExpanded = true;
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
