#if DEBUG
import AppKit
import Observation
import Darwin

/// Temporary slice 2 (Guided handoff) of docs/design-debug-app-test-driver.md.
/// Migrate this typed record endpoint into the shared driver when it exists.
/// This is not a generic action registry or a creation/provider authority.
@MainActor
enum GuidedAppTestDriverSlice {
    struct StateSnapshot: Codable, Equatable {
        enum Identity: String, Codable { case none, fixture, other }
        let generation: UUID
        let windowNumber: Int
        let selected: Identity
        let resolved: Identity
        let home: Bool
        let week: Bool
        let settings: Bool
        let notifications: Bool
        let projectsSidebar: Bool
        let sidebarExpanded: Bool
        let primaryTab: String?
        let addSheet: Bool
        let guidedSheet: Bool

        var isHome: Bool { home && !week && !settings && !notifications && !addSheet && !guidedSheet }
        var isDestination: Bool {
            selected == .fixture && resolved == .fixture
                && !home && !week && !settings && !notifications
                && projectsSidebar && sidebarExpanded
                && primaryTab == ProjectDetailView.Tab.roadmap.rawValue
                && !addSheet && !guidedSheet
        }
    }

    enum Failure: String, Error { case admission, mailboxTimeout, missingRecord, wrongOwner, wrongState, capture, fixtureReplaced }
    nonisolated static var enabled: Bool {
        LiveSnapshot.enabled && LiveSoak.enabled
            && ProcessInfo.processInfo.environment["COMMANDEM_NEW_PROJECT_ONLY"] == "1"
            && !(ProcessInfo.processInfo.environment["COMMANDEM_SUPPORT_DIR"] ?? "").isEmpty
    }
    private(set) static var fixtureName: String?
    private(set) static var fixtureDirectory: String?
    private static weak var owner: NSWindow?
    private static weak var admittedModel: CommandemModel?
    private final class WindowBinding {
        weak var view: NSView?
        weak var window: NSWindow?
        init(view: NSView, window: NSWindow) { self.view = view; self.window = window }
    }
    private static var windowBindings: [UUID: WindowBinding] = [:]

    /// Existing WindowDragArea lifecycle supplies its real mounted NSView.
    /// Retire only this view's previous binding; never infer a host from visibility.
    static func updateWindowBinding(generation: UUID?, view: NSView) {
        guard enabled else { return }
        admissionFacts("window-binding-update", matches: [
            "hasGeneration": generation != nil, "viewAttached": view.window != nil
        ])
        for (key, binding) in windowBindings where binding.view === view && key != generation {
            windowBindings.removeValue(forKey: key)
        }
        guard let generation else { return }
        if let window = view.window {
            windowBindings[generation] = WindowBinding(view: view, window: window)
        } else if windowBindings[generation]?.view === view {
            windowBindings.removeValue(forKey: generation)
        }
    }

    static func boundWindow(generation: UUID) -> NSWindow? {
        if enabled {
            let binding = windowBindings[generation]
            let window = binding?.window
            admissionFacts("window-binding-lookup", matches: [
                "bindingsEmpty": windowBindings.isEmpty,
                "generationPresent": binding != nil,
                "windowLive": window != nil,
                "viewAttached": binding?.view?.window != nil,
                "sameWindow": window != nil && binding?.view?.window === window
            ])
        }
        guard enabled, let binding = windowBindings[generation], let window = binding.window,
              binding.view?.window === window else { return nil }
        return window
    }

    static func owns(window: NSWindow, generation: UUID) -> Bool {
        boundWindow(generation: generation) === window
    }

    enum ObservedAction: Equatable { case home, created }
    enum ExpectedAction: Equatable { case home, created(UUID) }
    struct CommandObservation: Equatable {
        let nonce: UUID
        let generation: UUID
        let command: String
        let requestID: UUID?
    }
    /// One command-local observation for the existing single continuation.
    /// No mailbox, business dispatch, polling or runtime creation lives here.
    struct CommandObservationGate {
        let nonce: UUID
        let expected: ExpectedAction
        private(set) var captured: CommandObservation?
        init(nonce: UUID, expected: ExpectedAction) {
            self.nonce = nonce; self.expected = expected; captured = nil
        }
        mutating func capture(command: String, requestID: UUID?, readyRequestID: UUID?, generation: UUID) -> CommandObservation? {
            guard captured == nil else { return nil }
            switch expected {
            case .home:
                guard command == "home" else { return nil }
            case .created(let expectedID):
                guard command == "projectCreatedOpen", requestID == expectedID,
                      readyRequestID == expectedID else { return nil }
            }
            let token = CommandObservation(nonce: nonce, generation: generation,
                                           command: command, requestID: requestID)
            captured = token
            return token
        }
        func accepts(_ token: CommandObservation) -> Bool {
            token.nonce == nonce && captured == token
        }
    }
    private static var commandObservation: CommandObservationGate?

    private static var recordID: UUID?
    private static var record: CheckedContinuation<StateSnapshot, Error>?
    private static var deadline: Task<Void, Never>?

    static func identity(name: String?, directory: String? = nil) -> StateSnapshot.Identity {
        guard let name else { return .none }
        guard name == fixtureName else { return .other }
        if let directory, directory != fixtureDirectory { return .other }
        return .fixture
    }

    /// Called only by the installed Window's existing command handler. No work
    /// starts here; the Window supplies a fresh read of its actual private State.
    static func receive(_ snapshot: StateSnapshot, command: String, model: CommandemModel) {
        guard enabled, model === admittedModel, commandObservation == nil, let id = recordID,
              command == "appTestDriver:guidedHandoff:record:\(id.uuidString)" else { return }
        receiveChecked(snapshot, model: model)
    }

    /// Captured before command consumption, recorded by the same handler's defer.
    static func captureCommandObservation(command: String, requestID: UUID?, readyRequestID: UUID?,
                                          generation: UUID, model: CommandemModel) -> CommandObservation? {
        guard enabled, model === admittedModel, record != nil else { return nil }
        return commandObservation?.capture(command: command, requestID: requestID,
                                           readyRequestID: readyRequestID, generation: generation)
    }

    static func receive(_ snapshot: StateSnapshot, observation: CommandObservation, model: CommandemModel) {
        guard enabled, model === admittedModel, recordID == observation.nonce,
              commandObservation?.accepts(observation) == true,
              snapshot.generation == observation.generation else { return }
        receiveChecked(snapshot, model: model)
    }

    private static func receiveChecked(_ snapshot: StateSnapshot, model: CommandemModel) {
        guard model === admittedModel, let owner, owns(window: owner, generation: snapshot.generation),
              snapshot.windowNumber == owner.windowNumber,
              MainWindowRegistry.shared.liveWindows().count == 1,
              MainWindowRegistry.shared.liveWindows().first === owner else {
            finishRecord(.failure(Failure.wrongOwner)); return
        }
        finishRecord(.success(snapshot))
    }

    private static func finishRecord(_ result: Result<StateSnapshot, Error>) {
        let continuation = record
        record = nil; recordID = nil; commandObservation = nil; deadline?.cancel(); deadline = nil
        continuation?.resume(with: result)
    }

    /// Arm before the SAME existing action; do not publish a second recorder command.
    private static func observeAction(model: CommandemModel, action: ObservedAction,
                                      perform: () -> UUID?) async throws -> StateSnapshot {
        guard record == nil else { throw Failure.admission }
        return try await withCheckedThrowingContinuation { continuation in
            let nonce = UUID()
            record = continuation; recordID = nonce
            if action == .home { commandObservation = .init(nonce: nonce, expected: .home) }
            deadline = Task { @MainActor in
                do { try await Task.sleep(for: .seconds(4)) } catch { return }
                guard recordID == nonce else { return }
                admissionFacts("command-local-receipt-timeout", matches: [
                    "home": action == .home, "created": action == .created,
                    "gateArmed": commandObservation != nil,
                    "commandCaptured": commandObservation?.captured != nil
                ])
                finishRecord(.failure(Failure.missingRecord))
            }
            // This closure has no suspension. The returned identity is bound
            // before SwiftUI's existing onChange handler can run on this actor.
            let requestID = perform()
            if action == .created {
                guard let requestID else { finishRecord(.failure(Failure.admission)); return }
                commandObservation = .init(nonce: nonce, expected: .created(requestID))
            }
        }
    }

    private static func read(model: CommandemModel) async throws -> StateSnapshot {
        guard record == nil else { throw Failure.admission }
        return try await withCheckedThrowingContinuation { continuation in
            let id = UUID()
            record = continuation; recordID = id
            deadline = Task { @MainActor in
                do { try await Task.sleep(for: .seconds(4)) } catch { return }
                guard recordID == id else { return }
                finishRecord(.failure(Failure.missingRecord))
            }
            model.pendingWindowCommand = "appTestDriver:guidedHandoff:record:\(id.uuidString)"
        }
    }

    /// Consumption is only an acknowledgement. A separate installed-State
    /// record below must satisfy the phase predicate; nil is never readiness.
    @MainActor
    private final class MailboxWait {
        let model: CommandemModel
        var continuation: CheckedContinuation<Void, Error>?
        var deadline: Task<Void, Never>?
        init(_ model: CommandemModel) { self.model = model }
        func arm() {
            let command = withObservationTracking { model.pendingWindowCommand } onChange: {
                Task { @MainActor [weak self] in self?.arm() }
            }
            if command == nil { finish(.success(())) }
        }
        func finish(_ result: Result<Void, Error>) {
            let current = continuation; continuation = nil
            deadline?.cancel(); deadline = nil
            current?.resume(with: result)
        }
        func wait() async throws {
            try await withCheckedThrowingContinuation { continuation in
                self.continuation = continuation
                deadline = Task { @MainActor [weak self] in
                    do { try await Task.sleep(for: .seconds(4)) } catch { return }
                    self?.finish(.failure(Failure.mailboxTimeout))
                }
                arm()
            }
        }
    }

    static func project(name: String, directory: String) throws -> CommandemProject {
        let data = try JSONSerialization.data(withJSONObject: [
            "name": name, "working_dir": directory, "is_periodic": false,
            "check_ok": true, "bucket": "active"
        ])
        return try JSONDecoder().decode(CommandemProject.self, from: data)
    }

    struct PhaseReceipt: Codable {
        let schemaVersion: Int
        let phase: String
        let delivery: String
        let state: StateSnapshot
        let captureSource: String
        let opaqueFraction: Double
    }

    /// Closed, content-free facts for a refused isolated fixture admission.
    /// Never emit directories, preference values or project identities.
    private static func admissionFacts(_ group: String, matches: [String: Bool], projectCount: Int? = nil) {
        var row: [String: Any] = ["group": group, "matches": matches]
        if let projectCount { row["initialProjectCount"] = projectCount }
        guard let data = try? JSONSerialization.data(withJSONObject: row, options: [.sortedKeys]),
              let text = String(data: data, encoding: .utf8) else { return }
        FileHandle.standardError.write(Data("commandem-guided-handoff-admission: \(text)\n".utf8))
    }

    private static func capture(_ phase: String, state: StateSnapshot, window: NSWindow, output: URL) throws {
        guard window.isVisible, window.attachedSheet == nil, state.windowNumber == window.windowNumber else { throw Failure.wrongOwner }
        window.contentView?.layoutSubtreeIfNeeded()
        window.displayIfNeeded()
        let result = try WindowSelfCapture.captureLatest(window: window, supportDirectory: output)
        guard result.source == .windowServer,
              result.opaqueFraction.isFinite,
              result.opaqueFraction >= WindowSelfCapture.completenessFloor else { throw Failure.capture }
        let destination = output.appendingPathComponent("guided-handoff-\(phase).png")
        try FileManager.default.copyItem(at: result.url, to: destination)
        let receipt = PhaseReceipt(schemaVersion: 1, phase: phase,
            delivery: "public-typed-handoff-not-wizard-cli", state: state,
            captureSource: "composited", opaqueFraction: result.opaqueFraction)
        try JSONEncoder().encode(receipt).write(to: output.appendingPathComponent("guided-handoff-\(phase).json"), options: .atomic)
    }

    /// Host admission is separate. No new/add CLI, directory creation, registry
    /// write, or provider request is performed by this finite handoff scenario.
    static func run(model: CommandemModel) async {
        guard enabled, let directory = LiveSnapshot.dir else { return }
        let output = URL(fileURLWithPath: directory, isDirectory: true)
        var phase = "admission"
        var handoffDispatchCount = 0
        let oldProjects = model.projects
        let oldCLI = model.commandemPath
        let oldDefaults = TestPrefsOverride.active
        let suiteName = "commandem-test-guided-handoff-\(UUID().uuidString)"
        var defaults: UserDefaults?
        var stateInstalled = false
        var installedProjects: [CommandemProject]?
        var outputAdmitted = false
        func cleanup() {
            finishRecord(.failure(Failure.missingRecord))
            fixtureName = nil; fixtureDirectory = nil; owner = nil; admittedModel = nil
            if stateInstalled {
                // Preserve an unexpected stream update; only remove the exact
                // synthetic list this scenario installed, never restore over it.
                if let installedProjects, model.projects == installedProjects {
                    model.projects = oldProjects
                }
                model.commandemPath = oldCLI
                TestPrefsOverride.active = oldDefaults
                defaults?.removePersistentDomain(forName: suiteName)
            }
        }
        do {
            admissionFacts("initial-state", matches: ["defaultsNil": oldDefaults == nil,
                "projectsEmpty": oldProjects.isEmpty], projectCount: oldProjects.count)
            guard oldDefaults == nil, oldProjects.isEmpty else { throw Failure.admission }
            let environment = ProcessInfo.processInfo.environment
            let diagnosticRoot = environment["COMMANDEM_NEW_PROJECT_ROOT"] ?? ""
            admissionFacts("private-profile", matches: [
                "rootPresent": !diagnosticRoot.isEmpty,
                "home": environment["HOME"] == diagnosticRoot + "/home",
                "cfHome": environment["CFFIXED_USER_HOME"] == diagnosticRoot + "/home",
                "foundationHome": NSHomeDirectory() == diagnosticRoot + "/home",
                "goHome": environment["COMMANDEM_HOME"] == diagnosticRoot + "/go",
                "support": environment["COMMANDEM_SUPPORT_DIR"] == diagnosticRoot + "/support",
                "noDotenv": environment["COMMANDEM_NO_DOTENV"] == "1",
                "output": output.standardizedFileURL.path == diagnosticRoot + "/captures"
            ])
            guard let runRoot = environment["COMMANDEM_NEW_PROJECT_ROOT"],
                  environment["HOME"] == runRoot + "/home",
                  environment["CFFIXED_USER_HOME"] == runRoot + "/home",
                  NSHomeDirectory() == runRoot + "/home",
                  environment["COMMANDEM_HOME"] == runRoot + "/go",
                  environment["COMMANDEM_SUPPORT_DIR"] == runRoot + "/support",
                  environment["COMMANDEM_NO_DOTENV"] == "1",
                  output.standardizedFileURL.path == runRoot + "/captures" else { throw Failure.admission }
            var info = stat()
            let outputStatResult = lstat(output.path, &info)
            admissionFacts("capture-directory", matches: [
                "lstat": outputStatResult == 0,
                "directory": (info.st_mode & S_IFMT) == S_IFDIR,
                "owner": info.st_uid == getuid(),
                "mode": (info.st_mode & 0o777) == 0o700,
                "physical": output.resolvingSymlinksInPath().standardizedFileURL.path == output.standardizedFileURL.path
            ])
            guard outputStatResult == 0, (info.st_mode & S_IFMT) == S_IFDIR,
                  info.st_uid == getuid(), (info.st_mode & 0o777) == 0o700,
                  output.resolvingSymlinksInPath().standardizedFileURL.path == output.standardizedFileURL.path else {
                throw Failure.admission
            }
            outputAdmitted = true
            await Task.yield()
            let windows = MainWindowRegistry.shared.liveWindows()
            guard windows.count == 1, let window = windows.first, window.isVisible,
                  window.attachedSheet == nil, !WindowReuseNativeProbe.active else { throw Failure.admission }
            owner = window; admittedModel = model
            let name = "Created Handoff Fixture \(UUID().uuidString)"
            let root = "/private/tmp/commandem-guided-handoff-\(UUID().uuidString)"
            guard !oldProjects.contains(where: { $0.name == name || $0.workingDir == root }) else { throw Failure.admission }
            let fixtureProjects = [try project(name: name, directory: root)]
            // Recheck CURRENT state after the admission yield. No suspension
            // separates this check from the first temporary state installation.
            guard model.projects.isEmpty, TestPrefsOverride.active == nil else { throw Failure.fixtureReplaced }
            fixtureName = name; fixtureDirectory = root
            guard let privateDefaults = UserDefaults(suiteName: suiteName) else { throw Failure.admission }
            defaults = privateDefaults
            stateInstalled = true
            // Explicit coordinator-approved DEBUG-only exception to the
            // XCTest-only hook: private fresh suite, finite save/restore.
            TestPrefsOverride.active = privateDefaults
            ProjectDefaultViewPrefs.set(.roadmap, for: name)
            // No owner path/default is copied. The synthetic root is never made.
            model.commandemPath = nil
            installedProjects = fixtureProjects
            model.projects = fixtureProjects
            phase = "home-command"
            let before = try await observeAction(model: model, action: .home) {
                model.pendingWindowCommand = "home"
                return nil
            }
            guard before.isHome else { throw Failure.wrongState }
            phase = "capture-before"
            // State acknowledgement precedes SwiftUI's 200ms Home transition.
            // One bounded render settle, never an admission/action retry.
            try await Task.sleep(for: .milliseconds(350))
            guard model.projects == fixtureProjects else { throw Failure.fixtureReplaced }
            try capture("before", state: before, window: window, output: output)
            phase = "public-handoff"
            guard model.projects == fixtureProjects else { throw Failure.fixtureReplaced }
            let after = try await observeAction(model: model, action: .created) {
                let requestID = model.requestCreatedProjectOpen(.init(directory: root, expectedName: name, displayName: name), refresh: false)
                if requestID != nil { handoffDispatchCount += 1 }
                return requestID
            }
            guard after.generation == before.generation, after.windowNumber == before.windowNumber else { throw Failure.wrongOwner }
            guard after.isDestination else { throw Failure.wrongState }
            phase = "capture-after"
            try await Task.sleep(for: .milliseconds(350))
            guard model.projects == fixtureProjects else { throw Failure.fixtureReplaced }
            try capture("after", state: after, window: window, output: output)
            let complete = try JSONSerialization.data(withJSONObject: ["schemaVersion": 1, "status": "complete",
                "scriptedHandoffDispatchCount": handoffDispatchCount, "scriptedCreationDispatchCount": 0])
            try complete.write(to: output.appendingPathComponent("guided-handoff-result.json"), options: .atomic)
            cleanup()
            NSApp.terminate(nil)
        } catch {
            let reason = (error as? Failure)?.rawValue ?? "capture-or-receipt-io"
            let data = try? JSONSerialization.data(withJSONObject: ["schemaVersion": 1, "status": "invalid", "phase": phase, "reason": reason, "initialProjectCount": oldProjects.count])
            if outputAdmitted {
                try? data?.write(to: output.appendingPathComponent("guided-handoff-result.json"), options: .atomic)
            }
            FileHandle.standardError.write(Data("commandem-guided-handoff: invalid phase=\(phase) reason=\(reason)\n".utf8))
            cleanup()
            // Nonzero even if ordinary LiveSnapshot allows incomplete captures.
            exit(2)
        }
    }
}
#endif
