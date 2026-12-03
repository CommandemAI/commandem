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
        ChatRefCache.shared.now = { Date() }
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
            case "log": return args.contains("aaaaaaa1") ? "wip: something" : nil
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

    // MARK: review findings (Mission m-539f655a)

    private func waitUntil(_ what: String, timeout: TimeInterval = 10, _ cond: @escaping () -> Bool) {
        let done = expectation(description: what)
        DispatchQueue.global().async {
            for _ in 0..<Int(timeout / 0.02) { if cond() { done.fulfill(); return }; Thread.sleep(forTimeInterval: 0.02) }
        }
        wait(for: [done], timeout: timeout + 2)
    }

    /// Many distinct references never exceed the lookup caps: at most 4 git
    /// calls at once, and a repeated read of one key starts no second lookup.
    func testManyDistinctRefsKeepGitConcurrencyBounded() {
        let gate = DispatchSemaphore(value: 0)
        let counters = ConcurrencyCounter()
        ChatRefCache.shared.git = { _, args in
            counters.enter()
            gate.wait()
            counters.leave()
            return args.first == "log" ? "subject" : "0"
        }
        for i in 0..<100 {
            let hex = String(format: "%07x", 0xabc0000 + i)
            _ = ChatRefCache.shared.card(for: ChatRefTarget(kind: .commit, value: hex + "a"), root: "/tmp/fixture")
            _ = ChatRefCache.shared.card(for: ChatRefTarget(kind: .commit, value: hex + "a"), root: "/tmp/fixture") // dedupe
        }
        Thread.sleep(forTimeInterval: 0.3)
        XCTAssertLessThanOrEqual(counters.peak, ChatRefCache.maxConcurrent, "concurrent git lookups are capped")
        XCTAssertLessThanOrEqual(ChatRefCache.shared.queuedCountForTesting, ChatRefCache.maxQueued)
        for _ in 0..<2000 { gate.signal() }
        waitUntil("drained") { ChatRefCache.shared.queuedCountForTesting == 0 && counters.current == 0 }
        XCTAssertLessThanOrEqual(counters.peak, ChatRefCache.maxConcurrent)
    }

    /// The card cache is a bounded LRU: after more distinct refs than it holds,
    /// the oldest is looked up again instead of staying cached forever.
    func testCardCacheIsABoundedLRU() {
        let logCalls = LockedList()
        ChatRefCache.shared.git = { _, args in
            if args.first == "log" { logCalls.append(args.joined(separator: " ")) }
            return args.first == "log" ? "subject" : "0"
        }
        func hex(_ i: Int) -> String { String(format: "%08x", 0x1000000 + i) }
        let n = ChatRefCache.maxCards + 40
        for i in 0..<n {
            let t = ChatRefTarget(kind: .commit, value: hex(i))
            _ = ChatRefCache.shared.card(for: t, root: "/tmp/fixture")
            waitUntil("resolved \(i)") { !ChatRefCache.shared.card(for: t, root: "/tmp/fixture").pending }
        }
        XCTAssertLessThanOrEqual(ChatRefCache.shared.cachedCardCountForTesting, ChatRefCache.maxCards)
        let before = logCalls.items.count
        _ = ChatRefCache.shared.card(for: ChatRefTarget(kind: .commit, value: hex(0)), root: "/tmp/fixture")
        waitUntil("oldest looked up again") { logCalls.items.count > before }
    }

    /// A reference that is not a plain hash or ref name is never handed to git,
    /// and every user-derived revision is followed by `--`.
    func testUnsafeRefsNeverReachGitAndRevisionsEndWithDoubleDash() async {
        let calls = LockedList()
        let git: ChatRefCache.GitRunner = { _, args in calls.append(args.joined(separator: " ")); return "ok" }
        for bad in ["-oops", "--output=x", "-", "--upload-pack=touch /tmp/x", "a b", "x\n--stat", ".hidden", "agent/../x"] {
            let c = await ChatRefCache.resolveGit(ChatRefTarget(kind: .branch, value: bad), root: "/tmp/x", git: git)
            XCTAssertEqual(c.title, "Not a usable reference", bad)
        }
        let c = await ChatRefCache.resolveGit(ChatRefTarget(kind: .commit, value: "--output=xxxxxxx"), root: "/tmp/x", git: git)
        XCTAssertEqual(c.title, "Not a usable reference")
        XCTAssertTrue(calls.items.isEmpty, "git was called for an unusable ref: \(calls.items)")
        XCTAssertNil(ChatRefDetector.target(of: URL(string: "commandem-ref://branch/--output=x")!))
        XCTAssertNil(ChatRefDetector.target(of: URL(string: "commandem-ref://commit/-oops")!))
        _ = await ChatRefCache.resolveGit(ChatRefTarget(kind: .commit, value: "19e031a63"), root: "/tmp/x", git: git)
        for line in calls.items where line.hasPrefix("log") || line.hasPrefix("rev-list") {
            XCTAssertTrue(line.hasSuffix(" --"), "a revision must be followed by --: \(line)")
        }
        XCTAssertFalse(calls.items.contains { $0.split(separator: " ").contains { $0.hasPrefix("-") && $0 != "-1" && $0 != "--" && $0 != "--count" && $0 != "--format=%s" && $0 != "--verify" && $0 != "--quiet" } })
    }

    /// The commit subject is capped and cleaned before it is shown.
    func testCommitSubjectIsCappedAndStrippedOfBidiAndControls() async {
        let evil = "fix \u{202E}gnp.exe\u{202C} \u{2066}x\u{2069} tab\there \u{0007}bell \u{0085}nel " + String(repeating: "long ", count: 80)
        let git: ChatRefCache.GitRunner = { _, args in args.first == "log" ? evil : "0" }
        let c = await ChatRefCache.resolveGit(ChatRefTarget(kind: .commit, value: "19e031a63"), root: "/tmp/x", git: git)
        XCTAssertLessThanOrEqual(c.title.count, ChatRefCache.subjectLimit)
        for u in c.title.unicodeScalars {
            XCTAssertFalse((0x202A...0x202E).contains(u.value) || (0x2066...0x2069).contains(u.value), "bidi U+\(String(u.value, radix: 16))")
            XCTAssertFalse(u.value < 0x20 || (0x7F...0x9F).contains(u.value), "control U+\(String(u.value, radix: 16))")
        }
        XCTAssertTrue(c.title.hasPrefix("fix gnp.exe x tab here bell nel"), c.title)
    }

    /// "Not on main yet" and "not found" refresh after a short TTL; "On main" stays.
    func testNegativeAnswersExpireSoonerThanPositiveOnes() {
        let clock = ClockBox(Date(timeIntervalSince1970: 1_800_000_000))
        ChatRefCache.shared.now = { clock.value }
        let onMain = LockedFlag()
        let logCalls = LockedList()
        ChatRefCache.shared.git = { _, args in
            if args.first == "log" { logCalls.append("log") }
            if args.first == "log" { return "subject" }
            if args.first == "rev-list" { return onMain.value ? "0" : "3" }
            return "ok"
        }
        let t = ChatRefTarget(kind: .commit, value: "19e031a63")
        _ = ChatRefCache.shared.card(for: t, root: "/tmp/fixture")
        waitUntil("first") { !ChatRefCache.shared.card(for: t, root: "/tmp/fixture").pending }
        XCTAssertEqual(ChatRefCache.shared.card(for: t, root: "/tmp/fixture").lines.last, "Not on main yet")
        // Within the negative TTL: served from cache, no new lookup.
        clock.value = clock.value.addingTimeInterval(ChatRefCache.negativeTTL - 1)
        XCTAssertEqual(ChatRefCache.shared.card(for: t, root: "/tmp/fixture").lines.last, "Not on main yet")
        XCTAssertEqual(logCalls.items.count, 1)
        // Past it, with the commit now on main: a fresh lookup, then the new answer.
        onMain.value = true
        clock.value = clock.value.addingTimeInterval(2)
        _ = ChatRefCache.shared.card(for: t, root: "/tmp/fixture")
        waitUntil("refreshed") { ChatRefCache.shared.card(for: t, root: "/tmp/fixture").lines.last == "On main" }
        XCTAssertEqual(logCalls.items.count, 2)
        // A positive answer is still served well past the negative TTL.
        clock.value = clock.value.addingTimeInterval(ChatRefCache.negativeTTL * 5)
        XCTAssertEqual(ChatRefCache.shared.card(for: t, root: "/tmp/fixture").lines.last, "On main")
        XCTAssertEqual(logCalls.items.count, 2)
    }
}

private final class ClockBox: @unchecked Sendable {
    private let lock = NSLock(); private var d: Date
    init(_ d: Date) { self.d = d }
    var value: Date { get { lock.lock(); defer { lock.unlock() }; return d } set { lock.lock(); d = newValue; lock.unlock() } }
}
private final class LockedFlag: @unchecked Sendable {
    private let lock = NSLock(); private var b = false
    var value: Bool { get { lock.lock(); defer { lock.unlock() }; return b } set { lock.lock(); b = newValue; lock.unlock() } }
}
private final class ConcurrencyCounter: @unchecked Sendable {
    private let lock = NSLock(); private var cur = 0; private var high = 0
    func enter() { lock.lock(); cur += 1; high = max(high, cur); lock.unlock() }
    func leave() { lock.lock(); cur -= 1; lock.unlock() }
    var peak: Int { lock.lock(); defer { lock.unlock() }; return high }
    var current: Int { lock.lock(); defer { lock.unlock() }; return cur }
}

private final class LockedList: @unchecked Sendable {
    private let lock = NSLock()
    private var values: [String] = []
    func append(_ s: String) { lock.lock(); values.append(s); lock.unlock() }
    var items: [String] { lock.lock(); defer { lock.unlock() }; return values }
}
