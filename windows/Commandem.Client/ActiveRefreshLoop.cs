namespace Commandem.Windows.Client;

// One visible screen owns one loop. The next read waits until the previous
// callback finishes, including a canceled callback that is slow to return.
// Await deliberately preserves the caller's UI synchronization context.
public sealed class ActiveRefreshLoop : IDisposable
{
    private sealed class Activation
    {
        public CancellationTokenSource Cancellation { get; } = new();
        public bool Canceling { get; set; }
        public bool Finished { get; set; }
    }

    private readonly object sync = new();
    private readonly SemaphoreSlim gate = new(1, 1);
    private readonly Func<CancellationToken, Task> refresh;
    private readonly Action<Exception> reportFailure;
    private readonly Func<TimeSpan, CancellationToken, Task> delay;
    private readonly TimeSpan interval;
    private Activation? current;
    private bool disposed;
    private Task completion = Task.CompletedTask;

    public ActiveRefreshLoop(Func<CancellationToken, Task> refresh, Action<Exception> reportFailure,
        TimeSpan? interval = null, Func<TimeSpan, CancellationToken, Task>? delay = null)
    {
        this.refresh = refresh ?? throw new ArgumentNullException(nameof(refresh));
        this.reportFailure = reportFailure ?? throw new ArgumentNullException(nameof(reportFailure));
        this.interval = interval ?? TimeSpan.FromSeconds(30);
        if (this.interval <= TimeSpan.Zero) throw new ArgumentOutOfRangeException(nameof(interval));
        this.delay = delay ?? Task.Delay;
    }

    // If reporting itself fails, Completion faults with both causes. That is
    // an explicit terminal failure, rather than an unreported retry loop.
    public Task Completion { get { lock (sync) return completion; } }

    public void Restart(TimeSpan initialDelay = default)
    {
        if (initialDelay < TimeSpan.Zero) throw new ArgumentOutOfRangeException(nameof(initialDelay));
        lock (sync)
        {
            ObjectDisposedException.ThrowIf(disposed, this);
            CancelCurrent();
            var next = current = new Activation();
            completion = RunAsync(next, initialDelay);
        }
    }

    public void Stop()
    {
        lock (sync)
        {
            CancelCurrent();
        }
    }

    private void CancelCurrent()
    {
        var previous = current;
        current = null;
        if (previous is null) return;
        previous.Canceling = true;
        try { previous.Cancellation.Cancel(); }
        finally
        {
            previous.Canceling = false;
            if (previous.Finished) previous.Cancellation.Dispose();
        }
    }

    private async Task RunAsync(Activation activation, TimeSpan initialDelay)
    {
        var cancellation = activation.Cancellation.Token;
        try
        {
            if (initialDelay > TimeSpan.Zero) await delay(initialDelay, cancellation);
            while (true)
            {
                await gate.WaitAsync(cancellation);
                try
                {
                    cancellation.ThrowIfCancellationRequested();
                    await refresh(cancellation);
                }
                catch (OperationCanceledException) when (cancellation.IsCancellationRequested) { return; }
                catch (Exception error)
                {
                    lock (sync)
                    {
                        if (disposed || !ReferenceEquals(current, activation) || cancellation.IsCancellationRequested) return;
                        try { reportFailure(error); }
                        catch (Exception reportingError)
                        {
                            throw new AggregateException("Refreshing and reporting the refresh failure both failed.", error, reportingError);
                        }
                    }
                }
                finally { gate.Release(); }
                cancellation.ThrowIfCancellationRequested();
                await delay(interval, cancellation);
            }
        }
        catch (OperationCanceledException) when (cancellation.IsCancellationRequested) { }
        finally
        {
            lock (sync)
            {
                if (ReferenceEquals(current, activation)) current = null;
                activation.Finished = true;
                if (!activation.Canceling) activation.Cancellation.Dispose();
            }
        }
    }

    public void Dispose()
    {
        lock (sync)
        {
            if (disposed) return;
            disposed = true;
            CancelCurrent();
            // A callback may still own the gate. Its finally releases it;
            // disposing the semaphore here would turn cancellation into a fault.
        }
        GC.SuppressFinalize(this);
    }
}
