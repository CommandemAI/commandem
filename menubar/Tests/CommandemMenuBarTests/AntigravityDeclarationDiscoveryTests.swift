import Foundation
import XCTest
@testable import CommandemMenuBar

/// Test-only draft: both CLI stages are injected values, never subprocesses.
/// Uses only the pre-existing refresh runner and observation entrypoints.
@MainActor
final class AntigravityDeclarationDiscoveryTests: XCTestCase {
    private let passive = ["clis", "--catalog", "--json"]
    private let discovery = ["model", "--agent", "antigravity", "--json"]
    private let path = "/synthetic/commandem"

    private func result(_ output: String, ok: Bool = true) -> CommandemExec.Result {
        .init(ok: ok, output: output, stderr: "", exitCode: ok ? 0 : 1)
    }

    private func entry(id: String = "antigravity", route: [String]? = nil,
                       omitRoute: Bool = false) -> [String: Any] {
        var models: [String: Any] = ["static": [[String: String]](), "effort_levels": [String]()]
        if !omitRoute { models["discover_cmd"] = route ?? discovery }
        return ["id": id, "label": "Synthetic provider", "models": models]
    }

    private func envelope(version: Int = 1, entries: [[String: Any]]? = nil,
                          paddingBytes: Int? = nil) throws -> String {
        var object: [String: Any] = ["schema_version": version, "catalog": entries ?? [entry()]]
        if let paddingBytes { object["synthetic_padding"] = String(repeating: "x", count: paddingBytes) }
        return String(decoding: try JSONSerialization.data(withJSONObject: object), as: UTF8.self)
    }

    private func expectMetadataDiscovery(_ metadata: String,
                                         file: StaticString = #filePath, line: UInt = #line) async throws {
        let state = AntigravityCatalogState()
        let discovered = try provider()
        var calls: [[String]] = []
        await state.refresh(commandemPath: path, force: true, runner: { _, arguments in
            calls.append(arguments)
            return self.result(arguments == self.passive ? metadata : discovered)
        })
        XCTAssertEqual(calls, [passive, discovery], "AGY_PICKER_VALID_METADATA_MUST_DISCOVER", file: file, line: line)
        XCTAssertEqual(state.state, .available, file: file, line: line)
        XCTAssertEqual(state.models, ["fixture-agy-a"], file: file, line: line)
        XCTAssertFalse(state.isRefreshing, file: file, line: line)
    }

    private func provider(_ model: String = "fixture-agy-a", label: String = "Fixture A") throws -> String {
        let object: [String: Any] = ["agent": "antigravity", "models": [model],
            "model_labels": [model: label], "catalog_status": "available", "catalog_text": model + "\t" + label]
        return String(decoding: try JSONSerialization.data(withJSONObject: object), as: UTF8.self)
    }

    func testPassiveDeclarationPrecedesExactDiscoveryAndPublishesExistingResult() async throws {
        let state = AntigravityCatalogState()
        let metadata = try envelope()
        let discovered = try provider()
        var calls: [[String]] = []
        await state.refresh(commandemPath: path, force: true, runner: { suppliedPath, arguments in
            XCTAssertEqual(suppliedPath, self.path)
            XCTAssertTrue(state.isRefreshing)
            calls.append(arguments)
            return self.result(arguments == self.passive ? metadata : discovered)
        })
        XCTAssertEqual(calls, [passive, discovery], "AGY_PICKER_PASSIVE_METADATA_REQUIRED")
        XCTAssertEqual(state.state, .available)
        XCTAssertEqual(state.models, ["fixture-agy-a"])
        XCTAssertEqual(state.labels["fixture-agy-a"], "Fixture A")
        XCTAssertFalse(state.isRefreshing)
    }

    private func expectMetadataRefusal(_ metadata: String, ok: Bool = true,
                                       file: StaticString = #filePath, line: UInt = #line) async {
        let state = AntigravityCatalogState()
        var calls: [[String]] = []
        await state.refresh(commandemPath: path, force: true, runner: { _, arguments in
            calls.append(arguments)
            return self.result(metadata, ok: ok)
        })
        XCTAssertEqual(calls, [passive], "AGY_PICKER_INVALID_METADATA_MUST_NOT_DISCOVER", file: file, line: line)
        XCTAssertEqual(state.state, .unavailable, file: file, line: line)
        XCTAssertEqual(state.models, [], file: file, line: line)
        XCTAssertFalse(state.isRefreshing, file: file, line: line)
    }

    func testUnsupportedMetadataVersionDoesNotDiscover() async throws {
        await expectMetadataRefusal(try envelope(version: 2))
    }

    func testWrongProviderMetadataDoesNotDiscover() async throws {
        await expectMetadataRefusal(try envelope(entries: [entry(id: "codex", route: ["model", "--agent", "codex", "--json"])]))
    }

    func testDuplicateSelectedProviderMetadataDoesNotDiscover() async throws {
        await expectMetadataRefusal(try envelope(entries: [entry(), entry()]))
    }

    func testDuplicateNonselectedProviderMetadataDoesNotDiscover() async throws {
        let other = entry(id: "codex", route: ["model", "--agent", "codex", "--json"])
        await expectMetadataRefusal(try envelope(entries: [entry(), other, other]))
    }

    func testNullCatalogDoesNotDiscover() async {
        await expectMetadataRefusal(#"{"schema_version":1,"catalog":null}"#)
    }

    func testNullDiscoveryRouteDoesNotGuessCommand() async throws {
        var declaration = entry()
        var models = try XCTUnwrap(declaration["models"] as? [String: Any])
        models["discover_cmd"] = NSNull()
        declaration["models"] = models
        await expectMetadataRefusal(try envelope(entries: [declaration]))
    }

    func testMissingDiscoveryMetadataDoesNotGuessCommand() async throws {
        await expectMetadataRefusal(try envelope(entries: [entry(omitRoute: true)]))
    }

    func testEmptyDiscoveryMetadataDoesNotGuessCommand() async throws {
        await expectMetadataRefusal(try envelope(entries: [entry(route: [])]))
    }

    func testForbiddenDiscoveryMetadataDoesNotExecute() async throws {
        for route in [
            ["model", "--agent", "antigravity", "--sign-in"],
            ["model", "--agent", "codex", "--json"],
            ["/bin/sh", "-c", "synthetic-forbidden"],
            ["model", "--agent", "antigravity", "--json", "--account", "foreign"]
        ] {
            await expectMetadataRefusal(try envelope(entries: [entry(route: route)]))
        }
    }

    func testOversizedValidMetadataDoesNotDiscover() async throws {
        let metadata = try envelope(paddingBytes: 1_048_577)
        XCTAssertGreaterThan(metadata.utf8.count, 1_048_576)
        XCTAssertNoThrow(try JSONSerialization.jsonObject(with: Data(metadata.utf8)))
        await expectMetadataRefusal(metadata)
    }

    func testSmallUnknownPaddingStillAllowsDiscovery() async throws {
        let metadata = try envelope(paddingBytes: 32)
        XCTAssertLessThan(metadata.utf8.count, 1_048_576)
        try await expectMetadataDiscovery(metadata)
    }

    func testMalformedMetadataDoesNotDiscover() async {
        await expectMetadataRefusal("not JSON")
    }

    func testOlderCLIRefusalDoesNotFallBackToHardcodedDiscovery() async {
        await expectMetadataRefusal("", ok: false)
    }

    func testNewerExplicitObservationDuringMetadataPreventsStaleDiscovery() async throws {
        let state = AntigravityCatalogState()
        let metadata = try envelope()
        let newer = try provider("fixture-newer", label: "Newer fixture")
        var calls: [[String]] = []
        await state.refresh(commandemPath: path, force: true, runner: { _, arguments in
            calls.append(arguments)
            XCTAssertTrue(state.accept(Data(newer.utf8)))
            return self.result(metadata)
        })
        XCTAssertEqual(calls, [passive], "AGY_PICKER_STALE_METADATA_MUST_NOT_DISCOVER")
        XCTAssertEqual(state.models, ["fixture-newer"])
        XCTAssertEqual(state.state, .available)
        XCTAssertFalse(state.isRefreshing)
    }

    func testCancellationDuringMetadataPreventsDiscovery() async throws {
        let state = AntigravityCatalogState()
        let metadata = try envelope()
        var calls: [[String]] = []
        let operation = Task { @MainActor in
            await state.refresh(commandemPath: self.path, force: true, runner: { _, arguments in
                calls.append(arguments)
                withUnsafeCurrentTask { $0?.cancel() }
                return self.result(metadata)
            })
        }
        await operation.value
        XCTAssertTrue(operation.isCancelled)
        XCTAssertEqual(calls, [passive], "AGY_PICKER_CANCELLED_METADATA_MUST_NOT_DISCOVER")
        XCTAssertEqual(state.models, [])
        XCTAssertEqual(state.state, .unavailable)
        XCTAssertFalse(state.isRefreshing)
    }
}
