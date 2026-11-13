import XCTest
@testable import CommandemMenuBar

/// Plan slice P1 (design-review 13 section 3): `commandem roadmap --board --json`
/// exits 1 when ANY project's manifest cannot be read, yet still prints the
/// full valid payload. The loader used to drop that payload on a non-zero
/// exit, which produced the orange "Direct roadmap read is unavailable"
/// banner on every project's tab. Real CLI scripts stand in for commandem.
@MainActor
final class PlanLoaderBannerTests: XCTestCase {
    private static let payload = """
    {"missions":[{"project":"p","working_dir":"/tmp/p","index":1,"title":"Ship it","status":"now"}],"campaigns":[]}
    """

    private func fakeCLI(exit code: Int, stdout: String) throws -> String {
        let dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("plan-loader-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let out = dir.appendingPathComponent("out.json")
        try stdout.write(to: out, atomically: true, encoding: .utf8)
        let script = dir.appendingPathComponent("commandem")
        try "#!/bin/sh\ncat '\(out.path)'\necho 'roadmap sources unavailable: other: commandem.toml could not be read' >&2\nexit \(code)\n"
            .write(to: script, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: script.path)
        addTeardownBlock { try? FileManager.default.removeItem(at: dir) }
        return script.path
    }

    func testValidPayloadWithExitOneIsData() async throws {
        let path = try fakeCLI(exit: 1, stdout: Self.payload)
        let snap = await CommandemRoadmapBoard.loadSnapshotIfAvailable(commandemPath: path)
        XCTAssertEqual(snap?.missions.count, 1, "a decodable payload is data whatever the exit code")
        XCTAssertEqual(snap?.partial, true, "a non-zero exit marks the read partial")
    }

    func testExitZeroStillWorks() async throws {
        let path = try fakeCLI(exit: 0, stdout: Self.payload)
        let snap = await CommandemRoadmapBoard.loadSnapshotIfAvailable(commandemPath: path)
        XCTAssertEqual(snap?.missions.count, 1)
        XCTAssertEqual(snap?.partial, false)
    }

    /// The control that must stay red: no payload at all is a real failure.
    func testNoPayloadIsStillNil() async throws {
        let path = try fakeCLI(exit: 1, stdout: "")
        let snap = await CommandemRoadmapBoard.loadSnapshotIfAvailable(commandemPath: path)
        XCTAssertNil(snap)
        let garbage = try fakeCLI(exit: 1, stdout: "not json")
        let snap2 = await CommandemRoadmapBoard.loadSnapshotIfAvailable(commandemPath: garbage)
        XCTAssertNil(snap2)
    }
}
