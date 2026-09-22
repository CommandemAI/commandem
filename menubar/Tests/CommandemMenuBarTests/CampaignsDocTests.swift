import AppKit
import XCTest
@testable import CommandemMenuBar

/// The campaigns section, after it stopped being N SwiftUI cards.
///
/// The port is only honest if the CONTROLS survived it. A document that looks
/// like the old rows but quietly dropped "remove this campaign" would be a
/// regression dressed as a performance win — and this codebase has shipped
/// that shape once already (the mission actions retreating behind selection,
/// which read to the owner as features being deleted).
final class CampaignsDocTests: XCTestCase {

    private func ms(_ title: String, status: String, done: Int? = nil,
                    total: Int? = nil, why: String? = nil) -> RoadmapCampaign {
        RoadmapCampaign(title: title, why: why, status: status, due: nil,
                         missions_done: done, missions_total: total)
    }

    private func links(_ doc: NSAttributedString) -> [String] {
        var hosts: [String] = []
        doc.enumerateAttribute(.link, in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            if let u = v as? URL, let h = u.host { hosts.append(h) }
        }
        return hosts
    }

    func testEveryPerRowControlSurvivedThePort() {
        let doc = RoadmapView.campaignsDoc(
            campaigns: [ms("Ship publicly", status: "now", done: 3, total: 5)],
            display: [0], missions: [])
        let hosts = Set(links(doc))
        XCTAssertTrue(hosts.contains("mstatus"), "the status pill must still cycle")
        XCTAssertTrue(hosts.contains("mchat"), "hand-to-chat must survive the port")
        XCTAssertTrue(hosts.contains("mrm"), "remove must survive the port -- a document that "
                      + "silently drops a control is a regression dressed as a perf win")
    }

    func testTheCardAndItsProgressBarAreDrawn() {
        let doc = RoadmapView.campaignsDoc(
            campaigns: [ms("Ship publicly", status: "now", done: 3, total: 5)],
            display: [0], missions: [])
        var cards = 0, bars = 0
        doc.enumerateAttribute(DocDecor.cardAttr, in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            if v is CardDecoration { cards += 1 }
        }
        doc.enumerateAttribute(DocDecor.barAttr, in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            if let b = v as? BarDecoration { bars += 1; XCTAssertEqual(b.fraction, 0.6, accuracy: 0.001) }
        }
        XCTAssertEqual(cards, 1, "one card per campaign")
        XCTAssertEqual(bars, 1, "carrying its own 3/5")
    }

    /// A campaign with no mission counts must not draw a bar at all rather than
    /// drawing an empty one, which would read as "zero progress" when the
    /// truth is "not tracked".
    func testNoCountsMeansNoBar() {
        let doc = RoadmapView.campaignsDoc(
            campaigns: [ms("Unscoped goal", status: "later")], display: [0], missions: [])
        var bars = 0
        doc.enumerateAttribute(DocDecor.barAttr, in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            if v is BarDecoration { bars += 1 }
        }
        XCTAssertEqual(bars, 0)
    }

    /// The goal-to-work link: a Campaign names the in-flight Missions that serve
    /// it, and each is clickable through to the editor.
    func testInFlightMissionsAreNamedAndLinked() {
        let missions = [
            RoadmapMission(title: "Public README pass", status: "now", note: nil,
                         campaign: "Ship publicly", tasks: nil),
            RoadmapMission(title: "Later thing", status: "next", note: nil,
                         campaign: "Ship publicly", tasks: nil),
            RoadmapMission(title: "Unrelated", status: "now", note: nil,
                         campaign: "Other goal", tasks: nil),
        ]
        let doc = RoadmapView.campaignsDoc(
            campaigns: [ms("Ship publicly", status: "now")], display: [0], missions: missions)
        XCTAssertTrue(doc.string.contains("Public README pass"))
        XCTAssertFalse(doc.string.contains("Unrelated"), "another goal's work must not appear here")
        XCTAssertTrue(doc.string.contains("1 queued"), "the non-now remainder is a count")
        XCTAssertTrue(links(doc).contains("mission"), "a named Mission links to its editor")
    }

    /// Out-of-range indices are skipped rather than crashing: `display` is
    /// computed separately from `campaigns`, so a stale ordering must degrade.
    func testStaleDisplayIndicesAreSkipped() {
        let doc = RoadmapView.campaignsDoc(
            campaigns: [ms("Only one", status: "now")], display: [0, 5, -1], missions: [])
        XCTAssertTrue(doc.string.contains("Only one"))
    }

    func testLongTitlesAndNotesAreCapped() {
        let long = String(repeating: "x", count: 400)
        let doc = RoadmapView.campaignsDoc(
            campaigns: [ms(long, status: "now", why: long)], display: [0], missions: [])
        XCTAssertLessThan(doc.string.count, 400,
                          "a document is not a render cap by itself -- titles and notes are clamped")
    }
}
