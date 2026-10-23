import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ResizableSectionsHostedTests: XCTestCase {
    private final class NonKeyWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }
    private final class FocusTarget: NSView {
        override var acceptsFirstResponder: Bool { true }
    }
    private final class CountingDefaults: UserDefaults {
        var writes = 0
        override func set(_ value: Any?, forKey key: String) {
            if key == ResizableSectionsStore.key { writes += 1 }
            super.set(value, forKey: key)
        }
    }
    private final class Witness {
        var builds = 0
        var bodies = 0
        var allocationHeights: [String: CGFloat] = [:]
    }
    private final class EnvironmentWitness {
        var stored: String?
        var enabled: Bool?
        var direction: LayoutDirection?
        var size: ControlSize?
    }
    private final class ScopeWitness { var last: String? }
    private struct ScopeProbe: View {
        let witness: ScopeWitness
        @State private var originalProject: String
        init(project: String, witness: ScopeWitness) {
            _originalProject = State(initialValue: project)
            self.witness = witness
        }
        var body: some View {
            let _ = { witness.last = originalProject }()
            Text(originalProject)
        }
    }
    private struct ScopeFixture: View {
        let store: ResizableSectionsStore
        let project: String
        let witness: ScopeWitness
        var body: some View {
            ResizableSections(id: "scope-fixture", project: project, sections: [
                .init(id: "content", title: "Content", minHeight: 80, defaultFraction: 1,
                      collapsible: false, content: { _ in
                    AnyView(ScopeProbe(project: project, witness: witness))
                }),
            ], store: store)
        }
    }
    private struct EnvironmentProbe: View {
        let witness: EnvironmentWitness
        @AppStorage("fixture.resizable.preference") private var stored = "source-default"
        @Environment(\.isEnabled) private var enabled
        @Environment(\.layoutDirection) private var direction
        @Environment(\.controlSize) private var size
        var body: some View {
            let _ = {
                witness.stored = stored; witness.enabled = enabled
                witness.direction = direction; witness.size = size
            }()
            Text(stored)
        }
    }
    private struct EnvironmentFixture: View {
        let store: ResizableSectionsStore
        let defaults: UserDefaults
        let witness: EnvironmentWitness
        var collapsedWitness: EnvironmentWitness? = nil
        var disabled = true
        var body: some View {
            ResizableSections(id: "environment", project: "fixture", sections: [
                .init(id: "content", title: "Content", minHeight: 80, defaultFraction: 1,
                      collapsible: true, content: { _ in AnyView(EnvironmentProbe(witness: witness)) },
                      collapsedContent: { _ in AnyView(EnvironmentProbe(witness: collapsedWitness ?? witness)) }),
                .init(id: "other", title: "Other", minHeight: 80, defaultFraction: 1,
                      collapsible: false, content: { _ in AnyView(Text("Other content")) }),
            ], store: store)
            .defaultAppStorage(defaults)
            .disabled(disabled)
            .environment(\.layoutDirection, .rightToLeft)
            .controlSize(.small)
        }
    }
    private struct ContentWitness: View {
        let witness: Witness
        let text: String
        var body: some View {
            let _ = { witness.bodies += 1 }()
            Text(text).frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }
    private struct Fixture: View {
        let store: ResizableSectionsStore
        let witness: Witness
        var project = "fixture-a"
        var text = "Initial content"
        var policy: ResizableSections.Policy = .standard
        var body: some View {
            ResizableSections(id: "fixture", project: project, sections: [
                .init(id: "news", title: "News", minHeight: 101, collapsedHeight: 48,
                      defaultFraction: 0.5, collapsible: true, revision: text, content: { layout in
                    witness.builds += 1
                    witness.allocationHeights["news"] = layout.height
                    return AnyView(ContentWitness(witness: witness, text: text))
                }),
                .init(id: "content", title: "Content", minHeight: 80,
                      defaultFraction: 0.5, collapsible: false, revision: text, content: { layout in
                    witness.builds += 1
                    witness.allocationHeights["content"] = layout.height
                    return AnyView(ContentWitness(witness: witness, text: text))
                }),
            ], store: store, policy: policy)
        }
    }
    private struct ReorderFixture: View {
        let store: ResizableSectionsStore
        let ids: [String]
        var body: some View {
            ResizableSections(id: "reorder-fixture", project: "fixture", sections: ids.map { id in
                .init(id: id, title: id, minHeight: 80, defaultFraction: 1,
                      collapsible: true, revision: id, content: { _ in AnyView(Text(id)) })
            }, store: store)
        }
    }
    private var suite: String!
    private var defaults: CountingDefaults!
    private var store: ResizableSectionsStore!
    private var windows: [NSWindow] = []

    override func setUp() {
        super.setUp()
        _ = NSApplication.shared
        suite = "commandem-resizable-hosted-\(UUID().uuidString)"
        defaults = CountingDefaults(suiteName: suite)
        store = ResizableSectionsStore(defaults: defaults)
    }
    override func tearDown() {
        for window in windows { window.contentView = nil; window.orderOut(nil); window.close() }
        windows = []
        store.reset() // A queued fixture write cannot restore values after cleanup.
        do { try flushStore() }
        catch { XCTFail("INVALID_RESIZABLE_TEARDOWN: private store did not drain after reset: \(error)") }
        defaults.removePersistentDomain(forName: suite)
        store = nil
        defaults = nil
        super.tearDown()
    }

    private func mount<V: View>(_ fixture: V, height: CGFloat = 600) -> NSHostingView<V> {
        let host = NSHostingView(rootView: fixture)
        host.frame = NSRect(x: 0, y: 0, width: 520, height: height)
        let window = NonKeyWindow(contentRect: host.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        window.setFrameOrigin(NSPoint(x: -10_000, y: -10_000))
        window.orderFront(nil)
        host.layoutSubtreeIfNeeded()
        windows.append(window)
        return host
    }
    private func native(in view: NSView) -> ResizableSectionsNativeView? {
        if let split = view as? ResizableSectionsNativeView { return split }
        return view.subviews.lazy.compactMap { self.native(in: $0) }.first
    }
    // Keep AppKit fixture ownership synchronous; async window-owning XCTest
    // methods trigger the toolchain lifecycle issue documented by
    // ChatHeaderUsageHoverTests. The healthy observation bound remains 3s.
    private func ready(_ condition: () -> Bool,
                       failure: String = "INVALID_RESIZABLE_OBSERVER: mounted provider did not reach its precondition",
                       file: StaticString = #filePath, line: UInt = #line) throws {
        let deadline = Date().addingTimeInterval(3)
        while Date() < deadline {
            if condition() { return }
            RunLoop.main.run(until: min(deadline, Date().addingTimeInterval(0.01)))
        }
        if condition() { return }
        XCTFail(failure, file: file, line: line)
        throw NSError(domain: "ResizableSectionsHostedTests", code: 1)
    }
    // Only the backend drain crosses an async boundary. This task captures the
    // private store and completion flag, never the fixture, window, or test case.
    // Cancellation bounds the observer; it cannot interrupt already-queued I/O.
    private func flushStore(file: StaticString = #filePath, line: UInt = #line) throws {
        let store = try XCTUnwrap(store, file: file, line: line)
        var completed = false
        let task = Task { @MainActor in
            guard !Task.isCancelled else { return }
            await store.flushForTesting()
            guard !Task.isCancelled else { return }
            completed = true
        }
        defer { task.cancel() }
        try ready({ completed }, failure: "INVALID_RESIZABLE_FLUSH: private store did not drain within 3s",
                  file: file, line: line)
    }
    private func mouse(_ type: NSEvent.EventType, in handle: ResizableSectionDividerHandle,
                       y: CGFloat, clicks: Int = 1) throws -> NSEvent {
        let window = try XCTUnwrap(handle.window)
        let point = handle.convert(NSPoint(x: handle.bounds.midX, y: y), to: nil)
        return try XCTUnwrap(NSEvent.mouseEvent(with: type, location: point,
            modifierFlags: [], timestamp: 0, windowNumber: window.windowNumber,
            context: nil, eventNumber: 0, clickCount: clicks, pressure: 1))
    }

    func testNativeDragChangesFramesWithoutBuildingContentOrWritingUntilMouseUp() throws {
        let witness = Witness()
        let host = mount(Fixture(store: store, witness: witness))
        try ready { self.native(in: host)?.isLoading == false && witness.bodies > 0 }
        let split = try XCTUnwrap(native(in: host))
        let handle = try XCTUnwrap(split.dividerHandle(at: 0))
        let initial = split.sectionFrames
        let builds = witness.builds, bodies = witness.bodies
        handle.mouseDown(with: try mouse(.leftMouseDown, in: handle, y: handle.bounds.midY))
        for _ in 0..<40 {
            handle.mouseDragged(with: try mouse(.leftMouseDragged, in: handle, y: handle.bounds.midY + 1))
            split.layoutSubtreeIfNeeded()
        }
        XCTAssertNotEqual(split.sectionFrames[0].height, initial[0].height,
                          "The native move must reach actual section frames")
        XCTAssertEqual(witness.builds, builds, "Native drag must not reassign SwiftUI roots")
        try flushStore()
        XCTAssertEqual(defaults.writes, 0, "Dragging is not a persistence boundary")
        handle.mouseUp(with: try mouse(.leftMouseUp, in: handle, y: handle.bounds.midY))
        try flushStore()
        XCTAssertEqual(defaults.writes, 1, "One completed changed drag writes once")
        try ready { witness.builds > builds }
        XCTAssertLessThanOrEqual(witness.bodies - bodies, 6,
                                 "Forty native moves must not produce forty SwiftUI body evaluations")
        let beforeInputChange = witness.bodies
        host.rootView = Fixture(store: store, witness: witness, text: "Changed content")
        try ready { witness.bodies > beforeInputChange }
    }

    func testActualKeyboardAndAccessibilityActionsResizeAndResetDivider() throws {
        let host = mount(Fixture(store: store, witness: Witness()))
        try ready { self.native(in: host)?.isLoading == false }
        let split = try XCTUnwrap(native(in: host))
        let handle = try XCTUnwrap(split.dividerHandle(at: 0))
        let initial = split.sectionFrames[0].height
        XCTAssertEqual(handle.accessibilityRole(), .splitter)
        XCTAssertNotNil(handle.accessibilityMinValue() as? Double)
        XCTAssertNotNil(handle.accessibilityMaxValue() as? Double)
        XCTAssertEqual(split.accessibilityChildren()?.compactMap { $0 as? ResizableSectionDividerHandle }.count, 1)
        XCTAssertTrue(handle.accessibilityPerformIncrement())
        XCTAssertGreaterThan(split.sectionFrames[0].height, initial)
        XCTAssertTrue(handle.accessibilityPerformDecrement())
        let key = try XCTUnwrap(NSEvent.keyEvent(with: .keyDown, location: .zero,
            modifierFlags: [], timestamp: 0, windowNumber: try XCTUnwrap(handle.window).windowNumber,
            context: nil, characters: "\u{F701}", charactersIgnoringModifiers: "\u{F701}",
            isARepeat: false, keyCode: 125))
        handle.keyDown(with: key)
        XCTAssertGreaterThan(split.sectionFrames[0].height, initial)
        let keyUp = try XCTUnwrap(NSEvent.keyEvent(with: .keyUp, location: .zero,
            modifierFlags: [], timestamp: 0, windowNumber: try XCTUnwrap(handle.window).windowNumber,
            context: nil, characters: "\u{F701}", charactersIgnoringModifiers: "\u{F701}",
            isARepeat: false, keyCode: 125))
        handle.keyUp(with: keyUp)
        handle.setAccessibilityValue(NSNumber(value: 65))
        XCTAssertGreaterThan(split.sectionFrames[0].height, initial)
        let home = try XCTUnwrap(NSEvent.keyEvent(with: .keyDown, location: .zero,
            modifierFlags: [], timestamp: 0, windowNumber: try XCTUnwrap(handle.window).windowNumber,
            context: nil, characters: "\u{F729}", charactersIgnoringModifiers: "\u{F729}",
            isARepeat: false, keyCode: 115))
        handle.keyDown(with: home)
        XCTAssertEqual(split.sectionFrames[0].height, initial, accuracy: 0.5)
        XCTAssertTrue(handle.accessibilityPerformIncrement())
        handle.mouseDown(with: try mouse(.leftMouseDown, in: handle, y: handle.bounds.midY, clicks: 2))
        XCTAssertEqual(split.sectionFrames[0].height, initial, accuracy: 0.5)
    }

    func testParentRevisionDuringDragKeepsCommittedBudgetUntilMouseUp() throws {
        let witness = Witness()
        let host = mount(Fixture(store: store, witness: witness))
        try ready { self.native(in: host)?.isLoading == false && witness.allocationHeights["news"] != nil }
        let split = try XCTUnwrap(native(in: host))
        let handle = try XCTUnwrap(split.dividerHandle(at: 0))
        let originalBudget = try XCTUnwrap(witness.allocationHeights["news"])
        let originalBuilds = witness.builds
        handle.mouseDown(with: try mouse(.leftMouseDown, in: handle, y: handle.bounds.midY))
        handle.mouseDragged(with: try mouse(.leftMouseDragged, in: handle, y: handle.bounds.midY + 40))
        XCTAssertGreaterThan(split.sectionFrames[0].height, originalBudget)
        host.rootView = Fixture(store: store, witness: witness, text: "Parent update during drag")
        host.layoutSubtreeIfNeeded()
        try ready { witness.builds > originalBuilds }
        XCTAssertEqual(witness.allocationHeights["news"], originalBudget,
                       "A real parent update may rebuild text but must retain the committed allocation")
        try flushStore()
        XCTAssertEqual(defaults.writes, 0)
        handle.mouseUp(with: try mouse(.leftMouseUp, in: handle, y: handle.bounds.midY))
        XCTAssertEqual(try XCTUnwrap(witness.allocationHeights["news"]), split.sectionFrames[0].height, accuracy: 0.5)
        XCTAssertGreaterThan(try XCTUnwrap(witness.allocationHeights["news"]), originalBudget)
        try flushStore()
        XCTAssertEqual(defaults.writes, 1)
    }

    func testMatchedPerTickInvalidationControlCanDetectBodyStorm() throws {
        let witness = Witness()
        let host = mount(Fixture(store: store, witness: witness))
        try ready { self.native(in: host)?.isLoading == false && witness.bodies > 0 }
        let split = try XCTUnwrap(native(in: host))
        let handle = try XCTUnwrap(split.dividerHandle(at: 0))
        let initial = split.sectionFrames[0].height
        let before = witness.bodies
        handle.mouseDown(with: try mouse(.leftMouseDown, in: handle, y: handle.bounds.midY))
        for tick in 0..<40 {
            handle.mouseDragged(with: try mouse(.leftMouseDragged, in: handle, y: handle.bounds.midY + 1))
            let previous = witness.bodies
            // Deliberately invalidating control: the same forty real native
            // moves, but with a genuine content change on EVERY move.
            host.rootView = Fixture(store: store, witness: witness, text: "Control tick \(tick)")
            host.layoutSubtreeIfNeeded()
            try ready { witness.bodies > previous }
        }
        XCTAssertNotEqual(split.sectionFrames[0].height, initial)
        XCTAssertGreaterThanOrEqual(witness.bodies - before, 40,
                                    "The body observer must discriminate an intentionally invalidating arm")
        handle.mouseUp(with: try mouse(.leftMouseUp, in: handle, y: handle.bounds.midY))
    }

    func testKeyboardRepeatsWriteOnceAtKeyUp() throws {
        let host = mount(Fixture(store: store, witness: Witness()))
        try ready { self.native(in: host)?.isLoading == false }
        let split = try XCTUnwrap(native(in: host))
        let handle = try XCTUnwrap(split.dividerHandle(at: 0))
        let window = try XCTUnwrap(handle.window)
        for repeatIndex in 0..<4 {
            let key = try XCTUnwrap(NSEvent.keyEvent(with: .keyDown, location: .zero,
                modifierFlags: [], timestamp: 0, windowNumber: window.windowNumber, context: nil,
                characters: "\u{F701}", charactersIgnoringModifiers: "\u{F701}",
                isARepeat: repeatIndex > 0, keyCode: 125))
            handle.keyDown(with: key)
        }
        try flushStore()
        XCTAssertEqual(defaults.writes, 0)
        let keyUp = try XCTUnwrap(NSEvent.keyEvent(with: .keyUp, location: .zero,
            modifierFlags: [], timestamp: 0, windowNumber: window.windowNumber, context: nil,
            characters: "\u{F701}", charactersIgnoringModifiers: "\u{F701}",
            isARepeat: false, keyCode: 125))
        handle.keyUp(with: keyUp)
        try flushStore()
        XCTAssertEqual(defaults.writes, 1)
    }

    func testKeyboardFocusTransferCommitsBeforeKeyUpAndLateKeyUpDoesNotWriteAgain() throws {
        let witness = Witness()
        let host = mount(Fixture(store: store, witness: witness))
        try ready { self.native(in: host)?.isLoading == false && witness.bodies > 0 }
        let split = try XCTUnwrap(native(in: host))
        let handle = try XCTUnwrap(split.dividerHandle(at: 0))
        let window = try XCTUnwrap(handle.window)
        XCTAssertFalse(window.isKeyWindow)
        XCTAssertTrue(window.makeFirstResponder(handle))
        XCTAssertTrue(window.firstResponder === handle)
        let initialHeight = split.sectionFrames[0].height
        let builds = witness.builds
        let key = try XCTUnwrap(NSEvent.keyEvent(with: .keyDown, location: .zero,
            modifierFlags: [], timestamp: 0, windowNumber: window.windowNumber, context: nil,
            characters: "\u{F701}", charactersIgnoringModifiers: "\u{F701}",
            isARepeat: false, keyCode: 125))
        handle.keyDown(with: key)
        XCTAssertGreaterThan(split.sectionFrames[0].height, initialHeight)
        XCTAssertEqual(witness.builds, builds)
        try flushStore()
        XCTAssertEqual(defaults.writes, 0)
        let target = FocusTarget(frame: NSRect(x: 0, y: 0, width: 10, height: 10))
        host.addSubview(target)
        XCTAssertTrue(window.makeFirstResponder(target), "The owned window must really transfer focus")
        XCTAssertTrue(window.firstResponder === target)
        try flushStore()
        XCTAssertEqual(defaults.writes, 1)
        XCTAssertGreaterThan(witness.builds, builds, "Focus loss must finalize the content budget too")
        let committed = split.states
        let lateKeyUp = try XCTUnwrap(NSEvent.keyEvent(with: .keyUp, location: .zero,
            modifierFlags: [], timestamp: 0, windowNumber: window.windowNumber, context: nil,
            characters: "\u{F701}", charactersIgnoringModifiers: "\u{F701}",
            isARepeat: false, keyCode: 125))
        handle.keyUp(with: lateKeyUp)
        try flushStore()
        XCTAssertEqual(defaults.writes, 1, "A late keyUp cannot finish the same resize twice")
        XCTAssertEqual(split.states, committed)
    }

    func testRetainedDividerCannotActOnReplacementPairAfterReorderOrRemoval() throws {
        let host = mount(ReorderFixture(store: store, ids: ["first", "second", "third"]))
        try ready { self.native(in: host)?.isLoading == false }
        let split = try XCTUnwrap(native(in: host))
        let old = try XCTUnwrap(split.dividerHandle(at: 0))
        let oldActions = try XCTUnwrap(old.accessibilityCustomActions())
        let window = try XCTUnwrap(old.window)

        func exerciseRetained(_ handle: ResizableSectionDividerHandle,
                              actions: [NSAccessibilityCustomAction]) throws {
            XCTAssertFalse(handle.acceptsFirstResponder)
            XCTAssertFalse(handle.isAccessibilityElement())
            XCTAssertFalse(handle.isAccessibilityEnabled())
            XCTAssertFalse(handle.accessibilityPerformIncrement())
            XCTAssertFalse(handle.accessibilityPerformDecrement())
            handle.setAccessibilityValue(NSNumber(value: 65))
            XCTAssertNil(handle.accessibilityCustomActions())
            for action in actions { XCTAssertFalse(action.handler?() ?? false) }
            for type in [NSEvent.EventType.leftMouseDown, .leftMouseDragged, .leftMouseUp] {
                let event = try XCTUnwrap(NSEvent.mouseEvent(with: type, location: NSPoint(x: 10, y: 100),
                    modifierFlags: [], timestamp: 0, windowNumber: window.windowNumber,
                    context: nil, eventNumber: 0, clickCount: 1, pressure: 1))
                switch type {
                case .leftMouseDown: handle.mouseDown(with: event)
                case .leftMouseDragged: handle.mouseDragged(with: event)
                default: handle.mouseUp(with: event)
                }
            }
            for code in [UInt16(125), 115, 49, 53] {
                let event = try XCTUnwrap(NSEvent.keyEvent(with: .keyDown, location: .zero,
                    modifierFlags: [], timestamp: 0, windowNumber: window.windowNumber, context: nil,
                    characters: "", charactersIgnoringModifiers: "", isARepeat: false, keyCode: code))
                handle.keyDown(with: event)
            }
            let keyUp = try XCTUnwrap(NSEvent.keyEvent(with: .keyUp, location: .zero,
                modifierFlags: [], timestamp: 0, windowNumber: window.windowNumber, context: nil,
                characters: "", charactersIgnoringModifiers: "", isARepeat: false, keyCode: 125))
            handle.keyUp(with: keyUp)
        }

        host.rootView = ReorderFixture(store: store, ids: ["second", "first", "third"])
        host.layoutSubtreeIfNeeded()
        try ready { split.dividerHandle(at: 0) !== old && !split.isLoading }
        XCTAssertNil(old.superview)
        let reorderedFrames = split.sectionFrames, reorderedStates = split.states
        let writes = defaults.writes
        try exerciseRetained(old, actions: oldActions)
        try flushStore()
        XCTAssertEqual(split.sectionFrames, reorderedFrames)
        XCTAssertEqual(split.states, reorderedStates)
        XCTAssertEqual(defaults.writes, writes)

        let replacement = try XCTUnwrap(split.dividerHandle(at: 0))
        let replacementActions = try XCTUnwrap(replacement.accessibilityCustomActions())
        XCTAssertTrue(replacement.accessibilityPerformIncrement(), "The current replacement must remain usable")
        try flushStore()
        XCTAssertNotEqual(split.sectionFrames, reorderedFrames)
        XCTAssertEqual(defaults.writes, writes + 1)

        host.rootView = ReorderFixture(store: store, ids: ["third"])
        host.layoutSubtreeIfNeeded()
        try ready { split.dividerHandle(at: 0) == nil && !split.isLoading }
        let removedFrames = split.sectionFrames, removedStates = split.states
        let removedWrites = defaults.writes
        try exerciseRetained(replacement, actions: replacementActions)
        try flushStore()
        XCTAssertEqual(split.sectionFrames, removedFrames)
        XCTAssertEqual(split.states, removedStates)
        XCTAssertEqual(defaults.writes, removedWrites)
    }

    func testIndependentHostsInheritPrivateDefaultsAndParentEnvironment() throws {
        defaults.set("private-fixture-value", forKey: "fixture.resizable.preference")
        let witness = EnvironmentWitness()
        let collapsed = EnvironmentWitness()
        let host = mount(EnvironmentFixture(store: store, defaults: defaults, witness: witness,
                                            collapsedWitness: collapsed))
        try ready { self.native(in: host)?.isLoading == false && witness.stored != nil }
        XCTAssertEqual(witness.stored, "private-fixture-value",
                       "Dropping defaultAppStorage must fail instead of reading the user's standard suite")
        XCTAssertEqual(witness.enabled, false)
        XCTAssertEqual(witness.direction, .rightToLeft)
        XCTAssertEqual(witness.size, .small)
        let split = try XCTUnwrap(native(in: host))
        let handle = try XCTUnwrap(split.dividerHandle(at: 0))
        let frames = split.sectionFrames
        XCTAssertFalse(handle.isAccessibilityEnabled())
        XCTAssertFalse(handle.accessibilityPerformIncrement())
        handle.setAccessibilityValue(NSNumber(value: 65))
        handle.mouseDown(with: try mouse(.leftMouseDown, in: handle, y: handle.bounds.midY))
        handle.mouseDragged(with: try mouse(.leftMouseDragged, in: handle, y: handle.bounds.midY + 20))
        handle.mouseUp(with: try mouse(.leftMouseUp, in: handle, y: handle.bounds.midY))
        XCTAssertEqual(split.sectionFrames, frames, "Disabled native actions must be inert too")
        host.rootView = EnvironmentFixture(store: store, defaults: defaults, witness: witness,
                                           collapsedWitness: collapsed, disabled: false)
        host.layoutSubtreeIfNeeded()
        try ready { split.canAdjustDividers }
        XCTAssertTrue(split.toggleSection(at: 0))
        try ready { collapsed.stored == "private-fixture-value" && collapsed.enabled == true }
        XCTAssertEqual(collapsed.direction, .rightToLeft)
        XCTAssertEqual(collapsed.size, .small)
        try flushStore()
    }

    func testProjectScopeResetsChildStateWhileKeepingNativeHostIdentity() throws {
        let witness = ScopeWitness()
        let host = mount(ScopeFixture(store: store, project: "fixture-a", witness: witness))
        try ready { self.native(in: host)?.isLoading == false && witness.last == "fixture-a" }
        let split = try XCTUnwrap(native(in: host))
        let firstHost = try XCTUnwrap(split.arrangedSubviews.first)
        host.rootView = ScopeFixture(store: store, project: "fixture-b", witness: witness)
        host.layoutSubtreeIfNeeded()
        try ready { witness.last == "fixture-b" && split.isLoading == false }
        XCTAssertTrue(firstHost === split.arrangedSubviews.first,
                      "Project identity resets child SwiftUI state without replacing the native viewport")
    }

    func testCollapsedSectionRetainsHeaderAndCanRestore() throws {
        let host = mount(Fixture(store: store, witness: Witness()))
        try ready { self.native(in: host)?.isLoading == false }
        let split = try XCTUnwrap(native(in: host))
        let expandedStates = split.states
        let expandedHeights = split.sectionFrames.map(\.height)
        XCTAssertTrue(split.toggleSection(at: 0), "The actual section must collapse")
        XCTAssertTrue(split.states[0].collapsed)
        XCTAssertEqual(split.sectionFrames[0].height, 48, accuracy: 0.5)
        let restore = try XCTUnwrap(split.restoreButton(at: 0), "Collapsed header must expose its restore action")
        XCTAssertFalse(restore.isHidden)
        XCTAssertTrue(restore.isEnabled)
        XCTAssertTrue(restore.window === host.window && host.window != nil)
        // The qualified R7 diagnostic delivered both this action and a native
        // calibration action while accessibilityPerformPress returned false.
        // Exercise it once; state, frames and persisted data witness delivery.
        _ = restore.accessibilityPerformPress()
        XCTAssertFalse(split.states[0].collapsed, "The actual AX action must restore the section")
        XCTAssertGreaterThan(split.sectionFrames[0].height, 48)
        XCTAssertEqual(split.states, expandedStates, "Restore must retain the previous expanded shares")
        XCTAssertEqual(split.sectionFrames.count, expandedHeights.count)
        for (actual, expected) in zip(split.sectionFrames.map(\.height), expandedHeights) {
            XCTAssertEqual(actual, expected, accuracy: 0.0001)
        }
        try flushStore()
        XCTAssertGreaterThan(defaults.writes, 0, "The completed restore must reach the private backend")
        let reloadedStore = ResizableSectionsStore(defaults: defaults)
        var savedStates: [ResizableSectionState]?
        var finishedRead = false
        reloadedStore.load(scope: .init(component: "fixture", project: "fixture-a")) { values in
            savedStates = values
            finishedRead = true
        }
        try ready({ finishedRead }, failure: "INVALID_RESIZABLE_RESTORE_READ: private backend read did not finish")
        withExtendedLifetime(reloadedStore) {}
        XCTAssertEqual(try XCTUnwrap(savedStates, "Restore must persist this exact scope"), split.states)
        XCTAssertFalse(split.toggleSection(at: 1), "Noncollapsible sections must refuse the action")
    }

    func testCompactAndHiddenTiersDoNotOverwriteExpandedChoice() throws {
        let witness = Witness()
        let host = mount(Fixture(store: store, witness: witness, policy: .projectNews))
        try ready { self.native(in: host)?.isLoading == false }
        let split = try XCTUnwrap(native(in: host))
        XCTAssertTrue(try XCTUnwrap(split.dividerHandle(at: 0)).accessibilityPerformIncrement())
        try flushStore()
        let expanded = split.states
        let writes = defaults.writes
        host.frame.size.height = 350
        host.window?.setContentSize(host.frame.size)
        host.layoutSubtreeIfNeeded()
        try ready { split.currentTier == .compact }
        XCTAssertEqual(split.sectionFrames[0].height, 48, accuracy: 0.5)
        XCTAssertFalse(try XCTUnwrap(split.dividerHandle(at: 0)).accessibilityPerformIncrement())
        host.frame.size.height = 240
        host.window?.setContentSize(host.frame.size)
        host.layoutSubtreeIfNeeded()
        try ready { split.currentTier == .hidden }
        XCTAssertTrue(split.arrangedSubviews[0].isHidden)
        host.frame.size.height = 600
        host.window?.setContentSize(host.frame.size)
        host.layoutSubtreeIfNeeded()
        try ready { split.currentTier == .expanded }
        XCTAssertEqual(split.states, expanded)
        try flushStore()
        XCTAssertEqual(defaults.writes, writes, "Window tier changes must preserve the expanded preference")
    }
}
