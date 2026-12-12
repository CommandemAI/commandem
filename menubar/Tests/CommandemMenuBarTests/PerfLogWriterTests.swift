import XCTest
@testable import CommandemMenuBar

final class PerfLogWriterTests: XCTestCase {
    private func tempPath() -> String {
        NSTemporaryDirectory() + "perf-log-\(UUID().uuidString).log"
    }

    func testLogIsCappedAndRotatesToOneOldFile() throws {
        let path = tempPath()
        defer { try? FileManager.default.removeItem(atPath: path); try? FileManager.default.removeItem(atPath: path + ".1") }
        let w = PerfLogWriter(path: path, maxBytes: 1000)
        let line = String(repeating: "x", count: 99) // 100 bytes with newline
        for _ in 0..<35 { w.append(line) }
        w.flush()
        let cur = (try FileManager.default.attributesOfItem(atPath: path)[.size] as! NSNumber).intValue
        let old = (try FileManager.default.attributesOfItem(atPath: path + ".1")[.size] as! NSNumber).intValue
        XCTAssertLessThanOrEqual(cur, 1000)
        XCTAssertLessThanOrEqual(old, 1000)
        XCTAssertFalse(FileManager.default.fileExists(atPath: path + ".2"))
    }

    func testExistingOversizedFileRotatesOnFirstWrite() throws {
        let path = tempPath()
        defer { try? FileManager.default.removeItem(atPath: path); try? FileManager.default.removeItem(atPath: path + ".1") }
        try Data(repeating: 0x61, count: 5000).write(to: URL(fileURLWithPath: path))
        let w = PerfLogWriter(path: path, maxBytes: 1000)
        w.append("fresh")
        w.flush()
        XCTAssertEqual(try String(contentsOfFile: path, encoding: .utf8), "fresh\n")
        XCTAssertEqual(try Data(contentsOf: URL(fileURLWithPath: path + ".1")).count, 5000)
    }

    func testSubprocLineKeepsOldPrefixAndAddsTimestamp() {
        let line = CommandemExec.subprocLine(runMs: 12, label: "git status", at: Date(timeIntervalSince1970: 0))
        XCTAssertTrue(line.hasPrefix("SUBPROC 12ms -- git status"))
        XCTAssertTrue(line.hasSuffix("@1970-01-01T00:00:00Z"))
    }
}
