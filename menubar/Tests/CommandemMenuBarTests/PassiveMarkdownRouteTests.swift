import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// These two controls compile against the unchanged pre-treatment app. They
/// mount its actual selected-file branch, rather than a new helper or pane.
/// The missing-project control must reach foreign sentinel text on that app;
/// absence of every terminal observation is an INVALID fixture, not RED.
@MainActor
final class PassiveMarkdownRouteTests: PassiveMarkdownRouteFixture {
    func testFixtureCloseUnregistersOwnedChatAndPreservesUnrelatedChat() throws {
        let registry = ChatRegistry.shared
        let unrelatedProject = "markdown-cleanup-unrelated-" + UUID().uuidString
        let unrelatedKey = ChatRegistry.chatTabKey(paneKey: unrelatedProject, tab: 1)
        let unrelated = registry.chat(project: unrelatedProject, key: unrelatedKey, agent: "codex")
        defer { registry.closeChatTab(namespace: unrelatedKey) }
        let mounted = try mount(retainedProjectPresent: true)
        let owned = try XCTUnwrap(registry.existingChat(project: mounted.visibleProject,
                                                       key: mounted.paneKey, agent: "claude"))
        XCTAssertTrue(registry.allChats().contains { $0.chat === owned })
        XCTAssertTrue(registry.existingChat(project: unrelatedProject, key: unrelatedKey, agent: "codex") === unrelated)

        closeOwnedWindowsAndChats()

        XCTAssertFalse(registry.allChats().contains { $0.chat === owned },
                       "closing a fixture must release its exact registry controller, not only stop it")
        XCTAssertTrue(registry.existingChat(project: unrelatedProject, key: unrelatedKey, agent: "codex") === unrelated,
                      "fixture teardown must never reset unrelated registry state")
    }

    func testMissingRetainedProjectRefusesVisibleProjectsSamePath() throws {
        let mounted = try mount(retainedProjectPresent: false)
        let delivered = witness(in: mounted.window) { observation in
            observation.text.contains(mounted.foreignSentinel)
                || observation.identifiers.contains("markdown.unavailable")
        }
        XCTAssertTrue(delivered, "ROUTE_INSTRUMENT_INVALID: neither the unsafe baseline bytes nor the refusal surface was observed")
        guard delivered else { return }
        let observation = observe(mounted.window)
        XCTAssertFalse(observation.text.contains(mounted.foreignSentinel),
                       "ROUTE_FOREIGN_BYTES: missing retained project must not borrow the visible project's root")
        XCTAssertTrue(observation.identifiers.contains("markdown.unavailable"),
                      "ROUTE_REFUSAL_MISSING: retained project disappearance requires an explicit unavailable surface")
    }

    func testPresentRetainedProjectRendersItsOwnSamePathDocument() throws {
        let mounted = try mount(retainedProjectPresent: true)
        let delivered = witness(in: mounted.window) { $0.text.contains(mounted.retainedSentinel) }
        XCTAssertTrue(delivered, "ROUTE_HEALTHY_DELIVERY_MISSING: actual selected file tab did not render the retained project's fixture")
        guard delivered else { return }
        let observation = observe(mounted.window)
        XCTAssertFalse(observation.text.contains(mounted.foreignSentinel))
        XCTAssertFalse(observation.identifiers.contains("markdown.unavailable"))
        XCTAssertEqual(ChatTabStore.state(for: mounted.paneKey).fileTab(mounted.fileID)?.project,
                       mounted.retainedProject)
    }
}

/// Candidate-only assertions use native types and string identifiers, so this
/// whole file remains baseline-compilable. Do not include this class in the
/// two-control baseline verdict: the baseline intentionally has no passive doc.
@MainActor
final class PassiveMarkdownCandidateRouteTests: PassiveMarkdownRouteFixture {
    func testNormalFileTabMountsReadOnlyNativeDocumentAndLocalFindControl() throws {
        let mounted = try mount(retainedProjectPresent: true)
        let delivered = witness(in: mounted.window) { $0.text.contains(mounted.retainedSentinel) }
        XCTAssertTrue(delivered, "ROUTE_HEALTHY_DELIVERY_MISSING")
        guard delivered else { return }
        let observation = observe(mounted.window)
        let documents = observation.textViews.filter { $0.accessibilityIdentifier() == "markdown.document" }
        XCTAssertEqual(documents.count, 1, "the actual file-tab route must mount exactly one passive native document")
        let document = try XCTUnwrap(documents.first)
        XCTAssertFalse(document.isEditable)
        XCTAssertTrue(document.isSelectable)
        XCTAssertFalse(document.usesFindBar, "local Find must not invoke the shared AppKit Find bar")
        XCTAssertFalse(document.isAutomaticLinkDetectionEnabled)
        let storage = try XCTUnwrap(document.textStorage)
        storage.enumerateAttributes(in: NSRange(location: 0, length: storage.length)) { attributes, _, _ in
            XCTAssertNil(attributes[.link], "passive document must not retain actionable link attributes")
            XCTAssertNil(attributes[.attachment], "passive document must not retain resource attachments")
        }
        let tabs = ChatTabStore.state(for: mounted.paneKey)
        XCTAssertEqual(FindShortcutController.route(pane: .project(mounted.visibleProject, secondary: false),
                                                   tab: .chat, tabs: tabs), .passThrough)
        let controlF = try XCTUnwrap(NSEvent.keyEvent(with: .keyDown, location: .zero,
            modifierFlags: .control, timestamp: ProcessInfo.processInfo.systemUptime,
            windowNumber: mounted.window.windowNumber, context: nil, characters: "f",
            charactersIgnoringModifiers: "f", isARepeat: false, keyCode: 3))
        XCTAssertFalse(FindShortcutController.isCommandF(controlF), "Ctrl+F keeps its ordinary native meaning")

        // Invoke the mounted document's ordinary selector; the document's
        // opt-in callback must reveal its own local control. No native Find
        // bar or shared Find pasteboard is used or inspected.
        let scroll = try XCTUnwrap(document.enclosingScrollView)
        XCTAssertFalse(scroll.isFindBarVisible)
        let action = NSMenuItem(title: "Find", action: nil, keyEquivalent: "")
        action.tag = Int(NSFindPanelAction.showFindPanel.rawValue)
        document.performFindPanelAction(action)
        XCTAssertTrue(witnessLayout(in: mounted.window) { hasLocalFindField(in: mounted.window) },
                      "the mounted read-only document's Find selector must deliver its local control")
        XCTAssertFalse(scroll.isFindBarVisible)
    }
    func testNormalFileTabFocusedDocumentReceivesCommandFKeyEquivalent() throws {
        let mounted = try mount(retainedProjectPresent: true)
        let ready = witness(in: mounted.window) { $0.text.contains(mounted.retainedSentinel) }
        XCTAssertTrue(ready, "KEY_INSTRUMENT_INVALID: retained document did not render")
        guard ready else { return }
        let observation = observe(mounted.window)
        let documents = observation.textViews.filter { $0.accessibilityIdentifier() == "markdown.document" }
        XCTAssertEqual(documents.count, 1, "KEY_INSTRUMENT_INVALID: expected one actual routed native document")
        let document = try XCTUnwrap(documents.first)
        XCTAssertTrue(document.window === mounted.window)
        XCTAssertFalse(hasLocalFindField(in: mounted.window),
                       "KEY_INSTRUMENT_INVALID: local Find was already open before key delivery")
        XCTAssertFalse(mounted.window.canBecomeKey)
        XCTAssertFalse(mounted.window.canBecomeMain)
        let focused = mounted.window.makeFirstResponder(document)
        XCTAssertTrue(focused, "KEY_INSTRUMENT_INVALID: document refused first-responder ownership")
        XCTAssertTrue(mounted.window.firstResponder === document,
                      "KEY_INSTRUMENT_INVALID: exact document is not the first responder")
        guard focused, mounted.window.firstResponder === document else { return }
        let event = try XCTUnwrap(NSEvent.keyEvent(with: .keyDown, location: .zero,
            modifierFlags: .command, timestamp: ProcessInfo.processInfo.systemUptime,
            windowNumber: mounted.window.windowNumber, context: nil, characters: "f",
            charactersIgnoringModifiers: "f", isARepeat: false, keyCode: 3))
        XCTAssertTrue(FindShortcutController.isCommandF(event))
        XCTAssertEqual(event.windowNumber, mounted.window.windowNumber)
        XCTAssertEqual(FindShortcutController.route(
            pane: .project(mounted.visibleProject, secondary: false), tab: .chat,
            tabs: ChatTabStore.state(for: mounted.paneKey)), .passThrough)

        let accepted = document.performKeyEquivalent(with: event)
        XCTAssertTrue(accepted, "COMMAND_F_NOT_ACCEPTED: focused routed document did not claim its key equivalent")
        let delivered = witnessLayout(in: mounted.window) { hasLocalFindField(in: mounted.window) }
        XCTAssertTrue(delivered, "COMMAND_F_NOT_DELIVERED: actual key equivalent did not reveal local Find")
        XCTAssertFalse(document.enclosingScrollView?.isFindBarVisible ?? false,
                       "local Find must not use the shared AppKit Find bar")
    }


}

@MainActor
class PassiveMarkdownRouteFixture: XCTestCase {
    final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }
    struct Mounted {
        let window: Window
        let paneKey: String
        let fileID: Int
        let visibleProject: String
        let retainedProject: String
        let retainedSentinel: String
        let foreignSentinel: String
    }
    struct Observation {
        var text = ""
        var identifiers = Set<String>()
        var textViews: [NSTextView] = []
    }
    private var privateState: PassiveMarkdownRouteAppTestState!
    private var registryOwnership: ChatRegistryFixtureOwnership?
    private var windows: [Window] = []
    private var chats: [CommandemChat] = []
    private var buffers: [OpenBuffers.Buffer] = []

    override func setUpWithError() throws {
        try super.setUpWithError()
        registryOwnership = ChatRegistryFixtureOwnership(owner: name)
        privateState = try PassiveMarkdownRouteAppTestState()
        ChatTabStore.resetForTesting()
        _ = NSApplication.shared
    }
    override func tearDownWithError() throws {
        closeOwnedWindowsAndChats()
        registryOwnership?.assertReleased()
        registryOwnership = nil
        buffers.forEach { OpenBuffers.shared.close($0) }
        ChatTabStore.resetForTesting()
        try privateState?.restore()
        privateState = nil
        windows = []; chats = []; buffers = []
        try super.tearDownWithError()
    }

    // Close the presentation while its private tab preferences still exist.
    func closeOwnedWindowsAndChats() {
        for window in windows { window.orderOut(nil); window.contentView = nil; window.close() }
        windows = []
        let registry = ChatRegistry.shared
        for chat in chats {
            let namespace = chat.registryPreferenceKey
            guard registry.existingChat(project: chat.registryProject, key: namespace,
                                        agent: chat.registryAgent) === chat else {
                chat.stop()
                continue
            }
            // The root can retire only through the actual close lifecycle.
            // Its fixture-only sibling has no allocated controller or process.
            if !ChatRegistry.isChatTabKey(namespace), ChatTabStore.isOpen(namespace: namespace) {
                if ChatTabStore.state(for: namespace).ids.count == 1 {
                    _ = ChatTabStore.addTab(to: namespace)
                }
                _ = ChatTabStore.closeTab(0, in: namespace)
            }
            registry.closeChatTab(namespace: namespace)
        }
        chats = []
    }

    func mount(retainedProjectPresent: Bool, extraMarkdown: String = "") throws -> Mounted {
        let token = UUID().uuidString
        let visibleName = "markdown-route-visible-" + token
        let retainedName = "markdown-route-retained-" + token
        let foreign = "FOREIGN_ROOT_SENTINEL_" + token
        let retained = "RETAINED_ROOT_SENTINEL_" + token
        let visibleRoot = privateState.root.appendingPathComponent("visible", isDirectory: true)
        let retainedRoot = privateState.root.appendingPathComponent("retained", isDirectory: true)
        for root in [visibleRoot, retainedRoot] {
            try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true,
                                                    attributes: [.posixPermissions: 0o700])
        }
        let path = "same-path.md"
        try Data("# Visible fixture\n\n\(foreign)\n".utf8).write(to: visibleRoot.appendingPathComponent(path))
        try Data(("# Retained fixture\n\n\(retained)\n\n[passive label](https://invalid.example/never-opened)\n" + extraMarkdown).utf8)
            .write(to: retainedRoot.appendingPathComponent(path))
        let visibleProject = project(name: visibleName, root: visibleRoot)
        let retainedProject = project(name: retainedName, root: retainedRoot)
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: privateState.defaults),
                                   synchronizeManifestPreferences: false)
        model.commandemPath = "/usr/bin/false"
        model.projects = retainedProjectPresent ? [visibleProject, retainedProject] : [visibleProject]
        let paneKey = ChatRegistry.storageKey(for: visibleName, secondary: false)
        let state = ChatRegistry.shared.viewState(for: visibleName, secondary: false)
        state.tab = .chat
        let selected = ChatTabStore.openFile(project: retainedName, path: path, in: paneKey)
        let chat = ChatRegistry.shared.chat(project: visibleName, key: paneKey, agent: state.chatAgent)
        registryOwnership?.record(chat)
        chats.append(chat)
        buffers.append(.init(project: retainedName, path: path))
        let view = ProjectDetailView(project: visibleProject, model: model, chat: chat,
            state: state, chatRegistry: ChatRegistry.shared, secondaryChat: false,
            previewLocalCommentCount: 0)
            .defaultAppStorage(privateState.defaults)
            .environment(\.accessibilityEnabled, true)
        let window = Window(contentRect: NSRect(x: -10000, y: -10000, width: 1000, height: 700),
                            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.animationBehavior = .none
        window.contentView = NSHostingView(rootView: view)
        windows.append(window)
        // An ordered, offscreen, non-key window delivers SwiftUI appearance
        // and .task. It never activates the app or posts OS input events.
        window.orderFront(nil)
        XCTAssertFalse(window.canBecomeKey); XCTAssertFalse(window.canBecomeMain)
        XCTAssertEqual(window.frame.origin, NSPoint(x: -10000, y: -10000))
        XCTAssertEqual(selected.fileTab(selected.selected)?.project, retainedName)
        XCTAssertEqual(selected.fileTab(selected.selected)?.path, path)
        return Mounted(window: window, paneKey: paneKey, fileID: selected.selected,
                       visibleProject: visibleName, retainedProject: retainedName,
                       retainedSentinel: retained, foreignSentinel: foreign)
    }

    private func project(name: String, root: URL) -> CommandemProject {
        CommandemProject(name: name, workingDir: root.path, isPeriodic: true,
            checkOK: true, checkResults: nil, error: nil, runningPID: nil,
            lastCompletion: nil, git: nil, gh: nil, agent: nil, claude: nil,
            vscodeOpen: nil, tags: nil, group: nil, bucket: "quiet", suggest: nil, links: nil)
    }

    func witness(in window: NSWindow, until predicate: (Observation) -> Bool) -> Bool {
        witnessLayout(in: window) { predicate(observe(window)) }
    }
    func witnessLayout(in window: NSWindow, until predicate: () -> Bool) -> Bool {
        let deadline = Date().addingTimeInterval(10)
        repeat {
            window.contentView?.layoutSubtreeIfNeeded()
            if predicate() { return true }
            _ = RunLoop.main.run(mode: .default, before: Date().addingTimeInterval(0.01))
        } while Date() < deadline
        return false
    }

    // SwiftUI's field did not expose the requested AX identifier on the
    // measured host. The diagnostic witnessed this actual native field after
    // one delivered callback; require its positive mounted geometry instead.
    func hasLocalFindField(in window: NSWindow) -> Bool {
        var stack = window.contentView.map { [$0] } ?? []
        while let view = stack.popLast() {
            if let field = view as? NSTextField,
               field.placeholderString == "Find in document", field.window === window,
               !field.isHiddenOrHasHiddenAncestor, field.bounds.width > 0, field.bounds.height > 0 { return true }
            stack.append(contentsOf: view.subviews)
        }
        return false
    }

    func observe(_ window: NSWindow) -> Observation {
        guard let root = window.contentView else { return Observation() }
        var result = Observation(), queue: [Any] = [root], seen = Set<ObjectIdentifier>()
        while !queue.isEmpty, seen.count < 4096 {
            guard let object = queue.removeFirst() as? NSObject,
                  seen.insert(ObjectIdentifier(object)).inserted else { continue }
            if let text = object as? NSTextView {
                result.textViews.append(text); result.text += "\n" + text.string
            } else if let field = object as? NSTextField, !field.isEditable {
                result.text += "\n" + field.stringValue
            }
            if let ax = object as? any NSAccessibilityProtocol {
                if let identifier = ax.accessibilityIdentifier() { result.identifiers.insert(identifier) }
                for text in [ax.accessibilityTitle(), ax.accessibilityLabel(), ax.accessibilityValue() as? String] {
                    if let text { result.text += "\n" + text }
                }
                queue += ax.accessibilityChildren() ?? []
                queue += ax.accessibilityContents() ?? []
            } else {
                let ax: AnyObject = object
                if let identifier = ax.accessibilityIdentifier?() { result.identifiers.insert(identifier) }
                if let text = ax.accessibilityTitle?() { result.text += "\n" + text }
                if let text = ax.accessibilityLabel?() { result.text += "\n" + text }
                queue += ax.accessibilityChildren?() ?? []
            }
            queue += object.accessibilityAttributeValue(.children) as? [Any] ?? []
            if let view = object as? NSView { queue += view.subviews }
        }
        return result
    }
}

/// AppTestState is test-local because this baseline has no production helper
/// with that name. Redirect both app-side support and preferences before any
/// model/chat allocation; all fixture files are synthetic. The old FilePaneView
/// also starts /usr/bin/git diff. These tests cannot join that private child:
/// the host runner must retain its process-group closure witness before claiming
/// cleanup. No provider executable, network, external opener or real repo runs.
private final class PassiveMarkdownRouteAppTestState {
    let root: URL
    let defaults: UserDefaults
    private let suite: String
    private let previousDefaults: UserDefaults?
    private let previousEnvironment: [String: String?]

    init() throws {
        if let expected = ProcessInfo.processInfo.environment["COMMANDEM_MARKDOWN_EXPECT_HOME"],
           NSHomeDirectory() != expected {
            throw NSError(domain: "PassiveMarkdownFixture", code: 1,
                          userInfo: [NSLocalizedDescriptionKey: "Private Foundation home was not delivered"])
        }
        guard let canonical = realpath(FileManager.default.temporaryDirectory.path, nil) else {
            throw CocoaError(.fileReadUnknown)
        }
        defer { free(canonical) }
        root = URL(fileURLWithPath: String(cString: canonical), isDirectory: true)
            .appendingPathComponent("passive-markdown-route-" + UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true,
                                                attributes: [.posixPermissions: 0o700])
        suite = "commandem-passive-markdown-route-" + UUID().uuidString
        defaults = ScratchDefaults(suiteName: suite)!
        previousDefaults = TestPrefsOverride.active
        previousEnvironment = Dictionary(uniqueKeysWithValues: ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"].map { key in
            (key, getenv(key).map { String(cString: $0) })
        })
        for key in previousEnvironment.keys { setenv(key, root.path, 1) }
        TestPrefsOverride.active = defaults
    }
    func restore() throws {
        TestPrefsOverride.active = previousDefaults
        defaults.removePersistentDomain(forName: suite)
        for (key, value) in previousEnvironment {
            if let value { setenv(key, value, 1) } else { unsetenv(key) }
        }
        try FileManager.default.removeItem(at: root)
    }
}
