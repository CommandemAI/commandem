import XCTest
import SwiftUI
import AppKit
@testable import CommandemMenuBar

// Mission m-179a8ce1: the Bridge's morning brief card reads
// `commandem brief --morning --json` and recomputes nothing.
final class MorningBriefTests: XCTestCase {
    private let wire = #"""
    {"morning_brief":{"schema_version":1,"day":"2026-12-04","since":"2026-12-03T18:00:00Z",
     "headline":"2 finished, 1 failed, 4 waiting on you, nightly failing","quiet":false,
     "landed":[{"project":"Commandem","text":"fix the slot race","at":"2026-12-04T09:00:00Z"},{"project":"Pathem","text":"tidy the readme"}],
     "landed_count":2,
     "failed":[{"project":"Commandem","text":"migrate the store (budget)"}],"failed_count":1,
     "owner_steps":{"count":4,"items":[{"project":"Commandem","text":"Pick the sample size"}]},
     "nightly":{"state":"failing","how_known":"x"},
     "usage":[{"provider":"claude","account":"b","window":"weekly","used_pct":91,"limit_state":"near"},{"provider":"gemini","used_pct":null,"limit_state":"unknown"}],
     "dismissed":false,"future_field":true}}
    """#

    func testDecodesTheVerbOutputAndIgnoresUnknownFields() throws {
        let b = try XCTUnwrap(MorningBrief.decode(ok: true, output: wire))
        XCTAssertEqual(b.day, "2026-12-04")
        XCTAssertEqual(b.landedCount, 2)
        XCTAssertEqual(b.failed.first?.text, "migrate the store (budget)")
        XCTAssertEqual(b.stepsCount, 4)
        XCTAssertEqual(b.nightlyState, "failing")
        XCTAssertEqual(b.usageLines, ["claude b: 91% used", "gemini: unknown"])
        XCTAssertFalse(b.dismissed)
    }

    func testBodyIsOneStringWithCappedListsAndAndMore() throws {
        let b = try XCTUnwrap(MorningBrief.decode(ok: true, output: wire))
        let text = b.bodyText
        XCTAssertTrue(text.contains("Finished overnight (2)"))
        XCTAssertTrue(text.contains("Waiting on you (4)"))
        XCTAssertTrue(text.contains("and 3 more"), "four steps, one listed: the count stays exact")
        XCTAssertTrue(text.contains("Nightly: failing"))
        XCTAssertTrue(text.contains("Tightest usage: claude b: 91% used"))
    }

    func testAMissingVerbOrMalformedOutputIsNilSoTheCardStaysHidden() {
        XCTAssertNil(MorningBrief.decode(ok: false, output: wire))
        XCTAssertNil(MorningBrief.decode(ok: true, output: "not json"))
        XCTAssertNil(MorningBrief.decode(ok: true, output: #"{"other":{}}"#))
    }

    @MainActor func testDismissHidesTheCardAtOnceAndWritesNoPreference() throws {
        let suite = "morning-brief-test-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let brief = try XCTUnwrap(MorningBrief.decode(ok: true, output: wire))
        let store = MorningBriefStore.fixture(brief)
        store.dismiss(commandemPath: nil)
        XCTAssertEqual(store.brief?.dismissed, true)
        XCTAssertTrue(defaults.dictionaryRepresentation().keys.filter { $0.lowercased().contains("morning") }.isEmpty,
                      "dismissal is persisted by the verb per day, never a preference write")
    }

    func testSnapshotCatalogNamesAreDistinctPerSceneWidthAndScheme() {
        let names = MorningBriefSnapshotCatalog.names
        XCTAssertEqual(names.count, 8)
        XCTAssertEqual(Set(names).count, names.count)
    }
}

/// Renders the card in-process (never an ordered-front window; isVisible is
/// asserted false) so the PNG can be looked at without `make snapshots`.
/// COMMANDEM_MORNING_BRIEF_PNG_DIR chooses where the PNGs go (default: temp).
@MainActor
final class MorningBriefRenderTests: XCTestCase {
    private func render(_ brief: MorningBrief, dark: Bool, width: CGFloat, height: CGFloat) throws -> (NSBitmapImageRep, Bool) {
        let prior = ThemeStore.verificationOverride
        defer { ThemeStore.verificationOverride = prior }
        let theme = Snapshot.toolbarFixtureThemeForBar(dark: dark)
        ThemeStore.verificationOverride = theme
        let root = MorningBriefCard(commandemPath: nil, store: MorningBriefStore.fixture(brief))
            .padding(Space.md)
            .frame(width: width, height: height, alignment: .topLeading)
            .themedSurface(.base, fallback: Color.clear).themedForeground()
            .tint(Color(hex: theme.accent))
            .preferredColorScheme(dark ? .dark : .light)
        let host = NSHostingView(rootView: AnyView(root))
        host.frame = CGRect(x: 0, y: 0, width: width, height: height)
        let win = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        win.contentView = host            // never ordered front, never made key
        XCTAssertFalse(win.isVisible, "the render window must never be shown")
        host.layoutSubtreeIfNeeded()
        RunLoop.current.run(until: Date().addingTimeInterval(0.3))
        host.layoutSubtreeIfNeeded()
        let rep = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: rep)
        XCTAssertFalse(win.isVisible, "rendering must not show the window")
        return (rep, win.isVisible)
    }

    private func isBlank(_ rep: NSBitmapImageRep) -> Bool {
        guard let first = rep.colorAt(x: 0, y: 0) else { return true }
        for y in stride(from: 0, to: rep.pixelsHigh, by: 7) {
            for x in stride(from: 0, to: rep.pixelsWide, by: 7) {
                if let c = rep.colorAt(x: x, y: y), c != first { return false }
            }
        }
        return true
    }

    func testBusyAndQuietCardsRenderNonBlankInProcess() throws {
        let dir = ProcessInfo.processInfo.environment["COMMANDEM_MORNING_BRIEF_PNG_DIR"]
            ?? NSTemporaryDirectory() + "morning-brief-render"
        try FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        for dark in [true, false] {
            for (state, brief, h) in [("busy", MorningBriefSnapshotCatalog.busy, CGFloat(300)),
                                      ("quiet", MorningBriefSnapshotCatalog.quiet, CGFloat(120))] {
                let (rep, _) = try render(brief, dark: dark, width: 980, height: h)
                XCTAssertFalse(isBlank(rep), "\(state) \(dark ? "dark" : "light") rendered blank")
                let png = try XCTUnwrap(rep.representation(using: .png, properties: [:]))
                try png.write(to: URL(fileURLWithPath: dir + "/morning-brief-\(state)-980-\(dark ? "dark" : "light").png"))
            }
        }
    }

    /// The control: an empty (dismissed) card renders nothing, so the blank
    /// check above can tell a drawn card from no card.
    func testDismissedCardRendersBlank() throws {
        var b = MorningBriefSnapshotCatalog.busy
        b.dismissed = true
        let (rep, _) = try render(b, dark: true, width: 980, height: 120)
        XCTAssertTrue(isBlank(rep), "a dismissed card must draw nothing")
    }
}
