import AppKit
import XCTest
@testable import CommandemMenuBar

// Bare m-/t- ids in chat prose (paragraphs, headings, lists, quotes) and the
// activity feed link to their Mission and show its name (Mission m-3b4be1fb).
// Pure document builders, no window. A fence stays literal.
final class MissionNameLinkTests: XCTestCase {
    private var priorIndex: [String: MissionNameIndex.Entry] = [:]
    private var priorProjects: Set<String> = []

    override func setUp() {
        super.setUp()
        priorIndex = MissionNameIndex.snapshot()
        priorProjects = TranscriptDoc.knownProjectNames
        MissionNameIndex.replaceAll([
            "m-3b4be1fb": .init(project: "Commandem", missionID: "m-3b4be1fb",
                                title: "Chat shows Mission and task names"),
            "t-22966361": .init(project: "Commandem", missionID: "m-3b4be1fb",
                                title: "Link bare ids"),
        ])
        TranscriptDoc.knownProjectNames = ["Commandem"]
    }

    override func tearDown() {
        MissionNameIndex.replaceAll(priorIndex)
        TranscriptDoc.knownProjectNames = priorProjects
        super.tearDown()
    }

    private func links(_ s: NSAttributedString) -> [String] {
        var out: [String] = []
        s.enumerateAttribute(.link, in: NSRange(location: 0, length: s.length)) { v, _, _ in
            if let u = v as? URL { out.append(u.absoluteString) }
        }
        return out
    }

    private func render(_ md: String) -> NSAttributedString {
        let out = NSMutableAttributedString()
        TranscriptDoc.appendMarkdown(md, into: out,
                                     style: TranscriptDoc.Style(bodySize: 13, designName: "default"))
        return out
    }

    func testBareMissionIDLinksAndShowsTitle() {
        let s = NSMutableAttributedString(string: "see m-3b4be1fb now")
        TranscriptDoc.linkBareMissionIDs(s)
        XCTAssertEqual(s.string, "see m-3b4be1fb (Chat shows Mission and task names) now")
        // One coalesced run: the link covers the id and the appended name.
        XCTAssertEqual(links(s), ["commandem://roadmap/Commandem/m-3b4be1fb"])
        var covered = NSRange(location: 0, length: 0)
        _ = s.attribute(.link, at: 4, effectiveRange: &covered)
        XCTAssertEqual((s.string as NSString).substring(with: covered),
                       "m-3b4be1fb (Chat shows Mission and task names)")
    }

    func testBacktickedTaskIDLinksToItsMissionAndKeepsCodeFont() {
        let doc = render("done: `t-22966361` today")
        XCTAssertTrue(doc.string.contains("t-22966361 (Link bare ids)"), doc.string)
        XCTAssertEqual(Set(links(doc)), ["commandem://roadmap/Commandem/m-3b4be1fb"])
        let at = (doc.string as NSString).range(of: "t-22966361").location
        let idFont = doc.attribute(.font, at: at, effectiveRange: nil) as? NSFont
        XCTAssertTrue(idFont?.fontDescriptor.symbolicTraits.contains(.monoSpace) == true,
                      "the id keeps its code styling")
        let titleAt = (doc.string as NSString).range(of: "Link bare ids").location
        let titleFont = doc.attribute(.font, at: titleAt, effectiveRange: nil) as? NSFont
        XCTAssertTrue(titleFont?.fontDescriptor.symbolicTraits.contains(.monoSpace) == false,
                      "the appended name is not code-styled")
    }

    func testUnknownIDStaysPlain() {
        let s = NSMutableAttributedString(string: "see m-deadbeef and t-00000000")
        TranscriptDoc.linkBareMissionIDs(s)
        XCTAssertEqual(s.string, "see m-deadbeef and t-00000000")
        XCTAssertTrue(links(s).isEmpty)
    }

    func testProjectPrefixedRefIsUnchanged() {
        let doc = render("continue Commandem@m-3b4be1fb please")
        XCTAssertEqual(doc.string.trimmingCharacters(in: .whitespacesAndNewlines),
                       "continue Commandem@m-3b4be1fb please")
        XCTAssertEqual(links(doc), ["commandem://roadmap/Commandem/m-3b4be1fb"])
    }

    func testLongTitleIsCapped() {
        MissionNameIndex.replaceAll(["m-3b4be1fb": .init(project: "Commandem", missionID: "m-3b4be1fb",
                                                         title: String(repeating: "x", count: 200))])
        let s = NSMutableAttributedString(string: "m-3b4be1fb")
        TranscriptDoc.linkBareMissionIDs(s)
        XCTAssertLessThanOrEqual(s.length, 10 + 3 + 60)
    }

    /// Agents write ids in headings, bullets and quotes. Those blocks used to
    /// skip the namer, so the id stayed plain text. A fence stays literal.
    func testHeadingListAndQuoteBareIDsShowNames() {
        let doc = render("""
        ## m-3b4be1fb

        - next `t-22966361`

        > see m-3b4be1fb
        """)
        let text = doc.string
        let named = "m-3b4be1fb (Chat shows Mission and task names)"
        XCTAssertEqual(text.components(separatedBy: named).count - 1, 2, text)
        XCTAssertTrue(text.contains("t-22966361 (Link bare ids)"), text)
        XCTAssertEqual(Set(links(doc)), ["commandem://roadmap/Commandem/m-3b4be1fb"])
        let at = (text as NSString).range(of: "t-22966361").location
        let idFont = doc.attribute(.font, at: at, effectiveRange: nil) as? NSFont
        XCTAssertTrue(idFont?.fontDescriptor.symbolicTraits.contains(.monoSpace) == true,
                      "the id inside the bullet keeps its code styling")
        let titleAt = (text as NSString).range(of: "Link bare ids").location
        let titleFont = doc.attribute(.font, at: titleAt, effectiveRange: nil) as? NSFont
        XCTAssertTrue(titleFont?.fontDescriptor.symbolicTraits.contains(.monoSpace) == false,
                      "the name after a backticked list id is not code-styled")
    }

    func testFencedBareIDStaysLiteral() {
        let doc = render("```\nm-3b4be1fb\n```")
        XCTAssertFalse(doc.string.contains("(Chat shows Mission and task names)"), doc.string)
        XCTAssertFalse(links(doc).contains("commandem://roadmap/Commandem/m-3b4be1fb"))
    }

    func testActivityFeedLinksBareIDs() {
        let out = ActivityRefLink.attributed("landed m-3b4be1fb and unknown m-deadbeef")
        let text = String(out.characters)
        XCTAssertEqual(text, "landed m-3b4be1fb (Chat shows Mission and task names) and unknown m-deadbeef")
        let linked = out.runs.compactMap { $0.link?.absoluteString }
        XCTAssertFalse(linked.isEmpty)
        XCTAssertTrue(linked.allSatisfy { $0 == "commandem://roadmap/Commandem/m-3b4be1fb" })
    }
}
