import SwiftUI

// Snapshot cases for agent profiles: the avatar set (faces, role badges, rings,
// squadron badge, three sizes), the Profiles list and one profile page, in
// Midnight and Paper at 980 and 520 wide.
enum AgentProfileSnapshotCatalog {
    static let names: [String] = ["profiles-avatars", "profiles-list", "profiles-page", "profiles-tabs", "profiles-bridge-lanes"].flatMap { kind in
        ["midnight", "light"].flatMap { scheme in ["980", "520"].map { "\(kind)-\(scheme)-\($0).png" } }
    } + ["none", "ready", "running", "preview"].flatMap { state in
        ["midnight", "light"].map { "profiles-generate-\(state)-\($0)-440.png" }
    }

    static let readyProvider: AgentImageProviderSetting = {
        let json = """
        {"provider":"gemini","model":"","credential_ref":"GEMINI_API_KEY","command":"","ready":true,
         "plan":{"provider":"gemini","model":"imagen-4.0-fast-generate-001","size":"1024x1024","estimated_cost_usd":0.02,"price_source":"fixture"}}
        """
        return try! JSONDecoder().decode(AgentImageProviderSetting.self, from: Data(json.utf8))
    }()

    /// A drawn stand-in for a generated picture (no file, no provider).
    static func previewFixture() -> NSImage {
        let img = NSImage(size: NSSize(width: 320, height: 320))
        img.lockFocus()
        NSColor(calibratedRed: 0.16, green: 0.24, blue: 0.42, alpha: 1).setFill()
        NSRect(x: 0, y: 0, width: 320, height: 320).fill()
        NSColor(calibratedRed: 0.95, green: 0.78, blue: 0.32, alpha: 1).setFill()
        NSBezierPath(ovalIn: NSRect(x: 80, y: 80, width: 160, height: 160)).fill()
        img.unlockFocus()
        return img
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

    /// Profiles for the surfaces that match by their own facts: squadron
    /// members claude-1 and claude-2, the chat lane at address codex@b1 and the
    /// chat tabs (Commandem, tab keys 0 and 2).
    static let surfaceJSON = """
    {"profiles":[
     {"id":"claude-1","name":"Ember","picture":{"kind":"robot"},"tags":{"agent":"claude","role":"super","model":"opus","squadron":"night-shift"},"ring":"busy","project":"Commandem","record":{"squadrons":9,"tasks_done":21,"tasks_failed":2,"checks_reported":14},"kind":"squadron_member"},
     {"id":"claude-2","name":"Skipper","picture":{"kind":"robot"},"tags":{"agent":"claude","role":"builder","model":"sonnet","squadron":"night-shift"},"ring":"waiting","project":"Commandem","record":{"squadrons":3,"tasks_done":7,"tasks_failed":1,"checks_reported":5},"kind":"squadron_member"},
     {"id":"chat:3a9f0c11d2e4","name":"Kestrel","picture":{"kind":"robot"},"tags":{"agent":"codex"},"ring":"busy","project":"Commandem","record":{"squadrons":0,"tasks_done":0,"tasks_failed":0,"checks_reported":0},"kind":"chat_lane","preference_key":"Commandem","address":"codex@b1"},
     {"id":"chat:51c7aa09be30","name":"Wren","picture":{"kind":"robot"},"tags":{"agent":"claude","account":"work"},"ring":"waiting","project":"Commandem","record":{"squadrons":0,"tasks_done":0,"tasks_failed":0,"checks_reported":0},"kind":"chat_lane","preference_key":"Commandem\\u0001tab:2"}
    ]}
    """

    static func surfaceRows() -> [AgentProfileRow] {
        struct E: Decodable { var profiles: [AgentProfileRow] }
        return (try? JSONDecoder().decode(E.self, from: Data(surfaceJSON.utf8)))?.profiles ?? []
    }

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
                    let surfaces = AgentNameIndex(rows: AgentProfileSnapshotCatalog.surfaceRows())
                    let tabItems = ChatTabStrip.items(
                        ids: [0, 2, 3], agent: { $0 == 0 ? "codex" : "claude" }, busy: { $0 == 0 },
                        label: { id, _ in ChatAgentPrefs.label(id == 0 ? "codex" : "claude") },
                        profile: { id in
                            surfaces.tab(project: "Commandem", preferenceKey: id == 0 ? "Commandem" : "Commandem\u{1}tab:\(id)")
                                .map(ChatTabStrip.Item.Profile.init(row:))
                        })
                    shot("profiles-tabs-\(scheme)-\(width)", into: dir, size: CGSize(width: CGFloat(width), height: 56)) {
                        frame(ChatTabStrip(items: tabItems, selected: 2, onSelect: { _ in }, onClose: { _ in }, onAdd: {}))
                    }
                    shot("profiles-bridge-lanes-\(scheme)-\(width)", into: dir,
                         size: CGSize(width: CGFloat(width), height: width == 980 ? 760 : 900)) {
                        frame(OverviewAppearanceBoundary(appearanceOverride: nil) { AgentProfileBridgeLanesSample(names: surfaces) })
                    }
                    if width == 980 {
                        let prior = AgentPictureGeneratorModel(agentID: "claude-4", previous: .init(kind: "robot"),
                                                               run: { _ in .init(ok: false, output: "", stderr: "fixture", exitCode: 1) })
                        let states: [(String, AgentPicturePhase, String, NSImage?)] = [
                            ("none", .noProvider("no image provider is set; choose gemini, openai or local in the image provider setting (commandem profile image-provider)"), "", nil),
                            ("ready", .ready(AgentProfileSnapshotCatalog.readyProvider.summaryLine ?? ""), "A friendly lighthouse keeper robot, flat colors", nil),
                            ("running", .running, "A friendly lighthouse keeper robot, flat colors", nil),
                            ("preview", .preview, "A friendly lighthouse keeper robot, flat colors", AgentProfileSnapshotCatalog.previewFixture()),
                        ]
                        for (name, phase, text, img) in states {
                            prior.preloadForSnapshot(phase: phase, prompt: text, image: img)
                            shot("profiles-generate-\(name)-\(scheme)-440", into: dir, size: CGSize(width: 440, height: 330)) {
                                AgentPictureSheet(model: prior, agentName: "Skipper", onClose: { _ in })
                                    .frame(maxHeight: .infinity, alignment: .top)
                                    .themedSurface(.base, fallback: Color.clear)
                                    .themedForeground()
                                    .tint(Color(hex: theme.accent))
                                    .preferredColorScheme(dark ? .dark : .light)
                            }
                        }
                    }
                    let list = AgentProfilesModel(run: { _ in .init(ok: false, output: "", stderr: "fixture", exitCode: 1) })
                    list.preloadForSnapshot(rows: rows)
                    list.preloadImageProviderForSnapshot(AgentProfileSnapshotCatalog.readyProvider)
                    shot("profiles-list-\(scheme)-\(width)", into: dir,
                         size: CGSize(width: CGFloat(width), height: width == 980 ? 520 : 600)) {
                        frame(OverviewAppearanceBoundary(appearanceOverride: nil) { AgentProfilesCard(model: list) })
                    }
                    let page = AgentProfilesModel(run: { _ in .init(ok: false, output: "", stderr: "fixture", exitCode: 1) })
                    page.preloadForSnapshot(rows: rows, selectedID: "claude-4")
                    page.preloadImageProviderForSnapshot(AgentProfileSnapshotCatalog.readyProvider)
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

/// The Bridge lanes section and a squadron card with profile names in the text.
struct AgentProfileBridgeLanesSample: View {
    let names: AgentNameIndex

    var body: some View {
        let now = BridgeFixtures.now
        let view: BridgeFleetViewJSON? = { if case .ok(let v) = BridgeFixtures.commandBusy { return v }; return nil }()
        let lanes = view.map { BridgeCommand.build($0, scope: .all, now: now, names: names).lanes.prefix(3) } ?? []
        let members = [BridgeFixtures.squadronMember(id: "claude-1", role: "super", model: "opus", task: "Coordinate the lanes"),
                       BridgeFixtures.squadronMember(id: "claude-2", task: "Review the pickup rule", status: "waiting_owner")]
        let squadron = BridgeFixtures.squadron(id: "sq-0827e9d4", title: "Night shift", members: members,
                                               summary: "{\"members\":2,\"live\":2,\"running\":1,\"waiting_owner\":1}")
            .map { BridgePlan.squadronPlan($0, runs: [], stopWithoutAsking: false, names: names) }
        VStack(alignment: .leading, spacing: Space.md) {
            Text("Lanes").font(.headline)
            ForEach(Array(lanes)) { row in BridgeLaneCard(row: row, now: now, avatar: nil, openPlan: {}) }
            Text("Squadron").font(.headline)
            if let squadron { BridgeSquadronCard(squadron: squadron, now: now, expanded: true, toggle: {}) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}
