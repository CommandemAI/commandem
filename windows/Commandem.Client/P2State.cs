using System.Net;
using Commandem.Contract;

namespace Commandem.Windows.Client;

// Presentation state only. Payloads remain the generated contract records.
// Changed runs on the completing thread. A UI dispatches snapshots and drops
// revisions older than the last rendered revision for this controller instance.
public sealed record P2Snapshot<T>(long Revision, long Generation, T Value);

public abstract class P2Controller<T> : IDisposable where T : class
{
    protected readonly object Sync = new();
    private P2Snapshot<T> snapshot;
    private CancellationTokenSource lifetime = new();
    private bool disposed;
    protected ICommandemP2Api? Api;

    protected P2Controller(ICommandemP2Api? api, T initial)
    {
        Api = api;
        snapshot = new(0, 0, initial);
    }

    public P2Snapshot<T> Snapshot { get { lock (Sync) return snapshot; } }
    public event Action<P2Snapshot<T>>? Changed;

    protected readonly record struct RequestScope(ICommandemP2Api? Api, long Generation, CancellationToken Token);
    protected RequestScope Capture()
    {
        lock (Sync)
        {
            ObjectDisposedException.ThrowIf(disposed, this);
            return new(Api, snapshot.Generation, lifetime.Token);
        }
    }

    protected RequestScope Reset(T value, ICommandemP2Api? api = null, bool replaceConnection = false)
    {
        CancellationTokenSource previous;
        P2Snapshot<T> next;
        RequestScope scope;
        lock (Sync)
        {
            ObjectDisposedException.ThrowIf(disposed, this);
            previous = lifetime;
            lifetime = new();
            if (replaceConnection) Api = api;
            next = snapshot = new(snapshot.Revision + 1, snapshot.Generation + 1, value);
            scope = new(Api, next.Generation, lifetime.Token);
        }
        previous.Cancel();
        previous.Dispose();
        Changed?.Invoke(next);
        return scope;
    }

    protected void Update(long generation, Func<T, T> change)
    {
        P2Snapshot<T> next;
        lock (Sync)
        {
            if (disposed || snapshot.Generation != generation) return;
            next = snapshot = new(snapshot.Revision + 1, generation, change(snapshot.Value));
        }
        Changed?.Invoke(next);
    }

    protected static CancellationTokenSource Link(RequestScope scope, CancellationToken cancellation) =>
        CancellationTokenSource.CreateLinkedTokenSource(scope.Token, cancellation);

    protected static string Describe(Exception error) => error switch
    {
        ApiException server when server.Status == HttpStatusCode.Forbidden => server.Message,
        ApiException server => server.Message,
        InvalidDataException invalid => invalid.Message,
        MutationAccessDeniedException denied => denied.Message,
        OperationCanceledException => "Stopped receiving this request. Its server outcome is not confirmed.",
        _ => "The request could not be completed. Refresh to check the server state."
    };

    // A previously allowed probe cannot outlive a later authentication/scope
    // refusal. This invalidates local UI authority without inventing a 403.
    protected static MutationAccess AccessAfterError(MutationAccess current, Exception error) =>
        error is MutationAccessDeniedException or ApiException { Status: HttpStatusCode.Forbidden or HttpStatusCode.Unauthorized }
            ? new(false, Describe(error))
            : current;

    protected static async Task<MutationAccess> ReadAccessAsync(ICommandemP2Api api, CancellationToken cancellation)
    {
        try { return await api.GetMutationAccessAsync(cancellation).ConfigureAwait(false); }
        catch (OperationCanceledException) when (cancellation.IsCancellationRequested) { throw; }
        catch (Exception error) { return new(false, Describe(error)); }
    }

    public virtual void Dispose()
    {
        CancellationTokenSource previous;
        lock (Sync)
        {
            if (disposed) return;
            disposed = true;
            previous = lifetime;
            Changed = null;
            Api = null;
        }
        previous.Cancel();
        previous.Dispose();
        GC.SuppressFinalize(this);
    }
}

public sealed record ChatState
{
    public string Project { get; init; } = "";
    public string Provider { get; init; } = "claude";
    public string SessionProject { get; init; } = "";
    public string SessionId { get; init; } = "";
    public IReadOnlyList<ChatSession> Sessions { get; init; } = [];
    public IReadOnlyList<ChatMessage> Messages { get; init; } = [];
    public bool IsLoadingSessions { get; init; }
    public bool IsLoadingTranscript { get; init; }
    public bool HasMore { get; init; }
    public int? NextBefore { get; init; }
    public string Draft { get; init; } = "";
    public string? AttemptKey { get; init; }
    public string AssistantText { get; init; } = "";
    public IReadOnlyList<ChatDetail> AssistantDetails { get; init; } = [];
    public bool IsSending { get; init; }
    public bool CanRetry { get; init; }
    public bool Completed { get; init; }
    // Every `confirm` the running turn is still waiting on, oldest first. The
    // agent can ask about several tool calls before any is answered.
    public IReadOnlyList<ChatEvent> PendingConfirmations { get; init; } = [];
    public ChatEvent? Confirmation => PendingConfirmations.Count == 0 ? null : PendingConfirmations[0];
    // The confirm_id whose decision is in flight; one decision at a time.
    public string? DecidingConfirmId { get; init; }
    public string? Error { get; init; }
    public string? SessionError { get; init; }
    public string? Notice { get; init; }
    public MutationAccess Access { get; init; } = MutationAccess.Unknown;
    public bool CanLoadOlder => HasMore && NextBefore is not null && !IsLoadingTranscript && !IsSending;
    public bool CanSend => Access.CanMutate && !IsSending && !IsLoadingTranscript &&
        !string.IsNullOrWhiteSpace(Project) && !string.IsNullOrWhiteSpace(Draft);
}

public sealed record ApprovalsState
{
    public IReadOnlyList<Approval> Items { get; init; } = [];
    public IReadOnlyList<string> PendingIds { get; init; } = [];
    public bool IsLoading { get; init; }
    public string? Error { get; init; }
    public MutationAccess Access { get; init; } = MutationAccess.Unknown;
}

public sealed record RoadmapState
{
    public RoadmapResponse? Roadmap { get; init; }
    public bool IsLoading { get; init; }
    public bool IsStale { get; init; }
    public string? Error { get; init; }
}
