import CollaborationSyncContract
import Combine
import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class CollaborationCatalogLoadingTests: XCTestCase {
    func testFailedReadCanRecoverWithoutChangingTheReadCommand() async throws {
        let fixture = try catalogFixture()
        let probe = CatalogReadProbe(results: [
            .init(ok: false, output: "", stderr: "fixture contract read failed", exitCode: 1),
            .init(ok: true, output: String(decoding: fixture, as: UTF8.self), stderr: "", exitCode: 0),
        ])
        let model = CollaborationAdaptersPanelModel(commandemPath: "/fixture/commandem",
            runner: { await probe.read($0) })

        await model.load()
        XCTAssertNil(model.snapshot)
        XCTAssertEqual(model.error, "fixture contract read failed")
        XCTAssertFalse(model.loading)

        await model.load()
        XCTAssertEqual(model.snapshot?.productAdapters.map(\.id), ["local_markdown"])
        XCTAssertNil(model.error)
        XCTAssertFalse(model.loading)
        let commands = await probe.commands
        XCTAssertEqual(commands, Array(repeating: ["sync", "collaboration", "--json"], count: 2))
    }

    func testOverlappingRefreshDoesNotStartAnotherCommandOrEndLoadingEarly() async throws {
        let probe = CatalogReadProbe(results: [
            .init(ok: true, output: String(decoding: try catalogFixture(), as: UTF8.self), stderr: "", exitCode: 0),
        ], holdFirst: true)
        let model = CollaborationAdaptersPanelModel(commandemPath: "/fixture/commandem",
            runner: { await probe.read($0) })
        let first = Task { await model.load() }
        await probe.waitForFirstRead()

        XCTAssertTrue(model.loading)
        await model.load()
        let commandsWhileWaiting = await probe.commands
        let loadingWhileWaiting = model.loading
        await probe.releaseFirstRead()
        await first.value

        XCTAssertEqual(commandsWhileWaiting, [["sync", "collaboration", "--json"]],
            "A second Retry/Refresh must not start a parallel read.")
        XCTAssertTrue(loadingWhileWaiting, "The original read is still in flight.")
        XCTAssertNotNil(model.snapshot)
        XCTAssertFalse(model.loading)
    }

    func testMalformedAndFutureContractsClearPreviouslyLoadedEvidence() async throws {
        let fixture = try catalogFixture()
        let loaded = try XCTUnwrap(CollaborationSyncEnvelope.decode(fixture).collaborationSync)
        // The panel shows plain words, never the decoder's text (e05d2bb04, plain
        // words for failures). What matters here is that the earlier catalog is
        // cleared; the sentence only has to be the plain one for that failure.
        let cases: [(output: String, plain: String)] = [
            ("not JSON", "Could not read the collaboration contract."),
            (#"{"schema_version":2,"action":"contract"}"#, "Could not read the collaboration contract."),
            // A null catalog fails the decoder itself, so it gets the same plain sentence.
            (#"{"schema_version":1,"action":"contract","collaboration_sync":null}"#, "Could not read the collaboration contract."),
        ]
        for (output, plain) in cases {
            let probe = CatalogReadProbe(results: [
                .init(ok: true, output: output, stderr: "", exitCode: 0),
            ])
            let model = CollaborationAdaptersPanelModel(commandemPath: "/fixture/commandem",
                snapshot: loaded, runner: { await probe.read($0) })
            await model.load()
            XCTAssertNil(model.snapshot, "Invalid evidence must not remain an authoritative catalog.")
            XCTAssertTrue(model.error?.hasPrefix(plain) ?? false, "plain words for \(output): \(model.error ?? "nil")")
            XCTAssertFalse(model.error?.contains("schema_version") ?? false, "no raw contract text in the message")
            XCTAssertFalse(model.loading)
        }
    }

    func testRecoveryDuringReadCoalescesOneSerializedFreshRead() async throws {
        let original = try catalogFixture()
        var root = try XCTUnwrap(JSONSerialization.jsonObject(with: original) as? [String: Any])
        var catalog = try XCTUnwrap(root["collaboration_sync"] as? [String: Any])
        catalog["open"] = [["name": "post_recovery", "reason": "Fixture evidence recorded after recovery."]]
        root["collaboration_sync"] = catalog
        let updated = try JSONSerialization.data(withJSONObject: root)
        let probe = CatalogReadProbe(results: [original, updated].map {
            .init(ok: true, output: String(decoding: $0, as: UTF8.self), stderr: "", exitCode: 0)
        }, holdFirst: true)
        let model = CollaborationAdaptersPanelModel(commandemPath: "/fixture/commandem",
            runner: { await probe.read($0) })
        var publishedGaps: [[String]] = []
        var loadingAtPublication: [Bool] = []
        var loadingTransitions: [Bool] = []
        let observation = model.$snapshot.sink { snapshot in
            guard let snapshot else { return }
            publishedGaps.append(snapshot.open.map(\.name))
            loadingAtPublication.append(model.loading)
        }
        let loadingObservation = model.$loading.sink { loadingTransitions.append($0) }
        defer { withExtendedLifetime(observation) {} }
        defer { withExtendedLifetime(loadingObservation) {} }
        let first = Task { await model.load() }
        await probe.waitForFirstRead()

        // These represent confirmed recovery invalidations, not ordinary
        // Refresh clicks. They must not be lost or launch concurrent reads.
        await model.reloadAfterRecovery()
        await model.reloadAfterRecovery()
        let commandsWhileWaiting = await probe.commands
        XCTAssertEqual(commandsWhileWaiting.count, 1)
        XCTAssertTrue(model.loading)
        await probe.releaseFirstRead()
        await first.value

        let commands = await probe.commands
        XCTAssertEqual(commands, Array(repeating: ["sync", "collaboration", "--json"], count: 2))
        XCTAssertEqual(model.snapshot?.open.map(\.name), ["post_recovery"],
            "A pre-recovery response cannot be the final authoritative catalog.")
        XCTAssertEqual(publishedGaps, [["post_recovery"]],
            "Invalidated older evidence must never be published, even briefly.")
        XCTAssertEqual(loadingAtPublication, [true],
            "Loading must remain active through the serialized fresh response.")
        XCTAssertEqual(loadingTransitions, [false, true, false],
            "A serialized recovery reread must not briefly announce that loading finished.")
        XCTAssertFalse(model.loading)
    }

    func testDisconnectedReadExplainsWhyRetryCannotRunAndDoesNotExecute() async {
        let probe = CatalogReadProbe(results: [
            .init(ok: false, output: "", stderr: "must not run", exitCode: 1),
        ])
        let model = CollaborationAdaptersPanelModel(commandemPath: "",
            runner: { await probe.read($0) })
        await model.load()
        let commands = await probe.commands
        XCTAssertTrue(commands.isEmpty)
        XCTAssertNil(model.snapshot)
        XCTAssertTrue(model.error?.contains("connected Commandem CLI") ?? false)
        XCTAssertFalse(model.loading)
    }

    private func catalogFixture() throws -> Data {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        return try Data(contentsOf: root.appendingPathComponent("testdata/collaboration-sync-surface-v1.json"))
    }
}

/// A fictional local reader. The held first response makes overlapping UI
/// requests deterministic without sleeps, subprocesses, or provider calls.
private actor CatalogReadProbe {
    private(set) var commands: [[String]] = []
    private let results: [CommandemExec.Result]
    private let holdFirst: Bool
    private var startedFirst = false
    private var startedWaiter: CheckedContinuation<Void, Never>?
    private var heldRead: CheckedContinuation<CommandemExec.Result, Never>?

    init(results: [CommandemExec.Result], holdFirst: Bool = false) {
        self.results = results
        self.holdFirst = holdFirst
    }

    func read(_ args: [String]) async -> CommandemExec.Result {
        commands.append(args)
        let index = commands.count - 1
        if holdFirst && index == 0 {
            startedFirst = true
            startedWaiter?.resume()
            startedWaiter = nil
            return await withCheckedContinuation { heldRead = $0 }
        }
        return results[min(index, results.count - 1)]
    }

    func waitForFirstRead() async {
        if startedFirst { return }
        await withCheckedContinuation { startedWaiter = $0 }
    }

    func releaseFirstRead() {
        heldRead?.resume(returning: results[0])
        heldRead = nil
    }
}
