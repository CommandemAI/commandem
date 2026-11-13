import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

// ISOLATION: base class for ~10 "*PaneFindTests" subclasses. Their shared
// per-project pref cleanup (and anything those subclasses write via
// ProjectViewState/ChatTabPrefs/etc., none of which take an injectable
// `defaults` parameter) is routed through TestPrefsOverride into a
// per-test isolated suite here, once, rather than racing other `swift
// test` processes on the real, shared UserDefaults.standard domain in
// every subclass separately.
@MainActor
class ProjectPaneFindFixture: XCTestCase {
    final class Window: NSWindow { override var canBecomeKey: Bool { true } }
    private var windows: [Window] = []
    private var roots: [URL] = []
    private var projects: [String] = []
    private var chats: [CommandemChat] = []
    private var isolationSuiteName: String!
    private var isolationDefaults: UserDefaults!
    private var registryOwnership: ChatRegistryFixtureOwnership?

    override func setUp() {
        super.setUp()
        registryOwnership = ChatRegistryFixtureOwnership(owner: name)
        isolationSuiteName = "commandem-project-pane-find-test-\(UUID().uuidString)"
        isolationDefaults = ScratchDefaults(suiteName: isolationSuiteName)
        TestPrefsOverride.active = isolationDefaults
    }

    override func tearDown() {
        closeOwnedWindowsAndChats()
        registryOwnership?.assertReleased()
        registryOwnership = nil
        for root in roots { try? FileManager.default.removeItem(at: root) }
        windows = []; roots = []; projects = []
        TestPrefsOverride.active = nil
        isolationDefaults.removePersistentDomain(forName: isolationSuiteName)
        isolationDefaults = nil
        super.tearDown()
    }
    // May also be exercised by the cleanup control before XCTest teardown.
    func closeOwnedWindowsAndChats() {
        for w in windows { w.orderOut(nil); w.contentView = nil; w.close() }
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
    func settle(_ w: NSWindow) {
        w.contentView?.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.08))
        w.contentView?.layoutSubtreeIfNeeded()
    }
    func fields(in root: NSView) -> [NSTextField] {
        var result: [NSTextField] = [], pending = [root]
        while let v = pending.popLast() {
            if let f = v as? NSTextField, f.isEditable { result.append(f) }
            pending.append(contentsOf: v.subviews)
        }
        return result
    }
    func press(_ label: String, in w: NSWindow) throws {
        var queue: [Any] = [try XCTUnwrap(w.contentView)], seen = Set<ObjectIdentifier>(), matches: [NSObject] = []
        while !queue.isEmpty, seen.count < 1000 {
            guard let object = queue.removeFirst() as? NSObject,
                  seen.insert(ObjectIdentifier(object)).inserted else { continue }
            if let ax = object as? any NSAccessibilityProtocol {
                if ax.accessibilityIdentifier() == label || (ax.accessibilityRole() == .button &&
                   [ax.accessibilityTitle(), ax.accessibilityLabel(), ax.accessibilityValue() as? String].contains(label)) { matches.append(object) }
                queue += ax.accessibilityChildren() ?? []
                queue += ax.accessibilityContents() ?? []
            } else {
                let ax: AnyObject = object
                if ax.accessibilityIdentifier?() == label || (ax.accessibilityRole?() == .button &&
                   [ax.accessibilityTitle?(), ax.accessibilityLabel?()].contains(label)) { matches.append(object) }
                queue += ax.accessibilityChildren?() ?? []
            }
            queue += object.accessibilityAttributeValue(.children) as? [Any] ?? []
            if let view = object as? NSView { queue += view.subviews }
        }
        XCTAssertEqual(matches.count, 1, "mounted action must be unique")
        let object = try XCTUnwrap(matches.first, label)
        if let ax = object as? any NSAccessibilityProtocol {
            XCTAssertTrue(ax.isAccessibilityEnabled()); _ = ax.accessibilityPerformPress()
        } else { _ = (object as AnyObject).accessibilityPerformPress?() }
        settle(w)
    }
    func capture(_ w: NSWindow, name: String) throws {
        guard let path = ProcessInfo.processInfo.environment["COMMANDEM_FIND_CAPTURE_DIR"] else { return }
        let view = try XCTUnwrap(w.contentView)
        let bitmap = try XCTUnwrap(view.bitmapImageRepForCachingDisplay(in: view.bounds))
        view.cacheDisplay(in: view.bounds, to: bitmap)
        try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
            .write(to: URL(fileURLWithPath: path).appendingPathComponent(name + ".png"))
    }
    func mount(tab: ProjectDetailView.Tab = .files, secondary: Bool = false, commandemPath: String = "/usr/bin/false", projectName: String? = nil) throws -> (Window, String) {
        _ = NSApplication.shared
        let name = projectName ?? "pane-find-fixture-" + UUID().uuidString
        projects.append(name)
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(name)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        roots.append(root)
        try Data("fixture".utf8).write(to: root.appendingPathComponent("alpha.txt"))
        let model = CommandemModel(); model.commandemPath = commandemPath
        let project = CommandemProject(name: name, workingDir: root.path, isPeriodic: true,
            checkOK: true, checkResults: nil, error: nil, runningPID: nil,
            lastCompletion: nil, git: nil, gh: nil, agent: nil, claude: nil,
            vscodeOpen: nil, tags: nil, group: nil, bucket: "quiet", suggest: nil, links: nil)
        let key = ChatRegistry.storageKey(for: name, secondary: secondary)
        let state = ChatRegistry.shared.viewState(for: name, secondary: secondary)
        state.tab = tab
        let chat = ChatRegistry.shared.chat(project: name, key: key, agent: state.chatAgent)
        registryOwnership?.record(chat)
        chats.append(chat)
        let view = ProjectDetailView(project: project, model: model, chat: chat,
            state: state, chatRegistry: ChatRegistry.shared, secondaryChat: secondary,
            previewLocalCommentCount: 0)
            .background(PaneMarker(id: FindShortcutController.Pane.project(name, secondary: secondary).markerID))
        let w = Window(contentRect: NSRect(x: -10000, y: -10000, width: 900, height: 600),
            styleMask: [.titled], backing: .buffered, defer: false)
        w.isReleasedWhenClosed = false; w.animationBehavior = .none
        w.contentView = NSHostingView(rootView: view.environment(\.accessibilityEnabled, true))
        windows.append(w); MainWindowRegistry.shared.add(w); w.makeKeyAndOrderFront(nil)
        settle(w)
        return (w, key)
    }
    func commandF(_ w: NSWindow) throws -> NSEvent {
        try XCTUnwrap(NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: .command,
            timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: w.windowNumber,
            context: nil, characters: "f", charactersIgnoringModifiers: "f", isARepeat: false, keyCode: 3))
    }
    func click(_ w: NSWindow) throws {
        let e = try XCTUnwrap(NSEvent.mouseEvent(with: .leftMouseDown, location: NSPoint(x: 150, y: 300),
            modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
            windowNumber: w.windowNumber, context: nil, eventNumber: 1, clickCount: 1, pressure: 1))
        _ = FindShortcutController.shared.handle(e, in: w)
    }
}
