import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Mission 667 criteria are written first in
/// docs/design-667-tab-selection-refusal.md. These controls call the actual
/// detail-strip handlers and mount production ComposerFields; they do not
/// reproduce a flush-then-store algorithm inside the test.
@MainActor
final class ChatTabSelectionRefusalTests: XCTestCase {
    // Add inside ChatTabSelectionRefusalTests: DetailFixture already starts
    // with native tabs [0, 1, 2], selected 1, and allocates ONLY tab 1's chat.
    // This calls the EXISTING production-handler seam, without mounting the
    // full detail view or launching any provider process.
    func testSelectingRetiredRootRefusesBeforeAllocatingAChat() throws {
        let fixture = DetailFixture()
        let destination = fixture.pane + "\u{1}secondary"
        defer {
            // The RED may expose an allocated (never-started) root object.
            // Stop that exact object; never start a real provider as cleanup.
            fixture.registry.existingChat(project: fixture.pane, key: fixture.pane)?.stop()
            fixture.cleanup()
            for id in ChatTabStore.state(for: destination).ids {
                fixture.registry.closeChatTab(namespace:
                    ChatTabStore.resolvedNamespace(forLocalID: id, inPane: destination))
            }
            for key in UserDefaults.standard.dictionaryRepresentation().keys
                where ChatTabStore.key(key, belongsTo: destination) {
                UserDefaults.standard.removeObject(forKey: key)
            }
        }
        XCTAssertNil(fixture.registry.existingChat(project: fixture.pane, key: fixture.pane),
                     "fixture admission: root chat must not already exist")
        XCTAssertTrue(ChatTabStore.moveRoot(from: fixture.pane, to: destination, before: nil))
        let before = ChatTabStore.state(for: fixture.pane)
        XCTAssertFalse(before.ids.contains(0))
        XCTAssertEqual(before.selected, fixture.sourceID)
        let sourceChat = fixture.registry.existingChat(project: fixture.pane,
            key: fixture.sourceNamespace)
        XCTAssertTrue(sourceChat === fixture.sourceChat)

        fixture.detail.chatTabSelectionFixtureActions.select(0)

        XCTAssertEqual(ChatTabStore.state(for: fixture.pane), before,
                       "retired identity is not a selectable display tab")
        XCTAssertNil(fixture.registry.existingChat(project: fixture.pane, key: fixture.pane),
                     "refusal must precede prepareChatTab's registry allocation")
        XCTAssertTrue(fixture.registry.existingChat(project: fixture.pane,
            key: fixture.sourceNamespace) === sourceChat,
            "the currently selected conversation stays the same object")
    }

    private enum Route: String {
        case select, add
    }

    private enum Refusal: String {
        case divergent, unavailable, unsafeScope
    }

    @MainActor
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: .init(x: -10000, y: -10000), size: frameRect.size)
        }
    }

    @MainActor
    private final class DraftProbe {
        var draft = "Retained draft before native typing"
        var saved = "Retained draft before native typing"
        var writes = 0
        var persists = 0

        var binding: Binding<String> {
            Binding(get: { self.draft }, set: { self.draft = $0; self.writes += 1 })
        }

        func persist() {
            saved = draft
            persists += 1
        }
    }

    @MainActor
    private final class MountedField {
        let probe: DraftProbe
        let host: NSHostingView<ComposerField>
        let window: OffscreenWindow
        private(set) var editor: ComposerTextView?

        init(namespace: String, hasPersistence: Bool = true) {
            _ = NSApplication.shared
            let probe = DraftProbe()
            self.probe = probe
            host = NSHostingView(rootView: ComposerField(
                text: probe.binding, placeholder: "Selection fixture draft", isEnabled: true,
                onSend: {}, flushKey: namespace, allowsMirroredTransfer: true,
                onFlushPersist: hasPersistence ? { probe.persist() } : nil))
            host.frame = NSRect(x: 0, y: 0, width: 500, height: 120)
            window = OffscreenWindow(
                contentRect: NSRect(x: -10000, y: -10000, width: 500, height: 120),
                styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.animationBehavior = .none
            window.contentView = host
            window.setIsVisible(true)
        }

        func mount() async throws {
            for _ in 0..<30 {
                host.layoutSubtreeIfNeeded()
                if let editor = ChatTabSelectionRefusalTests.findEditor(in: host) {
                    self.editor = editor
                    XCTAssertEqual(window.frame.origin, NSPoint(x: -10000, y: -10000))
                    XCTAssertTrue(window.isVisible)
                    return
                }
                try await Task.sleep(for: .milliseconds(10))
            }
            throw NSError(domain: "ChatTabSelectionRefusalFixture", code: 1,
                userInfo: [NSLocalizedDescriptionKey: "Production native composer did not mount"])
        }

        func type(_ text: String) throws {
            let editor = try XCTUnwrap(editor)
            editor.insertText(text, replacementRange: NSRange(location: 0, length: editor.string.utf16.count))
        }

        func rekey(to namespace: String, probe current: DraftProbe) async throws {
            let editor = try XCTUnwrap(editor)
            let coordinator = try XCTUnwrap(editor.delegate as? ComposerField.Coordinator)
            host.rootView = ComposerField(
                text: current.binding, placeholder: "Selection fixture draft", isEnabled: true,
                onSend: {}, flushKey: namespace, allowsMirroredTransfer: true,
                onFlushPersist: { current.persist() })
            for _ in 0..<30 {
                host.layoutSubtreeIfNeeded()
                if coordinator.registeredKey == namespace { break }
                try await Task.sleep(for: .milliseconds(10))
            }
            XCTAssertTrue(ChatTabSelectionRefusalTests.findEditor(in: host) === editor,
                          "unsafe-scope treatment must reuse the actual native editor")
            XCTAssertEqual(coordinator.registeredKey, namespace)
            XCTAssertFalse(coordinator.mirrorScopeIsCoherent)
            XCTAssertTrue(coordinator.hasPendingNativeSync,
                          "rekey must precede delivery of the old native debounce")
        }

        func detach() {
            // After all verdict assertions, drain only this fixture's queued
            // native work into its original binding before releasing the host.
            if let editor, let coordinator = editor.delegate as? ComposerField.Coordinator {
                coordinator.flush(editor)
                if let namespace = coordinator.registeredKey,
                   let token = coordinator.registrationToken {
                    ComposerFlushRegistry.unregister(namespace: namespace, token: token)
                }
            }
            window.orderOut(nil)
            window.contentView = nil
            window.close()
        }
    }

    @MainActor
    private final class DetailFixture {
        let pane: String
        let registry: ChatRegistry
        let state: ProjectViewState
        let detail: ProjectDetailView
        let model: CommandemModel
        let sourceID = 1
        let destinationID = 2
        let sourceChat: CommandemChat
        let sourceNamespace: String

        init() {
            let pane = "selection-refusal-fixture-" + UUID().uuidString
            self.pane = pane
            let registry = ChatRegistry.shared
            self.registry = registry
            ChatTabStore.addTab(to: pane)
            ChatTabStore.addTab(to: pane)
            ChatTabStore.select(1, in: pane)
            let sourceNamespace = ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: pane)
            self.sourceNamespace = sourceNamespace
            let state = ProjectViewState(project: pane)
            self.state = state
            let sourceChat = registry.chat(project: pane, key: sourceNamespace)
            self.sourceChat = sourceChat
            let project = CommandemProject(name: pane, workingDir: "", isPeriodic: true,
                checkOK: true, checkResults: nil, error: nil, runningPID: nil,
                lastCompletion: nil, git: nil, gh: nil, agent: nil, claude: nil,
                vscodeOpen: nil, tags: nil, group: nil, bucket: "quiet", suggest: nil, links: nil)
            // Construction installs the notification presentation callback;
            // no stream, poll, projects assignment or detail body is started.
            let model = CommandemModel()
            self.model = model
            detail = ProjectDetailView(project: project, model: model,
                chat: sourceChat, state: state, chatRegistry: registry,
                previewLocalCommentCount: 0)
        }

        func target(for route: Route, before: ChatTabState) -> Int {
            route == .select ? destinationID : before.next
        }

        func deliver(_ route: Route) {
            print("selection-refusal-fixture: delivered actual ProjectDetailView route=\(route.rawValue)")
            let actions = detail.chatTabSelectionFixtureActions
            switch route {
            case .select: actions.select(destinationID)
            case .add: actions.add()
            }
        }

        func cleanup() {
            let ids = Set(ChatTabStore.state(for: pane).ids + [sourceID, destinationID, 3, 4])
            for id in ids where id != 0 {
                registry.closeChatTab(namespace: ChatRegistry.chatTabKey(paneKey: pane, tab: id))
            }
            for key in UserDefaults.standard.dictionaryRepresentation().keys
                where ChatTabStore.key(key, belongsTo: pane) {
                UserDefaults.standard.removeObject(forKey: key)
            }
        }
    }

    private var priorTabs: Any?
    private var defaultsPrepared = false

    override func setUpWithError() throws {
        try super.setUpWithError()
        // Refuse an app-hosted or unknown process before ANY standard-defaults
        // mutation. Standard writes use the main application's identifier,
        // falling back to its process name when it has no bundle identifier.
        let process = ProcessInfo.processInfo
        let runner = URL(fileURLWithPath: process.arguments[0]).lastPathComponent
        let domain = Bundle.main.bundleIdentifier ?? process.processName
        let testBundle = Bundle(for: Self.self)
        let testDomains: Set<String> = ["com.apple.dt.xctest.tool", "xctest",
            "menubar.CommandemMenuBarTests", "CommandemMenuBarTests", "CommandemMenuBarPackageTests"]
        let testRunners: Set<String> = ["xctest", "CommandemMenuBarTests", "CommandemMenuBarPackageTests"]
        guard testDomains.contains(domain), testRunners.contains(runner),
              testBundle.bundleURL.pathExtension == "xctest" else {
            throw NSError(domain: "ChatTabSelectionRefusalFixture", code: 2,
                userInfo: [NSLocalizedDescriptionKey: "Unknown XCTest preference domain; no fixture state was changed"])
        }
        print("selection-refusal-fixture: preferences domain=\(domain) runner=\(runner)")
        priorTabs = UserDefaults.standard.object(forKey: ChatTabStore.defaultsKey)
        defaultsPrepared = true
        ChatTabStore.resetForTesting()
        ComposerFlushRegistry.resetForTesting()
    }

    override func tearDown() {
        guard defaultsPrepared else { super.tearDown(); return }
        ComposerFlushRegistry.resetForTesting()
        ChatTabStore.resetForTesting()
        if let priorTabs { UserDefaults.standard.set(priorTabs, forKey: ChatTabStore.defaultsKey) }
        XCTAssertEqual(UserDefaults.standard.object(forKey: ChatTabStore.defaultsKey) as? NSObject,
                       priorTabs as? NSObject,
                       "restore the test process's prior effective tab preference value")
        ChatTabStore.reloadForTesting()
        priorTabs = nil
        defaultsPrepared = false
        super.tearDown()
    }

    private static func findEditor(in view: NSView) -> ComposerTextView? {
        if let editor = view as? ComposerTextView { return editor }
        for child in view.subviews {
            if let editor = findEditor(in: child) { return editor }
        }
        return nil
    }

    private func assertContinued(_ fixture: DetailFixture, route: Route,
                                 before: ChatTabState, file: StaticString = #filePath,
                                 line: UInt = #line) throws {
        let target = fixture.target(for: route, before: before)
        let after = ChatTabStore.state(for: fixture.pane)
        XCTAssertEqual(after.selected, target, file: file, line: line)
        XCTAssertEqual(after.ids, route == .select ? before.ids : before.ids + [target], file: file, line: line)
        XCTAssertEqual(after.next, before.next + (route == .add ? 1 : 0), file: file, line: line)
        let namespace = ChatTabStore.resolvedNamespace(forLocalID: target, inPane: fixture.pane)
        XCTAssertNotNil(fixture.registry.existingViewState(key: namespace), file: file, line: line)
        let admitted = try XCTUnwrap(fixture.registry.existingChat(project: fixture.pane, key: namespace),
                                    file: file, line: line)
        XCTAssertEqual(admitted.registryPreferenceKey, namespace, file: file, line: line)
        XCTAssertFalse(admitted.isRunning, "preparation admits a chat without starting a provider", file: file, line: line)
        XCTAssertTrue(fixture.registry.existingChat(project: fixture.pane, key: fixture.sourceNamespace)
                      === fixture.sourceChat, file: file, line: line)
    }

    private func verifyMatching(_ route: Route) async throws {
        let fixture = DetailFixture()
        defer { fixture.cleanup() }
        let first = MountedField(namespace: fixture.sourceNamespace)
        let second = MountedField(namespace: fixture.sourceNamespace)
        defer { first.detach(); second.detach() }
        try await first.mount()
        try await second.mount()
        XCTAssertFalse(first.window === second.window)
        let live = "Matching ordinary native draft\ncafé 🧭"
        try first.type(live)
        try second.type(live)
        for field in [first, second] {
            XCTAssertNotEqual(field.probe.draft, live, "fresh typing must precede the binding debounce")
            let coordinator = try XCTUnwrap(field.editor?.delegate as? ComposerField.Coordinator)
            XCTAssertTrue(coordinator.hasPendingNativeSync)
            XCTAssertTrue(coordinator.mirrorScopeIsCoherent)
            XCTAssertEqual(coordinator.registeredKey, fixture.sourceNamespace)
        }
        let before = ChatTabStore.state(for: fixture.pane)
        let targetNS = ChatRegistry.chatTabKey(paneKey: fixture.pane, tab: fixture.target(for: route, before: before))
        XCTAssertNil(fixture.registry.existingChat(project: fixture.pane, key: targetNS))
        fixture.deliver(route)
        XCTAssertNil(fixture.model.toast, "a route that actually continues must not flash a refusal")
        try assertContinued(fixture, route: route, before: before)
        for field in [first, second] {
            XCTAssertEqual(field.editor?.string, live)
            XCTAssertEqual(field.probe.draft, live)
            XCTAssertEqual(field.probe.saved, live)
            XCTAssertEqual(field.probe.writes, 1)
            XCTAssertEqual(field.probe.persists, 1)
        }
    }

    private func verifyRefusal(_ route: Route, condition: Refusal) async throws {
        let fixture = DetailFixture()
        defer { fixture.cleanup() }
        let oldNamespace = fixture.sourceNamespace + "-old-scope"
        let first = MountedField(namespace: condition == .unsafeScope ? oldNamespace : fixture.sourceNamespace)
        let second = MountedField(namespace: fixture.sourceNamespace,
                                  hasPersistence: condition != .unavailable)
        defer { first.detach(); second.detach() }
        try await first.mount()
        try await second.mount()
        let firstLive = "Unsent native draft in first window"
        let secondLive = condition == .divergent ? "Different unsent native draft in second window" : firstLive
        try first.type(firstLive)
        try second.type(secondLive)
        let currentFirst = condition == .unsafeScope ? DraftProbe() : first.probe
        if condition == .unsafeScope {
            currentFirst.draft = "Retained arriving scope draft"
            currentFirst.saved = currentFirst.draft
            try await first.rekey(to: fixture.sourceNamespace, probe: currentFirst)
        }
        let firstCoordinator = try XCTUnwrap(first.editor?.delegate as? ComposerField.Coordinator)
        let secondCoordinator = try XCTUnwrap(second.editor?.delegate as? ComposerField.Coordinator)
        XCTAssertEqual(firstCoordinator.registeredKey, fixture.sourceNamespace)
        XCTAssertEqual(secondCoordinator.registeredKey, fixture.sourceNamespace)
        XCTAssertTrue(firstCoordinator.hasPendingNativeSync)
        XCTAssertTrue(secondCoordinator.hasPendingNativeSync)
        switch condition {
        case .divergent:
            XCTAssertFalse(firstLive.utf8.elementsEqual(secondLive.utf8))
        case .unavailable:
            XCTAssertNil(secondCoordinator.onFlushPersist, "missing snapshot must reach production coordinator")
            XCTAssertTrue(secondCoordinator.allowsMirroredTransfer)
        case .unsafeScope:
            XCTAssertFalse(firstCoordinator.mirrorScopeIsCoherent)
            XCTAssertTrue(secondCoordinator.mirrorScopeIsCoherent)
            XCTAssertEqual(first.editor?.string, second.editor?.string,
                           "equal native text cannot repair an unsafe namespace boundary")
        }
        let before = ChatTabStore.state(for: fixture.pane)
        let rawBefore = UserDefaults.standard.string(forKey: ChatTabStore.defaultsKey)
        let targetNS = ChatRegistry.chatTabKey(paneKey: fixture.pane, tab: fixture.target(for: route, before: before))
        XCTAssertNil(fixture.registry.existingChat(project: fixture.pane, key: targetNS))
        XCTAssertNil(fixture.registry.existingViewState(key: targetNS))
        let sourceAgent = fixture.sourceChat.registryAgent
        let sourceSession = fixture.sourceChat.sessionID
        let probes = [currentFirst, second.probe, first.probe]
        let draftsBefore = probes.map(\.draft)
        let savedBefore = probes.map(\.saved)
        print("selection-refusal-fixture: treatment=\(condition.rawValue) nativeEditors=2 pendingDebounces=2")
        XCTAssertNil(fixture.model.toast, "no flash before the refused route is actually delivered")
        fixture.deliver(route)

        XCTAssertEqual(fixture.model.toast,
                       route == .select ? "Preserve conflicting editor drafts before switching tabs."
                                        : "Preserve conflicting editor drafts before opening a new tab.",
                       "a refused tab \(route.rawValue) must say why, not silently do nothing")
        XCTAssertEqual(ChatTabStore.state(for: fixture.pane), before,
                       "refusal must precede selection and allocation")
        XCTAssertEqual(ChatTabStore.state(for: fixture.pane).selected, fixture.sourceID)
        XCTAssertEqual(ChatTabStore.state(for: fixture.pane).next, before.next)
        XCTAssertEqual(UserDefaults.standard.string(forKey: ChatTabStore.defaultsKey), rawBefore)
        XCTAssertNil(fixture.registry.existingChat(project: fixture.pane, key: targetNS),
                     "refusal must precede destination chat admission")
        XCTAssertNil(fixture.registry.existingViewState(key: targetNS),
                     "refusal must precede destination view-state admission")
        XCTAssertEqual(first.editor?.string, firstLive)
        XCTAssertEqual(second.editor?.string, secondLive)
        XCTAssertEqual(probes.map(\.draft), draftsBefore)
        XCTAssertEqual(probes.map(\.saved), savedBefore)
        for probe in probes {
            XCTAssertEqual(probe.writes, 0)
            XCTAssertEqual(probe.persists, 0)
        }
        XCTAssertTrue(fixture.registry.existingChat(project: fixture.pane, key: fixture.sourceNamespace)
                      === fixture.sourceChat)
        XCTAssertEqual(fixture.sourceChat.registryAgent, sourceAgent)
        XCTAssertEqual(fixture.sourceChat.sessionID, sourceSession)
        XCTAssertEqual(fixture.sourceChat.registryPreferenceKey, fixture.sourceNamespace)
        XCTAssertFalse(fixture.sourceChat.isRunning)
    }

    private func verifyNoMountedEditor(_ route: Route) throws {
        let fixture = DetailFixture()
        defer { fixture.cleanup() }
        XCTAssertFalse(ComposerFlushRegistry.isRegistered(fixture.sourceNamespace))
        let before = ChatTabStore.state(for: fixture.pane)
        fixture.deliver(route)
        try assertContinued(fixture, route: route, before: before)
    }

    private func verifyFileDeparture(_ route: Route) throws {
        let fixture = DetailFixture()
        defer { fixture.cleanup() }
        let fileState = ChatTabStore.openFile(project: fixture.pane, path: "fixture.txt", in: fixture.pane)
        let fileID = fileState.selected
        XCTAssertNotNil(fileState.fileTab(fileID))
        var preflights = 0
        var flushes = 0
        let fileNamespace = ChatTabStore.resolvedNamespace(forLocalID: fileID, inPane: fixture.pane)
        let token = ComposerFlushRegistry.register(namespace: fileNamespace,
            canFlush: { preflights += 1; return false }, flush: { flushes += 1 })
        defer { ComposerFlushRegistry.unregister(namespace: fileNamespace, token: token) }
        fixture.deliver(route)
        try assertContinued(fixture, route: route, before: fileState)
        XCTAssertNotNil(ChatTabStore.state(for: fixture.pane).fileTab(fileID))
        XCTAssertEqual(preflights, 0, "file departure has no composer preflight")
        XCTAssertEqual(flushes, 0)
    }

    func testMatchingEditorsCalibrateActualSelectRoute() async throws { try await verifyMatching(.select) }
    func testMatchingEditorsCalibrateActualAddRoute() async throws { try await verifyMatching(.add) }
    func testDivergentEditorsRefuseSelectBeforeAdmission() async throws { try await verifyRefusal(.select, condition: .divergent) }
    func testDivergentEditorsRefuseAddBeforeAllocation() async throws { try await verifyRefusal(.add, condition: .divergent) }
    func testUnavailableSnapshotRefusesSelectBeforeAdmission() async throws { try await verifyRefusal(.select, condition: .unavailable) }
    func testUnavailableSnapshotRefusesAddBeforeAllocation() async throws { try await verifyRefusal(.add, condition: .unavailable) }
    func testUnsafeScopeRefusesSelectBeforeAdmission() async throws { try await verifyRefusal(.select, condition: .unsafeScope) }
    func testUnsafeScopeRefusesAddBeforeAllocation() async throws { try await verifyRefusal(.add, condition: .unsafeScope) }
    func testNoMountedEditorContinuesSelect() throws { try verifyNoMountedEditor(.select) }
    func testNoMountedEditorContinuesAdd() throws { try verifyNoMountedEditor(.add) }
    func testFileDepartureContinuesSelectWithoutComposerPreflight() throws { try verifyFileDeparture(.select) }
    func testFileDepartureContinuesAddWithoutComposerPreflight() throws { try verifyFileDeparture(.add) }
}
