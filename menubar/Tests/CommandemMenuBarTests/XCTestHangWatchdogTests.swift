import Foundation
import XCTest

// Run this filter with COMMANDEM_XCTEST_WATCHDOG_CONTROL=1,
// COMMANDEM_XCTEST_WATCHDOG_SECONDS=0.1 and an empty private report directory.
// COMMANDEM_XCTEST_WATCHDOG_DISABLE=1 is the red control.
final class XCTestHangWatchdogTests: XCTestCase {
    func testSleepingMainThreadProducesHangReport() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_XCTEST_WATCHDOG_CONTROL"] == "1")
        XCTAssertTrue(Thread.isMainThread)
        let path = try XCTUnwrap(ProcessInfo.processInfo.environment["COMMANDEM_XCTEST_WATCHDOG_DIR"])
        let directory = URL(fileURLWithPath: path, isDirectory: true)
        let namedNow = (try? String(contentsOf: directory.appendingPathComponent("current.txt"), encoding: .utf8)) ?? ""
        XCTAssertTrue(namedNow.contains("testSleepingMainThreadProducesHangReport"),
                      "current test was not named before the wait: \(namedNow)")
        let deadline = DispatchTime.now() + .seconds(8)
        while DispatchTime.now() < deadline {
            // Deliberately block main without pumping its run loop.
            Thread.sleep(forTimeInterval: 0.1)
            let reports = try FileManager.default.contentsOfDirectory(at: directory, includingPropertiesForKeys: nil)
            for report in reports where report.pathExtension == "log" {
                guard let contents = try? String(contentsOf: report, encoding: .utf8),
                      contents.contains("testSleepingMainThreadProducesHangReport"),
                      contents.contains("exceeded its threshold after") else { continue }
                if contents.contains("Main-thread stack (sample):") {
                    XCTAssertTrue(contents.contains("Thread.sleep") || contents.contains("nanosleep") || contents.contains("__semwait_signal"), contents)
                    return
                }
                if contents.contains("Main-thread stack unavailable") {
                    return XCTFail(contents)
                }
            }
        }
        XCTFail("The sleeping test did not produce a watchdog report.")
    }
}
