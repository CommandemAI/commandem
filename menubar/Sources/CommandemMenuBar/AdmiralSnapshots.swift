#if DEBUG
import SwiftUI

// Snapshot cases for the Admiral tab header and the Bridge tile (Mission
// m-92ecc379): light and dark, at 980 and 520 points. Fixture data only.
// COMMANDEM_SNAPSHOT_ONLY=admiral renders just these.

enum AdmiralSnapshotCatalog {
    /// Open squadrons for the Admiral strip snapshot (Mission m-d7edd14b).
    static var stripSquadrons: [SquadronJSON] {
        func make(_ id: String, _ title: String, _ specs: [(String, String, Bool)]) -> SquadronJSON? {
            let members = specs.map { BridgeFixtures.squadronMember(id: $0.0, task: "Fixture work", status: $0.1) }
            return BridgeFixtures.squadron(id: id, title: title, mission: nil, coordinator: specs[0].0,
                                           members: members, summary: #"{"members":\#(specs.count)}"#)
        }
        var out: [SquadronJSON] = []
        if var a = make("sq-5b7afddb", "Squadron filters and Admiral strip",
                        [("lane-1", "running", false), ("lane-2", "waiting_owner", true), ("lane-3", "blocked", true), ("lane-4", "done", false)]) {
            for i in a.members.indices { a.members[i].needs_owner = i == 1 || i == 2 }
            out.append(a)
        }
        if let b = make("sq-a6c541c1", "Beta docs sweep", [("docs-1", "running", false), ("docs-2", "running", false)]) { out.append(b) }
        return out
    }
    static let widths = [980, 520]
    /// Panel widths for the Guard row: the narrow panel, and one narrower to force "+N".
    static let guardRowWidths = [320, 190]
    /// Window widths for the three panel sizes.
    static let sizeWidths = [980, 1440]
    /// Scenes added for the side panel and badge.
    static let panelScenes = ["panel-over-bridge", "panel-over-chat", "panel-over-overview", "panel-pinned-over-overview"]
    static var names: [String] {
        var out: [String] = []
        for scheme in ["dark", "light"] {
            for w in widths { for scene in panelScenes { out.append("admiral-\(scene)-\(w)-\(scheme).png") } }
            for w in widths { out.append("admiral-steps-\(w)-\(scheme).png") }
            for size in AdmiralPanelSize.allCases {
                for side in AdmiralPanelSide.allCases {
                    for w in sizeWidths { out.append("admiral-size-\(size.rawValue)-\(side.rawValue)-\(w)-\(scheme).png") }
                }
            }
            for state in ["collapsed", "expanded"] { out.append("admiral-collapse-\(state)-\(scheme).png") }
            for state in ["collapsed", "steps-open", "escalations-open"] { out.append("admiral-collapse-pane400-\(state)-\(scheme).png") }
            for state in ["strip", "half", "composer", "relay"] { out.append("admiral-skin-\(state)-\(scheme).png") }
            out.append("admiral-alerts-\(scheme).png")
            out.append("admiral-alerts-five-\(scheme).png")
            out.append("admiral-alerts-expanded-\(scheme).png")
            out.append("admiral-alerts-hide-menu-\(scheme).png")
            out.append("admiral-hide-arrow-\(scheme).png")
            out.append("admiral-layout-menu-\(scheme).png")
            out.append("admiral-shortcut-settings-\(scheme).png")
            out.append("admiral-shortcut-menu-\(scheme).png")
            out.append("admiral-steps-settings-\(scheme).png")
            for (name, _) in launchGreetings { out.append("admiral-launch-\(name)-\(scheme).png") }
            out.append("admiral-no-project-\(scheme).png")
            for w in guardRowWidths { out.append("admiral-guard-row-\(w)-\(scheme).png") }
            out.append("admiral-header-compact-\(scheme).png")
            out.append("admiral-toolbar-badge-\(scheme).png")
            out.append("admiral-badge-sizes-\(scheme).png")
            out.append("admiral-profile-page-\(scheme).png")
            for w in widths {
                out.append("admiral-tab-header-\(w)-\(scheme).png")
                out.append("admiral-tile-\(w)-\(scheme).png")
            }
        }
        return out
    }

    static let launchGreetings: [(String, AdmiralLaunchReport)] = [
        ("online", .init(outcome: .online(restored: 6, expected: 6))),
        ("partial", .init(outcome: .online(restored: 5, expected: 6))),
        ("unavailable", .init(outcome: .unavailable(.signInRequired))),
    ]

    static let fixture = AdmiralStatus(
        state: .watching,
        generatedAt: BridgeFixtures.now, lastTick: BridgeFixtures.now.addingTimeInterval(-240), nextWake: nil,
        landedToday: 3,
        escalations: [
            AdmiralEscalation(id: "e1", trigger: "T3", level: 3, project: "Nimbus", subject: "Lane stalled",
                              evidence: "no heartbeat for 2h", since: "", sourceRef: "squadron:sq-1"),
            AdmiralEscalation(id: "e2", trigger: "T7", level: 1, project: "Commandem", subject: "Check never failed",
                              evidence: "gate passed on base", since: "", sourceRef: "mission:m-1")],
        sources: [])
}

extension Snapshot {
    static func renderAdmiralSamples(into dir: String) {
        let prior = ThemeStore.verificationOverride
        defer { ThemeStore.verificationOverride = prior }
        for dark in [true, false] {
            let theme = toolbarFixtureThemeForBar(dark: dark)
            ThemeStore.verificationOverride = theme
            let scheme = dark ? "dark" : "light"
            withAppearancePref(dark: dark) {
                renderAdmiralPanelScenes(dark: dark, theme: theme, into: dir)
                renderAdmiralSizeScenes(dark: dark, theme: theme, into: dir)
                renderAdmiralCollapseScenes(dark: dark, theme: theme, into: dir)
                renderAdmiralSkinScenes(dark: dark, theme: theme, into: dir)
                shot("admiral-shortcut-settings-\(scheme)", into: dir, size: CGSize(width: 410, height: 110)) {
                    AdmiralShortcutSettingsRow(settings: AdmiralShortcutSettings()).padding()
                }
                shot("admiral-shortcut-menu-\(scheme)", into: dir, size: CGSize(width: 260, height: 70)) {
                    AdmiralMenuItemLabel(unread: 3, shortcut: .optionSpace).padding()
                }
                shot("admiral-steps-settings-\(scheme)", into: dir, size: CGSize(width: 420, height: 110)) {
                    AdmiralStepsPageSizeSettingsRow().padding()
                }
                for (name, report) in AdmiralSnapshotCatalog.launchGreetings {
                    shot("admiral-launch-\(name)-\(scheme)", into: dir, size: CGSize(width: 400, height: 70)) {
                        HStack {
                            AdmiralLaunchBubble(report: report) {}
                            AdmiralBadgeView(size: 18)
                        }
                        .padding()
                        .preferredColorScheme(dark ? .dark : .light)
                    }
                }
                let alerts = [
                    AdmiralAlertRow(id: "account", title: "Account at its limit",
                                    detail: "The current account has no remaining capacity.", lane: "build-worker",
                                    project: "Commandem", since: BridgeFixtures.now,
                                    actions: [.init(destination: .accounts, label: "Open accounts", target: nil)]),
                    AdmiralAlertRow(id: "gate", title: "Push gate blocked",
                                    detail: "Release checks need attention.", lane: nil,
                                    project: "Nimbus", since: BridgeFixtures.now,
                                    actions: [.init(destination: .checks, label: "Open checks", target: "Nimbus")]),
                    AdmiralAlertRow(id: "policy", title: "Policy review pending",
                                    detail: nil, lane: "reviewer", project: "Commandem", since: nil,
                                    actions: [.init(destination: .policy, label: "Open policy", target: nil)]),
                    AdmiralAlertRow(id: "slot", title: "Build slot unavailable",
                                    detail: "Waiting for a cold build.", lane: nil, project: "Acme Web", since: nil, actions: []),
                    AdmiralAlertRow(id: "status", title: "Status refresh delayed",
                                    detail: nil, lane: nil, project: "Commandem", since: nil, actions: []),
                ]
                let alertScenes = [
                    ("admiral-alerts", Array(alerts.prefix(1)), false),
                    ("admiral-alerts-five", alerts, false),
                    ("admiral-alerts-expanded", alerts, true),
                ]
                let hiddenRows = [
                    AdmiralHiddenAlert(id: "slot", title: "Build slot unavailable", snoozed: true, until: BridgeFixtures.now),
                    AdmiralHiddenAlert(id: "status", title: "Status refresh delayed", snoozed: false, until: nil),
                ]
                let menuRow = AdmiralAlertRow(id: "wake", title: "Admiral wake frequency elevated",
                                              detail: "Lookout woke the Admiral 6 times in the last hour.", lane: nil,
                                              project: nil, since: BridgeFixtures.now, actions: [], muteTrigger: "T12")
                shot("admiral-alerts-hide-menu-\(scheme)", into: dir, size: CGSize(width: 420, height: 160)) {
                    VStack(spacing: 0) {
                        AdmiralAlertsSection(alerts: [menuRow], hidden: hiddenRows, startShowingHidden: true, onAction: { _ in })
                        Spacer(minLength: 0)
                    }
                    .themedSurface(.base, fallback: Color.clear).themedForeground()
                    .tint(Color(hex: theme.accent))
                    .preferredColorScheme(dark ? .dark : .light)
                }
                for (name, rows, expanded) in alertScenes {
                    shot("\(name)-\(scheme)", into: dir, size: CGSize(width: 420, height: expanded ? 225 : 100)) {
                        VStack(spacing: 0) {
                            AdmiralAlertsSection(alerts: rows, startExpanded: expanded, onAction: { _ in })
                            Spacer(minLength: 0)
                        }
                        .themedSurface(.base, fallback: Color.clear).themedForeground()
                        .tint(Color(hex: theme.accent))
                        .preferredColorScheme(dark ? .dark : .light)
                    }
                }
                for w in AdmiralSnapshotCatalog.widths {
                    let phases: [(String, AdmiralStatusStore.Phase)] = [
                        ("watching", .loaded(AdmiralSnapshotCatalog.fixture)),
                        ("unavailable", .unavailable("commandem: unknown command \"admiral\"")),
                    ]
                    shot("admiral-tab-header-\(w)-\(scheme)", into: dir, size: CGSize(width: CGFloat(w), height: 290)) {
                        VStack(spacing: 0) {
                            AdmiralTabHeader(store: AdmiralStatusStore.fixture(.loaded(AdmiralSnapshotCatalog.fixture)),
                                             deliverer: AdmiralWakeDeliverer.fixture(on: true, undelivered: nil),
                                             commandemPath: nil, deliver: { _ in })
                            Divider()
                            AdmiralTabHeader(store: AdmiralStatusStore.fixture(.loaded(AdmiralSnapshotCatalog.fixture)),
                                             deliverer: AdmiralWakeDeliverer.fixture(on: true, undelivered: nil),
                                             commandemPath: nil, deliver: { _ in },
                                             squadrons: AdmiralSnapshotCatalog.stripSquadrons)
                            Divider()
                            AdmiralTabHeader(store: AdmiralStatusStore.fixture(.unavailable("commandem: unknown command \"admiral\"")),
                                             deliverer: AdmiralWakeDeliverer.fixture(on: false, undelivered: nil),
                                             commandemPath: nil, deliver: { _ in })
                            Divider()
                            AdmiralTabHeader(store: AdmiralStatusStore.fixture(.loaded(AdmiralSnapshotCatalog.fixture)),
                                             deliverer: AdmiralWakeDeliverer.fixture(on: true, undelivered: .init(seq: 7, reason: "the Admiral chat is not running")),
                                             commandemPath: nil, deliver: { _ in })
                            Spacer(minLength: 0)
                        }
                        .themedSurface(.base, fallback: Color.clear).themedForeground()
                        .tint(Color(hex: theme.accent))
                        .preferredColorScheme(dark ? .dark : .light)
                    }
                    let now = BridgeFixtures.now
                    let offline = AdmiralStatus(state: .offline, generatedAt: nil, lastTick: nil, nextWake: nil,
                                                landedToday: 0, escalations: [], sources: [])
                    let paused = AdmiralStatus(state: .paused, generatedAt: now, lastTick: now.addingTimeInterval(-3600), nextWake: nil,
                                               landedToday: 1, escalations: [], sources: [])
                    let cases: [(String, AdmiralStatusStore.Phase)] = [
                        ("a", .loaded(AdmiralSnapshotCatalog.fixture)), ("b", phases[1].1),
                        ("c", .loaded(offline)), ("d", .loaded(paused))]
                    shot("admiral-tile-\(w)-\(scheme)", into: dir, size: CGSize(width: CGFloat(w), height: w > 600 ? 260 : 520)) {
                        // The moved view itself (BridgeAdmiralTile), one per phase, each on a frozen store.
                        LazyVGrid(columns: [GridItem(.adaptive(minimum: DashTileGrid<EmptyView>.minimumTileWidth), spacing: Space.sm)],
                                  alignment: .leading, spacing: Space.sm) {
                            ForEach(cases, id: \.0) { c in
                                BridgeAdmiralTile(now: now, store: AdmiralStatusStore.fixture(c.1))
                            }
                        }
                        .padding(Space.md)
                        .frame(maxHeight: .infinity, alignment: .top)
                        .themedSurface(.base, fallback: Color.clear).themedForeground()
                        .tint(Color(hex: theme.accent))
                        .preferredColorScheme(dark ? .dark : .light)
                    }
                }
            }
        }
    }
}

extension AdmiralStatusStore {
    /// Snapshot seam: a store frozen in a given phase.
    static func fixture(_ phase: Phase) -> AdmiralStatusStore {
        let s = AdmiralStatusStore(runner: { _ in CommandemExec.Result(ok: false, output: "", stderr: "fixture", exitCode: 1) })
        s.setPhaseForPreview(phase)
        return s
    }
}

extension AdmiralWakeDeliverer {
    /// Snapshot seam: a deliverer frozen with a switch position and an optional undelivered wake.
    static func fixture(on: Bool, undelivered: Undelivered?) -> AdmiralWakeDeliverer {
        let d = AdmiralWakeDeliverer()
        d.setStateForPreview(on: on, undelivered: undelivered)
        return d
    }
}

extension Snapshot {
    private static func fixtureTiles() -> [OverviewTile] {
        let admiral = AdmiralTile.make(phase: .loaded(AdmiralSnapshotCatalog.fixture), now: BridgeFixtures.now)
        return [
            OverviewTile(id: "t1", label: "Running", value: "3", detail: "lanes working", systemImage: "play.circle"),
            OverviewTile(id: "t2", label: "Needs you", value: "2", detail: "approvals", systemImage: "hand.raised", tone: .needsYou),
            OverviewTile(id: "t3", label: "Checks", value: "12 passing", detail: nil, systemImage: "checkmark.seal"),
            admiral,
        ]
    }

    private static func panelSurface(pinned: Bool, width: CGFloat, steps: AdmiralStepsStore? = nil,
                                     size: AdmiralPanelSize = .strip, side: AdmiralPanelSide = .right,
                                     containerWidth: Double = 1000,
                                     startExpanded: Bool = false, startEscalationsExpanded: Bool = false,
                                     deliverer: AdmiralWakeDeliverer? = nil, showProblems: Bool = false) -> some View {
        let reply = Text("Two lanes are stalled in Nimbus. I would restart the first and ask you about the second.")
            .font(.callout).padding(Space.md).frame(maxWidth: .infinity, alignment: .leading)
        return AdmiralPanelSurface(
            store: AdmiralStatusStore.fixture(.loaded(AdmiralSnapshotCatalog.fixture)),
            deliverer: deliverer ?? AdmiralWakeDeliverer.fixture(on: true, undelivered: nil), steps: steps ?? AdmiralStepsStore(),
            startExpanded: startExpanded, startEscalationsExpanded: startEscalationsExpanded,
            startShowingProblems: showProblems,
            size: size, side: side, containerWidth: containerWidth,
            commandemPath: nil, deliver: { _ in }, isPinned: pinned, setPinned: { _ in }, close: {}) {
            VStack(alignment: .leading, spacing: Space.xs) {
                HStack(spacing: 6) {
                    AdmiralBadgeView(size: 16)
                    Text("Admiral").font(.system(size: 11, weight: .semibold))
                }.padding(.horizontal, Space.md).padding(.top, Space.sm)
                reply
                Spacer(minLength: 0)
            }
        }
        .frame(width: size == .wide ? nil : width)
        .frame(maxWidth: size == .wide ? .infinity : nil)
        .background(.regularMaterial)
        .overlay(alignment: side.innerAlignment) { AdmiralEdgeLine() }
        .shadow(color: .black.opacity(0.18), radius: 8, x: side.shadowX)
    }

    /// The Admiral skin (Mission m-dba62cfd): the panel at strip and half width with the status strip's
    /// amber badge open, the composer's Admiral chip and placeholder, and a relayed owner step.
    static func renderAdmiralSkinScenes(dark: Bool, theme: LoadedTheme, into dir: String) {
        let scheme = dark ? "dark" : "light"
        let steps = AdmiralStepsStore()
        steps.setQueueForPreview(AdmiralStepsSnapshotFixture.queue)
        let problem = AdmiralWakeDeliverer.fixture(on: false, undelivered: .init(seq: 7, reason: "the Admiral chat is not running"))
        func frame<V: View>(_ name: String, size: CGSize, @ViewBuilder _ content: () -> V) {
            let body = content()
            shot("admiral-skin-\(name)-\(scheme)", into: dir, size: size) {
                body
                    .themedSurface(.base, fallback: Color.clear).themedForeground()
                    .tint(Color(hex: theme.accent))
                    .preferredColorScheme(dark ? .dark : .light)
            }
        }
        frame("strip", size: CGSize(width: 420, height: 520)) {
            panelSurface(pinned: false, width: 400, steps: steps, size: .strip, deliverer: problem, showProblems: true)
        }
        frame("half", size: CGSize(width: 980, height: 520)) {
            Color.clear.overlay(alignment: .trailing) {
                panelSurface(pinned: false, width: 400, steps: steps, size: .half, containerWidth: 980,
                             deliverer: problem, showProblems: true)
            }
        }
        frame("composer", size: CGSize(width: 420, height: 90)) {
            VStack(alignment: .leading, spacing: Space.sm) {
                AdmiralComposerIdentity(isAdmiral: true) { Text("\(ChatAgentPrefs.label("claude")) Opus 5").font(.caption).composerChip() }
                Text(AdmiralTab.fleetPlaceholder).foregroundStyle(.secondary)
            }.padding(Space.md).frame(maxWidth: .infinity, alignment: .leading)
        }
        // The composer header's Admiral identity at the three pane widths that
        // exercise both label tiers (the chip goes narrow below 560 pt): the
        // badge, then the real agent and model pill. No toggle hides the model.
        for width in [320, 400, 520] {
            frame("header-\(width)", size: CGSize(width: CGFloat(width), height: 56)) {
                HStack(spacing: 8) {
                    AdmiralComposerIdentity(isAdmiral: true) {
                        ComposerProviderPill(agent: .constant("claude"), model: .constant("claude-opus-4-5"),
                                             compact: ComposerStripMetrics.isCompact(width: CGFloat(width)),
                                             effort: .constant("high"))
                    }
                    Spacer(minLength: 0)
                }.padding(Space.md).frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        frame("steps-reasons", size: CGSize(width: 420, height: 170)) {
            Text(AdmiralStepsText.document(AdmiralStepsSnapshotFixture.reasonsQueue))
                .padding(Space.md).frame(maxWidth: .infinity, alignment: .leading)
        }
        renderAdmiralRelayScene(dark: dark, into: dir)
    }

    /// One scene per panel size and dock side over a stand-in sidebar and work area (the sidebar is
    /// never covered, even by the whole-area size on the left).
    static func renderAdmiralSizeScenes(dark: Bool, theme: LoadedTheme, into dir: String) {
        let scheme = dark ? "dark" : "light"
        let steps = AdmiralStepsStore()
        steps.setQueueForPreview(AdmiralStepsSnapshotFixture.queue)
        let sidebarW: CGFloat = 180
        for size in AdmiralPanelSize.allCases {
            for side in AdmiralPanelSide.allCases {
                for w in AdmiralSnapshotCatalog.sizeWidths {
                    let container = Double(w) - Double(sidebarW)
                    let layout = AdmiralPanelLayout.make(size: size, paneWidth: 400, containerWidth: container)
                    let panelW = CGFloat(layout.width ?? container)
                    shot("admiral-size-\(size.rawValue)-\(side.rawValue)-\(w)-\(scheme)", into: dir,
                         size: CGSize(width: CGFloat(w), height: 620)) {
                        HStack(spacing: 0) {
                            VStack(alignment: .leading, spacing: Space.sm) {
                                Text("Sidebar").font(.headline)
                                Text("soak-alpha").font(.callout); Text("soak-beta").font(.callout)
                                Spacer(minLength: 0)
                            }
                            .padding(Space.md).frame(width: sidebarW).frame(maxHeight: .infinity, alignment: .topLeading)
                            .background(Color.secondary.opacity(0.12))
                            VStack(alignment: .leading, spacing: Space.sm) {
                                CommandemWordmark().font(.title2.bold())
                                Text("Work area behind the panel").font(.body).foregroundStyle(.secondary)
                            }
                            .padding(Space.md)
                            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                            .overlay(alignment: side.alignment) {
                                panelSurface(pinned: false, width: panelW, steps: steps, size: size, side: side, containerWidth: container)
                            }
                        }
                        .themedSurface(.base, fallback: Color.clear).themedForeground()
                        .tint(Color(hex: theme.accent))
                        .preferredColorScheme(dark ? .dark : .light)
                    }
                }
            }
        }
    }

    static func renderAdmiralPanelScenes(dark: Bool, theme: LoadedTheme, into dir: String) {
        let scheme = dark ? "dark" : "light"
        // No project can host the Admiral chat: the drawer says so instead of "Starting" forever.
        shot("admiral-no-project-\(scheme)", into: dir, size: CGSize(width: 400, height: 420)) {
            AdmiralPanelSurface(
                store: AdmiralStatusStore.fixture(.loaded(AdmiralSnapshotCatalog.fixture)),
                deliverer: AdmiralWakeDeliverer.fixture(on: true, undelivered: nil), steps: AdmiralStepsStore(),
                commandemPath: nil, deliver: { _ in }, isPinned: false, setPinned: { _ in }, close: {}) {
                Text(AdmiralChatPlaceholder.text(projectCount: 0)).foregroundStyle(.secondary)
                    .multilineTextAlignment(.center).padding(Space.md)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
            .frame(width: 400)
            .background(.regularMaterial)
            .themedSurface(.base, fallback: Color.clear).themedForeground()
            .tint(Color(hex: theme.accent))
            .preferredColorScheme(dark ? .dark : .light)
        }
        // The Admiral's Guard row under the status line (owner 2026-12-10): the narrow panel, and
        // one narrower still so the row drops chips behind "+N".
        for w in AdmiralSnapshotCatalog.guardRowWidths {
            shot("admiral-guard-row-\(w)-\(scheme)", into: dir, size: CGSize(width: CGFloat(w), height: 150)) {
                VStack(spacing: 0) {
                    AdmiralTabHeader(store: AdmiralStatusStore.fixture(.loaded(AdmiralSnapshotCatalog.fixture)),
                                     deliverer: AdmiralWakeDeliverer.fixture(on: true, undelivered: nil),
                                     commandemPath: nil, deliver: { _ in }, compact: true, steps: AdmiralStepsStore(),
                                     squadrons: [BridgeStaffSnapshotCatalog.fixtureSquadron])
                    Spacer(minLength: 0)
                }
                .themedSurface(.base, fallback: Color.clear).themedForeground()
                .tint(Color(hex: theme.accent))
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
        // The compact header: one status line with the Guard folded in, squadrons as one summary row.
        shot("admiral-header-compact-\(scheme)", into: dir, size: CGSize(width: 400, height: 110)) {
            VStack(spacing: 0) {
                AdmiralTabHeader(store: AdmiralStatusStore.fixture(.loaded(AdmiralSnapshotCatalog.fixture)),
                                 deliverer: AdmiralWakeDeliverer.fixture(on: true, undelivered: nil),
                                 commandemPath: nil, deliver: { _ in }, compact: true, steps: AdmiralStepsStore(),
                                 squadrons: [BridgeStaffSnapshotCatalog.fixtureSquadron])
                Spacer(minLength: 0)
            }
            .themedSurface(.base, fallback: Color.clear).themedForeground()
            .tint(Color(hex: theme.accent))
            .preferredColorScheme(dark ? .dark : .light)
        }
        // Pop out (Mission m-f94b0e58): the Admiral in its own window, and the docked spot's placeholder.
        shot("admiral-popped-out-\(scheme)", into: dir, size: CGSize(width: 520, height: 520)) {
            PopOutThemed(content: AdmiralPanelSurface(
                store: AdmiralStatusStore.fixture(.loaded(AdmiralSnapshotCatalog.fixture)),
                deliverer: AdmiralWakeDeliverer.fixture(on: true, undelivered: nil), steps: AdmiralStepsStore(),
                size: .half, commandemPath: nil, deliver: { _ in }, isPinned: false, setPinned: { _ in }, close: {},
                dockBack: {}) {
                Text(AdmiralChatPlaceholder.text(projectCount: 0)).foregroundStyle(.secondary)
                    .multilineTextAlignment(.center).padding(Space.md)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            })
            .background(.regularMaterial)
            .themedSurface(.base, fallback: Color.clear)
            .tint(Color(hex: theme.accent))
            .preferredColorScheme(dark ? .dark : .light)
        }
        shot("admiral-popped-out-placeholder-\(scheme)", into: dir, size: CGSize(width: 400, height: 260)) {
            PopOutPlaceholder(kind: .admiral, dockBack: {})
                .background(.regularMaterial)
                .themedSurface(.base, fallback: Color.clear).themedForeground()
                .tint(Color(hex: theme.accent))
                .preferredColorScheme(dark ? .dark : .light)
        }
        for w in AdmiralSnapshotCatalog.widths {
            let panelW: CGFloat = w > 600 ? 400 : 320
            func scene<B: View>(_ name: String, pinned: Bool = false, @ViewBuilder base: () -> B) {
                let backdrop = base()
                shot("admiral-\(name)-\(w)-\(scheme)", into: dir, size: CGSize(width: CGFloat(w), height: 520)) {
                    backdrop
                        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                        .overlay(alignment: .trailing) { panelSurface(pinned: pinned, width: panelW) }
                        .themedSurface(.base, fallback: Color.clear).themedForeground()
                        .tint(Color(hex: theme.accent))
                        .preferredColorScheme(dark ? .dark : .light)
                }
            }
            let grid = { DashTileGrid(tiles: fixtureTiles()) { tile in
                DashTile(tile: tile, role: .display) {
                    if tile.id == AdmiralTile.id { AdmiralTileLines(lines: ["3 landed today"]) }
                }
            }.padding(Space.md) }
            scene("panel-over-bridge") { grid() }
            scene("panel-over-overview") { VStack(alignment: .leading) { Text("Overview").font(.title3.bold()); grid() }.padding(Space.md) }
            scene("panel-pinned-over-overview", pinned: true) { VStack(alignment: .leading) { Text("Overview").font(.title3.bold()); grid() }.padding(Space.md) }
            scene("panel-over-chat") {
                VStack(alignment: .leading, spacing: Space.sm) {
                    CommandemWordmark().font(.title2.bold())
                    Text("You").font(.caption.bold()).foregroundStyle(.secondary)
                    Text("Land the toolbar change and tell me what is left.").font(.body)
                    Text("Assistant").font(.caption.bold()).foregroundStyle(.secondary)
                    Text("Merged to main. The snapshot cohort is still running.").font(.body)
                }.padding(Space.md)
            }
        }
        for w in AdmiralSnapshotCatalog.widths {
            let panelW: CGFloat = w > 600 ? 400 : 320
            let steps = AdmiralStepsStore()
            steps.setQueueForPreview(AdmiralStepsSnapshotFixture.queue)
            shot("admiral-steps-\(w)-\(scheme)", into: dir, size: CGSize(width: CGFloat(w), height: 560)) {
                Color.clear
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                    .overlay(alignment: .trailing) { panelSurface(pinned: false, width: panelW, steps: steps) }
                    .themedSurface(.base, fallback: Color.clear).themedForeground()
                    .tint(Color(hex: theme.accent))
                    .preferredColorScheme(dark ? .dark : .light)
            }
        }
        shot("admiral-toolbar-badge-\(scheme)", into: dir, size: CGSize(width: 360, height: 44)) {
            HStack(spacing: 14) {
                AdmiralToolbarButton(store: AdmiralStatusStore.fixture(.loaded(AdmiralSnapshotCatalog.fixture)),
                                     panel: AdmiralPanelState(defaults: ScratchDefaults(suiteName: "admiral-snap")!))
                Image(systemName: "bell")
                Image(systemName: "ellipsis.circle")
            }
            .font(.body).foregroundStyle(.secondary).padding(Space.md)
            .themedSurface(.base, fallback: Color.clear)
            .preferredColorScheme(dark ? .dark : .light)
        }
        shot("admiral-size-controls-\(scheme)", into: dir, size: CGSize(width: 220, height: 80)) {
            VStack(spacing: Space.sm) {
                AdmiralSizeControl(size: .strip, setSize: { _ in }, side: .right)
                AdmiralSizeControl(size: .half, setSize: { _ in }, side: .left)
            }
            .padding(Space.md)
            .themedSurface(.base, fallback: Color.clear).themedForeground()
            .tint(Color(hex: theme.accent))
            .preferredColorScheme(dark ? .dark : .light)
        }
        // The single layout menu: its button (current size glyph) beside the rows it lists.
        shot("admiral-layout-menu-\(scheme)", into: dir, size: CGSize(width: 260, height: 190)) {
            HStack(alignment: .top, spacing: Space.md) {
                AdmiralSizeControl(size: .half, setSize: { _ in }, side: .left)
                VStack(alignment: .leading, spacing: 4) {
                    Text("Size").font(.caption).foregroundStyle(.secondary)
                    ForEach(AdmiralPanelSize.allCases, id: \.self) { menuCheck($0.title, selected: $0 == .half) }
                    Divider()
                    Text("Dock side").font(.caption).foregroundStyle(.secondary)
                    ForEach(AdmiralPanelSide.allCases, id: \.self) { menuCheck($0.shortTitle, selected: $0 == .left) }
                }
            }
            .padding(Space.md)
            .themedSurface(.base, fallback: Color.clear).themedForeground()
            .tint(Color(hex: theme.accent))
            .preferredColorScheme(dark ? .dark : .light)
        }
        shot("admiral-hide-arrow-\(scheme)", into: dir, size: CGSize(width: 160, height: 50)) {
            HStack(spacing: Space.md) {
                ForEach(AdmiralPanelSide.allCases, id: \.self) { side in
                    Image(systemName: side.hideSystemImage)
                        .accessibilityLabel(AdmiralHotkeyHelp.close)
                }
            }
            .foregroundStyle(.secondary)
            .padding(Space.md)
            .themedSurface(.base, fallback: Color.clear)
            .preferredColorScheme(dark ? .dark : .light)
        }
        shot("admiral-badge-sizes-\(scheme)", into: dir, size: CGSize(width: 260, height: 90)) {
            HStack(alignment: .bottom, spacing: Space.md) {
                ForEach([16, 18, 20, 28, 36, 72], id: \.self) { AdmiralBadgeView(size: CGFloat($0)) }
            }
            .padding(Space.md)
            .themedSurface(.base, fallback: Color.clear)
            .preferredColorScheme(dark ? .dark : .light)
        }
        shot("admiral-profile-page-\(scheme)", into: dir, size: CGSize(width: 520, height: 420)) {
            let model = AgentProfilesModel(run: { _ in CommandemExec.Result(ok: false, output: "", stderr: "", exitCode: 1) })
            AgentProfilePage(model: model, row: AdmiralProfile.row)
                .padding(Space.md)
                .themedSurface(.base, fallback: Color.clear).themedForeground()
                .preferredColorScheme(dark ? .dark : .light)
        }
    }
}

extension Snapshot {
    /// COMMANDEM_SNAPSHOT_ONLY=admiral-collapse: just the collapse scenes, both themes.
    static func renderAdmiralCollapseSamples(into dir: String) {
        let prior = ThemeStore.verificationOverride
        defer { ThemeStore.verificationOverride = prior }
        for dark in [true, false] {
            let theme = toolbarFixtureThemeForBar(dark: dark)
            ThemeStore.verificationOverride = theme
            withAppearancePref(dark: dark) {
                renderAdmiralCollapseScenes(dark: dark, theme: theme, into: dir)
                renderAdmiralPaneWidthScenes(dark: dark, theme: theme, into: dir)
            }
        }
    }

    /// The owner's size: the PANE is about 400pt wide. Collapsed, steps open and escalations open, in a window as tall as the owner's (680pt), so the chat's remaining room is visible.
    static func renderAdmiralPaneWidthScenes(dark: Bool, theme: LoadedTheme, into dir: String) {
        let scheme = dark ? "dark" : "light"
        let steps = AdmiralStepsStore()
        steps.setQueueForPreview(AdmiralStepsSnapshotFixture.manyQueue)
        let states: [(String, Bool, Bool)] = [("collapsed", false, false), ("steps-open", true, false), ("escalations-open", false, true)]
        for (state, s, e) in states {
            shot("admiral-collapse-pane400-\(state)-\(scheme)", into: dir, size: CGSize(width: 400, height: 680)) {
                panelSurface(pinned: false, width: 400, steps: steps, startExpanded: s, startEscalationsExpanded: e)
                    .themedSurface(.base, fallback: Color.clear).themedForeground()
                    .tint(Color(hex: theme.accent))
                    .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }

    /// The owner's case: 26 steps waiting plus escalations at pane width, collapsed (the default) and expanded.
    static func renderAdmiralCollapseScenes(dark: Bool, theme: LoadedTheme, into dir: String) {
        let scheme = dark ? "dark" : "light"
        let steps = AdmiralStepsStore()
        steps.setQueueForPreview(AdmiralStepsSnapshotFixture.manyQueue)
        for (state, expanded) in [("collapsed", false), ("expanded", true)] {
            shot("admiral-collapse-\(state)-\(scheme)", into: dir, size: CGSize(width: 520, height: 700)) {
                Color.clear
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                    .overlay(alignment: .trailing) {
                        panelSurface(pinned: false, width: 400, steps: steps, startExpanded: expanded)
                    }
                    .themedSurface(.base, fallback: Color.clear).themedForeground()
                    .tint(Color(hex: theme.accent))
                    .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }
}

enum AdmiralStepsSnapshotFixture {
    /// 26 waiting steps, 6 answered task steps awaiting one tap (the 2026-11-27 owner screenshot).
    static let manyQueue: AdmiralStepQueue = {
        let projects = ["Commandem", "Nimbus", "Orbit SDK", "Atlas Docs", "Acme Web"]
        let rows = (1...26).map { n -> AdmiralStepRow in
            let confirm = n <= 6
            return AdmiralStepRow(
                id: "\(projects[n % 5]):m-\(n):t-\(n)", project: projects[n % 5], taskID: "t-\(n)",
                title: confirm ? "Sign in to service \(n)" : "Decide item \(n)",
                kind: confirm ? "task" : "decision", status: confirm ? "answered" : (n == 7 ? "asked" : "pending"),
                age: "\(n)h", options: [], message: "")
        }
        return AdmiralStepQueue(count: 26, awaiting: 1, nextID: "", rows: rows)
    }()

    /// A stale step and a held-back empty step, each showing Go's reason on its row.
    static let reasonsQueue = AdmiralStepQueue(count: 2, awaiting: 0, nextID: "", rows: [
        AdmiralStepRow(id: "Nimbus:m-4:t-4", project: "Nimbus", taskID: "t-4", title: "Rotate the staging key",
                       kind: "task", status: "pending", age: "20d", options: [], message: "",
                       stale: "stale, not auto-asked: filed 20 days ago (older than 14 days)"),
        AdmiralStepRow(id: "Orbit SDK:m-5:t-5", project: "Orbit SDK", taskID: "t-5", title: "Pick a baseline",
                       kind: "decision", status: "pending", age: "1d", options: [], message: "",
                       incomplete: "no options and no note; held back from the owner and returned to the lane that raised it (returned 2 of 2 times)")])

    /// One step asked and waiting, one answered task step to confirm, one queued.
    static let queue = AdmiralStepQueue(count: 3, awaiting: 1, nextID: "", rows: [
        AdmiralStepRow(id: "Nimbus:m-1:t-1", project: "Nimbus", taskID: "t-1", title: "Pick the storage backend",
                       kind: "decision", status: "asked", age: "3h", options: ["Postgres", "SQLite"], message: ""),
        AdmiralStepRow(id: "Commandem:m-2:t-2", project: "Commandem", taskID: "t-2", title: "Sign in to the developer console",
                       kind: "task", status: "answered", age: "1d", options: [], message: ""),
        AdmiralStepRow(id: "Orbit SDK:m-3:t-3", project: "Orbit SDK", taskID: "t-3", title: "Approve the dataset license",
                       kind: "decision", status: "pending", age: "2d", options: [], message: "")])
}
#endif
