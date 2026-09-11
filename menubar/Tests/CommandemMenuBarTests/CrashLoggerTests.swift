import XCTest
@testable import CommandemMenuBar

/// The crash logger has to work on the worst thread on the worst day, so the
/// parts that could silently fail are pinned here rather than trusted.
final class CrashLoggerTests: XCTestCase {

    /// A crash handler that blocks on a held lock reports NOTHING -- and it
    /// runs precisely when something is mid-update holding one. try() means a
    /// contended read degrades to a labelled unknown instead of hanging the
    /// dying process.
    func testContextReadNeverBlocks() {
        let done = expectation(description: "context returned")
        RenderWatch.withLockHeldForTesting {
            DispatchQueue.global().async {
                let ctx = RenderWatch.contextForCrash()
                XCTAssertEqual(ctx, "unknown(lock held)",
                               "a contended read must degrade, not block")
                done.fulfill()
            }
            // Hold it long enough that a blocking implementation would miss
            // the expectation entirely.
            Thread.sleep(forTimeInterval: 0.3)
        }
        wait(for: [done], timeout: 2)
    }

    /// And it must actually write where the wedge log lives, since that is the
    /// file anyone debugging a freeze already reads.
    func testCrashLineLandsInTheStormLog() throws {
        // ISOLATED: this used to write through the process-global stormLog
        // into the OWNER'S real render_storms.log -- the very file the
        // release bar's quiet-week evidence reads (41 probe lines had
        // accumulated there). The injectable seam keeps the append/rotate
        // contract under test without polluting field evidence.
        let dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("crashlogger-test-\(UUID().uuidString)")
        let log = dir.appendingPathComponent("render_storms.log")
        defer { try? FileManager.default.removeItem(at: dir) }
        let marker = "CRASH exception TestException: probe pane=unit-test"
        RenderWatch.persistForTesting(marker, to: log)
        let text = try String(contentsOf: log, encoding: .utf8)
        XCTAssertTrue(text.contains(marker),
                      "the crash line must reach render_storms.log, the file a freeze "
                      + "investigation already opens")
    }
}
