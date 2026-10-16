using System.Text.Json;

namespace Commandem.Windows.Client;

internal static class ContractEnvelope
{
    // Generated DTO defaults cannot distinguish a missing required member from
    // its legitimate zero value. Read the canonical schema's root required list
    // rather than maintaining another list. This is an envelope presence check;
    // generated decoding still owns wire types, and legal nulls/unknown fields
    // remain supported. It does not claim recursive JSON Schema validation.
    internal static Action<JsonElement> RequiredMembers(string resourceName, string? arrayProperty = null)
    {
        using var stream = typeof(CommandemApi).Assembly.GetManifestResourceStream(resourceName)
            ?? throw new InvalidDataException("The Windows client API contract schema is unavailable.");
        using var schema = JsonDocument.Parse(stream);
        var root = schema.RootElement;
        if (arrayProperty is not null)
            root = root.GetProperty("properties").GetProperty(arrayProperty).GetProperty("items");
        if (root.ValueKind != JsonValueKind.Object ||
            !root.TryGetProperty("required", out var required) ||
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
            if (payload.ValueKind != JsonValueKind.Object)
                throw new InvalidDataException("The server response must be an API object.");
            foreach (string name in requiredNames)
                if (!payload.TryGetProperty(name, out _))
                    throw new InvalidDataException("The server response is missing required API member '" + name + "'.");
        };
    }
}
