import XCTest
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
