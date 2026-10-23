import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Frozen old-source-compatible observer. Compile failure is INVALID. A
/// mounted healthy adopter without its identified native split is the
/// expected pre-treatment failure, not a missing-fixture success.
@MainActor
final class ResizableSectionsAdoptionBaselineTests: XCTestCase {
    private enum Adopter {
        case full, glance, runner

        var identifier: String {
            switch self {
            case .full: return "resizable.sections.roadmap.full"
            case .glance: return "resizable.sections.roadmap.glance"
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

    private final class FactoryCalls { var count = 0 }

    @MainActor
    private final class Fixture {
        static let missionTitle = "Synthetic adoption mission witness"
        let window: FixtureWindow
        let host: NSHostingView<AnyView>
        let model: CommandemModel
        let sessions: ProjectNewsSessions
        let calls: FactoryCalls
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
            defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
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
            let calls = FactoryCalls()
            self.calls = calls
            sessions = ProjectNewsSessions { executable, _ in
                calls.count += 1
                // Even an unexpected acquisition cannot launch a subprocess.
                return ProjectNewsReader(executable: executable,
                    runner: { _, _, _ in .refused(.cancelled) })
            }
            let configuration = ProjectNewsViewConfiguration(sessions: sessions,
                                                             visibility: .attachedForTesting)
            let preview = RoadmapPreview(missions: [
                RoadmapMission(title: Self.missionTitle, status: "now",
                    note: "Synthetic section-allocation fixture.", campaign: nil)
            ], passed: 1, total: 1, failing: [], next: "Synthetic next action")
            let view: AnyView
            switch adopter {
            case .full:
                view = AnyView(RoadmapView(project: suite, model: model,
                    preview: preview, newsConfiguration: configuration))
            case .glance:
                view = AnyView(RoadmapGlanceView(project: suite, model: model,
                    onClose: {}, onOpenFull: {}, preview: preview, newsConfiguration: configuration))
            case .runner:
                view = AnyView(RunnerPanelView(model: model))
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
            // The nil executable admits no reader lease. Do not silently
            // cancel an unexpected owner and then call that cleanup a pass.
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
            XCTAssertEqual(calls.count, 0, "Nil CLI must never acquire a scripted or real reader")
            XCTAssertEqual(sessions.visibleSubscriptionCount, 0)
            XCTAssertEqual(sessions.storedSessionCount, 0)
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
    private func contentWitness(_ adopter: Adopter, values: [String], missionTitle: String) -> Bool {
        switch adopter {
        case .full:
            return values.contains { $0.contains(missionTitle) }
        case .glance:
            return values.contains {
                $0.contains("1 in flight") && $0.contains("0 queued")
                    && $0.contains("0 at risk") && $0.contains("0 shipped")
            } && values.contains("NOW")
                && values.contains { $0.trimmingCharacters(in: .whitespacesAndNewlines) == "#1" }
        case .runner:
            // loadStatus() truthfully renders this fallback with a nil CLI.
            // This admits the real Runner surface, not successful execution
            // of an action or AX publication of every static header/toggle.
            return values.contains("commandem path not resolved yet.")
                && values.contains("Close")
        }
    }

    private func healthy(_ fixture: Fixture, adopter: Adopter) throws -> Bool {
        contentWitness(adopter, values: try strings(in: fixture.host), missionTitle: Fixture.missionTitle)
    }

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
            XCTAssertEqual(fixture.calls.count, 0)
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

    func testFullRoadmapMountsItsAdjustableNativeSections() throws { try check(.full) }
    func testGlanceRoadmapMountsItsAdjustableNativeSections() throws { try check(.glance) }
    func testRunnerMountsItsAdjustableNativeSections() throws { try check(.runner) }
}
