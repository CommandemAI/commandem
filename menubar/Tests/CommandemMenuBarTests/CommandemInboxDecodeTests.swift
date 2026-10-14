import XCTest
@testable import CommandemMenuBar

// CommandemInbox.Item gained `notify`/`episode` (the 2026-10-13 notification-
// center redesign, docs/design-notification-center.md): the Go-side
// classification of whether an inbox row defaults to a real notification,
// plus a stable dedup key. Both fields are additive on the wire -- these
// tests pin BOTH shapes: an OLD `commandem inbox --json` that has never
// heard of the fields (must decode exactly as before: notify=true,
// episode="") and the NEW shape that carries them explicitly.
final class CommandemInboxDecodeTests: XCTestCase {
    func testDecodesOldWireShapeWithoutNotifyOrEpisode() throws {
        let json = """
        {"kind":"plan","urgency":70,"project":"demo","title":"t",
         "ref":"r1","action":"approve --run r1"}
        """
        let item = try JSONDecoder().decode(CommandemInbox.Item.self, from: Data(json.utf8))
        XCTAssertTrue(item.notify,
                      "an old CLI with no notify key must decode as notify=true (unchanged behavior)")
        XCTAssertEqual(item.episode, "",
                       "an old CLI with no episode key must decode as an empty episode")
    }

    func testDecodesNewWireShapeWithNotifyFalseAndEpisode() throws {
        let json = """
        {"kind":"killed","urgency":65,"project":"demo","title":"t",
         "ref":"run-1","action":"x","notify":false,"episode":"abc123"}
        """
        let item = try JSONDecoder().decode(CommandemInbox.Item.self, from: Data(json.utf8))
        XCTAssertFalse(item.notify)
        XCTAssertEqual(item.episode, "abc123")
    }

    func testDecodesNewWireShapeWithNotifyTrueAndEpisode() throws {
        let json = """
        {"kind":"review","urgency":60,"project":"demo","title":"t",
         "ref":"42","action":"review","notify":true,"episode":"def456"}
        """
        let item = try JSONDecoder().decode(CommandemInbox.Item.self, from: Data(json.utf8))
        XCTAssertTrue(item.notify)
        XCTAssertEqual(item.episode, "def456")
    }

    // The Report envelope (`{"items":[...],"total":N}`) must tolerate a mix
    // of old- and new-shape items in the same array (a rolling upgrade).
    func testReportDecodesMixedOldAndNewItems() throws {
        let json = """
        {"items":[
          {"kind":"plan","urgency":70,"project":"demo","title":"old",
           "ref":"r1","action":"approve --run r1"},
          {"kind":"killed","urgency":65,"project":"demo","title":"new",
           "ref":"run-1","action":"x","notify":false,"episode":"abc"}
        ],"total":2}
        """
        let report = try JSONDecoder().decode(CommandemInbox.Report.self, from: Data(json.utf8))
        XCTAssertEqual(report.items.count, 2)
        XCTAssertTrue(report.items[0].notify)
        XCTAssertFalse(report.items[1].notify)
        XCTAssertEqual(report.items[1].episode, "abc")
    }
}
