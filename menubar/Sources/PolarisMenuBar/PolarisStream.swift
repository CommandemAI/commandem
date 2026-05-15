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
@MainActor
final class PolarisStream {
    private let model: PolarisModel
    private var task: Task<Void, Never>?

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

        do {
            for try await line in outPipe.fileHandleForReading.bytes.lines {
                if Task.isCancelled { break }
                if let data = line.data(using: .utf8) {
                    handle(line: data)
                }
            }
        } catch {
            model.lastError = "stream read: \(error.localizedDescription)"
        }

        process.terminate()
        process.waitUntilExit()
        model.streamConnected = false
    }

    private func handle(line data: Data) {
        do {
            let env = try JSONDecoder().decode(StreamEnvelope.self, from: data)
            switch env.event {
            case "hello":
                model.lastError = nil
            case "snapshot":
                let snap = try JSONDecoder().decode(SnapshotPayload.self, from: data)
                model.projects = snap.projects
                model.lastUpdated = Date()
            case "attention_enter":
                if let payload = try? JSONDecoder().decode(ProjectPayload.self, from: data) {
                    notifyAttention(project: payload.project)
                }
            case "attention_leave":
                // Snapshot reconciliation handles UI for the leaving case;
                // we don't fire a "no longer needs attention" notification
                // because it would be noisy on ack/snooze actions.
                break
            case "error":
                if let payload = try? JSONDecoder().decode(ErrorPayload.self, from: data) {
                    model.lastError = payload.message
                }
            default:
                break
            }
        } catch {
            // Skip unparseable lines.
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
