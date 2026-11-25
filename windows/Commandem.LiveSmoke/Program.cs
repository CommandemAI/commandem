using System.Net;
using System.Net.Http.Headers;
using System.Runtime.InteropServices;
using System.Text;
using System.Text.Json;
using Commandem.Contract;
using Commandem.Windows;
using Commandem.Windows.Client;

return await Smoke.RunAsync(args);

internal static class Smoke
{
    public static async Task<int> RunAsync(string[] args)
    {
        string phase = args.Length == 2 ? args[0] : "";
        var receipt = new Dictionary<string, object>
        {
            ["phase"] = phase, ["passed"] = false,
            ["architecture"] = RuntimeInformation.ProcessArchitecture.ToString(),
        };
        string step = "input";
        try
        {
            Require(phase is "hello" or "allow" or "deny" or "stop" or "read" or "disabled");
            using var deadline = new CancellationTokenSource(TimeSpan.FromSeconds(40));
            var ct = deadline.Token;
            var payload = PairingPayload.Parse(await Console.In.ReadLineAsync(ct) ?? "");
            Require(payload.Pin != null);
            step = "pair";
            using var pairing = new PairingApi();
            var paired = await pairing.PairAsync(payload.Server, payload.Code, "Windows smoke fixture", false, payload.Pin, ct);
            Require(paired.Scope == (phase == "read" ? "read" : "dispatch"));
            Require(paired.AllowDispatch == (phase != "disabled"));
            var path = Path.Combine(Path.GetFullPath(args[1]), Guid.NewGuid().ToString("N") + ".json");
            using var vault = new ScopedVault();
            var store = new ConnectionStore(path, vault);
            try
            {
                step = "credential-locker";
                store.Save(paired.Connection);
                Require(store.Load()?.Token == paired.Connection.Token);
                Require(!File.ReadAllText(path).Contains(paired.Connection.Token, StringComparison.Ordinal));
                receipt["scope"] = paired.Scope;
                receipt["lockerVerified"] = true;
                using var transport = new RequestCounter(TransportPolicy.CreateHandler(paired.Connection.Pin));
                using var http = new HttpClient(transport);
                var api = new CommandemApi(http, paired.Connection);
                step = "health";
                var health = await new DeviceManagementApi(http, paired.Connection).GetHealthAsync(ct);
                Require(health.DeviceScope == paired.Scope);
                receipt["healthScope"] = health.DeviceScope;
                var access = await api.GetMutationAccessAsync(ct);
                Require(access.CanMutate == (phase is not ("read" or "disabled")));
                var turn = new ChatTurnRequest
                {
                    Project = "windows-smoke", Agent = "claude", Mode = "default",
                    Message = "Run the synthetic Windows smoke turn.", Approve = true,
                    IdempotencyKey = Guid.NewGuid().ToString("N"),
                };

                if (phase == "disabled")
                {
                    step = "disabled-dispatch";
                    using var request = new HttpRequestMessage(HttpMethod.Post, new Uri(paired.Connection.Server, "api/chat"));
                    request.Headers.Authorization = new AuthenticationHeaderValue("Bearer", paired.Connection.Token);
                    request.Content = new StringContent(JsonSerializer.Serialize(turn), Encoding.UTF8, "application/json");
                    using var response = await http.SendAsync(request, ct);
                    Require(response.StatusCode == HttpStatusCode.Forbidden);
                    receipt["status"] = (int)response.StatusCode;
                }
                else if (phase == "read")
                {
                    step = "read-scope";
                    try
                    {
                        await foreach (var _ in api.SendChatTurnAsync(turn, ct)) { }
                        throw new InvalidOperationException();
                    }
                    catch (MutationAccessDeniedException) { }
                    Require(transport.Posts == 0);
                }
                else
                {
                    step = "chat";
                    using var turnCancel = CancellationTokenSource.CreateLinkedTokenSource(ct);
                    string? session = null, confirmation = null;
                    bool result = false, tool = false, resolved = false, canceled = false, greeting = false;
                    try
                    {
                        await foreach (var item in api.SendChatTurnAsync(turn, turnCancel.Token))
                        {
                            Require(item.Event != "error");
                            session = item.SessionId ?? session;
                            if (item.Event == "message" && item.Role == "assistant" &&
                                item.Text == "Hello from the fake Claude.") greeting = true;
                            if (item.Event == "confirm")
                            {
                                step = "confirmation";
                                Require((phase is "allow" or "deny") && confirmation is null && item.Tool == "Bash");
                                confirmation = item.ConfirmId;
                                Require(!string.IsNullOrEmpty(confirmation));
                                await api.DecideChatConfirmationAsync(turn.IdempotencyKey, confirmation!, phase, ct);
                            }
                            if (item.Event == "confirm_resolved")
                                resolved = confirmation is not null && item.ConfirmId == confirmation;
                            if (item.Event == "tool_result")
                                tool = resolved && item.Text == "fixture hook decision: " + phase &&
                                    (item.ToolError ?? false) == (phase == "deny");
                            if (item.Event == "result")
                                result = true;
                            if (phase == "stop" && item.Event == "delta" && item.Text?.Contains("heartbeat") == true)
                            {
                                Console.WriteLine("ready-to-stop");
                                Require(await Console.In.ReadLineAsync(ct) == "stop");
                                turnCancel.Cancel();
                                canceled = true;
                            }
                        }
                    }
                    catch (OperationCanceledException) when (canceled && turnCancel.IsCancellationRequested) { }
                    if (phase == "stop")
                    {
                        step = "stop";
                        Require(canceled && !result);
                    }
                    else if (phase == "hello")
                    {
                        step = "history";
                        Require(result && greeting && !string.IsNullOrEmpty(session));
                        var history = await api.GetSessionMessagesAsync(turn.Project, session!, cancellation: ct);
                        Require(history.Id == session && history.Messages?.Any(m => m.Text == "Hello from the fake Claude.") == true);
                        receipt["historyReloaded"] = true;
                    }
                    else
                    {
                        step = result && confirmation is null ? "no-confirm" : "approval-result";
                        Require(result && resolved && tool);
                        receipt["decision"] = phase;
                    }
                    receipt["terminalResult"] = result;
                }
                receipt["mutatingRequests"] = transport.Posts;
            }
            finally
            {
                if (File.Exists(path)) store.Forget();
            }
            receipt["passed"] = true;
            Console.WriteLine(JsonSerializer.Serialize(receipt));
            return 0;
        }
        catch (Exception error)
        {
            receipt["failureStep"] = step;
            receipt["failureType"] = error.GetType().Name;
            Console.WriteLine(JsonSerializer.Serialize(receipt));
            return 1;
        }
    }

    private static void Require(bool condition)
    {
        if (!condition) throw new InvalidOperationException("Smoke assertion failed.");
    }

    private sealed class RequestCounter(HttpMessageHandler inner) : DelegatingHandler(inner)
    {
        public int Posts { get; private set; }
        protected override Task<HttpResponseMessage> SendAsync(HttpRequestMessage request, CancellationToken cancellationToken)
        {
            if (request.Method == HttpMethod.Post) Posts++;
            return base.SendAsync(request, cancellationToken);
        }
    }

    private sealed class ScopedVault : ITokenVault, IDisposable
    {
        private readonly string prefix = "Commandem.Windows.LiveSmoke/" + Guid.NewGuid().ToString("N") + "/";
        private readonly Locker locker = new();
        private string? savedResource;
        public void Save(string resource, string token)
        {
            savedResource = resource;
            locker.Save(prefix + resource, token);
        }
        public string? Read(string resource) => locker.Read(prefix + resource);
        public void Delete(string resource)
        {
            locker.Delete(prefix + resource);
            savedResource = null;
        }
        public void Dispose()
        {
            if (savedResource is not null) Delete(savedResource);
        }
    }
}
