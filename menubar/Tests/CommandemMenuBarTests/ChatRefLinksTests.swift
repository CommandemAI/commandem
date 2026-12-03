import AppKit
import XCTest
@testable import CommandemMenuBar

// Mission m-539f655a: Mission, commit, branch and lane references in chat prose
// become links in the one transcript document, with hover cards filled from a
// cache. Pure builders and a fake resolver; no window, no subprocess.
final class ChatRefLinksTests: XCTestCase {
    private var priorIndex: [String: MissionNameIndex.Entry] = [:]
    private var priorLanes: (@Sendable () -> [MentionLane])!
    private var priorGit: ChatRefCache.GitRunner!

    override func setUp() {
        super.setUp()
        priorIndex = MissionNameIndex.snapshot()
        priorLanes = ChatRefCache.shared.laneSource
        priorGit = ChatRefCache.shared.git
        ChatRefCache.shared.resetForTesting()
        ChatRefCache.shared.laneSource = {
            [MentionLane(project: "Commandem", agent: "claude", names: ["commandem-side", "commandem-claude-4"])]
        }
        MissionNameIndex.replaceAll([
            "m-539f655a": .init(project: "Commandem", missionID: "m-539f655a",
                                title: "Chat references become links", state: "now", openTasks: 3,
                                lastEvidence: "Verified by the focused tests"),
            "t-0123abcd": .init(project: "Commandem", missionID: "m-539f655a", title: "Write the detector",
                                state: "pending", missionTitle: "Chat references become links"),
        ])
    }

    override func tearDown() {
        MissionNameIndex.replaceAll(priorIndex)
        ChatRefCache.shared.laneSource = priorLanes
        ChatRefCache.shared.git = priorGit
        ChatRefCache.shared.resetForTesting()
        super.tearDown()
    }

    private let lanes: Set<String> = ["commandem-side", "commandem-claude-4"]

    private func kinds(_ text: String, code: Set<Int> = []) -> [(ChatRefKind, String)] {
        ChatRefDetector.matches(in: text, knownLanes: lanes, isCode: { code.contains($0) }).map { ($0.kind, $0.value) }
    }

    private func linkedTexts(_ s: NSAttributedString) -> [String] {
        var out: [String] = []
        s.enumerateAttribute(.link, in: NSRange(location: 0, length: s.length)) { v, r, _ in
            if v is URL { out.append((s.string as NSString).substring(with: r)) }
        }
        return out
    }

    private func render(_ md: String) -> NSAttributedString {
        let out = NSMutableAttributedString()
        TranscriptDoc.appendMarkdown(md, into: out,
                                     style: TranscriptDoc.Style(bodySize: 13, designName: "default"))
        return out
    }

    // MARK: detection

    func testEachReferenceTypeIsDetected() {
        let found = kinds("Landed 19e031a63 on agent/claude-4-negotiated-images; ping @commandem-side.")
        XCTAssertEqual(found.map { $0.0 }, [.commit, .branch, .lane])
        XCTAssertEqual(found.map { $0.1 }, ["19e031a63", "agent/claude-4-negotiated-images", "commandem-side"])
        XCTAssertEqual(kinds("on land/combined-2 now").map { $0.1 }, ["land/combined-2"])
        XCTAssertEqual(kinds("full sha 5f87cdfc3a1b2c4d5e6f708192a3b4c5d6e7f801.").map { $0.0 }, [.commit])
    }

    func testMainOnlyLinksWhereItReadsAsABranch() {
        XCTAssertEqual(kinds("merged to main.").map { $0.1 }, ["main"])
        XCTAssertEqual(kinds("pushed to origin/main and").map { $0.1 }, ["origin/main"])
        XCTAssertEqual(kinds("it is on main (verified)").map { $0.1 }, ["main"])
        XCTAssertTrue(kinds("the main reason is simple").isEmpty)
        XCTAssertTrue(kinds("to main street we go").isEmpty)
        XCTAssertEqual(kinds("run `main` here", code: Set(5..<9)).map { $0.1 }, ["main"])
    }

    func testNegativesAreNotLinked() {
        let negatives = [
            "see https://github.com/x/y/commit/19e031a63 for it",   // hex inside a URL
            "open /Users/me/work/deadbeef123/file.txt",            // a path
            "file.19e031a63.txt",                                  // a dotted filename
            "the build took 1234567890 ms",                        // a number
            "a long word: defaced and facade",                     // letters only
            "constant 0xdeadbeef1 is a literal",                   // a hex literal
            "id 123e4567-e89b-12d3-a456-426614174000 is a uuid",   // a UUID
            "?sha=19e031a63&x=1",                                  // a query value
            "mail me at name@example.com or @types/node",          // not lanes
            "ping @someone-unknown",                               // an unknown lane
            "agent/x is not agent/ at all agent",                  // too short is fine
        ]
        for text in negatives {
            let got = kinds(text).filter { $0.1 != "agent/x" }
            XCTAssertTrue(got.isEmpty, "\(text) -> \(got)")
        }
    }

    // MARK: the transcript document

    func testDocumentLinksProseAndLeavesFencedCodeAlone() {
        let md = """
        Landed 19e031a63 on agent/claude-4-negotiated-images for m-539f655a and t-0123abcd.
        Ask @commandem-side. Merged to main.

        ```
        git checkout agent/claude-4-negotiated-images && git show 5f87cdfc3
        ```
        """
        let doc = render(md)
        let linked = linkedTexts(doc)
        XCTAssertTrue(linked.contains("19e031a63"), "\(linked)")
        XCTAssertTrue(linked.contains("agent/claude-4-negotiated-images"), "\(linked)")
        XCTAssertTrue(linked.contains("@commandem-side"), "\(linked)")
        XCTAssertTrue(linked.contains("main"), "\(linked)")
        XCTAssertTrue(linked.contains { $0.hasPrefix("m-539f655a") }, "the Mission id keeps its existing link: \(linked)")
        XCTAssertTrue(linked.contains { $0.hasPrefix("t-0123abcd") }, "\(linked)")
        // Nothing inside the fence is linked.
        let fence = (doc.string as NSString).range(of: "git checkout")
        XCTAssertNotEqual(fence.location, NSNotFound)
        var i = fence.location
        while i < doc.length {
            XCTAssertNil(doc.attribute(.link, at: i, effectiveRange: nil), "link inside a fenced block at \(i)")
            i += 1
        }
    }

    func testInlineCodeHashIsLinkedAndKeepsItsCodeFont() {
        let doc = render("fixed in `19e031a63` today")
        let at = (doc.string as NSString).range(of: "19e031a63").location
        XCTAssertNotNil(doc.attribute(.link, at: at, effectiveRange: nil))
        let font = doc.attribute(.font, at: at, effectiveRange: nil) as? NSFont
        XCTAssertTrue(font?.fontDescriptor.symbolicTraits.contains(.monoSpace) ?? false)
    }

    func testTargetsRoundTripThroughTheLinkURL() {
        let m = ChatRefMatch(kind: .branch, range: NSRange(location: 0, length: 3), value: "agent/a-b")
        let url = ChatRefDetector.url(m)!
        XCTAssertEqual(ChatRefDetector.target(of: url), ChatRefTarget(kind: .branch, value: "agent/a-b"))
        XCTAssertEqual(ChatRefDetector.target(of: URL(string: "commandem://roadmap/Commandem/m-539f655a")!),
                       ChatRefTarget(kind: .mission, value: "m-539f655a"))
        XCTAssertEqual(ChatRefDetector.target(of: URL(string: "commandem://roadmap/Commandem/t-0123abcd")!),
                       ChatRefTarget(kind: .task, value: "t-0123abcd"))
        XCTAssertNil(ChatRefDetector.target(of: URL(string: "https://example.com/m-539f655a")!))
    }

    func testLaneEpochChangesWithTheLiveLaneSet() {
        let before = ChatRefCache.shared.laneEpoch
        XCTAssertEqual(ChatRefCache.shared.laneEpoch, before, "stable while the set is unchanged")
        ChatRefCache.shared.laneSource = { [] }
        XCTAssertNotEqual(ChatRefCache.shared.laneEpoch, before)
    }

    // MARK: cards

    func testMissionCardShowsNameStateOpenTasksAndEvidence() {
        let c = ChatRefCache.shared.card(for: ChatRefTarget(kind: .mission, value: "m-539f655a"), root: nil)
        XCTAssertEqual(c.title, "Chat references become links")
        XCTAssertTrue(c.lines.contains("State: now"), "\(c.lines)")
        XCTAssertTrue(c.lines.contains("3 open tasks"), "\(c.lines)")
        XCTAssertTrue(c.lines.contains { $0.hasPrefix("Last evidence: Verified") }, "\(c.lines)")
        let t = ChatRefCache.shared.card(for: ChatRefTarget(kind: .task, value: "t-0123abcd"), root: nil)
        XCTAssertEqual(t.title, "Write the detector")
        XCTAssertTrue(t.lines.contains { $0.hasPrefix("Task in Chat references") }, "\(t.lines)")
        let unknown = ChatRefCache.shared.card(for: ChatRefTarget(kind: .mission, value: "m-ffffffff"), root: nil)
        XCTAssertEqual(unknown.lines, ["Not in the loaded roadmap yet."])
    }

    func testLaneCardShowsProjectAndState() {
        let c = ChatRefCache.shared.card(for: ChatRefTarget(kind: .lane, value: "commandem-side"), root: nil)
        XCTAssertEqual(c.title, "@commandem-side")
        XCTAssertTrue(c.lines.contains("Project: Commandem"), "\(c.lines)")
        XCTAssertTrue(c.lines.contains { $0.hasPrefix("State: live") }, "\(c.lines)")
        let gone = ChatRefCache.shared.card(for: ChatRefTarget(kind: .lane, value: "nobody"), root: nil)
        XCTAssertEqual(gone.lines, ["Not live right now."])
    }

    /// The render and the hover read the cache only: a lookup that never
    /// finishes must not hold the caller, and the answer arrives later.
    func testCommitCardNeverBlocksAndFillsFromTheBackgroundResolver() {
        let gate = DispatchSemaphore(value: 0)
        let asked = LockedList()
        ChatRefCache.shared.git = { _, args in
            asked.append(args.joined(separator: " "))
            gate.wait()   // the fake git is slow until released
            if args.first == "log" { return "feat(chat): follow the negotiated images value" }
            if args.first == "rev-list" { return "0" }
            return "ok"
        }
        let target = ChatRefTarget(kind: .commit, value: "19e031a63")
        let start = Date()
        let first = ChatRefCache.shared.card(for: target, root: "/tmp/fixture")
        XCTAssertLessThan(Date().timeIntervalSince(start), 0.5, "a slow lookup must not block the caller")
        XCTAssertTrue(first.pending)
        XCTAssertEqual(first.lines, ["Looking up\u{2026}"])
        // Repeated reads while pending start no second lookup.
        _ = ChatRefCache.shared.card(for: target, root: "/tmp/fixture")
        for _ in 0..<8 { gate.signal() }
        let done = expectation(description: "resolved")
        DispatchQueue.global().async {
            for _ in 0..<200 {
                if !ChatRefCache.shared.card(for: target, root: "/tmp/fixture").pending { done.fulfill(); return }
                Thread.sleep(forTimeInterval: 0.025)
            }
        }
        wait(for: [done], timeout: 5)
        let c = ChatRefCache.shared.card(for: target, root: "/tmp/fixture")
        XCTAssertEqual(c.title, "feat(chat): follow the negotiated images value")
        XCTAssertTrue(c.lines.contains("On main"), "\(c.lines)")
        XCTAssertEqual(asked.items.filter { $0.hasPrefix("log") }.count, 1)
    }

    func testCommitNotOnMainAndUnknownCommit() async {
        ChatRefCache.shared.git = { _, args in
            switch args.first {
            case "log": return args.last == "aaaaaaa1" ? "wip: something" : nil
            case "rev-list": return "2"
            default: return "ok"
            }
        }
        let known = await ChatRefCache.resolveGit(ChatRefTarget(kind: .commit, value: "aaaaaaa1"),
                                                  root: "/tmp/x", git: ChatRefCache.shared.git)
        XCTAssertEqual(known.lines.last, "Not on main yet")
        let unknown = await ChatRefCache.resolveGit(ChatRefTarget(kind: .commit, value: "bbbbbbb2"),
                                                    root: "/tmp/x", git: ChatRefCache.shared.git)
        XCTAssertEqual(unknown.lines, ["Not found in this project."])
    }

    // MARK: incoming lane notes

    private let noteText = "Mission m-539f655a landed 19e031a63 on agent/claude-4-chat-ref-links; ask @commandem-claude-4."

    private func refLinks(_ s: NSAttributedString) -> [String] {
        var out: [String] = []
        s.enumerateAttribute(.link, in: NSRange(location: 0, length: s.length)) { v, r, _ in
            if let u = v as? URL, u.scheme == "commandem-ref" { out.append((s.string as NSString).substring(with: r)) }
        }
        return out
    }

    private func noteMessage(_ body: String, header: String = "[operator from @commandem-side] ") -> CommandemChat.ChatMessage {
        CommandemChat.ChatMessage(role: "user",
                                  text: ChatAutomaticReason.operatorNote.wirePrefix + header + body,
                                  automaticReason: .operatorNote)
    }

    @MainActor func testLaneNoteCardLinksRefsInBothNoteLooks() {
        defer { HarnessLookSwitch.note = .shipped }
        for look: NoteLookVariant in [.today, .shipped] {
            HarnessLookSwitch.note = look
            let frag = TranscriptDoc.fragment(noteMessage(noteText),
                                              style: TranscriptDoc.Style(bodySize: 13, designName: "default"))
            let linked = refLinks(frag)
            XCTAssertTrue(linked.contains("19e031a63"), "\(look): \(linked)")
            XCTAssertTrue(linked.contains("agent/claude-4-chat-ref-links"), "\(look): \(linked)")
            XCTAssertTrue(linked.contains("@commandem-claude-4"), "\(look): \(linked)")
            XCTAssertTrue(linkedTexts(frag).contains { $0.hasPrefix("m-539f655a") },
                          "\(look): the Mission id links to its page: \(linkedTexts(frag))")
        }
    }

    @MainActor func testOwnersTypedMessageAndOwnersNoteStayPlain() {
        defer { HarnessLookSwitch.note = .shipped }
        let style = TranscriptDoc.Style(bodySize: 13, designName: "default")
        let typed = CommandemChat.ChatMessage(role: "user", text: noteText)
        XCTAssertEqual(refLinks(TranscriptDoc.fragment(typed, style: style)), [], "the owner's typed text stays plain")
        for look: NoteLookVariant in [.today, .shipped] {
            HarnessLookSwitch.note = look
            let owner = noteMessage(noteText, header: "[operator from the owner] ")
            XCTAssertEqual(refLinks(TranscriptDoc.fragment(owner, style: style)), [], "\(look): the owner's own note stays plain")
        }
    }

    @MainActor func testFencedBlockInAPlainLaneNoteIsNotLinked() {
        HarnessLookSwitch.note = .today
        defer { HarnessLookSwitch.note = .shipped }
        let body = "done 19e031a63\n```\ngit show 5f87cdfc3\n```\nthen agent/x-y"
        let frag = TranscriptDoc.fragment(noteMessage(body),
                                          style: TranscriptDoc.Style(bodySize: 13, designName: "default"))
        let linked = refLinks(frag)
        XCTAssertTrue(linked.contains("19e031a63"), "\(linked)")
        XCTAssertTrue(linked.contains("agent/x-y"), "\(linked)")
        XCTAssertFalse(linked.contains("5f87cdfc3"), "a hash inside a fence is not linked: \(linked)")
    }
}

private final class LockedList: @unchecked Sendable {
    private let lock = NSLock()
    private var values: [String] = []
    func append(_ s: String) { lock.lock(); values.append(s); lock.unlock() }
    var items: [String] { lock.lock(); defer { lock.unlock() }; return values }
}
