import Foundation
import Security

// WebServerSupervisor owns the app-supervised `commandem web --allow-dispatch`
// child process -- the one GUI-startable server behind "Connect your phone".
//
// This is NOT CommandemExec (capture-and-exit): the web server is a long-lived
// process the app tracks, exposes live status for, and TEARS DOWN on quit --
// modeled on TerminalRegistry / ChatRegistry (app-lifetime singleton owning a
// process, stopAll() on quit). It starts only after an explicit user action;
// that action may also opt into restoring the supervised child on later app
// launches. The token and opt-in survive, the child never outlives the app.
//
// The pure pieces (token generation, bound-URL derivation, and the state
// machine with the process injected) are split out so they are unit-testable
// WITHOUT spawning a real server:
//   - WebToken      -- >=32-char token generation + idempotent 0600 file store
//   - WebBoundURL   -- Tailscale-else-hostname URL derivation (twin of Go's
//                      detectWebURL, used as the fallback + the tested piece)
//   - WebServerState + the launcher protocol -- the stopped->starting->running
//                      ->stopped machine, driven by an injectable launcher

// MARK: - Pure: token

enum WebToken {
    /// The dispatch floor the Go `web` verb enforces (webDispatchTokenLen).
    static let minLength = 32

    /// A fresh 32-byte (64 hex char) token from the system CSPRNG. Well above
    /// the >=32-char dispatch floor.
    static func generate() -> String {
        var bytes = [UInt8](repeating: 0, count: 32)
        let rc = SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes)
        if rc != errSecSuccess {
            // Fall back to arc4random (still CSPRNG-backed on Darwin) so token
            // creation never silently produces a weak/empty value.
            for i in bytes.indices { bytes[i] = UInt8.random(in: 0...255) }
        }
        return bytes.map { String(format: "%02x", $0) }.joined()
    }

    static func isValid(_ token: String) -> Bool {
        token.trimmingCharacters(in: .whitespacesAndNewlines).count >= minLength
    }

    /// Idempotent: return the existing token if the file already holds a valid
    /// one (so a phone paired against it keeps working across restarts), else
    /// generate a fresh token, write it at 0600, and return it. The token file
    /// lives OUTSIDE the repo (support dir), so gitignore is moot -- 0600 is
    /// what keeps it from other local users. Never logs the value.
    @discardableResult
    static func ensure(at url: URL) throws -> String {
        let fm = FileManager.default
        if let data = try? Data(contentsOf: url),
           let existing = String(data: data, encoding: .utf8)?
               .trimmingCharacters(in: .whitespacesAndNewlines),
           isValid(existing) {
            // Re-assert 0600 in case the file was created loosely elsewhere.
            try? fm.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
            return existing
        }
        let token = generate()
        try fm.createDirectory(at: url.deletingLastPathComponent(),
                               withIntermediateDirectories: true)
        // Create with 0600 from the start (don't write world-readable then
        // tighten -- close the race).
        fm.createFile(atPath: url.path, contents: Data(token.utf8),
                      attributes: [.posixPermissions: 0o600])
        try fm.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
        return token
    }
}

// MARK: - Pure: bound URL

// WebBoundURL is the Swift twin of the Go core's detectWebURL: prefer the
// Tailscale MagicDNS name (trailing dot trimmed), else <hostname>.local. The
// RUNTIME path shells `commandem pair --show-url` so the tailscale probe lives
// in ONE place (Go); this helper is the last-resort fallback (hostname only,
// no tailscale probe Swift-side) and the unit-tested derivation. The scheme is
// https://, matching detectWebURL since the 2026-11-24 transport decision: the
// server refuses plain HTTP from anywhere but this Mac and Tailscale
// (docs/pairing-transport.md), so advertising http:// would show the owner an
// address a phone cannot use.
enum WebBoundURL {
    static let defaultPort = 7375

    static func derive(tailscaleDNSName: String?, hostname: String, port: Int = defaultPort) -> String {
        if let ts = tailscaleDNSName?.trimmingCharacters(in: .whitespaces),
           !ts.isEmpty {
            let host = ts.hasSuffix(".") ? String(ts.dropLast()) : ts
            if !host.isEmpty { return "https://\(host):\(port)" }
        }
        var host = hostname.trimmingCharacters(in: .whitespaces)
        if host.isEmpty { host = "localhost" }
        // Match detectWebURL: a bare single-label host gets .local appended so a
        // phone can resolve it via mDNS; a host that already has a dot is left.
        if !host.hasSuffix(".local") && !host.contains(".") {
            host += ".local"
        }
        return "https://\(host):\(port)"
    }

    /// The hostname-only fallback URL (no tailscale probe), used when
    /// `pair --show-url` is unavailable. NEVER blocks: ProcessInfo.hostName
    /// is a blocking DNS/mDNS lookup (convicted: a 494 s launch freeze, main
    /// thread in -[NSHost blockingResolveUntil:]). The name is resolved once
    /// off the main thread; until it lands this returns a localhost URL.
    static func fallback(port: Int = defaultPort,
                         cache: LocalHostNameCache = .shared) -> String {
        // Unresolved: plain localhost (derive would append ".local" to it).
        guard let name = cache.currentName() else { return "https://localhost:\(port)" }
        return derive(tailscaleDNSName: nil, hostname: name, port: port)
    }
}

/// Resolve-once, off-main cache for the machine's host name. `currentName()`
/// is a lock-protected read that starts the background resolve on first use
/// and returns nil until it finishes.
final class LocalHostNameCache: @unchecked Sendable {
    static let shared = LocalHostNameCache(provider: LocalHostNameCache.systemName)

    private let provider: @Sendable () -> String
    private let lock = NSLock()
    private var name: String?
    private var started = false

    init(provider: @escaping @Sendable () -> String) { self.provider = provider }

    /// gethostname(2) reads the kernel's value; it does no DNS.
    static let systemName: @Sendable () -> String = {
        var buf = [CChar](repeating: 0, count: 256)
        guard gethostname(&buf, buf.count - 1) == 0 else { return "" }
        return String(cString: buf)
    }

    func currentName() -> String? {
        lock.lock()
        let cached = name
        let shouldStart = !started
        started = true
        lock.unlock()
        if shouldStart {
            DispatchQueue.global(qos: .utility).async { [self] in
                let resolved = provider().trimmingCharacters(in: .whitespaces)
                lock.lock()
                name = resolved.isEmpty ? nil : resolved
                lock.unlock()
            }
        }
        return cached
    }
}

// MARK: - Persisted availability choice

enum WebServerPrefs {
    static let keepAvailableKey = "commandem.keepPhoneAccessAvailable"
    /// Off by default: phone access listens on this Mac and Tailscale only.
    /// On adds the local network (`--listen-lan`); those devices must use HTTPS.
    static let allowLANKey = "commandem.phoneAccessAllowLAN"

    static func allowLAN(defaults: UserDefaults = .standard) -> Bool {
        defaults.bool(forKey: allowLANKey)
    }

    static func keepAvailable(defaults: UserDefaults = .standard) -> Bool {
        defaults.bool(forKey: keepAvailableKey)
    }

    static func setKeepAvailable(_ value: Bool, defaults: UserDefaults = .standard) {
        defaults.set(value, forKey: keepAvailableKey)
    }
}

// MARK: - Pure: launch arguments

enum WebLaunchArguments {
    /// `commandem web` arguments. `--listen-lan` is passed only when the owner
    /// turned on "Allow devices on my local network"; the default binds this
    /// Mac and Tailscale only.
    static func build(tokenFile: String, allowLAN: Bool) -> [String] {
        var args = ["web", "--token-file", tokenFile, "--allow-dispatch"]
        if allowLAN { args.append("--listen-lan") }
        return args
    }
}

// MARK: - State machine + launcher seam

enum WebServerState: Equatable {
    case stopped
    case starting
    case running(url: String)
    case failed(String)

    var isActive: Bool {
        switch self {
        case .starting, .running: return true
        case .stopped, .failed: return false
        }
    }
    var boundURL: String? {
        if case let .running(url) = self { return url }
        return nil
    }
    var label: String {
        switch self {
        case .stopped: return "Stopped"
        case .starting: return "Starting…"
        case .running: return "Running"
        case .failed(let m): return "Failed: \(m)"
        }
    }
}

// The process the supervisor tracks, abstracted so a unit test can inject a
// fake and drive the state machine without spawning a real server.
protocol WebProcessHandle: AnyObject {
    var isRunning: Bool { get }
    var failureDetail: String? { get }
    func terminate()
}

extension WebProcessHandle {
    var failureDetail: String? { nil }
}

@MainActor
protocol WebProcessLauncher {
    /// Launch `commandem web --token-file <f> --allow-dispatch`. `onExit` is
    /// invoked (on the main actor) with the exit code when the process ends.
    func launch(commandemPath: String, tokenFile: String, allowLAN: Bool,
                onExit: @escaping (Int32) -> Void) throws -> WebProcessHandle
}

// Real launcher: wraps a Foundation Process. Binding is the Go default
// (this Mac and Tailscale on 7375), plus the LAN only with allowLAN. stderr is drained into a bounded private buffer solely to
// classify a bind conflict; raw process output is never rendered or logged.
final class RealWebProcessLauncher: WebProcessLauncher {
    private final class Diagnostics {
        private let lock = NSLock()
        private var bytes = Data()
        private let limit = 8 * 1024

        func append(_ next: Data) {
            guard !next.isEmpty else { return }
            lock.lock()
            bytes.append(next)
            if bytes.count > limit { bytes.removeFirst(bytes.count - limit) }
            lock.unlock()
        }

        var failureDetail: String? {
            lock.lock()
            let text = String(decoding: bytes, as: UTF8.self).lowercased()
            lock.unlock()
            if text.contains("address already in use") {
                return "Port 7375 is already in use by another service. Stop it, then start phone access again."
            }
            return nil
        }
    }

    private final class Handle: WebProcessHandle {
        let process: Process
        let diagnostics: Diagnostics
        init(_ p: Process, diagnostics: Diagnostics) {
            process = p
            self.diagnostics = diagnostics
        }
        var isRunning: Bool { process.isRunning }
        var failureDetail: String? { diagnostics.failureDetail }
        func terminate() { if process.isRunning { process.terminate() } }
    }

    func launch(commandemPath: String, tokenFile: String, allowLAN: Bool,
                onExit: @escaping (Int32) -> Void) throws -> WebProcessHandle {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: commandemPath)
        p.arguments = WebLaunchArguments.build(tokenFile: tokenFile, allowLAN: allowLAN)
        p.standardOutput = FileHandle.nullDevice
        let stderr = Pipe()
        let diagnostics = Diagnostics()
        stderr.fileHandleForReading.readabilityHandler = { handle in
            diagnostics.append(handle.availableData)
        }
        p.standardError = stderr
        p.terminationHandler = { proc in
            stderr.fileHandleForReading.readabilityHandler = nil
            diagnostics.append(stderr.fileHandleForReading.readDataToEndOfFile())
            let code = proc.terminationStatus
            DispatchQueue.main.async { onExit(code) }
        }
        try p.run()
        return Handle(p, diagnostics: diagnostics)
    }
}

// MARK: - Supervisor

@MainActor
final class WebServerSupervisor: ObservableObject {
    static let shared = WebServerSupervisor()

    @Published private(set) var state: WebServerState = .stopped

    private var handle: WebProcessHandle?
    private var activeLaunch: UUID?
    private var launcher: WebProcessLauncher = RealWebProcessLauncher()
    private var userStopped = false
    private var boundURL: String = ""
    private var didAttemptRestore = false
    private var reachabilityTask: Task<Void, Never>?

    // The token file lives in the support dir (outside the repo), 0600.
    var tokenFileURL: URL { ThemeStore.supportDir.appendingPathComponent("web-dispatch-token") }

    // internal (not private) so a unit test can build an isolated instance and
    // drive the state machine with a fake launcher; the app always uses .shared.
    init() {}

    /// Restore the supervised server once per app process, and only after the
    /// user explicitly opted in. CommandemStream calls this after it resolves
    /// the installed CLI path, avoiding a launch-order race with nil.
    @discardableResult
    func restoreIfEnabled(commandemPath: String?, boundURL: String,
                          defaults: UserDefaults = .standard,
                          launcher override: WebProcessLauncher? = nil) -> Bool {
        guard !didAttemptRestore else { return false }
        didAttemptRestore = true
        guard WebServerPrefs.keepAvailable(defaults: defaults) else { return false }
        start(commandemPath: commandemPath, boundURL: boundURL,
              allowLAN: WebServerPrefs.allowLAN(defaults: defaults), launcher: override)
        return true
    }

    /// Start the server. Ensures a >=32-char dispatch token exists (0600),
    /// records the advertised bound URL, and spawns the tracked child. State
    /// goes stopped/failed -> starting; the view's reachability poll flips it
    /// to running once the port answers. Idempotent while already active.
    func start(commandemPath: String?, boundURL: String, allowLAN: Bool = false,
               launcher override: WebProcessLauncher? = nil) {
        guard !state.isActive else { return }
        guard let commandemPath else {
            state = .failed("commandem binary not found")
            return
        }
        if let override { launcher = override }
        self.boundURL = boundURL
        userStopped = false
        let tokenFile = tokenFileURL
        do {
            _ = try WebToken.ensure(at: tokenFile)
        } catch {
            state = .failed("could not write the dispatch token")
            return
        }
        state = .starting
        let launch = UUID()
        activeLaunch = launch
        do {
            handle = try launcher.launch(commandemPath: commandemPath,
                                         tokenFile: tokenFile.path,
                                         allowLAN: allowLAN) { [weak self] code in
                self?.processDidExit(code, launch: launch)
            }
            beginReachabilityMonitoring(launch: launch)
        } catch {
            activeLaunch = nil
            handle = nil
            state = .failed("could not start the server")
        }
    }

    /// Explicit user stop. Terminates the child; the exit handler is treated as
    /// intentional (state -> stopped, not failed).
    func stop() {
        activeLaunch = nil
        userStopped = true
        reachabilityTask?.cancel()
        reachabilityTask = nil
        handle?.terminate()
        handle = nil
        state = .stopped
    }

    /// Called by the flow's poll with the loopback reachability result. Flips
    /// starting -> running once the port answers (and the child is alive), and
    /// notices a running server that stopped answering.
    func noteReachable(_ reachable: Bool) {
        guard handle?.isRunning ?? false else { return }
        if reachable {
            if state != .running(url: boundURL) { state = .running(url: boundURL) }
        }
    }

    /// Refresh the address shown after the async Tailscale/MagicDNS lookup.
    /// The listener binds this Mac and Tailscale (plus the LAN only when opted in); this is its advertised URL.
    func updateBoundURL(_ url: String) {
        let next = url.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !next.isEmpty else { return }
        boundURL = next
        if case .running = state { state = .running(url: next) }
    }

    private func processDidExit(_ code: Int32, launch: UUID) {
        guard activeLaunch == launch else { return }
        activeLaunch = nil
        reachabilityTask?.cancel()
        reachabilityTask = nil
        let failureDetail = handle?.failureDetail
        handle = nil
        if userStopped {
            state = .stopped
        } else {
            state = code == 0 ? .stopped : .failed(
                failureDetail ?? "server exited (code \(code))")
        }
    }

    /// App / window teardown: terminate the child so it never outlives the UI
    /// (the TerminalRegistry.stopAll / ChatRegistry.stopAll discipline).
    /// Idempotent.
    func stopAll() {
        activeLaunch = nil
        userStopped = true
        reachabilityTask?.cancel()
        reachabilityTask = nil
        handle?.terminate()
        handle = nil
        if state.isActive { state = .stopped }
    }

    /// Keep status truthful even when the pairing sheet is closed. This
    /// matters for launch restoration: no view has to appear before Home can
    /// report that the listener is reachable.
    private func beginReachabilityMonitoring(launch: UUID) {
        reachabilityTask?.cancel()
        reachabilityTask = Task { [weak self] in
            while !Task.isCancelled {
                guard let self, self.activeLaunch == launch, self.state.isActive else { return }
                let reachable = await Self.loopbackReachable()
                guard self.activeLaunch == launch, !Task.isCancelled else { return }
                self.noteReachable(reachable)
                if reachable { return }
                try? await Task.sleep(nanoseconds: 1_500_000_000)
            }
        }
    }

    nonisolated private static func loopbackReachable() async -> Bool {
        var request = URLRequest(url: URL(string: "http://127.0.0.1:7375/")!)
        request.timeoutInterval = 2
        request.httpMethod = "HEAD"
        let config = URLSessionConfiguration.ephemeral
        config.timeoutIntervalForRequest = 2
        let session = URLSession(configuration: config)
        do {
            let (_, response) = try await session.data(for: request)
            return response is HTTPURLResponse
        } catch {
            return false
        }
    }
}
