using System.Collections.Concurrent;
using System.Threading.Channels;
using Commandem.Windows.Client;
using Xunit;

namespace Commandem.Windows.Tests;

// Manual delays test scheduling; wall-clock deadlines only detect a wedged test.
public sealed class ActiveRefreshLoopTests
{
    private static readonly TimeSpan Limit = TimeSpan.FromSeconds(3);

    [Theory]
    [InlineData(0)]
    [InlineData(-1)]
    public void NonpositiveIntervalsAreRejected(int milliseconds)
    {
        Assert.Throws<ArgumentOutOfRangeException>(() => new ActiveRefreshLoop(
            _ => Task.CompletedTask, _ => { }, TimeSpan.FromMilliseconds(milliseconds)));
    }

    [Fact]
    public async Task ImmediateReadWaitsThirtySecondsAfterCompletionBeforeAnotherRead()
    {
        var delay = new ManualDelay();
        var started = Signal(); var release = Signal();
        int calls = 0;
        using var loop = new ActiveRefreshLoop(async _ =>
        {
            if (Interlocked.Increment(ref calls) == 1) { started.TrySetResult(); await release.Task; }
        }, _ => throw new InvalidOperationException("Unexpected report."), delay: delay.Wait);
        loop.Restart();
        var owned = loop.Completion;
        try
        {
            await started.Task.WaitAsync(Limit);
            Assert.Equal(1, calls);
            Assert.Equal(0, delay.Calls); // No clock is scheduled while read is running.
            release.TrySetResult();
            var first = await delay.Next();
            Assert.Equal(TimeSpan.FromSeconds(30), first.Duration);
            Assert.Equal(1, calls);
            first.Advance();
            var second = await delay.Next();
            Assert.Equal(2, calls);
            Assert.Equal(TimeSpan.FromSeconds(30), second.Duration);
        }
        finally { loop.Stop(); release.TrySetResult(); await owned.WaitAsync(Limit); }
    }

    [Fact]
    public async Task RestartedGateWaiterCanBeCanceledWithoutDispatching()
    {
        var delay = new ManualDelay(); var started = Signal(); var release = Signal();
        int calls = 0;
        using var loop = new ActiveRefreshLoop(async _ =>
        {
            Interlocked.Increment(ref calls); started.TrySetResult(); await release.Task;
        }, _ => throw new InvalidOperationException("Unexpected report."), delay: delay.Wait);
        loop.Restart(); var original = loop.Completion;
        Task? waiter = null;
        try
        {
            await started.Task.WaitAsync(Limit);
            loop.Restart(); waiter = loop.Completion;
            Assert.Equal(1, calls);
            loop.Stop();
            await waiter.WaitAsync(Limit); // Cancellation must not need release of original read.
            Assert.Equal(1, calls);
            Assert.Equal(0, delay.Calls);
        }
        finally { loop.Stop(); release.TrySetResult(); await original.WaitAsync(Limit); if (waiter is not null) await waiter.WaitAsync(Limit); }
    }

    [Fact]
    public async Task SupersededCallbackExceptionCannotReportIntoTheNewActivation()
    {
        var delay = new ManualDelay(); var started = Signal(); var release = Signal();
        var reports = new ConcurrentQueue<Exception>(); int calls = 0;
        using var loop = new ActiveRefreshLoop(async _ =>
        {
            if (Interlocked.Increment(ref calls) == 1)
            {
                started.TrySetResult(); await release.Task; // Deliberately ignores cancellation.
                throw new InvalidDataException("Old activation failure must stay old.");
            }
        }, reports.Enqueue, delay: delay.Wait);
        loop.Restart(); var original = loop.Completion;
        Task? current = null;
        try
        {
            await started.Task.WaitAsync(Limit);
            loop.Restart(); current = loop.Completion;
            Assert.Equal(1, calls);
            release.TrySetResult();
            await original.WaitAsync(Limit);
            await delay.Next();
            Assert.Equal(2, calls);
            Assert.Empty(reports);
        }
        finally { loop.Stop(); release.TrySetResult(); await original.WaitAsync(Limit); if (current is not null) await current.WaitAsync(Limit); }
    }

    [Theory]
    [InlineData(false)]
    [InlineData(true)]
    public async Task StopAndDisposeLeaveOwnedCallbackGateUsableUntilItReturns(bool dispose)
    {
        var delay = new ManualDelay(); var started = Signal(); var release = Signal();
        int calls = 0;
        using var loop = new ActiveRefreshLoop(async _ =>
        {
            Interlocked.Increment(ref calls); started.TrySetResult(); await release.Task;
        }, _ => throw new InvalidOperationException("Unexpected report."), delay: delay.Wait);
        loop.Restart(); var original = loop.Completion; Task? waiter = null;
        try
        {
            await started.Task.WaitAsync(Limit);
            loop.Restart(); waiter = loop.Completion;
            if (dispose) loop.Dispose(); else loop.Stop();
            await waiter.WaitAsync(Limit);
            Assert.Equal(1, calls);
            release.TrySetResult();
            await original.WaitAsync(Limit); // No ObjectDisposedException from releasing a disposed semaphore.
            if (dispose) Assert.Throws<ObjectDisposedException>(() => loop.Restart());
            else
            {
                loop.Restart(); waiter = loop.Completion;
                await delay.Next(); Assert.Equal(2, calls);
            }
        }
        finally { loop.Stop(); release.TrySetResult(); await original.WaitAsync(Limit); if (waiter is not null) await waiter.WaitAsync(Limit); }
    }

    [Fact]
    public async Task FailureReportsOnceThenWaitsInsteadOfSpinning()
    {
        var delay = new ManualDelay(); var reports = new ConcurrentQueue<Exception>(); int calls = 0;
        using var loop = new ActiveRefreshLoop(_ =>
        {
            if (Interlocked.Increment(ref calls) == 1) throw new InvalidDataException("Synthetic read refusal.");
            return Task.CompletedTask;
        }, reports.Enqueue, delay: delay.Wait);
        loop.Restart(); var owned = loop.Completion;
        try
        {
            var first = await delay.Next();
            Assert.Equal(1, calls); Assert.Single(reports);
            Assert.Equal(TimeSpan.FromSeconds(30), first.Duration);
            first.Advance(); await delay.Next();
            Assert.Equal(2, calls); Assert.Single(reports);
        }
        finally { loop.Stop(); await owned.WaitAsync(Limit); }
    }

    [Fact]
    public async Task ThrowingFailureReporterFaultsObservableCompletionWithoutSpinning()
    {
        var delay = new ManualDelay(); int calls = 0;
        var readFailure = new InvalidDataException("Synthetic read failure.");
        var reportFailure = new IOException("Synthetic reporter failure.");
        using var loop = new ActiveRefreshLoop(_ => { Interlocked.Increment(ref calls); throw readFailure; },
            _ => throw reportFailure, delay: delay.Wait);
        loop.Restart();
        var failure = await Assert.ThrowsAsync<AggregateException>(() => loop.Completion.WaitAsync(Limit));
        Assert.Contains(readFailure, failure.InnerExceptions);
        Assert.Contains(reportFailure, failure.InnerExceptions);
        Assert.Equal(1, calls); Assert.Equal(0, delay.Calls);
    }

    [Fact]
    public async Task SupersededTypingDelayCannotLaunchAnOldContextRead()
    {
        var delay = new ManualDelay(); int calls = 0;
        using var loop = new ActiveRefreshLoop(_ => { Interlocked.Increment(ref calls); return Task.CompletedTask; },
            _ => throw new InvalidOperationException("Unexpected report."), delay: delay.Wait);
        loop.Restart(TimeSpan.FromMilliseconds(350)); var original = loop.Completion;
        Task? current = null;
        try
        {
            var first = await delay.Next();
            Assert.Equal(TimeSpan.FromMilliseconds(350), first.Duration);
            Assert.Equal(0, calls);
            loop.Restart(TimeSpan.FromMilliseconds(350)); current = loop.Completion;
            await original.WaitAsync(Limit);
            first.Advance(); Assert.Equal(0, calls);
            var second = await delay.Next();
            Assert.Equal(TimeSpan.FromMilliseconds(350), second.Duration);
            second.Advance(); await delay.Next();
            Assert.Equal(1, calls);
        }
        finally { loop.Stop(); await original.WaitAsync(Limit); if (current is not null) await current.WaitAsync(Limit); }
    }

    private static TaskCompletionSource Signal() => new(TaskCreationOptions.RunContinuationsAsynchronously);
    private sealed class ManualDelay
    {
        private readonly Channel<PendingDelay> pending = Channel.CreateUnbounded<PendingDelay>();
        private int calls;
        public int Calls => Volatile.Read(ref calls);
        public async Task Wait(TimeSpan duration, CancellationToken cancellation)
        {
            var item = new PendingDelay(duration);
            using var registration = cancellation.Register(() => item.Complete.TrySetCanceled(cancellation));
            Interlocked.Increment(ref calls);
            await pending.Writer.WriteAsync(item, cancellation);
            await item.Complete.Task;
        }
        public Task<PendingDelay> Next() => pending.Reader.ReadAsync().AsTask().WaitAsync(Limit);
    }
    private sealed class PendingDelay(TimeSpan duration)
    {
        public TimeSpan Duration { get; } = duration;
        public TaskCompletionSource Complete { get; } = Signal();
        public void Advance() => Complete.TrySetResult();
    }
}
