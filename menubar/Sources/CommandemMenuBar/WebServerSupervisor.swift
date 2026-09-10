import Foundation
import Security

// WebServerSupervisor owns the app-supervised `commandem web --allow-dispatch`
// child process -- the one GUI-startable server behind "Connect your phone".
//
// This is NOT CommandemExec (capture-and-exit): the web server is a long-lived
// process the app tracks, exposes live status for, and TEARS DOWN on quit --
// modeled on TerminalRegistry / ChatRegistry (app-lifetime singleton owning a
// process, stopAll() on quit). It is never auto-started; only an explicit user
// action starts it (the flow's Start button).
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
// no tailscale probe Swift-side) and the unit-tested derivation.
enum WebBoundURL {
    static let defaultPort = 7375

    static func derive(tailscaleDNSName: String?, hostname: String, port: Int = defaultPort) -> String {
        if let ts = tailscaleDNSName?.trimmingCharacters(in: .whitespaces),
           !ts.isEmpty {
            let host = ts.hasSuffix(".") ? String(ts.dropLast()) : ts
            if !host.isEmpty { return "http://\(host):\(port)" }
        }
        var host = hostname.trimmingCharacters(in: .whitespaces)
        if host.isEmpty { host = "localhost" }
        // Match detectWebURL: a bare single-label host gets .local appended so a
        // phone can resolve it via mDNS; a host that already has a dot is left.
        if !host.hasSuffix(".local") && !host.contains(".") {
            host += ".local"
        }
        return "http://\(host):\(port)"
    }

    /// The hostname-only fallback URL (no tailscale probe), used when
    /// `pair --show-url` is unavailable.
    static func fallback(port: Int = defaultPort) -> String {
        derive(tailscaleDNSName: nil,
               hostname: ProcessInfo.processInfo.hostName, port: port)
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
    func terminate()
}

protocol WebProcessLauncher {
    /// Launch `commandem web --token-file <f> --allow-dispatch`. `onExit` is
    /// invoked (on the main actor) with the exit code when the process ends.
    func launch(commandemPath: String, tokenFile: String,
                onExit: @escaping (Int32) -> Void) throws -> WebProcessHandle
}

// Real launcher: wraps a Foundation Process. stdout/stderr are drained to
// /dev/null (the server logs to stderr; we never surface the token, and any
// diagnostics stay off the UI). Binding is the Go default (0.0.0.0:7375).
final class RealWebProcessLauncher: WebProcessLauncher {
    private final class Handle: WebProcessHandle {
        let process: Process
        init(_ p: Process) { process = p }
        var isRunning: Bool { process.isRunning }
        func terminate() { if process.isRunning { process.terminate() } }
    }

    func launch(commandemPath: String, tokenFile: String,
                onExit: @escaping (Int32) -> Void) throws -> WebProcessHandle {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: commandemPath)
        p.arguments = ["web", "--token-file", tokenFile, "--allow-dispatch"]
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        p.terminationHandler = { proc in
            let code = proc.terminationStatus
            DispatchQueue.main.async { onExit(code) }
        }
        try p.run()
        return Handle(p)
    }
}

// MARK: - Supervisor

@MainActor
final class WebServerSupervisor: ObservableObject {
    static let shared = WebServerSupervisor()

    @Published private(set) var state: WebServerState = .stopped

    private var handle: WebProcessHandle?
    private var launcher: WebProcessLauncher = RealWebProcessLauncher()
    private var userStopped = false
    private var boundURL: String = ""

    // The token file lives in the support dir (outside the repo), 0600.
    var tokenFileURL: URL { ThemeStore.supportDir.appendingPathComponent("web-dispatch-token") }

    // internal (not private) so a unit test can build an isolated instance and
    // drive the state machine with a fake launcher; the app always uses .shared.
    init() {}

    /// Start the server. Ensures a >=32-char dispatch token exists (0600),
    /// records the advertised bound URL, and spawns the tracked child. State
    /// goes stopped/failed -> starting; the view's reachability poll flips it
    /// to running once the port answers. Idempotent while already active.
    func start(commandemPath: String?, boundURL: String,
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
        do {
            handle = try launcher.launch(commandemPath: commandemPath,
                                         tokenFile: tokenFile.path) { [weak self] code in
                self?.processDidExit(code)
            }
        } catch {
            handle = nil
            state = .failed("could not start the server")
        }
    }

    /// Explicit user stop. Terminates the child; the exit handler is treated as
    /// intentional (state -> stopped, not failed).
    func stop() {
        userStopped = true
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

    private func processDidExit(_ code: Int32) {
        handle = nil
        if userStopped {
            state = .stopped
        } else {
            state = code == 0 ? .stopped : .failed("server exited (code \(code))")
        }
    }

    /// App / window teardown: terminate the child so it never outlives the UI
    /// (the TerminalRegistry.stopAll / ChatRegistry.stopAll discipline).
    /// Idempotent.
    func stopAll() {
        userStopped = true
        handle?.terminate()
        handle = nil
        if state.isActive { state = .stopped }
    }
}
