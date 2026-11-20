#if DEBUG
import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Receivers inspect the real mounted project pane and native Missions document.
/// These compile against the baseline fixture inputs, before layout treatment.
@MainActor
final class MissionsPaneNarrowReceivingTests: XCTestCase {
    private var received: [String: MissionsPaneFrameObservation] = [:]
    private var fixtureManifest: URL?
    private final class OwnedWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }
    private func withPane(width: CGFloat = 700, open: Bool = true, dark: Bool = false,
                          roadmapErrors: [String: String] = [:], planErrors: [String: String] = [:],
                          missions: [RoadmapMission]? = nil,
                          _ body: (NSHostingView<AnyView>) throws -> Void) throws {
        _ = NSApplication.shared
        let suite = "missions-pane-receiver-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defaults.set("list", forKey: "commandem.roadmapPhaseView")
        let prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = prior; defaults.removePersistentDomain(forName: suite) }
        let priorKnownProjectNames = TranscriptDoc.knownProjectNames
        defer { TranscriptDoc.knownProjectNames = priorKnownProjectNames }
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = nil
        let projectRoot = FileManager.default.temporaryDirectory.appendingPathComponent("missions-pane-project-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: projectRoot, withIntermediateDirectories: false,
            attributes: [.posixPermissions: 0o700])
        let manifest = projectRoot.appendingPathComponent("commandem.toml")
        try Data("name = \"Harbor\"\n".utf8).write(to: manifest)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: manifest.path)
        fixtureManifest = manifest
        defer { fixtureManifest = nil; try? FileManager.default.removeItem(at: projectRoot) }
        let projectData = try JSONSerialization.data(withJSONObject: [
            "name": MissionsPaneFixture.project, "working_dir": projectRoot.path, "is_periodic": false])
        model.projects = [try JSONDecoder().decode(CommandemProject.self, from: projectData)]
        defaults.set("system", forKey: FileLinkOpen.prefKey)
        received = [:]
        let root = MissionsPaneFixture.root(model: model, open: open, dark: dark,
            roadmapErrors: roadmapErrors, planErrors: planErrors,
            frames: { [weak self] values in self?.received.merge(values, uniquingKeysWith: { _, newer in newer }) },
            missions: missions)
            .defaultAppStorage(defaults)
        let host = NSHostingView(rootView: AnyView(root))
        host.frame = NSRect(x: 0, y: 0, width: width, height: 700)
        let window = OwnedWindow(contentRect: NSRect(x: -10000, y: -10000, width: width, height: 700),
            styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        window.contentView = host
        defer { host.rootView = AnyView(EmptyView()); window.orderOut(nil); window.contentView = nil; window.close() }
        guard !NSScreen.screens.isEmpty, NSScreen.screens.allSatisfy({ !window.frame.intersects($0.frame) }) else {
            throw NSError(domain: "MissionsPaneFixtureInvalid", code: 1)
        }
        window.setIsVisible(true)
        let deadline = ProcessInfo.processInfo.systemUptime + 5
        repeat {
            host.layoutSubtreeIfNeeded(); RunLoop.main.run(until: Date().addingTimeInterval(0.02))
        } while (textViews(host).first?.string.contains(MissionsPaneFixture.longTitle) != true
            || received["count:Done"]?.text != "789") && ProcessInfo.processInfo.systemUptime < deadline
        let tv = try XCTUnwrap(textViews(host).first, "INSTRUMENT_INVALID: actual native Missions document absent")
        XCTAssertTrue(tv.string.contains(MissionsPaneFixture.longTitle), "INSTRUMENT_INVALID: initial rows not installed")
        XCTAssertFalse(window.isKeyWindow); XCTAssertFalse(window.isMainWindow)
        host.layoutSubtreeIfNeeded()
        try body(host)
    }
    private func textViews(_ view: NSView) -> [PlanMissionsTextView] {
        (view as? PlanMissionsTextView).map { [$0] } ?? view.subviews.flatMap { textViews($0) }
    }
    private func string(_ object: NSObject, _ name: String) -> String {
        let selector = NSSelectorFromString(name)
        guard object.responds(to: selector) else { return "" }
        return object.perform(selector)?.takeUnretainedValue() as? String ?? ""
    }
    private func frame(_ object: NSObject) -> NSRect? {
        if let ax = object as? any NSAccessibilityProtocol { return ax.accessibilityFrame() }
        let ax: AnyObject = object
        return ax.accessibilityFrame?()
    }
    private func nodes(_ host: NSView) throws -> [NSObject] { try LiveSnapshotOperationAX.nodes(host, hitTesting: false) }
    private func texts(_ host: NSView) throws -> Set<String> {
        Set(try nodes(host).flatMap { n in
            [string(n, "accessibilityLabel"), string(n, "accessibilityValue"), string(n, "accessibilityTitle")]
        }.filter { !$0.isEmpty })
    }

    func testThreeDigitCountsAndWholeLabelsNeverWrapInActual700Pane() throws {
        for dark in [false, true] {
            try withPane(dark: dark) { host in
                for (label, count) in [("Now", "146"), ("Next", "12"), ("Later", "8"), ("Done", "789")] {
                    for (key, text) in [("count:" + label, count), ("label:" + label, label)] {
                        let sample = try XCTUnwrap(received[key], "INSTRUMENT_INVALID: actual leaf frame absent: " + key)
                        guard sample.text == text, sample.frame.width > 0, sample.frame.height > 0,
                              sample.frame.width.isFinite, sample.frame.height.isFinite else {
                            XCTFail("INSTRUMENT_INVALID: actual leaf text/frame unavailable: " + key)
                            throw NSError(domain: "MissionsPaneFixtureInvalid", code: 2)
                        }
                        XCTAssertLessThanOrEqual(sample.frame.height, 28, "\(text) wrapped at 700; actual \(sample.frame)")
                    }
                }
            }
        }
    }
    func testProjectAtRiskUsesTheDeadlineWindowAndExcludesLate() throws {
        let date = Date()
        let calendar = Calendar.current
        func day(_ offset: Int) throws -> String {
            let due = try XCTUnwrap(calendar.date(byAdding: .day, value: offset, to: date))
            let parts = calendar.dateComponents([.year, .month, .day], from: due)
            return String(format: "%04d-%02d-%02d", try XCTUnwrap(parts.year),
                          try XCTUnwrap(parts.month), try XCTUnwrap(parts.day))
        }
        var missions = MissionsPaneFixture.missions()
        missions[0].due = try day(1)
        missions[1].due = try day(-1)
        missions[2].due = try day(5)
        try withPane(width: 1160, missions: missions) { _ in
            XCTAssertEqual(received["count:At risk"]?.text, "1")
        }
    }

    func test700SelectedPaneStacksInspectorAndRetainsTitleRoom() throws {
        try withPane { host in
            let tv = try XCTUnwrap(textViews(host).first)
            let clip = try XCTUnwrap(tv.enclosingScrollView?.contentView)
            XCTAssertGreaterThanOrEqual(clip.bounds.width, 590, "700pt selected pane must not give half its list width to the inspector")
            let storage = try XCTUnwrap(tv.textStorage)
            let r = (storage.string as NSString).range(of: MissionsPaneFixture.longTitle)
            XCTAssertNotEqual(r.location, NSNotFound)
            let ps = try XCTUnwrap(storage.attribute(.paragraphStyle, at: r.location, effectiveRange: nil) as? NSParagraphStyle)
            let last = try XCTUnwrap(ps.tabStops.map(\.location).max())
            XCTAssertGreaterThanOrEqual(clip.bounds.width + ps.tailIndent - last, 180)
        }
    }
    func testActualTitleLaneKeeps180AcrossWidthsAndDetailStates() throws {
        for width in [700, 860, 1100] as [CGFloat] {
            for open in [false, true] {
                try withPane(width: width, open: open) { host in
                    let tv = try XCTUnwrap(textViews(host).first)
                    let clip = try XCTUnwrap(tv.enclosingScrollView?.contentView)
                    let storage = try XCTUnwrap(tv.textStorage)
                    let r = (storage.string as NSString).range(of: MissionsPaneFixture.longTitle)
                    XCTAssertNotEqual(r.location, NSNotFound)
                    let ps = try XCTUnwrap(storage.attribute(.paragraphStyle, at: r.location, effectiveRange: nil) as? NSParagraphStyle)
                    let last = try XCTUnwrap(ps.tabStops.map(\.location).max())
                    XCTAssertGreaterThanOrEqual(clip.bounds.width + ps.tailIndent - last, 180, "width \(width), open \(open)")
                }
            }
        }
    }
    func testOtherProjectsSourceErrorsDoNotAppearInProjectPane() throws {
        try withPane(roadmapErrors: ["Elsewhere": "manifest unreadable"],
                     planErrors: ["roadmaps": "Elsewhere: manifest unreadable"]) { host in
            let t = received.filter { $0.key.hasPrefix("source:") }.values.map(\.text)
            XCTAssertFalse(t.contains { $0.contains("Elsewhere") || $0.contains("Some sources could not be read") },
                "a project-scoped reader must not borrow a fleet warning")
        }
    }
    func testOwnManifestGetsOneScopedBarAndTheOpenAction() throws {
        try withPane(roadmapErrors: ["Harbor": "manifest unreadable"],
                     planErrors: ["roadmaps": "Harbor: manifest unreadable"]) { host in
            let actual = received.filter { $0.key.hasPrefix("source:") }.values
            XCTAssertTrue(actual.allSatisfy { $0.frame.width > 0 && $0.frame.height > 0 }, "INSTRUMENT_INVALID: footer did not lay out")
            let messages = actual.map(\.text)
            let t = try texts(host)
            XCTAssertEqual(messages.count, 1, "one source problem must not become two independently worded bars: \(messages)")
            XCTAssertTrue(messages.contains { $0.contains("Harbor") && $0.contains("manifest unreadable") })
            XCTAssertTrue(t.contains("Open manifest"))
        }
    }
    func testOpenManifestPressUsesTheExistingFileRouteForTheExactPrivateProject() throws {
        let prior = LinkOpen.system
        var opened: [URL] = []
        LinkOpen.system = LinkOpen.System(
            open: { _, _, _, _ in XCTFail("Unexpected URL/application effect") },
            handler: { _ in nil }, ask: { _ in .cancel }, notice: { XCTFail($0) },
            openFile: { opened.append($0); return true },
            openWith: { _, _, _ in XCTFail("Unexpected selected-application effect") },
            openInEditor: { _, _ in XCTFail("Unexpected editor effect") },
            reveal: { _ in XCTFail("Unexpected Finder effect") },
            copy: { _ in XCTFail("Unexpected pasteboard effect"); return false })
        defer { LinkOpen.system = prior }
        try withPane(roadmapErrors: ["Harbor": "manifest unreadable"],
            planErrors: ["roadmaps": "Harbor: manifest unreadable"]) { host in
            let actual = try nodes(host)
            let calibration = actual.filter { [string($0, "accessibilityLabel"), string($0, "accessibilityTitle")].contains("Show Done") }
            guard calibration.contains(where: { (frame($0)?.width ?? 0) > 0 }) else {
                XCTFail("INSTRUMENT_INVALID: existing actual count-row button AX frame unavailable")
                throw NSError(domain: "MissionsPaneFixtureInvalid", code: 3)
            }
            let actions = actual.filter { [string($0, "accessibilityLabel"), string($0, "accessibilityTitle")].contains("Open manifest") }
            XCTAssertEqual(actions.count, 1, "The real project source bar must expose one Open manifest action")
            guard actions.count == 1, let target = actions.first else { return }
            let enabled: Bool
            if let ax = target as? any NSAccessibilityProtocol {
                enabled = ax.isAccessibilityEnabled()
                XCTAssertTrue(enabled)
                if enabled { XCTAssertTrue(ax.accessibilityPerformPress()) }
            } else {
                let ax: AnyObject = target
                enabled = ax.isAccessibilityEnabled?() ?? false
                XCTAssertTrue(enabled)
                if enabled { XCTAssertTrue(ax.accessibilityPerformPress?() == true) }
            }
            XCTAssertEqual(opened.map(\.standardizedFileURL), [try XCTUnwrap(fixtureManifest).standardizedFileURL],
                "The press must traverse existing FileLinkOpen and its actual injected system effect, not a copied path helper")
        }
    }
    func testNoCheckIsAlreadyQuietAndItsMeaningRemainsAccessible() throws {
        let mission = CommandemRoadmapBoard.Mission(project: "Harbor", workingDir: "/fixture/harbor",
            missionID: "m-00000001", index: 1, title: "Quiet missing check", status: "now", note: nil,
            issue: nil, tasksDone: nil, tasksTotal: nil, due: nil)
        let doc = PlanMissionsDoc.build([mission], selectedID: nil, counts: ["now": 1])
        let r = (doc.text.string as NSString).range(of: "No check")
        XCTAssertNotEqual(r.location, NSNotFound)
        let ink = try XCTUnwrap(doc.text.attribute(.foregroundColor, at: r.location, effectiveRange: nil) as? NSColor)
        XCTAssertEqual(ink, NSColor.tertiaryLabelColor, "existing dim treatment is retained; no change to trust or status")
        XCTAssertTrue(doc.labels[mission.id]?.contains("No check") == true)
    }

    private func glyphRect(_ text: String, in tv: PlanMissionsTextView) throws -> NSRect {
        let storage = try XCTUnwrap(tv.textStorage)
        let range = (storage.string as NSString).range(of: text)
        let manager = try XCTUnwrap(tv.layoutManager)
        let container = try XCTUnwrap(tv.textContainer)
        XCTAssertNotEqual(range.location, NSNotFound, "INSTRUMENT_INVALID: missing received text \(text)")
        guard range.location != NSNotFound else { throw NSError(domain: "MissionsColumnsFixture", code: 1) }
        manager.ensureLayout(for: container)
        let glyphs = manager.glyphRange(forCharacterRange: range, actualCharacterRange: nil)
        let rect = manager.boundingRect(forGlyphRange: glyphs, in: container)
        XCTAssertGreaterThan(rect.width, 0)
        XCTAssertLessThan(rect.height, 24, "A whole state must stay on one physical line")
        return rect
    }

    func testActual700PaneHasNoEmptyTaskBandAndFitsStateToItsInk() throws {
        for dark in [false, true] {
            try withPane(dark: dark) { host in
                let tv = try XCTUnwrap(textViews(host).first)
                let state = try glyphRect("No check", in: tv)
                let title = try glyphRect(MissionsPaneFixture.longTitle, in: tv)
                print("MISSIONS_COLUMNS_RECEIPT dark=\(dark) state=\(state) title=\(title)")
                XCTAssertLessThanOrEqual(state.minX, 26.5, "Empty task column must reserve no width")
                XCTAssertLessThanOrEqual(title.minX - state.maxX, Space.sm + 2,
                    "Occupied state uses its painted text plus the existing small gutter")
                XCTAssertGreaterThanOrEqual(title.minX - state.maxX, Space.sm - 1,
                    "Whole state ink must precede the title with a real gutter")
            }
        }
    }

    func testCompactEmptyAndMixedColumnsUseOneSharedNativeGeometry() throws {
        func mission(_ index: Int, _ title: String, status: String = "now", tasks: Int? = nil,
                     pinned: Bool = false) -> CommandemRoadmapBoard.Mission {
            var row = CommandemRoadmapBoard.Mission(project: "Harbor", workingDir: "/fixture/harbor",
                missionID: String(format: "m-%08x", index), index: index, title: title, status: status,
                note: nil, issue: nil, tasksDone: tasks == nil ? nil : 1, tasksTotal: tasks, due: nil)
            row.pinned = pinned
            return row
        }
        try withPane { host in
            let tv = try XCTUnwrap(textViews(host).first)
            let short = mission(1, "Short state title")
            var style = PlanMissionsDoc.Style(showProject: false)
            style.compactEmptyColumns = true
            XCTAssertNotEqual(
                PlanMissionsDoc.key([short], selectedID: nil, showDone: false, counts: ["now": 1], style: style),
                PlanMissionsDoc.key([short], selectedID: nil, showDone: false, counts: ["now": 1],
                    style: PlanMissionsDoc.Style(showProject: false)),
                "Crossing the compact breakpoint must invalidate memoized geometry")
            func install(_ rows: [CommandemRoadmapBoard.Mission], _ style: PlanMissionsDoc.Style) -> PlanMissionsDoc.Built {
                let built = PlanMissionsDoc.build(rows, selectedID: nil,
                    counts: PlanMissionsDoc.counts(rows), style: style)
                tv.textStorage?.setAttributedString(built.text)
                return built
            }
            _ = install([short], style)
            let shortState = try glyphRect("No check", in: tv)
            let shortTitle = try glyphRect(short.title, in: tv)
            XCTAssertEqual(shortState.minX, DocDecor.cardContentIndent, accuracy: 0.5,
                "No shown marker or task may leave a leading blank band")
            XCTAssertLessThanOrEqual(shortTitle.minX - shortState.maxX, Space.sm + 2)
            XCTAssertGreaterThanOrEqual(shortTitle.minX - shortState.maxX, Space.sm - 1)

            let long = mission(2, "Longest state title", tasks: 3, pinned: true)
            style.agent[long.id] = "Needs your approval"
            let mixed = [short] + (3...22).map { mission($0, "Intermediate Mission \($0)") } + [long]
            let built = install(mixed, style)
            let longState = try glyphRect("Needs your approval", in: tv)
            let longTitle = try glyphRect(long.title, in: tv)
            let sharedTitle = try glyphRect(short.title, in: tv)
            let tasks = try glyphRect("1/3", in: tv)
            XCTAssertEqual(longState.minX, try glyphRect("No check", in: tv).minX, accuracy: 0.5)
            XCTAssertEqual(longTitle.minX, sharedTitle.minX, accuracy: 0.5)
            XCTAssertGreaterThan(longTitle.minX, shortTitle.minX,
                "Mixed shown rows must retain occupied columns and the longest state")
            XCTAssertLessThan(tasks.maxX, longState.minX)
            XCTAssertLessThanOrEqual(longTitle.minX - longState.maxX, Space.sm + 2)
            XCTAssertGreaterThanOrEqual(longTitle.minX - longState.maxX, Space.sm - 1)
            let clip = try XCTUnwrap(tv.enclosingScrollView?.contentView)
            XCTAssertGreaterThan(longState.minY, clip.bounds.height,
                "INSTRUMENT_INVALID: longest state must begin outside the viewport")
            clip.scroll(to: NSPoint(x: 0, y: longState.minY))
            XCTAssertEqual(try glyphRect(short.title, in: tv).minX, sharedTitle.minX, accuracy: 0.5,
                "Scrolling cannot resize a shared column")
            XCTAssertTrue(built.labels[long.id]?.contains("Needs your approval") == true)
            XCTAssertTrue(tv.string.contains("◆"))

            let done = mission(3, "Done without empty columns", status: "done")
            let empty = install([done], style)
            let range = try XCTUnwrap(empty.ranges[done.id])
            XCTAssertEqual((empty.text.string as NSString).substring(with: range), done.title + "\n")
            XCTAssertEqual(try glyphRect(done.title, in: tv).minX, DocDecor.cardContentIndent, accuracy: 0.5)

            // Noncompact layouts keep their original columns and tab positions.
            let wide = install([short], PlanMissionsDoc.Style(showProject: false))
            let paragraph = try XCTUnwrap(wide.text.attribute(.paragraphStyle,
                at: try XCTUnwrap(wide.ranges[short.id]).location, effectiveRange: nil) as? NSParagraphStyle)
            XCTAssertEqual(paragraph.tabStops.map(\.location), [26, 68, 192])
        }
    }
}
#endif
