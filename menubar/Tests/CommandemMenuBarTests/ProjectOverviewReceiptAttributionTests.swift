import Foundation
import XCTest
@testable import CommandemMenuBar

final class ProjectOverviewReceiptAttributionTests: XCTestCase {
    @MainActor
    func testCoreOwnerIncludesLaneAndExcludesAmbiguousEvenForExactName() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: dir) }
        let bin = dir.appendingPathComponent("commandem")
        let json = #"{"receipts":[{"project":"P-lane","task":"x","reason":"done","run_id":"lane","finished_at":"2026-11-05T10:00:00Z","owner":{"project":"P"}},{"project":"P","task":"x","reason":"done","run_id":"ambiguous","finished_at":"2026-11-05T10:00:00Z","owner":{"project":"","reason":"git repository matches more than one registered project","ambiguous":true}}]}"#
        try "#!/bin/sh\nprintf '%s' '\(json)'\n".write(to: bin, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: bin.path)
        var note: String?
        let result = await OverviewExtrasLoader.loadReceipts(commandemPath: bin.path, project: "P") { note = $0 }
        XCTAssertEqual(result.value?.map(\.runID), ["lane"])
        XCTAssertEqual(note, "Across all projects, 1 agent job has an ambiguous owner. Excluded here.")
    }
    func testUnknownOwnerIsCountedAndLegacyNamesAreNeverGuessed() throws {
        let json = #"[{"project":"P-lane","task":"x","reason":"done","run_id":"unknown","finished_at":"2026-11-05T10:00:00Z","owner":{"project":"","reason":"not registered"}},{"project":"P-lane","task":"x","reason":"done","run_id":"legacy-lane","finished_at":"2026-11-05T10:00:00Z"},{"project":"P","task":"x","reason":"done","run_id":"legacy-direct","finished_at":"2026-11-05T10:00:00Z"}]"#
        let all = try JSONDecoder().decode([OverviewReceipt].self, from: Data(json.utf8))
        let result = OverviewReceiptSelection.select(all, project: "P")
        XCTAssertEqual(result.receipts.map(\.runID), ["legacy-direct"])
        XCTAssertEqual(result.unknown, 1)
        XCTAssertEqual(result.ambiguous, 0)
        XCTAssertTrue(result.legacy)
        XCTAssertTrue(result.note?.contains("only exact project names") == true)
    }
}
