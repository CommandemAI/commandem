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

    func testSingleTapReportsTheWholeBlockAndThePosition() {
        let doc = render("Fix both\nFix one\nSkip", multi: false)
        var urls: [URL] = []
        doc.enumerateAttribute(.link, in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            if let u = v as? URL, u.host == "option" { urls.append(u) }
        }
        // Each row links twice (marker and chevron): keep one id per row, in order.
        var ids: [Int] = []
        for u in urls {
            if let i = Int(u.pathComponents.filter({ $0 != "/" }).first ?? ""), !ids.contains(i) { ids.append(i) }
        }
        XCTAssertEqual(ids.count, 3)
        let pick = TranscriptDoc.decisionPick(forOption: ids[1])
        XCTAssertEqual(pick, DecisionPick(options: ["Fix both", "Fix one", "Skip"], chosen: [1], multi: false))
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
        var args: [String] = [], stdin = ""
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
