import XCTest
@testable import CommandemMenuBar

/// Fleet-level Bots page: the Apply target, the pane route, and the launch
/// sheet's "Manage templates" link. The CLI is injected; nothing here
/// dispatches work or touches the real support directory.
final class BotsFleetTests: XCTestCase {
    func testApplyTargetIsThePickedProjectNotTheCurrentOne() {
        XCTAssertEqual(BotsApplyTarget.resolve(picked: "Lighthouse", current: "Harbor", explicit: true), "Lighthouse")
        XCTAssertEqual(BotsApplyTarget.resolve(picked: "Lighthouse", current: "Harbor", explicit: false), "Lighthouse")
        XCTAssertNil(BotsApplyTarget.resolve(picked: "", current: "Harbor", explicit: true),
                     "the fleet page never applies to a project nobody chose")
        XCTAssertEqual(BotsApplyTarget.resolve(picked: "", current: "Harbor", explicit: false), "Harbor")
    }

    private final class Rec: @unchecked Sendable {
        var calls: [[String]] = []; let l = NSLock()
        func add(_ a: [String]) { l.lock(); calls.append(a); l.unlock() }
    }

    @MainActor private func recordingModel(_ rec: Rec) -> BotsModel {
        BotsModel(run: { args in
            rec.add(args)
            return .init(ok: true, output: #"{"template_default":{"project":"x","template":"dev-team"}}"#, stderr: "", exitCode: 0)
        })
    }

    /// The button's own function: planting `current` in place of `picked` there fails this.
    @MainActor func testApplyWritesTheDefaultForThePickedProject() async {
        let rec = Rec()
        await BotsApplyTarget.apply(model: recordingModel(rec), picked: "Lighthouse", current: "Harbor",
                                    explicit: true, template: "dev-team")
        XCTAssertEqual(rec.calls.first, ["swarm", "template", "default", "Lighthouse", "dev-team", "--json"])
        XCTAssertFalse(rec.calls.contains { $0.contains("Harbor") })
    }

    @MainActor func testApplyWithNoChosenProjectOnTheFleetPageWritesNothing() async {
        let rec = Rec()
        await BotsApplyTarget.apply(model: recordingModel(rec), picked: "", current: "Harbor",
                                    explicit: true, template: "dev-team")
        XCTAssertTrue(rec.calls.isEmpty, "\(rec.calls)")
    }

    @MainActor func testClearActsOnThePickedProjectOnly() async {
        let rec = Rec()
        await BotsApplyTarget.clear(model: recordingModel(rec), picked: "Lighthouse", current: "Harbor", explicit: true)
        XCTAssertFalse(rec.calls.isEmpty)
        XCTAssertTrue(rec.calls.allSatisfy { $0.contains("Lighthouse") && !$0.contains("Harbor") }, "\(rec.calls)")
        await BotsApplyTarget.clear(model: recordingModel(rec), picked: "", current: "Harbor", explicit: true)
        XCTAssertFalse(rec.calls.contains { $0.contains("Harbor") })
    }

    /// Renaming web_screen_labels.bots in contract/vocab.json must fail here:
    /// the pane title, the palette row and the shortcut slot all carry it.
    func testBotsLabelEverywhereIsTheVocabLabel() throws {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("contract/vocab.json")
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        let label = try XCTUnwrap((object["web_screen_labels"] as? [String: String])?["bots"])
        XCTAssertEqual(WorkPane.bots.title, label)
        XCTAssertEqual(PaletteTable.rows.first { $0.command == WorkPane.bots.command }?.title, label)
        XCTAssertEqual(KBCommandAction.palette.first { $0.command == WorkPane.bots.command }?.title, label)
    }

    /// concept_labels in contract/vocab.json is the owner-approved vocabulary (2026-12-03).
    func testConceptLabelsArePinned() throws {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("contract/vocab.json")
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        let labels = try XCTUnwrap(object["concept_labels"] as? [String: [String: String]])
        let want: [String: [String]] = [
            "account": ["Account", "Accounts"], "profile": ["Profile", "Profiles"],
            "persona": ["Persona", "Personas"], "guardrails": ["Guardrails", "Guardrails"],
            "member": ["Member", "Members"], "squadron_template": ["Squadron template", "Squadron templates"],
            "standing_squadron": ["Admiral's Guard", "Admiral's Guards"],
            "tier": ["Tier", "Tiers"], "loadout": ["Loadout", "Loadouts"],
        ]
        XCTAssertEqual(Set(labels.keys), Set(want.keys))
        for (id, pair) in want {
            XCTAssertEqual([labels[id]?["singular"], labels[id]?["plural"]], pair.map { Optional($0) }, id)
        }
    }

    func testBotsIsAWorkPaneWithItsOwnCommand() {
        XCTAssertEqual(WorkPane.forCommand("bots"), .bots)
        XCTAssertEqual(WorkPane.bots.title, "Bots")
        XCTAssertFalse(WorkPane.bots.icon.isEmpty)
        XCTAssertEqual(DesignTabRouting.command, "design", "the design command is frozen")
    }

    /// The link closes the sheet and queues the command that routes to the Bots pane.
    func testLaunchSheetLinkOpensTheBotsPage() {
        var shown = true
        var queued: [String] = []
        BotsLaunchLink.open(sheetShown: &shown) { queued.append($0) }
        XCTAssertFalse(shown, "the sheet must close")
        XCTAssertEqual(queued.count, 1)
        XCTAssertEqual(queued.first.flatMap(WorkPane.forCommand), .bots)
    }

    /// The window must hand the sheet that link (a sheet built without one hides it).
    @MainActor func testSheetShowsTheLinkOnlyWhenGivenOneAndTheWindowGivesIt() throws {
        let run: SquadronLaunchModel = SquadronLaunchModel { _ in .init(ok: false, output: "", stderr: "", exitCode: 1) }
        XCTAssertNotNil(SquadronLaunchSheet(model: run, projects: ["Harbor"], manageTemplates: {}).manageTemplates)
        XCTAssertNil(SquadronLaunchSheet(model: run, projects: ["Harbor"]).manageTemplates)
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/CommandemWindow.swift")
        let w = try String(contentsOf: url, encoding: .utf8)
        XCTAssertTrue(w.contains("manageTemplates: openBotsFromLaunchSheet"), "the window does not pass the link to the launch sheet")
        XCTAssertTrue(w.contains("BotsLaunchLink.open("), "the window's handler does not use BotsLaunchLink")
    }

    /// One choice can never show another project's default: the personas picker
    /// says Harbor and has its default loaded, but Apply is unset or on another project.
    func testDefaultLineFollowsTheApplyPickerNotThePersonasPicker() {
        // Fleet page, Apply unset: ask the owner to pick, never show Harbor's default.
        let unset = BotsDefaultLine.text(template: "night-shift", readFor: "Harbor", target: nil, explicit: true)
        XCTAssertEqual(unset, "Pick a project to see its default.")
        // Apply on Lighthouse while the loaded default is still Harbor's: nothing from Harbor.
        let other = BotsDefaultLine.text(template: "night-shift", readFor: "Harbor", target: "Lighthouse", explicit: true)
        XCTAssertFalse((other ?? "").contains("night-shift"))
        // Apply on Lighthouse with its own default loaded: shown.
        XCTAssertEqual(BotsDefaultLine.text(template: "dev-team", readFor: "Lighthouse", target: "Lighthouse", explicit: true),
                       "Default for Lighthouse: dev-team")
        // The per-project Design-style use is unchanged.
        XCTAssertEqual(BotsDefaultLine.text(template: "night-shift", readFor: "Harbor", target: "Harbor", explicit: false),
                       "Default for Harbor: night-shift")
    }
}
