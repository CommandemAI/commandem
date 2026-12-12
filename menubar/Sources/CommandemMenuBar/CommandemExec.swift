import Foundation

// CommandemExec runs a subprocess to completion and captures its
// output. The commandem-specific `capture` is the main caller (ask's
// plan, approve's output, a one-shot log tail) — unlike
// CommandemDispatch which is fire-and-forget. The lower-level
// `captureRaw` lets the Diff and Shell panes drive arbitrary
// binaries (git, /bin/zsh) without polluting their callers with
// the Process boilerplate. Still pure transport: it shells out
// and hands back stdout/stderr/exit; no logic in Swift.
enum CommandemExec {
    /// Resolve the CLI without relying on a GUI process's minimal PATH. App
    /// Intents use the same lookup as the live stream, so Siri queries cannot
    /// silently point at a different installation than the desktop app.
    static func commandemBinaryPath(home: String = NSHomeDirectory(),
                                    environment: [String: String] = ProcessInfo.processInfo.environment,
                                    bundleURL: URL = Bundle.main.bundleURL,
                                    isExecutable: (String) -> Bool = {
                                        FileManager.default.isExecutableFile(atPath: $0)
                                    }) -> String? {
        if SeededDemoWorkspace.requested(environment: environment) {
            guard let exact = SeededDemoWorkspace.context?.cli.path, isExecutable(exact) else { return nil }
            return exact
        }
        if PrivateDemoLaunch.requested(environment) {
            guard environment["COMMANDEM_PRIVATE_DEMO"] == "1",
                  let exact = environment["COMMANDEM_PRIVATE_DEMO_CLI"], isExecutable(exact) else { return nil }
            return exact
        }
        // Packaged applications carry their version-matched CLI. Demo
        // admission above stays authoritative; developer builds without this
        // helper retain the existing external fallback order below.
        let bundled = bundleURL.appendingPathComponent("Contents/Helpers/commandem").path
        if isExecutable(bundled) { return bundled }
        var candidates: [String] = []
        for name in ["commandem", "polaris"] {
            candidates += [
                "\(home)/go/bin/\(name)",
                "/opt/homebrew/bin/\(name)",
                "/usr/local/bin/\(name)",
                "\(home)/.local/bin/\(name)",
            ]
        }
        return candidates.first(where: isExecutable)
    }

    /// Decode subprocess bytes into a string that is NATIVELY Swift-owned, and
    /// trim it without going through Foundation.
    ///
    /// This looks like a style nit and is actually a freeze fix. The previous
    /// spelling was
    ///
    ///     String(data: d, encoding: .utf8)?.trimmingCharacters(in: .whitespacesAndNewlines)
    ///
    /// and `trimmingCharacters` is an NSString bridge: its result is a LAZILY
    /// BRIDGED `__NSCFString`, not a native Swift string. Every subprocess
    /// capture in the app -- git diff, git log, every `commandem` call -- came
    /// back bridged, and those strings are then stored in view values
    /// (`DiffText.raw` is the whole diff).
    ///
    /// SwiftUI compares a view's value on every AttributeGraph update to decide
    /// whether to re-run its body. For a NATIVE string that comparison hits the
    /// fast path and short-circuits outright when both sides share storage --
    /// which is the norm, since the value only changes when the diff reloads.
    /// For a BRIDGED one there is no fast UTF-8 buffer, so `==` falls into
    /// `_stringCompareSlow`: full Unicode NFC normalization, character by
    /// character, through `-[__NSCFString _fastCStringContents:]`, over the
    /// entire diff, on every update.
    ///
    /// The 2026-08-11 soak capture is 1077 of 1610 main-thread samples in
    /// exactly that one chain (AGGraphSetOutputValue -> LayoutDescriptor
    /// ::compare -> AGDispatchEquatable -> _stringCompareSlow), which is why
    /// the pane wedged for 5-21s under load while its own render caps were all
    /// holding. Keep this native: it is the difference between an O(1)
    /// short-circuit and re-normalizing a megabyte per frame.
    static func nativeText(_ data: Data) -> String {
        // String(decoding:as:) always yields native storage (and repairs
        // invalid UTF-8 rather than returning nil, so partial output survives).
        let s = String(decoding: data, as: UTF8.self)
        guard let first = s.firstIndex(where: { !$0.isWhitespace }),
              let last = s.lastIndex(where: { !$0.isWhitespace })
        else { return "" }  // all-whitespace or empty
        // Slicing a native string keeps it native, unlike trimmingCharacters.
        return String(s[first...last])
    }

    struct Result {
        let ok: Bool
        let output: String  // stdout ONLY, trimmed
        let stderr: String  // stderr ONLY, trimmed
        let exitCode: Int32
        var didNotStart = false

        // combined concatenates stdout then stderr (NOT interleaved — the
        // two are read from separate pipes, so original ordering is gone).
        // Use it for human-facing "show me what happened" display,
        // especially error paths: commandem and git print their diagnostics
        // to stderr, so an error message built from `output` alone would
        // be blank. JSON consumers must keep decoding `output` — that
        // separation is the whole point (a stderr warning can no longer
        // corrupt a `--json` payload).
        var combined: String {
            if stderr.isEmpty { return output }
            if output.isEmpty { return stderr }
            return output + "\n" + stderr
        }
    }

    /// Admission never blocks its caller. Only eight owned worker threads
    /// may spawn or wait on a child. The rest wait as FIFO closures.
    private enum CaptureWorkers {
        private static let lock = NSLock()
        private static let limit = 8
        private static var running = 0
        private static var pending: [@Sendable () -> Void] = []

        static func submit(_ work: @escaping @Sendable () -> Void) {
            let start = lock.withLock {
                guard running < limit else {
                    pending.append(work)
                    return false
                }
                running += 1
                return true
            }
            guard start else { return }
            Thread.detachNewThread {
                var current: (@Sendable () -> Void)? = work
                while let job = current {
                    job()
                    current = lock.withLock {
                        guard !pending.isEmpty else {
                            running -= 1
                            return nil
                        }
                        return pending.removeFirst()
                    }
                }
            }
        }
    }

    // captureRaw runs `binary <args>` in cwd off the main actor and
    // returns when it exits. Generic over the binary so the Diff
    // pane can call git directly and the Shell pane can call
    // /bin/zsh -c. stdout and stderr are captured on SEPARATE pipes:
    // `.output` is stdout only, so a consumer that parses it (JSON,
    // porcelain, a drafted commit message) can never be corrupted by a
    // stderr diagnostic; `.stderr`/`.combined` carry the rest. (The
    // Shell tab's quick-runner wants genuinely interleaved text — it
    // streams from its own single merged pipe in CommandemShell and does
    // not go through here.) The capture worker polls both pipes and stdin
    // together so full pipes cannot block one another.
    // `stdin`, when non-nil, is written to the child's stdin then closed --
    // for verbs that read a patch (e.g. `manifest --write`).
    // Perf tracing: times every subprocess this chokepoint runs (which
    // `commandem`/git verb, how long, on which thread) so a "what's causing
    // the delay" question is answered with measurements, not guesses. Enabled
    // by EITHER POLARIS_PERF=1 in the env OR a marker file at
    // ~/.commandem-perf-on -- the marker path lets a NORMALLY-launched app
    // (no custom env, no --stderr) still trace, writing to a fixed log the
    // reader tails. Free when off (the Date() reads + writes are all gated).
    static let perfLogPath = (NSHomeDirectory() as NSString)
        .appendingPathComponent(".commandem-perf.log")
    static let perfEnabled: Bool = {
        traceEnabled(environment: ProcessInfo.processInfo.environment) {
            let marker = (NSHomeDirectory() as NSString).appendingPathComponent(".commandem-perf-on")
            return FileManager.default.fileExists(atPath: marker)
        }
    }()
    static func traceEnabled(environment: [String: String], markerExists: () -> Bool) -> Bool {
        if PrivateDemoLaunch.requested(environment) { return false }
        if environment["POLARIS_PERF"] != nil { return true }
        return markerExists()
    }
    static let perfWriter = PerfLogWriter(path: perfLogPath)
    // perfWrite enqueues onto the writer's private queue, so tracing never
    // adds cost to the main thread it's measuring. The log is capped at
    // ~20 MB (one rotation to .1).
    static func perfWrite(_ s: String) {
        guard perfEnabled else { return }
        perfWriter.append(s)
    }

    /// SUBPROC line. The old "SUBPROC <n>ms -- <label>" prefix is unchanged;
    /// an ISO-8601 timestamp is appended as " @<ts>" so the log can be windowed.
    static func subprocLine(runMs: Int, label: String, at date: Date = Date()) -> String {
        "SUBPROC \(runMs)ms -- \(label) @\(ISO8601DateFormatter().string(from: date))"
    }

    private static let captureActivityLock = NSLock()
    private static var activeCaptures: [UUID: (label: String, started: TimeInterval)] = [:]

    static func captureActivity(now: TimeInterval = ProcessInfo.processInfo.systemUptime) -> String {
        captureActivityLock.withLock {
            let oldest = activeCaptures.values.min { $0.started < $1.started }
            let age = oldest.map { String(format: "%.3fs", max(0, now - $0.started)) } ?? "-"
            return "captures=\(activeCaptures.count) oldestCapture=\(oldest?.label ?? "-")@\(age)"
        }
    }

    static func captureRaw(binary: String, args: [String], cwd: String?,
                           stdin: String? = nil, timeout: TimeInterval? = nil,
                           environment: [String: String]? = nil) async -> Result {
        let perfT0 = perfEnabled ? Date() : nil
        let perfLabel = perfEnabled
            ? "\((binary as NSString).lastPathComponent) \(args.prefix(3).joined(separator: " "))"
            : ""
        let onMain = perfEnabled && Thread.isMainThread
        let id = UUID()
        // Executable name only. Arguments can include prompts or credentials.
        let label = (binary as NSString).lastPathComponent.prefix(80).map {
            $0.isLetter || $0.isNumber || "._-".contains($0) ? $0 : "_"
        }
        captureActivityLock.withLock {
            activeCaptures[id] = (String(label), ProcessInfo.processInfo.systemUptime)
        }
        return await withCheckedContinuation { cont in
            CaptureWorkers.submit {
                defer { _ = captureActivityLock.withLock { activeCaptures.removeValue(forKey: id) } }
                if let perfT0 {
                    let spawnDelay = Int(Date().timeIntervalSince(perfT0) * 1000)
                    if spawnDelay > 4 || onMain {
                        perfWrite("enqueue+spawn \(spawnDelay)ms\(onMain ? " CALLED-ON-MAIN" : "") -- \(perfLabel)")
                    }
                }
                let runT0 = perfT0 != nil ? Date() : nil
                let result: Result
                do {
                    // Global captures do not inherit an originating tab's privacy metadata.
                    let output = try CaptureChild.run(binary: binary, args: args, cwd: cwd,
                        stdin: stdin.map { Data($0.utf8) },
                        environment: environment ?? CommandemDispatchPrivacy.environment(privacyMode: .standard),
                        timeout: timeout)
                    result = Result(ok: output.status == 0, output: nativeText(output.stdout),
                                    stderr: nativeText(output.stderr), exitCode: output.status)
                } catch CaptureChild.Failure.timeout {
                    result = Result(ok: false, output: "",
                                    stderr: "Subprocess exceeded its capture timeout.", exitCode: -1)
                } catch CaptureChild.Failure.notStarted(let error) {
                    result = Result(ok: false, output: "spawn failed: \(error.localizedDescription)",
                                    stderr: "", exitCode: -1, didNotStart: true)
                } catch {
                    result = Result(ok: false, output: "capture failed: \(error.localizedDescription)",
                                    stderr: "", exitCode: -1)
                }
                if let runT0 {
                    let runMs = Int(Date().timeIntervalSince(runT0) * 1000)
                    perfWrite(subprocLine(runMs: runMs, label: perfLabel))
                }
                cont.resume(returning: result)
            }
        }
    }

    // capture is the commandem-flavored wrapper: takes a path the
    // window resolves once via `which commandem`, refuses cleanly if
    // it's missing. Most window features call this one.
    static func capture(commandemPath: String?, _ args: [String],
                        stdin: String? = nil, timeout: TimeInterval? = nil,
                        environment: [String: String]? = nil) async -> Result {
        guard let commandemPath else {
            return Result(ok: false,
                          output: "commandem path not resolved yet.",
                          stderr: "",
                          exitCode: -1,
                          didNotStart: true)
        }
        return await captureRaw(binary: commandemPath, args: args, cwd: nil, stdin: stdin,
                                timeout: timeout, environment: environment)
    }
}
