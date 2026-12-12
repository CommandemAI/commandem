#if DEBUG
import SwiftUI

// Snapshot cases for the squadron launch sheet: a previewed plan with one
// Loadout blocker (Launch disabled with the reason), Midnight and Paper.
enum SquadronLaunchSnapshotCatalog {
    static let names = ["squadron-launch-blocked-midnight.png", "squadron-launch-blocked-light.png"]
}

extension Snapshot {
    static func renderSquadronLaunchSamples(into dir: String) {
        let prior = ThemeStore.verificationOverride
        defer { ThemeStore.verificationOverride = prior }
        for dark in [true, false] {
            let theme = toolbarFixtureThemeForBar(dark: dark)
            ThemeStore.verificationOverride = theme
            withAppearancePref(dark: dark) {
                let model = SquadronLaunchModel { _ in .init(ok: false, output: "", stderr: "fixture", exitCode: 1) }
                let shape = SquadronTemplateShape.parse("""
                [params.target]
                required = true
                [params.loadout]
                [params.second]
                [routing]
                loadout = "{{loadout}}"
                [[worker]]
                project = "{{target}}"
                task = "Review the diff for regressions"
                [[worker]]
                project = "{{target}}"
                task = "Write missing tests"
                loadout = "{{second}}"
                """)
                var selection = SquadronLaunchSelection(template: "review-and-test", version: 2, project: "Harbor")
                selection.loadouts.squadronWide = "Fast Coding"
                selection.loadouts.perWorker[2] = "Strict Review"
                let json = #"""
                {"swarm_plan":{"workers":[
                {"project":"Harbor","task":"Review the diff for regressions","routing":{"agent":"codex","model":"gpt-6","effort":"high"},
                 "loadout_applied":{"name":"Fast Coding","source":"routing","from_loadout":["agent","model","effort"],"not_applied":["integrations: gh"],"mode":"acceptEdits","mode_note":"runs as any unattended worker: the tool floor stays"}},
                {"project":"Harbor","task":"Write missing tests","routing":{"agent":"claude","model":"sonnet"},
                 "loadout_applied":{"name":"Strict Review","source":"worker","from_loadout":["agent","model"],"mode":"default","mode_note":"standard unattended access, told not to edit"}}],
                "execution_available":false,"loadout_blockers":["worker 2: privacy mode strict is not supported for unattended workers"],
                "execution_boundary":"a Loadout setting cannot be honored by unattended workers; execution is refused"}}
                """#
                model.preloadForSnapshot(
                    templates: [SquadronTemplateRow(name: "review-and-test", description: "Review a diff, then add tests",
                                                    latest: .init(version: 2, revision: "a1b2c3"))],
                    selection: selection, shape: shape, preview: SquadronPreview.decode(json))
                let modes = [WorkMode(name: "Fast Coding", permissionMode: "bypassPermissions"),
                             WorkMode(name: "Strict Review", permissionMode: "default", privacyMode: .strict)]
                let name = "squadron-launch-blocked-" + (dark ? "midnight" : "light")
                shot(name, into: dir, size: CGSize(width: 680, height: 900)) {
                    SquadronLaunchSheet(model: model, projects: ["Harbor", "Lighthouse"], modes: modes)
                        .themedSurface(.base, fallback: Color.clear)
                        .themedForeground()
                        .tint(Color(hex: theme.accent))
                        .preferredColorScheme(dark ? .dark : .light)
                }
            }
        }
    }
}
#endif
