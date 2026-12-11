import SwiftUI

/// Developer install from inside the app (Mission m-1bc9e5a5). Runs
/// `./menubar/build.sh release install` from the primary checkout through
/// `commandem slot run`, off the main thread, and reports progress and result.
@MainActor
final class DevInstallRunner: ObservableObject {
    enum State: Equatable {
        case idle
        case running(String)
        case succeeded
        case failed(String)
    }
    @Published private(set) var state: State = .idle

    /// The source checkout the app knows: COMMANDEM_REPO_DIR, then ~/Code/Commandem,
    /// accepted only when it holds the build script. Nil hides the action.
    nonisolated static func sourceCheckout(environment: [String: String] = ProcessInfo.processInfo.environment,
                                           home: String = NSHomeDirectory()) -> URL? {
        let candidates = [environment["COMMANDEM_REPO_DIR"], home + "/Code/Commandem"]
            .compactMap { $0 }.filter { !$0.isEmpty }
        for dir in candidates {
            let fm = FileManager.default
            if fm.fileExists(atPath: dir + "/.git"), fm.isExecutableFile(atPath: dir + "/menubar/build.sh") {
                return URL(fileURLWithPath: dir, isDirectory: true)
            }
        }
        return nil
    }

    func start(checkout: URL, commandemPath: String) {
        if case .running = state { return }
        state = .running("Starting")
        Task.detached(priority: .utility) { [weak self] in
            let result = Self.run(checkout: checkout, commandemPath: commandemPath) { line in
                Task { @MainActor in
                    if case .running = self?.state { self?.state = .running(line) }
                }
            }
            await MainActor.run { self?.state = result }
        }
    }

    nonisolated private static func git(_ args: [String], in dir: URL) -> String? {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/git")
        p.arguments = ["-C", dir.path] + args
        let out = Pipe()
        p.standardOutput = out; p.standardError = FileHandle.nullDevice
        guard (try? p.run()) != nil else { return nil }
        let data = out.fileHandleForReading.readDataToEndOfFile()
        p.waitUntilExit()
        return String(data: data, encoding: .utf8)?.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    nonisolated private static func run(checkout: URL, commandemPath: String,
                                        progress: @escaping @Sendable (String) -> Void) -> State {
        // Install only from main HEAD in the primary checkout (CLAUDE.md).
        let branch = git(["rev-parse", "--abbrev-ref", "HEAD"], in: checkout)
        guard branch == "main" else {
            return .failed("The checkout is on \(branch ?? "an unknown branch"), not main. Nothing was built.")
        }
        let p = Process()
        p.executableURL = URL(fileURLWithPath: commandemPath.isEmpty ? "/usr/bin/env" : commandemPath)
        let base = ["slot", "run", "--label", "app-install", "--", "./menubar/build.sh", "release", "install"]
        p.arguments = commandemPath.isEmpty ? ["commandem"] + base : base
        p.currentDirectoryURL = checkout
        let pipe = Pipe()
        p.standardOutput = pipe; p.standardError = pipe
        var tail: [String] = []
        let lock = NSLock()
        pipe.fileHandleForReading.readabilityHandler = { h in
            let data = h.availableData
            guard !data.isEmpty, let text = String(data: data, encoding: .utf8) else { return }
            let lines = text.split(whereSeparator: \.isNewline).map(String.init).filter { !$0.isEmpty }
            lock.lock(); tail = Array((tail + lines).suffix(6)); lock.unlock()
            if let last = lines.last { progress(String(last.prefix(120))) }
        }
        do { try p.run() } catch { return .failed("Could not start the build: \(error.localizedDescription)") }
        p.waitUntilExit()
        pipe.fileHandleForReading.readabilityHandler = nil
        lock.lock(); let last = tail.suffix(3).joined(separator: "\n"); lock.unlock()
        return p.terminationStatus == 0 ? .succeeded
            : .failed("The build exited with status \(p.terminationStatus).\n\(last)")
    }
}

/// Settings > System > Diagnostics: stored debug switches and developer install.
struct DiagnosticsSettingsSection: View {
    let commandemPath: String
    /// Test and snapshot seams; production uses the process environment and support dir.
    private let environment: [String: String]
    private let supportDir: URL
    private let onRelaunch: () -> Void
    @State private var checkout: URL?

    @State private var stored: [String: String]
    @State private var loaded: Bool
    @State private var checkoutResolved: Bool
    @State private var saveError: String?
    @StateObject private var installer = DevInstallRunner()

    init(commandemPath: String, environment: [String: String] = ProcessInfo.processInfo.environment,
         supportDir: URL = CommandemSupportDir.resolved,
         checkout: URL?? = nil,
         initialStored: [String: String]? = nil,
         onRelaunch: @escaping () -> Void = { Task { @MainActor in AppUpdateWatch.relaunch(requester: .button) } }) {
        self.commandemPath = commandemPath
        self.environment = environment
        self.supportDir = supportDir
        _checkout = State(initialValue: checkout ?? nil)
        _checkoutResolved = State(initialValue: checkout != nil)
        self.onRelaunch = onRelaunch
        _stored = State(initialValue: initialStored ?? [:])
        _loaded = State(initialValue: initialStored != nil)
    }

    var body: some View {
        let _ = RenderWatch.tick("DiagnosticsSettingsSection")
        Group {
            content
        }
        .task {
            // File reads stay off the render path.
            let dir = supportDir
            if !loaded {
                stored = await Task.detached { DebugSwitches.load(supportDir: dir) }.value
                loaded = true
            }
            if !checkoutResolved {
                checkout = await Task.detached { DevInstallRunner.sourceCheckout() }.value
                checkoutResolved = true
            }
        }
    }

    @ViewBuilder private var content: some View {
        ForEach(DebugSwitches.known) { sw in
            let fromEnv = DebugSwitches.value(sw.name, environment: environment, stored: [:]) != nil
            VStack(alignment: .leading, spacing: 2) {
                Toggle(sw.title, isOn: binding(sw))
                    .disabled(fromEnv || !loaded)
                Text(fromEnv ? "Set by the launch environment, which wins over this setting. \(sw.summary)" : sw.summary)
                    .font(.caption).foregroundStyle(.secondary)
            }
        }
        if let saveError { Text(saveError).font(.caption).foregroundStyle(.red) }
        Button("Relaunch with these") { onRelaunch() }
            .help("Restart Commandem so the switches above take effect. Output goes to diagnostics/trace-<date>.log in the support folder.")
        Text("Switches apply at launch. While any trace is on, output goes to diagnostics/trace-<date>.log in the support folder.")
            .font(.caption).foregroundStyle(.secondary)
        if let checkout {
            devInstallRow(checkout)
        }
    }

    @ViewBuilder private func devInstallRow(_ checkout: URL) -> some View {
        switch installer.state {
        case .idle:
            Button("Build main and install") { installer.start(checkout: checkout, commandemPath: commandemPath) }
            Text("Builds the app from main in your source checkout and installs it. Takes a few minutes.")
                .font(.caption).foregroundStyle(.secondary)
        case .running(let line):
            HStack(spacing: 8) { ProgressView().controlSize(.small); Text("Building and installing").font(.callout) }
            Text(line).font(.caption.monospaced()).foregroundStyle(.secondary).lineLimit(1)
        case .succeeded:
            Text("Installed. Relaunch to run the new build.").font(.callout)
            Button("Relaunch to update") { onRelaunch() }
        case .failed(let why):
            Text("Build and install failed.").font(.callout).foregroundStyle(.red)
            Text(why).font(.caption).foregroundStyle(.secondary).textSelection(.enabled)
            Button("Try again") { installer.start(checkout: checkout, commandemPath: commandemPath) }
        }
    }

    private func binding(_ sw: DebugSwitches.Switch) -> Binding<Bool> {
        Binding(
            get: {
                let merged = DebugSwitches.isOn(sw, environment: environment, stored: stored)
                return merged
            },
            set: { on in
                var next = stored
                if sw.defaultOn { next[sw.name] = on ? nil : "0" } else { next[sw.name] = on ? "1" : nil }
                stored = next
                let dir = supportDir
                Task.detached(priority: .utility) {
                    do { try DebugSwitches.save(next, supportDir: dir) }
                    catch { await MainActor.run { saveError = "Could not save: \(error)" } }
                }
            })
    }
}
