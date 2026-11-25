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
        XCTAssertEqual(model.rows.count, 5)
        let row = try XCTUnwrap(model.rows.first)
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
        XCTAssertFalse(AgentPictureGenerator.isAvailable)
    }
}
