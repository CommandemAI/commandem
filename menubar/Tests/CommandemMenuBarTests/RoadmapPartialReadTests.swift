import Foundation
import XCTest
@testable import CommandemMenuBar

final class RoadmapPartialReadTests: XCTestCase {
    private static let partial = #"""
    {"missions":[{"project":"Healthy","working_dir":"/fixture/healthy","index":1,"title":"Keep the good card","status":"now"}],
     "campaigns":[],"source_errors":{"Broken":"manifest TOML could not be read"}}
    """#.data(using: .utf8)!

    func testPartialBoardKeepsGoodCardsAndNamesTheFailedProject() throws {
        let snapshot = try XCTUnwrap(CommandemRoadmapBoard.decodeSnapshotForTest(Self.partial))
        XCTAssertEqual(snapshot.missions.map(\.title), ["Keep the good card"])
        XCTAssertEqual(snapshot.sourceErrors, ["Broken": "manifest TOML could not be read"])
        XCTAssertEqual(FleetRoadmapRead.partialMessage(snapshot.sourceErrors),
                       "Roadmap is partial: Broken: manifest TOML could not be read")
    }

    func testLegacyBoardNeedsNoSourceErrorsField() throws {
        let snapshot = try XCTUnwrap(CommandemRoadmapBoard.decodeSnapshotForTest(
            Data(#"{"missions":[],"campaigns":[]}"#.utf8)))
        XCTAssertTrue(snapshot.sourceErrors.isEmpty)
        XCTAssertNil(FleetRoadmapRead.partialMessage(snapshot.sourceErrors))
    }

    @MainActor func testPaletteKeepsGoodCardsAndNamesTheFailedProject() {
        XCTAssertEqual(CommandPaletteView.decodeRoadmapMissions(Self.partial).map(\.project), ["Healthy"])
        XCTAssertEqual(CommandPaletteView.decodeRoadmapSourceErrors(Self.partial),
                       ["Broken": "manifest TOML could not be read"])
    }

    func testPartialRollupKeepsGoodProjectsAndNamesTheFailedProject() throws {
        let data = Data(#"{"projects":[{"project":"Healthy","now":"Keep the good row","missions_done":1,"missions_total":2}],"source_errors":{"Broken":"invalid manifest"}}"#.utf8)
        let envelope = try JSONDecoder().decode(NextActionWidgetEnvelope.self, from: data)
        XCTAssertEqual(envelope.projects?.map(\.project), ["Healthy"])
        XCTAssertEqual(envelope.sourceErrors, ["Broken": "invalid manifest"])
    }

    func testFlagIsSentOnlyWhenAdvertised() {
        XCTAssertEqual(FleetRoadmapRead.arguments(board: true, partialSupported: true),
                       ["roadmap", "--board", "--json", "--partial-ok"])
        XCTAssertEqual(FleetRoadmapRead.arguments(board: false, partialSupported: true),
                       ["roadmap", "--json", "--partial-ok"])
        XCTAssertEqual(FleetRoadmapRead.arguments(board: true, partialSupported: false),
                       ["roadmap", "--board", "--json"])
    }

    func testHelpRequiresExactAdvertisedFlagAndSuccessfulProbe() {
        func result(_ output: String, ok: Bool = true) -> CommandemExec.Result {
            .init(ok: ok, output: output, stderr: "", exitCode: ok ? 0 : 1)
        }
        XCTAssertTrue(RoadmapReadCapability.advertisesPartialRead(
            result("Flags:\n      --partial-ok   Return readable projects with named source errors")))
        XCTAssertFalse(RoadmapReadCapability.advertisesPartialRead(result("Description mentions --partial-ok")))
        XCTAssertFalse(RoadmapReadCapability.advertisesPartialRead(result(" --partial-okay value")))
        XCTAssertFalse(RoadmapReadCapability.advertisesPartialRead(result(" --partial-ok value", ok: false)))
        XCTAssertFalse(RoadmapReadCapability.advertisesPartialRead(result(" --json value")))
    }

    private actor ProbeLog {
        private var calls: [String] = []
        func run(_ path: String) -> CommandemExec.Result {
            calls.append(path)
            return .init(ok: true, output: "      --partial-ok   Return partial read",
                         stderr: "", exitCode: 0)
        }
        func paths() -> [String] { calls }
    }

    func testConcurrentConsumersShareOneProbePerExactCLIPath() async {
        let log = ProbeLog()
        let capability = RoadmapReadCapability(probe: { await log.run($0) }, inspect: { $0 + "|stable-fixture-stat" })
        async let board = capability.supportsPartialRead(commandemPath: "/fixture/current-core")
        async let rollup = capability.supportsPartialRead(commandemPath: "/fixture/current-core")
        let supported = await [board, rollup]
        XCTAssertEqual(supported, [true, true])
        let cached = await capability.supportsPartialRead(commandemPath: "/fixture/current-core")
        let other = await capability.supportsPartialRead(commandemPath: "/fixture/other-core")
        let missing = await capability.supportsPartialRead(commandemPath: nil)
        XCTAssertTrue(cached)
        XCTAssertTrue(other)
        XCTAssertFalse(missing)
        let paths = await log.paths()
        XCTAssertEqual(paths, ["/fixture/current-core", "/fixture/other-core"])
    }

    func testUnsupportedProbeIsCachedWithoutRetryingEachRefresh() async {
        actor Count {
            var value = 0
            func oldCLI() -> CommandemExec.Result {
                value += 1
                return .init(ok: true, output: "      --json  JSON output", stderr: "", exitCode: 0)
            }
        }
        let count = Count()
        let capability = RoadmapReadCapability(probe: { _ in await count.oldCLI() }, inspect: { $0 + "|stable-fixture-stat" })
        let first = await capability.supportsPartialRead(commandemPath: "/fixture/old-core")
        let second = await capability.supportsPartialRead(commandemPath: "/fixture/old-core")
        let calls = await count.value
        XCTAssertFalse(first)
        XCTAssertFalse(second)
        XCTAssertEqual(calls, 1)
    }

    func testUnknownIdentityCannotProbeOrAdvertiseNewFlag() async {
        let log = ProbeLog()
        let capability = RoadmapReadCapability(probe: { await log.run($0) }, inspect: { _ in nil })
        let supported = await capability.supportsPartialRead(commandemPath: "/fixture/unknown-core")
        let calls = await log.paths()
        XCTAssertFalse(supported)
        XCTAssertTrue(calls.isEmpty)
    }

    func testIdentityChangingDuringProbeCannotAdvertiseNewFlag() async throws {
        let directory = FileManager.default.temporaryDirectory
            .appendingPathComponent("roadmap-changing-cli-" + UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: directory) }
        let executable = directory.appendingPathComponent("commandem-fixture")
        try Data("original executable fixture".utf8).write(to: executable)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
        let capability = RoadmapReadCapability(probe: { path in
            // Simulate a completed installation while the old help process is
            // returning. The old true answer must not apply to this replacement.
            try? Data("replaced executable fixture with a different size".utf8)
                .write(to: URL(fileURLWithPath: path))
            return .init(ok: true, output: "      --partial-ok   Partial output", stderr: "", exitCode: 0)
        })
        let supported = await capability.supportsPartialRead(commandemPath: executable.path)
        XCTAssertFalse(supported)
    }

    func testRealLoaderDeliversSupportedFlagOnceAndRetainsPartialCards() async throws {
        let directory = FileManager.default.temporaryDirectory
            .appendingPathComponent("roadmap-partial-cli-" + UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: directory) }
        let executable = directory.appendingPathComponent("commandem-fixture")
        let source = #"""
        #!/bin/sh
        base_dir=${0%/*}
        printf '%s\n' "$*" >> "$base_dir/calls"
        case "$*" in
          'roadmap --help')
            printf '%s\n' '      --partial-ok   Return readable projects with source_errors'
            ;;
          'roadmap --board --json --partial-ok')
            printf '%s\n' '{"missions":[{"project":"Healthy","working_dir":"/fixture/healthy","index":1,"title":"Good card","status":"now"}],"source_errors":{"Broken":"invalid manifest"}}'
            ;;
          'roadmap --json --partial-ok')
            printf '%s\n' '{"projects":[],"source_errors":{"Broken":"invalid manifest"}}'
            ;;
          *) printf '%s\n' 'unexpected fixture arguments' >&2; exit 91 ;;
        esac
        """#
        try Data(source.utf8).write(to: executable)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
        let snapshot = await CommandemRoadmapBoard.loadSnapshotIfAvailable(commandemPath: executable.path)
        XCTAssertEqual(snapshot?.missions.map(\.title), ["Good card"])
        XCTAssertEqual(snapshot?.sourceErrors, ["Broken": "invalid manifest"])
        let rollup = await FleetRoadmapRead.capture(commandemPath: executable.path, board: false)
        XCTAssertTrue(rollup.ok, rollup.combined)
        let calls = try String(contentsOf: directory.appendingPathComponent("calls"), encoding: .utf8)
        XCTAssertEqual(calls.split(separator: "\n").map(String.init),
                       ["roadmap --help", "roadmap --board --json --partial-ok", "roadmap --json --partial-ok"])
    }
}
