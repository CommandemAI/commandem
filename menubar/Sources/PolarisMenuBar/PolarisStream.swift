import Foundation

// PolarisStream spawns `polaris stream` as a long-lived subprocess and
// parses its NDJSON output line-by-line, updating the bound model on
// the main actor. If the subprocess dies (e.g., beacon disappeared,
// polaris was upgraded), the stream pauses for 2s and respawns; the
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
@MainActor
final class PolarisStream {
    private let model: PolarisModel
    private var task: Task<Void, Never>?

    // Notification-episode state. notifiedEpisode = projects already
    // alerted for their CURRENT attention episode; cleared per project
    // only after rearmCooldown of sustained absence.
    private var inAttention: Set<String> = []
    private var notifiedEpisode: Set<String> = []
    private var rearmTasks: [String: Task<Void, Never>] = [:]

    // Wall-clock of the last line of ANY kind received from the child.
    // The watchdog gates on liveness (bytes flowing), NOT on snapshot
    // decode success: the Go stream emits `error` events (no snapshot)
    // every tick during a source outage, and a schema-drift snapshot
    // fails to decode - in both cases the child is alive and emitting,
    // so keying the watchdog on decoded snapshots alone would kill a
    // healthy child every ~staleThreshold seconds (a respawn storm in
    // exactly the degraded conditions where stability matters most).
    private var lastLineAt = Date()

    private static let rearmCooldown: Double = 600   // 10 min sustained leave re-arms
    private static let staleThreshold: Double = 20   // 20s of silence == stalled

    init(model: PolarisModel) {
        self.model = model
    }

    func start() {
        guard task == nil else { return }
        task = Task { [weak self] in
            await self?.runLoop()
        }
    }

    func stop() {
        task?.cancel()
        task = nil
        for t in rearmTasks.values { t.cancel() }
        rearmTasks.removeAll()
    }

    private func runLoop() async {
        while !Task.isCancelled {
            await runOnce()
            // Backoff before respawn so a misconfigured polaris doesn't
            // spin a tight crash loop.
            try? await Task.sleep(nanoseconds: 2_000_000_000)
        }
    }

    private func runOnce() async {
        guard let polaris = findPolaris() else {
            model.lastError =
                "polaris binary not found in ~/go/bin, /usr/local/bin, or /opt/homebrew/bin."
            model.streamConnected = false
            try? await Task.sleep(nanoseconds: 5_000_000_000)
            return
        }
        model.polarisPath = polaris.path

        let process = Process()
        process.executableURL = polaris
        process.arguments = ["stream", "--interval", "3s"]

        let outPipe = Pipe()
        process.standardOutput = outPipe
        process.standardError = Pipe()  // discard

        do {
            try process.run()
        } catch {
            model.lastError = "spawn failed: \(error.localizedDescription)"
            model.streamConnected = false
            return
        }
        model.streamConnected = true
        model.lastError = nil

        // Fresh connection == clean notification slate. The server
        // seeds its attention baseline from the initial snapshot and
        // does NOT emit attention_enter for already-attention projects,
        // so a reconnect intentionally does not re-alert them.
        notifiedEpisode.removeAll()
        inAttention.removeAll()
        for t in rearmTasks.values { t.cancel() }
        rearmTasks.removeAll()
        lastLineAt = Date()

        // Watchdog: if the child goes silent without EOF, terminate it
        // so the read loop ends and runLoop respawns.
        let watchdog = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 5_000_000_000)
                guard let self else { return }
                if Date().timeIntervalSince(self.lastLineAt) > Self.staleThreshold {
                    self.model.lastError = "stream stalled (no output in \(Int(Self.staleThreshold))s); reconnecting"
                    self.model.streamConnected = false
                    process.terminate()
                    return
                }
            }
        }
        defer { watchdog.cancel() }

        // Reader on a DETACHED task: byte->line accumulator off main
        // actor (same fix as PolarisChat / PolarisLog). The watchdog
        // above mutates model.lastError on its own main hop; the
        // per-line state writes here go through MainActor.run.
        let readTask = Task.detached { [weak self] in
            let h = outPipe.fileHandleForReading
            var buffer = Data()
            while !Task.isCancelled {
                let chunk = h.availableData
                if chunk.isEmpty { break }  // EOF
                buffer.append(chunk)
                while let nl = buffer.firstIndex(of: 0x0A) {
                    let lineData = Data(buffer[buffer.startIndex..<nl])
                    buffer.removeSubrange(buffer.startIndex...nl)
                    if lineData.isEmpty { continue }
                    await MainActor.run { [weak self] in
                        guard let self else { return }
                        // ANY line proves the child is alive (liveness),
                        // even a forward-compat unknown line or an
                        // `error` event. Decode correctness is surfaced
                        // separately via model.lastError.
                        self.lastLineAt = Date()
                        self.handle(line: lineData)
                    }
                }
            }
        }
        await readTask.value

        process.terminate()
        process.waitUntilExit()
        model.streamConnected = false
    }

    private func handle(line data: Data) {
        // Envelope failing to decode == a genuinely unknown transport
        // line: skip for forward-compat. A KNOWN event whose typed
        // payload then fails is a real problem, handled per-case.
        guard let env = try? JSONDecoder().decode(StreamEnvelope.self, from: data) else {
            return
        }
        switch env.event {
        case "hello":
            model.lastError = nil
        case "snapshot":
            do {
                let snap = try JSONDecoder().decode(SnapshotPayload.self, from: data)
                model.projects = snap.projects
                model.lastUpdated = Date()
                model.lastError = nil
            } catch {
                // Schema drift between Go and this decoder: surface it
                // instead of silently blanking the project list.
                model.lastError = "snapshot decode failed: \(error)"
            }
        case "attention_enter":
            if let payload = try? JSONDecoder().decode(ProjectPayload.self, from: data) {
                enterAttention(payload.project)
            }
        case "attention_leave":
            if let payload = try? JSONDecoder().decode(ProjectPayload.self, from: data) {
                leaveAttention(payload.project)
            }
        case "error":
            if let payload = try? JSONDecoder().decode(ErrorPayload.self, from: data) {
                model.lastError = payload.message
            }
        default:
            break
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
        notifyAttention(project: project)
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

    private func findPolaris() -> URL? {
        let home = NSHomeDirectory()
        let candidates = [
            "\(home)/go/bin/polaris",
            "/opt/homebrew/bin/polaris",
            "/usr/local/bin/polaris",
            "\(home)/.local/bin/polaris",
        ]
        for path in candidates {
            if FileManager.default.isExecutableFile(atPath: path) {
                return URL(fileURLWithPath: path)
            }
        }
        return nil
    }
}

private struct StreamEnvelope: Decodable {
    let event: String
}

private struct SnapshotPayload: Decodable {
    let projects: [PolarisProject]
}

private struct ErrorPayload: Decodable {
    let message: String
}

private struct ProjectPayload: Decodable {
    let project: String
}

/// Fire a native macOS notification when a project enters the attention
/// bucket. Uses `osascript display notification` (the simplest path that
/// works for an unsigned SwiftPM-built .app — UNUserNotificationCenter
/// requires entitlements that we'd add when we ship a real signed app).
private func notifyAttention(project: String) {
    // Escape backslash + double-quote for safe AppleScript embedding.
    let escaped = project
        .replacingOccurrences(of: "\\", with: "\\\\")
        .replacingOccurrences(of: "\"", with: "\\\"")
    let script = "display notification \"\(escaped) needs attention\" with title \"polaris\""

    let task = Process()
    task.executableURL = URL(fileURLWithPath: "/usr/bin/osascript")
    task.arguments = ["-e", script]
    task.standardOutput = FileHandle.nullDevice
    task.standardError = FileHandle.nullDevice
    try? task.run()
}
