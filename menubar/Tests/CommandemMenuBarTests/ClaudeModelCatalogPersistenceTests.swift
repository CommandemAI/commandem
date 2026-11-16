import Darwin
import XCTest
@testable import CommandemMenuBar

@MainActor final class ClaudeModelCatalogPersistenceTests: XCTestCase {
    private func directory() throws -> URL {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("catalogue-owned-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        addTeardownBlock { try FileManager.default.removeItem(at: root) }
        return root
    }
    private func saved(account: String = "default") -> ClaudeModelCatalogueSnapshot {
        var value = ClaudeModelCatalogueSnapshot(account: account)
        value.discovered = ["owned-persisted-model"]
        value.labels = ["fable": "Owned Fable current"]
        value.available = true
        return value
    }
    func testNewInstanceLoadsOwnedLastGoodWithoutASettingsVisit() async throws {
        let root = try directory(), state = ClaudeModelCatalog.shared
        let before = state.snapshotForTesting(); defer { state.restoreForTesting(before) }
        try ClaudeModelCatalogDisk.save(saved(), directory: root)
        state.resetForTesting(directory: root)
        await state.loadPersisted()
        XCTAssertTrue(ClaudeModelCatalog.choices.contains("owned-persisted-model"))
        XCTAssertEqual(ChatModelPrefs.label("fable"), "Owned Fable current")
        let attributes = try FileManager.default.attributesOfItem(atPath: ClaudeModelCatalogDisk.fileURL(directory: root, account: "default").path)
        XCTAssertEqual((attributes[.posixPermissions] as? NSNumber)?.intValue, 0o600)
    }
    func testFutureSchemaSurvivesBothReadAndWriteAttemptsByteForByte() throws {
        let root = try directory(), url = ClaudeModelCatalogDisk.fileURL(directory: root, account: "default")
        let future = Data(#"{"schema_version":999,"owner_extension":"preserve-this-byte-order"}"#.utf8)
        try future.write(to: url)
        XCTAssertThrowsError(try ClaudeModelCatalogDisk.load(directory: root, account: "default"))
        XCTAssertThrowsError(try ClaudeModelCatalogDisk.save(saved(), directory: root))
        XCTAssertEqual(try Data(contentsOf: url), future)
    }
    func testCorruptCacheIsPreservedBeforeAReplacementCanBeSaved() throws {
        let root = try directory(), url = ClaudeModelCatalogDisk.fileURL(directory: root, account: "default")
        let corrupt = Data("owned incomplete JSON {".utf8); try corrupt.write(to: url)
        XCTAssertNil(try ClaudeModelCatalogDisk.load(directory: root, account: "default"))
        let evidence = try FileManager.default.contentsOfDirectory(at: root, includingPropertiesForKeys: nil)
            .filter { $0.lastPathComponent.contains(".corrupt-") }
        XCTAssertEqual(evidence.count, 1)
        XCTAssertEqual(try Data(contentsOf: XCTUnwrap(evidence.first)), corrupt)
        try ClaudeModelCatalogDisk.save(saved(), directory: root)
        let recovered = try XCTUnwrap(ClaudeModelCatalogDisk.load(directory: root, account: "default"))
        XCTAssertEqual(recovered.discovered, ["owned-persisted-model"])
        XCTAssertEqual(recovered.labels["fable"], "Owned Fable current")
    }
    func testInvalidLabelPayloadAndWrongAccountNeverBecomeAnAvailableCatalogue() throws {
        for corruption in ["control-label", "wrong-account"] {
            let root = try directory(), url = ClaudeModelCatalogDisk.fileURL(directory: root, account: "default")
            var value = saved()
            if corruption == "control-label" { value.labels["opus"] = "Owned\nforged menu row" }
            else { value.account = "other-owned-account" }
            try JSONEncoder().encode(value).write(to: url)
            XCTAssertNil(try ClaudeModelCatalogDisk.load(directory: root, account: "default"))
            XCTAssertFalse(FileManager.default.fileExists(atPath: url.path))
            let evidence = try FileManager.default.contentsOfDirectory(atPath: root.path).filter { $0.contains(".corrupt-") }
            XCTAssertEqual(evidence.count, 1)
        }
    }
    func testNonRegularCacheReadRefusesWithoutWaitingForAWriter() throws {
        let root = try directory(), url = ClaudeModelCatalogDisk.fileURL(directory: root, account: "default")
        XCTAssertEqual(mkfifo(url.path, 0o600), 0)
        let start = ProcessInfo.processInfo.systemUptime
        XCTAssertThrowsError(try ClaudeModelCatalogDisk.load(directory: root, account: "default"))
        XCTAssertLessThan(ProcessInfo.processInfo.systemUptime - start, 1)
    }
    func testEmptyOrFailedRefreshKeepsLastGoodAndDoesNotPublishUnchangedRows() async throws {
        let root = try directory(), state = ClaudeModelCatalog.shared
        let before = state.snapshotForTesting(); defer { state.restoreForTesting(before) }
        state.resetForTesting(directory: root)
        let declaration = #"{"schema_version":1,"catalog":[{"id":"claude","label":"Claude","models":{"static":[],"discover_cmd":["model","--agent","claude","--json"],"effort_levels":[]}}]}"#
        var response = #"{"agent":"claude","catalog":[{"id":"owned-current-model"}],"alias_targets":{"fable":{"id":"owned-fable","name":"Owned Fable current"}}}"#
        let runner: ClaudeModelCatalog.Runner = { _, args in
            .init(ok: true, output: args.first == "clis" ? declaration : response, stderr: "", exitCode: 0)
        }
        await state.refresh(commandemPath: "/owned/never-executed", force: true, runner: runner)
        let revision = state.revision, url = ClaudeModelCatalogDisk.fileURL(directory: root, account: "default")
        let good = try Data(contentsOf: url)
        await state.refresh(commandemPath: "/owned/never-executed", force: true, runner: runner)
        XCTAssertEqual(state.revision, revision, "a timestamp-only change cannot invalidate the composer")
        let refreshedGood = try Data(contentsOf: url)
        response = #"{"agent":"claude","catalog_status":"empty","models":[]}"#
        await state.refresh(commandemPath: "/owned/never-executed", force: true, runner: runner)
        XCTAssertEqual(try Data(contentsOf: url), refreshedGood)
        XCTAssertTrue(ClaudeModelCatalog.choices.contains("owned-current-model"))
        XCTAssertEqual(ChatModelPrefs.label("fable"), "Owned Fable current")
        XCTAssertEqual(state.revision, revision)
        XCTAssertTrue(state.status()?.contains("Could not refresh") == true)
        XCTAssertFalse(good.isEmpty)
    }
    func testExactFixtureStateRestorationIncludesTimingLabelsAndStoreRouting() throws {
        let state = ClaudeModelCatalog.shared, before = state.snapshotForTesting()
        let root = try directory()
        state.resetForTesting(directory: root)
        XCTAssertTrue(state.accept(Data(#"{"catalog":[{"id":"owned-alternate-model"}]}"#.utf8)))
        state.restoreForTesting(before)
        XCTAssertEqual(state.snapshotForTesting(), before)
    }
}
