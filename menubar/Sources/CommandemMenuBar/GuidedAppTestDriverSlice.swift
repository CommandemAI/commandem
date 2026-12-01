#if DEBUG
import AppKit
import Observation
import Darwin

/// Temporary slice 2 (Guided handoff) of docs/design-debug-app-test-driver.md.
/// Migrate this typed record endpoint into the shared driver when it exists.
/// This is not a generic action registry or a creation/provider authority.
@MainActor
enum GuidedAppTestDriverSlice {
    enum ActionTitle: String, Codable { case none, commandCenter, open, other }
    enum Notice: String, Codable { case none, staged, opened, other }
    static func actionTitle(_ value: String?) -> ActionTitle {
        guard let value else { return .none }
        if value == "Open Command Center" { return .commandCenter }
        if value == "Open" { return .open }
        return .other
    }
    static func notice(_ value: String?) -> Notice {
        guard let value else { return .none }
        if value.hasPrefix("Staged ") || value.hasPrefix("Build task staged") { return .staged }
        if value.hasPrefix("Opened ") { return .opened }
        return .other
    }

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
        // Fixed observations only; no free-form toast/action payload is recorded.
        var hasAction = false
        var actionTitle: ActionTitle = .none
        var notice: Notice = .none

        var isHome: Bool { home && !week && !settings && !notifications && !addSheet && !guidedSheet }
        var isDestination: Bool {
            selected == .fixture && resolved == .fixture
                && !home && !week && !settings && !notifications
                && projectsSidebar && sidebarExpanded
                && primaryTab == ProjectDetailView.Tab.roadmap.rawValue
                && !addSheet && !guidedSheet
        }
        // Fresh private defaults exercise the real ordinary Chat fallback;
        // this onboarding case never injects a per-project default preference.
        var isOnboardingDestination: Bool {
            selected == .fixture && resolved == .fixture
                && !home && !week && !settings && !notifications
                && projectsSidebar && sidebarExpanded
                && primaryTab == ProjectDetailView.Tab.chat.rawValue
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
    private struct CreationObservation {
        let nonce: UUID
        let generation: UUID
    }
    private static var creationObservation: CreationObservation?

    struct CreationFixture {
        let probe: GuidedCreationFixtureProbe
        let name: String
        let blueprint: String
        let brief: String
        let parentDirectory: String
        let generation: UUID
    }
    private static var admittedCreationFixture: CreationFixture?

    static func creationFixture(model: CommandemModel, generation: UUID) -> CreationFixture? {
        guard enabled, model === admittedModel, let fixture = admittedCreationFixture,
              fixture.generation == generation, let owner,
              owns(window: owner, generation: generation) else { return nil }
        return fixture
    }

    /// Passive facts only for this admitted finite onboarding fixture.
    static func observeGuidedNewCommand(model: CommandemModel, generation: UUID,
                                        presented: Bool, before: Bool) {
        guard enabled, let role = ProcessInfo.processInfo.environment["COMMANDEM_GUIDED_ONBOARDING_ROLE"],
              OnboardingRole(rawValue: role) != nil else { return }
        admissionFacts(before ? "onboarding-guided-command-before" : "onboarding-guided-command-after", matches: [
            "modelMatches": model === admittedModel,
            "admittedFixturePresent": admittedCreationFixture != nil,
            "generationMatches": admittedCreationFixture?.generation == generation,
            "guidedSheet": presented
        ])
    }

    // Observation-only sequence; plain static storage cannot invalidate SwiftUI.
    // The computed onChange argument records only counters, never I/O or actions.
    enum PendingCommandPoint: String {
        case homeResumed, homeRenderSettled, guidedPublished, deadline, handlerEntered, handlerExited
    }
    private enum PendingCommandCategory: String, CaseIterable {
        case home, guidedNew, record, other, none
    }
    struct PendingCommandHandlerToken {
        let sequence: UInt64
        let entryDepth: Int
    }
    private struct PendingCommandEvaluation {
        let sequence: UInt64
        let modelMatches: Bool
        let generationMatches: Bool
    }
    private static var pendingSequence: UInt64 = 0
    private static var pendingEvaluationCount: UInt64 = 0
    private static var pendingHandlerDepth = 0
    private static var pendingEvaluations: [PendingCommandCategory: PendingCommandEvaluation] = [:]

    private static func pendingCategory(_ command: String?) -> PendingCommandCategory {
        guard let command else { return .none }
        if command == "home" { return .home }
        if command == "guidedNew" { return .guidedNew }
        if command.hasPrefix("appTestDriver:guidedHandoff:record:") { return .record }
        return .other
    }
    private static func pendingObservationEnabled() -> Bool {
        admittedModel != nil && enabled
            && ProcessInfo.processInfo.environment["COMMANDEM_GUIDED_ONBOARDING_ROLE"] != nil
    }
    private static func pendingGenerationMatches(_ generation: UUID) -> Bool {
        guard let owner else { return false }
        let binding = windowBindings[generation]
        return binding?.window === owner && binding?.view?.window === owner
    }
    static func evaluatedPendingWindowCommand(model: CommandemModel, generation: UUID) -> String? {
        let command = model.pendingWindowCommand
        guard pendingObservationEnabled() else { return command }
        pendingSequence += 1
        pendingEvaluationCount += 1
        pendingEvaluations[pendingCategory(command)] = .init(sequence: pendingSequence,
            modelMatches: model === admittedModel, generationMatches: pendingGenerationMatches(generation))
        return command
    }
    static func recordPendingCommandPoint(_ point: PendingCommandPoint, model: CommandemModel,
                                          generation: UUID, command: String?, token: PendingCommandHandlerToken? = nil) {
        guard pendingObservationEnabled() else { return }
        pendingSequence += 1
        var evaluations: [String: Any] = [:]
        for category in PendingCommandCategory.allCases {
            if let item = pendingEvaluations[category] {
                evaluations[category.rawValue] = ["sequence": item.sequence,
                    "modelMatches": item.modelMatches, "generationMatches": item.generationMatches]
            }
        }
        var row: [String: Any] = ["sequence": pendingSequence, "event": point.rawValue,
            "command": pendingCategory(command).rawValue,
            "currentCommand": pendingCategory(model.pendingWindowCommand).rawValue,
            "modelMatches": model === admittedModel,
            "generationMatches": pendingGenerationMatches(generation),
            "handlerDepth": pendingHandlerDepth, "evaluationCount": pendingEvaluationCount,
            "lastEvaluationByCategory": evaluations]
        if let token {
            row["handlerEntrySequence"] = token.sequence
            row["entryDepth"] = token.entryDepth
            row["depthBalanced"] = pendingHandlerDepth == token.entryDepth + 1
        }
        guard let data = try? JSONSerialization.data(withJSONObject: row, options: [.sortedKeys]),
              let text = String(data: data, encoding: .utf8) else { return }
        FileHandle.standardError.write(Data("commandem-guided-pending-sequence: \(text)\n".utf8))
    }
    static func beginPendingCommandHandler(model: CommandemModel, generation: UUID,
                                          command: String?) -> PendingCommandHandlerToken? {
        guard pendingObservationEnabled() else { return nil }
        let token = PendingCommandHandlerToken(sequence: pendingSequence + 1, entryDepth: pendingHandlerDepth)
        pendingHandlerDepth += 1
        recordPendingCommandPoint(.handlerEntered, model: model, generation: generation, command: command, token: token)
        return token
    }
    static func endPendingCommandHandler(_ token: PendingCommandHandlerToken?, model: CommandemModel,
                                        generation: UUID, command: String?) {
        guard let token else { return }
        recordPendingCommandPoint(.handlerExited, model: model, generation: generation, command: command, token: token)
        if pendingHandlerDepth > 0 { pendingHandlerDepth -= 1 }
    }

    /// The optional probe initializer's supplied parent never gains a generic
    /// path fallback. Only this finite admitted slice may supply it.
    static func admitsCreationParent(_ path: String, probe: GuidedCreationFixtureProbe) -> Bool {
        guard enabled, let fixture = admittedCreationFixture, fixture.probe === probe,
              fixture.parentDirectory == path,
              let physicalHome = PrivateDemoConfiguration.canonicalPath(NSHomeDirectory()),
              path == physicalHome + "/Code",
              PrivateDemoConfiguration.canonicalPath(path) == path else { return false }
        var info = stat()
        return lstat(path, &info) == 0 && (info.st_mode & S_IFMT) == S_IFDIR
            && info.st_uid == getuid() && (info.st_mode & 0o7777) == 0o700
    }

    /// Observer-only bind in the ordinary callback, without suspension. The
    /// original four-second Window receipt bound starts at actual UUID publication;
    /// it does not pay for the preceding four-command creation pipeline.
    static func bindCreationRequest(_ id: UUID?, model: CommandemModel, generation: UUID) {
        guard enabled, model === admittedModel, let pending = creationObservation,
              pending.generation == generation, let id,
              model.createdProjectOpenRequest?.id == id else { return }
        creationObservation = nil
        commandObservation = .init(nonce: pending.nonce, expected: .created(id))
        deadline?.cancel()
        deadline = Task { @MainActor in
            do { try await Task.sleep(for: .seconds(4)) } catch { return }
            guard recordID == pending.nonce else { return }
            finishRecord(.failure(Failure.missingRecord))
        }
    }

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
        record = nil; recordID = nil; commandObservation = nil; creationObservation = nil
        deadline?.cancel(); deadline = nil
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

    private static func capture(_ phase: String, state: StateSnapshot, window: NSWindow, output: URL,
                                delivery: String = "public-typed-handoff-not-wizard-cli") throws {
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
            delivery: delivery, state: state,
            captureSource: "composited", opaqueFraction: result.opaqueFraction)
        try JSONEncoder().encode(receipt).write(to: output.appendingPathComponent("guided-handoff-\(phase).json"), options: .atomic)
    }

    /// Host admission is separate. No new/add CLI, directory creation, registry
    /// write, or provider request is performed by this finite handoff scenario.
    static func run(model: CommandemModel) async {
        guard enabled, let directory = LiveSnapshot.dir else { return }
        if let role = ProcessInfo.processInfo.environment["COMMANDEM_GUIDED_ONBOARDING_ROLE"] {
            await runOnboarding(model: model, directory: directory, roleValue: role)
            return
        }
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
                "support": environment["COMMANDEM_SUPPORT_DIR"] == diagnosticRoot + "/go",
                "noDotenv": environment["COMMANDEM_NO_DOTENV"] == "1",
                "output": output.standardizedFileURL.path == diagnosticRoot + "/captures"
            ])
            guard let runRoot = environment["COMMANDEM_NEW_PROJECT_ROOT"],
                  environment["HOME"] == runRoot + "/home",
                  environment["CFFIXED_USER_HOME"] == runRoot + "/home",
                  NSHomeDirectory() == runRoot + "/home",
                  environment["COMMANDEM_HOME"] == runRoot + "/go",
                  environment["COMMANDEM_SUPPORT_DIR"] == runRoot + "/go",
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
                model.queueWindowCommand("home", because: "guided-test-driver")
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
    // MARK: finite ordinary-Guided onboarding observation, temporary driver slice 2

    private enum OnboardingRole: String {
        case creationOnly = "creation-only-control"
        case coding = "coding-staged-action"
        case wrongOwner = "wrong-owner-control"
    }
    private enum OnboardingFailure: String, Error {
        case invalidRole, privateAdmission, fixtureAdmission, pipelineTimeout
        case pipelineIncomplete, forbiddenInvocation, malformedLedger, probeNotJoined
    }
    private struct CLIObservation: Decodable {
        let argv: [String]
        let allowed: Bool
    }

    private static func onboardingCalls(_ root: URL) throws -> [[String]] {
        let path = root.appendingPathComponent("argv.jsonl").path
        let fd = open(path, O_RDONLY | O_NOFOLLOW)
        guard fd >= 0 else { throw OnboardingFailure.malformedLedger }
        let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
        defer { try? handle.close() }
        var info = stat()
        guard fstat(fd, &info) == 0, (info.st_mode & S_IFMT) == S_IFREG,
              info.st_uid == getuid(), info.st_nlink == 1,
              (info.st_mode & 0o777) == 0o600, info.st_size <= 1_048_576 else {
            throw OnboardingFailure.malformedLedger
        }
        let raw = try handle.read(upToCount: 1_048_577) ?? Data()
        guard raw.count <= 1_048_576 else { throw OnboardingFailure.malformedLedger }
        let rows = try String(decoding: raw, as: UTF8.self).split(separator: "\n").map {
            try JSONDecoder().decode(CLIObservation.self, from: Data($0.utf8))
        }
        guard rows.count <= 4096, rows.allSatisfy(\.allowed) else {
            throw OnboardingFailure.forbiddenInvocation
        }
        let forbidden = Set(["approve", "run", "runner", "ask", "chat", "conduct", "orchestrate", "autopilot"])
        guard !rows.contains(where: { $0.argv.first.map(forbidden.contains) == true }) else {
            throw OnboardingFailure.forbiddenInvocation
        }
        return rows.map(\.argv)
    }

    private static func observeGuidedCreation(model: CommandemModel, fixture: CreationFixture) async throws -> StateSnapshot {
        guard record == nil, let owner, owns(window: owner, generation: fixture.generation),
              fixture.probe.isInstalled, fixture.probe.snapshot?.canCreate == true else {
            throw OnboardingFailure.fixtureAdmission
        }
        return try await withCheckedThrowingContinuation { continuation in
            let nonce = UUID()
            record = continuation; recordID = nonce
            creationObservation = .init(nonce: nonce, generation: fixture.generation)
            // Separate preregistered creation-pipeline budget. Binding its real
            // callback UUID replaces this with the unchanged four-second gate.
            deadline = Task { @MainActor in
                do { try await Task.sleep(for: .seconds(20)) } catch { return }
                guard recordID == nonce else { return }
                finishRecord(.failure(OnboardingFailure.pipelineTimeout))
            }
            guard fixture.probe.startOnce(), fixture.probe.startCount == 1,
                  !fixture.probe.startOnce() else {
                finishRecord(.failure(OnboardingFailure.fixtureAdmission)); return
            }
        }
    }

    /// Observation-only readiness wait with the existing four-second admission
    /// budget, not a business retry or a creation-pipeline timeout.
    private static func awaitOnboarding(_ predicate: @escaping () -> Bool) async throws {
        let end = ProcessInfo.processInfo.systemUptime + 4
        while !predicate(), ProcessInfo.processInfo.systemUptime < end {
            try await Task.sleep(for: .milliseconds(10))
        }
        guard predicate() else { throw OnboardingFailure.fixtureAdmission }
    }

    private static func runOnboarding(model: CommandemModel, directory: String, roleValue: String) async {
        let output = URL(fileURLWithPath: directory, isDirectory: true)
        var phase = "admission"
        let oldProjects = model.projects, oldCLI = model.commandemPath
        let oldDefaults = TestPrefsOverride.active
        let suiteName = "commandem-test-guided-onboarding-\(UUID().uuidString)"
        var defaults: UserDefaults?
        var installed = false, outputAdmitted = false
        var fixture: CreationFixture?
        func result(_ status: String, _ reason: String, state: StateSnapshot? = nil) {
            guard outputAdmitted else { return }
            struct Receipt: Encodable {
                let schemaVersion = 1
                let role: String
                let status: String
                let phase: String
                let reason: String
                let state: StateSnapshot?
                let claims: String
            }
            let receipt = Receipt(role: roleValue, status: status, phase: phase, reason: reason, state: state,
                claims: "Isolated actual Window and installed Guided fake-CLI pipeline only; no native Create press, real queue, approval, provider or roadmap-generation claim.")
            if let data = try? JSONEncoder().encode(receipt) {
                try? data.write(to: output.appendingPathComponent("guided-onboarding-result.json"), options: .atomic)
            }
        }
        func cleanup() -> Bool {
            finishRecord(.failure(Failure.missingRecord))
            let joined = fixture?.probe.isRunning != true
            guard joined else { return false }
            _ = fixture?.probe.uninstall()
            admittedCreationFixture = nil
            fixtureName = nil; fixtureDirectory = nil; owner = nil; admittedModel = nil
            if installed {
                // Do not overwrite a foreign/stream-replaced list on teardown.
                if model.projects.isEmpty || (model.projects.count == 1
                    && model.projects.first?.name == fixture?.name) { model.projects = oldProjects }
                // Same instance-owned stream shutdown as ordinary app quit.
                CommandemStream.active?.stop()
                model.commandemPath = oldCLI
                TestPrefsOverride.active = oldDefaults
                defaults?.removePersistentDomain(forName: suiteName)
            }
            return true
        }
        do {
            guard let role = OnboardingRole(rawValue: roleValue), oldDefaults == nil, oldProjects.isEmpty else {
                throw OnboardingFailure.invalidRole
            }
            let environment = ProcessInfo.processInfo.environment
            guard let runRoot = environment["COMMANDEM_NEW_PROJECT_ROOT"],
                  environment["HOME"] == runRoot + "/home",
                  environment["CFFIXED_USER_HOME"] == runRoot + "/home",
                  NSHomeDirectory() == runRoot + "/home",
                  environment["COMMANDEM_HOME"] == runRoot + "/go",
                  environment["COMMANDEM_SUPPORT_DIR"] == runRoot + "/go",
                  environment["COMMANDEM_NO_DOTENV"] == "1",
                  output.standardizedFileURL.path == runRoot + "/captures" else {
                throw OnboardingFailure.privateAdmission
            }
            var info = stat()
            guard lstat(output.path, &info) == 0, (info.st_mode & S_IFMT) == S_IFDIR,
                  info.st_uid == getuid(), (info.st_mode & 0o777) == 0o700,
                  output.resolvingSymlinksInPath().standardizedFileURL.path == output.path else {
                throw OnboardingFailure.privateAdmission
            }
            outputAdmitted = true
            let root = URL(fileURLWithPath: runRoot, isDirectory: true)
            guard runRoot.hasPrefix("/"), !runRoot.utf8.contains(0),
                  let physicalRoot = PrivateDemoConfiguration.canonicalPath(runRoot),
                  physicalRoot == "/private/tmp/" + root.lastPathComponent,
                  runRoot == "/tmp/" + root.lastPathComponent || runRoot == physicalRoot,
                  root.lastPathComponent.range(of: "^commandem-created-open-live-[0-9a-f]{32}$",
                                               options: .regularExpression) != nil else {
                throw OnboardingFailure.privateAdmission
            }
            // Only the existing system /tmp alias may lead to these exact
            // physical private children. No symlink child or loose root prefix.
            let privateParents = [physicalRoot, physicalRoot + "/home",
                                  physicalRoot + "/home/go", physicalRoot + "/home/go/bin"]
            for parent in privateParents {
                guard PrivateDemoConfiguration.canonicalPath(parent) == parent,
                      lstat(parent, &info) == 0, (info.st_mode & S_IFMT) == S_IFDIR,
                      info.st_uid == getuid(), (info.st_mode & 0o7777) == 0o700 else {
                    throw OnboardingFailure.privateAdmission
                }
            }
            let expectedCLI = physicalRoot + "/home/go/bin/commandem"
            guard PrivateDemoConfiguration.canonicalPath(expectedCLI) == expectedCLI,
                  lstat(expectedCLI, &info) == 0, (info.st_mode & S_IFMT) == S_IFREG,
                  info.st_uid == getuid(), (info.st_mode & 0o7777) == 0o700,
                  info.st_nlink == 1, access(expectedCLI, X_OK) == 0 else {
                throw OnboardingFailure.privateAdmission
            }
            phase = "cli-and-parent-admission"
            admissionFacts("onboarding-private-cli", matches: [
                "cliPresent": oldCLI != nil,
                "cliExpected": oldCLI.map { !$0.utf8.contains(0) && PrivateDemoConfiguration.canonicalPath($0) == expectedCLI } ?? false,
                "parentPreferenceAbsent": UserDefaults.standard.object(forKey: "commandem.newProjectParentDir") == nil
            ])
            // The measured entry snapshot may precede normal stream startup.
            // Finite fixture DI admits nil, never a different nonnil executable.
            guard oldCLI.map({ !$0.utf8.contains(0) && PrivateDemoConfiguration.canonicalPath($0) == expectedCLI }) ?? true,
                  UserDefaults.standard.object(forKey: "commandem.newProjectParentDir") == nil else {
                throw OnboardingFailure.privateAdmission
            }
            await Task.yield()
            let windows = MainWindowRegistry.shared.liveWindows()
            guard windows.count == 1, let window = windows.first, window.isVisible,
                  window.attachedSheet == nil, !WindowReuseNativeProbe.active,
                  model.projects.isEmpty, TestPrefsOverride.active == nil else {
                throw OnboardingFailure.fixtureAdmission
            }
            owner = window; admittedModel = model
            phase = "private-suite-admission"
            guard let privateDefaults = UserDefaults(suiteName: suiteName) else { throw OnboardingFailure.privateAdmission }
            defaults = privateDefaults; installed = true; TestPrefsOverride.active = privateDefaults
            // This admitted fake pipeline needs the exact validated fixture CLI;
            // the existing cleanup restores the untouched entry snapshot.
            model.commandemPath = expectedCLI
            admissionFacts("onboarding-private-cli-binding", matches: [
                "expectedCLIValidated": true,
                "fixtureCLIBound": model.commandemPath == expectedCLI
            ])
            let before = try await observeAction(model: model, action: .home) {
                model.queueWindowCommand("home", because: "guided-test-driver"); return nil
            }
            recordPendingCommandPoint(.homeResumed, model: model, generation: before.generation,
                                      command: model.pendingWindowCommand)
            guard before.isHome, owns(window: window, generation: before.generation) else {
                throw OnboardingFailure.fixtureAdmission
            }
            if role == .wrongOwner {
                phase = "wrong-owner-control"
                let decoy = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 40, height: 40),
                                     styleMask: .borderless, backing: .buffered, defer: false)
                decoy.isReleasedWhenClosed = false
                defer { decoy.close() }
                guard !owns(window: decoy, generation: before.generation),
                      owns(window: window, generation: before.generation) else {
                    throw Failure.wrongOwner
                }
                result("pass", "WRONG_OWNER_IDENTITY_GATE_NEGATIVE", state: before)
                guard cleanup() else { throw OnboardingFailure.probeNotJoined }
                NSApp.terminate(nil); return
            }
            phase = "home-render-prerequisite"
            // Match the existing handoff fixture's finite render phase: the
            // Home state receipt precedes its 200ms transition. This is fixture
            // readiness calibration, not an action retry or runtime repair.
            try await Task.sleep(for: .milliseconds(350))
            guard before.isHome, owner === window,
                  owns(window: window, generation: before.generation),
                  window.windowNumber == before.windowNumber, window.isVisible,
                  model.projects.isEmpty, window.attachedSheet == nil else {
                throw OnboardingFailure.fixtureAdmission
            }
            try capture("onboarding-home-before", state: before, window: window, output: output,
                        delivery: "existing-home-render-prerequisite")
            recordPendingCommandPoint(.homeRenderSettled, model: model, generation: before.generation,
                                      command: model.pendingWindowCommand)
            guard let physicalHome = PrivateDemoConfiguration.canonicalPath(NSHomeDirectory()),
                  physicalHome == physicalRoot + "/home" else { throw OnboardingFailure.privateAdmission }
            let parent = physicalHome + "/Code"
            guard !FileManager.default.fileExists(atPath: parent) else { throw OnboardingFailure.privateAdmission }
            try FileManager.default.createDirectory(atPath: parent, withIntermediateDirectories: false,
                                                   attributes: [.posixPermissions: 0o700])
            let name = "created-onboarding-" + UUID().uuidString.lowercased()
            let probe = GuidedCreationFixtureProbe()
            let setup = CreationFixture(probe: probe, name: name,
                blueprint: role == .coding ? "app-cli" : "workspace-blank",
                brief: role == .coding ? "A bounded synthetic tool." : "",
                parentDirectory: parent, generation: before.generation)
            fixture = setup; admittedCreationFixture = setup
            fixtureName = name; fixtureDirectory = parent + "/" + name
            guard ProjectDefaultViewPrefs.tab(for: name) == nil,
                  privateDefaults.string(forKey: "commandem.lastTab") == nil else {
                throw OnboardingFailure.privateAdmission
            }
            guard admitsCreationParent(parent, probe: probe) else { throw OnboardingFailure.fixtureAdmission }
            phase = "installed-guided-sheet"
            model.pendingWindowCommand = "guidedNew"
            recordPendingCommandPoint(.guidedPublished, model: model, generation: before.generation,
                                      command: model.pendingWindowCommand)
            let publishedCommand = model.pendingWindowCommand
            admissionFacts("onboarding-guided-command-published", matches: [
                "pendingNil": publishedCommand == nil,
                "pendingGuided": publishedCommand == "guidedNew",
                "pendingOther": publishedCommand != nil && publishedCommand != "guidedNew"
            ])
            do {
                try await awaitOnboarding {
                    window.attachedSheet != nil && probe.isInstalled && probe.snapshot?.canCreate == true
                }
            } catch {
                let originalError = error
                recordPendingCommandPoint(.deadline, model: model, generation: before.generation,
                                          command: model.pendingWindowCommand)
                let pendingCommand = model.pendingWindowCommand
                admissionFacts("onboarding-guided-sheet-deadline", matches: [
                    "attachedSheet": window.attachedSheet != nil,
                    "probeInstalled": probe.isInstalled,
                    "canCreate": probe.snapshot?.canCreate == true,
                    "fixtureBound": creationFixture(model: model, generation: before.generation)?.probe === probe,
                    "pendingNil": pendingCommand == nil,
                    "pendingGuided": pendingCommand == "guidedNew",
                    "pendingOther": pendingCommand != nil && pendingCommand != "guidedNew"
                ])
                // Failure-only observation, with read()'s unchanged four-second
                // deadline. Never retry showing/creating or replace the error.
                do {
                    let observed = try await read(model: model)
                    let data = try JSONEncoder().encode(observed)
                    try data.write(to: output.appendingPathComponent("guided-onboarding-failed-sheet-state.json"),
                                   options: .atomic)
                    admissionFacts("onboarding-guided-sheet-observation", matches: [
                        "stateRecorded": true,
                        "sameGeneration": observed.generation == before.generation,
                        "sameWindow": observed.windowNumber == before.windowNumber
                    ])
                    do {
                        guard owner === window, owns(window: window, generation: before.generation),
                              observed.generation == before.generation,
                              observed.windowNumber == window.windowNumber, window.isVisible else {
                            throw Failure.wrongOwner
                        }
                        let sheet = window.attachedSheet
                        let target = sheet ?? window
                        let image = try WindowSelfCapture.captureLatest(window: target, supportDirectory: output)
                        guard image.source == .windowServer, image.opaqueFraction.isFinite,
                              image.opaqueFraction >= WindowSelfCapture.completenessFloor else {
                            throw Failure.capture
                        }
                        let png = output.appendingPathComponent("guided-onboarding-failed-sheet.png")
                        try FileManager.default.copyItem(at: image.url, to: png)
                        let state = try JSONSerialization.jsonObject(with: data)
                        let receipt: [String: Any] = [
                            "schemaVersion": 1, "phase": "installed-guided-sheet-after-failure",
                            "delivery": "failure-only-existing-state-observation", "state": state,
                            "captureSource": "composited", "opaqueFraction": image.opaqueFraction,
                            "capturedAttachedSheet": sheet != nil,
                            "capturedWindowNumber": target.windowNumber,
                            "ownerWindowNumber": window.windowNumber
                        ]
                        try JSONSerialization.data(withJSONObject: receipt, options: .sortedKeys).write(
                            to: output.appendingPathComponent("guided-onboarding-failed-sheet.json"), options: .atomic)
                        admissionFacts("onboarding-guided-sheet-capture", matches: [
                            "captureRecorded": true, "capturedAttachedSheet": sheet != nil
                        ])
                    } catch {
                        admissionFacts("onboarding-guided-sheet-capture", matches: [
                            "captureRecorded": false,
                            "ownerRefused": (error as? Failure) == .wrongOwner,
                            "captureRefused": (error as? Failure) == .capture || error is WindowSelfCapture.CaptureError
                        ])
                    }
                } catch {
                    admissionFacts("onboarding-guided-sheet-observation", matches: ["stateRecorded": false])
                }
                throw originalError
            }
            phase = "actual-guided-pipeline"
            let after = try await observeGuidedCreation(model: model, fixture: setup)
            guard after.generation == before.generation, after.windowNumber == before.windowNumber,
                  after.isOnboardingDestination else { throw Failure.wrongState }
            try await awaitOnboarding { !probe.isRunning && probe.completionCount == 1 && window.attachedSheet == nil }
            let calls = try onboardingCalls(root)
            let business = calls.filter { ["new", "health", "recipe", "enqueue"].contains($0.first ?? "")
                && !($0.first == "health" && $0.last == "--json") }
            let projectDirectory = parent + "/" + name
            let expected: [[String]] = role == .coding ? [
                ["new", projectDirectory, "--template", "go"], ["health", name, "--apply"],
                ["recipe", "run", "app-cli", name, "A bounded synthetic tool."],
                ["enqueue", name, "Synthetic planned build task\n\nDuring planning, propose concrete Missions and tasks with acceptance criteria and a commandem.toml roadmap diff; do not edit project files.\nAfter explicit approval, persist the reviewed roadmap before feature implementation.\nDo not automatically start or approve agent work."]
            ] : [["new", projectDirectory, "--template", "blank"]]
            guard business == expected, calls.contains(["status", "--json"]),
                  probe.terminalSnapshot?.finished == true, probe.terminalSnapshot?.creating == false else {
                throw OnboardingFailure.pipelineIncomplete
            }
            phase = "actual-window-destination"
            try await Task.sleep(for: .milliseconds(350))
            let settled = try await read(model: model)
            guard settled.isOnboardingDestination, settled.generation == after.generation,
                  settled.windowNumber == after.windowNumber else { throw Failure.wrongState }
            try capture("onboarding-after", state: settled, window: window, output: output,
                        delivery: "installed-guided-fake-cli-pipeline")
            if role == .creationOnly {
                guard !settled.hasAction else { throw Failure.wrongState }
                result("pass", "CREATION_ONLY_NO_STAGED_WORK_ACTION", state: settled)
            } else if !settled.hasAction || settled.actionTitle != .commandCenter || settled.notice != .staged {
                result("product-red", "STAGED_WORK_ACTION_LOST_AFTER_GUIDED_NAVIGATION", state: settled)
                guard cleanup() else { throw OnboardingFailure.probeNotJoined }
                exit(1)
            } else {
                phase = "persistent-action-observation"
                try await Task.sleep(for: .seconds(3))
                let later = try await read(model: model)
                guard later.isOnboardingDestination, later.hasAction, later.actionTitle == .commandCenter,
                      later.notice == .staged, later.generation == settled.generation, later.windowNumber == settled.windowNumber else {
                    throw Failure.wrongState
                }
                result("pass", "STAGED_WORK_ACTION_RETAINED_AFTER_GUIDED_NAVIGATION", state: later)
            }
            guard cleanup() else { throw OnboardingFailure.probeNotJoined }
            NSApp.terminate(nil)
        } catch {
            let reason = (error as? OnboardingFailure)?.rawValue ?? (error as? Failure)?.rawValue ?? "fixture-io"
            result("invalid", reason)
            if !cleanup() {
                // Never unmount a still-running installed create Task. The outer
                // owned-process deadline retains responsibility for this process.
                FileHandle.standardError.write(Data("commandem-guided-onboarding: owned pipeline not joined; fixture retained\n".utf8))
                // Keep this owned App and its installed Task alive for the
                // original outer process bound; do not orphan its CLI child.
                return
            }
            FileHandle.standardError.write(Data("commandem-guided-onboarding: invalid phase=\(phase) reason=\(reason)\n".utf8))
            exit(2)
        }
    }
}
#endif
