using System.Runtime.CompilerServices;
using System.Text.Json;
using Commandem.Contract;

namespace Commandem.Windows.Client;

public interface ICommandemApi
{
    Task<StatusResponse> GetStatusAsync(CancellationToken cancellation = default);
    Task<InboxResponse> GetInboxAsync(CancellationToken cancellation = default);
}

// Presentation state derived from a fresh health response, not a wire payload
// or a fabricated HTTP403 receipt. Unknown grants no mutation authority.
public sealed record MutationAccess(bool CanMutate, string? Reason)
{
    public static MutationAccess Unknown { get; } = new(false, "Device permissions have not been checked.");
}

public sealed class MutationAccessDeniedException(string reason) : InvalidOperationException(reason);

public interface ICommandemP2Api : ICommandemApi
{
    Task<MutationAccess> GetMutationAccessAsync(CancellationToken cancellation = default);
    Task<QueueResponse> GetQueueAsync(int limit = 40, CancellationToken cancellation = default);
    Task<ProjectDetail> GetProjectAsync(string name, CancellationToken cancellation = default);
    Task<SessionsResponse> GetSessionsAsync(string project, string provider = "claude", CancellationToken cancellation = default);
    Task<SessionMessagesResponse> GetSessionMessagesAsync(string project, string id, string provider = "claude", int? before = null, int? limit = null, CancellationToken cancellation = default);
    Task<ChatOptionsResponse> GetChatOptionsAsync(string? project = null, CancellationToken cancellation = default);
    IAsyncEnumerable<ChatEvent> SendChatTurnAsync(ChatTurnRequest request, CancellationToken cancellation = default);
    Task<ApprovalsResponse> GetApprovalsAsync(CancellationToken cancellation = default);
    Task<ApprovalDecisionResponse> DecideApprovalAsync(ApprovalDecisionRequest request, CancellationToken cancellation = default);
    Task<RoadmapResponse> GetRoadmapAsync(CancellationToken cancellation = default);
    Task<DispatchResponse> KillRunAsync(string runId, CancellationToken cancellation = default);
    Task<DispatchResponse> EnqueueAsync(string project, string task, CancellationToken cancellation = default);

    // Answers one `confirm` event of a running turn that was sent with
    // Approve. There is deliberately no scope or pattern parameter: a paired
    // device decides one request, once. An API without a decision channel refuses.
    Task DecideChatConfirmationAsync(string turnKey, string confirmId, string decision, CancellationToken cancellation = default) =>
        throw new NotSupportedException("This connection cannot answer an approval inside a chat turn.");
}

// The body of POST api/chat/decision. The server has no generated record for
// it, so the three fields this client is allowed to send are fixed here. The
// server also accepts scope and pattern (a remembered decision); they are
// absent by construction.
internal sealed record ChatDecisionRequest(
    [property: System.Text.Json.Serialization.JsonPropertyName("key")] string Key,
    [property: System.Text.Json.Serialization.JsonPropertyName("confirm_id")] string ConfirmId,
    [property: System.Text.Json.Serialization.JsonPropertyName("decision")] string Decision);

internal sealed record ChatDecisionReceipt(
    [property: System.Text.Json.Serialization.JsonPropertyName("ok")] bool Ok);

public sealed class CommandemApi(HttpClient http, Connection connection, TimeSpan? timeout = null, TimeSpan? chatTimeout = null) : ICommandemP2Api
{
    private readonly CommandemTransport transport = new(http, connection, timeout, chatTimeout);
    private static readonly Dictionary<string, Action<JsonElement>> Envelopes = new(StringComparer.Ordinal)
    {
        ["status"] = ContractEnvelope.RequiredMembers("Commandem.Client.Schema.status.v1.json"),
        ["inbox"] = ContractEnvelope.RequiredMembers("Commandem.Client.Schema.inbox.v1.json"),
        ["queue"] = ContractEnvelope.RequiredMembers("Commandem.Client.Schema.queue.v1.json"),
        ["project"] = ContractEnvelope.RequiredMembers("Commandem.Client.Schema.project.v1.json"),
        ["chat_sessions"] = ContractEnvelope.RequiredMembers("Commandem.Client.Schema.chat_sessions.v1.json"),
        ["chat_session_messages"] = ContractEnvelope.RequiredMembers("Commandem.Client.Schema.chat_session_messages.v1.json"),
        ["chat_options"] = ContractEnvelope.RequiredMembers("Commandem.Client.Schema.chat_options.v1.json"),
        ["approvals"] = ContractEnvelope.RequiredMembers("Commandem.Client.Schema.approvals.v1.json"),
        ["roadmap"] = ContractEnvelope.RequiredMembers("Commandem.Client.Schema.roadmap.v1.json")
    };

    public Task<StatusResponse> GetStatusAsync(CancellationToken cancellation = default) =>
        Get<StatusResponse>("api/status", "status", cancellation);
    public Task<InboxResponse> GetInboxAsync(CancellationToken cancellation = default) =>
        Get<InboxResponse>("api/inbox", "inbox", cancellation);
    public Task<QueueResponse> GetQueueAsync(int limit = 40, CancellationToken cancellation = default) =>
        Get<QueueResponse>(Query("api/queue", ("limit", Math.Clamp(limit, 1, 500).ToString(System.Globalization.CultureInfo.InvariantCulture))), "queue", cancellation);
    public Task<ProjectDetail> GetProjectAsync(string name, CancellationToken cancellation = default) =>
        Get<ProjectDetail>(Query("api/project", ("name", Required(name, "project"))), "project", cancellation);
    public Task<SessionsResponse> GetSessionsAsync(string project, string provider = "claude", CancellationToken cancellation = default) =>
        Get<SessionsResponse>(Query("api/sessions", ("project", Required(project, "project")), ("provider", Required(provider, "provider"))), "chat_sessions", cancellation);
    public Task<SessionMessagesResponse> GetSessionMessagesAsync(string project, string id, string provider = "claude", int? before = null, int? limit = null, CancellationToken cancellation = default)
    {
        if (before < 0 || limit <= 0) throw new ArgumentOutOfRangeException(nameof(before), "Page cursors must be nonnegative and limits positive.");
        return Get<SessionMessagesResponse>(Query("api/session", ("project", Required(project, "project")), ("id", Required(id, "session id")), ("provider", Required(provider, "provider")),
            ("before", before?.ToString(System.Globalization.CultureInfo.InvariantCulture)), ("limit", limit?.ToString(System.Globalization.CultureInfo.InvariantCulture))), "chat_session_messages", cancellation);
    }
    public Task<ChatOptionsResponse> GetChatOptionsAsync(string? project = null, CancellationToken cancellation = default) =>
        Get<ChatOptionsResponse>(Query("api/chat/options", ("project", string.IsNullOrWhiteSpace(project) ? null : project)), "chat_options", cancellation);
    public Task<ApprovalsResponse> GetApprovalsAsync(CancellationToken cancellation = default) =>
        Get<ApprovalsResponse>("api/approvals", "approvals", cancellation);
    public Task<RoadmapResponse> GetRoadmapAsync(CancellationToken cancellation = default) =>
        Get<RoadmapResponse>("api/roadmap", "roadmap", cancellation);

    public async Task<MutationAccess> GetMutationAccessAsync(CancellationToken cancellation = default)
    {
        HealthResponse health;
        try { health = await transport.GetAsync<HealthResponse>("api/health", cancellation); }
        catch (InvalidDataException) { return new(false, "The server's device permissions could not be verified. No action was sent."); }
        if (health.DeviceScope == "read") return new(false, "Server metadata identifies this device as read-only. Re-pair with dispatch scope to send actions.");
        if (health.DeviceScope != "dispatch") return new(false, "The server has not confirmed this device's dispatch scope. No action was sent.");
        if (!health.Ok || !health.AllowDispatch) return new(false, "Server metadata does not enable dispatch for this connection. No action was sent.");
        return new(true, null);
    }

    public Task<DispatchResponse> KillRunAsync(string runId, CancellationToken cancellation = default) =>
        Dispatch(new DispatchRequest { Action = "kill", Flags = new() { ["run"] = Required(runId, "run id") } }, cancellation);
    public Task<DispatchResponse> EnqueueAsync(string project, string task, CancellationToken cancellation = default) =>
        Dispatch(new DispatchRequest { Action = "enqueue", Project = Required(project, "project"), Flags = new() { ["task"] = Required(task, "task") } }, cancellation);
    private async Task<DispatchResponse> Dispatch(DispatchRequest request, CancellationToken cancellation)
    {
        await RequireMutationAccess(cancellation);
        var result = await transport.PostAsync<DispatchRequest, DispatchResponse>("api/dispatch", request, cancellation);
        if (!result.Ok) throw new InvalidDataException(string.IsNullOrWhiteSpace(result.Error) ? "The server did not confirm this action." : SafeReason(result.Error));
        return result;
    }
    public async Task<ApprovalDecisionResponse> DecideApprovalAsync(ApprovalDecisionRequest request, CancellationToken cancellation = default)
    {
        Required(request.Id, "approval id");
        if (request.Decision is not ("allow" or "deny")) throw new ArgumentException("Choose allow or deny.");
        if (request.Scope is not (null or "" or "session" or "project" or "global") || (!string.IsNullOrEmpty(request.Scope) && request.Decision != "allow"))
            throw new ArgumentException("A remembered scope requires an allow decision.");
        await RequireMutationAccess(cancellation);
        var result = await transport.PostAsync<ApprovalDecisionRequest, ApprovalDecisionResponse>("api/approvals/decision", request, cancellation);
        if (!result.Ok || string.IsNullOrWhiteSpace(result.Id) || string.IsNullOrWhiteSpace(result.Decision) || result.Id != request.Id || result.Decision != request.Decision)
            throw new InvalidDataException("The server did not confirm the requested approval decision.");
        return result;
    }
    public async IAsyncEnumerable<ChatEvent> SendChatTurnAsync(ChatTurnRequest request, [EnumeratorCancellation] CancellationToken cancellation = default)
    {
        Required(request.Project, "project"); Required(request.Message, "message"); Required(request.IdempotencyKey, "idempotency key");
        // Approve opens the in-turn decision channel, keyed by the idempotency
        // key required above. Steering (mid-turn corrections) is still not built.
        if (request.Steering == true) throw new ArgumentException("Steering is not available in this client.");
        await RequireMutationAccess(cancellation);
        await foreach (var value in transport.PostChatAsync(request, cancellation)) yield return value;
    }
    public async Task DecideChatConfirmationAsync(string turnKey, string confirmId, string decision, CancellationToken cancellation = default)
    {
        Required(turnKey, "turn key"); Required(confirmId, "confirmation id");
        if (decision is not ("allow" or "deny")) throw new ArgumentException("Choose allow or deny.");
        await RequireMutationAccess(cancellation);
        var result = await transport.PostAsync<ChatDecisionRequest, ChatDecisionReceipt>("api/chat/decision",
            new(turnKey, confirmId, decision), cancellation);
        if (!result.Ok) throw new InvalidDataException("The server did not confirm this decision.");
    }
    private async Task RequireMutationAccess(CancellationToken cancellation)
    {
        var access = await GetMutationAccessAsync(cancellation);
        if (!access.CanMutate) throw new MutationAccessDeniedException(access.Reason ?? MutationAccess.Unknown.Reason!);
    }
    private string SafeReason(string reason)
    {
        reason = reason.Replace(connection.Token, "[redacted]", StringComparison.Ordinal);
        return reason.Length > 2048 ? reason[..2048] : reason;
    }
    private Task<T> Get<T>(string route, string schema, CancellationToken cancellation) => transport.GetAsync<T>(route, cancellation, Envelopes[schema]);
    private static string Required(string value, string label) => !string.IsNullOrWhiteSpace(value) ? value : throw new ArgumentException("Supply a nonblank " + label + ".");
    private static string Query(string path, params (string Key, string? Value)[] fields)
    {
        string query = string.Join("&", fields.Where(f => f.Value is not null).Select(f => f.Key + "=" + Uri.EscapeDataString(f.Value!)));
        return query.Length == 0 ? path : path + "?" + query;
    }

}
