import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Owner report (2026-10-29): "the resizable sections like project news? i
/// drag to resize, then release and it snaps back." The existing hosted
/// tests (ResizableSectionsHostedTests) drive a synthetic Fixture whose
/// content closures never remount the HOST ITSELF mid-drag or right after
/// release; the adoption tests drive only `accessibilityPerformIncrement`,
/// never a real mouseDown/mouseDragged-many-times/mouseUp sequence against
/// the REAL Roadmap Glance adopter. The resizable-sections design doc
/// (docs/design-resizable-sections.md) explicitly records that its own
/// "drag-storm probe" and "Roadmap news soak" acceptance criteria were
/// UNRUN at landing time -- exactly the class of load this test supplies:
/// a real drag against the real adopter, interleaved with the kind of
/// rootView reassignment IsolatedHost performs on a genuine key change
/// (chatGen/accent/themeGen ticking, a project's own data refreshing).
@MainActor
final class ResizableSectionsDragReleaseTests: XCTestCase {
    private final class NonKeyWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }

    private var suite: String!
    private var defaults: UserDefaults!
    private var store: ResizableSectionsStore!
    private var root: URL!
    private var previousDefaults: UserDefaults?
    private var previousHome: String?
    private var previousSupport: String?
    private var windows: [NSWindow] = []
    private var model: CommandemModel!
    private var sessions: ProjectNewsSessions!
    private let project = "resizable-drag-release-fixture"

    override func setUp() {
        super.setUp()
        _ = NSApplication.shared
        suite = "commandem-resizable-dragrelease-\(UUID().uuidString)"
        defaults = UserDefaults(suiteName: suite)
        store = ResizableSectionsStore(defaults: defaults)
        root = FileManager.default.temporaryDirectory.appendingPathComponent(suite)
        try? FileManager.default.createDirectory(at: root, withIntermediateDirectories: true,
            attributes: [.posixPermissions: 0o700])
        previousDefaults = TestPrefsOverride.active
        previousHome = ProcessInfo.processInfo.environment["COMMANDEM_HOME"]
        previousSupport = ProcessInfo.processInfo.environment["COMMANDEM_SUPPORT_DIR"]
        TestPrefsOverride.active = defaults
        setenv("COMMANDEM_HOME", root.path, 1)
        setenv("COMMANDEM_SUPPORT_DIR", root.path, 1)
        defaults.set("list", forKey: "commandem.roadmapPhaseView")
        model = CommandemModel(
            notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = nil
        sessions = ProjectNewsSessions { executable, _ in
            ProjectNewsReader(executable: executable, runner: { _, _, _ in .refused(.cancelled) })
        }
    }

    override func tearDown() {
        for window in windows { window.contentView = nil; window.orderOut(nil); window.close() }
        windows = []
        store.reset()
        TestPrefsOverride.active = previousDefaults
        if let previousHome { setenv("COMMANDEM_HOME", previousHome, 1) } else { unsetenv("COMMANDEM_HOME") }
        if let previousSupport { setenv("COMMANDEM_SUPPORT_DIR", previousSupport, 1) } else { unsetenv("COMMANDEM_SUPPORT_DIR") }
        defaults.removePersistentDomain(forName: suite)
        try? FileManager.default.removeItem(at: root)
        store = nil
        defaults = nil
        model = nil
        sessions = nil
        super.tearDown()
    }

    private func makeGlanceView() -> AnyView {
        let configuration = ProjectNewsViewConfiguration(sessions: sessions, visibility: .attachedForTesting)
        let preview = RoadmapPreview(missions: [
            RoadmapMission(title: "Drag-release fixture witness", status: "now",
                note: "Synthetic.", campaign: nil),
        ], passed: 1, total: 1, failing: [], next: "Synthetic next action")
        let view = RoadmapGlanceView(project: project, model: model, onClose: {}, onOpenFull: {},
            preview: preview, newsConfiguration: configuration, sectionsStore: store)
        return AnyView(view.defaultAppStorage(defaults).environment(\.accessibilityEnabled, true))
    }

    /// The FULL Roadmap tab's "roadmap.full" adopter -- a distinct scope and
    /// minHeight (109, not 101) from the Glance companion above.
    private func makeFullRoadmapView() -> AnyView {
        let configuration = ProjectNewsViewConfiguration(sessions: sessions, visibility: .attachedForTesting)
        let preview = RoadmapPreview(missions: [
            RoadmapMission(title: "Drag-release fixture witness", status: "now",
                note: "Synthetic.", campaign: nil),
        ], passed: 1, total: 1, failing: [], next: "Synthetic next action")
        let view = RoadmapView(project: project, model: model, preview: preview,
            newsConfiguration: configuration, sectionsStore: store)
        return AnyView(view.defaultAppStorage(defaults).environment(\.accessibilityEnabled, true))
    }

    private func mount(height: CGFloat = 800, view: AnyView? = nil) -> NSHostingView<AnyView> {
        let host = NSHostingView(rootView: view ?? makeGlanceView())
        host.frame = NSRect(x: 0, y: 0, width: 900, height: height)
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

    private func settle(_ host: NSHostingView<AnyView>) {
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.005))
        host.layoutSubtreeIfNeeded()
    }

    private func ready(_ host: NSHostingView<AnyView>, _ condition: () -> Bool,
                       failure: String = "INVALID_DRAGRELEASE_OBSERVER: precondition never reached",
                       file: StaticString = #filePath, line: UInt = #line) throws {
        let deadline = Date().addingTimeInterval(3)
        while Date() < deadline {
            settle(host)
            if condition() { return }
        }
        if condition() { return }
        XCTFail(failure, file: file, line: line)
        throw NSError(domain: "ResizableSectionsDragReleaseTests", code: 1)
    }

    private func mouse(_ type: NSEvent.EventType, in handle: ResizableSectionDividerHandle,
                       y: CGFloat) throws -> NSEvent {
        let window = try XCTUnwrap(handle.window)
        let point = handle.convert(NSPoint(x: handle.bounds.midX, y: y), to: nil)
        return try XCTUnwrap(NSEvent.mouseEvent(with: type, location: point,
            modifierFlags: [], timestamp: 0, windowNumber: window.windowNumber,
            context: nil, eventNumber: 0, clickCount: 1, pressure: 1))
    }

    /// RED-FIRST: a real drag against the real "Project news" adopter, with a
    /// genuine mid-drag rootView reassignment (what IsolatedHost performs on
    /// a key change -- chatGen/accent/themeGen, or any ordinary SwiftUI
    /// re-render of RoadmapGlanceView's own body) interleaved between
    /// mouseDragged ticks. If the native divider mechanism is sound, the
    /// section committed to the dragged height survives both the
    /// in-progress reassignment AND the eventual mouseUp -- it must never
    /// revert to the pre-drag default.
    func testDragThenReleaseSurvivesAMidDragRootViewReassignment() throws {
        let host = mount()
        try ready(host) { self.native(in: host)?.isLoading == false }
        let split = try XCTUnwrap(native(in: host))
        let handle = try XCTUnwrap(split.dividerHandle(at: 0))
        let before = split.sectionFrames[0].height

        handle.mouseDown(with: try mouse(.leftMouseDown, in: handle, y: handle.bounds.midY))
        for tick in 0..<20 {
            handle.mouseDragged(with: try mouse(.leftMouseDragged, in: handle, y: handle.bounds.midY + 3))
            // The real app reassigns rootView on an IsolatedHost key change
            // (ChatIdentityMemo generation bumps, accent/theme changes) WHILE
            // a drag can still be in flight -- this is the load class the
            // resizable-sections design doc's own drag-storm probe never
            // actually exercised before landing.
            if tick % 5 == 0 {
                host.rootView = makeGlanceView()
                host.layoutSubtreeIfNeeded()
            }
        }
        let draggedHeight = split.sectionFrames[0].height
        XCTAssertGreaterThan(draggedHeight, before, "The drag must have visibly grown the news section")

        handle.mouseUp(with: try mouse(.leftMouseUp, in: handle, y: handle.bounds.midY))
        settle(host)

        XCTAssertEqual(split.sectionFrames[0].height, draggedHeight, accuracy: 0.5,
            "Releasing the mouse must not revert the dragged height")

        // One further ordinary re-render (identical to what a periodic
        // manifest-watch tick or an unrelated model publish produces) must
        // not silently re-seed the default split either.
        host.rootView = makeGlanceView()
        settle(host)
        XCTAssertEqual(split.sectionFrames[0].height, draggedHeight, accuracy: 0.5,
            "A later ordinary re-render must not snap the committed drag back to the default")
    }

    /// The same scenario, but WITHOUT any mid-drag churn -- the simplest
    /// possible repro of "drag then release", to isolate whether churn is
    /// even necessary to see a revert.
    func testPlainDragThenReleaseKeepsTheDraggedHeight() throws {
        let host = mount()
        try ready(host) { self.native(in: host)?.isLoading == false }
        let split = try XCTUnwrap(native(in: host))
        let handle = try XCTUnwrap(split.dividerHandle(at: 0))
        let before = split.sectionFrames[0].height

        handle.mouseDown(with: try mouse(.leftMouseDown, in: handle, y: handle.bounds.midY))
        handle.mouseDragged(with: try mouse(.leftMouseDragged, in: handle, y: handle.bounds.midY + 60))
        let draggedHeight = split.sectionFrames[0].height
        XCTAssertGreaterThan(draggedHeight, before)
        handle.mouseUp(with: try mouse(.leftMouseUp, in: handle, y: handle.bounds.midY))
        settle(host)
        XCTAssertEqual(split.sectionFrames[0].height, draggedHeight, accuracy: 0.5)

        // Simulate reopening the pane (a fresh NSHostingView root, same
        // store/scope) -- the persisted value from the drag above must be
        // the one a brand-new mount reloads, not the built-in default.
        let reopened = mount()
        try ready(reopened) {
            guard let s = self.native(in: reopened) else { return false }
            return s.isLoading == false && s.sectionFrames[0].height > 0
        }
        let reopenedSplit = try XCTUnwrap(native(in: reopened))
        XCTAssertEqual(reopenedSplit.sectionFrames[0].height, draggedHeight, accuracy: 1.0,
            "Reopening the pane must restore the dragged size, not the built-in 50/50 default")
    }

    /// ResizableSectionsFreshMountDiagnostics: the second half of the
    /// content-free instrument the coordinator asked for (2026-10-29). It
    /// must fire exactly once per genuinely NEW native-view instance (a
    /// fresh mount), never on an ordinary re-render of an EXISTING one
    /// (rootView reassignment, a drag, a settle tick) -- otherwise the
    /// counter would be noise, not evidence.
    func testFreshMountDiagnosticFiresOncePerNewInstanceNeverOnOrdinaryChurn() throws {
        ResizableSectionsFreshMountDiagnostics.resetForTesting()
        let host = mount()
        try ready(host) { self.native(in: host)?.isLoading == false }
        XCTAssertEqual(ResizableSectionsFreshMountDiagnostics.countForTesting, 1,
                       "the first mount of a brand-new instance must count once")

        // Ordinary churn against the SAME instance: a rootView reassignment
        // (what IsolatedHost performs on an unrelated key change), a settle
        // tick, and a real drag -- none of these create a new NSView.
        host.rootView = makeGlanceView()
        settle(host)
        let split = try XCTUnwrap(native(in: host))
        let handle = try XCTUnwrap(split.dividerHandle(at: 0))
        handle.mouseDown(with: try mouse(.leftMouseDown, in: handle, y: handle.bounds.midY))
        handle.mouseDragged(with: try mouse(.leftMouseDragged, in: handle, y: handle.bounds.midY + 40))
        handle.mouseUp(with: try mouse(.leftMouseUp, in: handle, y: handle.bounds.midY))
        settle(host)
        XCTAssertEqual(ResizableSectionsFreshMountDiagnostics.countForTesting, 1,
                       "ordinary re-renders and a real drag against the SAME instance must not recount")

        // A genuinely new mount (simulating a real remount, e.g. the
        // companion-flicker hypothesis) must count again.
        _ = mount()
        try ready(host) { ResizableSectionsFreshMountDiagnostics.countForTesting == 2 }
    }

    /// EXPLORATORY (not a doctrine claim): dragging the news section SMALLER
    /// by a modest amount, released just above its 101pt minHeight, must
    /// settle near the cursor -- not jump straight to the 48pt collapsed
    /// strip (a "snap" the owner could describe the same way).
    func testShrinkingNewsBySmallAmountDoesNotJumpToCollapsed() throws {
        let host = mount()
        try ready(host) { self.native(in: host)?.isLoading == false }
        let split = try XCTUnwrap(native(in: host))
        let handle = try XCTUnwrap(split.dividerHandle(at: 0))
        let before = split.sectionFrames[0].height

        handle.mouseDown(with: try mouse(.leftMouseDown, in: handle, y: handle.bounds.midY))
        // Move the divider UP by just enough to still leave news above its
        // 101pt floor (before is ~400pt at an 800pt host height).
        handle.mouseDragged(with: try mouse(.leftMouseDragged, in: handle, y: handle.bounds.midY - 50))
        let mid = split.sectionFrames[0].height
        XCTAssertLessThan(mid, before)
        XCTAssertGreaterThan(mid, 101, "This move must stay above the declared minHeight")
        handle.mouseUp(with: try mouse(.leftMouseUp, in: handle, y: handle.bounds.midY))
        settle(host)
        XCTAssertEqual(split.sectionFrames[0].height, mid, accuracy: 0.5,
            "A shrink that never crossed minHeight must not jump to the collapsed strip")
    }

    /// Same repro, but against the FULL Roadmap tab's "roadmap.full" adopter
    /// (owner's literal words were "the Roadmap pane's Project news region" --
    /// cover both the Glance companion and the primary-pane full tab, since
    /// they are separate scopes/instances of the same mechanism).
    func testFullRoadmapDragThenReleaseKeepsTheDraggedHeight() throws {
        let host = mount(view: makeFullRoadmapView())
        try ready(host) { self.native(in: host)?.isLoading == false }
        let split = try XCTUnwrap(native(in: host))
        let handle = try XCTUnwrap(split.dividerHandle(at: 0))
        let before = split.sectionFrames[0].height

        handle.mouseDown(with: try mouse(.leftMouseDown, in: handle, y: handle.bounds.midY))
        handle.mouseDragged(with: try mouse(.leftMouseDragged, in: handle, y: handle.bounds.midY + 60))
        let draggedHeight = split.sectionFrames[0].height
        XCTAssertGreaterThan(draggedHeight, before)
        handle.mouseUp(with: try mouse(.leftMouseUp, in: handle, y: handle.bounds.midY))
        settle(host)
        XCTAssertEqual(split.sectionFrames[0].height, draggedHeight, accuracy: 0.5,
            "Releasing the mouse on the FULL Roadmap tab's divider must not revert the dragged height")

        // A second, SEPARATE drag gesture in the same session: the baseline
        // for interaction #2 must be interaction #1's committed result, not
        // the original pre-drag default.
        handle.mouseDown(with: try mouse(.leftMouseDown, in: handle, y: handle.bounds.midY))
        handle.mouseDragged(with: try mouse(.leftMouseDragged, in: handle, y: handle.bounds.midY - 20))
        let secondDrag = split.sectionFrames[0].height
        handle.mouseUp(with: try mouse(.leftMouseUp, in: handle, y: handle.bounds.midY))
        settle(host)
        XCTAssertEqual(split.sectionFrames[0].height, secondDrag, accuracy: 0.5,
            "A second drag's release must not revert either")
        XCTAssertLessThan(secondDrag, draggedHeight, "The second drag moved the divider up from drag #1's result")
    }
}
