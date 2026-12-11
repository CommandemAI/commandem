import AppKit
import XCTest
@testable import CommandemMenuBar

/// An answered option block becomes one decision row: the whole question (every
/// option in shown order), what was picked, single or multi. The shell only
/// builds the row; Go redacts, scores the override and skips incognito. Pure
/// value tests with an injected runner, so no process is spawned.
@MainActor
final class DecisionCaptureTests: XCTestCase {
    private func render(_ body: String, multi: Bool) -> NSAttributedString {
        TranscriptDoc.optionChips(body,
                                  style: TranscriptDoc.Style(bodySize: 13, designName: "default"),
                                  multi: multi)
    }

    private func firstLink(host: String, in s: NSAttributedString, after needle: String) -> URL? {
        var found: URL?
        s.enumerateAttribute(.link, in: NSRange(location: 0, length: s.length)) { v, _, stop in
            if let u = v as? URL, u.host == host { found = u; stop.pointee = true }
        }
        return found
    }

    /// (id, spec) per row of a single-select block, in order, from the links.
    private func rows(_ doc: NSAttributedString) -> [(id: Int, spec: String)] {
        var out: [(Int, String)] = []
        doc.enumerateAttribute(.link, in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            guard let u = v as? URL, u.host == "option" else { return }
            let c = u.pathComponents.filter { $0 != "/" }
            // Each row links twice (marker and chevron): one entry per id.
            if c.count == 2, let i = Int(c[0]), !out.contains(where: { $0.0 == i }) { out.append((i, c[1])) }
        }
        return out
    }

    func testSingleTapReportsTheWholeBlockAndThePosition() {
        let r = rows(render("Fix both\nFix one\nSkip", multi: false))
        XCTAssertEqual(r.count, 3, "each option link carries its block spec")
        let pick = TranscriptDoc.decisionPick(forOption: r[1].id, blockSpec: r[1].spec)
        XCTAssertEqual(pick, DecisionPick(options: ["Fix both", "Fix one", "Skip"], chosen: [1], multi: false))
    }

    /// Two blocks sharing an option text must not answer for each other (the
    /// old id-keyed registry let the later block overwrite the earlier one).
    func testSharedOptionTextStaysWithItsOwnBlock() {
        let a = rows(render("Yes\nNo", multi: false))
        let b = rows(render("Yes\nMaybe\nLater", multi: false))
        XCTAssertEqual(a[0].id, b[0].id, "same text, same content id")
        XCTAssertEqual(TranscriptDoc.decisionPick(forOption: a[0].id, blockSpec: a[0].spec)?.options, ["Yes", "No"])
        XCTAssertEqual(TranscriptDoc.decisionPick(forOption: b[0].id, blockSpec: b[0].spec)?.options,
                       ["Yes", "Maybe", "Later"])
    }

    func testVocabMatchesContract() throws {
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        url.appendPathComponent("contract/vocab.json")
        let o = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        XCTAssertEqual(o["decision_sources"] as? [String], DecisionSourceVocab.allCases.map(\.rawValue))
        XCTAssertEqual(o["decision_shells"] as? [String], DecisionShellVocab.allCases.map(\.rawValue))
    }

    /// A tap only stages; the row is written when the owner sends, and only if
    /// the sent text still carries the chosen option.
    func testTapStagesAndSendRecords() async {
        let cap = DecisionCapture()
        let receipt = Receipt()
        cap.runner = { args, stdin, _ in
            receipt.lock.lock(); receipt.args = args; receipt.stdin = stdin; receipt.count += 1; receipt.lock.unlock()
        }
        let pick = DecisionPick(options: ["Fix both", "Fix one"], chosen: [1], multi: false)
        cap.stage(pick, pane: "p1")
        try? await Task.sleep(nanoseconds: 200_000_000)
        XCTAssertEqual(receipt.count, 0, "a tap alone records nothing")
        XCTAssertFalse(cap.sent(text: "other", pane: "p2", project: "p", sessionID: nil,
                                privacy: "standard", commandemPath: nil), "another pane's send does not consume it")
        XCTAssertFalse(cap.sent(text: "something else entirely", pane: "p1", project: "p", sessionID: nil,
                                privacy: "standard", commandemPath: nil), "rewritten text records nothing")
        cap.stage(pick, pane: "p1")
        XCTAssertTrue(cap.sent(text: "ok\nFix one\nthanks", pane: "p1", project: "p", sessionID: nil,
                               privacy: "incognito", commandemPath: nil))
        for _ in 0..<50 where receipt.count == 0 { try? await Task.sleep(nanoseconds: 100_000_000) }
        XCTAssertEqual(receipt.count, 1)
        XCTAssertTrue(receipt.args.contains("incognito"))
        XCTAssertFalse(cap.sent(text: "Fix one", pane: "p1", project: "p", sessionID: nil,
                                privacy: "standard", commandemPath: nil), "one send consumes the pick")
    }

    /// An option inside a longer sentence is not the pick; its own line is.
    func testConfirmNeedsTheOptionsOwnLine() {
        let pick = DecisionPick(options: ["Yes", "No"], chosen: [0], multi: false)
        XCTAssertFalse(DecisionCapture.confirms(pick, sentText: "Yes, but only after the review"))
        XCTAssertFalse(DecisionCapture.confirms(pick, sentText: "Yesterday we shipped it"))
        XCTAssertTrue(DecisionCapture.confirms(pick, sentText: "Context\nYes\nmore"))
        XCTAssertTrue(DecisionCapture.confirms(pick, sentText: "  Yes  "))
    }

    /// The Admiral tab addresses the text ("@Admiral Yes"); the tapped "Yes" must
    /// still confirm, and a longer sentence must still not.
    func testAddressedAdmiralTurnStillConfirms() {
        let pick = DecisionPick(options: ["Yes", "No"], chosen: [0], multi: false)
        XCTAssertTrue(DecisionCapture.confirms(pick, sentText: "@Admiral Yes"))
        XCTAssertTrue(DecisionCapture.confirms(pick, sentText: "@codex Yes"))
        XCTAssertFalse(DecisionCapture.confirms(pick, sentText: "@Admiral\nnot Yes"))
        XCTAssertFalse(DecisionCapture.confirms(pick, sentText: "@Admiral \nnot Yes"))
        XCTAssertTrue(DecisionCapture.confirms(pick, sentText: "@Admiral Context\nYes"))
        XCTAssertFalse(DecisionCapture.confirms(pick, sentText: "@Admiral Yes, but later"))
        XCTAssertFalse(DecisionCapture.confirms(pick, sentText: "@Admiral No"))
    }

    /// A pick staged in one chat session is dropped by a send in another.
    func testSessionChangeDropsTheStagedPick() async {
        let cap = DecisionCapture()
        let receipt = Receipt()
        cap.runner = { _, _, _ in receipt.lock.lock(); receipt.count += 1; receipt.lock.unlock() }
        let pick = DecisionPick(options: ["A", "B"], chosen: [0], multi: false)
        cap.stage(pick, pane: "p", session: "s1")
        XCTAssertFalse(cap.sent(text: "A", pane: "p", project: "p", sessionID: "s2",
                                privacy: "standard", commandemPath: nil))
        XCTAssertFalse(cap.sent(text: "A", pane: "p", project: "p", sessionID: "s1",
                                privacy: "standard", commandemPath: nil), "the drop also consumed it")
        try? await Task.sleep(nanoseconds: 200_000_000)
        XCTAssertEqual(receipt.count, 0)
    }

    /// Wiring: submit() is private to a SwiftUI view, so this pins the source
    /// order instead. Capture runs only after an accepted send (after the
    /// normal-path sendOwnerMessage and the mention sendMention guard), never
    /// before the early-return branches and never at the tap.
    func testSubmitRecordsOnlyAfterAnAcceptedSend() throws {
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        url.appendPathComponent("menubar/Sources/CommandemMenuBar/ChatComposerViews.swift")
        let src = try String(contentsOf: url, encoding: .utf8)
        let start = try XCTUnwrap(src.range(of: "private func submit() {"))
        let end = try XCTUnwrap(src.range(of: "private func askOnSide()", range: start.upperBound..<src.endIndex))
        let body = String(src[start.upperBound..<end.lowerBound])
        XCTAssertFalse(body.contains("DecisionCapture.shared"), "submit() calls the helper only")
        let calls = body.ranges(of: "recordSentDecision(typedDraft)").map { body.distance(from: body.startIndex, to: $0.lowerBound) }
        XCTAssertEqual(calls.count, 2)
        let mention = try XCTUnwrap(body.range(of: "guard chat.sendMention("))
        let normal = try XCTUnwrap(body.range(of: "chat.sendOwnerMessage(UltracodeKeyword.outgoing", options: .backwards))
        XCTAssertGreaterThan(calls[0], body.distance(from: body.startIndex, to: mention.upperBound))
        XCTAssertGreaterThan(calls[1], body.distance(from: body.startIndex, to: normal.upperBound))
        let handoff = try XCTUnwrap(body.range(of: "AdmiralTab.handoff("))
        XCTAssertGreaterThan(calls[0], body.distance(from: body.startIndex, to: handoff.upperBound),
                             "the Admiral handoff and cross-project relay early-returns record nothing")
    }

    func testMultiSendReportsEveryCheckedPositionInOrder() {
        let doc = render("Tests\nDocs\nBump", multi: true)
        guard let toggle = firstLink(host: "optiontoggle", in: doc, after: ""),
              let spec = toggle.pathComponents.filter({ $0 != "/" }).last else { return XCTFail("no toggle link") }
        let ids = spec.split(separator: ",").compactMap { Int($0) }
        TranscriptDoc.toggleOption(ids[0]); TranscriptDoc.toggleOption(ids[2])
        defer { TranscriptDoc.clearOptionChecks() }
        let pick = TranscriptDoc.decisionPick(blockSpec: spec)
        XCTAssertEqual(pick, DecisionPick(options: ["Tests", "Docs", "Bump"], chosen: [0, 2], multi: true))
        TranscriptDoc.clearOptionChecks()
        XCTAssertNil(TranscriptDoc.decisionPick(blockSpec: spec), "nothing checked records nothing")
    }

    func testReturnRecordsTheOptionsAlreadyMergedByCheckboxTaps() throws {
        let doc = render("Tests\nDocs\nBump", multi: true)
        let first = try XCTUnwrap(firstLink(host: "optiontoggle", in: doc, after: ""))
        let spec = try XCTUnwrap(first.pathComponents.last)
        let ids = spec.split(separator: ",")
        let third = try XCTUnwrap(URL(string: "commandem-chat://optiontoggle/\(ids[2])/\(spec)"))
        let coordinator = AppKitTranscriptView.Coordinator()
        let cap = DecisionCapture()
        cap.runner = { _, _, _ in }
        var draft = ""
        var staged: DecisionPick?
        coordinator.actions = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {},
            toggleTool: { _ in }, openFile: { _ in },
            onOptionsSelectionChanged: { draft = $0.joined(separator: "\n") },
            onDecision: {
                staged = $0
                cap.stage($0, pane: "p")
            })
        TranscriptDoc.clearOptionChecks()
        defer { TranscriptDoc.clearOptionChecks() }
        let view = NSTextView()
        XCTAssertTrue(coordinator.textView(view, clickedOnLink: first, at: 0))
        XCTAssertTrue(coordinator.textView(view, clickedOnLink: third, at: 0))
        XCTAssertEqual(draft, "Tests\nBump")
        XCTAssertEqual(staged, DecisionPick(options: ["Tests", "Docs", "Bump"], chosen: [0, 2], multi: true))
        XCTAssertTrue(cap.sent(text: draft, pane: "p", project: "p", sessionID: nil,
                               privacy: "standard", commandemPath: nil))
        XCTAssertTrue(coordinator.textView(view, clickedOnLink: first, at: 0))
        XCTAssertTrue(coordinator.textView(view, clickedOnLink: third, at: 0))
        XCTAssertEqual(draft, "")
        XCTAssertFalse(cap.sent(text: "Bump", pane: "p", project: "p", sessionID: nil,
                                privacy: "standard", commandemPath: nil))
    }

    func testRowJSONShapeAndArguments() throws {
        let pick = DecisionPick(options: ["A", "B"], chosen: [1], multi: false)
        let json = DecisionCapture.rowJSON(pick, project: "Commandem", sessionID: "s1")
        let o = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(json.utf8)) as? [String: Any])
        XCTAssertEqual(o["source"] as? String, "chat_option")
        XCTAssertEqual(o["shell"] as? String, "macos")
        XCTAssertEqual(o["recommended"] as? Int, 0)
        XCTAssertEqual(o["chosen"] as? [Int], [1])
        XCTAssertEqual(DecisionCapture.arguments(privacy: "incognito"),
                       ["decision", "record", "--privacy", "incognito", "--json", "-"])
    }

    private final class Receipt: @unchecked Sendable {
        let lock = NSLock()
        var args: [String] = [], stdin = "", count = 0
    }

    func testRecordHandsRowToRunnerWithPrivacyAndNothingForEmptyPick() async {
        let cap = DecisionCapture()
        let receipt = Receipt()
        let done = expectation(description: "runner")
        cap.runner = { args, stdin, _ in
            receipt.lock.lock(); receipt.args = args; receipt.stdin = stdin; receipt.lock.unlock()
            done.fulfill()
        }
        cap.record(DecisionPick(options: ["A"], chosen: [], multi: false), project: "p", sessionID: nil,
                   privacy: "standard", commandemPath: nil)
        cap.record(DecisionPick(options: ["A", "B"], chosen: [0], multi: false), project: "p", sessionID: nil,
                   privacy: "incognito", commandemPath: nil)
        await fulfillment(of: [done], timeout: 5)
        XCTAssertTrue(receipt.args.contains("incognito"))
        XCTAssertTrue(receipt.stdin.contains("\"chosen\":[0]"))
    }
}
