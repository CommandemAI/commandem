import Foundation

/// Mission m-60289f3a (chat-survive-app-recovery): the Swift-side half of
/// "a forced recovery DETACHES rather than reaps owned proxies, and the
/// next launch ADOPTS a live proxy over unix-v1 instead of killing it."
/// The Go kernel (internal/chattransport) and its CLI host/attach bridge
/// (cmd/commandem/chat_transport*.go) are built and proven with real
/// processes; this file is the first Swift consumer.
///
/// DEFAULT OFF for this first landing (the design doc's own instruction,
/// so the mechanism can be stress-tested before it becomes the default):
/// ChatTransportPrefs.enabled gates every behavior below. With it off,
/// CommandemChat.start() is byte-for-byte what it always was (plain
/// anonymous-pipe stdio), and the launch-time reservation step below is a
/// no-op (every ledger entry's transportDir is nil when nothing ever opts
/// in, so there is nothing to reserve).
enum ChatTransportPrefs {
    static let enabledKey = "commandem.chatTransportEnabled"

    static var enabled: Bool {
        TestPrefsOverride.defaults.bool(forKey: enabledKey)
    }

    /// Mirrors the Go side's own restriction (chat_transport.go's
    /// resolveChatTransportScope): claude/codex/gemini only, and ONLY
    /// `standard` privacy -- item 8 of the design doc's Swift follow-up
    /// list. An incognito/strict session must never be opted into a
    /// transport whose private-mode retention policy the Go side has not
    /// yet decided (resolveChatTransportScope refuses it outright today;
    /// this is the matching Swift-side refusal so the app never even
    /// ATTEMPTS a transport spawn that the CLI would reject).
    static func eligible(agent: String, privacyMode: PrivacyMode) -> Bool {
        guard enabled, privacyMode == .standard else { return false }
        let a = agent.isEmpty ? "claude" : agent
        return a == "claude" || a == "codex" || a == "gemini"
    }
}

enum ChatTransportAdoption {
    // MARK: - Pure decision table (unit-tested with fakes; no I/O here)

    /// What one real adoption ATTEMPT came back with. Production supplies
    /// this from a real spawn+dial; tests supply it directly.
    enum AttemptOutcome: Equatable {
        case adopted(generation: UInt64)
        case failed(reason: String)
    }

    /// The full decision, always carrying a reason when it is NOT an
    /// adoption -- this is the "adoption decision table (adopt vs reap
    /// reasons)" the mission's test plan calls for. Every case other than
    /// `.adopted` leaves the ledger entry for the EXISTING, unchanged
    /// orphan reconciler to handle (ChatProcessLedger.
    /// reconcileOrphansFromPreviousLaunch) -- this type never reaps
    /// anything itself; it only ever decides whether to try to adopt.
    enum Disposition: Equatable {
        case adopted(generation: UInt64)
        case notEligible(String)
        case attemptFailed(String)
    }

    /// Pure core: given one ledger entry's recorded transport directory and
    /// whether the feature is armed, decide whether an attempt should even
    /// be MADE, and fold in its result. `attempt` is invoked AT MOST ONCE,
    /// and only when eligible -- so an ineligible entry (feature off, no
    /// directory recorded) never pays for a real dial attempt at all.
    static func decide(transportDir: String?, featureEnabled: Bool,
                       attempt: () -> AttemptOutcome) -> Disposition {
        guard featureEnabled else { return .notEligible("transport feature disabled") }
        guard let dir = transportDir, !dir.isEmpty else {
            return .notEligible("no transport directory recorded for this entry")
        }
        switch attempt() {
        case .adopted(let generation): return .adopted(generation: generation)
        case .failed(let reason): return .attemptFailed(reason)
        }
    }

    // MARK: - Naming helpers (pure)

    /// A private, exclusive directory for one chat's descriptor.json/socket.
    /// 0700 is REQUIRED by the Go publisher (publishChatTransportDescriptor-
    /// WithControl refuses a parent that is not exactly 0700).
    static func freshTransportDirectory(baseDir: URL = ThemeStore.supportDir) -> URL {
        baseDir.appendingPathComponent("chat_transport", isDirectory: true)
            .appendingPathComponent(UUID().uuidString, isDirectory: true)
    }

    /// A stable, non-empty, <=256-byte UTF-8 tab identity (chattransport's
    /// own Scope.valid() bound) derived from the pane/tab namespace a chat
    /// was spawned for, falling back to the project name for a bare
    /// instance that was never attributed to a registry pane.
    static func tabIdentity(preferenceKey: String, project: String) -> String {
        let base = preferenceKey.isEmpty ? project : preferenceKey
        let trimmed = String(base.prefix(256))
        return trimmed.isEmpty ? "chat" : trimmed
    }

    /// Resolves the Go CLI's path synchronously, for use at app launch
    /// (CommandemApp.init, before the model/stream has resolved its own
    /// copy asynchronously). Mirrors RenderWatch's private resolver of the
    /// same name/purpose rather than depending on it, since that one is
    /// deliberately kept free of the model layer too.
    static func resolveCommandemPathForLaunch() -> String? {
        let home = FileManager.default.homeDirectoryForCurrentUser.path
        for candidate in ["\(home)/go/bin/commandem", "/usr/local/bin/commandem", "/opt/homebrew/bin/commandem"]
        where FileManager.default.isExecutableFile(atPath: candidate) {
            return candidate
        }
        return nil
    }

    // MARK: - The real launch-time reservation step

    /// How long ONE entry's attach attempt may run before this step gives
    /// up on it and leaves it for the unchanged orphan reconciler. This runs
    /// at app launch, before any window is shown -- bounded and small on
    /// purpose, same discipline as ChatProcessLedger's own bounded `ps`
    /// lookups at this exact call site.
    static let attachAttemptTimeout: TimeInterval = 2.5

    /// Must run BEFORE ChatProcessLedger.reconcileOrphansFromPreviousLaunch
    /// (CommandemApp's launch sequence), which would otherwise SIGTERM a
    /// transport-capable orphan as a plain dead-owner -- correct for a
    /// non-transport chat, but exactly the premature reap this Mission
    /// exists to avoid for one that might still be adoptable. A no-op when
    /// the feature has never been armed (no entry carries a transportDir).
    @MainActor
    static func reserveAdoptableEntries(commandemPath: String?) {
        guard case .available(let entries) = ChatProcessLedger.observedSnapshot() else { return }
        for entry in entries where entry.transportDir != nil {
            reserve(entry, commandemPath: commandemPath)
        }
    }

    @MainActor
    private static func reserve(_ entry: ChatProcessLedger.Entry, commandemPath: String?) {
        var spawned: (process: Process, inPipe: Pipe, outPipe: Pipe, leftover: Data)?
        let disposition = decide(transportDir: entry.transportDir, featureEnabled: ChatTransportPrefs.enabled) {
            guard let commandemPath, let dir = entry.transportDir else {
                return .failed(reason: "commandem binary path or transport directory unavailable")
            }
            guard let result = attachProcess(commandemPath: commandemPath, project: entry.project,
                                              directory: dir, generation: entry.transportGeneration ?? 0,
                                              timeout: attachAttemptTimeout) else {
                return .failed(reason: "dial attempt failed, timed out, or the host was unreachable")
            }
            spawned = (result.process, result.inPipe, result.outPipe, result.leftover)
            return .adopted(generation: result.generation)
        }
        switch disposition {
        case .notEligible(let reason):
            ChatTrace.note("TRANSPORT-ADOPT-SKIPPED pid=\(entry.pid) project=\(entry.project) "
                + "agent=\(entry.agent) reason=\(reason)")
        case .attemptFailed(let reason):
            ChatTrace.note("TRANSPORT-ADOPT-FAILED pid=\(entry.pid) project=\(entry.project) "
                + "agent=\(entry.agent) reason=\(reason) (left for ordinary orphan reconciliation)")
            if let pref = entry.preferenceKey, !pref.isEmpty {
                // The honest "could not keep this" notice (design doc item 6):
                // reuses the EXISTING interrupted-tab marker, so a tab that
                // genuinely cannot be reattached (dead host, expired
                // DetachedTTL, a foreign/incompatible descriptor) renders
                // the same disclosed banner an ordinary crash orphan already
                // gets -- never a silent, misleading "nothing happened".
                ChatInterruptedPrefs.mark(for: ChatRegistry.chatStorageKey(for: pref, agent: entry.agent))
            }
        case .adopted(let generation):
            guard let spawned else { return } // defensive; decide() only returns .adopted when attempt() did
            ChatTrace.note("TRANSPORT-ADOPTED pid=\(spawned.process.processIdentifier) "
                + "generation=\(generation) project=\(entry.project) agent=\(entry.agent) "
                + "(was pid=\(entry.pid))")
            ChatProcessLedger.replaceAdopted(old: entry, newPID: spawned.process.processIdentifier,
                                             transportDir: entry.transportDir ?? "", generation: generation)
            guard let pref = entry.preferenceKey, !pref.isEmpty else {
                // No pane namespace to wire into -- keep the adopted process
                // alive and ledgered (a later `chat` verb invocation, or a
                // future UI, can still reach it); nothing more to do here.
                return
            }
            let chat = ChatRegistry.shared.chat(project: entry.project, key: pref, agent: entry.agent)
            chat.adoptTransportProcess(spawned.process, inPipe: spawned.inPipe, outPipe: spawned.outPipe,
                                       leftover: spawned.leftover, project: entry.project, agent: entry.agent,
                                       transportDir: entry.transportDir ?? "", transportGeneration: generation,
                                       commandemPath: commandemPath)
        }
    }

    /// Spawns the real `commandem chat --transport-attach` bridge and waits,
    /// bounded, for its "attached" control line (success) or exit/timeout
    /// (failure). Returns the running process + pipes on success so the
    /// caller can wire them into a live CommandemChat without re-reading
    /// anything already consumed here.
    private static func attachProcess(commandemPath: String, project: String, directory: String,
                                       generation: UInt64, timeout: TimeInterval)
    -> (process: Process, inPipe: Pipe, outPipe: Pipe, generation: UInt64, leftover: Data)? {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: commandemPath)
        p.arguments = ["chat", "--transport=unix-v1", "--transport-attach",
                       "--transport-dir=\(directory)", "--transport-generation=\(generation)",
                       "--transport-offset=0", project]
        let inPipe = Pipe()
        let outPipe = Pipe()
        p.standardInput = inPipe
        p.standardOutput = outPipe
        p.standardError = Pipe()
        do { try p.run() } catch { return nil }
        guard let seen = awaitAttachedControlLine(outPipe.fileHandleForReading, timeout: timeout) else {
            p.terminate()
            return nil
        }
        // Any bytes read past the "attached" line's own newline (a second
        // line arriving in the SAME underlying read syscall -- plausible,
        // since "ready" can follow almost immediately for a fresh, empty
        // session) must not be dropped: they are real stdout bytes the
        // pipe will never redeliver. Replay them through the exact same
        // line-handling path a normal spawn's readTask uses, via one
        // synchronous handle() call per line, BEFORE the caller starts its
        // own ongoing read loop on the same descriptor.
        return (p, inPipe, outPipe, seen.generation, seen.leftover)
    }

    /// Blocking, bounded read of the bridge's first stdout bytes looking for
    /// its "attached" control line. This runs OFF the main actor (see
    /// reserve's caller in CommandemApp, which this step's own doc comment
    /// requires run before any window is shown -- a brief, bounded,
    /// launch-time wait, the same class as the ledger's own `ps` lookups at
    /// this exact call site) and is injectable in spirit via the pure
    /// `decide` function above, which is what the unit tests exercise.
    /// Returns any bytes read PAST the attached line's own newline as
    /// `leftover`, so the caller can hand them to the adopted chat's normal
    /// line handler instead of silently dropping already-consumed pipe data.
    private static func awaitAttachedControlLine(_ handle: FileHandle, timeout: TimeInterval)
    -> (generation: UInt64, leftover: Data)? {
        let descriptor = handle.fileDescriptor
        let flags = fcntl(descriptor, F_GETFL)
        guard flags >= 0, fcntl(descriptor, F_SETFL, flags | O_NONBLOCK) == 0 else { return nil }
        // adoptTransportProcess's own reader expects ordinary BLOCKING
        // semantics on this exact descriptor (the same contract start()'s
        // readTask relies on) -- restore it on every exit path, or a live
        // EAGAIN would misread as EOF the instant this function returns.
        defer { _ = fcntl(descriptor, F_SETFL, flags) }
        let deadline = Date().addingTimeInterval(timeout)
        var buffer = Data()
        while Date() < deadline {
            var chunk = [UInt8](repeating: 0, count: 4096)
            let n = chunk.withUnsafeMutableBytes { raw in read(descriptor, raw.baseAddress, raw.count) }
            if n > 0 {
                buffer.append(contentsOf: chunk.prefix(n))
                while let nl = buffer.firstIndex(of: 0x0A) {
                    let line = buffer.prefix(upTo: nl)
                    let rest = buffer.suffix(from: buffer.index(after: nl))
                    if let control = try? JSONDecoder().decode(
                        CommandemChat.ChatTransportControlLine.self, from: Data(line)),
                       control.kind == "attached" {
                        return (control.generation, Data(rest))
                    }
                    buffer.removeSubrange(buffer.startIndex...nl)
                }
            } else if n == 0 {
                return nil // the bridge exited without ever reporting attached
            } else if errno != EAGAIN && errno != EWOULDBLOCK {
                return nil
            } else {
                usleep(10_000)
            }
        }
        return nil
    }
}
