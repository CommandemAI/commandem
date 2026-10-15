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
}

public sealed class CommandemApi(HttpClient http, Connection connection, TimeSpan? timeout = null, TimeSpan? chatTimeout = null) : ICommandemP2Api
{
    private readonly CommandemTransport transport = new(http, connection, timeout, chatTimeout);
    private static readonly Dictionary<string, Action<JsonElement>> Envelopes = new(StringComparer.Ordinal)
    {
        ["status"] = RequiredEnvelopeMembers("Commandem.Client.Schema.status.v1.json"),
        ["inbox"] = RequiredEnvelopeMembers("Commandem.Client.Schema.inbox.v1.json"),
        ["queue"] = RequiredEnvelopeMembers("Commandem.Client.Schema.queue.v1.json"),
        ["project"] = RequiredEnvelopeMembers("Commandem.Client.Schema.project.v1.json"),
        ["chat_sessions"] = RequiredEnvelopeMembers("Commandem.Client.Schema.chat_sessions.v1.json"),
        ["chat_session_messages"] = RequiredEnvelopeMembers("Commandem.Client.Schema.chat_session_messages.v1.json"),
        ["chat_options"] = RequiredEnvelopeMembers("Commandem.Client.Schema.chat_options.v1.json"),
        ["approvals"] = RequiredEnvelopeMembers("Commandem.Client.Schema.approvals.v1.json"),
        ["roadmap"] = RequiredEnvelopeMembers("Commandem.Client.Schema.roadmap.v1.json")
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
        if (request.Approve == true || request.Steering == true) throw new ArgumentException("Interactive approval and steering are not available in this client.");
        await RequireMutationAccess(cancellation);
        await foreach (var value in transport.PostChatAsync(request, cancellation)) yield return value;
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

    // Generated DTO defaults cannot distinguish a missing required member from
    // its legitimate zero value. Read the canonical schema's root required list
    // rather than maintaining another list. This is an envelope presence check;
    // generated decoding still owns wire types, and legal nulls/unknown fields
    // remain supported. It does not claim recursive JSON Schema validation.
    private static Action<JsonElement> RequiredEnvelopeMembers(string resourceName)
    {
        using var stream = typeof(CommandemApi).Assembly.GetManifestResourceStream(resourceName)
            ?? throw new InvalidDataException("The Windows client API contract schema is unavailable.");
        using var schema = JsonDocument.Parse(stream);
        if (schema.RootElement.ValueKind != JsonValueKind.Object ||
            !schema.RootElement.TryGetProperty("required", out var required) ||
            required.ValueKind != JsonValueKind.Array || required.GetArrayLength() == 0)
            throw new InvalidDataException("The Windows client API contract schema has no required envelope members.");

        var names = new List<string>();
        foreach (var member in required.EnumerateArray())
        {
            if (member.ValueKind != JsonValueKind.String || string.IsNullOrWhiteSpace(member.GetString()))
                throw new InvalidDataException("The Windows client API contract schema has an invalid required member.");
            names.Add(member.GetString()!);
        }
        // Copy only names out of the owned document. No JsonElement from a
        // disposed schema document escapes into the validator callback.
        string[] requiredNames = names.ToArray();
        return payload =>
        {
            foreach (string name in requiredNames)
                if (!payload.TryGetProperty(name, out _))
                    throw new InvalidDataException("The server response is missing required API member '" + name + "'.");
        };
    }
}
