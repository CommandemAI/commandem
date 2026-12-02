import XCTest
@testable import CommandemMenuBar

final class LoadoutExportTests: XCTestCase {
    private func tempDir() -> URL {
        let d = FileManager.default.temporaryDirectory.appendingPathComponent("loadout-export-\(UUID().uuidString)")
        addTeardownBlock { try? FileManager.default.removeItem(at: d) }
        return d
    }

    func testWritesSchemaVersionedFileWith0600() throws {
        let dir = tempDir()
        let mode = WorkMode(id: "x", name: "Mine", agent: "codex", model: "default", effort: "high",
                            account: "work", permissionMode: "plan", privacyMode: .standard, integrations: ["gh"])
        XCTAssertEqual(LoadoutExport.write([mode], into: dir), .written)
        let url = dir.appendingPathComponent(LoadoutExport.fileName)
        let doc = try JSONDecoder().decode(LoadoutExport.Document.self, from: Data(contentsOf: url))
        XCTAssertEqual(doc.schemaVersion, 1)
        XCTAssertEqual(doc.loadouts.first?.name, "Mine")
        XCTAssertEqual(doc.loadouts.first?.permissionMode, "plan")
        XCTAssertEqual(doc.loadouts.first?.account, "work")
        let perms = try FileManager.default.attributesOfItem(atPath: url.path)[.posixPermissions] as? Int
        XCTAssertEqual(perms, 0o600)
        let raw = try String(contentsOf: url, encoding: .utf8)
        XCTAssertTrue(raw.contains("\"schema_version\""))
        XCTAssertTrue(raw.contains("\"permission_mode\""))
    }

    func testIdenticalRewriteIsUnchangedAndNewerSchemaIsKept() throws {
        let dir = tempDir()
        let modes = WorkModeStore.builtIns
        XCTAssertEqual(LoadoutExport.write(modes, into: dir), .written)
        XCTAssertEqual(LoadoutExport.write(modes, into: dir), .unchanged)
        let url = dir.appendingPathComponent(LoadoutExport.fileName)
        let future = #"{"schema_version":9,"loadouts":[]}"#
        try future.write(to: url, atomically: true, encoding: .utf8)
        XCTAssertEqual(LoadoutExport.write(modes, into: dir), .refusedNewerSchema)
        XCTAssertEqual(try String(contentsOf: url, encoding: .utf8), future, "a newer-schema file must not be rewritten")
    }

    func testCorruptExistingFileIsQuarantinedNotOverwritten() throws {
        let dir = tempDir()
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let url = dir.appendingPathComponent(LoadoutExport.fileName)
        let corrupt = "{ not json"
        try corrupt.write(to: url, atomically: true, encoding: .utf8)
        XCTAssertEqual(LoadoutExport.write(WorkModeStore.builtIns, into: dir), .written)
        let q = dir.appendingPathComponent(LoadoutExport.fileName + ".corrupt")
        XCTAssertEqual(try String(contentsOf: q, encoding: .utf8), corrupt, "the corrupt bytes must be kept")
        let doc = try JSONDecoder().decode(LoadoutExport.Document.self, from: Data(contentsOf: url))
        XCTAssertEqual(doc.schemaVersion, 1)
    }

    func testNewerSchemaWithUnknownRowShapeIsStillRefused() throws {
        let dir = tempDir()
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let url = dir.appendingPathComponent(LoadoutExport.fileName)
        let future = #"{"schema_version":9,"loadouts":[{"id":7,"label":"new shape"}]}"#
        try future.write(to: url, atomically: true, encoding: .utf8)
        XCTAssertEqual(LoadoutExport.write(WorkModeStore.builtIns, into: dir), .refusedNewerSchema)
        XCTAssertEqual(try String(contentsOf: url, encoding: .utf8), future)
        XCTAssertFalse(FileManager.default.fileExists(atPath: url.path + ".corrupt"))
    }

    func testBuiltInsAreExportedAndSyncIsInertUnderTests() {
        XCTAssertTrue(LoadoutExport.rows(from: WorkModeStore.builtIns).contains { $0.name == "Fast Coding" && $0.builtIn == true })
        // A scratch defaults suite is not the standard defaults, so mayExport refuses: the sync must not touch the real support directory.
        let real = CommandemSupportDir.resolved.appendingPathComponent(LoadoutExport.fileName)
        let before = try? Data(contentsOf: real)
        let suite = ScratchDefaults(suiteName: "loadout-export-\(UUID().uuidString)")!
        WorkModeStore.saveCustom([WorkMode(name: "Throwaway")], defaults: suite)
        XCTAssertEqual(try? Data(contentsOf: real), before)
    }

    func testExportNeverTargetsRealSupportDirUnderTest() {
        // Standard defaults, no prefs override, under test, no support override:
        // this is the exact shape that would hit the real directory.
        XCTAssertFalse(LoadoutExport.mayExport(defaultsAreStandard: true, prefsOverrideActive: false,
                                               underTest: true, environment: [:]))
        XCTAssertFalse(LoadoutExport.mayExport(defaultsAreStandard: true, prefsOverrideActive: false,
                                               underTest: true, environment: ["COMMANDEM_SUPPORT_DIR": ""]))
        XCTAssertTrue(LoadoutExport.mayExport(defaultsAreStandard: true, prefsOverrideActive: false,
                                              underTest: true, environment: ["COMMANDEM_SUPPORT_DIR": "/tmp/x"]))
        XCTAssertFalse(LoadoutExport.mayExport(defaultsAreStandard: false, prefsOverrideActive: false,
                                               underTest: false, environment: [:]))
        XCTAssertFalse(LoadoutExport.mayExport(defaultsAreStandard: true, prefsOverrideActive: true,
                                               underTest: false, environment: [:]))
        XCTAssertTrue(LoadoutExport.mayExport(defaultsAreStandard: true, prefsOverrideActive: false,
                                              underTest: false, environment: [:]))
        XCTAssertTrue(LoadoutExport.runningUnderTest)
    }

    func testSaveCustomWithStandardDefaultsDoesNotWriteRealFile() throws {
        // Real-path guard: with no support override in this test process, a
        // saveCustom on the standard defaults must leave the real file alone.
        let env = ProcessInfo.processInfo.environment
        try XCTSkipIf(!(env["COMMANDEM_SUPPORT_DIR"] ?? "").isEmpty || !(env["COMMANDEM_HOME"] ?? "").isEmpty,
                       "a support override is set; the real path is not in play")
        let real = CommandemSupportDir.resolved.appendingPathComponent(LoadoutExport.fileName)
        let before = try? Data(contentsOf: real)
        LoadoutExport.syncToSupportDir(defaults: .standard)
        XCTAssertEqual(try? Data(contentsOf: real), before)
    }

    func testChoicePrecedenceAndEffectWording() {
        var c = SquadronLoadoutChoice(squadronWide: "Fast Coding", perWorker: [1: "Deep Research"])
        XCTAssertEqual(c.effective(worker: 0), "Fast Coding")
        XCTAssertEqual(c.effective(worker: 1), "Deep Research")
        XCTAssertEqual(c.routingLine, "loadout = \"Fast Coding\"")
        c.perWorker[2] = "a\"b"
        XCTAssertEqual(c.workerLine(2), "loadout = \"a\\\"b\"")
        let bypass = SquadronLoadoutChoice.unattendedEffect(of: WorkMode(name: "B", permissionMode: "bypassPermissions"))
        XCTAssertTrue(bypass.contains("tool floor stays"))
        let plan = SquadronLoadoutChoice.unattendedEffect(of: WorkMode(name: "P", permissionMode: "plan"))
        XCTAssertTrue(plan.contains("not engine-enforced"))
        XCTAssertFalse(plan.contains("runs read-only"))
        let strict = SquadronLoadoutChoice.unattendedEffect(of: WorkMode(name: "S", privacyMode: .strict))
        XCTAssertTrue(strict.contains("refused"))
    }
}
