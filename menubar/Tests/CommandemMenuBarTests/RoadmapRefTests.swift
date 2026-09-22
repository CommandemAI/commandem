import AppKit
import XCTest
@testable import CommandemMenuBar

/// Clickable roadmap references in chat prose.
///
/// OWNER (2026-08-21): "can we make it so that when phases and sub-phases and
/// milestones are mentioned in chat that they can be clicked to access their
/// roadmap views?" A reference is a range of text with a URL, so in a
/// DOCUMENT it costs one attribute and zero layout -- the same mechanism the
/// per-message actions and the diff's Stage/Discard already ride.
final class RoadmapRefTests: XCTestCase {

    private func refs(_ text: String) -> [(String, TranscriptDoc.RoadmapRef)] {
        let out = NSMutableAttributedString(string: text)
        TranscriptDoc.linkRoadmapRefs(out)
        var found: [(String, TranscriptDoc.RoadmapRef)] = []
        out.enumerateAttribute(.link, in: NSRange(location: 0, length: out.length)) { v, r, _ in
            guard let u = v as? URL, let ref = TranscriptDoc.parseRoadmapRef(u) else { return }
            found.append(((text as NSString).substring(with: r), ref))
        }
        return found
    }

    func testRecognisesTheFormsAnAgentActuallyWrites() {
        XCTAssertEqual(refs("see Mission 4 for details").map(\.1),
                       [TranscriptDoc.RoadmapRef(mission: 4)])
        XCTAssertEqual(refs("Mission 4.2 is the gate").map(\.1),
                       [TranscriptDoc.RoadmapRef(mission: 4, task: 2)])
        XCTAssertEqual(refs("see phase 4 for details").map(\.1),
                       [TranscriptDoc.RoadmapRef(mission: 4)])
        XCTAssertEqual(refs("Phase 4.2 is the gate").map(\.1),
                       [TranscriptDoc.RoadmapRef(mission: 4, task: 2)])
        XCTAssertEqual(refs("landed in #12").map(\.1),
                       [TranscriptDoc.RoadmapRef(mission: 12)])
        XCTAssertEqual(refs("#12.3 is still open").map(\.1),
                       [TranscriptDoc.RoadmapRef(mission: 12, task: 3)])
        XCTAssertEqual(refs("blocked on C2").map(\.1),
                       [TranscriptDoc.RoadmapRef(campaign: 2)])
        XCTAssertEqual(refs("Campaign 2 is at risk").map(\.1),
                       [TranscriptDoc.RoadmapRef(campaign: 2)])
        XCTAssertEqual(refs("blocked on M2").map(\.1),
                       [TranscriptDoc.RoadmapRef(campaign: 2)])
    }

    /// DELIBERATELY NARROW. A bare "4.2" is not a reference: version numbers,
    /// ratios, timings and measurements all look exactly like that, and a
    /// false link in prose is more annoying than a missing one.
    func testDoesNotLinkThingsThatMerelyLookLikeNumbers() {
        for text in ["the fix took 0.18s", "measured 4.2x faster",
                     "upgrade to 2.1.165", "a 5.5s hang", "swift 6.3"] {
            XCTAssertTrue(refs(text).isEmpty,
                          "\"\(text)\" must not produce a roadmap link -- a false link in prose is "
                          + "worse than a missing one")
        }
    }

    /// A reference already inside a link (an action run, a file link) must not
    /// be hijacked.
    func testExistingLinksAreLeftAlone() {
        let out = NSMutableAttributedString(string: "see phase 4")
        let existing = URL(string: "https://example.com")!
        out.addAttribute(.link, value: existing, range: NSRange(location: 4, length: 7))
        TranscriptDoc.linkRoadmapRefs(out)
        let got = out.attribute(.link, at: 4, effectiveRange: nil) as? URL
        XCTAssertEqual(got, existing, "an existing link must win")
    }

    /// URLs round-trip, so what the transcript writes is what the roadmap
    /// reads -- the two halves cannot drift.
    func testURLsRoundTrip() {
        for ref in [TranscriptDoc.RoadmapRef(mission: 7),
                    TranscriptDoc.RoadmapRef(mission: 7, task: 3),
                    TranscriptDoc.RoadmapRef(campaign: 1)] {
            let u = TranscriptDoc.roadmapRefURL(ref)
            XCTAssertNotNil(u)
            XCTAssertEqual(TranscriptDoc.parseRoadmapRef(u!), ref)
        }
    }

    func testLegacyPhaseAndMilestoneURLsStillParse() {
        XCTAssertEqual(
            TranscriptDoc.parseRoadmapRef(URL(string: "commandem-roadmap://phase/7")!),
            TranscriptDoc.RoadmapRef(mission: 7))
        XCTAssertEqual(
            TranscriptDoc.parseRoadmapRef(URL(string: "commandem-roadmap://milestone/2")!),
            TranscriptDoc.RoadmapRef(campaign: 2))
    }

    /// The task NUMBER shown beside a checkbox is the CLI's own addressing:
    /// `--set 4 --toggle-task 2` is "4.2". Both are 1-based (roadmap.go:
    /// `tIdx > 0` then `Tasks[tIdx-1]`), and enumerated() is 0-based, so the
    /// +1s are what keep a label from pointing at the neighbouring task.
    func testTaskNumberMatchesCLIAddressing() {
        XCTAssertEqual(RoadmapView.taskNumber(mission: 0, task: 0), "1.1")
        XCTAssertEqual(RoadmapView.taskNumber(mission: 3, task: 1), "4.2")
    }
}
