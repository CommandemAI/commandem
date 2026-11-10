import Foundation
import Combine

enum WatermarkHookMode: String, CaseIterable, Codable, Sendable {
    case off, check, clean
    var title: String { rawValue.capitalized }
}

struct WatermarkHookStatus: Decodable, Equatable, Sendable {
    enum State: String, Decodable, Sendable { case off, ready, missing, unavailable }
    let schemaVersion: Int
    let projectRoot: String
    let mode: WatermarkHookMode
    let state: State
    let reason: String?
    let bundlePath: String?
    let bundleSHA256: String?
    let pythonPath: String?
    let supportedAgents: [String]
    let coverageNote: String
    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version", projectRoot = "project_root", mode, state, reason
        case bundlePath = "bundle_path", bundleSHA256 = "bundle_sha256", pythonPath = "python_path"
        case supportedAgents = "supported_agents", coverageNote = "coverage_note"
    }
    var hasBinding: Bool {
        guard let bundlePath, let pythonPath, let bundleSHA256,
              Self.absoluteInput(bundlePath), Self.absoluteInput(pythonPath),
              bundleSHA256.utf8.count == 64 else { return false }
        return bundleSHA256.utf8.allSatisfy { (48...57).contains($0) || (97...102).contains($0) }
    }
    static func absoluteInput(_ value: String) -> Bool {
        value.hasPrefix("/") && value.utf8.count <= 4096 &&
            !value.unicodeScalars.contains { CharacterSet.controlCharacters.contains($0) }
    }
    static func decode(_ output: String) -> Self? {
        guard output.utf8.count <= 64 * 1024,
              let value = try? JSONDecoder().decode(Self.self, from: Data(output.utf8)),
              value.schemaVersion == 1, absoluteInput(value.projectRoot),
              !value.coverageNote.isEmpty, value.supportedAgents.count <= 32,
              !value.supportedAgents.contains(where: { $0.isEmpty }),
              value.state != .ready || value.hasBinding else { return nil }
        return value
    }
}

/// Configuration only. The Go domain owns path inspection, pins and policy.
/// No preference, filesystem probe, install, chat restart or provider call.
@MainActor
final class WatermarkHookSettingsModel: ObservableObject {
    struct Reply: Sendable { let ok: Bool; let output: String }
    typealias Capture = @Sendable (String, [String], TimeInterval) async -> Reply
    @Published private(set) var status: WatermarkHookStatus?
    @Published private(set) var busy = false
    @Published private(set) var message: String?
    @Published private(set) var awaitingCleanConfirmation = false
    // Current saved mode is always rendered separately. Nothing is applied by
    // choosing this initial Check draft, including after an Off bind.
    @Published var desiredMode: WatermarkHookMode = .check
    private let project: String
    private let commandemPath: String?
    private let capture: Capture
    private var active = true
    private var generation = 0
    private var initialLoadStarted = false

    init(project: String, commandemPath: String?, capture: Capture? = nil) {
        self.project = project
        self.commandemPath = commandemPath
        self.capture = capture ?? { path, argv, timeout in
            let result = await CommandemExec.capture(commandemPath: path, argv, timeout: timeout)
            return Reply(ok: result.ok && result.exitCode == 0, output: result.output)
        }
    }
    var canChange: Bool { active && !busy && !awaitingCleanConfirmation && status != nil }
    var canApply: Bool {
        guard canChange, let status else { return false }
        if desiredMode == .off { return status.hasBinding }
        return status.hasBinding && status.state != .missing && status.state != .unavailable
    }
    func canBind(bundle: String, python: String) -> Bool {
        canChange && WatermarkHookStatus.absoluteInput(bundle) && WatermarkHookStatus.absoluteInput(python)
    }
    func invalidate() {
        active = false
        generation += 1
        awaitingCleanConfirmation = false
    }
    func load() async {
        guard active, !busy, !initialLoadStarted else { return }
        initialLoadStarted = true
        busy = true
        defer { busy = false }
        guard let path = commandemPath, !path.isEmpty else {
            message = "Commandem is unavailable. Close and reopen these settings after it is available."
            return
        }
        await readStatus(path: path, token: generation)
    }
    func bind(bundle: String, python: String) async {
        guard canBind(bundle: bundle, python: python) else { return }
        await write(["plugins", "hook", "bind", project, bundle, python, "--app-confirmed", "--json"], expectedMode: .off)
        if active, status?.mode == .off { desiredMode = .check }
    }
    func requestApply() async {
        guard canApply else { return }
        if desiredMode == .clean { awaitingCleanConfirmation = true; return }
        await apply(desiredMode)
    }
    func cancelClean() { awaitingCleanConfirmation = false }
    @discardableResult
    func confirmClean() -> Task<Void, Never>? {
        guard active, awaitingCleanConfirmation else { return nil }
        awaitingCleanConfirmation = false
        guard desiredMode == .clean, canApply else { return nil }
        // Reserve ownership before returning to the actor/event loop. An
        // immediate second Apply/Bind cannot enter before this task starts.
        busy = true
        return Task {
            defer { busy = false }
            await writeWithBusyHeld(["plugins", "hook", "mode", project, "clean", "--app-confirmed", "--json"], expectedMode: .clean)
        }
    }
    private func apply(_ mode: WatermarkHookMode) async {
        await write(["plugins", "hook", "mode", project, mode.rawValue, "--json"], expectedMode: mode)
    }
    private func write(_ argv: [String], expectedMode: WatermarkHookMode) async {
        guard active, !busy, commandemPath?.isEmpty == false else { return }
        busy = true
        defer { busy = false }
        await writeWithBusyHeld(argv, expectedMode: expectedMode)
    }
    private func writeWithBusyHeld(_ argv: [String], expectedMode: WatermarkHookMode) async {
        guard active, busy, let path = commandemPath, !path.isEmpty else { return }
        message = nil
        let token = generation
        let reply = await capture(path, argv, 10)
        guard active, token == generation else { return }
        // Always reread after a write attempt. A failed write can have an
        // uncertain outcome; its raw diagnostic is not a confirmed status.
        await readStatus(path: path, token: token)
        guard active, token == generation else { return }
        guard reply.ok, status?.mode == expectedMode else {
            status = nil
            message = "The change could not be confirmed. Close and reopen these settings before trying again."
            return
        }
        message = expectedMode == .off
            ? "Saved Off. Future hook checks are disabled; no chat was restarted."
            : "Saved \(expectedMode.title). Restart existing supported chats to resume checks; new supported chats use the saved mode. No chat was restarted."
    }
    private func readStatus(path: String, token: Int) async {
        let reply = await capture(path, ["plugins", "hook", "status", project, "--json"], 10)
        guard active, token == generation else { return }
        guard reply.ok, let decoded = WatermarkHookStatus.decode(reply.output) else {
            status = nil
            message = "Hook status is unavailable. Close and reopen these settings to check again."
            return
        }
        status = decoded
    }
}
