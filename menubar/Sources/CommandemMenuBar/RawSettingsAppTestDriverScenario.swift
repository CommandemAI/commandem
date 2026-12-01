#if DEBUG
import AppKit
import CodeEditTextView
import Combine
import CryptoKit
import Darwin
import Foundation
import SwiftUI

/// A private running NSApplication, actual SettingsWindow root, installed raw
/// editor StateObject, and fixed synthetic CLI. No ordinary App services start.
@MainActor
final class RawSettingsAppTestDriverScenario {
    private static let seed = "agent_name = \"Initial\"\n"
    private static let edited = "agent_name = \"First\"\n"
    enum Failure: String, Error, Codable {
        case foundationHome, fixture, rootMount, open, leafMount, ready, nativeEditor
        case nativeInput, pendingEdit, doneTarget, donePress, hostNotRunning
        case earlySaving, earlyDismissal, terminal, ownerProbe, unexpectedCommand, capture, receipt
    }
    enum Stage: String, Codable { case rootMount, open, ready, loadedCapture, nativeInput, done, terminal }
    enum CaptureStage: String { case loaded, verdict }
    enum CaptureTarget: String, Codable { case sheet, parent, unavailable }
    typealias CaptureFact = SnippetTestDriverScenario.CaptureFact
    enum SavingDetachOrder: String, Codable {
        case beforeDetach = "saving_before_leaf_detach"
        case duringDetach = "saving_during_leaf_detach"
        case afterDetach = "saving_after_leaf_detach"
        case incomplete
    }
    struct PreferencesReceipt: Codable {
        let backend: String
        let suiteName: String
        let initialDomainAbsent: Bool
        let initialNameObserved: Bool
        let adoptedNameObserved: Bool
        let hookUsedSameStore: Bool
        let rootEnvironmentStoreSupplied: Bool
        let adopterUsedSameStore: Bool
        var hookRestored: Bool
        var cleanupRequested: Bool
        var logicalDomainEmptyAfterCleanup: Bool
    }
    struct Receipt: Codable {
        let schemaVersion: Int
        let scenario: String
        let registryMarker: String
        let succeeded: Bool
        let failure: Failure?
        let phaseAtVerdict: Stage
        let loadedCapture: CaptureFact
        let verdictCapture: CaptureFact
        let verdictCaptureTarget: CaptureTarget
        let captureQualified: Bool
        let applicationRunningAtAction: Bool
        let openUsesLocalControllerSeam: Bool
        let donePressCount: Int
        let actionRevision: UInt64?
        let actionDraftGeneration: UInt64?
        let actionSecondsSinceEdit: TimeInterval?
        let savingSecondsSinceEdit: TimeInterval?
        let leafDisappearEnteredSecondsSinceEdit: TimeInterval?
        let leafDisappearCompletedSecondsSinceEdit: TimeInterval?
        let savingEventOrder: UInt64?
        let leafDisappearEnteredEventOrder: UInt64?
        let leafDisappearCompletedEventOrder: UInt64?
        let savingDetachOrder: SavingDetachOrder
        let didEndSheetNotificationCount: Int
        let transportLedgerExact: Bool
        let transportLedgerEntryCount: Int?
        let dismissalSecondsSinceEdit: TimeInterval?
        let terminalSecondsSinceAction: TimeInterval?
        let ownerRetainedBeforeProbe: Int?
        let ownerProbeAttempts: Int
        let ownerProbeReturnedNil: Bool?
        let openResult: AppTestDriverRegistry.RawResult?
        let readyResult: AppTestDriverRegistry.RawResult?
        let doneResult: AppTestDriverRegistry.RawResult?
        let frozenBeforeCleanup: AppTestDriverRegistry.RawState
        let stateSessionReleasedBeforeCleanup: Bool
        let unexpectedCommands: Int
        var preferences: PreferencesReceipt
        var cleanupWriterJoined: Bool
        var cleanupWindowsClosed: Bool
    }

    let registry = AppTestDriverRegistry()
    let sessions = SettingsFileEditSessions()
    private let preferences: AppTestDriverOwnedPreferences
    private var preferenceInitialObserved = false, preferenceHookUsedSameStore = false
    private var preferenceRootStoreSupplied = false, preferenceAdopterUsedSameStore = false
    private let configuration: AppTestDriverConfiguration
    private let file: URL
    private let fakeCLI: URL
    private let transportLedger: URL
    private let sync = PrefsSync()
    private var attachment: AppTestDriverRawAttachment!
    private var parent: NSWindow?
    private weak var sheet: NSWindow?
    private weak var installedState: SettingsFileEditorState?
    // Retain the actual mounted session to observe its writer after the state
    // releases its lease. This does not retain an owner lease or recreate one.
    private var session: SettingsFileEditorSession?
    private var rootMount: AppTestDriverRegistry.Mount?
    private var leafMount: AppTestDriverRegistry.Mount?
    private var rootMounted = false, leafMounted = false, usingLeaf = false
    private var presentationActive = false
    private var editorSessionClearedAfterDisappear = false
    private var leafObservationScope: (owner: ObjectIdentifier, generation: UInt64)?
    private var installedOpen: (() -> Void)?
    private var readPresented: (() -> Bool)?
    private var rootReady: (() -> Void)?
    private var stateObservation: AnyCancellable?
    private var adapterObservation: AnyCancellable?
    private var phaseObservation: AnyCancellable?
    private var lifecycleObservations: [AnyCancellable] = []
    private var deferredRead: Task<Void, Never>?
    private var validations = 0, runtimeReads = 0, adoptions = 0, unexpected = 0
    private var bindingFalseCount = 0, dismissCount = 0, disappearCount = 0, unmountCount = 0
    private var donePressCount = 0
    private var editAt: TimeInterval?, armedAt: TimeInterval?, actionAt: TimeInterval?
    private var actionRevision: UInt64?, actionGeneration: UInt64?
    private var savingAt: TimeInterval?, dismissalAt: TimeInterval?, terminalAt: TimeInterval?
    private var disappearEnteredAt: TimeInterval?, disappearCompletedAt: TimeInterval?
    private var eventSequence: UInt64 = 0
    private var savingEventOrder: UInt64?, disappearEnteredOrder: UInt64?, disappearCompletedOrder: UInt64?
    private var didEndSheetCount = 0
    private var earlySaving = false, earlyDismissal = false, savedStatusSeen = false
    private var appRunningAtAction = false
    private var ownerBeforeProbe: Int?, ownerProbeCount = 0, ownerProbeNil: Bool?
    private var primaryFailure: Failure?
    private var stage: Stage = .rootMount
    private var loadedCapture: CaptureFact = .omitted
    private var openResult: AppTestDriverRegistry.RawResult?
    private var readyResult: AppTestDriverRegistry.RawResult?
    private var doneResult: AppTestDriverRegistry.RawResult?
    private var finishing = false

    private var now: TimeInterval { ProcessInfo.processInfo.systemUptime }
    init(configuration: AppTestDriverConfiguration) throws {
        self.configuration = configuration
        let home = configuration.root.appendingPathComponent("home", isDirectory: true).path
        guard NSHomeDirectory() == home, FileManager.default.homeDirectoryForCurrentUser.path == home,
              TestPrefsOverride.active == nil else { throw Failure.foundationHome }
        file = configuration.root.appendingPathComponent("state/settings.toml")
        fakeCLI = configuration.root.appendingPathComponent("fake-commandem")
        transportLedger = configuration.root.appendingPathComponent("transport-categories.log")
        preferences = try AppTestDriverOwnedPreferences(root: configuration.root)
        try preferences.installHook()
        preferenceHookUsedSameStore = TestPrefsOverride.active === preferences.defaults
        do { try createFixture() }
        catch {
            _ = preferences.restoreHookAfterCleanup()
            _ = preferences.removeOwnedDomainAfterCleanup(writersJoined: true, windowsClosed: true)
            throw error
        }
        preferenceInitialObserved = preferences.defaults.string(forKey: AgentIdentityPrefs.key) == "Initial"
        attachment = AppTestDriverRawAttachment(environment: environment(),
            rootMounted: { [weak self] window, open, presented in self?.didMountRoot(window, open: open, presented: presented) },
            rootUnmounted: { [weak self] window in self?.didUnmountRoot(window) },
            leafMounted: { [weak self] state, window in self?.didMountLeaf(state, window: window) },
            leafUnmounted: { [weak self] state, window in self?.didUnmountLeaf(state, window: window) },
            bindingRequested: { [weak self] value in self?.bindingRequested(value) },
            sheetDismissed: { [weak self] in self?.dismissCount += 1; self?.scheduleRead() },
            leafDisappearEntered: { [weak self] state in
                guard let self, state === self.installedState else { return }
                if self.disappearEnteredAt == nil {
                    self.disappearEnteredAt = self.now
                    self.disappearEnteredOrder = self.nextEvent()
                }
            },
            leafDisappeared: { [weak self] state in
                guard let self, state === self.installedState else { return }
                // Existing callback runs AFTER the real state's detach. Only
                // the exact registered owner/generation may end this semantic
                // presentation; native attachment witnesses are independent.
                guard let scope = self.leafObservationScope,
                      scope.owner == ObjectIdentifier(state),
                      self.leafMount?.generationID == scope.generation else {
                    self.fail(.leafMount); self.scheduleRead(); return
                }
                self.disappearCount += 1
                self.presentationActive = false
                self.editorSessionClearedAfterDisappear = state.session == nil
                if self.disappearCompletedAt == nil {
                    self.disappearCompletedAt = self.now
                    self.disappearCompletedOrder = self.nextEvent()
                }
                self.scheduleRead()
            })
    }

    private func createFixture() throws {
        func write(_ bytes: Data, _ url: URL, mode: mode_t = 0o600) throws {
            let fd = Darwin.open(url.path, O_CREAT | O_EXCL | O_WRONLY | O_NOFOLLOW, mode)
            guard fd >= 0 else { throw Failure.fixture }
            let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
            try handle.write(contentsOf: bytes); try handle.close()
        }
        func quoted(_ text: String) -> String { "'" + text.replacingOccurrences(of: "'", with: "'\\''") + "'" }
        let seed = configuration.root.appendingPathComponent("expected-seed")
        let edited = configuration.root.appendingPathComponent("expected-edited")
        let initialJSON = configuration.root.appendingPathComponent("runtime-seed.json")
        let editedJSON = configuration.root.appendingPathComponent("runtime-edited.json")
        try write(Data(), transportLedger)
        try write(Data(Self.seed.utf8), file)
        try write(Data(Self.seed.utf8), seed)
        try write(Data(Self.edited.utf8), edited)
        for (url, name) in [(initialJSON, "Initial"), (editedJSON, "First")] {
            try write(try JSONSerialization.data(withJSONObject:
                ["path": file.path, "settings": ["agent_name": name]], options: [.sortedKeys]), url)
        }
        let script = """
        #!/bin/sh
        set -eu
        record() {
            [ ! -L \(quoted(transportLedger.path)) ] && [ -f \(quoted(transportLedger.path)) ] || exit 91
            printf '%s\\n' "$1" >> \(quoted(transportLedger.path)) || exit 92
        }
        if [ "$#" -eq 2 ] && [ "$1" = prefs ] && [ "$2" = --json ]; then
            if /usr/bin/cmp -s \(quoted(file.path)) \(quoted(seed.path)); then
                record seed-json
                /bin/cat \(quoted(initialJSON.path)); exit 0
            elif /usr/bin/cmp -s \(quoted(file.path)) \(quoted(edited.path)); then
                record edited-json
                /bin/cat \(quoted(editedJSON.path)); exit 0
            fi
            record rejected-store
            exit 23
        elif [ "$#" -eq 3 ] && [ "$1" = prefs ] && [ "$2" = --validate-stdin ] && [ "$3" = --json ]; then
            if /usr/bin/cmp -s \(quoted(file.path)) \(quoted(seed.path)) && /usr/bin/cmp -s - \(quoted(edited.path)); then
                record edited-validate
                printf '%s\\n' '{"schema_version":1,"validation":{"valid":true,"code":"valid"}}'; exit 0
            fi
            record rejected-stdin-or-store
            exit 23
        fi
        record rejected-command
        exit 23
        """
        try write(Data(script.utf8), fakeCLI, mode: 0o700)
        // The raw.open seam is section-independent. Layout has no CLI task
        // children; System would mount unrelated workspace/doctor requests.
        preferences.defaults.set("layout", forKey: "commandem.settingsTab")
        preferences.defaults.set("Initial", forKey: AgentIdentityPrefs.key)
    }

    private func environment() -> SettingsFileEditorEnvironment {
        let transport = SettingsFileEditorEnvironment.live.capture
        return .init(sessions: sessions, capture: { [weak self] path, args, stdin, timeout in
            guard let self, path == self.fakeCLI.path, timeout == 15 else {
                self?.unexpected += 1; return .init(exitCode: 23, stdout: Data())
            }
            if args == ["prefs", "--json"], stdin == nil { self.runtimeReads += 1 }
            else if args == ["prefs", "--validate-stdin", "--json"], stdin == Self.edited {
                self.validations += 1
            } else {
                self.unexpected += 1; return .init(exitCode: 23, stdout: Data())
            }
            return await transport(path, args, stdin, timeout)
        }, adopt: { [weak self] next, previous in
            guard let self else { throw Failure.fixture }
            let store = self.preferences.defaults
            let result = try self.sync.adoptSavedSettingsJSON(next, previousJSON: previous, defaults: store)
            self.preferenceAdopterUsedSameStore = store === self.preferences.defaults
            self.adoptions += 1
            return result
        })
    }

    func openRoot(onMounted: @escaping () -> Void) {
        rootReady = onMounted
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
                                   synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = fakeCLI.path
        var root = SettingsWindowView(model: model,
            gestureBindings: GestureBindingSettingsModel(supportDirectoryURL: configuration.root.appendingPathComponent("support")),
            speechVoiceCatalog: SpeechVoiceCatalog(provider: { [] }))
        root.testDriverRawAttachment = attachment
        let parent = NSWindow(contentRect: NSRect(x: 80, y: 80, width: 700, height: 700),
                              styleMask: [.titled, .closable, .resizable], backing: .buffered, defer: false)
        parent.title = "Synthetic raw Settings driver"
        parent.isReleasedWhenClosed = false; parent.isRestorable = false; parent.isOpaque = true
        self.parent = parent
        for name in [NSWindow.willBeginSheetNotification, NSWindow.didEndSheetNotification,
                     NSWindow.didExposeNotification, NSWindow.willCloseNotification] {
            lifecycleObservations.append(NotificationCenter.default.publisher(for: name)
                .sink { [weak self] note in
                    guard let self, let window = note.object as? NSWindow,
                          window === self.parent || window === self.sheet else { return }
                    if note.name == NSWindow.didEndSheetNotification { self.didEndSheetCount += 1 }
                    // Keep the parent's didEndSheet observer after native
                    // unmount; its event schedules a fresh deferred native
                    // relationship read without a poll or deadline extension.
                    self.scheduleRead()
                })
        }
        preferenceRootStoreSupplied = true
        parent.contentView = NSHostingView(rootView: root.defaultAppStorage(preferences.defaults)
            .environment(\.accessibilityEnabled, true))
        parent.requestFocus(.makeKeyAndOrderFront, because: "settings-test-driver")
    }

    private func didMountRoot(_ window: NSWindow, open: @escaping () -> Void, presented: @escaping () -> Bool) {
        guard window === parent, !rootMounted else { fail(.rootMount); return }
        rootMounted = true; installedOpen = open; readPresented = presented
        rootMount = registry.registerRaw(owner: attachment!, window: window, sheet: window,
            snapshot: { [weak self] in self?.state() }, allowedActions: [.rawOpen],
            action: { [weak self] action in
                guard let self, action == .rawOpen, self.rootMounted, NSApp.isRunning,
                      self.readPresented?() == false, let open = self.installedOpen else { throw Failure.open }
                open()
            })
        Task { @MainActor [weak self] in
            guard let self else { return }
            let callback = self.rootReady; self.rootReady = nil; callback?()
        }
    }
    private func didUnmountRoot(_ window: NSWindow) {
        guard window === parent else { return }
        rootMounted = false
        if !finishing { fail(.rootMount) }
        scheduleRead()
    }
    private func didMountLeaf(_ state: SettingsFileEditorState, window: NSWindow) {
        guard window !== parent, installedState == nil else { fail(.leafMount); return }
        installedState = state; sheet = window; leafMounted = true
        presentationActive = true; editorSessionClearedAfterDisappear = false
        stateObservation = state.objectWillChange.sink { [weak self] _ in self?.scheduleRead() }
        scheduleRead()
    }
    private func didUnmountLeaf(_ state: SettingsFileEditorState, window: NSWindow) {
        guard state === installedState, window === sheet else { return }
        leafMounted = false; unmountCount += 1; scheduleRead()
    }
    private func bindingRequested(_ value: Bool) {
        if !value {
            bindingFalseCount += 1
            let at = now
            if dismissalAt == nil { dismissalAt = at }
            if let editAt, let armedAt, at >= armedAt, at < editAt + 0.4 { earlyDismissal = true }
        }
        scheduleRead()
    }
    private func captureSession() {
        guard session == nil, let actual = installedState?.session else { return }
        session = actual
        adapterObservation = actual.adapter.objectWillChange.sink { [weak self] _ in self?.scheduleRead() }
    }
    private func scheduleRead() {
        guard deferredRead == nil, !finishing else { return }
        deferredRead = Task { @MainActor [weak self] in
            await Task.yield()
            guard let self, !Task.isCancelled else { return }
            self.deferredRead = nil
            self.captureSession()
            self.observeTerminalProgress()
            if let mount = self.usingLeaf ? self.leafMount : self.rootMount { self.registry.notifyChanged(mount) }
        }
    }
    private func observeTerminalProgress() {
        guard let adapter = session?.adapter else { return }
        if adapter.phase == .saved && adapter.statusMessage == "Saved." { savedStatusSeen = true }
        let beforeProbe = state()
        // One explicit lazy-retirement observation only after every actual
        // lifecycle/save witness is already true. A nonnil lease is RED forever.
        if ownerProbeCount == 0, donePressCount == 1, let actionAt, now < actionAt + 3,
           let actionRevision, let actionGeneration,
           beforeProbe.revision == actionRevision, beforeProbe.draftGeneration == actionGeneration,
           beforeProbe.acknowledgedRevision == actionRevision,
           beforeProbe.phase == .saved, !beforeProbe.isWriterInFlight, savedStatusSeen,
           beforeProbe.draftIsEdited, !beforeProbe.draftIsSeed,
           beforeProbe.diskIsEdited, !beforeProbe.diskIsSeed,
           beforeProbe.writeAttempts == 1, beforeProbe.runtimeReadCount == 3, beforeProbe.adoptionCount == 1,
           unexpected == 0, transportLedgerFacts().exact,
           beforeProbe.sheetIsPhysicallyDetached, !beforeProbe.presentationActive,
           readPresented?() == false, beforeProbe.onDismissCount == 1, beforeProbe.leafDisappearCount == 1,
           beforeProbe.editorSessionClearedAfterDisappear, installedState?.session == nil {
            // Disk/ledger reads above must not move the probe beyond its budget.
            guard now < actionAt + 3 else { return }
            ownerBeforeProbe = sessions.retainedSourceCount; ownerProbeCount = 1
            do {
                let diagnostic: SettingsFileEditSessions.Lease<SettingsFileEditorSession>? = try sessions.resumeRetained()
                ownerProbeNil = diagnostic == nil
                if let diagnostic { diagnostic.release(); fail(.ownerProbe) }
            } catch { ownerProbeNil = false; fail(.ownerProbe) }
        }
        let current = state()
        if terminalAt == nil, terminalMatches(current), let actionAt, now < actionAt + 3 { terminalAt = now }
    }

    private var sheetIsPhysicallyDetached: Bool {
        // A vanished weak sheet is unknown, never proof of full detachment.
        guard let parent, let sheet else { return false }
        return parent.attachedSheet == nil && sheet.sheetParent == nil
    }

    func state() -> AppTestDriverRegistry.RawState {
        let adapter = session?.adapter
        let phase: AppTestDriverRegistry.Phase
        if !usingLeaf { phase = .idle }
        else if let adapter {
            switch adapter.phase { case .saved: phase = .saved; case .editing: phase = .editing
            case .saving: phase = .saving; case .failed: phase = .failed }
        } else { phase = .idle }
        let disk = try? Data(contentsOf: file)
        let attached = sheet != nil && parent?.attachedSheet === sheet && sheet?.sheetParent === parent
        return .init(phase: phase, revision: adapter?.controller.revision ?? 0,
            draftGeneration: adapter?.controller.draft.generation ?? 0,
            acknowledgedRevision: adapter?.controller.acknowledgedRevision,
            writeAttempts: validations, runtimeReadCount: runtimeReads, adoptionCount: adoptions,
            draftIsSeed: adapter?.draft == Self.seed, draftIsEdited: adapter?.draft == Self.edited,
            diskIsSeed: disk == Data(Self.seed.utf8), diskIsEdited: disk == Data(Self.edited.utf8),
            isWriterInFlight: adapter?.isWriterInFlight == true,
            isMounted: usingLeaf ? leafMounted : rootMounted,
            isVisible: parent?.isVisible == true && (!usingLeaf || sheet?.isVisible == true),
            isSheetAttached: attached, bindingIsPresented: readPresented?() == true,
            leafMounted: leafMounted, bindingFalseRequestCount: bindingFalseCount,
            onDismissCount: dismissCount, leafDisappearCount: disappearCount, nativeUnmountCount: unmountCount,
            ownerRetainedCount: sessions.retainedSourceCount,
            earlySavingAdmitted: earlySaving, earlyDismissalRequested: earlyDismissal,
            savedStatusSeen: savedStatusSeen, presentationActive: presentationActive,
            editorSessionClearedAfterDisappear: editorSessionClearedAfterDisappear,
            sheetIsPhysicallyDetached: sheetIsPhysicallyDetached)
    }
    private func terminalMatches(_ s: AppTestDriverRegistry.RawState) -> Bool {
        s.phase == .saved && s.revision == actionRevision && s.draftGeneration == actionGeneration
            && s.acknowledgedRevision == actionRevision && !s.isWriterInFlight
            && s.draftIsEdited && s.diskIsEdited && s.writeAttempts == 1 && s.runtimeReadCount == 3
            && s.adoptionCount == 1 && !s.presentationActive && s.editorSessionClearedAfterDisappear
            && s.sheetIsPhysicallyDetached && !s.isSheetAttached
            && !s.bindingIsPresented && s.bindingFalseRequestCount == 1 && s.onDismissCount == 1
            && s.leafDisappearCount == 1 && s.ownerRetainedCount == 0
            && s.earlySavingAdmitted && s.earlyDismissalRequested && s.savedStatusSeen
            && installedState?.session == nil && ownerProbeCount == 1 && ownerProbeNil == true && unexpected == 0
            && transportLedgerFacts().exact
    }

    private func registerLeaf() throws -> (AppTestDriverRegistry.Mount, AppTestDriverRegistry.RawIdentity, AppTestDriverRegistry.RawIdentity) {
        guard let installedState, let parent, let sheet, leafObservationScope == nil else { throw Failure.leafMount }
        captureSession(); usingLeaf = true
        let mounted = registry.registerRaw(owner: installedState, window: parent, sheet: sheet,
            snapshot: { [weak self] in self?.state() }, allowedActions: [.settingsDone],
            action: { [weak self] action in
                guard let self, action == .settingsDone else { throw Failure.donePress }
                try self.pressDone()
            })
        leafMount = mounted
        leafObservationScope = (ObjectIdentifier(installedState), mounted.generationID)
        return (mounted, .init(installedState), .init(sheet))
    }
    private func prepareNativeEditAndArm() throws -> (UInt64, UInt64) {
        guard NSApp.isRunning else { throw Failure.hostNotRunning }
        sheet?.contentView?.layoutSubtreeIfNeeded()
        let native = try nativeEditor()
        guard native.string == Self.seed, let input = native as? any NSTextInputClient,
              sheet?.makeFirstResponder(native) == true else { throw Failure.nativeInput }
        _ = try doneTarget()
        editAt = now
        input.insertText(Self.edited, replacementRange: NSRange(location: 0, length: Self.seed.utf16.count))
        guard native.string == Self.edited, session?.adapter.draft == Self.edited,
              session?.adapter.phase == .editing, session?.adapter.isWriterInFlight == false,
              let controller = session?.adapter.controller, controller.revision > 0,
              controller.draft.generation > 0 else { throw Failure.pendingEdit }
        actionRevision = controller.revision; actionGeneration = controller.draft.generation
        armedAt = now
        phaseObservation = controller.$phase.sink { [weak self, weak controller] emitted in
            guard let self, let controller, emitted == .saving, let editAt = self.editAt,
                  let armedAt = self.armedAt else { return }
            let at = self.now
            if controller.revision == self.actionRevision,
               controller.draft.generation == self.actionGeneration, controller.isWriterInFlight {
                // Diagnostic records the first same-revision emission even
                // when late. The original early predicate stays unchanged.
                if self.savingAt == nil {
                    self.savingAt = at; self.savingEventOrder = self.nextEvent()
                }
                if at >= armedAt, at < editAt + 0.4 { self.earlySaving = true }
            }
        }
        return (controller.revision, controller.draft.generation)
    }
    func exercise() async {
        guard let rootMount, let parent else { fail(.rootMount); return }
        let parentIdentity = AppTestDriverRegistry.RawIdentity(parent)
        stage = .open
        openResult = await registry.requestRaw(scope: rootMount, expectedOwner: .init(attachment!),
            expectedWindow: parentIdentity, expectedSheet: parentIdentity, requestID: "raw-open", action: .rawOpen,
            expectation: .opened, timeout: 5)
        guard openResult?.status == .completed else { fail(.open); return }
        do {
            // These wrappers contain only weak identities. No child NSWindow,
            // installed state, or native AX target survives across an await.
            let (mounted, ownerIdentity, sheetIdentity) = try registerLeaf()
            stage = .ready
            readyResult = await registry.requestRaw(scope: mounted, expectedOwner: ownerIdentity,
                expectedWindow: parentIdentity, expectedSheet: sheetIdentity,
                requestID: "raw-ready", expectation: .ready, timeout: 5)
            guard readyResult?.status == .completed else { fail(.ready); return }
            stage = .loadedCapture
            if let sheet { loadedCapture = capture(window: sheet, stage: .loaded) }
            stage = .nativeInput
            let (revision, generation) = try prepareNativeEditAndArm()
            stage = .done
            doneResult = await registry.requestRaw(scope: mounted, expectedOwner: ownerIdentity,
                expectedWindow: parentIdentity, expectedSheet: sheetIdentity, requestID: "raw-done", action: .settingsDone,
                expectation: .dismissed(exactRevision: revision, exactDraftGeneration: generation), timeout: 3)
            // The registry may resolve early. The terminal freeze retains the
            // absolute action deadline and never regrades later data as timely.
            if let actionAt {
                let remaining = actionAt + 3 - now
                if remaining > 0 { try? await Task.sleep(nanoseconds: UInt64(remaining * 1_000_000_000)) }
            }
            stage = .terminal
            if !earlySaving { fail(.earlySaving) }
            if !earlyDismissal { fail(.earlyDismissal) }
            if doneResult?.status != .completed || terminalAt == nil || !terminalMatches(state()) { fail(.terminal) }
        } catch let error as Failure { fail(error) }
        catch { fail(.nativeInput) }
    }

    private func nativeEditor() throws -> CodeEditTextView.TextView {
        guard let sheet, sheet.sheetParent === parent, let content = sheet.contentView else { throw Failure.nativeEditor }
        var pending = [content], matches: [CodeEditTextView.TextView] = [], visited = 0
        while !pending.isEmpty, visited < 4096 {
            let view = pending.removeFirst(); visited += 1
            if NSStringFromClass(type(of: view)).hasSuffix(".SourceEditorTextView"),
               view is any NSTextInputClient, let text = view as? CodeEditTextView.TextView { matches.append(text) }
            pending.append(contentsOf: view.subviews)
        }
        guard pending.isEmpty, matches.count == 1, let editor = matches.first, editor.window === sheet else { throw Failure.nativeEditor }
        return editor
    }

    private func doneTarget() throws -> NSObject {
        guard let sheet, sheet.sheetParent === parent, let root = sheet.contentView else { throw Failure.doneTarget }
        var pending: [NSObject] = [root], seen = Set<ObjectIdentifier>(), matches: [NSObject] = []
        func append(_ values: Any?) {
            guard let values = values as? NSArray else { return }
            pending.append(contentsOf: values.compactMap { $0 as? NSObject })
        }
        while !pending.isEmpty, seen.count < 4096 {
            let object = pending.removeFirst()
            guard seen.insert(ObjectIdentifier(object)).inserted else { continue }
            if let view = object as? NSView { pending.append(contentsOf: view.subviews) }
            // Existing qualified walk excludes TextLink children to avoid its
            // recursive accessibility graph; Done cannot have that role.
            if NSStringFromClass(type(of: object)).contains("NSAccessibilityTextLink") { continue }
            let role: NSAccessibility.Role?, names: [String], identifier: String?
            if let accessible = object as? any NSAccessibilityProtocol {
                role = accessible.accessibilityRole()
                names = [accessible.accessibilityLabel(), accessible.accessibilityTitle()].compactMap { $0 }
                identifier = accessible.accessibilityIdentifier()
                append(accessible.accessibilityChildren()); append(accessible.accessibilityContents())
                append(accessible.accessibilityChildrenInNavigationOrder())
            } else {
                let dynamic: AnyObject = object
                role = dynamic.accessibilityRole?()
                names = [dynamic.accessibilityLabel?(), dynamic.accessibilityTitle?()].compactMap { $0 }
                identifier = dynamic.accessibilityIdentifier?()
                append(dynamic.accessibilityChildren?()); append(dynamic.accessibilityContents?())
                append(dynamic.accessibilityChildrenInNavigationOrder?())
            }
            if role == .button, names.contains("Done"), identifier == "settings-file.done" { matches.append(object) }
        }
        guard pending.isEmpty, matches.count == 1, let target = matches.first else { throw Failure.doneTarget }
        let enabled: Bool?
        if let accessible = target as? any NSAccessibilityProtocol { enabled = accessible.isAccessibilityEnabled() }
        else { enabled = (target as AnyObject).isAccessibilityEnabled?() }
        guard enabled == true else { throw Failure.doneTarget }
        return target
    }
    private func pressDone() throws {
        guard donePressCount == 0, let editAt, let armedAt, now >= armedAt, now < editAt + 0.2,
              NSApp.isRunning else { throw Failure.donePress }
        let retained = try doneTarget()
        let fresh = try doneTarget()
        guard fresh === retained else { throw Failure.doneTarget }
        actionAt = now
        // Preserve the original sheet arm's strict dispatch budget. The fresh
        // target walks above cannot consume it and still send a late press.
        guard let actionAt, actionAt >= armedAt, actionAt < editAt + 0.2 else { throw Failure.donePress }
        appRunningAtAction = NSApp.isRunning; donePressCount += 1
        let advisory: Bool?
        if let accessible = fresh as? any NSAccessibilityProtocol { advisory = accessible.accessibilityPerformPress() }
        else { advisory = (fresh as AnyObject).accessibilityPerformPress?() }
        guard advisory != nil else { throw Failure.donePress }
        // False is advisory only. Never retry; emitted state and actual native
        // relationship/callback witnesses determine delivery and acceptance.
        scheduleRead()
    }

    // Same existing S1 primitive and content-free fact shape. Capture has
    // no opportunity to alter the native-edit/action deadline or its verdict.
    private func capture(window: NSWindow, stage: CaptureStage) -> CaptureFact {
        do {
            let directory = configuration.output.appendingPathComponent("raw-" + stage.rawValue, isDirectory: true)
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                                                    attributes: [.posixPermissions: 0o700])
            let value = try WindowSelfCapture.captureLatest(window: window, supportDirectory: directory)
            let fd = Darwin.open(value.url.path, O_RDONLY | O_NOFOLLOW | O_NONBLOCK)
            guard fd >= 0 else { throw Failure.capture }
            let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
            defer { try? handle.close() }
            var info = stat()
            guard fstat(fd, &info) == 0, info.st_mode & S_IFMT == S_IFREG,
                  info.st_uid == getuid(), info.st_mode & 0o777 == 0o600, info.st_nlink == 1,
                  info.st_size > 0, info.st_size <= 32 * 1024 * 1024,
                  let bytes = try handle.read(upToCount: 32 * 1024 * 1024 + 1),
                  bytes.count == Int(info.st_size), bytes.starts(with: [137, 80, 78, 71, 13, 10, 26, 10])
            else { throw Failure.capture }
            let native = value.source == .windowServer
            let complete = native && value.opaqueFraction.isFinite
                && value.opaqueFraction >= WindowSelfCapture.completenessFloor && value.opaqueFraction <= 1
            return .init(source: native ? .windowServer : .viewHierarchy,
                opaqueFraction: value.opaqueFraction.isFinite ? value.opaqueFraction : nil,
                imageSHA256: SHA256.hash(data: bytes).map { String(format: "%02x", $0) }.joined(),
                reason: complete ? nil : .incomplete)
        } catch {
            return .init(source: .unavailable, opaqueFraction: nil, imageSHA256: nil, reason: .captureFailed)
        }
    }

    private func nextEvent() -> UInt64 { eventSequence &+= 1; return eventSequence }
    private var savingDetachOrder: SavingDetachOrder {
        guard let savingEventOrder, let disappearEnteredOrder, let disappearCompletedOrder else { return .incomplete }
        if savingEventOrder < disappearEnteredOrder { return .beforeDetach }
        if savingEventOrder < disappearCompletedOrder { return .duringDetach }
        return .afterDetach
    }
    // The actual fake executable appends these fixed categories only after
    // exact argv/stdin/file comparisons. Read after awaited process completion;
    // counters in the transport wrapper alone never certify delivery.
    private func transportLedgerFacts() -> (exact: Bool, count: Int?) {
        let fd = Darwin.open(transportLedger.path, O_RDONLY | O_NOFOLLOW | O_NONBLOCK)
        guard fd >= 0 else { return (false, nil) }
        let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
        defer { try? handle.close() }
        var info = stat()
        guard fstat(fd, &info) == 0, info.st_mode & S_IFMT == S_IFREG,
              info.st_uid == getuid(), info.st_mode & 0o777 == 0o600, info.st_nlink == 1,
              info.st_size >= 0, info.st_size <= 4096,
              let bytes = try? handle.read(upToCount: 4097), bytes.count == Int(info.st_size) else { return (false, nil) }
        let expected = Data("seed-json\nseed-json\nedited-validate\nedited-json\n".utf8)
        return (bytes == expected, bytes.split(separator: 10).count)
    }

    private func fail(_ error: Failure) { if primaryFailure == nil { primaryFailure = error } }
    private func cleanup() async -> (Bool, Bool) {
        finishing = true
        deferredRead?.cancel(); deferredRead = nil
        phaseObservation?.cancel(); phaseObservation = nil
        adapterObservation?.cancel(); adapterObservation = nil
        stateObservation?.cancel(); stateObservation = nil
        lifecycleObservations.removeAll()
        if let leafMount { registry.unregister(leafMount) }
        if let rootMount { registry.unregister(rootMount) }
        // Cleanup cannot alter frozen acceptance, and never directly flushes or
        // detaches the editor state. Actual window lifecycle performs teardown.
        if let parent, let attached = parent.attachedSheet { parent.endSheet(attached); attached.orderOut(nil); attached.close() }
        parent?.contentView = nil; parent?.orderOut(nil); parent?.close()
        if session?.adapter.isWriterInFlight == true {
            // One finite writer join window, separate from action acceptance.
            try? await Task.sleep(nanoseconds: 2_000_000_000)
        }
        let joined = session?.adapter.isWriterInFlight != true
        let closed = parent?.isVisible != true && sheet?.isVisible != true
        if joined && closed && preferences.restoreHookAfterCleanup() {
            _ = preferences.removeOwnedDomainAfterCleanup(writersJoined: joined, windowsClosed: closed)
        }
        return (joined, closed)
    }
    private func finish() async -> Receipt {
        let frozen = state()
        let released = installedState?.session == nil
        let phaseAtVerdict = stage
        let ledger = transportLedgerFacts()
        let timelySucceeded = primaryFailure == nil && terminalAt != nil && terminalMatches(frozen) && released
        // Timely acceptance and its state are frozen before this capture. Only
        // our actual still-visible leaf may be captured; otherwise our parent.
        let verdictCapture: CaptureFact
        let verdictTarget: CaptureTarget
        if let sheet, sheet.isVisible {
            verdictTarget = .sheet; verdictCapture = capture(window: sheet, stage: .verdict)
        } else if let parent {
            verdictTarget = .parent; verdictCapture = capture(window: parent, stage: .verdict)
        } else {
            verdictTarget = .unavailable; verdictCapture = .omitted
        }
        let capturesQualified = loadedCapture.qualified && verdictCapture.qualified
        if !capturesQualified { fail(.capture) }
        let failure = primaryFailure
        var receipt = Receipt(schemaVersion: 1, scenario: "raw-settings-done-v1", registryMarker: AppTestDriver.registryMarker,
            succeeded: timelySucceeded && capturesQualified, failure: failure,
            phaseAtVerdict: phaseAtVerdict, loadedCapture: loadedCapture,
            verdictCapture: verdictCapture, verdictCaptureTarget: verdictTarget, captureQualified: capturesQualified,
            applicationRunningAtAction: appRunningAtAction, openUsesLocalControllerSeam: true,
            donePressCount: donePressCount, actionRevision: actionRevision, actionDraftGeneration: actionGeneration,
            actionSecondsSinceEdit: actionAt.flatMap { at in editAt.map { at - $0 } },
            savingSecondsSinceEdit: savingAt.flatMap { at in editAt.map { at - $0 } },
            leafDisappearEnteredSecondsSinceEdit: disappearEnteredAt.flatMap { at in editAt.map { at - $0 } },
            leafDisappearCompletedSecondsSinceEdit: disappearCompletedAt.flatMap { at in editAt.map { at - $0 } },
            savingEventOrder: savingEventOrder, leafDisappearEnteredEventOrder: disappearEnteredOrder,
            leafDisappearCompletedEventOrder: disappearCompletedOrder, savingDetachOrder: savingDetachOrder,
            didEndSheetNotificationCount: didEndSheetCount,
            transportLedgerExact: ledger.exact, transportLedgerEntryCount: ledger.count,
            dismissalSecondsSinceEdit: dismissalAt.flatMap { at in editAt.map { at - $0 } },
            terminalSecondsSinceAction: terminalAt.flatMap { at in actionAt.map { at - $0 } },
            ownerRetainedBeforeProbe: ownerBeforeProbe, ownerProbeAttempts: ownerProbeCount,
            ownerProbeReturnedNil: ownerProbeNil, openResult: openResult, readyResult: readyResult,
            doneResult: doneResult, frozenBeforeCleanup: frozen, stateSessionReleasedBeforeCleanup: released,
            unexpectedCommands: unexpected,
            preferences: PreferencesReceipt(backend: "owned_named_suite", suiteName: preferences.suiteName,
                initialDomainAbsent: preferences.initialDomainAbsent, initialNameObserved: preferenceInitialObserved,
                adoptedNameObserved: preferences.defaults.string(forKey: AgentIdentityPrefs.key) == "First",
                hookUsedSameStore: preferenceHookUsedSameStore,
                rootEnvironmentStoreSupplied: preferenceRootStoreSupplied,
                adopterUsedSameStore: preferenceAdopterUsedSameStore,
                hookRestored: false, cleanupRequested: false, logicalDomainEmptyAfterCleanup: false),
            cleanupWriterJoined: false, cleanupWindowsClosed: false)
        // Every acceptance and diagnostic field above is frozen before any
        // cleanup callbacks. Only these separate cleanup facts are filled later.
        let cleanup = await cleanup()
        receipt.cleanupWriterJoined = cleanup.0; receipt.cleanupWindowsClosed = cleanup.1
        receipt.preferences.hookRestored = preferences.hookRestored
        receipt.preferences.cleanupRequested = preferences.cleanupRequested
        receipt.preferences.logicalDomainEmptyAfterCleanup = preferences.logicalDomainEmptyAfterCleanup
        return receipt
    }
    private static func write(_ receipt: Receipt, output: URL) throws {
        let encoder = JSONEncoder(); encoder.outputFormatting = [.sortedKeys]
        let bytes = try encoder.encode(receipt)
        guard bytes.count < 65536 else { throw Failure.receipt }
        let fd = Darwin.open(output.appendingPathComponent("receipt.json").path, O_CREAT | O_EXCL | O_NOFOLLOW | O_WRONLY, 0o600)
        guard fd >= 0 else { throw Failure.receipt }
        let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
        try handle.write(contentsOf: bytes); try handle.close()
    }
    static func run(configuration: AppTestDriverConfiguration) -> Int32 {
        let scenario: RawSettingsAppTestDriverScenario
        do { scenario = try .init(configuration: configuration) }
        catch {
            FileHandle.standardError.write(Data("commandem: raw Settings driver fixture refused\n".utf8)); return 78
        }
        let app = NSApplication.shared
        app.setActivationPolicy(.accessory)
        var status: Int32 = 1, execution: Task<Void, Never>?, mountDeadline: Task<Void, Never>?
        func finish() async {
            guard !scenario.finishing else { return }
            // Claim finish before the first await; competing mount/action
            // completion paths cannot produce a second freeze or cleanup.
            scenario.finishing = true
            mountDeadline?.cancel()
            let receipt = await scenario.finish()
            let preferenceBoundary = receipt.preferences.initialDomainAbsent && receipt.preferences.initialNameObserved
                && receipt.preferences.adoptedNameObserved && receipt.preferences.hookUsedSameStore
                && receipt.preferences.rootEnvironmentStoreSupplied && receipt.preferences.adopterUsedSameStore
                && receipt.preferences.hookRestored && receipt.preferences.cleanupRequested
                && receipt.preferences.logicalDomainEmptyAfterCleanup
            status = receipt.succeeded && receipt.cleanupWriterJoined && receipt.cleanupWindowsClosed && preferenceBoundary ? 0 : 1
            do { try write(receipt, output: configuration.output) }
            catch { status = 1; FileHandle.standardError.write(Data("commandem: raw Settings driver receipt unavailable\n".utf8)) }
            app.stop(nil)
            if let event = NSEvent.otherEvent(with: .applicationDefined, location: .zero, modifierFlags: [],
                timestamp: 0, windowNumber: 0, context: nil, subtype: 0, data1: 0, data2: 0) { app.postEvent(event, atStart: false) }
        }
        mountDeadline = Task { @MainActor in
            do { try await Task.sleep(nanoseconds: 5_000_000_000) } catch { return }
            guard !Task.isCancelled else { return }
            scenario.fail(.rootMount); await finish()
        }
        scenario.openRoot {
            mountDeadline?.cancel()
            execution = Task { @MainActor in await scenario.exercise(); await finish() }
        }
        withExtendedLifetime(scenario) { app.run() }
        execution?.cancel(); mountDeadline?.cancel()
        return status
    }
}
#endif
