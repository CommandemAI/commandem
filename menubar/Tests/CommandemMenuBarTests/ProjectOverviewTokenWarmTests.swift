import Foundation
import XCTest
@testable import CommandemMenuBar

final class ProjectOverviewTokenWarmTests: XCTestCase {
    private let pending = #"{"all_agents":{"total":{"tokens":0},"by_agent":[],"coverage":[],"cache":{"files_pending":2}}}"#
    private let ready = #"{"all_agents":{"total":{"tokens":42},"by_agent":[{"provider":"codex","tokens":42}],"coverage":[],"cache":{"files_pending":0}}}"#

    private func fixture(cached: String, failWarm: Bool = false) throws -> (URL, URL, URL) {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("overview-warm-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        let bin = root.appendingPathComponent("commandem"), mark = root.appendingPathComponent("warm-calls")
        // Only this owned fake runs; no provider, registry or owner state is read.
        let warm = failWarm ? "exit 1" : "printf '%s' '\(ready)'"
        let script = """
        #!/bin/sh
        case " $* " in
          *" --cache-only "*) printf '%s' '\(cached)' ;;
          *) printf 'warm\\n' >> '\(mark.path)'; /bin/sleep 0.2; \(warm) ;;
        esac
        """
        try script.write(to: bin, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: bin.path)
        return (root, bin, mark)
    }

    func testColdCacheWarmsOnceForConcurrentConsumers() async throws {
        let (root, bin, mark) = try fixture(cached: pending)
        defer { try? FileManager.default.removeItem(at: root) }
        async let a = OverviewExtrasLoader.loadTokens(commandemPath: bin.path, project: "P")
        async let b = OverviewExtrasLoader.loadTokens(commandemPath: bin.path, project: "P")
        let (first, second) = await (a, b)
        XCTAssertEqual(first.value?.total, 42)
        XCTAssertEqual(second.value?.total, 42)
        let calls = (try? String(contentsOf: mark, encoding: .utf8)) ?? ""
        XCTAssertEqual(calls.split(separator: "\n").count, 1)
    }

    func testWarmCacheDoesNotReadTranscriptsAgain() async throws {
        let (root, bin, mark) = try fixture(cached: ready)
        defer { try? FileManager.default.removeItem(at: root) }
        let result = await OverviewExtrasLoader.loadTokens(commandemPath: bin.path, project: "P")
        XCTAssertEqual(result.value?.total, 42)
        XCTAssertFalse(FileManager.default.fileExists(atPath: mark.path))
    }

    func testPendingStaysUnknownAndFailedWarmIsReported() async throws {
        XCTAssertNil(OverviewTokensParse.parse(Data(pending.utf8)).value)
        let (root, bin, mark) = try fixture(cached: pending, failWarm: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let result = await OverviewExtrasLoader.loadTokens(commandemPath: bin.path, project: "P")
        XCTAssertNil(result.value)
        XCTAssertTrue(result.reason?.contains("warm") == true)
        XCTAssertEqual(((try? String(contentsOf: mark, encoding: .utf8)) ?? "").split(separator: "\n").count, 1)
    }
}
