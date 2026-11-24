using System.Net;
using System.Net.Http.Headers;
using System.Runtime.CompilerServices;
using System.Text;
using System.Text.Json;
using System.Text.Json.Serialization;
using Commandem.Contract;

namespace Commandem.Windows.Client;

public sealed class ApiException(HttpStatusCode status, string reason) : Exception(reason)
{
    public HttpStatusCode Status { get; } = status;
}

// A bearer belongs to one connection. Production disables redirects; route
// admission here additionally prevents a caller from selecting another origin.
public sealed class CommandemTransport(HttpClient http, Connection connection, TimeSpan? timeout = null, TimeSpan? chatTimeout = null)
{
    public const int MaxResponseBytes = 8 * 1024 * 1024;
    public const int MaxChatLineBytes = 256 * 1024;
    public const int MaxChatBytes = 16 * 1024 * 1024;
    private static readonly JsonSerializerOptions RequestJson = new() { DefaultIgnoreCondition = JsonIgnoreCondition.WhenWritingNull };

    public Task<T> GetAsync<T>(string route, CancellationToken cancellation = default, Action<JsonElement>? validate = null) =>
        JsonAsync<T>(HttpMethod.Get, route, null, cancellation, validate);

    // Mutation entry points are internal: the public API owns the fresh health
    // check and supplies only generated request records, never arbitrary URLs.
    internal Task<T> PostAsync<TRequest, T>(string route, TRequest payload, CancellationToken cancellation, Action<JsonElement>? validate = null) =>
        JsonAsync<T>(HttpMethod.Post, route, JsonSerializer.Serialize(payload, RequestJson), cancellation, validate);

    private async Task<T> JsonAsync<T>(HttpMethod method, string route, string? body, CancellationToken cancellation, Action<JsonElement>? validate)
    {
        ValidateRoute(method, route);
        using var deadline = CancellationTokenSource.CreateLinkedTokenSource(cancellation);
        deadline.CancelAfter(timeout ?? TimeSpan.FromSeconds(20));
        cancellation = deadline.Token;
        using var request = Request(method, route, body, "application/json");
        using var response = await http.SendAsync(request, HttpCompletionOption.ResponseHeadersRead, cancellation);
        byte[] bytes = await ReadBoundedAsync(response, cancellation);
        if (response.StatusCode != HttpStatusCode.OK) throw Error(response.StatusCode, bytes);
        try
        {
            using var document = JsonDocument.Parse(bytes);
            if (document.RootElement.ValueKind != JsonValueKind.Object)
                throw new InvalidDataException("The server response must be an API object.");
            validate?.Invoke(document.RootElement);
            return document.RootElement.Deserialize<T>() ?? throw new InvalidDataException("The server returned an empty payload.");
        }
        catch (JsonException) { throw new InvalidDataException("The server response does not match the API contract."); }
    }

    // The one fixed authority-reducing mutation, available to read devices.
    internal async Task DeleteCurrentDeviceAsync(CancellationToken cancellation)
    {
        const string route = "api/pair/current";
        ValidateRoute(HttpMethod.Delete, route);
        using var deadline = CancellationTokenSource.CreateLinkedTokenSource(cancellation);
        deadline.CancelAfter(timeout ?? TimeSpan.FromSeconds(20));
        using var request = Request(HttpMethod.Delete, route, null, "application/json");
        using var response = await http.SendAsync(request, HttpCompletionOption.ResponseHeadersRead, deadline.Token);
        byte[] bytes = await ReadBoundedAsync(response, deadline.Token);
        if (response.StatusCode != HttpStatusCode.OK) throw Error(response.StatusCode, bytes);
        try
        {
            using var document = JsonDocument.Parse(bytes);
            var root = document.RootElement;
            if (root.ValueKind != JsonValueKind.Object ||
                !root.TryGetProperty("ok", out var ok) || ok.ValueKind != JsonValueKind.True ||
                !root.TryGetProperty("name", out var name) || name.ValueKind != JsonValueKind.String ||
                string.IsNullOrWhiteSpace(name.GetString()))
                throw new InvalidDataException("The server did not confirm this device was revoked.");
        }
        catch (JsonException) { throw new InvalidDataException("The server did not confirm this device was revoked."); }
    }

    internal async IAsyncEnumerable<ChatEvent> PostChatAsync(ChatTurnRequest payload, [EnumeratorCancellation] CancellationToken cancellation = default)
    {
        using var deadline = CancellationTokenSource.CreateLinkedTokenSource(cancellation);
        deadline.CancelAfter(chatTimeout ?? TimeSpan.FromMinutes(30));
        cancellation = deadline.Token;
        using var request = Request(HttpMethod.Post, "api/chat", JsonSerializer.Serialize(payload, RequestJson), "application/x-ndjson");
        using var response = await http.SendAsync(request, HttpCompletionOption.ResponseHeadersRead, cancellation);
        if (response.StatusCode != HttpStatusCode.OK)
            throw Error(response.StatusCode, await ReadBoundedAsync(response, cancellation));
        if (response.Content.Headers.ContentLength > MaxChatBytes)
            throw new InvalidDataException("The chat response exceeds the Windows client's stream limit.");
        await using var input = await response.Content.ReadAsStreamAsync(cancellation);
        using var line = new MemoryStream();
        var block = new byte[8192];
        long total = 0;
        // In a turn sent with Approve, `confirm` is a question inside the turn
        // and the stream continues after the answer. Without Approve the server
        // stops at the confirmation, so it ends the stream there.
        bool interactive = payload.Approve == true;
        bool terminalOrConfirmation = false;
        int read;
        while ((read = await input.ReadAsync(block, cancellation)) > 0)
        {
            cancellation.ThrowIfCancellationRequested();
            total += read;
            if (total > MaxChatBytes) throw new InvalidDataException("The chat response exceeds the Windows client's stream limit.");
            for (int i = 0; i < read; i++)
            {
                if (block[i] != (byte)'\n')
                {
                    if (line.Length >= MaxChatLineBytes) throw new InvalidDataException("A chat event exceeds the Windows client's line limit.");
                    line.WriteByte(block[i]);
                    continue;
                }
                var value = DecodeEvent(line.ToArray());
                line.SetLength(0);
                if (value is null) continue;
                terminalOrConfirmation |= value.Event is "result" or "error" || (!interactive && value.Event == "confirm");
                yield return value;
            }
        }
        if (line.Length != 0) throw new InvalidDataException("The chat stream ended in an unfinished event. The outcome is uncertain; no turn was resent.");
        if (!terminalOrConfirmation) throw new InvalidDataException("The chat stream ended without a result, error, or confirmation. The outcome is uncertain; no turn was resent.");
    }

    private static ChatEvent? DecodeEvent(byte[] bytes)
    {
        try
        {
            string text = new UTF8Encoding(false, true).GetString(bytes);
            if (string.IsNullOrWhiteSpace(text)) return null;
            var value = JsonSerializer.Deserialize<ChatEvent>(text);
            if (value is null || string.IsNullOrWhiteSpace(value.Event))
                throw new InvalidDataException("A chat event is missing its event kind.");
            // A final server-generated error legitimately omits ts. Unknown
            // additive event kinds and fields stay available to the UI reducer.
            return value;
        }
        catch (Exception error) when (error is JsonException or DecoderFallbackException)
        { throw new InvalidDataException("The chat stream contains an invalid event."); }
    }

    private HttpRequestMessage Request(HttpMethod method, string route, string? body, string accept)
    {
        ValidateRoute(method, route);
        var request = new HttpRequestMessage(method, new Uri(connection.Server, route));
        request.Headers.Authorization = new AuthenticationHeaderValue("Bearer", connection.Token);
        request.Headers.Accept.Add(new MediaTypeWithQualityHeaderValue(accept));
        if (body is not null) request.Content = new StringContent(body, Encoding.UTF8, "application/json");
        return request;
    }

    private static void ValidateRoute(HttpMethod method, string route)
    {
        int at = route.IndexOf('?');
        string path = at < 0 ? route : route[..at];
        string[] allowed = path switch
        {
            "api/status" or "api/inbox" or "api/health" or "api/approvals" or "api/roadmap" or "api/pair/devices" when method == HttpMethod.Get => [],
            "api/queue" when method == HttpMethod.Get => ["limit"],
            "api/project" when method == HttpMethod.Get => ["name"],
            "api/sessions" when method == HttpMethod.Get => ["project", "provider"],
            "api/session" when method == HttpMethod.Get => ["project", "provider", "id", "before", "limit"],
            "api/chat/options" when method == HttpMethod.Get => ["project"],
            "api/pair/current" when method == HttpMethod.Delete => [],
            "api/dispatch" or "api/approvals/decision" or "api/chat" or "api/chat/decision" when method == HttpMethod.Post => [],
            _ => throw new ArgumentException("The request route is not available to this client.")
        };
        if (route.Contains('#') || route.Contains('\\')) throw new ArgumentException("The request route is invalid.");
        if (at < 0) return;
        var seen = new HashSet<string>(StringComparer.Ordinal);
        foreach (string item in route[(at + 1)..].Split('&'))
        {
            int separator = item.IndexOf('=');
            if (separator < 1 || !allowed.Contains(item[..separator]) || !seen.Add(item[..separator]))
                throw new ArgumentException("The request query is not available to this client.");
        }
    }

    internal static async Task<byte[]> ReadBoundedAsync(HttpResponseMessage response, CancellationToken cancellation)
    {
        if (response.Content.Headers.ContentLength > MaxResponseBytes)
            throw new InvalidDataException("The server response exceeds the Windows client's 8 MiB limit.");
        await using var input = await response.Content.ReadAsStreamAsync(cancellation);
        using var buffer = new MemoryStream();
        var block = new byte[8192];
        int read;
        while ((read = await input.ReadAsync(block, cancellation)) > 0)
        {
            if (buffer.Length + read > MaxResponseBytes) throw new InvalidDataException("The server response exceeds the Windows client's 8 MiB limit.");
            buffer.Write(block, 0, read);
        }
        return buffer.ToArray();
    }

    private ApiException Error(HttpStatusCode status, byte[] bytes)
    {
        string reason = "The server refused this request (HTTP " + (int)status + ").";
        try
        {
            using var error = JsonDocument.Parse(bytes);
            if (error.RootElement.ValueKind == JsonValueKind.Object && error.RootElement.TryGetProperty("error", out var value) && value.ValueKind == JsonValueKind.String)
                reason = value.GetString() ?? reason;
        }
        catch (JsonException) { }
        reason = reason.Replace(connection.Token, "[redacted]", StringComparison.Ordinal);
        return new ApiException(status, reason.Length > 2048 ? reason[..2048] : reason);
    }
}
