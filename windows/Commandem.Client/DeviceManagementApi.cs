using System.Text.Json;
using Commandem.Contract;

namespace Commandem.Windows.Client;

public interface IDeviceManagementApi
{
    Task<HealthResponse> GetHealthAsync(CancellationToken cancellation = default);
    Task<PairDevicesResponse> GetDevicesAsync(CancellationToken cancellation = default);
    Task RevokeCurrentAsync(CancellationToken cancellation = default);
}

public sealed class DeviceManagementApi(HttpClient http, Connection connection, TimeSpan? timeout = null) : IDeviceManagementApi
{
    private readonly CommandemTransport transport = new(http, connection, timeout);
    private static readonly Action<JsonElement> ValidateHealth = ContractEnvelope.RequiredMembers("Commandem.Client.Schema.health.v1.json");
    private static readonly Action<JsonElement> ValidateDevices = ContractEnvelope.RequiredMembers("Commandem.Client.Schema.pair_devices.v1.json");
    private static readonly Action<JsonElement> ValidateDevice = ContractEnvelope.RequiredMembers("Commandem.Client.Schema.pair_devices.v1.json", "devices");

    public async Task<HealthResponse> GetHealthAsync(CancellationToken cancellation = default)
    {
        var health = await GuardTransport(() => transport.GetAsync<HealthResponse>("api/health", cancellation, ValidateHealth), cancellation);
        return health with
        {
            App = Redact(health.App), Version = Redact(health.Version), Now = Redact(health.Now),
            DeviceScope = Redact(health.DeviceScope),
            ClaudeAuth = health.ClaudeAuth is null ? null! : health.ClaudeAuth with { Kind = Redact(health.ClaudeAuth.Kind) }
        };
    }

    public async Task<PairDevicesResponse> GetDevicesAsync(CancellationToken cancellation = default)
    {
        var roster = await GuardTransport(() => transport.GetAsync<PairDevicesResponse>("api/pair/devices", cancellation, payload =>
        {
            ValidateDevices(payload);
            var devices = payload.GetProperty("devices");
            if (devices.ValueKind == JsonValueKind.Null) return;
            if (devices.ValueKind != JsonValueKind.Array) throw new InvalidDataException("The device roster does not match the API contract.");
            foreach (var device in devices.EnumerateArray())
            {
                ValidateDevice(device);
                foreach (string field in new[] { "name", "created", "scope" })
                    if (device.GetProperty(field).ValueKind != JsonValueKind.String)
                        throw new InvalidDataException("The device roster does not match the API contract.");
                if (device.TryGetProperty("last_seen", out var seen) && seen.ValueKind != JsonValueKind.String)
                    throw new InvalidDataException("The device roster does not match the API contract.");
            }
        }), cancellation);
        // The public snapshot retains these generated values. Scrub before
        // handing them to either UI bindings or synthesized record diagnostics.
        return roster with
        {
            Devices = roster.Devices?.Select(device => device with
            {
                Name = Redact(device.Name), Scope = Redact(device.Scope), Created = Redact(device.Created),
                LastSeen = device.LastSeen is null ? null : Redact(device.LastSeen)
            }).ToList()
        };
    }

    private string Redact(string? value) => (value ?? "").Replace(connection.Token, "[redacted]", StringComparison.Ordinal);

    public async Task RevokeCurrentAsync(CancellationToken cancellation = default)
    {
        // Self-revoke only reduces authority. It intentionally does not use
        // the normal dispatch health gate, including on read-only devices.
        await GuardTransport(async () =>
        {
            await transport.DeleteCurrentDeviceAsync(cancellation);
            return true;
        }, cancellation);
    }

    private static async Task<T> GuardTransport<T>(Func<Task<T>> action, CancellationToken cancellation)
    {
        try { return await action(); }
        catch (OperationCanceledException)
        {
            throw new OperationCanceledException("The device request was cancelled or timed out. Remote changes are unconfirmed; no request was retried.", cancellation);
        }
        catch (HttpRequestException)
        {
            throw new HttpRequestException("The device connection failed. Remote changes are unconfirmed; no request was retried.");
        }
        catch (IOException)
        {
            throw new IOException("The device response could not be read. Remote changes are unconfirmed; no request was retried.");
        }
    }

}
