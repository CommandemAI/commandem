using System.Net;
using System.Net.Http;
using Commandem.Windows.Client;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;

namespace Commandem.Windows;

public sealed partial class MainWindow : Window
{
    private readonly ConnectionStore store;
    private HttpClient? http;
    private ICommandemApi? api;
    private Connection? connection;
    private CancellationTokenSource? refresh;
    private bool closed;
    private bool statusLoaded;
    private bool inboxLoaded;
    private string snapshotDescription = "No status snapshot loaded.";
    private string inboxDescription = "No inbox loaded.";

    public MainWindow()
    {
        InitializeComponent();
        ReadOnlyMessage.Text = "Inbox is read-only. Chat and actions require this device's verified dispatch permission.";
        store = new ConnectionStore(Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
            "Commandem", "connection.json"), new Locker());
        Closed += (_, _) =>
        {
            closed = true;
            refresh?.Cancel();
            WorkspaceView.Dispose();
            http?.Dispose();
            TokenBox.Password = "";
        };
        // Root.Loaded runs after XAML is attached; a connection failure leaves setup usable.
        ((FrameworkElement)Content).Loaded += OnLoaded;
    }

    private async void OnLoaded(object sender, RoutedEventArgs args)
    {
        ((FrameworkElement)Content).Loaded -= OnLoaded;
        try
        {
            var saved = store.Load();
            if (saved is null) return;
            UseConnection(saved);
            ServerBox.Text = saved.Server.AbsoluteUri;
            HttpConsent.IsChecked = saved.AllowHttp;
            CredentialMessage.Text = "A device token is saved in Windows Credential Locker. Enter a new token to replace the connection.";
            SetupPanel.IsExpanded = false;
            await RefreshAsync();
        }
        catch
        {
            ShowConnectionError("The saved connection could not be read from Windows settings or Credential Locker. Enter a server URL and token to reconnect.");
        }
    }

    private async void SaveConnection_Click(object sender, RoutedEventArgs args)
    {
        if (refresh is not null) return;
        try
        {
            var next = new Connection(ServerBox.Text, TokenBox.Password, HttpConsent.IsChecked == true);
            store.Save(next);
            UseConnection(next);
            ClearData();
            SetupPanel.IsExpanded = false;
            ConnectionError.IsOpen = false;
            CredentialMessage.Text = "A device token is saved in Windows Credential Locker. Enter a new token to replace the connection.";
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
        await RefreshAsync();
    }

    private void UseConnection(Connection next)
    {
        http?.Dispose();
        http = new HttpClient(new HttpClientHandler { AllowAutoRedirect = false }) { Timeout = TimeSpan.FromSeconds(45) };
        connection = next;
        api = new CommandemApi(http, next);
        WorkspaceView.SetConnection((ICommandemP2Api)api);
        RefreshButton.IsEnabled = true;
        ConnectionState.Text = "Connected configuration saved. Refreshing data…";
    }

    private void ForgetConnection_Click(object sender, RoutedEventArgs args)
    {
        if (refresh is not null) return;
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
        http?.Dispose();
        http = null;
        api = null;
        WorkspaceView.SetConnection(null);
        connection = null;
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

    private async void Refresh_Click(object sender, RoutedEventArgs args) => await RefreshAsync();
    private void MainPages_SelectionChanged(object sender, SelectionChangedEventArgs args)
    {
        if (WorkspaceView is not null && !ReferenceEquals(MainPages.SelectedItem, WorkspacePage))
            WorkspaceView.CancelReceiving();
    }
    private void Cancel_Click(object sender, RoutedEventArgs args) => refresh?.Cancel();

    private async Task RefreshAsync()
    {
        if (api is null || refresh is not null || closed) return;
        using var cancellation = new CancellationTokenSource();
        refresh = cancellation;
        SetBusy(true);
        ConnectionError.IsOpen = false;
        StatusError.IsOpen = false;
        InboxError.IsOpen = false;
        ConnectionState.Text = "Loading status and inbox…";
        if (statusLoaded) SnapshotState.Text = "Refreshing — showing the previous snapshot. " + snapshotDescription;
        if (inboxLoaded) InboxState.Text = "Refreshing — showing the previous inbox. " + inboxDescription;
        try
        {
            var results = await Task.WhenAll(LoadStatusAsync(api, cancellation.Token), LoadInboxAsync(api, cancellation.Token));
            if (!closed)
                ConnectionState.Text = results.All(ok => ok)
                    ? "Connected — status and inbox refreshed."
                    : "Refresh incomplete — see the status and inbox messages below. Previous data may be stale.";
        }
        catch (OperationCanceledException)
        {
            if (!closed)
            {
                ConnectionState.Text = "Refresh canceled. Any previously loaded data may be stale.";
                if (statusLoaded) SnapshotState.Text = "May be stale after cancellation. " + snapshotDescription;
                if (inboxLoaded) InboxState.Text = "May be stale after cancellation. " + inboxDescription;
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
            if (closed) return false;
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
            var generated = Presentation.Time(status.GeneratedAt);
            snapshotDescription = "Snapshot: " + generated + ". Received: " + DateTimeOffset.Now.ToString("g") + ".";
            SnapshotState.Text = (status.Stale == true ? "Server reports a stale snapshot. " : "") + snapshotDescription;
            return true;
        }
        catch (OperationCanceledException) when (cancellation.IsCancellationRequested) { throw; }
        catch (Exception error)
        {
            if (closed) return false;
            StatusError.Message = DescribeError(error);
            StatusError.IsOpen = true;
            SnapshotState.Text = statusLoaded ? "Stale — status refresh failed. " + snapshotDescription : "No status snapshot loaded.";
            return false;
        }
    }

    private async Task<bool> LoadInboxAsync(ICommandemApi client, CancellationToken cancellation)
    {
        try
        {
            var response = await client.GetInboxAsync(cancellation);
            cancellation.ThrowIfCancellationRequested();
            if (closed) return false;
            var items = Presentation.Inbox(response);
            InboxItems.ItemsSource = items;
            InboxEmpty.Visibility = items.Count == 0 ? Visibility.Visible : Visibility.Collapsed;
            InboxEmpty.Text = "Nothing needs review in this inbox.";
            inboxLoaded = true;
            inboxDescription = items.Count + " items. Received: " + DateTimeOffset.Now.ToString("g") + ".";
            InboxState.Text = inboxDescription;
            return true;
        }
        catch (OperationCanceledException) when (cancellation.IsCancellationRequested) { throw; }
        catch (Exception error)
        {
            if (closed) return false;
            InboxError.Message = DescribeError(error);
            InboxError.IsOpen = true;
            InboxState.Text = inboxLoaded ? "Stale — inbox refresh failed. " + inboxDescription : "No inbox loaded.";
            return false;
        }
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
        SaveButton.IsEnabled = !busy;
        ForgetButton.IsEnabled = !busy;
        ServerBox.IsEnabled = !busy;
        TokenBox.IsEnabled = !busy;
        HttpConsent.IsEnabled = !busy;
        RefreshButton.IsEnabled = !busy && connection is not null;
        CancelButton.Visibility = busy ? Visibility.Visible : Visibility.Collapsed;
        LoadingBar.Visibility = busy ? Visibility.Visible : Visibility.Collapsed;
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
        SnapshotState.Text = snapshotDescription = "No status snapshot loaded.";
        InboxState.Text = inboxDescription = "No inbox loaded.";
        StatusError.IsOpen = InboxError.IsOpen = false;
    }
}
