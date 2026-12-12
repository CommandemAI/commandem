#if DEBUG
import SwiftUI

// Snapshot cases for the Bots section: the section (personas and the template
// list) and the template builder, Midnight and Paper, at 980 and 520 wide.
enum BotsSnapshotCatalog {
    static let names: [String] = ["bots-section", "bots-builder"].flatMap { kind in
        ["midnight", "light"].flatMap { scheme in ["980", "520"].map { "\(kind)-\(scheme)-\($0).png" } }
    } + ["midnight", "light"].map { "bots-fleet-\($0)-980.png" }
        + ["midnight", "light"].map { "bots-history-error-\($0)-980.png" }
        + ["midnight", "light"].map { "agent-editor-\($0)-760.png" } + AgentProfileSnapshotCatalog.names
}

extension Snapshot {
    static func renderBotsSamples(into dir: String) {
        renderAgentProfileSamples(into: dir)
        let prior = ThemeStore.verificationOverride
        defer { ThemeStore.verificationOverride = prior }
        let personas = [
            AgentPersonaFile(path: "/p/.claude/agents/code-reviewer.md", name: "code-reviewer",
                             description: "Reviews changes for bugs and risk before they land.",
                             model: "opus", tools: AgentStarterCatalog.readOnlyTools),
            AgentPersonaFile(path: "/p/.claude/agents/planner.md", name: "planner",
                             description: "Plans multi-step work before implementation.",
                             model: "sonnet", tools: ["search", "fetch"]),
            // From the shared library (listed read-only through the project).
            AgentPersonaFile(path: "/support/agents/release-notes.md", name: "release-notes",
                             description: "Drafts release notes from merged work; shared by every project.",
                             model: "sonnet", tools: ["Read", "Grep"], source: "shared", readOnly: true),
        ]
        let rows: [BotsTemplateRow] = [
            .init(name: "bug-squad", description: "Squad leader, reproducer, fixer and verifier.",
                  latest: .init(version: 1, revision: "a1b2c3"), builtin: true),
            .init(name: "dev-team", description: "Planner, two builders and a reviewer.",
                  latest: .init(version: 3, revision: "d4e5f6"), shadows_builtin: true),
            .init(name: "review-panel", description: "Three reviewers on different agents.",
                  latest: .init(version: 1, revision: "0a1b2c"), builtin: true),
            .init(name: "night-shift", description: "Mine: leader and two builders for overnight work.",
                  latest: .init(version: 2, revision: "9f8e7d")),
        ]
        let draft = SquadronTemplateDraft.decode(showOutput: Self.botsFixtureShow)
        let history = [BotsHistoryRow(version: 3, revision: "d4e5f6a1", saved: "Nov 25, 2026 at 2:02 PM"),
                       BotsHistoryRow(version: 2, revision: "b3c4d5e6", saved: "Nov 24, 2026 at 9:40 AM"),
                       BotsHistoryRow(version: 1, revision: "a1b2c3d4", saved: "shipped with the app")]
        let modes = [WorkMode(name: "Fast Coding", permissionMode: "bypassPermissions"),
                     WorkMode(name: "Strict Review", permissionMode: "default")]
        for dark in [true, false] {
            let theme = toolbarFixtureThemeForBar(dark: dark)
            ThemeStore.verificationOverride = theme
            withAppearancePref(dark: dark) {
                do {
                    let model = BotsModel(run: { _ in .init(ok: false, output: "", stderr: "fixture", exitCode: 1) })
                    model.preloadForSnapshot(rows: rows, draft: draft, openedFrom: ("dev-team", 3, false),
                                             history: history, defaultTemplate: "night-shift", defaultProject: "Harbor")
                    shot("bots-fleet-" + (dark ? "midnight" : "light") + "-980", into: dir, size: CGSize(width: 980, height: 1760)) {
                        BotsFleetContent(model: model, projects: ["Harbor", "Lighthouse"], project: .constant("Harbor"), modes: modes) { p in
                            AgentPersonaSettingsPane(fixtureProject: p, agents: personas)
                        }
                        .padding(Space.lg)
                        .frame(maxHeight: .infinity, alignment: .top)
                        .themedSurface(.base, fallback: Color.clear)
                        .themedForeground()
                        .tint(Color(hex: theme.accent))
                        .preferredColorScheme(dark ? .dark : .light)
                    }
                }
                do {
                    // The history read failed: the builder says so, with Retry.
                    let model = BotsModel(run: { _ in .init(ok: false, output: "", stderr: "fixture", exitCode: 1) })
                    model.preloadForSnapshot(rows: rows, draft: draft, openedFrom: ("dev-team", 3, false),
                                             historyError: "Version history could not be read: the output was not understood.",
                                             defaultTemplate: "night-shift", defaultProject: "Harbor")
                    shot("bots-history-error-" + (dark ? "midnight" : "light") + "-980", into: dir, size: CGSize(width: 980, height: 1640)) {
                        BotsSectionContent(model: model, project: "Harbor", projects: ["Harbor", "Lighthouse"], modes: modes) {
                            AgentPersonaSettingsPane(fixtureProject: "Harbor", agents: personas)
                        }
                        .padding(Space.lg)
                        .frame(maxHeight: .infinity, alignment: .top)
                        .themedSurface(.base, fallback: Color.clear)
                        .themedForeground()
                        .tint(Color(hex: theme.accent))
                        .preferredColorScheme(dark ? .dark : .light)
                    }
                }
                // The agent editor's routing row: "Role: none", no Crew wording.
                do {
                    var fields = AgentEditorFields()
                    fields.name = "Reviewer"; fields.description = "Reviews changes before they land."
                    fields.routingEngine = "claude"; fields.modelID = "sonnet"; fields.personaRole = "reviewer"
                    fields.system = "Review the diff for bugs and risk."
                    let editor = AgentEditorModel()
                    editor.seedLoaded(fields, slug: "reviewer")
                    shot("agent-editor-" + (dark ? "midnight" : "light") + "-760", into: dir, size: CGSize(width: 760, height: 760)) {
                        AgentBuilderEditorView(model: editor, project: "Harbor", commandemPath: nil, fixture: true)
                            .padding(Space.lg)
                            .frame(maxHeight: .infinity, alignment: .top)
                            .themedSurface(.base, fallback: Color.clear)
                            .themedForeground()
                            .tint(Color(hex: theme.accent))
                            .preferredColorScheme(dark ? .dark : .light)
                    }
                }
                for width in [980, 520] {
                    for kind in ["section", "builder"] {
                        let model = BotsModel(run: { _ in .init(ok: false, output: "", stderr: "fixture", exitCode: 1) })
                        if kind == "section" {
                            model.preloadForSnapshot(rows: rows, defaultTemplate: "night-shift", defaultProject: "Harbor")
                        } else {
                            model.preloadForSnapshot(rows: rows, draft: draft, openedFrom: ("dev-team", 3, false),
                                                     history: history, defaultTemplate: "night-shift", defaultProject: "Harbor")
                        }
                        let name = "bots-\(kind)-" + (dark ? "midnight" : "light") + "-\(width)"
                        let height: CGFloat = kind == "section" ? (width == 980 ? 760 : 820) : (width == 980 ? 1640 : 2020)
                        shot(name, into: dir, size: CGSize(width: CGFloat(width), height: height)) {
                            BotsSectionContent(model: model, project: "Harbor", projects: ["Harbor", "Lighthouse"], modes: modes) {
                                AgentPersonaSettingsPane(fixtureProject: "Harbor", agents: personas)
                            }
                            .padding(Space.lg)
                            .frame(maxHeight: .infinity, alignment: .top)
                            .themedSurface(.base, fallback: Color.clear)
                            .themedForeground()
                            .tint(Color(hex: theme.accent))
                            .preferredColorScheme(dark ? .dark : .light)
                        }
                    }
                }
            }
        }
    }

    static let botsFixtureShow = """
    {"template":{"definition":{"name":"dev-team","description":"Planner, two builders and a reviewer.",
      "params":{"repo":{"required":true},"leader_loadout":{"default":"Strict Review"},"builder_loadout":{"default":"Fast Coding"}},
      "caps":{"max_turns":30,"max_budget_usd":3,"fanout":5},
      "workers":[
        {"project":"{{repo}}","task":"You are the squad leader. Plan the split, watch progress and report one summary.","role":"super","loadout":"{{leader_loadout}}","leader":true},
        {"project":"{{repo}}","task":"Build the first half of the plan and report to the squad leader.","agent":"\(AgentBuilderSheet.engineChoices[1])","model":"gpt-6","loadout":"{{builder_loadout}}","verify":"go test ./..."},
        {"project":"{{repo}}","task":"Review the builders' work against the goal.","agent":"\(AgentBuilderSheet.engineChoices[0])","model":"sonnet","loadout":"Strict Review"}
      ]}}}
    """
}
#endif
