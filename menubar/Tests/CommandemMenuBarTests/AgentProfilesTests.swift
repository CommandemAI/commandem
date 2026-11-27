import XCTest
@testable import CommandemMenuBar

/// Agent profiles: the face is a pure function of the stable id, the tag line and
/// ring come from the verb's view, and rename goes through the verb. The CLI is
/// injected; nothing here touches the real support directory.
final class AgentProfilesTests: XCTestCase {
    final class Recorder: @unchecked Sendable {
        private let lock = NSLock()
        private(set) var calls: [[String]] = []
        func record(_ a: [String]) { lock.lock(); calls.append(a); lock.unlock() }
    }

    func testSameSeedSameFaceAndPinnedValue() {
        XCTAssertEqual(AgentFaceSpec(seed: "claude-4"), AgentFaceSpec(seed: "claude-4"))
        // Pinned so a refactor cannot silently change every agent's face.
        XCTAssertEqual(AgentFaceSpec.hash("claude-4"), 15236739708564055790)
        let f = AgentFaceSpec(seed: "claude-4")
        XCTAssertEqual([f.plate, f.head, f.eyes, f.mouth, f.antenna, f.ears], [6, 1, 4, 0, 0, 0])
    }

    func testDifferentSeedsGiveVariety() {
        let keys = Set((1...40).map { AgentFaceSpec(seed: "agent-\($0)").cacheKey })
        XCTAssertGreaterThan(keys.count, 30)
    }

    func testAvatarImageIsCachedPerSpecAndScheme() {
        let spec = AgentFaceSpec(seed: "codex-1")
        let a = AgentAvatarImage.robot(spec, px: 64, dark: true)
        XCTAssertTrue(a === AgentAvatarImage.robot(spec, px: 64, dark: true))
        XCTAssertFalse(a === AgentAvatarImage.robot(spec, px: 64, dark: false))
    }

    func testTagLineFullTagsAndHover() throws {
        let row = try XCTUnwrap(AgentProfileSnapshotCatalog.rows().first { $0.id == "claude-4" })
        XCTAssertEqual(row.tags.line, "claude \u{00B7} builder \u{00B7} sonnet \u{00B7} night-shift \u{00B7} builder-sonnet")
        XCTAssertEqual(row.tags.full.map(\.label), ["Agent", "Role", "Model", "Squadron", "Loadout", "Account", "Workbench"])
        XCTAssertTrue(row.hoverText.hasPrefix("Skipper (claude-4)\nAgent: claude"))
        XCTAssertTrue(row.hoverText.contains("Workbench: commandem-claude-4"))
        XCTAssertEqual(AgentProfileRow.Tags.query(label: "Role", value: "builder"), "role:builder")
    }

    func testRingMappingMatchesTheVerbVocabulary() {
        XCTAssertEqual(AgentProfileSnapshotCatalog.rows().map(\.ringState), [.busy, .waiting, .failed, .idle, .idle])
        XCTAssertEqual(Set(AgentRing.allCases.map(\.rawValue)), ["busy", "waiting", "failed", "idle"])
        XCTAssertEqual(AgentRing(rawValue: "nonsense") ?? .idle, .idle)
        XCTAssertEqual(Set(AgentRing.allCases.map(\.word)).count, 4)
    }

    func testRoleBadgeMapping() {
        XCTAssertEqual(AgentRoleBadge.personaID(for: "builder"), "developer")
        XCTAssertEqual(AgentRoleBadge.personaID(for: "super"), "orchestrator")
        XCTAssertEqual(AgentRoleBadge.personaID(for: "Reviewer B"), "reviewer")
        XCTAssertNil(AgentRoleBadge.personaID(for: "mystery"))
        XCTAssertNil(AgentRoleBadge.personaID(for: nil))
    }

    @MainActor func testRenameFlowCallsVerbThenReloads() async throws {
        let rec = Recorder()
        let list = AgentProfileSnapshotCatalog.fixtureJSON
        let model = AgentProfilesModel(run: { args in
            rec.record(args)
            return args.contains("rename") ? .init(ok: true, output: "{}", stderr: "", exitCode: 0)
                                           : .init(ok: true, output: list, stderr: "", exitCode: 0)
        })
        await model.load()
        // The fixed Admiral row is listed first (37cc6e845) and is not renameable.
        XCTAssertEqual(model.rows.count, 6)
        XCTAssertEqual(model.rows.first?.id, AdmiralProfile.row.id)
        let row = try XCTUnwrap(model.rows.first { $0.id == "claude-4" })
        model.beginRename(row)
        XCTAssertEqual(model.renamingID, "claude-4")
        XCTAssertEqual(model.renameText, "Skipper")
        model.renameText = "  Captain  "
        await model.commitRename()
        XCTAssertNil(model.renamingID)
        XCTAssertTrue(rec.calls.contains(["profile", "rename", "claude-4", "Captain", "--json"]))
        XCTAssertEqual(rec.calls.last, ["profile", "ls", "--json"])
        XCTAssertEqual(AgentProfileDirectory.shared.name(for: "claude-4"), "Skipper")
        XCTAssertEqual(AgentProfileDirectory.shared.name(for: "unknown-9"), "unknown-9")
    }

    @MainActor func testRenameRefusalStaysOpenWithVerbWords() async throws {
        let model = AgentProfilesModel(run: { _ in
            .init(ok: false, output: "", stderr: "commandem: profile: the name \"Kestrel\" is already used by codex-1", exitCode: 1)
        })
        model.preloadForSnapshot(rows: AgentProfileSnapshotCatalog.rows())
        model.beginRename(model.rows[0])
        model.renameText = "Kestrel"
        await model.commitRename()
        XCTAssertEqual(model.renamingID, "claude-4")
        XCTAssertTrue(model.renameError?.contains("already used by codex-1") == true)
        model.cancelRename()
        XCTAssertNil(model.renamingID)
        XCTAssertNil(model.renameError)
    }

    @MainActor func testTagFilterRunsTheVerbQuery() async {
        let rec = Recorder()
        let model = AgentProfilesModel(run: { args in
            rec.record(args)
            return .init(ok: true, output: "{\"profiles\":[]}", stderr: "", exitCode: 0)
        })
        await model.filter(by: "role:reviewer")
        XCTAssertEqual(rec.calls.last, ["profile", "ls", "--json", "role:reviewer"])
        XCTAssertEqual(model.query, "role:reviewer")
        XCTAssertTrue(model.rows.isEmpty)
    }

    @MainActor func testUnreadableListShowsAnError() async {
        let model = AgentProfilesModel(run: { _ in .init(ok: true, output: "not json", stderr: "", exitCode: 0) })
        await model.load()
        XCTAssertNotNil(model.error)
    }

    func testRecordLineSaysReportsNotProof() {
        let r = AgentProfileRow.Record(squadrons: 1, tasks_done: 2, tasks_failed: 0, checks_reported: 1)
        XCTAssertEqual(AgentProfilePage.recordLine(r), "1 squadron \u{00B7} 2 tasks done \u{00B7} 0 tasks failed \u{00B7} 1 check reported")
    }

    // MARK: picture generation sheet

    final class MainFlag: @unchecked Sendable {
        private let lock = NSLock()
        private var _sawMain = false
        var sawMain: Bool { lock.lock(); defer { lock.unlock() }; return _sawMain }
        func note() { lock.lock(); if Thread.isMainThread { _sawMain = true }; lock.unlock() }
    }

    private static func ok(_ json: String) -> CommandemExec.Result { .init(ok: true, output: json, stderr: "", exitCode: 0) }

    private static let readyJSON = """
    {"image_provider":{"provider":"openai","model":"gpt-image-1","ready":true,
     "plan":{"provider":"openai","model":"gpt-image-1","size":"1024x1024","estimated_cost_usd":0.042,"price_source":"s"}}}
    """

    @MainActor func testSheetNoProviderShowsTheVerbsReasonAndCannotGenerate() async {
        let m = AgentPictureGeneratorModel(agentID: "claude-4", previous: .init(kind: "robot"), run: { _ in
            Self.ok("{\"image_provider\":{\"provider\":\"none\",\"ready\":false,\"reason\":\"no image provider is set\"}}")
        })
        m.prompt = "a robot"
        await m.loadPlan()
        XCTAssertEqual(m.phase, .noProvider("no image provider is set"))
        XCTAssertFalse(m.canGenerate)
    }

    @MainActor func testSheetReadyShowsProviderAndCostBeforeRunning() async {
        let rec = Recorder()
        let m = AgentPictureGeneratorModel(agentID: "claude-4", previous: .init(kind: "robot"), run: { a in
            rec.record(a); return Self.ok(Self.readyJSON)
        })
        await m.loadPlan()
        XCTAssertEqual(m.phase, .ready("OpenAI (gpt-image-1), 1024x1024, about $0.042 per picture."))
        XCTAssertFalse(m.canGenerate, "an empty prompt cannot run")
        XCTAssertEqual(rec.calls, [["profile", "image-provider", "--json"]], "loading the plan must not generate")
    }

    @MainActor func testGenerateRunsOffMainThenPreviewThenDiscardRestoresPreviousPicture() async throws {
        let rec = Recorder(), flag = MainFlag()
        let png = FileManager.default.temporaryDirectory.appendingPathComponent("gen-\(UUID().uuidString).png")
        let rep = try XCTUnwrap(NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 4, pixelsHigh: 4, bitsPerSample: 8,
                                                 samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
                                                 colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0))
        try XCTUnwrap(rep.representation(using: .png, properties: [:])).write(to: png)
        defer { try? FileManager.default.removeItem(at: png) }
        let m = AgentPictureGeneratorModel(agentID: "claude-4", previous: .init(kind: "robot", seed: "plover-7"), run: { a in
            flag.note(); rec.record(a)
            if a.contains("generate") { return Self.ok("{\"generation\":{\"path\":\"\(png.path)\"}}") }
            return Self.ok(Self.readyJSON)
        })
        await m.loadPlan()
        m.prompt = "  a friendly robot  "
        XCTAssertTrue(m.canGenerate)
        await m.generate()
        XCTAssertEqual(m.phase, .preview)
        XCTAssertNotNil(m.previewImage)
        XCTAssertEqual(rec.calls.last, ["profile", "generate", "claude-4", "--prompt", "a friendly robot", "--json"])
        XCTAssertFalse(flag.sawMain, "the verb must run off the main thread")
        let ok = await m.discard()
        XCTAssertTrue(ok)
        XCTAssertEqual(rec.calls.last, ["profile", "set-picture", "claude-4", "robot:plover-7", "--json"])
    }

    @MainActor func testUseKeepsThePictureAndDiscardThenDoesNothing() async throws {
        let rec = Recorder()
        let m = AgentPictureGeneratorModel(agentID: "claude-4", previous: .init(kind: "robot"), run: { a in
            rec.record(a)
            return a.contains("generate") ? Self.ok("{\"generation\":{\"path\":\"/nonexistent.png\"}}") : Self.ok(Self.readyJSON)
        })
        await m.loadPlan(); m.prompt = "x"; await m.generate()
        m.use()
        await m.discard()
        XCTAssertFalse(rec.calls.contains { $0.contains("set-picture") })
    }

    @MainActor func testGenerateFailureShowsTheVerbsWords() async {
        let m = AgentPictureGeneratorModel(agentID: "a", previous: .init(kind: "robot"), run: { a in
            a.contains("generate") ? .init(ok: false, output: "", stderr: "commandem: profile: the image provider answered HTTP 401", exitCode: 1) : Self.ok(Self.readyJSON)
        })
        await m.loadPlan(); m.prompt = "x"; await m.generate()
        guard case .failed(let msg) = m.phase else { return XCTFail("want failed, got \(m.phase)") }
        XCTAssertTrue(msg.contains("HTTP 401"))
    }

    @MainActor func testProviderPickerSetsTheSettingThroughTheVerb() async {
        let rec = Recorder()
        let model = AgentProfilesModel(run: { a in rec.record(a); return Self.ok(Self.readyJSON) })
        await model.setImageProvider("openai")
        XCTAssertEqual(rec.calls.last, ["profile", "image-provider", "openai", "--json"])
        XCTAssertEqual(model.imageProvider?.provider, "openai")
    }

    func testCostTextAndCreditsNote() {
        XCTAssertEqual(AgentImageProviderSetting.costText(0), "no provider charge")
        XCTAssertEqual(AgentImageProviderSetting.costText(0.02), "about $0.020")
        XCTAssertTrue(AgentPictureGenerator.creditsNote.contains("spends credits"))
    }
}
