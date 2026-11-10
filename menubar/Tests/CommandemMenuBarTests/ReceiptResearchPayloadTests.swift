import Foundation
import XCTest
@testable import CommandemMenuBar

/// Real private Go CLI payloads, consumed by the actual native adapters.
/// This proves wire/state handling, not mounting, pixels or OS notifications.
final class ReceiptResearchPayloadTests: XCTestCase {
    private struct Call: Decodable {
        let surface: String
        let exit: Int32
        let stdout: String
        let stderr: String
        var result: CommandemExec.Result { .init(ok: exit == 0, output: stdout, stderr: stderr, exitCode: exit) }
    }
    private struct Row: Decodable { let calls: [Call] }
    private var cases: [String] {
        ["healthy", "failed-verifier", "is-error", "lost-result", "provider-death", "missing-cost", "zero-cost", "partial-token",
         "torn-tail", "corrupt-receipts", "oversize-line", "missing-receipt", "corrupt-run-store", "future-clock", "stale-check-state"]
    }
    private func call(_ name: String, _ surface: String) throws -> Call {
        guard ProcessInfo.processInfo.environment["COMMANDEM_RECEIPT_RESEARCH"] == "1",
              let path = ProcessInfo.processInfo.environment["COMMANDEM_RECEIPT_RESEARCH_OUTPUT"] else {
            throw XCTSkip("explicit synthetic CLI receipt research only")
        }
        let url = URL(fileURLWithPath: path).appendingPathComponent("surface-payloads/\(name).json")
        let row = try JSONDecoder().decode(Row.self, from: Data(contentsOf: url))
        return try XCTUnwrap(row.calls.first { $0.surface == surface })
    }
    func testOverviewPreservesRealSourceStates() throws {
        for name in cases {
            let result = try call(name, "overview")
            XCTAssertEqual(result.exit, 0, name)
            let decoded = try ProjectDashboardSnapshot.decode(Data(result.stdout.utf8), expectedProject: "ReceiptFixture")
            let state = try XCTUnwrap(decoded.sources["receipts"])
            if ["torn-tail", "corrupt-receipts", "oversize-line"].contains(name) {
                XCTAssertEqual(state.status.rawValue, "invalid", name)
                XCTAssertFalse(state.reason.isEmpty)
            } else if name == "missing-receipt" {
                XCTAssertEqual(state.status.rawValue, "missing")
            } else {
                XCTAssertEqual(state.status.rawValue, "available", name)
            }
        }
        let healthy = try call("healthy", "overview")
        XCTAssertThrowsError(try ProjectDashboardSnapshot.decode(Data(healthy.stdout.utf8), expectedProject: "ForeignFixture"), "scope opposition must reject actual Go bytes")
    }
    func testUsagePreservesPartialEvidenceAndUnknownCost() throws {
        for name in cases {
            let result = try call(name, "usage")
            let report = try XCTUnwrap(UsageTokens.decode(result.stdout), name)
            let receipts = try XCTUnwrap(report.receipts, name)
            if ["torn-tail", "corrupt-receipts", "oversize-line"].contains(name) {
                XCTAssertEqual(receipts.evidence, "partial", name)
                XCTAssertTrue(receipts.notes?.contains { $0.contains("could not be read") } == true)
            }
            if ["missing-cost", "zero-cost"].contains(name) {
                let run = try XCTUnwrap(receipts.byRun?.first)
                XCTAssertNil(run.costUSD, "wire currently conflates reported zero and absent cost; do not invent a measured zero")
            }
        }
        XCTAssertNil(UsageTokens.decode("not JSON"), "bad payload control")
    }
    func testRunReportsKeepsActualReaderFailures() throws {
        for name in cases {
            let group = try call(name, "run-reports")
            // This study collected the app's actual grouped read. Its flat
            // companion is tested separately by reader-matrix, not fabricated.
            if ["torn-tail", "corrupt-receipts", "oversize-line"].contains(name) {
                XCTAssertNotEqual(group.exit, 0)
                XCTAssertFalse(ReceiptsLoad.failureText(group.result).isEmpty)
                XCTAssertThrowsError(try JSONDecoder().decode(ReceiptGroupsPayload.self, from: Data(group.stdout.utf8)))
            } else {
                let decoded = try JSONDecoder().decode(ReceiptGroupsPayload.self, from: Data(group.stdout.utf8))
                if name == "healthy" { XCTAssertEqual(decoded.economics.runs, 1) }
            }
        }
    }
}
