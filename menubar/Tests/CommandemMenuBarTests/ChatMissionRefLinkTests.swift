import AppKit
import XCTest
@testable import CommandemMenuBar

// <project>#<n> phase refs in chat prose linkify to the cross-project deep link
// -- but only for REGISTERED projects (phase 175 linkify).
final class ChatMissionRefLinkTests: XCTestCase {

    override func tearDown() {
        TranscriptDoc.knownProjectNames = []
        super.tearDown()
    }

    private func links(_ s: NSAttributedString) -> [String] {
        var out: [String] = []
        s.enumerateAttribute(.link, in: NSRange(location: 0, length: s.length)) { v, _, _ in
            if let u = v as? URL { out.append(u.absoluteString) }
        }
        return out
    }

    func testLinkifiesKnownProjectRefs() {
        TranscriptDoc.knownProjectNames = ["commandem", "climber"]
        let s = NSMutableAttributedString(string: "see commandem#175 and climber#1 here")
        TranscriptDoc.linkMissionRefs(s)
        let ls = links(s)
        XCTAssertTrue(ls.contains("commandem://roadmap/commandem/175"))
        XCTAssertTrue(ls.contains("commandem://roadmap/climber/1"))
    }

    func testLinkifiesDurableMissionRefs() {
        TranscriptDoc.knownProjectNames = ["commandem"]
        let s = NSMutableAttributedString(string: "continue commandem@m-12abcdef")
        TranscriptDoc.linkMissionRefs(s)
        XCTAssertEqual(links(s), ["commandem://roadmap/commandem/m-12abcdef"])
    }

    func testDoesNotLinkifyUnknownProject() {
        TranscriptDoc.knownProjectNames = ["commandem"]
        let s = NSMutableAttributedString(string: "unrelated foo#3 mention")
        TranscriptDoc.linkMissionRefs(s)
        XCTAssertTrue(links(s).isEmpty, "an unregistered name must stay plain text")
    }

    func testBareHashIsNotAMissionRef() {
        // A bare "#4" is the CURRENT-project ref (linkRoadmapRefs' job); the
        // cross-project linkifier must not touch it.
        TranscriptDoc.knownProjectNames = ["commandem"]
        let s = NSMutableAttributedString(string: "look at #4 there")
        TranscriptDoc.linkMissionRefs(s)
        XCTAssertTrue(links(s).isEmpty)
    }

    func testCaseInsensitiveLinksCanonicalName() {
        TranscriptDoc.knownProjectNames = ["commandem"]
        let s = NSMutableAttributedString(string: "Commandem#5")
        TranscriptDoc.linkMissionRefs(s)
        // Links to the CANONICAL (registered) casing, not the typed casing.
        XCTAssertEqual(links(s), ["commandem://roadmap/commandem/5"])
    }

    func testEmptyKnownProjectsIsNoOp() {
        TranscriptDoc.knownProjectNames = []
        let s = NSMutableAttributedString(string: "commandem#175")
        TranscriptDoc.linkMissionRefs(s)
        XCTAssertTrue(links(s).isEmpty)
    }
}
