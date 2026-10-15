using System.Text.Json;
using Commandem.Contract;

namespace Commandem.Windows.Client;

public interface ICommandemApi
{
    Task<StatusResponse> GetStatusAsync(CancellationToken cancellation = default);
    Task<InboxResponse> GetInboxAsync(CancellationToken cancellation = default);
}

// Model adapter is compiled only when the generated contract project is present.
public sealed class CommandemApi(HttpClient http, Connection connection) : ICommandemApi
{
    private static readonly Action<JsonElement> ValidateStatus = RequiredEnvelopeMembers("Commandem.Client.Schema.status.v1.json");
    private static readonly Action<JsonElement> ValidateInbox = RequiredEnvelopeMembers("Commandem.Client.Schema.inbox.v1.json");
    private readonly CommandemTransport transport = new(http, connection);

    public Task<StatusResponse> GetStatusAsync(CancellationToken cancellation = default) =>
        transport.GetAsync<StatusResponse>("api/status", cancellation, ValidateStatus);

    public Task<InboxResponse> GetInboxAsync(CancellationToken cancellation = default) =>
        transport.GetAsync<InboxResponse>("api/inbox", cancellation, ValidateInbox);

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
