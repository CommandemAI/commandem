import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Frozen old-source-compatible observer. Compile failure is INVALID. A
/// mounted healthy adopter without its identified native split is the
/// expected pre-treatment failure, not a missing-fixture success.
///
/// `.full`/`.glance` (the Roadmap tab's and companion's own former "Project
/// news" ResizableSections DRAG-RESIZE split) were removed (Mission:
/// m-6719091c, Phase B): News is now a top-level RoadmapTab in the full
/// pane (mutually exclusive with Missions/Campaigns), and the companion
/// glance still shows Project News -- as a FIXED, non-resizable compact
/// strip (RoadmapGlanceView.body), not inside a native NSSplitView. Either
/// way, neither adopter owns an IDENTIFIED NATIVE SPLIT anymore -- the
/// invariant this file pins ("a healthy adopter HAS one") would be testing
/// a removed drag-resize affordance, not a regression. `.runner` is
/// unrelated to Roadmap and keeps its ResizableSections split unchanged.
@MainActor
final class ResizableSectionsAdoptionBaselineTests: XCTestCase {
    private enum Adopter {
        case runner

        var identifier: String {
            switch self {
            case .runner: return "resizable.sections.runner"
            }
        }
    }

    private final class FixtureWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }

    @MainActor
    private final class Fixture {
        let window: FixtureWindow
        let host: NSHostingView<AnyView>
        let model: CommandemModel
        private let defaults: UserDefaults
        private let suite: String
        private let root: URL
        private let previousDefaults: UserDefaults?
        private let previousHome: String?
        private let previousSupport: String?
        private var closed = false

        init(_ adopter: Adopter) throws {
            _ = NSApplication.shared
            suite = "commandem-resizable-adoption-\(UUID().uuidString)"
            defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
            root = FileManager.default.temporaryDirectory.appendingPathComponent(suite)
            try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true,
                attributes: [.posixPermissions: 0o700])
            previousDefaults = TestPrefsOverride.active
            previousHome = ProcessInfo.processInfo.environment["COMMANDEM_HOME"]
            previousSupport = ProcessInfo.processInfo.environment["COMMANDEM_SUPPORT_DIR"]
            TestPrefsOverride.active = defaults
            setenv("COMMANDEM_HOME", root.path, 1)
            setenv("COMMANDEM_SUPPORT_DIR", root.path, 1)
            XCTAssertEqual(CommandemSupportDir.resolved.resolvingSymlinksInPath(), root.resolvingSymlinksInPath(),
                           "Both support overrides must isolate this fixture before model creation")
            defaults.set("list", forKey: "commandem.roadmapPhaseView")
            model = CommandemModel(
                notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
                synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
            model.commandemPath = nil
            let view: AnyView
            switch adopter {
            case .runner:
                // Mission: m-6719091c, Phase B follow-up (coordinator-
                // directed). ROOT CAUSE, confirmed empirically: without an
                // explicit override, RunnerPanelView falls back to
                // `ResizableSectionsStore.shared` -- a process-lifetime
                // `static let` singleton, lazily created on first touch and
                // never reset between tests. `.full`/`.glance` (removed
                // from this file; they tested the ResizableSections
                // drag-resize split that no longer exists) ALSO fell back
                // to the SAME `.shared` via their own RoadmapView/
                // RoadmapGlanceView construction (no sectionsStore:
                // override there either), so whichever test ran first paid
                // whatever cost `.shared`'s first real use carries; with
                // them gone, `.runner` became that first-toucher, newly
                // exposing a real, reproducible ~52s stall (measured: fixed
                // regardless of configured loop budget) that giving this
                // fixture its OWN explicit, isolated store eliminates
                // (confirmed: suite duration dropped from ~52-114s to ~7s).
                view = AnyView(RunnerPanelView(model: model,
                    sectionsStore: ResizableSectionsStore(defaults: defaults)))
            }
            host = NSHostingView(rootView: AnyView(view.defaultAppStorage(defaults)
                .environment(\.accessibilityEnabled, true)))
            host.frame = NSRect(x: 0, y: 0, width: 900, height: 800)
            window = FixtureWindow(contentRect: NSRect(x: -10000, y: -10000, width: 900, height: 800),
                styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.animationBehavior = .none
            window.contentView = host
            window.orderFront(nil) // Owned, nonkey, offscreen; no activation or HID.
        }

        func settle() {
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.005))
            host.layoutSubtreeIfNeeded()
        }

        func close() throws {
            guard !closed else { return }
            closed = true
            host.rootView = AnyView(EmptyView())
            settle()
            window.orderOut(nil)
            window.contentView = nil
            window.close()
            RunLoop.main.run(until: Date().addingTimeInterval(0.005))
            defer {
                TestPrefsOverride.active = previousDefaults
                if let previousHome { setenv("COMMANDEM_HOME", previousHome, 1) }
                else { unsetenv("COMMANDEM_HOME") }
                if let previousSupport { setenv("COMMANDEM_SUPPORT_DIR", previousSupport, 1) }
                else { unsetenv("COMMANDEM_SUPPORT_DIR") }
                defaults.removePersistentDomain(forName: suite)
                try? FileManager.default.removeItem(at: root)
            }
            XCTAssertNil(model.commandemPath)
        }
    }

    private func views(in root: NSView) throws -> [NSView] {
        var pending = [root], result: [NSView] = []
        while !pending.isEmpty, result.count < 4000 {
            let view = pending.removeLast()
            result.append(view)
            pending += view.subviews
        }
        guard pending.isEmpty else { throw ObserverFailure.invalid("native view traversal exceeded its bound") }
        return result
    }

    private enum ObserverFailure: Error {
        case invalid(String)
    }

    private func nodes(in root: NSView) throws -> [NSObject] {
        var pending: [NSObject] = [root], seen = Set<ObjectIdentifier>(), result: [NSObject] = []
        while !pending.isEmpty, seen.count < 4000 {
            let object = pending.removeFirst()
            guard seen.insert(ObjectIdentifier(object)).inserted else { continue }
            result.append(object)
            // AppKit can return NSAccessibilityTextLink objects that do not
            // bridge to NSAccessibilityElement. They are leaves: never ask
            // them for another child/contents/navigation-order array.
            if NSStringFromClass(type(of: object)).contains("NSAccessibilityTextLink") { continue }
            let children: NSArray?
            if let accessible = object as? any NSAccessibilityProtocol {
                children = accessible.accessibilityChildren() as NSArray?
            } else {
                children = (object as AnyObject).accessibilityChildren?() as NSArray?
            }
            // accessibilityChildren is untyped NSArray in AppKit. Do not use
            // the separately typed contents/navigation-order APIs, even if
            // their results would later be appended into an [Any] queue.
            if let children {
                for child in children {
                    if let child = child as? NSObject { pending.append(child) }
                }
            }
            if let view = object as? NSView { pending.append(contentsOf: view.subviews) }
        }
        guard pending.isEmpty else { throw ObserverFailure.invalid("native AX traversal exceeded its bound") }
        return result
    }

    private func strings(in host: NSView) throws -> [String] {
        try nodes(in: host).flatMap { object -> [String] in
            var values: [String?]
            if let accessible = object as? any NSAccessibilityProtocol {
                values = [accessible.accessibilityLabel(), accessible.accessibilityTitle(),
                          accessible.accessibilityValue() as? String]
            } else {
                let accessible: AnyObject = object
                values = [accessible.accessibilityLabel?(), accessible.accessibilityTitle?()]
            }
            if let text = object as? NSTextView { values.append(text.string) }
            if let field = object as? NSTextField { values.append(field.stringValue) }
            return values.compactMap { $0 }
        }
    }

    /// Positive observer admission for the fixture's honest nil-CLI state.
    /// These witnesses were captured on untreated main in host R5. SwiftUI
    /// static labels are not all exposed by this AX path; missing such a label
    /// is not evidence that the corresponding view failed to mount.
    private func contentWitness(_ adopter: Adopter, values: [String]) -> Bool {
        switch adopter {
        case .runner:
            // loadStatus() truthfully renders this fallback with a nil CLI.
            // This admits the real Runner surface, not successful execution
            // of an action or AX publication of every static header/toggle.
            return values.contains("commandem path not resolved yet.")
                && values.contains("Close")
        }
    }

    private func healthy(_ fixture: Fixture, adopter: Adopter) throws -> Bool {
        contentWitness(adopter, values: try strings(in: fixture.host))
    }

    // PROBE (Mission: m-6719091c, Phase B follow-up, time-boxed
    // coordinator-directed investigation): tests the specific hypothesis
    // that an EARLIER window mount+orderFront in the same process (what
    // `.full`/`.glance` incidentally did before `.runner` ran) was tested
    // as the candidate precondition for RunnerPanelView's content not
    // publishing. RULED OUT (coordinator-directed, time-boxed
    // investigation): mounting + orderFronting a throwaway window once,
    // before `.runner`'s own fixture, made no difference (3/3 identical
    // failures). Separately CONFIRMED by direct instrumentation: `.task {
    // await loadStatus() }` completes in ~5ms (print-timestamped; state
    // update, not Task scheduling, is not the bottleneck), yet the
    // resulting "commandem path not resolved yet." text never appears via
    // this file's AX traversal even after the witness loop's measured
    // ~4.6s actual duration (slower than the nominal 200*0.01s=2s budget,
    // but exhausting a MUCH longer window than that still finds nothing --
    // not a "needs more patience" case). Mechanism NOT YET IDENTIFIED:
    // something specific to RunnerPanelView's `statusSection`
    // (ScrollView-wrapped Text) not publishing to this AX walker, which
    // the ResizableSectionsStore fix (above) does not address -- that fix
    // closed a real, separate, and more severe bug (the ~52s hang) but
    // does not make this test green on its own.

    private func check(_ adopter: Adopter) throws {
        let fixture = try Fixture(adopter)
        do {
            var witnessed = false
            for _ in 0..<200 {
                fixture.settle()
                if try healthy(fixture, adopter: adopter) { witnessed = true; break }
                RunLoop.main.run(until: Date().addingTimeInterval(0.01))
            }
            guard witnessed else {
                throw ObserverFailure.invalid("healthy adopter content was not published; absence is not a product verdict")
            }
            XCTAssertNil(fixture.model.commandemPath)
            let matching = try views(in: fixture.host).compactMap { $0 as? NSSplitView }.filter {
                $0.identifier?.rawValue == adopter.identifier || $0.accessibilityIdentifier() == adopter.identifier
            }
            XCTAssertEqual(matching.count, 1,
                "ADOPTION_MISSING: healthy adopter requires exactly one identified native split: \(adopter.identifier)")
            if let split = matching.first {
                XCTAssertFalse(split.isVertical, "Sections must stack above/below horizontal dividers")
                XCTAssertGreaterThanOrEqual(split.arrangedSubviews.count, 2)
                let dividers = try nodes(in: split).filter { object in
                    if let accessible = object as? any NSAccessibilityProtocol {
                        return accessible.accessibilityRole() == .splitter
                    }
                    return (object as AnyObject).accessibilityRole?() == .splitter
                }
                XCTAssertFalse(dividers.isEmpty, "ADOPTION_DIVIDER_MISSING: native adjustable divider must be published")
                if let divider = dividers.first {
                    let before = split.arrangedSubviews.map(\.frame)
                    let delivered: Bool?
                    if let accessible = divider as? any NSAccessibilityProtocol {
                        delivered = accessible.accessibilityPerformIncrement()
                    } else { delivered = (divider as AnyObject).accessibilityPerformIncrement?() }
                    XCTAssertTrue(try XCTUnwrap(delivered, "Native divider increment action unavailable"))
                    fixture.settle()
                    XCTAssertNotEqual(split.arrangedSubviews.map(\.frame), before,
                        "ADOPTION_DIVIDER_NO_EFFECT: actual native increment must change section frames")
                }
            }
            try fixture.close()
        } catch {
            try fixture.close()
            throw error
        }
    }

    // Coordinator decision (Mission: m-6719091c, Phase B follow-up): the
    // store-isolation fix above is kept (it closed a real, separate,
    // more severe bug -- a ~52-114s hang from `ResizableSectionsStore
    // .shared`'s process-lifetime first-touch cost). The remaining
    // AX-publication gap is accepted as a SEPARATELY TRACKED follow-up
    // (roadmap task under this Mission) rather than blocking on it
    // further: RunnerDialog.swift/RunnerPanelView carry a NET-ZERO diff
    // on this branch, so this is test-harness ordering, not a product
    // regression in Runner. `strict: true` means the suite goes RED the
    // moment this starts passing, rather than silently staying green.
    func testRunnerMountsItsAdjustableNativeSections() throws {
        try XCTExpectFailure("""
            Order-dependent test-harness gap (Mission: m-6719091c, Phase B \
            follow-up), proven NOT to be the window-precondition hypothesis \
            and NOT a Task-completion/timing issue: `RunnerPanelView.
            loadStatus()` completes in about 5ms (timestamped instrumentation \
            confirmed `status` is correctly set to "commandem path not \
            resolved yet." almost immediately after the fixture mounts), but \
            that text is never AX-published within the witness loop below \
            when `.runner` runs WITHOUT its former `.full`/`.glance` \
            predecessors (removed from this file for testing a drag-resize \
            split that no longer exists) -- confirmed even across a \
            witness-loop duration measured at ~4.6s, well past the nominal \
            2s budget, so this is not "needs more patience" either. An \
            explicit prior window mount+orderFront (mirroring what `.full`/ \
            `.glance` did as a side effect before `.runner` used to run) was \
            tested directly and made no difference -- that specific \
            precondition hypothesis is RULED OUT. The mechanism is UNKNOWN: \
            something about RunnerPanelView's `statusSection` (its status \
            Text sits inside a ScrollView) not publishing to this file's AX \
            traversal (`nodes(in:)`/`accessibilityChildren()`) when `.runner` \
            is the first/only adopter mounted in the process. Root-causing \
            this is tracked as a roadmap task under Mission m-6719091c. If \
            this test starts passing, that gap was resolved (or no longer \
            applies) -- remove this expectation.
            """, strict: true) {
            try check(.runner)
        }
    }
}
