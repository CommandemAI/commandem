#if DEBUG
import AppKit
import Combine
import CryptoKit
import Darwin
import Foundation
import SwiftUI

/// Actual small-section/controller fixture; never constructs the ordinary App,
/// its model, a preference store, or a second action-target controller.
@MainActor
final class SnippetTestDriverScenario {
    @MainActor
    final class Store {
        var rows = [PromptSnippet(id: "fixture-one", title: "Review", body: "Synthetic first fragment"),
                    PromptSnippet(id: "fixture-two", title: "Verify", body: "Synthetic second fragment")]
        private(set) var writeAttempts = 0
        private(set) var acceptedWrites = 0
        var fails = false
        enum Failure: Error { case syntheticWrite }
        func save(_ rows: [PromptSnippet]) throws {
            writeAttempts += 1
            if fails { throw Failure.syntheticWrite }
            self.rows = rows
            acceptedWrites += 1
        }
    }

    enum Phase: String, Codable { case mounted, completed, failed }
    enum FailurePhase: String, Codable { case mount, ready, action, capture, teardown }
    enum FailureReason: String, Codable {
        case mountDeadline = "mount_deadline", mountedOwnerMissing = "mounted_owner_missing"
        case readyNotCompleted = "ready_not_completed", actionNotCompleted = "action_not_completed"
        case terminalStateMismatch = "terminal_state_mismatch", captureUnqualified = "capture_unqualified"
        case teardownIncomplete = "teardown_incomplete"
    }
    struct Failure: Codable, Equatable {
        let phase: FailurePhase
        let reason: FailureReason
        let registryReason: AppTestDriverRegistry.Reason?
    }
    struct CaptureFact: Codable, Equatable {
        enum Source: String, Codable { case windowServer = "window_server", viewHierarchy = "view_hierarchy", unavailable }
        enum Reason: String, Codable { case captureFailed = "capture_failed", incomplete, notAttempted = "not_attempted" }
        let source: Source
        let opaqueFraction: Double?
        let imageSHA256: String?
        let reason: Reason?
        // A fallback image can never certify compositor success.
        var qualified: Bool {
            source == .windowServer && reason == nil && imageSHA256?.count == 64
                && imageSHA256?.allSatisfy { "0123456789abcdef".contains($0) } == true
                && opaqueFraction.map { $0.isFinite && $0 >= WindowSelfCapture.completenessFloor && $0 <= 1 } == true
        }
        static let omitted = CaptureFact(source: .unavailable, opaqueFraction: nil,
                                         imageSHA256: nil, reason: .notAttempted)
    }
    struct PhaseFact: Codable {
        let phase: Phase
        let state: AppTestDriverRegistry.State
        let acceptedWrites: Int
        let mountGeneration: UInt64?
        let capture: CaptureFact
    }
    struct TeardownFact: Codable, Equatable {
        let registryRetired: Bool
        let observationReleased: Bool
        let sheetDetached: Bool
        let windowsClosed: Bool
        let writerJoined: Bool
        var complete: Bool { registryRetired && observationReleased && sheetDetached && windowsClosed && writerJoined }
    }
    struct Receipt: Codable {
        enum Status: String, Codable { case completed, failed }
        let schemaVersion: Int
        let registryMarker: String
        let scenario: String
        let action: AppTestDriverRegistry.Action
        let status: Status
        let primaryFailure: Failure?
        let actionResult: AppTestDriverRegistry.Result?
        let captureQualified: Bool
        let phases: [PhaseFact]
        let teardown: TeardownFact?
    }
    typealias Capture = @MainActor (NSWindow, Phase) -> CaptureFact

    let registry: AppTestDriverRegistry
    let store: Store
    let persistence: PromptSnippetPersistence
    private(set) var parent: NSWindow?
    private(set) var sheet: NSWindow?
    private(set) var mount: AppTestDriverRegistry.Mount?
    private(set) var mounted = false
    private var observation: AnyCancellable?
    private var lifecycleObservations: [AnyCancellable] = []
    private var lifecycleRead: Task<Void, Never>?
    private var onMounted: (@MainActor () -> Void)?
    private var completed = false
    private var phases: [PhaseFact] = []
    private var initialMountGeneration: UInt64?
    private var primaryFailure: Failure?
    private var actionResult: AppTestDriverRegistry.Result?
    private var teardown: TeardownFact?
    private let capture: Capture

    init(registry: AppTestDriverRegistry? = nil, store: Store? = nil,
         capture: @escaping Capture = { _, _ in .omitted }) {
        self.registry = registry ?? AppTestDriverRegistry()
        let store = store ?? Store()
        self.store = store
        self.capture = capture
        persistence = PromptSnippetPersistence(load: { store.rows }, save: { try store.save($0) })
    }

    func state() -> AppTestDriverRegistry.State {
        let phase: AppTestDriverRegistry.Phase
        switch persistence.controller.phase {
        case .saved: phase = .saved
        case .editing: phase = .editing
        case .saving: phase = .saving
        case .failed: phase = .failed
        }
        let attached = parent != nil && sheet != nil
            && parent?.attachedSheet === sheet && sheet?.sheetParent === parent
        return .init(phase: phase, revision: persistence.controller.revision,
                     draftCount: persistence.controller.draft.count, storedCount: store.rows.count,
                     writeAttempts: store.writeAttempts,
                     isWriterInFlight: persistence.controller.isWriterInFlight,
                     isMounted: mounted, isVisible: sheet?.isVisible == true && parent?.isVisible == true,
                     isSheetAttached: attached)
    }

    func open(onMounted: (@MainActor () -> Void)? = nil) {
        guard parent == nil && sheet == nil && teardown == nil else { return }
        self.onMounted = onMounted
        let parent = NSWindow(contentRect: NSRect(x: 80, y: 80, width: 700, height: 620),
                              styleMask: [.titled], backing: .buffered, defer: false)
        let sheet = NSWindow(contentRect: NSRect(x: 80, y: 80, width: 600, height: 520),
                             styleMask: [.titled], backing: .buffered, defer: false)
        parent.title = "Synthetic driver owner"
        sheet.title = "Synthetic prompt snippets"
        for window in [parent, sheet] {
            window.isReleasedWhenClosed = false
            window.isRestorable = false
            window.isOpaque = true
        }
        self.parent = parent
        self.sheet = sheet
        parent.contentView = NSView(frame: NSRect(x: 0, y: 0, width: 700, height: 620))
        for window in [parent, sheet] {
            for name in [NSWindow.willBeginSheetNotification, NSWindow.didEndSheetNotification,
                         NSWindow.didExposeNotification, NSWindow.willCloseNotification,
                         NSWindow.didMiniaturizeNotification, NSWindow.didDeminiaturizeNotification] {
                lifecycleObservations.append(NotificationCenter.default.publisher(for: name, object: window)
                    .sink { [weak self] _ in self?.scheduleLifecycleRead() })
            }
        }
        parent.requestFocus(.orderFront, because: "snippet-test-driver")
        parent.beginSheet(sheet)
        let attachment = AppTestDriverSnippetAttachment(
            mounted: { [weak self] owner, window in self?.didMount(owner, in: window) },
            unmounted: { [weak self] owner, window in self?.didUnmount(owner, in: window) })
        let root = PromptSnippetsSettingsSection(persistence: persistence, testDriverAttachment: attachment)
            .padding(20).frame(width: 600, height: 520)
            .background(Color(nsColor: .windowBackgroundColor))
        // Attach the real StateObject after beginSheet: its native witness may
        // fire synchronously when contentView is installed.
        sheet.contentView = NSHostingView(rootView: root)
    }

    private func didMount(_ owner: PromptSnippetPersistence, in window: NSWindow) {
        guard owner === persistence, window === sheet, let parent, let sheet,
              !mounted else { return }
        mounted = true
        let registered = registry.register(owner: owner, window: parent, sheet: sheet,
            snapshot: { [weak self] in self?.state() }, action: { [weak self, weak owner] action in
                guard let self, let owner, owner === self.persistence, self.mounted,
                      self.sheet?.sheetParent === self.parent else { throw Store.Failure.syntheticWrite }
                switch action { case .snippetsAdd: owner.add() }
            })
        mount = registered
        if initialMountGeneration == nil { initialMountGeneration = registered.generationID }
        // objectWillChange is pre-mutation. The registry coalesces a fresh
        // deferred MainActor read; this subscription predates ready/dispatch.
        observation = owner.controller.objectWillChange.sink { [weak self] _ in
            guard let self, let mount = self.mount else { return }
            self.registry.notifyWillChange(mount)
        }
        registry.notifyChanged(registered)
        scheduleLifecycleRead()
    }

    private func scheduleLifecycleRead() {
        guard lifecycleRead == nil else { return }
        lifecycleRead = Task { @MainActor [weak self] in
            await Task.yield()
            guard !Task.isCancelled, let self else { return }
            self.lifecycleRead = nil
            guard let mount = self.mount else { return }
            self.registry.notifyChanged(mount)
            let current = self.state()
            guard current.isMounted, current.isVisible, current.isSheetAttached else { return }
            let notify = self.onMounted
            self.onMounted = nil
            notify?()
        }
    }

    private func didUnmount(_ owner: PromptSnippetPersistence, in window: NSWindow) {
        guard owner === persistence, window === sheet else { return }
        retire()
    }
    private func retire() {
        mounted = false
        lifecycleRead?.cancel()
        lifecycleRead = nil
        observation?.cancel()
        observation = nil
        if let mount { registry.unregister(mount) }
        mount = nil
    }

    func ready(timeout: TimeInterval = 5) async -> AppTestDriverRegistry.Result? {
        guard let mount, let parent, let sheet, mounted else { return nil }
        return await registry.request(scope: mount, expectedOwner: persistence,
            expectedWindow: parent, expectedSheet: sheet, requestID: "snippet-ready",
            expectation: .ready(draftCount: 2, storedCount: 2), timeout: timeout)
    }

    func add(expectedOwner: AnyObject? = nil, expectedWindow: AnyObject? = nil,
             expectedSheet: AnyObject? = nil, requestID: String = "snippet-add",
             timeout: TimeInterval = 5) async -> AppTestDriverRegistry.Result? {
        guard let mount, let parent, let sheet, mounted else { return nil }
        return await registry.request(scope: mount, expectedOwner: expectedOwner ?? persistence,
            expectedWindow: expectedWindow ?? parent, expectedSheet: expectedSheet ?? sheet, requestID: requestID,
            action: .snippetsAdd,
            expectation: .saved(draftCount: 3, storedCount: 3, minimumRevision: 1, minimumWriteAttempts: 1),
            timeout: timeout)
    }

    func observePhase(_ phase: Phase) {
        guard phases.count < 3, let sheet else { return }
        phases.append(.init(phase: phase, state: state(), acceptedWrites: store.acceptedWrites,
                            mountGeneration: mount?.generationID, capture: capture(sheet, phase)))
    }
    func recordAction(_ result: AppTestDriverRegistry.Result) { actionResult = result }
    func recordFailure(_ failure: Failure) {
        // An action failure remains primary through capture and cleanup.
        if primaryFailure == nil { primaryFailure = failure }
    }
    func receipt() -> Receipt {
        Self.makeReceipt(primaryFailure: primaryFailure, actionResult: actionResult,
                         phases: phases, suppliedGeneration: initialMountGeneration, teardown: teardown)
    }

    // The live receipt and structural opposite use the same admission path.
    static func makeReceipt(primaryFailure: Failure?, actionResult: AppTestDriverRegistry.Result?,
                            phases: [PhaseFact], suppliedGeneration: UInt64?, teardown: TeardownFact?) -> Receipt {
        let generationQualified = suppliedGeneration.map { supplied in
            phases.count == 2 && phases.allSatisfy { $0.mountGeneration == supplied }
        } == true
        let captureQualified = phases.map(\.phase) == [.mounted, .completed]
            && phases.allSatisfy { $0.capture.qualified }
        let failure = primaryFailure
            ?? (actionResult?.status != .completed
                ? Failure(phase: .action, reason: .actionNotCompleted, registryReason: actionResult?.reason) : nil)
            ?? (!generationQualified ? Failure(phase: .action, reason: .terminalStateMismatch, registryReason: nil) : nil)
            ?? (!captureQualified ? Failure(phase: .capture, reason: .captureUnqualified, registryReason: nil) : nil)
            ?? (teardown?.complete != true ? Failure(phase: .teardown, reason: .teardownIncomplete, registryReason: nil) : nil)
        return Receipt(schemaVersion: 1, registryMarker: AppTestDriver.registryMarker,
                       scenario: AppTestDriverConfiguration.scenarioID, action: .snippetsAdd,
                       status: failure == nil && actionResult?.status == .completed ? .completed : .failed,
                       primaryFailure: failure, actionResult: actionResult,
                       captureQualified: captureQualified, phases: phases, teardown: teardown)
    }

    /// Called only after the synthetic writer has reached a terminal state.
    /// Native detach and all owned references are inspected, never presumed.
    @discardableResult
    func close() -> TeardownFact {
        if let teardown { return teardown }
        onMounted = nil
        registry.cancelActive()
        retire()
        lifecycleObservations.forEach { $0.cancel() }
        lifecycleObservations.removeAll()
        let parent = self.parent, sheet = self.sheet
        if let parent, let sheet, parent.attachedSheet === sheet { parent.endSheet(sheet) }
        sheet?.contentView = nil
        sheet?.orderOut(nil)
        sheet?.close()
        parent?.contentView = nil
        parent?.orderOut(nil)
        parent?.close()
        self.sheet = nil
        self.parent = nil
        let fact = teardownFact(parent: parent, sheet: sheet)
        teardown = fact
        return fact
    }

    private func teardownFact(parent: NSWindow?, sheet: NSWindow?) -> TeardownFact {
        TeardownFact(registryRetired: mount == nil,
            observationReleased: observation == nil && lifecycleObservations.isEmpty && lifecycleRead == nil,
            sheetDetached: parent?.attachedSheet == nil && sheet?.sheetParent == nil,
            windowsClosed: parent?.isVisible != true && sheet?.isVisible != true,
            writerJoined: !persistence.controller.isWriterInFlight)
    }

    /// endSheet may finish through AppKit's event loop. Subscribe first and
    /// await its exact parent notification, with one deadline and no polling.
    func closeAndJoin() async -> TeardownFact {
        if let teardown { return teardown }
        let parent = self.parent, sheet = self.sheet
        var notification: AnyCancellable?
        var writerObservation: AnyCancellable?
        var deadline: Task<Void, Never>?
        var deferred: Task<Void, Never>?
        return await withCheckedContinuation { continuation in
            var finished = false
            @MainActor func finish(force: Bool) {
                guard !finished else { return }
                let fact = self.teardownFact(parent: parent, sheet: sheet)
                guard force || fact.complete else { return }
                finished = true
                notification?.cancel()
                notification = nil
                writerObservation?.cancel()
                writerObservation = nil
                deadline?.cancel()
                deferred?.cancel()
                self.teardown = fact
                continuation.resume(returning: fact)
            }
            func scheduleFreshJoinRead() {
                guard deferred == nil else { return }
                deferred = Task { @MainActor in
                    await Task.yield()
                    guard !Task.isCancelled else { return }
                    deferred = nil
                    finish(force: false)
                }
            }
            if let parent {
                notification = NotificationCenter.default.publisher(for: NSWindow.didEndSheetNotification, object: parent)
                    .sink { _ in scheduleFreshJoinRead() }
            }
            writerObservation = persistence.controller.objectWillChange.sink { _ in scheduleFreshJoinRead() }
            self.close()
            finish(force: false)
            if !finished {
                deadline = Task { @MainActor in
                    do { try await Task.sleep(nanoseconds: 2_000_000_000) } catch { return }
                    guard !Task.isCancelled else { return }
                    finish(force: true)
                }
            }
        }
    }

    private static func capture(window: NSWindow, phase: Phase, output: URL) -> CaptureFact {
        do {
            let directory = output.appendingPathComponent(phase.rawValue, isDirectory: true)
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                                                    attributes: [.posixPermissions: 0o700])
            let value = try WindowSelfCapture.captureLatest(window: window, supportDirectory: directory)
            let native = value.source == .windowServer
            let complete = native && value.opaqueFraction.isFinite
                && value.opaqueFraction >= WindowSelfCapture.completenessFloor && value.opaqueFraction <= 1
            let digest = SHA256.hash(data: try Data(contentsOf: value.url)).map { String(format: "%02x", $0) }.joined()
            return .init(source: native ? .windowServer : .viewHierarchy,
                         opaqueFraction: value.opaqueFraction.isFinite ? value.opaqueFraction : nil,
                         imageSHA256: digest, reason: complete ? nil : .incomplete)
        } catch {
            return .init(source: .unavailable, opaqueFraction: nil, imageSHA256: nil, reason: .captureFailed)
        }
    }

    private static func write(_ receipt: Receipt, output: URL) throws {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        let bytes = try encoder.encode(receipt)
        guard bytes.count <= 64 * 1024 else { throw Store.Failure.syntheticWrite }
        let path = output.appendingPathComponent("receipt.json").path
        let fd = Darwin.open(path, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW, 0o600)
        guard fd >= 0 else { throw Store.Failure.syntheticWrite }
        defer { Darwin.close(fd) }
        try bytes.withUnsafeBytes { buffer in
            guard let base = buffer.baseAddress else { return }
            var offset = 0
            while offset < buffer.count {
                let n = Darwin.write(fd, base.advanced(by: offset), buffer.count - offset)
                if n < 0 && errno == EINTR { continue }
                guard n > 0 else { throw Store.Failure.syntheticWrite }
                offset += n
            }
        }
    }

    static func run(configuration: AppTestDriverConfiguration) -> Int32 {
        let app = NSApplication.shared
        app.setActivationPolicy(.accessory)
        let scenario = SnippetTestDriverScenario(capture: { window, phase in
            capture(window: window, phase: phase, output: configuration.output)
        })
        var status: Int32 = 1
        var execution: Task<Void, Never>?
        var mountDeadline: Task<Void, Never>?
        func finish(_ failure: Failure?) async {
            guard !scenario.completed else { return }
            scenario.completed = true
            mountDeadline?.cancel()
            if let failure { scenario.recordFailure(failure) }
            _ = await scenario.closeAndJoin()
            let result = scenario.receipt()
            status = result.status == .completed ? 0 : 1
            do { try write(result, output: configuration.output) }
            catch {
                status = 1
                FileHandle.standardError.write(Data("commandem: test driver receipt unavailable\n".utf8))
            }
            app.stop(nil)
            if let event = NSEvent.otherEvent(with: .applicationDefined, location: .zero,
                modifierFlags: [], timestamp: 0, windowNumber: 0, context: nil,
                subtype: 0, data1: 0, data2: 0) { app.postEvent(event, atStart: false) }
        }
        mountDeadline = Task { @MainActor in
            do { try await Task.sleep(nanoseconds: 5_000_000_000) } catch { return }
            guard !Task.isCancelled else { return }
            scenario.observePhase(.failed)
            await finish(.init(phase: .mount, reason: .mountDeadline, registryReason: nil))
        }
        scenario.open {
            mountDeadline?.cancel()
            // One action task awaits ready, then sends one named action.
            execution = Task { @MainActor in
                guard let ready = await scenario.ready(), ready.status == .completed else {
                    scenario.observePhase(.failed)
                    await finish(.init(phase: .ready, reason: .readyNotCompleted, registryReason: nil))
                    return
                }
                scenario.observePhase(.mounted)
                guard let added = await scenario.add() else {
                    scenario.observePhase(.failed)
                    await finish(.init(phase: .action, reason: .mountedOwnerMissing, registryReason: nil))
                    return
                }
                scenario.recordAction(added)
                guard added.status == .completed else {
                    scenario.observePhase(.failed)
                    await finish(.init(phase: .action, reason: .actionNotCompleted, registryReason: added.reason))
                    return
                }
                let final = scenario.state()
                guard final.phase == .saved, final.revision == 1,
                      scenario.persistence.controller.acknowledgedRevision == final.revision,
                      final.draftCount == 3, final.storedCount == 3, final.writeAttempts == 1,
                      scenario.store.acceptedWrites == 1, !final.isWriterInFlight,
                      final.isMounted, final.isVisible, final.isSheetAttached else {
                    scenario.observePhase(.failed)
                    await finish(.init(phase: .action, reason: .terminalStateMismatch, registryReason: nil))
                    return
                }
                scenario.observePhase(.completed)
                await finish(nil)
            }
        }
        withExtendedLifetime(scenario) { app.run() }
        execution?.cancel()
        mountDeadline?.cancel()
        return status
    }
}
#endif
