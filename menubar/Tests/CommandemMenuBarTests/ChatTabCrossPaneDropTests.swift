import AppKit
import XCTest
@testable import CommandemMenuBar

/// Permission-independent destination delivery. This calls the real AppKit
/// destination and production move handler, never HID, NSApp.sendEvent, a
/// provider, or NSDraggingSession's hardware-driven tracking loop.
@MainActor
final class ChatTabCrossPaneDropTests: XCTestCase {
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }

    @MainActor
    private final class DragInfo: NSObject, @preconcurrency NSDraggingInfo {
        let draggingDestinationWindow: NSWindow?
        let draggingPasteboard: NSPasteboard
        let draggingLocation: NSPoint
        let draggingSource: Any?
        let draggingSourceOperationMask: NSDragOperation = .move
        let draggedImageLocation: NSPoint = .zero
        let draggedImage: NSImage? = nil
        let draggingSequenceNumber = 1
        var draggingFormation: NSDraggingFormation = .none
        var animatesToDestination = false
        var numberOfValidItemsForDrop = 1
        var springLoadingHighlight: NSSpringLoadingHighlight { .none }

        init(window: NSWindow, pasteboard: NSPasteboard, point: NSPoint, source: NSView) {
            draggingDestinationWindow = window
            draggingPasteboard = pasteboard
            draggingLocation = point
            draggingSource = source
        }

        func slideDraggedImage(to screenPoint: NSPoint) {}
        override func namesOfPromisedFilesDropped(atDestination dropDestination: URL) -> [String]? { nil }
        func resetSpringLoading() {}
        func enumerateDraggingItems(options enumOpts: NSDraggingItemEnumerationOptions,
                                    for view: NSView?, classes classArray: [AnyClass],
                                    searchOptions: [NSPasteboard.ReadingOptionKey: Any],
                                    using block: (NSDraggingItem, Int, UnsafeMutablePointer<ObjCBool>) -> Void) {}
    }

    @MainActor
    private final class Pair {
        let window: OffscreenWindow
        let source = ChatTabBarView()
        let destination = ChatTabBarView()
        let content = NSView(frame: NSRect(x: 0, y: 0, width: 1100, height: 100))

        init() {
            _ = NSApplication.shared
            window = OffscreenWindow(contentRect: NSRect(x: -10000, y: -10000, width: 1100, height: 100),
                                     styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.animationBehavior = .none
            window.contentView = content
            for (bar, x) in [(source, CGFloat(0)), (destination, CGFloat(550))] {
                content.addSubview(bar)
                bar.setHuggingPriority(.required, for: .horizontal)
                NSLayoutConstraint.activate([
                    bar.leadingAnchor.constraint(equalTo: content.leadingAnchor, constant: x),
                    bar.topAnchor.constraint(equalTo: content.topAnchor, constant: 20),
                    bar.widthAnchor.constraint(lessThanOrEqualToConstant: 520),
                    bar.heightAnchor.constraint(lessThanOrEqualToConstant: ChatTabBarView.barHeight),
                ])
            }
            // Neither ordering nor a key/main window is needed for a direct
            // destination call. Keep the fixture offscreen and unordered.
            content.layoutSubtreeIfNeeded()
        }

        func close() {
            window.contentView = nil
            window.close()
        }
    }

    private struct Move: Equatable {
        let pane: String
        let id: Int
        let before: Int?
    }

    private func items(_ key: String) -> [ChatTabStrip.Item] {
        let state = ChatTabStore.state(for: key)
        return state.ids.map { id in
            ChatTabStrip.Item(id: id, title: "Fixture \(id)", agent: "claude", busy: false,
                              filePath: state.fileTab(id)?.path)
        }
    }

    private func apply(_ bar: ChatTabBarView, key: String,
                       onSelect: @escaping (Int) -> Void = { _ in },
                       onMove: ((String, Int, Int?) -> Void)? = nil) {
        bar.apply(items: items(key), selected: ChatTabStore.state(for: key).selected,
                  paneKey: key, accent: .systemBlue, style: .glass, dark: false,
                  canStartDrag: onMove != nil && !key.isEmpty,
                  onSelect: onSelect, onClose: { _ in }, onAdd: {}, closable: { $0.id != 0 },
                  onMove: onMove, onMoveToOtherPane: nil, moveAction: { _, _ in nil })
    }

    private func detail(project: String, pane: String, model: CommandemModel) -> ProjectDetailView {
        let p = CommandemProject(name: project, workingDir: "", isPeriodic: false,
            checkOK: true, checkResults: nil, error: nil, runningPID: nil,
            lastCompletion: nil, git: nil, gh: nil, agent: nil, claude: nil,
            vscodeOpen: nil, tags: nil, group: nil, bucket: "quiet", suggest: nil, links: nil)
        let state = ProjectViewState(project: project, prefKey: pane)
        state.tab = .chat
        // Do not mount this detail's body: that could auto-start a chat.
        // The existing DEBUG seam returns its ACTUAL private handlers.
        return ProjectDetailView(project: p, model: model, chat: CommandemChat(),
            state: state, chatRegistry: ChatRegistry.shared,
            secondaryChat: pane != project, previewLocalCommentCount: 0)
    }

    private func pasteboard(source: String, id: Int) -> NSPasteboard {
        let board = NSPasteboard.withUniqueName()
        XCTAssertTrue(board.writeObjects([ChatTabDragPasteboard.item(pane: source, id: id)]))
        return board
    }

    private var defaultsDomain: String?
    private var priorDomain: [String: Any]?

    override func setUpWithError() throws {
        try super.setUpWithError()
        let process = ProcessInfo.processInfo
        let runner = URL(fileURLWithPath: process.arguments[0]).lastPathComponent
        let domain = Bundle.main.bundleIdentifier ?? process.processName
        let testDomains: Set<String> = ["com.apple.dt.xctest.tool", "xctest",
            "menubar.CommandemMenuBarTests", "CommandemMenuBarTests", "CommandemMenuBarPackageTests"]
        let testRunners: Set<String> = ["xctest", "CommandemMenuBarTests", "CommandemMenuBarPackageTests"]
        guard testDomains.contains(domain), testRunners.contains(runner),
              Bundle(for: Self.self).bundleURL.pathExtension == "xctest" else {
            throw NSError(domain: "ChatTabCrossPaneDropFixture", code: 1,
                userInfo: [NSLocalizedDescriptionKey: "Unknown XCTest preference domain; no state changed"])
        }
        defaultsDomain = domain
        priorDomain = UserDefaults.standard.persistentDomain(forName: domain)
        ChatTabStore.resetForTesting()
        ComposerFlushRegistry.resetForTesting()
    }

    override func tearDown() {
        guard let domain = defaultsDomain else { super.tearDown(); return }
        ChatTabStore.resetForTesting()
        ComposerFlushRegistry.resetForTesting()
        // Includes ProjectViewState's fixture UUID pane preferences, not
        // just the tab map. Never mutate the installed application's domain.
        if let priorDomain {
            UserDefaults.standard.setPersistentDomain(priorDomain, forName: domain)
        } else {
            UserDefaults.standard.removePersistentDomain(forName: domain)
        }
        XCTAssertEqual(UserDefaults.standard.persistentDomain(forName: domain) as NSDictionary?,
                       priorDomain as NSDictionary?)
        ChatTabStore.reloadForTesting()
        defaultsDomain = nil
        priorDomain = nil
        super.tearDown()
    }

    func testDestinationDropCallsActualMoveHandlerInBothPaneDirections() throws {
        for destinationSecondary in [true, false] {
            ChatTabStore.resetForTesting()
            let project = "drop-fixture-" + UUID().uuidString
            let sourceKey = ChatRegistry.storageKey(for: project, secondary: !destinationSecondary)
            let destinationKey = ChatRegistry.storageKey(for: project, secondary: destinationSecondary)
            ChatTabStore.addTab(to: sourceKey)
            ChatTabStore.addTab(to: sourceKey)
            ChatTabStore.addTab(to: destinationKey)
            let ns = ChatTabStore.resolvedNamespace(forLocalID: 2, inPane: sourceKey)
            let model = CommandemModel()
            let sourceActions = detail(project: project, pane: sourceKey, model: model).chatTabMoveFixtureActions
            let destinationActions = detail(project: project, pane: destinationKey, model: model).chatTabMoveFixtureActions
            let pair = Pair()
            defer { pair.close() }
            var sourceCalls: [Move] = [], destinationCalls: [Move] = []
            apply(pair.source, key: sourceKey, onMove: { pane, id, before in
                sourceCalls.append(Move(pane: pane, id: id, before: before))
                sourceActions.move(pane, id, before)
            })
            apply(pair.destination, key: destinationKey, onMove: { pane, id, before in
                destinationCalls.append(Move(pane: pane, id: id, before: before))
                destinationActions.move(pane, id, before)
            })
            pair.content.layoutSubtreeIfNeeded()
            XCTAssertTrue(pair.source.window === pair.destination.window)
            XCTAssertNotEqual(pair.source.paneKey, pair.destination.paneKey)
            let beforeChip = try XCTUnwrap(pair.destination.chipView(for: 1))
            XCTAssertGreaterThan(beforeChip.bounds.width, 0)
            let dropPoint = pair.destination.convert(NSPoint(x: beforeChip.frame.minX + 1,
                                                             y: beforeChip.frame.midY), to: nil)
            let board = pasteboard(source: sourceKey, id: 2)
            defer { board.releaseGlobally() }
            let info = DragInfo(window: pair.window, pasteboard: board, point: dropPoint, source: pair.source)
            XCTAssertEqual(pair.destination.draggingEntered(info), .move)
            XCTAssertTrue(pair.destination.performDragOperation(info))
            XCTAssertEqual(destinationCalls, [Move(pane: sourceKey, id: 2, before: 1)])
            XCTAssertTrue(sourceCalls.isEmpty, "the DESTINATION owns the pull-shaped move handler")
            XCTAssertEqual(ChatTabStore.state(for: sourceKey).ids, [0, 1])
            let arrived = ChatTabStore.state(for: destinationKey)
            XCTAssertEqual(arrived.ids.count, 3)
            let movedID = try XCTUnwrap(arrived.ids.first {
                ChatTabStore.resolvedNamespace(forLocalID: $0, inPane: destinationKey) == ns
            })
            XCTAssertEqual(arrived.ids, [0, movedID, 1])
            XCTAssertEqual(arrived.selected, movedID)
            XCTAssertNil(model.toast)
            XCTAssertFalse(pair.window.isKeyWindow)
            XCTAssertFalse(pair.window.isVisible)
        }
    }

    func testDifferentProjectDropDeliversButRefusesWithFlash() throws {
        let sourceKey = "source-" + UUID().uuidString
        let other = "other-" + UUID().uuidString
        let destinationKey = ChatRegistry.storageKey(for: other, secondary: true)
        ChatTabStore.addTab(to: sourceKey)
        ChatTabStore.addTab(to: destinationKey)
        let sourceBefore = ChatTabStore.state(for: sourceKey)
        let destinationBefore = ChatTabStore.state(for: destinationKey)
        let model = CommandemModel()
        let actions = detail(project: other, pane: destinationKey, model: model).chatTabMoveFixtureActions
        let pair = Pair()
        defer { pair.close() }
        var moves: [Move] = []
        apply(pair.source, key: sourceKey, onMove: { _, _, _ in XCTFail("source is not the drop destination") })
        apply(pair.destination, key: destinationKey, onMove: { pane, id, before in
            moves.append(Move(pane: pane, id: id, before: before))
            actions.move(pane, id, before)
        })
        pair.content.layoutSubtreeIfNeeded()
        let board = pasteboard(source: sourceKey, id: 1)
        defer { board.releaseGlobally() }
        XCTAssertGreaterThan(pair.destination.bounds.width, 1)
        let info = DragInfo(window: pair.window, pasteboard: board,
            point: pair.destination.convert(NSPoint(x: pair.destination.bounds.maxX - 1,
                                                    y: pair.destination.bounds.midY), to: nil), source: pair.source)
        XCTAssertTrue(pair.destination.performDragOperation(info), "transport delivers; policy explains refusal")
        XCTAssertEqual(moves, [Move(pane: sourceKey, id: 1, before: nil)])
        XCTAssertEqual(ChatTabStore.state(for: sourceKey), sourceBefore)
        XCTAssertEqual(ChatTabStore.state(for: destinationKey), destinationBefore)
        XCTAssertEqual(model.toast, "Tabs move between the two panes of the SAME project only.")
    }

    func testMalformedPayloadAndMissingDestinationHandlerDoNotDeliver() {
        let pair = Pair()
        defer { pair.close() }
        let source = "calibration-source", destination = "calibration-destination"
        var calls = 0
        apply(pair.source, key: source)
        apply(pair.destination, key: destination, onMove: { _, _, _ in calls += 1 })
        let invalid = NSPasteboard.withUniqueName()
        defer { invalid.releaseGlobally() }
        invalid.setString("not a tab", forType: .string)
        let bad = DragInfo(window: pair.window, pasteboard: invalid, point: .zero, source: pair.source)
        XCTAssertEqual(pair.destination.draggingEntered(bad), [])
        XCTAssertFalse(pair.destination.performDragOperation(bad))
        let malformedPayloads: [[String: Any]] = [["pane": source], ["pane": source, "id": "not-an-int"]]
        for malformed in malformedPayloads {
            invalid.clearContents()
            invalid.setPropertyList(malformed, forType: ChatTabDragPasteboard.type)
            XCTAssertEqual(pair.destination.draggingEntered(bad), [])
            XCTAssertFalse(pair.destination.performDragOperation(bad))
        }
        let valid = pasteboard(source: source, id: 1)
        defer { valid.releaseGlobally() }
        apply(pair.destination, key: destination)
        let unwired = DragInfo(window: pair.window, pasteboard: valid, point: .zero, source: pair.source)
        XCTAssertEqual(pair.destination.draggingEntered(unwired), [])
        XCTAssertFalse(pair.destination.performDragOperation(unwired))
        XCTAssertEqual(calls, 0)
    }

    func testPressedUnselectedChipSurvivesSelectionRenderBeforeDragThreshold() throws {
        try assertPressedChipSurvives(initialSelection: 0, pressed: 2)
    }

    func testPressedSelectedChipHealthyOppositeSurvivesRender() throws {
        try assertPressedChipSurvives(initialSelection: 2, pressed: 2)
    }

    private func assertPressedChipSurvives(initialSelection: Int, pressed: Int) throws {
        let sourceKey = "press-fixture-" + UUID().uuidString
        ChatTabStore.addTab(to: sourceKey)
        ChatTabStore.addTab(to: sourceKey)
        ChatTabStore.select(initialSelection, in: sourceKey)
        let pair = Pair()
        defer { pair.close() }
        let select: (Int) -> Void = { ChatTabStore.select($0, in: sourceKey) }
        let move: (String, Int, Int?) -> Void = { _, _, _ in }
        apply(pair.source, key: sourceKey, onSelect: select, onMove: move)
        apply(pair.destination, key: sourceKey + "-unused", onMove: move)
        pair.content.layoutSubtreeIfNeeded()
        let chip = try XCTUnwrap(pair.source.chipView(for: pressed))
        let first = try XCTUnwrap(pair.source.chipView(for: 0))
        XCTAssertTrue(chip.window === pair.window)
        let point = chip.convert(NSPoint(x: chip.bounds.midX, y: chip.bounds.midY), to: nil)
        let down = try XCTUnwrap(NSEvent.mouseEvent(with: .leftMouseDown, location: point,
            modifierFlags: [], timestamp: 1, windowNumber: pair.window.windowNumber,
            context: nil, eventNumber: 1, clickCount: 1, pressure: 1))
        chip.mouseDown(with: down) // real callback, not a posted event
        XCTAssertEqual(ChatTabStore.state(for: sourceKey).selected, pressed)
        apply(pair.source, key: sourceKey, onSelect: select, onMove: move) // actual render update
        pair.content.layoutSubtreeIfNeeded()
        XCTAssertTrue(pair.source.chipView(for: pressed) === chip,
                      "selection render must retain AppKit's pressed view until mouseDragged/mouseUp")
        XCTAssertTrue(chip.window === pair.window,
                      "a detached pressed chip cannot originate its drag in the original window")
        XCTAssertTrue(pair.source.chipView(for: 0) === first,
                      "the formerly selected chip must also stay mounted")
        XCTAssertEqual(pair.source.selectedID, pressed)
        XCTAssertEqual(chip.layer?.backgroundColor,
                       ToolbarChromeChip.fill(selected: true, style: .glass, accent: .systemBlue).cgColor,
                       "selection must repaint the retained pressed chip")
        // Pre-toolbar-style, an unselected chip kept a flat `labelColor`-based
        // wash; the glass/underline chrome work (m-6fdf8fa4) replaced that
        // with the shared ToolbarChromeChip resolver, which paints NO fill
        // behind an unselected glass-style chip (only the active pill is
        // tinted -- see ToolbarChrome.swift). Assert against the resolver
        // itself so this stays correct if the style's unselected fill ever
        // changes again, instead of re-hardcoding a color here.
        XCTAssertEqual(first.layer?.backgroundColor,
                       ToolbarChromeChip.fill(selected: false, style: .glass, accent: .systemBlue).cgColor,
                       "the formerly selected chip must lose its selected appearance")
        chip.mouseUp(with: down)
    }
}
