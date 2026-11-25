using System.Globalization;
using System.Security.Cryptography;
using System.Text;
using System.Text.Json;
using System.Text.RegularExpressions;

namespace Commandem.Windows.Client;

// The local core owns one foreground WSL launcher. Keep the instance alive
// for the shell lifetime and dispose it on Quit. Connection/pairing UI is a
// separate layer and can use the returned loopback endpoint.
public sealed class LocalCore : IAsyncDisposable
{
    private readonly IWslProcess wsl;
    private readonly SemaphoreSlim gate = new(1, 1);
    private sealed record ServerRun(string Distro, string ID, IWslRunning Launcher);
    private ServerRun? server;

    public LocalCore() : this(new WslProcess()) { }
    public LocalCore(IWslProcess wsl) => this.wsl = wsl;

    public bool IsRunning => server is { } running && !running.Launcher.HasExited;

    public async Task<IReadOnlyList<string>> DetectAsync(CancellationToken cancellation = default)
    {
        var output = await Run(["--list", "--quiet"], null, TimeSpan.FromSeconds(10), cancellation);
        return output.Split(['\n', '\r'], StringSplitOptions.RemoveEmptyEntries | StringSplitOptions.TrimEntries)
            .Where(ValidDistro).Distinct(StringComparer.Ordinal).ToArray();
    }

    public async Task InstallAsync(string distro, Stream binary, string sha256, string version,
        CancellationToken cancellation = default)
    {
        Validate(distro, version);
        if (!binary.CanSeek || !Regex.IsMatch(sha256, @"\A[0-9A-Fa-f]{64}\z"))
            throw new ArgumentException("Provide a seekable artifact and its SHA-256 digest.");
        await gate.WaitAsync(cancellation);
        try
        {
            if (server is not null) throw new InvalidOperationException("Stop the local core before installing.");
            binary.Position = 0;
            byte[] digest = await SHA256.HashDataAsync(binary, cancellation);
            if (!CryptographicOperations.FixedTimeEquals(digest, Convert.FromHexString(sha256)))
                throw new InvalidDataException("The Linux artifact did not match its SHA-256 digest.");
            binary.Position = 0;
            string id = Guid.NewGuid().ToString("N");
            bool committed = false;
            try
            {
                var output = await Run(Command(distro, Stage, id, sha256.ToLowerInvariant()), binary,
                    TimeSpan.FromMinutes(2), cancellation);
                VerifyVersion(output, version);
                await Run(Command(distro, Promote, id, version), null, TimeSpan.FromSeconds(10), cancellation);
                committed = true;
            }
            finally
            {
                if (!committed)
                    await Run(Command(distro, Discard, id), null, TimeSpan.FromSeconds(10), CancellationToken.None);
            }
        }
        finally { gate.Release(); }
    }

    public async Task<Uri> StartAsync(string distro, string version, int port, CancellationToken cancellation = default)
    {
        Validate(distro, version);
        if (port is < 1024 or > 65535) throw new ArgumentOutOfRangeException(nameof(port));
        await gate.WaitAsync(cancellation);
        try
        {
            if (server is not null) throw new InvalidOperationException("Stop the previous local core first.");
            string id = Guid.NewGuid().ToString("N");
            string portText = port.ToString(CultureInfo.InvariantCulture);
            using var input = new MemoryStream(Encoding.ASCII.GetBytes(Convert.ToHexString(RandomNumberGenerator.GetBytes(32)) + "\n"));
            using var deadline = CancellationTokenSource.CreateLinkedTokenSource(cancellation);
            deadline.CancelAfter(TimeSpan.FromSeconds(15));
            try
            {
                var launcher = await wsl.StartAsync(Command(distro, Start, version, portText, id), input, deadline.Token);
                server = new(distro, id, launcher);
                return new Uri("http://127.0.0.1:" + portText + "/");
            }
            catch
            {
                await Run(Command(distro, Stop, id), null, TimeSpan.FromSeconds(15), CancellationToken.None);
                throw;
            }
        }
        finally { gate.Release(); }
    }

    public async Task StopAsync(CancellationToken cancellation = default)
    {
        await gate.WaitAsync(cancellation);
        try
        {
            if (server is not { } running) return;
            // Target only the Linux process this launcher registered, even
            // if unrelated work is running inside the same distro.
            await Run(Command(running.Distro, Stop, running.ID), null, TimeSpan.FromSeconds(15), cancellation);
            server = null;
            await running.Launcher.DisposeAsync();
        }
        finally { gate.Release(); }
    }

    public async ValueTask DisposeAsync() => await StopAsync();

    private async Task<string> Run(IReadOnlyList<string> arguments, Stream? input, TimeSpan limit, CancellationToken cancellation)
    {
        using var deadline = CancellationTokenSource.CreateLinkedTokenSource(cancellation);
        deadline.CancelAfter(limit);
        return await wsl.RunAsync(arguments, input, deadline.Token);
    }

    private static bool ValidDistro(string distro) => distro.Length is > 0 and <= 256 &&
        distro[0] != '-' && !distro.Any(char.IsControl);

    private static void Validate(string distro, string version)
    {
        if (!ValidDistro(distro)) throw new ArgumentException("Select an installed WSL distribution.", nameof(distro));
        if (version.Length > 80 || !Regex.IsMatch(version, @"\A[0-9]+\.[0-9]+\.[0-9]+(?:-[a-zA-Z0-9.-]+)?\z"))
            throw new ArgumentException("Provide a release version.", nameof(version));
    }

    private static void VerifyVersion(string output, string expected)
    {
        int line = output.IndexOf('\n');
        if (line < 0) throw new InvalidDataException("The Linux artifact did not report its architecture and version.");
        string architecture = output[..line].Trim() switch { "aarch64" => "arm64", "x86_64" => "amd64", _ => "" };
        using var report = JsonDocument.Parse(output[(line + 1)..]);
        var fields = report.RootElement;
        if (architecture.Length == 0 || !Matches(fields, "os", "linux") ||
            !Matches(fields, "arch", architecture) || !Matches(fields, "version", expected))
            throw new InvalidDataException("The artifact version, OS, or architecture does not match this release and distro.");
    }

    private static bool Matches(JsonElement fields, string key, string expected) =>
        fields.ValueKind == JsonValueKind.Object && fields.TryGetProperty(key, out var value) &&
        value.ValueKind == JsonValueKind.String && value.GetString() == expected;

    private static string[] Command(string distro, string script, params string[] arguments) =>
        ["--distribution", distro, "--exec", "/bin/sh", "-c", script, "commandem-wsl", .. arguments];

    private const string Common = """
        set -eu
        umask 077
        root="${HOME:?}/.local/share/commandem-wsl"
        """;

    private const string Stage = "# stage\n" + Common + "\n" + """
        mkdir -p "$root"
        stage="$root/stage-$1"
        mkdir "$stage"
        cat > "$stage/commandem"
        digest=$(sha256sum "$stage/commandem")
        test "${digest%% *}" = "$2"
        chmod 700 "$stage/commandem"
        uname -m
        "$stage/commandem" version --json
        """;

    private const string Promote = "# promote\n" + Common + "\n" + """
        stage="$root/stage-$1"
        mv -f -T -- "$stage/commandem" "$root/commandem-$2"
        rmdir "$stage"
        """;

    private const string Discard = "# discard\n" + Common + "\n" + """
        stage="$root/stage-$1"
        if [ -d "$stage" ]; then
            rm -f -- "$stage/commandem"
            rmdir "$stage"
        fi
        """;

    // /proc stat reports the opaque process start time at field 22. Read
    // after the closing parenthesis because the process name may have spaces.
    private const string Birth = "\n" + """
        birth() {
            IFS= read -r stat < "/proc/$1/stat" || return 1
            set -- ${stat##*) }
            printf '%s\n' "${20}"
        }
        """;

    private const string Start = "# start\n" + Common + Birth + "\n" + """
        binary="$root/commandem-$1"
        test -x "$binary"
        run="$root/run-$3"
        fence="$root/stop-$3"
        test ! -e "$fence"
        mkdir "$run"
        IFS= read -r token
        printf '%s\n' "$token" > "$run/token"
        start=$(birth "$$")
        printf '%s\n%s\n' "$$" "$start" > "$run/process.tmp"
        mv -f -- "$run/process.tmp" "$run/process"
        test ! -e "$fence"
        printf 'commandem-wsl-ready\n'
        exec "$binary" web --listen "127.0.0.1:$2" --token-file "$run/token" --allow-dispatch
        """;

    private const string Stop = "# stop\n" + Common + Birth + "\n" + """
        run="$root/run-$1"
        fence="$root/stop-$1"
        mkdir -p "$root"
        : > "$fence"
        has_process=0
        if [ -f "$run/process" ]; then
            has_process=1
            {
                IFS= read -r pid
                IFS= read -r started
            } < "$run/process"
            case "$pid" in ''|*[!0-9]*|0|1) exit 1 ;; esac
            case "$started" in ''|*[!0-9]*) exit 1 ;; esac
            same_process() {
                current=$(birth "$pid" 2>/dev/null) && [ "$current" = "$started" ]
            }
            if same_process; then kill -TERM "$pid" || ! same_process; fi
            attempts=0
            while same_process && [ "$attempts" -lt 50 ]; do
                sleep 0.1
                attempts=$((attempts + 1))
            done
            if same_process; then kill -KILL "$pid" || ! same_process; fi
            attempts=0
            while same_process && [ "$attempts" -lt 30 ]; do
                sleep 0.1
                attempts=$((attempts + 1))
            done
            if same_process; then exit 1; fi
        fi
        if [ -d "$run" ]; then
            rm -f -- "$run/token" "$run/process" "$run/process.tmp"
            rmdir "$run"
        fi
        # With no identity yet a late launcher still needs the fence.
        if [ "$has_process" = 1 ]; then rm -f -- "$fence"; fi
        """;
}
