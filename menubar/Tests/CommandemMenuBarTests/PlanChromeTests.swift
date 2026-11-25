import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Plan slice P2: counts row + one-line Next, pulse tiles gone, one vocabulary.
@MainActor
final class PlanChromeTests: XCTestCase {
    private func source(_ name: String) throws -> String {
        let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Sources/CommandemMenuBar/\(name)")
        return try String(contentsOf: url, encoding: .utf8)
    }

    // MARK: one vocabulary (source scan)

    func testNoPulseStripAndNoSecondVocabularyInThePlanFiles() throws {
        for file in ["RoadmapView.swift", "RoadmapBoardView.swift", "RoadmapPulse.swift"] {
            let src = try source(file)
            XCTAssertFalse(src.contains("RoadmapPulseStrip"), "\(file): the pulse tiles are gone")
            for word in ["\"In flight\"", "\"Queued\"", "\"Shipped\""] {
                XCTAssertFalse(src.contains(word), "\(file) still has the second vocabulary \(word)")
            }
        }
        XCTAssertTrue(try source("RoadmapPulse.swift").contains("static let wipSoftLimit"),
                      "the soft limit stays until the Go pref exists")
    }

    // MARK: counts row

    func testCountsRowUsesNowNextLaterDoneAndAtRiskOnlyWhenAboveZero() {
        let counts = ["now": 3, "next": 4, "later": 14, "done": 45]
        let calm = PlanCountsRow.stats(counts: counts, atRisk: 0, wipSoftLimit: 5)
        XCTAssertEqual(calm.map(\.label), ["Now", "Next", "Later", "Done"])
        XCTAssertEqual(calm.map(\.count), [3, 4, 14, 45])
        let risky = PlanCountsRow.stats(counts: counts, atRisk: 2, wipSoftLimit: 5)
        XCTAssertEqual(risky.last?.label, "At risk")
        XCTAssertEqual(risky.last?.tone, .bad)
        for s in risky { XCTAssertTrue(PlanCountsRow.vocabulary.contains(s.label)) }
    }

    func testAnOverFullNowIsATintNotATile() {
        let s = PlanCountsRow.stats(counts: ["now": 124], atRisk: 0, wipSoftLimit: 5)
        XCTAssertEqual(s[0].tone, .warn)
        XCTAssertNotNil(s[0].help)
        XCTAssertEqual(PlanCountsRow.stats(counts: ["now": 5], atRisk: 0, wipSoftLimit: 5)[0].tone, .normal,
                       "at the limit is not over it")
    }

    func testLaterIsOmittedWhenEmpty() {
        XCTAssertFalse(PlanCountsRow.stats(counts: ["now": 1], atRisk: 0, wipSoftLimit: 5)
            .contains { $0.label == "Later" })
    }

    // MARK: one-line Next

    func testNextIsOneCappedLine() {
        let long = "Start the thing\nthen continue " + String(repeating: "x", count: 400)
        let t = PlanNextLine.text(long)
        XCTAssertFalse(t.contains("\n"))
        XCTAssertLessThanOrEqual(t.count, PlanNextLine.cap + 1)
    }

    func testNextHidesWhenItNamesTheSelectedMissionOrIsEmpty() {
        XCTAssertTrue(PlanNextLine.hidden(nextAction: "  ", selectedTitle: nil))
        XCTAssertTrue(PlanNextLine.hidden(nextAction: "Finish: Ship the board", selectedTitle: "ship the board"))
        XCTAssertFalse(PlanNextLine.hidden(nextAction: "Finish: Ship the board", selectedTitle: "Something else"))
        XCTAssertFalse(PlanNextLine.hidden(nextAction: "Finish: Ship the board", selectedTitle: nil))
    }

    // MARK: source issues

    func testByDesignInboxNoteIsNotAnIssue() {
        let errors = ["inbox": "PR reviews omitted from Plan; use commandem inbox to request PR reviews."]
        XCTAssertNil(PlanSourceIssues.line(errors, project: nil))
    }

    func testAnotherProjectsBrokenManifestIsNotShownOnThisProject() {
        let errors = ["roadmaps": "roadmap sources unavailable: scar-axr-mechanical: commandem.toml could not be read"]
        XCTAssertNotNil(PlanSourceIssues.line(errors, project: nil), "fleet scope names it")
        XCTAssertNil(PlanSourceIssues.line(errors, project: "Commandem"))
        XCTAssertNotNil(PlanSourceIssues.line(errors, project: "scar-axr-mechanical"))
    }

    func testAFailureThatDoesNotNameThisProjectStillShowsTheGeneralLine() {
        let errors = ["roadmaps": "roadmap sources unavailable: other-project: commandem.toml could not be read"]
        let lines = PlanSourceIssues.lines(errors, project: "Commandem", partialRead: false)
        XCTAssertEqual(lines, ["Some sources could not be read (roadmaps)."])
        let both = PlanSourceIssues.lines(errors, project: "other-project", partialRead: false)
        XCTAssertEqual(both.count, 2, "project line plus the general line")
        XCTAssertTrue(both[0].contains("Plan is partial"))
    }

    func testAPartialReadWithNoSourceErrorsStillSaysSo() {
        XCTAssertEqual(PlanSourceIssues.lines([:], project: "X", partialRead: true),
                       ["Some sources could not be read."])
    }

    func testOnlyTheByDesignNoteIsDropped() {
        let note = ["inbox": "PR reviews omitted from Plan; use commandem inbox to request PR reviews."]
        XCTAssertEqual(PlanSourceIssues.lines(note, project: nil, partialRead: false), [])
        XCTAssertEqual(PlanSourceIssues.lines(note, project: nil, partialRead: true),
                       ["Some sources could not be read."])
        var mixed = note; mixed["usage"] = "timed out"
        XCTAssertEqual(PlanSourceIssues.lines(mixed, project: nil, partialRead: false).last,
                       "Some sources could not be read (usage).")
    }

    func testNoTopBannerForSourceErrors() throws {
        let src = try source("RoadmapBoardView.swift")
        XCTAssertFalse(src.contains("message: Self.partialSourceMessage(presentedSourceErrors)"),
                       "source errors are a quiet footer line, not a banner")
        XCTAssertFalse(src.contains("Comment counts are updating"), "a pending count shows nothing")
    }

    // MARK: first Mission near the top

    private func documentTop(dashboardCollapsed: Bool) throws -> CGFloat {
        let previous = TestPrefsOverride.active
        let suite = "plan-chrome-budget-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer {
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
        defaults.set("list", forKey: "commandem.roadmapPhaseView")
        defaults.set(dashboardCollapsed, forKey: "commandem.plan.dashboard.collapsed")
        TestPrefsOverride.active = defaults
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        let fixture = RoadmapGlanceProbeTests.fixture(phaseCount: 12)
        var roadmap = RoadmapView(project: "probe", model: model, onClose: {}, preview: fixture)
        roadmap.previewProjectDetailsClosed = true
        let view = roadmap.defaultAppStorage(defaults).frame(width: 1000, height: 857)
        let hosting = NSHostingView(rootView: AnyView(view))
        hosting.frame = NSRect(x: 0, y: 0, width: 1000, height: 857)
        let win = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        win.contentView = hosting
        defer { win.contentView = nil }
        for _ in 0..<6 {
            hosting.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.15))
        }
        func find(_ v: NSView) -> PlanMissionsTextView? {
            if let t = v as? PlanMissionsTextView { return t }
            for s in v.subviews { if let t = find(s) { return t } }
            return nil
        }
        let doc = try XCTUnwrap(find(hosting), "the Missions document mounted")
        let scroll = try XCTUnwrap(doc.enclosingScrollView)
        let r = scroll.convert(scroll.bounds, to: hosting)
        return hosting.isFlipped ? r.minY : hosting.bounds.height - r.maxY
    }

    func testFirstMissionRowStartsInsideTheChromeBudget() throws {
        let collapsed = try documentTop(dashboardCollapsed: true)
        let expanded = try documentTop(dashboardCollapsed: false)

        // Design review 13 sets y=236 with 95pt of project toolbar and checks.
        // The later dashboard adds its disclosure header and one board gap.
        let otherChromeBudget: CGFloat = 236 - 95
        let collapsedDashboardHeight = PlanDashboardStrip.headerHeight + Space.md
        XCTAssertLessThanOrEqual(collapsed - collapsedDashboardHeight, otherChromeBudget,
                                 "Plan chrome outside the dashboard must stay within the original budget")

        // Compare the same fixture in both states so unused dashboard space
        // cannot hide extra chrome. The expanded state must include the tiles.
        let addedHeight = expanded - collapsed
        XCTAssertGreaterThanOrEqual(addedHeight, PlanDashboardStrip.tileHeight)
        // Tiles now wrap, so the strip grows with the tile rows instead of
        // clipping. Bound it by the fixture's own width: at most 2 compact tile rows,
        // the stage strip and two rows of decision cards.
        let bound = 2 * PlanDashboardStrip.tileHeight + PlanDashboardStrip.stageHeight + 2 * 180 + 4 * PlanDashboardStrip.spacing
        XCTAssertLessThanOrEqual(addedHeight, bound)
    }
}
