import Foundation

// CommandemStream spawns `commandem stream` as a long-lived subprocess and
// parses its NDJSON output line-by-line, updating the bound model on
// the main actor. If the subprocess dies (e.g., beacon disappeared,
// commandem was upgraded), the stream pauses for 2s and respawns; the
// new connection starts fresh with hello + snapshot, so the user sees
// a brief disconnected state and then live data again.
//
// The Go core is the source of truth for all state — this class is
// purely transport. macOS GUI apps inherit a minimal PATH that
// typically excludes ~/go/bin, so the binary lookup walks common
// install locations rather than relying on /usr/bin/env.
//
// Robustness (three failure modes that previously went SILENT, all
// presenting identically as "menubar shows nothing / stale, no
// error"):
//
//  1. Notification hygiene. An iterative long-run (e.g. a research
//     job that runs -> finishes -> re-runs) genuinely transitions
//     active->attention every cycle, so the Go stream correctly
//     emits one attention_enter per completion. Firing a macOS
//     notification on every one of those spams the user. We notify
//     ONCE per attention episode and only re-arm after a SUSTAINED
//     absence (rearmCooldown), so a flapping job alerts once, not
//     per cycle, while a genuinely new episode still alerts.
//  2. A recognized event whose typed payload fails to decode (schema
//     drift) was swallowed by the same catch as forward-compat
//     unknown lines, blanking the UI with no error. Now surfaced.
//  3. If the child goes quiet WITHOUT closing the pipe, the read
//     loop blocks forever: stale data, no error, no respawn. A
//     freshness watchdog kills a stalled child so runLoop respawns.
//  4. A child that exits INSTANTLY (broken binary mid-`make install`,
//     a startup error like a corrupt registry) used to be counted as
//     "connected" just because it spawned -- so the backoff reset to
//     2s every cycle and the app sat in a fast spawn-die loop whose
//     child was alive ~2% of the time: `pgrep` found NO `commandem
//     stream` even though the app was "running", and its stderr (the
//     only diagnosis) went to a discarded pipe. Now `runOnce` returns
//     true only if at least one line ARRIVED (so a crash-looping
//     child backs off 2s -> 30s like a spawn failure), and stderr is
//     drained into a bounded tail; UI context uses numeric exit/signal cause
//     regardless of whether output arrived. Draining also
//     fixes a subtler wedge: the old un-read stderr Pipe let a chatty
//     child block forever on a full 64KB pipe buffer.
@MainActor
final class CommandemStream {
    /// The `commandem stream` argv the app runs. A static so a probe test can
    /// pin that it excludes agent-workbench lanes (see the comment at the
    /// spawn site for the 2026-10-14 lag this reverted).
    static let streamArguments = ["stream", "--interval", "3s", "--monitor", "--deploy-alerts"]

    // App-lifetime reference so the app delegate can stop the stream
    // on quit (applicationWillTerminate). Set by CommandemApp.start().
    static var active: CommandemStream?

    private let model: CommandemModel
    private var task: Task<Void, Never>?
    // Immutable per-launch ownership; stop never reads a replacement child's
    // PID or shared liveness clock from a later attempt.
    private var currentAttempt: StreamAttemptTransport?
    // A retained attempt witness lets finite lifecycle controls distinguish
    // cancellation/TERM requests from actual reader and requester returns.
    private(set) var attemptDiagnostics: StreamAttemptDiagnostics?
    private let diagnosticsSink: StreamAttemptDiagnostics.Sink
    var requesterCompletion: Task<Void, Never>? { task }

    // Notification-episode state. notifiedEpisode = projects already
    // alerted for their CURRENT attention episode; cleared per project
    // only after rearmCooldown of sustained absence.
    private var inAttention: Set<String> = []
    private var notifiedEpisode: Set<String> = []
    private var rearmTasks: [String: Task<Void, Never>] = [:]
    private var notifiedApprovalIDs: Set<String> = []
    private var planBaseline: Set<PlanNoticeIdentity>?
    private var notifiedPlans: Set<PlanNoticeIdentity> = []

    // Coalescing buffer for `monitor_delta` lines (Mechanism 3,
    // $HOME/Library/Application Support/commandem/orchestration/evidence/
    // roadmap-stall-20261029/FINDINGS.md): CommandemMonitor.applying rebuilds
    // the whole signal dictionary and runs a full stable sort EVERY time it's
    // called. The old code called it once per monitor_delta LINE as the line
    // arrived, with no backlog coalescing; under main-thread starvation a
    // backlog of queued deltas paid that cost once PER DELTA instead of once
    // per BATCH -- sampled at ~87-90% of main-thread time. A run of
    // consecutive monitor_delta lines now accumulates here instead of
    // applying immediately; flushMonitorDeltas() applies the whole run in
    // one CommandemMonitor.applying(batch:) call (one dictionary sweep, one
    // sort) the moment a non-monitor_delta line needs it flushed to keep
    // strict ordering -- the same liveBuf -> flushRender coalescing idiom
    // CommandemChat already uses for live tool/message events.
    private var pendingMonitorDeltas: [CommandemMonitor.Delta] = []

    private static let rearmCooldown: Double = 600   // 10 min sustained leave re-arms
    nonisolated static let defaultStaleThreshold: Double = 20   // 20s of silence == stalled
    nonisolated static let defaultWatchdogPollNanoseconds: UInt64 = 5_000_000_000
    /// Per-instance so a lifecycle test can exercise the real watchdog path
    /// in seconds instead of waiting 20-25 s (slow-test budget, 1305.49).
    /// Production always uses the defaults above.
    nonisolated let staleThreshold: Double
    nonisolated let watchdogPollNanoseconds: UInt64

    init(model: CommandemModel, diagnosticsSink: StreamAttemptDiagnostics.Sink? = nil,
         staleThreshold: Double = CommandemStream.defaultStaleThreshold,
         watchdogPollNanoseconds: UInt64 = CommandemStream.defaultWatchdogPollNanoseconds) {
        self.model = model
        self.staleThreshold = staleThreshold
        self.watchdogPollNanoseconds = watchdogPollNanoseconds
        if let diagnosticsSink {
            self.diagnosticsSink = diagnosticsSink
        } else {
            self.diagnosticsSink = { line in RenderWatch.persistFromAnyThread(line) }
        }
    }

    deinit {
        task?.cancel()
        for t in rearmTasks.values { t.cancel() }
    }

    func start() {
        guard task == nil else { return }
        task = Task { [weak self] in
            await self?.runLoop()
            self?.task = nil
        }
    }

    func stop() {
        attemptDiagnostics?.record(.stopRequested, reason: .explicitStop)
        model.markProjectFeedUnavailable(.stopRequested)
        task?.cancel()
        // Do not publish an idle requester until the cancelled original has
        // actually joined. A restart cannot overlap a retiring attempt.
        currentAttempt?.requestStop()
        for t in rearmTasks.values { t.cancel() }
        rearmTasks.removeAll()
    }

    /// The isolated live harness can await the stopped requester's drain and
    /// exit observation after invoking the ordinary quit cleanup.
    func waitForStop() async {
        await task?.value
    }

    static let initialReconnectDelay: UInt64 = 2_000_000_000  // 2s
    static let maxReconnectDelay: UInt64 = 30_000_000_000      // 30s cap
    private var reconnectDelay: UInt64 = CommandemStream.initialReconnectDelay

    // nextReconnectDelay is the bounded exponential backoff, pulled out as
    // a pure function so the 2s -> x2 -> 30s-cap sequence (and reset on a
    // successful connect) is unit-tested -- a flipped constant would
    // otherwise cause a reconnect storm or a too-slow recovery silently.
    static func nextReconnectDelay(current: UInt64, connected: Bool) -> UInt64 {
        if connected {
            return initialReconnectDelay
        }
        return min(current * 2, maxReconnectDelay)
    }

    private func runLoop() async {
        let requesterID = UUID()
        var lastAttempt: StreamAttemptDiagnostics?
        defer { lastAttempt?.record(.requesterReturned) }
        while !Task.isCancelled {
            let diagnostics = StreamAttemptDiagnostics(requesterID: requesterID, sink: diagnosticsSink)
            lastAttempt = diagnostics
            attemptDiagnostics = diagnostics
            let connected = await runOnce(diagnostics: diagnostics)
            reconnectDelay = CommandemStream.nextReconnectDelay(current: reconnectDelay, connected: connected)
            if !Task.isCancelled {
                diagnostics.record(.reconnectScheduled, reason: connected ? .spoke : .noOutput,
                                   retryMS: Int64(reconnectDelay / 1_000_000))
            }
            try? await Task.sleep(nanoseconds: reconnectDelay)
        }
    }

    @discardableResult
    private func runOnce(diagnostics: StreamAttemptDiagnostics) async -> Bool {
        diagnostics.record(.attemptStarted)
        defer { diagnostics.record(.runOnceFinished) }
        guard let commandem = findCommandem() else {
            diagnostics.record(.binaryMissing, reason: .binaryUnavailable)
            model.markProjectFeedUnavailable(.binaryMissing)
            model.lastError =
                "commandem binary not found in the app bundle at Contents/Helpers/commandem, ~/go/bin, /opt/homebrew/bin, /usr/local/bin, or ~/.local/bin."
            model.streamConnected = false
            try? await Task.sleep(nanoseconds: 5_000_000_000)
            return false
        }
        model.commandemPath = commandem.path
        // Pair-once mobile access: the process is still app-supervised and is
        // torn down on quit, but an explicit keep-available choice restores it
        // once the CLI path is known on the next launch.
        if !LiveSoak.enabled && !SeededDemoWorkspace.active {
            WebServerSupervisor.shared.restoreIfEnabled(
                commandemPath: commandem.path, boundURL: WebBoundURL.fallback())
        }

        let process = Process()
        process.executableURL = commandem
        // NO --include-workbenches (reverted 2026-10-14 evening). Passing it
        // made every 3s snapshot carry 261 projects instead of 53 (208
        // agent-workbench lanes, each paying its own git+gh+claude+vscode
        // fetch), and the owner's app went laggy: HANG/STALL lines every few
        // seconds, the app at ~98% CPU, and hang samples naming
        // CommandemModel.projects.setter + the sidebar getters. Mission 800's
        // fetch-skip speedup belongs to the app too. Cost, stated plainly:
        // the sidebar's right-click "Workbenches" menu and the "N
        // workbenches" chip's tap-to-expand read lane rows from
        // model.projects and show none until the on-demand lane fetch lands
        // (lane claude-swift-flakefetch). The chip's COUNT still comes from
        // each base project's Go-side workbench_count, unaffected.
        process.arguments = SeededDemoWorkspace.active ? ["stream", "--interval", "3s"] : Self.streamArguments

        let outPipe = Pipe()
        process.standardOutput = outPipe
        // stderr is DRAINED (never left un-read: a full 64KB pipe buffer
        // would block a chatty child forever). Preserve the existing bounded
        // drain/join behavior; raw stderr is never presented or persisted.
        let errPipe = Pipe()
        process.standardError = errPipe
        func closeOriginalPipeHandles() {
            for handle in [outPipe.fileHandleForReading, outPipe.fileHandleForWriting,
                           errPipe.fileHandleForReading, errPipe.fileHandleForWriting] { try? handle.close() }
        }
        let attempt: StreamAttemptTransport
        do {
            attempt = try StreamAttemptTransport(stdout: outPipe.fileHandleForReading,
                stderr: errPipe.fileHandleForReading, diagnostics: diagnostics)
        } catch {
            closeOriginalPipeHandles()
            diagnostics.record(.spawnFailed, reason: .launchFailed, code: Int32(clamping: (error as NSError).code))
            model.markProjectFeedUnavailable(.spawnFailed)
            model.lastError = "commandem stream readers could not start; retrying"
            model.streamConnected = false
            return false
        }
        process.terminationHandler = { ended in
            ended.terminationHandler = nil
            diagnostics.record(.processExited,
                reason: ended.terminationReason == .uncaughtSignal ? .signalled : .exited,
                code: ended.terminationStatus)
            attempt.observeExit()
        }

        do {
            try process.run()
        } catch {
            process.terminationHandler = nil
            attempt.closeUnstarted()
            closeOriginalPipeHandles()
            diagnostics.record(.spawnFailed, reason: .launchFailed,
                               code: Int32(clamping: (error as NSError).code))
            model.markProjectFeedUnavailable(.spawnFailed)
            model.lastError = "commandem stream could not start; retrying"
            model.streamConnected = false
            return false
        }
        try? outPipe.fileHandleForReading.close()
        try? errPipe.fileHandleForReading.close()
        try? outPipe.fileHandleForWriting.close()
        try? errPipe.fileHandleForWriting.close()
        attempt.bind(pid: process.processIdentifier)
        currentAttempt = attempt
        diagnostics.record(.spawned, processID: process.processIdentifier)
        model.streamConnected = true
        model.lastError = nil

        // Fresh connection == clean notification slate. The server
        // seeds its attention baseline from the initial snapshot and
        // does NOT emit attention_enter for already-attention projects,
        // so a reconnect intentionally does not re-alert them.
        notifiedEpisode.removeAll()
        inAttention.removeAll()
        planBaseline = nil
        notifiedPlans.removeAll()
        for t in rearmTasks.values { t.cancel() }
        rearmTasks.removeAll()
        // Keep existing ordered one-example-account delivery, without an
        // unbounded queue. Byte receipt is stamped off main. A line blocked
        // on our MainActor is explicit backpressure, not child silence.
        let readTask = Task.detached { [weak self] in
            var buffer = Data()
            defer {
                if !buffer.isEmpty { diagnostics.discardedStdout(buffer.count) }
                if diagnostics.snapshot().discardedStdoutBytes > 0 {
                    diagnostics.record(.stdoutBufferDiscarded,
                        reason: attempt.readsAbandoned || attempt.isStopping ? .readerRetirement : .unterminatedLine)
                }
                diagnostics.record(.stdoutReaderReturned)
            }
            await attempt.drainStdout { chunk in
                if Task.isCancelled || attempt.isStopping || attempt.readsAbandoned {
                    diagnostics.discardedStdout(buffer.count + chunk.count)
                    buffer.removeAll(keepingCapacity: false)
                    return
                }
                buffer.append(chunk)
                var cursor = buffer.startIndex
                while let newline = buffer[cursor...].firstIndex(of: 0x0A) {
                    let start = cursor
                    let line = Data(buffer[cursor..<newline]); cursor = buffer.index(after: newline)
                    if line.isEmpty { continue }
                    if Task.isCancelled || attempt.isStopping || attempt.readsAbandoned {
                        diagnostics.discardedStdout(buffer.distance(from: start, to: buffer.endIndex))
                        buffer.removeAll(keepingCapacity: false)
                        return
                    }
                    diagnostics.parsedLine()
                    let delivered = await attempt.withLineDelivery {
                        await MainActor.run { [weak self] () -> Bool in
                            guard let self, self.currentAttempt === attempt,
                                  !attempt.isStopping, !attempt.readsAbandoned else { return false }
                            diagnostics.processedLine()
                            self.handle(line: line, diagnostics: diagnostics)
                            return true
                        }
                    }
                    if !delivered { diagnostics.discardedStdout(line.count + 1) }
                }
                if cursor > buffer.startIndex { buffer = Data(buffer[cursor...]) }
            }
        }
        let errTask = Task.detached {
            defer { diagnostics.record(.stderrReaderReturned) }
            var tail = Data()
            await attempt.drainStderr { chunk in
                tail.append(chunk)
                if tail.count > 4096 { tail.removeFirst(tail.count - 4096) }
            }
            // Raw stderr stays bounded in memory and is never persisted/UI.
            return CommandemExec.nativeText(tail)
        }
        let staleThreshold = self.staleThreshold, watchdogPoll = self.watchdogPollNanoseconds
        let watchdog = Task.detached { [weak self] in
            while !Task.isCancelled {
                do { try await Task.sleep(nanoseconds: watchdogPoll) }
                catch { return }
                guard !Task.isCancelled else { return }
                let progress = diagnostics.snapshot()
                let silence = progress.lastByteAgeMS ?? progress.elapsedMS
                if silence > Int64(staleThreshold * 1000) {
                    if attempt.isDeliveringLine {
                        diagnostics.record(.watchdogDeferred, reason: .mainBackpressure)
                        continue
                    }
                    diagnostics.record(.watchdogTermRequested, reason: .silence)
                    attempt.requestStop()
                    await MainActor.run { [weak self] in
                        guard !Task.isCancelled, let self, self.currentAttempt === attempt else { return }
                        self.model.markProjectFeedUnavailable(.streamSilence)
                        self.model.lastError = "stream stalled (no output in \(Int(staleThreshold))s); reconnecting"
                        self.model.streamConnected = false
                    }
                    return
                }
            }
        }
        defer { watchdog.cancel() }
        await withTaskCancellationHandler(operation: {
            await readTask.value
        }, onCancel: {
            attempt.requestStop(); readTask.cancel()
        })
        diagnostics.record(.readTaskAwaitFinished)
        watchdog.cancel()
        await watchdog.value
        // EOF and cancellation both request exact-child closure. Reader
        // return, pipe EOF, and actual child exit remain separate witnesses.
        attempt.requestStop()
        _ = await errTask.value
        let exitObserved = await attempt.waitForExit()
        flushMonitorDeltas()
        if currentAttempt === attempt { currentAttempt = nil }
        model.streamConnected = false
        let receivedLine = diagnostics.snapshot().parsedLines > 0
        guard exitObserved else {
            // Do not ask Foundation for terminationStatus while exit remains unobserved.
            // The old attempt retains only its own signal/diagnostic binding.
            model.markProjectFeedUnavailable(.exitPending)
            model.lastError = "commandem stream exit unconfirmed after stop; retrying"
            return receivedLine
        }
        let code = process.terminationStatus
        let signalExit = process.terminationReason == .uncaughtSignal
        model.markProjectFeedUnavailable(signalExit ? .signalled(code) : .exited(code))
        let detail = signalExit ? "signal \(code)" : "exit \(code)"
        model.lastError = receivedLine
            ? "commandem stream ended (\(detail)); retrying"
            : "commandem stream exited without output (\(detail)); retrying"
        return receivedLine
    }

    // handledEvents is the set of stream event names the switch below
    // acts on. Declared here (not just as switch cases) so WireVocabTests
    // can assert THIS list against contract/vocab.json instead of keeping
    // its own hand-typed copy that could drift from production. Keep in
    // sync with the switch in handle(line:).
    nonisolated static let handledEvents: Set<String> = [
        "hello", "snapshot", "attention_enter", "attention_leave",
        "approvals", "monitor_snapshot", "monitor_delta", "deploy_failed", "error",
    ]

    /// Apply the whole pendingMonitorDeltas run in ONE
    /// `CommandemMonitor.applying(_:to:)` batch call (one dictionary sweep,
    /// one final sort) instead of one call per delta. See
    /// pendingMonitorDeltas's doc comment for the trigger/evidence.
    /// Internal (not private), like `handle(line:)`, so the coalescing
    /// regression probe (CommandemMonitorDeltaCoalescingTests) can flush a
    /// trailing pending batch without needing a following line.
    func flushMonitorDeltas() {
        guard !pendingMonitorDeltas.isEmpty else { return }
        let batch = pendingMonitorDeltas
        pendingMonitorDeltas.removeAll(keepingCapacity: true)
        guard let current = model.monitorSnapshot,
              let next = CommandemMonitor.applying(batch, to: current) else {
            model.lastError = "monitor delta base mismatch; retaining the last snapshot until polling or stream recovery replaces it"
            return
        }
        model.monitorSnapshot = next
        var transitions: [CommandemMonitor.Transition] = []
        for delta in batch { transitions.append(contentsOf: CommandemMonitor.transitions(for: delta)) }
        let appended = model.monitorTransitions + transitions
        model.monitorTransitions = Array(appended.suffix(300))
        if model.lastError?.hasPrefix("monitor delta ") == true { model.lastError = nil }
    }

    func handle(line data: Data, diagnostics: StreamAttemptDiagnostics? = nil) {
        // Envelope failing to decode == a genuinely unknown transport
        // line: skip for forward-compat. A KNOWN event whose typed
        // payload then fails is a real problem, handled per-case.
        guard let env = try? JSONDecoder().decode(StreamEnvelope.self, from: data) else {
            return
        }
        // Flush any accumulated monitor_delta batch BEFORE handling any
        // OTHER event, so cross-event ordering is exactly as it was before
        // batching: a run of consecutive monitor_delta lines coalesces, but
        // the moment a different event needs model.monitorSnapshot (or just
        // needs to run in the original received order), pending deltas are
        // applied first. "monitor_delta" itself skips this -- see that case,
        // which enqueues instead of applying.
        if env.event != "monitor_delta" {
            flushMonitorDeltas()
        }
        switch env.event {
        case "hello":
            // A transport greeting cannot establish project-source recovery.
            model.lastError = nil
            // Turn the hello schema_version from decorative into a
            // diagnostic: if the Go stream is newer than the version this
            // app was built against, a breaking payload change is possible
            // and stale rendering would otherwise be a silent mystery.
            // Additive bumps are harmless (we ignore unknown events/keys),
            // so this is advisory, shown once.
            if let hello = try? JSONDecoder().decode(HelloPayload.self, from: data),
               hello.schemaVersion > streamSchemaVersionBuiltAgainst {
                model.lastError = "stream is schema v\(hello.schemaVersion); this app was built "
                    + "against v\(streamSchemaVersionBuiltAgainst) -- update Commandem.app if data looks off."
            }
        case "snapshot":
            do {
                let snap = try JSONDecoder().decode(SnapshotPayload.self, from: data)
                let receivedAt = Date()
                diagnostics?.decodedSnapshot()
                let admitsFreshProjectEffects = snap.stale == false && !snap.sourceAvailability.blocksProjectEffects
                if admitsFreshProjectEffects, !LiveSoak.ownsProjects { observePendingPlans(snap.projects) }
                var changed = false
                // Only reassign (and trigger the full SwiftUI re-diff +
                // didSet bucket recompute) when the decoded state actually
                // changed. The 15s keepalive arrives with a fresh fetched_at
                // the menubar doesn't decode, so the decoded projects are
                // identical here. (CommandemProject is Hashable -> Equatable.)
                // Under the soak the HARNESS owns the project list (it
                // synthesizes snapshot churn itself, and injects a work
                // project whose repo it can edit). Letting the real stream
                // also assign here would delete that project every few
                // seconds, so the pinned pane would thrash between mounted
                // and empty instead of holding the composition under test.
                if !LiveSoak.ownsProjects {
                    changed = model.acceptProjectSnapshot(snap.projects, stale: snap.stale,
                                                          sourceTime: snap.asOf, now: receivedAt,
                                                          availability: snap.sourceAvailability)
                }
                if admitsFreshProjectEffects, !LiveSoak.enabled, !SeededDemoWorkspace.active {
                    ChatRegistry.shared.restoreRetainedHistoryOnLaunch(model: model)
                    LiveChatRelaunchRecovery.active?.resume(model: model)
                }
                // Fleet-node attention rides the same snapshot event (S4).
                // Guarded assign under @Observable so an unchanged tick (the
                // common no-nodes case: always []) publishes nothing.
                if snap.fleetAttention != model.fleetAttention {
                    model.fleetAttention = snap.fleetAttention
                    changed = true
                }
                if snap.reviewTotal != model.reviewTotal {
                    model.reviewTotal = snap.reviewTotal
                    changed = true
                }
                // A lossy decode kept the good projects; report any dropped
                // ones instead of clearing the error. Guard the write: an
                // unconditional `= nil` still fires objectWillChange.
                var warnings: [String] = []
                switch snap.sourceAvailability {
                case .incomplete(let reason):
                    warnings.append("\(SourceAvailabilitySource.polaris.displayName) source incomplete (\(reason.caption))")
                case .invalid:
                    warnings.append("\(SourceAvailabilitySource.polaris.displayName) availability unreadable")
                case .notReported: break
                }
                if snap.dropped > 0 {
                    warnings.append("snapshot: dropped \(snap.dropped) malformed project(s) (schema drift?)")
                }
                if snap.stale == true {
                    if let date = snap.asOf {
                        warnings.append("snapshot: cached data, source as of \(date.formatted(.iso8601))")
                    } else {
                        warnings.append("snapshot: cached data, source time unavailable")
                    }
                } else if snap.stale == nil {
                    warnings.append("snapshot: freshness unavailable (invalid stale metadata)")
                }
                let newErr = warnings.isEmpty ? nil : warnings.joined(separator: "; ")
                if model.lastError != newErr {
                    model.lastError = newErr
                    changed = true
                }
                // Stamp lastUpdated ONLY on a real change. It's read by the
                // always-visible header (connectionStatus), so an unconditional
                // per-tick `Date()` invalidated the WHOLE window every few
                // seconds -- the engine behind the update-storm. An unchanged
                // keepalive tick now causes ZERO re-renders.
                if admitsFreshProjectEffects, changed, model.lastUpdated != receivedAt {
                    model.lastUpdated = receivedAt
                }
            } catch {
                model.markProjectFeedUnavailable(.snapshotDecodeFailed)
                // Schema drift between Go and this decoder: surface it
                // instead of silently blanking the project list.
                let msg = "snapshot decode failed: \(error)"
                if model.lastError != msg { model.lastError = msg }
            }
        case "attention_enter":
            guard !model.projectSourceAvailability.blocksProjectEffects else { return }
            if let payload = try? JSONDecoder().decode(ProjectPayload.self, from: data) {
                enterAttention(payload.project)
            }
        case "attention_leave":
            guard !model.projectSourceAvailability.blocksProjectEffects else { return }
            if let payload = try? JSONDecoder().decode(ProjectPayload.self, from: data) {
                leaveAttention(payload.project)
            }
        case "approvals":
            if let payload = try? JSONDecoder().decode(ApprovalsPayload.self, from: data) {
                let fresh = approvalNotificationCandidates(
                    notified: notifiedApprovalIDs, incoming: payload.items)
                notifiedApprovalIDs.formUnion(payload.items.map(\.id))
                for item in fresh {
                    let copy = approvalNotificationCopy(item)
                    NotificationManager.shared.post(
                        kind: .approval,
                        title: copy.title,
                        body: copy.body,
                        identifier: "commandem-approval:\(item.project):\(item.id)",
                        destination: "approval", reference: item.id,
                        project: item.project,
                        category: item.kind == "cap" ? ApprovalAttention.capCategory : nil)
                }
                // Guard: the approvals event can arrive per tick unchanged; a
                // wholesale reassign would re-render the badge + inbox each time.
                if payload.items != model.pendingApprovals {
                    model.pendingApprovals = payload.items
                }
            }
        case "deploy_failed":
            if let payload = try? JSONDecoder().decode(DeployFailedPayload.self, from: data) {
                let post = DeployFailedPayload.notification(for: payload)
                NotificationManager.shared.post(
                    kind: .deployFailed, title: post.title, body: post.body,
                    identifier: post.identifier,
                    destination: NotificationDestination.deployFailed, project: payload.project)
                model.flash(post.body)
            }
        case "monitor_snapshot":
            do {
                let payload = try JSONDecoder().decode(MonitorSnapshotPayload.self, from: data)
                if payload.snapshot != model.monitorSnapshot { model.monitorSnapshot = payload.snapshot }
                if model.lastError?.hasPrefix("monitor ") == true { model.lastError = nil }
            } catch {
                model.lastError = "monitor snapshot decode failed: \(error)"
            }
        case "monitor_delta":
            do {
                let payload = try JSONDecoder().decode(MonitorDeltaPayload.self, from: data)
                // Enqueue only -- do NOT apply here. A consecutive run of
                // monitor_delta lines accumulates in pendingMonitorDeltas and
                // is applied together by flushMonitorDeltas(), called either
                // above (the next non-monitor_delta line) or at the end of
                // this read loop's current drain. See pendingMonitorDeltas's
                // doc comment and CommandemMonitor.applying(_:to:) (batch
                // overload) for the full mechanism.
                pendingMonitorDeltas.append(payload.delta)
            } catch {
                model.lastError = "monitor delta decode failed: \(error)"
            }
        case "error":
            if let payload = try? JSONDecoder().decode(ErrorPayload.self, from: data) {
                if model.lastError != payload.message {
                    model.lastError = payload.message
                }
            }
        default:
            break
        }
    }

    // A pending plan is its own decision, even while another condition keeps
    // the project in attention. First fresh snapshot only seeds reconnect state.
    private func observePendingPlans(_ projects: [CommandemProject]) {
        let current = Set(projects.compactMap(pendingPlanNoticeIdentity))
        defer { planBaseline = current }
        guard let previous = planBaseline else { return }
        for project in projects {
            guard let identity = pendingPlanNoticeIdentity(project),
                  !previous.contains(identity), notifiedPlans.insert(identity).inserted else { continue }
            notifyAttention(project: project.name, reason: "plan awaiting approval", kind: .plan)
        }
    }

    // A project entered the attention bucket. Notify at most once per
    // episode; a re-entry while still within the cooldown of a recent
    // leave (the iterative-job flap) is intentionally silent.
    private func enterAttention(_ project: String) {
        inAttention.insert(project)
        rearmTasks[project]?.cancel()   // back in attention: cancel pending re-arm
        rearmTasks[project] = nil
        guard !notifiedEpisode.contains(project) else { return }
        notifiedEpisode.insert(project)
        // Resolve the WHY from the current snapshot so the
        // notification is actionable ("Acme Research finished")
        // instead of generic ("needs attention"). The reason
        // categorization mirrors rules.Bucket but runs Swift-side
        // because the stream protocol carries the attention event
        // without the reason text.
        let kind = attentionNotifKind(projects: model.projects, project: project)
        if let row = model.projects.first(where: { $0.name == project }),
           let identity = pendingPlanNoticeIdentity(row), !notifiedPlans.insert(identity).inserted { return }
        let reason = kind == .plan ? "plan awaiting approval" : attentionReason(for: project)
        notifyAttention(project: project, reason: reason, kind: kind)
    }

    private func attentionReason(for project: String) -> String {
        attentionReasonFromSnapshot(projects: model.projects, project: project)
    }

    // A project left attention. Re-arm its notification only after a
    // SUSTAINED absence, so active<->attention flapping (a research
    // job re-running every few minutes) does not re-alert each cycle.
    private func leaveAttention(_ project: String) {
        inAttention.remove(project)
        rearmTasks[project]?.cancel()
        rearmTasks[project] = Task { [weak self] in
            try? await Task.sleep(nanoseconds: UInt64(Self.rearmCooldown * 1_000_000_000))
            // INVARIANT (load-bearing): `try?` swallows the
            // CancellationError, so a cancelled task FALLS THROUGH to
            // here rather than exiting. The `!Task.isCancelled` check
            // below is the ONLY thing preventing a cancelled re-arm
            // from wrongly clearing notifiedEpisode and re-enabling
            // notification spam. Do not remove or reorder it.
            guard let self, !Task.isCancelled else { return }
            // Only re-arm if the project is STILL absent: a flap that
            // re-entered before the cooldown stays suppressed.
            if !self.inAttention.contains(project) {
                self.notifiedEpisode.remove(project)
            }
            self.rearmTasks[project] = nil
        }
    }

    private func findCommandem() -> URL? {
#if DEBUG
        if let fixture = OperationLiveFixture.configuration { return fixture.cli }
#endif
        return CommandemExec.commandemBinaryPath().map { URL(fileURLWithPath: $0) }
    }
}

// streamSchemaVersionBuiltAgainst is the stream SchemaVersion (internal/
// stream.SchemaVersion) this app was built against. The hello handler
// warns once if the live stream reports a higher one. Bump when the app
// is updated to handle a new breaking stream version.
private let streamSchemaVersionBuiltAgainst = 2

private struct HelloPayload: Decodable {
    let schemaVersion: Int
    enum CodingKeys: String, CodingKey { case schemaVersion = "schema_version" }
}

private struct StreamEnvelope: Decodable {
    let event: String
}

private struct SnapshotPayload: Decodable {
    let projects: [CommandemProject]
    let sourceAvailability: ProjectSourceAvailability
    // How many array elements failed to decode (schema drift on a single
    // project). Surfaced as a soft error; the good projects still render.
    let dropped: Int
    // Remote-node runs that need you (S4). Additive/omitted-when-empty, so an
    // absent key -> []; a decode failure on this optional field must never
    // blank the whole snapshot, hence the tolerant try?.
    let fleetAttention: [FleetAttnItem]
    // Missing, malformed or negative optional counts mean unavailable, never
    // zero. A partial/older server must still deliver its healthy projects.
    let reviewTotal: Int?
    // Missing stale is the older/fresh wire contract. A malformed value is
    // unknown, not fresh; retain healthy projects while disclosing that gap.
    let stale: Bool?
    let asOf: Date?
    private static let fractionalTime: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return f
    }()
    private static let plainTime = ISO8601DateFormatter()

    enum CodingKeys: String, CodingKey {
        case sourceAvailability = "source_availability"
        case projects
        case fleetAttention = "fleet_attention"
        case reviewTotal = "review_total"
        case stale
        case asOf = "as_of"
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        var arr = try c.nestedUnkeyedContainer(forKey: .projects)
        (projects, dropped) = try decodeLossyArray(CommandemProject.self, from: &arr)
        sourceAvailability = ProjectSourceAvailability.decode(from: c, forKey: .sourceAvailability)
        fleetAttention = (try? c.decodeIfPresent([FleetAttnItem].self,
                                                 forKey: .fleetAttention)) ?? []
        let count = try? c.decodeIfPresent(Int.self, forKey: .reviewTotal)
        reviewTotal = count.flatMap { $0 >= 0 ? $0 : nil }
        stale = c.contains(.stale) ? (try? c.decode(Bool.self, forKey: .stale)) : false
        if stale == true, let raw = try? c.decode(String.self, forKey: .asOf), GoTime.hasRealYear(raw) {
            asOf = Self.fractionalTime.date(from: raw) ?? Self.plainTime.date(from: raw)
        } else {
            asOf = nil
        }
    }
}

private struct ErrorPayload: Decodable {
    let message: String
}

private struct ProjectPayload: Decodable {
    let project: String
}

/// One new failed deploy receipt (Go: internal/deployalert, stream.EventDeployFailed).
struct DeployFailedPayload: Decodable, Equatable {
    let project: String
    var version: String? = nil
    var environment: String? = nil
    var forced: Bool? = nil
    var receipt_ts: String? = nil

    /// Wording and identity. Counts only a nonzero deploy_command exit; it does
    /// not claim anything about post-deploy monitor checks (unknown here).
    static func notification(for p: DeployFailedPayload) -> (title: String, body: String, identifier: String) {
        var body = "\(p.project) deploy failed"
        if let v = p.version, !v.isEmpty { body += " (\(v))" }
        if p.forced == true { body += ", forced past the readiness gate" }
        return ("Deploy failed", body,
                "commandem-deploy:\(p.project):\(p.environment ?? ""):\(p.receipt_ts ?? "")")
    }
}

private struct ApprovalsPayload: Decodable {
    let items: [ApprovalItem]
}

private struct MonitorSnapshotPayload: Decodable {
    let generation: String
    let snapshot: CommandemMonitor.Snapshot
}

private struct MonitorDeltaPayload: Decodable {
    let delta: CommandemMonitor.Delta
}

func approvalNotificationCandidates(notified: Set<String>, incoming: [ApprovalItem])
    -> [ApprovalItem] {
    incoming.filter { !notified.contains($0.id) }
}

func approvalNotificationCopy(_ item: ApprovalItem) -> (title: String, body: String) {
    ApprovalAttention.copy(for: item, privacy: PrivacyModePrefs.effective(project: item.project))
}

/// Fire a native macOS notification when a project enters the attention
/// bucket. Uses `osascript display notification` (the simplest path that
/// works for an unsigned SwiftPM-built .app — UNUserNotificationCenter
/// requires entitlements that we'd add when we ship a real signed app).
/// reason is a contextual phrase the caller derives from snapshot state
/// ("finished", "check failing", "needs attention"); it goes verbatim
/// after the project name in the body text.
private struct PlanNoticeIdentity: Hashable {
    let project: String
    let run: String
}

private func pendingPlanNoticeIdentity(_ project: CommandemProject) -> PlanNoticeIdentity? {
    guard let agent = project.agent, AgentPhase.matches(agent.phase, AgentPhase.needsApproval) else { return nil }
    let run = agent.runID.flatMap { $0.isEmpty ? nil : $0 } ?? agent.task ?? "legacy"
    return PlanNoticeIdentity(project: project.name, run: run)
}

func attentionNotifKind(projects: [CommandemProject], project: String) -> NotifKind {
    // Go's SuggestAction says "approve" only when its reason chain reached an
    // agent plan awaiting approval (pending tool approvals report "open" and
    // have their own `approvals` event). A plan is an approval, so it keeps
    // the plan kind and interrupts under interrupts=approvals; every other
    // attention entry stays the quiet attention kind.
    guard let row = projects.first(where: { $0.name == project }) else { return .attention }
    return AgentPhase.matches(row.agent?.phase, AgentPhase.needsApproval) || row.action?.kind == "approve" ? .plan : .attention
}

private func notifyAttention(project: String, reason: String, kind: NotifKind) {
    // Posted through NotificationManager so a CLICK activates Commandem, not
    // Script Editor (the old osascript-attribution bug). It falls back to
    // osascript when there's no usable app bundle / authorization.
    //
    // The title is the ORCHESTRATION voice: the fleet agent (Em by default) is
    // the proactive layer telling you what needs you, so it speaks AS the named
    // agent. The body stays the factual reason. AgentIdentityPrefs.name is read
    // at post time, so a rename in Settings flows here immediately.
    NotificationManager.shared.post(kind: kind,
                                    title: AgentIdentityPrefs.name,
                                    body: project + " " + reason,
                                    destination: kind == .plan ? NotificationDestination.inbox
                                                               : NotificationDestination.project,
                                    project: project)
}

// attentionReasonFromSnapshot maps a project's current snapshot state
// to a short imperative phrase for use in notifications. Closest match
// wins; "needs attention" is the catch-all. Shared between the live
// CommandemStream (which passes model.projects) and tests (which pass a
// synthetic snapshot).
func attentionReasonFromSnapshot(projects: [CommandemProject],
                                 project: String) -> String {
    guard let p = projects.first(where: { $0.name == project }) else {
        return "needs attention"
    }
    if let n = p.gh?.awaitingMyReview, n > 0 {
        return n == 1 ? "has a PR awaiting your review"
                      : "has \(n) PRs awaiting your review"
    }
    if let phase = p.agent?.phase {
        // Typed enum, not raw strings: the wire value is "awaiting-approval"
        // (hyphen) -- this branch was previously dead because it compared
        // against "awaiting_approval" (underscore). AgentPhase makes such a
        // typo a compile error instead of a silently-dead branch.
        switch AgentPhase(rawValue: phase) {
        case .planned: return "agent plan ready for review"
        case .awaitingApproval: return "agent awaiting approval"
        case .awaitingContextReview: return "quota continuation awaiting context decision"
        case .failed: return "agent run failed"
        default: break
        }
    }
    // Long-run completed: process exited AND a last_completion is
    // recorded. Distinct from "still running" or "check failing".
    if p.runningPID == nil,
       let lc = p.lastCompletion, !lc.isEmpty {
        return "finished (\(lc))"
    }
    if let ok = p.checkOK, !ok {
        return "check failing"
    }
    if let err = p.error, !err.isEmpty {
        return "error: \(err)"
    }
    return "needs attention"
}
