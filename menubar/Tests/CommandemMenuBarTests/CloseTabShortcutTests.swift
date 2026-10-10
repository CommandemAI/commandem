import AppKit
import SwiftUI
import XCTest
import GestureContract
@testable import CommandemMenuBar

@MainActor
final class CloseTabShortcutTests: XCTestCase {
    private final class Window: NSWindow {
        var nativeCloses = 0
        override var canBecomeKey: Bool { true }
        override func performClose(_ sender: Any?) { nativeCloses += 1 }
    }

    private final class Driver: ObservableObject {
        let project = "close-fixture-" + UUID().uuidString
        @Published var left = ChatTabState().adding().state.adding().state
        @Published var right = ChatTabState().adding().state
        var calls = [false: 0, true: 0]
        func close(_ secondary: Bool) {
            calls[secondary, default: 0] += 1
            if secondary { right = right.closing(right.selected) }
            else { left = left.closing(left.selected) }
        }
    }

    private struct Fixture: View {
        @ObservedObject var driver: Driver
        var body: some View {
            HStack(spacing: 0) {
                pane(false, selected: driver.left.selected)
                pane(true, selected: driver.right.selected)
            }
        }
        private func pane(_ secondary: Bool, selected: Int) -> some View {
            Text("Fixture tab \(selected)").frame(width: 400, height: 400)
                .background(PaneMarker(id: FindShortcutController.Pane
                    .project(driver.project, secondary: secondary).markerID))
                .background(CloseTabTarget(paneKey: ChatRegistry.storageKey(
                    for: driver.project, secondary: secondary)) { driver.close(secondary) })
        }
    }

    private var windows: [Window] = []
    private var cleanup: [() -> Void] = []
    private var priorSoak: String?

    override func setUp() {
        super.setUp()
        priorSoak = ProcessInfo.processInfo.environment["COMMANDEM_SOAK"]
        setenv("COMMANDEM_SOAK", "1", 1)
    }

    override func tearDown() {
        for window in windows {
            var stack = window.contentView.map { [$0] } ?? []
            var stopped = 0
            while let view = stack.popLast() {
                if let indicator = view as? NSProgressIndicator { indicator.stopAnimation(nil); stopped += 1 }
                stack.append(contentsOf: view.subviews)
            }
            if stopped > 0 { print("gesture fixture cleanup: stopped \(stopped) owned indicators") }
            if let sheet = window.attachedSheet { window.endSheet(sheet); sheet.orderOut(nil) }
            window.orderOut(nil)
            window.contentView = nil
            window.close()
        }
        windows = []
        cleanup.reversed().forEach { $0() }
        cleanup = []
        if let priorSoak { setenv("COMMANDEM_SOAK", priorSoak, 1) }
        else { unsetenv("COMMANDEM_SOAK") }
        super.tearDown()
    }

    private func settle(_ window: NSWindow) {
        window.contentView?.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.04))
        window.contentView?.layoutSubtreeIfNeeded()
    }

    private func mount<V: View>(_ view: V, registered: Bool = true) throws -> Window {
        _ = NSApplication.shared
        let window = Window(contentRect: NSRect(x: -10000, y: -10000, width: 800, height: 400),
                            styleMask: [.titled, .closable], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.animationBehavior = .none
        let host = NSHostingView(rootView: view)
        host.frame = NSRect(x: 0, y: 0, width: 800, height: 400)
        window.contentView = host
        windows.append(window)
        if registered { MainWindowRegistry.shared.add(window) }
        window.orderFront(nil)
        settle(window)
        XCTAssertTrue(window.isVisible, "off-screen native fixture must be mounted")
        return window
    }

    private func click(_ point: NSPoint, in window: NSWindow) throws {
        let event = try XCTUnwrap(NSEvent.mouseEvent(with: .leftMouseDown, location: point,
            modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
            windowNumber: window.windowNumber, context: nil, eventNumber: 1, clickCount: 1, pressure: 1))
        XCTAssertNotNil(FindShortcutController.shared.handle(event, in: window))
    }

    private func key(_ window: NSWindow, flags: NSEvent.ModifierFlags = .command) throws -> NSEvent {
        try XCTUnwrap(NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: flags,
            timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: window.windowNumber,
            context: nil, characters: "w", charactersIgnoringModifiers: "w", isARepeat: false, keyCode: 13))
    }

    func testCommandWInPrimaryClosesOnlySelectedTab() throws {
        let driver = Driver()
        let window = try mount(Fixture(driver: driver))
        XCTAssertEqual(CloseTabTargetNSView.all(in: try XCTUnwrap(window.contentView)).count, 2,
                       "mounted tab endpoints must be present before the key control")
        let right = driver.right
        try click(NSPoint(x: 200, y: 200), in: window)
        XCTAssertNil(FindShortcutController.shared.handle(try key(window), in: window))
        XCTAssertEqual(driver.left.ids, [0, 1])
        XCTAssertEqual(driver.calls[false], 1)
        XCTAssertEqual(driver.right, right)
        XCTAssertEqual(driver.calls[true], 0)
        XCTAssertEqual(window.nativeCloses, 0)
        XCTAssertTrue(window.isVisible)
    }

    func testSecondPaneAndMenuUseTheSameCurrentTabAction() throws {
        let driver = Driver()
        let window = try mount(Fixture(driver: driver))
        let left = driver.left
        try click(NSPoint(x: 600, y: 200), in: window)
        XCTAssertTrue(CloseTabShortcut.perform(in: window))
        settle(window)
        XCTAssertEqual(driver.right.ids, [0])
        XCTAssertEqual(driver.left, left)
        XCTAssertEqual(driver.calls[true], 1)
        XCTAssertEqual(window.nativeCloses, 0)
    }

    func testLatestSelectionIsClosedAndAnotherWindowIsUntouched() throws {
        let other = Driver()
        let otherWindow = try mount(Fixture(driver: other))
        let current = Driver()
        let window = try mount(Fixture(driver: current))
        current.left = current.left.selecting(1)
        settle(window)
        try click(NSPoint(x: 200, y: 200), in: window)
        XCTAssertNil(FindShortcutController.shared.handle(try key(window), in: window))
        XCTAssertEqual(current.left.ids, [0, 2])
        XCTAssertEqual(current.left.selected, 2)
        XCTAssertEqual(other.calls[false], 0)
        XCTAssertEqual(other.calls[true], 0)
        XCTAssertEqual(otherWindow.nativeCloses, 0)
        XCTAssertTrue(otherWindow.isVisible)
    }

    func testModifiedChordAndUnregisteredWindowPassThrough() throws {
        let driver = Driver()
        let window = try mount(Fixture(driver: driver))
        try click(NSPoint(x: 200, y: 200), in: window)
        XCTAssertNotNil(FindShortcutController.shared.handle(try key(window, flags: [.command, .shift]), in: window))
        XCTAssertEqual(driver.calls[false], 0)
        let other = try mount(Text("Other window"), registered: false)
        XCTAssertNotNil(FindShortcutController.shared.handle(try key(other), in: other))
        XCTAssertEqual(other.nativeCloses, 0)
        XCTAssertEqual(driver.calls[false], 0)
    }

    func testNonChatPaneUsesOrdinaryWindowClose() throws {
        let project = "roadmap-close-" + UUID().uuidString
        let window = try mount(Text("Roadmap fixture").frame(width: 800, height: 400)
            .background(PaneMarker(id: FindShortcutController.Pane.companion(project).markerID)))
        try click(NSPoint(x: 200, y: 200), in: window)
        XCTAssertNil(FindShortcutController.shared.handle(try key(window), in: window))
        XCTAssertEqual(window.nativeCloses, 1)
    }

    func testSheetPreventsParentTabOrWindowClose() throws {
        let driver = Driver()
        let window = try mount(Fixture(driver: driver))
        let sheet = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 100, height: 80),
                             styleMask: [.titled], backing: .buffered, defer: false)
        sheet.isReleasedWhenClosed = false
        window.beginSheet(sheet)
        defer { window.endSheet(sheet); sheet.orderOut(nil); sheet.close() }
        XCTAssertFalse(CloseTabShortcut.perform(in: window))
        XCTAssertNotNil(FindShortcutController.shared.handle(try key(window), in: window))
        XCTAssertEqual(driver.calls[false], 0)
        XCTAssertEqual(window.nativeCloses, 0)
    }

    private func mountProject(name: String) throws -> (Window, ProjectViewState) {
        let project = CommandemProject(name: name, workingDir: "", isPeriodic: true,
            checkOK: true, checkResults: nil, error: nil, runningPID: nil,
            lastCompletion: nil, git: nil, gh: nil, agent: nil, claude: nil,
            vscodeOpen: nil, tags: nil, group: nil, bucket: "quiet", suggest: nil, links: nil)
        let model = CommandemModel()
        model.commandemPath = "/usr/bin/true"
        let state = ProjectViewState(project: name)
        state.tab = .chat
        let chat = ChatRegistry.shared.chat(for: name, agent: state.chatAgent)
        let view = ProjectDetailView(project: project, model: model, chat: chat,
            state: state, chatRegistry: ChatRegistry.shared, previewLocalCommentCount: 0)
            .background(PaneMarker(id: FindShortcutController.Pane
                .project(name, secondary: false).markerID))
        let window = try mount(view)
        cleanup.append {
            chat.stop()
            for id in ChatTabStore.state(for: name).ids where id != 0 {
                ChatRegistry.shared.closeChatTab(namespace:
                    ChatTabStore.resolvedNamespace(forLocalID: id, inPane: name))
            }
            // Remove only this fixture's tab topology and preferences.
            if let raw = UserDefaults.standard.string(forKey: ChatTabStore.defaultsKey),
               var map = try? JSONDecoder().decode([String: ChatTabState].self, from: Data(raw.utf8)) {
                map.removeValue(forKey: name)
                if let data = try? JSONEncoder().encode(map), let text = String(data: data, encoding: .utf8) {
                    UserDefaults.standard.set(text, forKey: ChatTabStore.defaultsKey)
                    ChatTabStore.reloadForTesting()
                }
            }
            for key in UserDefaults.standard.dictionaryRepresentation().keys where key.contains(name) {
                UserDefaults.standard.removeObject(forKey: key)
            }
        }
        XCTAssertEqual(CloseTabTargetNSView.all(in: try XCTUnwrap(window.contentView)).count, 1,
                       "the production ProjectDetailView must mount its close endpoint")
        return (window, state)
    }

    func testMountedProjectDetailClosesSelectedFileThroughItsExistingTabPath() throws {
        let name = "close-file-fixture-" + UUID().uuidString
        let file = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString + ".txt")
        try "Fixture file".write(to: file, atomically: true, encoding: .utf8)
        defer { try? FileManager.default.removeItem(at: file) }
        let before = ChatTabStore.openFile(project: name, path: file.path, in: name)
        XCTAssertNotNil(before.fileTab(before.selected))
        let (window, state) = try mountProject(name: name)
        try click(NSPoint(x: 400, y: 200), in: window)
        XCTAssertNil(FindShortcutController.shared.handle(try key(window), in: window))
        XCTAssertEqual(ChatTabStore.state(for: name).ids, [0])
        XCTAssertEqual(state.tab, .chat)
        XCTAssertEqual(window.nativeCloses, 0)
    }

    func testMountedBusyChatPresentsConfirmationWithoutClosingTabOrPane() throws {
        let name = "close-busy-fixture-" + UUID().uuidString
        let before = ChatTabStore.addTab(to: name)
        let (window, state) = try mountProject(name: name)
        let busy = ChatRegistry.shared.chat(project: name,
            key: ChatTabStore.resolvedNamespace(forLocalID: before.selected, inPane: name),
            agent: state.chatAgent)
        busy.busy = true
        defer { busy.busy = false }
        try click(NSPoint(x: 400, y: 200), in: window)
        XCTAssertNil(FindShortcutController.shared.handle(try key(window), in: window))
        settle(window)
        XCTAssertNotNil(window.attachedSheet, "the existing busy-tab confirmation must actually render")
        XCTAssertEqual(ChatTabStore.state(for: name), before)
        XCTAssertTrue(busy.busy)
        XCTAssertEqual(state.tab, .chat)
        XCTAssertEqual(window.nativeCloses, 0)
    }

    func testMountedProtectedRootUsesFallbackAndPreservesBusyConversationAndSibling() throws {
        let priorFallback = UserDefaults.standard.object(forKey: ChatTabFallbackPrefs.key)
        UserDefaults.standard.set(ChatTabFallbackPrefs.Mode.roadmap.rawValue, forKey: ChatTabFallbackPrefs.key)
        defer {
            if let priorFallback { UserDefaults.standard.set(priorFallback, forKey: ChatTabFallbackPrefs.key) }
            else { UserDefaults.standard.removeObject(forKey: ChatTabFallbackPrefs.key) }
        }
        let name = "close-root-fixture-" + UUID().uuidString
        ChatTabStore.addTab(to: name)
        let before = ChatTabStore.select(0, in: name)
        let (window, state) = try mountProject(name: name)
        let root = ChatRegistry.shared.chat(for: name, agent: state.chatAgent)
        root.busy = true
        defer { root.busy = false }
        try click(NSPoint(x: 400, y: 200), in: window)
        XCTAssertNil(FindShortcutController.shared.handle(try key(window), in: window))
        XCTAssertEqual(state.tab, .roadmap)
        XCTAssertEqual(ChatTabStore.state(for: name), before)
        XCTAssertTrue(root.busy)
        XCTAssertNil(window.attachedSheet)
        XCTAssertEqual(window.nativeCloses, 0)
    }

    func testEventFromAnotherWindowCannotCloseCurrentWindowTab() throws {
        let driver = Driver()
        let current = try mount(Fixture(driver: driver))
        let other = try mount(Text("Other"))
        try click(NSPoint(x: 200, y: 200), in: current)
        XCTAssertNotNil(FindShortcutController.shared.handle(try key(other), in: current))
        XCTAssertEqual(driver.calls[false], 0)
        XCTAssertEqual(current.nativeCloses, 0)
        XCTAssertEqual(other.nativeCloses, 0)
    }

    private func gesturePad(in window: NSWindow) throws -> DesktopGesturePadNSView {
        var stack = [try XCTUnwrap(window.contentView)]
        while let view = stack.popLast() {
            if let pad = view as? DesktopGesturePadNSView { pad.profile = DesktopGestureProfile(); pad.profile.setEnabled(true); return pad }
            stack.append(contentsOf: view.subviews)
        }
        throw NSError(domain: "fixture.missing-native-gesture-pad", code: 1)
    }
    private func stroke(_ directions: [GestureDirection], in window: NSWindow) throws {
        let pad = try gesturePad(in: window)
        let frame = pad.convert(pad.bounds, to: nil)
        var point = NSPoint(x: frame.midX, y: frame.midY)
        func event(_ type: NSEvent.EventType) -> NSEvent {
            NSEvent.mouseEvent(with: type, location: point, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                windowNumber: window.windowNumber, context: nil, eventNumber: 1, clickCount: 1, pressure: 1)!
        }
        pad.rightMouseDown(with: event(.rightMouseDown))
        for direction in directions {
            switch direction { case .left: point.x -= 40; case .right: point.x += 40; case .up: point.y += 40; case .down: point.y -= 40 }
            pad.rightMouseDragged(with: event(.rightMouseDragged))
        }
        pad.rightMouseUp(with: event(.rightMouseUp)); settle(window)
    }
    func testMountedNativeGesturesCycleCloseAndUndoExactDraft() throws {
        let name = "gesture-pane-fixture-" + UUID().uuidString
        let first = ChatTabStore.addTab(to: name).selected
        let second = ChatTabStore.addTab(to: name).selected
        let ns = ChatTabStore.resolvedNamespace(forLocalID: first, inPane: name)
        ChatDraftPrefs.setDraft("Native fixture unsent text", for: ns)
        let (window, _) = try mountProject(name: name)
        try stroke([.left], in: window)
        XCTAssertEqual(ChatTabStore.state(for: name).selected, first)
        try stroke([.right], in: window)
        XCTAssertEqual(ChatTabStore.state(for: name).selected, second)
        try stroke([.left], in: window)
        try stroke([.down, .right], in: window)
        XCTAssertEqual(ChatTabStore.state(for: name).ids, [0, second])
        try stroke([.up, .left], in: window)
        XCTAssertEqual(ChatTabStore.state(for: name).ids, [0, first, second])
        XCTAssertEqual(ChatTabStore.state(for: name).selected, first)
        XCTAssertEqual(ChatDraftPrefs.draft(for: ns), "Native fixture unsent text")
        XCTAssertEqual(window.nativeCloses, 0)
    }
    func testMountedGestureBusyCloseStillAsksAndProtectedRootStillFallsBack() throws {
        let name = "gesture-busy-fixture-" + UUID().uuidString
        let before = ChatTabStore.addTab(to: name)
        let (window, state) = try mountProject(name: name)
        let busy = ChatRegistry.shared.chat(project: name, key: ChatTabStore.resolvedNamespace(forLocalID: before.selected, inPane: name), agent: state.chatAgent)
        busy.busy = true
        defer { busy.busy = false }
        try stroke([.down, .right], in: window)
        XCTAssertNotNil(window.attachedSheet)
        XCTAssertEqual(ChatTabStore.state(for: name), before)
        if let sheet = window.attachedSheet { window.endSheet(sheet); sheet.orderOut(nil) }
        ChatTabStore.select(0, in: name); settle(window)
        let fallback = UserDefaults.standard.object(forKey: ChatTabFallbackPrefs.key)
        UserDefaults.standard.set(ChatTabFallbackPrefs.Mode.roadmap.rawValue, forKey: ChatTabFallbackPrefs.key)
        defer { if let fallback { UserDefaults.standard.set(fallback, forKey: ChatTabFallbackPrefs.key) } else { UserDefaults.standard.removeObject(forKey: ChatTabFallbackPrefs.key) } }
        try stroke([.down, .right], in: window)
        XCTAssertEqual(state.tab, .roadmap)
        XCTAssertEqual(ChatTabStore.state(for: name).ids, before.ids)
        XCTAssertEqual(window.nativeCloses, 0)
    }
}
