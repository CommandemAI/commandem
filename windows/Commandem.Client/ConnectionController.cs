using Commandem.Contract;

namespace Commandem.Windows.Client;

// A factory-provided lease owns clients for exactly one protected connection.
// The shell detaches these clients before the controller disposes their lifetime.
public sealed class ConnectionLease(ICommandemP2Api workspace, IDeviceManagementApi devices, IDisposable lifetime) : IDisposable
{
    public ICommandemP2Api Workspace { get; } = workspace ?? throw new ArgumentNullException(nameof(workspace));
    public IDeviceManagementApi Devices { get; } = devices ?? throw new ArgumentNullException(nameof(devices));
    private IDisposable? owner = lifetime ?? throw new ArgumentNullException(nameof(lifetime));
    public void Dispose() => Interlocked.Exchange(ref owner, null)?.Dispose();
    public override string ToString() => "Owned connection clients (credentials protected)";
}

// Public UI state contains no code, bearer, Connection or PairingResult.
public sealed record ConnectionSnapshot
{
    public long Revision { get; init; }
    public long Epoch { get; init; }
    public bool IsConnected { get; init; }
    public bool IsBusy { get; init; }
    public string? Operation { get; init; }
    public string? ServerAddress { get; init; }
    public string? DeviceName { get; init; }
    public string? Scope { get; init; }
    public bool AllowDispatch { get; init; }
    public HealthResponse? Health { get; init; }
    public PairDevicesResponse? Devices { get; init; }
    public string? Notice { get; init; }
    public string? Error { get; init; }
    public bool RemoteRevocationConfirmed { get; init; }
    public bool LocalCleanupPending { get; init; }
    public bool PersistenceUncertain { get; init; }
    public bool CertificatePinned { get; init; }
    public override string ToString() => "Connection status (credentials protected)";
}

// All connection-changing commands must use this owner, including manual setup.
// deliver executes its callback on the connection/UI thread. It may queue delivery;
// the callback rechecks identity there before synchronous persistence or cleanup.
public sealed class ConnectionController : IDisposable
{
    private readonly object sync = new();
    private readonly IConnectionPersistence store;
    private readonly Func<Connection, ConnectionLease> createClients;
    private readonly Action<ConnectionLease?> useClients;
    private readonly Func<Action, Task> deliver;
    private ConnectionSnapshot snapshot = new();
    private Connection? connection;
    private ConnectionLease? clients;
    private Attempt? current;
    private string? actionNotice, actionError;
    private long nextAttempt;
    private bool disposed;

    private sealed class Attempt(long id, long epoch, Connection? expected, ConnectionLease? clients, string operation, CancellationToken cancellation) : IDisposable
    {
        public long Id { get; } = id;
        public long Epoch { get; } = epoch;
        public Connection? Expected { get; } = expected;
        public ConnectionLease? Clients { get; } = clients;
        public string Operation { get; } = operation;
        public CancellationTokenSource Cancellation { get; } = CancellationTokenSource.CreateLinkedTokenSource(cancellation);
        public CancellationToken Token => Cancellation.Token;
        public void Dispose() => Cancellation.Dispose();
    }

    public ConnectionController(IConnectionPersistence store, Func<Connection, ConnectionLease> createClients,
        Action<ConnectionLease?> useClients, Func<Action, Task>? deliver = null)
    {
        this.store = store ?? throw new ArgumentNullException(nameof(store));
        this.createClients = createClients ?? throw new ArgumentNullException(nameof(createClients));
        this.useClients = useClients ?? throw new ArgumentNullException(nameof(useClients));
        this.deliver = deliver ?? (action => { action(); return Task.CompletedTask; });
    }

    public ConnectionSnapshot Snapshot { get { lock (sync) return snapshot; } }
    public event Action<ConnectionSnapshot>? Changed;
    private void Set(ConnectionSnapshot next) => snapshot = next with { Revision = snapshot.Revision + 1 };
    private void Publish() => Changed?.Invoke(Snapshot);

    private Attempt Begin(string operation, CancellationToken cancellation, bool requireConnection = false)
    {
        cancellation.ThrowIfCancellationRequested();
        Attempt attempt;
        lock (sync)
        {
            ObjectDisposedException.ThrowIf(disposed, this);
            if (current is not null) throw new InvalidOperationException("Wait for the current connection request, or cancel it first.");
            if (requireConnection && (connection is null || clients is null)) throw new InvalidOperationException("Connect this device before requesting its server settings.");
            if (operation != "refresh") { actionNotice = null; actionError = null; }
            attempt = current = new(++nextAttempt, snapshot.Epoch, connection, clients, operation, cancellation);
            Set(snapshot with { IsBusy = true, Operation = operation, Error = actionError, Notice = actionNotice });
        }
        Publish();
        return attempt;
    }

    private bool Owns(Attempt attempt) => !disposed && ReferenceEquals(current, attempt) &&
        snapshot.Epoch == attempt.Epoch && ReferenceEquals(connection, attempt.Expected) && ReferenceEquals(clients, attempt.Clients);
    private bool CommitAllowed(Attempt attempt) => Owns(attempt) && !attempt.Cancellation.IsCancellationRequested;
    // Refreshes may replace transient read errors, but cannot erase an explicit
    // failed/canceled action's outcome. A fresh action resets that provenance.
    private void RetainActionOutcome(Attempt attempt, bool canceled = false)
    {
        if (attempt.Operation == "refresh") return;
        actionError = snapshot.Error;
        actionNotice = canceled || actionError is not null ? snapshot.Notice : null;
    }
    private void End(Attempt attempt, bool canceled = false)
    {
        if (!ReferenceEquals(current, attempt)) return;
        RetainActionOutcome(attempt, canceled);
        current = null;
        Set(snapshot with { IsBusy = false, Operation = null });
    }
    private void Canceled(Attempt attempt)
    {
        if (!Owns(attempt)) return;
        Set(snapshot with { Notice = "Canceled locally. The server outcome is not confirmed." });
        End(attempt, canceled: true);
    }

    // UI effects and storage are synchronous inside this rechecked boundary.
    // No queued stale completion can save or delete a replacement credential.
    private async Task Deliver(Attempt attempt, Action action)
    {
        try
        {
            await deliver(() =>
            {
                lock (sync)
                {
                    if (!Owns(attempt)) return;
                    if (!CommitAllowed(attempt)) Canceled(attempt);
                    else action();
                }
                Publish();
            });
        }
        catch
        {
            lock (sync)
            {
                if (!Owns(attempt)) return;
                Set(snapshot with { Error = FailureMessage(attempt, "The connection update could not be delivered. No new connection was activated.") });
                End(attempt);
            }
            Publish();
        }
    }

    private string FailureMessage(Attempt attempt, string reason) =>
        attempt.Operation == "refresh" && actionError is not null ? actionError + " " + reason : reason;

    private async Task Fail(Attempt attempt, string reason)
    {
        await Deliver(attempt, () =>
        {
            Set(snapshot with { Error = FailureMessage(attempt, reason) }); End(attempt);
        });
    }

    private void Retire()
    {
        var previous = clients;
        clients = null;
        connection = null;
        Set(snapshot with { Epoch = snapshot.Epoch + 1, IsConnected = false, Health = null, Devices = null, Scope = null, AllowDispatch = false, CertificatePinned = false });
        try { useClients(null); }
        finally { previous?.Dispose(); }
    }

    private void Install(Attempt attempt, Connection candidate, string? name, string? scope, bool allowDispatch, bool save)
    {
        bool attemptedSave = false, saved = !save;
        try
        {
            Retire();
            if (save) { attemptedSave = true; store.Save(candidate); saved = true; }
            var next = createClients(candidate) ?? throw new InvalidOperationException("Connection factory returned no owned clients.");
            clients = next;
            connection = candidate;
            useClients(next);
            Set(snapshot with
            {
                IsConnected = true, ServerAddress = candidate.Server.AbsoluteUri, DeviceName = name, Scope = scope,
                CertificatePinned = candidate.Pin is not null,
                AllowDispatch = allowDispatch, Health = null, Devices = null, RemoteRevocationConfirmed = false,
                LocalCleanupPending = false, PersistenceUncertain = false, Error = null,
                Notice = save ? "Connection saved securely." : "Saved connection loaded."
            });
        }
        catch
        {
            if (clients is not null)
            {
                try { Retire(); } catch { /* Remain disconnected; no credential or raw exception enters state. */ }
            }
            bool uncertain = attemptedSave && !saved;
            Set(snapshot with
            {
                IsConnected = false, Health = null, Devices = null, Scope = null, AllowDispatch = false,
                PersistenceUncertain = uncertain, LocalCleanupPending = uncertain,
                Error = uncertain
                    ? "Local saving did not complete. A protected credential may have changed; this app is disconnected."
                    : saved ? "The protected connection is saved, but its clients could not be started. This app is disconnected."
                    : "The old clients could not be retired safely. No new connection was saved.",
                Notice = attempt.Operation == "pair" ? "The server issued a device credential. Local activation was not completed." : null
            });
        }
        finally { End(attempt); }
    }

    public async Task LoadAsync(CancellationToken cancellation = default)
    {
        using var attempt = Begin("load", cancellation);
        await Deliver(attempt, () =>
        {
            try
            {
                var saved = store.Load();
                if (saved is null) { Set(snapshot with { Notice = "No saved connection is available." }); End(attempt); }
                else Install(attempt, saved, null, null, false, false);
            }
            catch { Set(snapshot with { Error = "The saved connection could not be read securely. Reconnect or remove the local configuration." }); End(attempt); }
        });
    }

    public async Task PairAsync(IPairingApi pairing, string server, string code, string deviceName, bool allowHttp = false,
        CancellationToken cancellation = default, CertificatePin? pin = null)
    {
        ArgumentNullException.ThrowIfNull(pairing);
        using var attempt = Begin("pair", cancellation);
        PairingResult result;
        try { result = await pairing.PairAsync(server, code, deviceName, allowHttp, pin, attempt.Token).ConfigureAwait(false); }
        catch { await Fail(attempt, "Pairing was not confirmed. No new connection was activated; a server outcome may still be unknown."); return; }
        await Deliver(attempt, () => Install(attempt, result.Connection, result.DeviceName, result.Scope, result.AllowDispatch, true));
    }

    public async Task SaveAsync(Connection value, CancellationToken cancellation = default)
    {
        ArgumentNullException.ThrowIfNull(value);
        using var attempt = Begin("connect", cancellation);
        await Deliver(attempt, () => Install(attempt, value, null, null, false, true));
    }

    public async Task ForgetAsync(CancellationToken cancellation = default)
    {
        using var attempt = Begin("forget", cancellation);
        await Deliver(attempt, () =>
        {
            string? warning = null;
            try { store.Forget(); }
            catch (SettingsResetException) { warning = "Local settings were reset. An unidentified protected credential remains in Windows Credential Locker."; }
            catch
            {
                Set(snapshot with { LocalCleanupPending = true, Error = "Local credential removal is unresolved. Retry local removal; no successful deletion is claimed." });
                End(attempt); return;
            }
            try { Retire(); }
            catch { warning = "Local settings were removed, but client retirement is unresolved."; }
            Set(snapshot with { ServerAddress = null, DeviceName = null, LocalCleanupPending = warning is not null, PersistenceUncertain = false, Notice = "Disconnected locally.", Error = warning });
            End(attempt);
        });
    }

    public async Task RevokeAsync(CancellationToken cancellation = default)
    {
        using var attempt = Begin("revoke", cancellation, true);
        try { await attempt.Clients!.Devices.RevokeCurrentAsync(attempt.Token).ConfigureAwait(false); }
        catch (ApiException error) when (error.Status == System.Net.HttpStatusCode.BadRequest)
        {
            await Fail(attempt, "The server did not revoke this token. Static server tokens must be removed locally or revoked on the Mac.");
            return;
        }
        catch { await Fail(attempt, "Server revocation was not confirmed. No successful unpairing is claimed."); return; }
        await CompleteConfirmedRevocation(attempt);
    }

    // A delivered acknowledgement is a server fact even if local cancellation
    // won while its UI callback was queued. It belongs to this exact connection,
    // not to a canceled attempt. A different connection/epoch remains untouched.
    private bool SameRevokedConnection(Attempt attempt) => !disposed && snapshot.Epoch == attempt.Epoch &&
        ReferenceEquals(connection, attempt.Expected) && ReferenceEquals(clients, attempt.Clients);
    private async Task CompleteConfirmedRevocation(Attempt attempt)
    {
        Attempt? invalidated = null;
        try
        {
            await deliver(() =>
            {
                lock (sync)
                {
                    if (!SameRevokedConnection(attempt)) return;
                    invalidated = current; current = null;
                    string? warning = null;
                    try { Retire(); }
                    catch { warning = "Server access was revoked; retiring the old clients is unresolved."; }
                    Set(snapshot with { IsBusy = false, Operation = null, RemoteRevocationConfirmed = true,
                        LocalCleanupPending = true, ServerAddress = null, DeviceName = null });
                    // No await between identity validation and exact-current
                    // local cleanup; every store-changing path uses this owner.
                    try { store.Forget(); Set(snapshot with { LocalCleanupPending = false, PersistenceUncertain = false }); }
                    catch (SettingsResetException) { warning = "Server access was revoked. Local settings were reset, but an unidentified protected credential remains."; }
                    catch { warning = "Server access was revoked. Local credential removal is unresolved; retry local removal only."; }
                    Set(snapshot with { Notice = "This device's server access was revoked.", Error = warning });
                }
                Publish();
            });
        }
        catch
        {
            ConnectionLease? revoked = null;
            lock (sync)
            {
                if (!SameRevokedConnection(attempt)) return;
                invalidated = current; current = null;
                revoked = clients; clients = null; connection = null;
                Set(snapshot with { Epoch = snapshot.Epoch + 1, IsConnected = false, IsBusy = false, Operation = null,
                    Health = null, Devices = null, Scope = null, AllowDispatch = false, CertificatePinned = false, RemoteRevocationConfirmed = true,
                    LocalCleanupPending = true, Error = "Server access was revoked. UI retirement and local credential removal remain unresolved." });
            }
            try { revoked?.Dispose(); } catch { }
            Publish();
        }
        finally
        {
            if (invalidated is not null && !ReferenceEquals(invalidated, attempt))
                try { invalidated.Cancellation.Cancel(); } catch (ObjectDisposedException) { }
        }
    }

    public async Task RefreshDevicesAsync(CancellationToken cancellation = default)
    {
        lock (sync) if (disposed || current is not null || clients is null) return;
        using var attempt = Begin("refresh", cancellation, true);
        try
        {
            var health = attempt.Clients!.Devices.GetHealthAsync(attempt.Token);
            var devices = attempt.Clients.Devices.GetDevicesAsync(attempt.Token);
            await Task.WhenAll(health, devices).ConfigureAwait(false);
            await Deliver(attempt, () =>
            {
                Set(snapshot with { Health = health.Result, Devices = devices.Result, Scope = health.Result.DeviceScope,
                    AllowDispatch = health.Result.AllowDispatch, Error = actionError,
                    Notice = actionNotice ?? "Device permissions and paired devices refreshed." });
                End(attempt);
            });
        }
        catch { await Fail(attempt, "Device settings could not be refreshed. Previously displayed data may be stale."); }
    }

    // Call on the connection/UI context. Cancellation is local; a completed
    // server operation cannot be rolled back or reported as remotely stopped.
    public void CancelPending()
    {
        Attempt? previous;
        lock (sync)
        {
            if (disposed || current is null) return;
            previous = current; current = null;
            Set(snapshot with { IsBusy = false, Operation = null, Notice = "Canceled locally. The server outcome is not confirmed." });
            RetainActionOutcome(previous, canceled: true);
        }
        try { previous.Cancellation.Cancel(); } catch (ObjectDisposedException) { }
        Publish();
    }

    public void Dispose()
    {
        Attempt? previous;
        lock (sync)
        {
            if (disposed) return;
            disposed = true;
            previous = current; current = null;
            Changed = null;
            try { Retire(); } catch { /* No active authority is retained. */ }
            Set(snapshot with { IsBusy = false, Operation = null });
        }
        try { previous?.Cancellation.Cancel(); } catch (ObjectDisposedException) { }
        GC.SuppressFinalize(this);
    }
}
