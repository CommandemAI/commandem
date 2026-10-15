using System.Net;
using System.Net.Http.Headers;
using System.Text.Json;

namespace Commandem.Windows.Client;

public sealed class ApiException(HttpStatusCode status, string reason) : Exception(reason)
{
    public HttpStatusCode Status { get; } = status;
}

// This P0 API deliberately exposes GETs only. A bearer belongs to one connection;
// redirects are refused by the production handler and no token enters a URL.
public sealed class CommandemTransport(HttpClient http, Connection connection, TimeSpan? timeout = null)
{
    public const int MaxResponseBytes = 8 * 1024 * 1024;
    public async Task<T> GetAsync<T>(string route, CancellationToken cancellation = default, Action<JsonElement>? validate = null)
    {
        if (route is not ("api/status" or "api/inbox"))
            throw new ArgumentException("Only the read-only status and inbox routes are available.");
        // ResponseHeadersRead ends HttpClient.Timeout at headers. Bound body
        // streaming as well, including slow/chunked responses without a length.
        using var deadline = CancellationTokenSource.CreateLinkedTokenSource(cancellation);
        deadline.CancelAfter(timeout ?? TimeSpan.FromSeconds(20));
        cancellation = deadline.Token;
        using var request = new HttpRequestMessage(HttpMethod.Get, new Uri(connection.Server, route));
        request.Headers.Authorization = new AuthenticationHeaderValue("Bearer", connection.Token);
        request.Headers.Accept.Add(new MediaTypeWithQualityHeaderValue("application/json"));
        using var response = await http.SendAsync(request, HttpCompletionOption.ResponseHeadersRead, cancellation);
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
        if (!response.IsSuccessStatusCode)
        {
            string reason = "The server refused this request (HTTP " + (int)response.StatusCode + ").";
            try
            {
                using var error = JsonDocument.Parse(buffer.ToArray());
                if (error.RootElement.ValueKind == JsonValueKind.Object &&
                    error.RootElement.TryGetProperty("error", out var value) && value.ValueKind == JsonValueKind.String)
                    reason = value.GetString() ?? reason;
            }
            catch (JsonException) { }
            // Even a misconfigured server must not echo a credential into UI/logs.
            reason = reason.Replace(connection.Token, "[redacted]", StringComparison.Ordinal);
            throw new ApiException(response.StatusCode, reason.Length > 2048 ? reason[..2048] : reason);
        }
        try
        {
            using var document = JsonDocument.Parse(buffer.ToArray());
            if (document.RootElement.ValueKind != JsonValueKind.Object)
                throw new InvalidDataException("The server response must be an API object.");
            validate?.Invoke(document.RootElement);
            return document.RootElement.Deserialize<T>() ?? throw new InvalidDataException("The server returned an empty payload.");
        }
        catch (JsonException) { throw new InvalidDataException("The server response does not match the API contract."); }
    }
}
