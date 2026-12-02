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

    @MainActor func testApplyWritesTheDefaultForThePickedProject() async {
        final class Rec: @unchecked Sendable { var calls: [[String]] = []; let l = NSLock()
            func add(_ a: [String]) { l.lock(); calls.append(a); l.unlock() } }
        let rec = Rec()
        let m = BotsModel(run: { args in
            rec.add(args)
            return .init(ok: true, output: #"{"template_default":{"project":"Lighthouse","template":"dev-team"}}"#, stderr: "", exitCode: 0)
        })
        let target = BotsApplyTarget.resolve(picked: "Lighthouse", current: "Harbor", explicit: true)
        await m.applyToProject(target ?? "", template: "dev-team")
        XCTAssertEqual(rec.calls.first, ["swarm", "template", "default", "Lighthouse", "dev-team", "--json"])
        XCTAssertFalse(rec.calls.contains { $0.contains("Harbor") })
    }

    func testBotsIsAWorkPaneWithItsOwnCommand() {
        XCTAssertEqual(WorkPane.forCommand("bots"), .bots)
        XCTAssertEqual(WorkPane.bots.title, "Bots")
        XCTAssertFalse(WorkPane.bots.icon.isEmpty)
        XCTAssertEqual(DesignTabRouting.command, "design", "the design command is frozen")
    }

    @MainActor func testLaunchSheetLinkOpensTheBotsPage() {
        var opened = 0
        let sheet = SquadronLaunchSheet(model: SquadronLaunchModel { _ in .init(ok: false, output: "", stderr: "", exitCode: 1) },
                                        projects: ["Harbor"], manageTemplates: { opened += 1 })
        sheet.manageTemplates?()
        XCTAssertEqual(opened, 1)
        XCTAssertNil(SquadronLaunchSheet(model: SquadronLaunchModel { _ in .init(ok: false, output: "", stderr: "", exitCode: 1) },
                                         projects: ["Harbor"]).manageTemplates)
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
