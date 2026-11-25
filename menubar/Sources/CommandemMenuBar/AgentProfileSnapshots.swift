import SwiftUI

// Snapshot cases for agent profiles: the avatar set (faces, role badges, rings,
// squadron badge, three sizes), the Profiles list and one profile page, in
// Midnight and Paper at 980 and 520 wide.
enum AgentProfileSnapshotCatalog {
    static let names: [String] = ["profiles-avatars", "profiles-list", "profiles-page"].flatMap { kind in
        ["midnight", "light"].flatMap { scheme in ["980", "520"].map { "\(kind)-\(scheme)-\($0).png" } }
    }

    static let fixtureJSON = """
    {"profiles":[
     {"id":"claude-4","name":"Skipper","picture":{"kind":"robot"},"tags":{"agent":"claude","role":"builder","model":"sonnet","squadron":"night-shift","loadout":"builder-sonnet","account":"work","workbench":"commandem-claude-4"},"tag_line":"claude","ring":"busy","squadron_id":"sq-0827e9d4","project":"Harbor","record":{"squadrons":3,"tasks_done":7,"tasks_failed":1,"checks_reported":5,"missions":["m-586ae1b1","m-0d374871"],"evidence":["sq-0827e9d4","sq-11aa22bb"]}},
     {"id":"codex-1","name":"Kestrel","picture":{"kind":"robot"},"tags":{"agent":"codex","role":"reviewer","model":"gpt-6","squadron":"night-shift","loadout":"reviewer-codex"},"ring":"waiting","squadron_id":"sq-0827e9d4","project":"Harbor","record":{"squadrons":1,"tasks_done":2,"tasks_failed":0,"checks_reported":2,"missions":["m-586ae1b1"],"evidence":["sq-0827e9d4"]}},
     {"id":"gemini-2","name":"Wren","picture":{"kind":"robot"},"tags":{"agent":"gemini","role":"researcher","model":"gemini-3-pro","squadron":"scout"},"ring":"failed","squadron_id":"sq-5c5c5c5c","project":"Lighthouse","record":{"squadrons":1,"tasks_done":0,"tasks_failed":2,"checks_reported":0}},
     {"id":"claude-1","name":"Ember","picture":{"kind":"robot"},"tags":{"agent":"claude","role":"super","model":"opus","squadron":"night-shift","loadout":"squad-leader"},"ring":"idle","squadron_id":"sq-0827e9d4","project":"Harbor","record":{"squadrons":9,"tasks_done":21,"tasks_failed":2,"checks_reported":14}},
     {"id":"codex-3","name":"Plover","picture":{"kind":"robot","seed":"plover-7"},"tags":{"agent":"codex","role":"tester","model":"gpt-6"},"ring":"idle","record":{"squadrons":0,"tasks_done":0,"tasks_failed":0,"checks_reported":0}}
    ]}
    """

    static func rows() -> [AgentProfileRow] {
        struct E: Decodable { var profiles: [AgentProfileRow] }
        return (try? JSONDecoder().decode(E.self, from: Data(fixtureJSON.utf8)))?.profiles ?? []
    }
}

extension Snapshot {
    static func renderAgentProfileSamples(into dir: String) {
        let prior = ThemeStore.verificationOverride
        defer { ThemeStore.verificationOverride = prior }
        let rows = AgentProfileSnapshotCatalog.rows()
        for dark in [true, false] {
            let theme = toolbarFixtureThemeForBar(dark: dark)
            ThemeStore.verificationOverride = theme
            withAppearancePref(dark: dark) {
                for width in [980, 520] {
                    let scheme = dark ? "midnight" : "light"
                    func frame<V: View>(_ v: V) -> some View {
                        v.padding(Space.lg)
                            .frame(maxHeight: .infinity, alignment: .top)
                            .themedSurface(.base, fallback: Color.clear)
                            .themedForeground()
                            .tint(Color(hex: theme.accent))
                            .preferredColorScheme(dark ? .dark : .light)
                    }
                    shot("profiles-avatars-\(scheme)-\(width)", into: dir,
                         size: CGSize(width: CGFloat(width), height: 420)) {
                        frame(AgentAvatarGallery())
                    }
                    let list = AgentProfilesModel(run: { _ in .init(ok: false, output: "", stderr: "fixture", exitCode: 1) })
                    list.preloadForSnapshot(rows: rows)
                    shot("profiles-list-\(scheme)-\(width)", into: dir,
                         size: CGSize(width: CGFloat(width), height: width == 980 ? 520 : 600)) {
                        frame(OverviewAppearanceBoundary(appearanceOverride: nil) { AgentProfilesCard(model: list) })
                    }
                    let page = AgentProfilesModel(run: { _ in .init(ok: false, output: "", stderr: "fixture", exitCode: 1) })
                    page.preloadForSnapshot(rows: rows, selectedID: "claude-4")
                    shot("profiles-page-\(scheme)-\(width)", into: dir,
                         size: CGSize(width: CGFloat(width), height: width == 980 ? 1000 : 1080)) {
                        frame(OverviewAppearanceBoundary(appearanceOverride: nil) { AgentProfilesCard(model: page) })
                    }
                }
            }
        }
    }
}

/// Faces for sixteen ids, the four rings, role badges and the squadron badge, at
/// the three sizes the app uses.
struct AgentAvatarGallery: View {
    private let seeds = (1...16).map { "agent-\($0)" }
    private let roles = ["builder", "reviewer", "super", "researcher", "tester", "planner", "reproducer", nil]

    var body: some View {
        VStack(alignment: .leading, spacing: Space.md) {
            Text("Faces from ids").font(.headline)
            LazyVGrid(columns: [GridItem(.adaptive(minimum: 64), spacing: Space.sm)], alignment: .leading, spacing: Space.sm) {
                ForEach(Array(seeds.enumerated()), id: \.offset) { i, seed in
                    AgentAvatarView(seed: seed, role: roles[i % roles.count],
                                    ring: AgentRing.allCases[i % 4], squadron: i % 3 == 0 ? "night-shift" : nil, size: 56)
                }
            }
            Text("Rings: working, waiting on you, failed, idle. Sizes: 36 and 20.").font(.caption).foregroundStyle(.secondary)
            HStack(spacing: Space.sm) {
                ForEach(AgentRing.allCases, id: \.self) { ring in
                    AgentAvatarView(seed: "claude-4", ring: ring, size: 36)
                }
                ForEach(AgentRing.allCases, id: \.self) { ring in
                    AgentAvatarView(seed: "codex-1", ring: ring, size: 20)
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}
