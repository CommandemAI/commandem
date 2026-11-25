using System.Security.Cryptography;
using System.Text;

const string distro = "Fixture Ubuntu";
const string version = "1.2.0-beta.1";
if (args.SequenceEqual(new[] { "--list", "--quiet" }))
{
    Console.OpenStandardOutput().Write(Encoding.Unicode.GetBytes(distro + "\r\n"));
    return 0;
}
if (args.Length < 8 || !args.Take(5).SequenceEqual(new[] { "--distribution", distro, "--exec", "/bin/sh", "-c" }))
    return 80;

string fixture = Environment.GetEnvironmentVariable("COMMANDEM_WSL_FIXTURE_ROOT") ?? "";
if (!Directory.Exists(fixture)) return 81;
string script = args[5];
if (script.StartsWith("# stage\n", StringComparison.Ordinal) && args.Length == 9)
{
    byte[] digest = SHA256.HashData(Console.OpenStandardInput());
    if (Convert.ToHexString(digest).ToLowerInvariant() != args[8]) return 82;
    Console.WriteLine("aarch64");
    Console.WriteLine("{\"version\":\"1.2.0-beta.1\",\"arch\":\"arm64\",\"os\":\"linux\"}");
    return 0;
}
if (script.StartsWith("# promote\n", StringComparison.Ordinal) && args.Length == 9 && args[8] == version)
    return 0;
if (script.StartsWith("# discard\n", StringComparison.Ordinal) && args.Length == 8)
    return 0;
if (script.StartsWith("# start\n", StringComparison.Ordinal) && args.Length == 10 &&
    args[7] == version && args[8] == "7376" && script.Contains("127.0.0.1"))
{
    string? token = Console.ReadLine();
    if (token?.Length != 64 || !token.All(Uri.IsHexDigit)) return 83;
    string nonce = args[9];
    File.WriteAllText(Path.Combine(fixture, "running"), nonce);
    Console.WriteLine("commandem-wsl-ready");
    using var timeout = new CancellationTokenSource(TimeSpan.FromSeconds(30));
    while (!File.Exists(Path.Combine(fixture, "stop")))
        await Task.Delay(50, timeout.Token);
    return 0;
}
if (script.StartsWith("# stop\n", StringComparison.Ordinal) && args.Length == 8)
{
    var started = Path.Combine(fixture, "running");
    using var timeout = new CancellationTokenSource(TimeSpan.FromSeconds(5));
    while (!File.Exists(started)) await Task.Delay(30, timeout.Token);
    if (File.ReadAllText(started) != args[7]) return 84;
    File.WriteAllText(Path.Combine(fixture, "stop"), args[7]);
    return 0;
}
return 85;
