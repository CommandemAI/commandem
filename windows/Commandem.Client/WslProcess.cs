using System.ComponentModel;
using System.Diagnostics;
using System.Text;

namespace Commandem.Windows.Client;

public interface IWslProcess
{
    Task<string> RunAsync(IReadOnlyList<string> arguments, Stream? input, CancellationToken cancellation);
    Task<IWslRunning> StartAsync(IReadOnlyList<string> arguments, Stream input, CancellationToken cancellation);
}

public interface IWslRunning : IAsyncDisposable
{
    bool HasExited { get; }
}

// Always uses argv; distro names and artifact metadata are never inserted
// into shell source. The optional absolute path is for a fake wsl.exe.
public sealed class WslProcess : IWslProcess
{
    private readonly string executable;

    public WslProcess() : this(Path.Combine(Environment.SystemDirectory, "wsl.exe")) { }

    public WslProcess(string executable)
    {
        if (!Path.IsPathFullyQualified(executable))
            throw new ArgumentException("Provide an absolute WSL executable path.", nameof(executable));
        this.executable = executable;
    }

    public async Task<string> RunAsync(IReadOnlyList<string> arguments, Stream? input, CancellationToken cancellation)
    {
        await using var child = Launch(arguments, cancellation);
        var output = ReadBoundedAsync(child.Process.StandardOutput.BaseStream, cancellation);
        var errors = child.Process.StandardError.BaseStream.CopyToAsync(Stream.Null, cancellation);
        try
        {
            await SendAsync(child.Process, input, cancellation);
            await child.Process.WaitForExitAsync(cancellation);
            await errors;
            var bytes = await output;
            if (child.Process.ExitCode != 0)
                throw new InvalidOperationException($"WSL command failed with exit {child.Process.ExitCode}.");
            return Decode(bytes);
        }
        finally
        {
            await child.DisposeAsync();
            try { await Task.WhenAll(errors, output); }
            catch (OperationCanceledException) when (cancellation.IsCancellationRequested) { }
        }
    }

    public async Task<IWslRunning> StartAsync(IReadOnlyList<string> arguments, Stream input, CancellationToken cancellation)
    {
        var child = Launch(arguments, cancellation);
        var errors = child.Process.StandardError.BaseStream.CopyToAsync(Stream.Null);
        child.Drain = errors;
        try
        {
            await SendAsync(child.Process, input, cancellation);
            var output = child.Process.StandardOutput.BaseStream;
            await ReadReadyAsync(output, cancellation);
            if (child.HasExited) throw new InvalidOperationException("The WSL web launcher exited during startup.");
            child.Drain = Task.WhenAll(output.CopyToAsync(Stream.Null), errors);
            return child;
        }
        catch
        {
            await child.DisposeAsync();
            throw;
        }
    }

    private Running Launch(IReadOnlyList<string> arguments, CancellationToken cancellation)
    {
        cancellation.ThrowIfCancellationRequested();
        var info = new ProcessStartInfo(executable)
        {
            UseShellExecute = false, CreateNoWindow = true,
            RedirectStandardInput = true, RedirectStandardOutput = true, RedirectStandardError = true,
        };
        foreach (string argument in arguments) info.ArgumentList.Add(argument);
        try { return new Running(Process.Start(info) ?? throw new InvalidOperationException("WSL did not start.")); }
        catch (Win32Exception error) { throw new InvalidOperationException("WSL could not start. Check that WSL is installed and enabled.", error); }
    }

    private static async Task SendAsync(Process child, Stream? input, CancellationToken cancellation)
    {
        await using var pipe = child.StandardInput.BaseStream;
        if (input is not null) await input.CopyToAsync(pipe, cancellation);
    }

    private static async Task ReadReadyAsync(Stream output, CancellationToken cancellation)
    {
        byte[] marker = "commandem-wsl-ready"u8.ToArray();
        byte[] header = new byte[marker.Length + 1];
        await output.ReadExactlyAsync(header, cancellation);
        byte delimiter = header[^1];
        if (delimiter == '\r')
        {
            byte[] lf = new byte[1];
            await output.ReadExactlyAsync(lf, cancellation);
            delimiter = lf[0];
        }
        if (!header.AsSpan(0, marker.Length).SequenceEqual(marker) || delimiter != '\n')
            throw new InvalidOperationException("The WSL web launcher did not report startup.");
    }

    private static async Task<byte[]> ReadBoundedAsync(Stream source, CancellationToken cancellation)
    {
        const int limit = 64 * 1024;
        using var output = new MemoryStream();
        byte[] buffer = new byte[4096];
        int read;
        bool truncated = false;
        while ((read = await source.ReadAsync(buffer, cancellation)) > 0)
        {
            if (output.Length + read > limit) truncated = true;
            if (!truncated) output.Write(buffer, 0, read);
        }
        if (truncated) throw new InvalidDataException("WSL returned more than 64 KiB.");
        return output.ToArray();
    }

    private static string Decode(byte[] bytes)
    {
        // wsl.exe --list often returns UTF-16LE without a BOM.
        bool utf16 = (bytes.Length & 1) == 0 && (bytes.Length >= 2 && bytes[0] == 0xff && bytes[1] == 0xfe ||
            Enumerable.Range(0, bytes.Length / 2).Any(i => bytes[2 * i + 1] == 0));
        return (utf16 ? Encoding.Unicode : Encoding.UTF8).GetString(bytes).TrimStart('\uFEFF');
    }

    private sealed class Running(Process process) : IWslRunning
    {
        public Process Process { get; } = process;
        public Task? Drain { get; set; }
        private volatile bool disposed;
        public bool HasExited
        {
            get
            {
                try { return disposed || Process.HasExited; }
                catch (InvalidOperationException) when (disposed) { return true; }
            }
        }

        public async ValueTask DisposeAsync()
        {
            if (disposed) return;
            try
            {
                if (!Process.HasExited)
                {
                    try { Process.Kill(entireProcessTree: true); }
                    catch (InvalidOperationException) when (Process.HasExited) { }
                    using var deadline = new CancellationTokenSource(TimeSpan.FromSeconds(5));
                    await Process.WaitForExitAsync(deadline.Token);
                }
                if (Drain is not null) await Drain.WaitAsync(TimeSpan.FromSeconds(5));
            }
            finally
            {
                disposed = true;
                Process.Dispose();
            }
        }
    }
}
