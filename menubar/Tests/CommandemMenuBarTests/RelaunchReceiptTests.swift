import XCTest
@testable import CommandemMenuBar

final class RelaunchReceiptTests: XCTestCase {
    func testRelaunchRouteMatchesOnlyTheBareRelaunchURL() {
        XCTAssertTrue(RelaunchRoute.isRelaunch(URL(string: "commandem://relaunch")!))
        XCTAssertFalse(RelaunchRoute.isRelaunch(URL(string: "commandem://relaunch/now")!))
        XCTAssertFalse(RelaunchRoute.isRelaunch(URL(string: "commandem://diagnostics/capture-window")!))
        XCTAssertFalse(RelaunchRoute.isRelaunch(URL(string: "https://relaunch")!))
        XCTAssertEqual(RelaunchRequester.url.rawValue, "url")
    }

    private func tempSupport() -> URL {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("relaunch-receipt-\(UUID().uuidString)")
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: dir) }
        return dir
    }

    func testReceiptIsWrittenByOldProcessAndCompletedByNewOne() throws {
        let support = tempSupport()
        let t0 = Date(timeIntervalSince1970: 1_800_000_000)
        RelaunchReceipt.request(supportDir: support, pid: 111, requester: .url, now: t0)
        let url = RelaunchReceipt.fileURL(supportDir: support)
        XCTAssertEqual(url.lastPathComponent, "relaunch-receipt.json")
        var onDisk = try JSONDecoder().decode(RelaunchReceipt.self, from: Data(contentsOf: url))
        XCTAssertEqual(onDisk.oldPid, 111)
        XCTAssertEqual(onDisk.requester, "url")
        XCTAssertNil(onDisk.newPid)

        // The same pid never completes its own request.
        XCTAssertNil(RelaunchReceipt.completeIfPending(supportDir: support, pid: 111, startedAt: t0))
        let done = RelaunchReceipt.completeIfPending(supportDir: support, pid: 222,
                                                     startedAt: t0.addingTimeInterval(2), now: t0.addingTimeInterval(3))
        XCTAssertEqual(done?.newPid, 222)
        onDisk = try JSONDecoder().decode(RelaunchReceipt.self, from: Data(contentsOf: url))
        XCTAssertEqual(onDisk.newPid, 222)
        XCTAssertNotNil(onDisk.newStartedAt)
        // A completed receipt is not completed twice.
        XCTAssertNil(RelaunchReceipt.completeIfPending(supportDir: support, pid: 333, startedAt: t0))
    }

    func testQuitStepNamesAndSequence() {
        var lines: [String] = []
        ChatTrace.sinkForTesting = { lines.append($0) }
        defer { ChatTrace.sinkForTesting = nil }
        let base = DispatchTime.now()
        func at(_ ms: UInt64) -> DispatchTime { DispatchTime(uptimeNanoseconds: base.uptimeNanoseconds + ms * 1_000_000) }
        QuitTrace.note(.decision, detail: "terminateLater reason=x", now: at(0))
        QuitTrace.note(.reply, detail: "reply=true", now: at(120))
        QuitTrace.note(.willTerminate, now: at(130))
        QuitTrace.note(.lastLine, detail: "cleanup-done", now: at(850))
        XCTAssertEqual(lines, [
            "QUIT-STEP decision +0ms terminateLater reason=x",
            "QUIT-STEP reply +120ms reply=true",
            "QUIT-STEP will-terminate +130ms",
            "QUIT-STEP last-line +850ms cleanup-done",
        ])
    }
}
