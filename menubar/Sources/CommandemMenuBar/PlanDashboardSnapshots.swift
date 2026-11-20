#if DEBUG
import AppKit
import Darwin
import SwiftUI

/// Data-only inventory, so SnapshotTests can list the files without the builder.
enum PlanDashboardSnapshotCatalog {
    static let fixtures = ["empty", "busy", "crowded", "ungraded"]
    static var names: [String] {
        fixtures.flatMap { f in ["fleet", "project"].flatMap { scope in ["midnight", "light"].map {
            "plan-dash-\(f)-\(scope)-\($0).png"
        } } } + ["plan-dash-busy-project-midnight-520.png"]
    }
}

/// Synthetic board cards for the Plan dashboard strip. No CLI, no real data.
@MainActor
enum PlanDashboardFixture {
    static let project = "Harbor"

    static func card(_ n: Int, project: String = project, status: String, step: String?,
                     trust: String = "ungated", state: String? = "claimed", gate: String? = nil,
                     title: String? = nil, tasks: (Int, Int)? = nil, due: String? = nil) -> CommandemRoadmapBoard.Mission {
        let id = String(format: "m-%08x", n)
        var c = CommandemRoadmapBoard.Mission(
            project: project, workingDir: "/tmp/" + project, missionID: id, index: n,
            title: title ?? "Fixture Mission \(n)", status: status, note: nil, issue: nil,
            tasksDone: tasks?.0, tasksTotal: tasks?.1, due: due)
        c.gateReadiness = gate ?? "missing"
        if let step {
            let index = MissionStepVocab.allCases.firstIndex { $0.rawValue == step } ?? 0
            let label: String
            let known: String
            switch state {
            case "verified": label = "Verified"; known = "check board-step-sort failed on the base and passed on the work"
            case "claimed": label = "Claimed"; known = "commit \(String(format: "%07x", n * 7919)) on the default branch; no check evaluated it"
            case "legacy": label = "Older, no evidence expected"; known = "marked done before this project recorded Missions in commit trailers"
            case "declared_done": label = "Marked done only"; known = "status was set to done; no commit names this Mission"
            case "failed": label = "Check failed"; known = "check retry-race failed on the work"
            default: label = "No evidence yet"; known = "no run, receipt, lane or commit names this Mission"
            }
            c.step = MissionStepJSON(step: step, step_index: index, trust: trust, trust_state: state,
                                     trust_label: label, known_by: known,
                                     landed_sha: (step == "land" || step == "done") ? String(format: "%07x%033x", n * 7919, n) : nil)
        }
        return c
    }

    static func busy(project: String = project) -> [CommandemRoadmapBoard.Mission] {
        var out: [CommandemRoadmapBoard.Mission] = []
        out.append(card(1, project: project, status: "now", step: "land",
                        title: "Reservation expiry stays visible while the inspector is open", tasks: (4, 5), due: "2026-11-21"))
        out.append(card(2, project: project, status: "next", step: "land", title: "Retry race in the sync runner", tasks: (3, 3), due: "2026-11-18"))
        out.append(card(3, project: project, status: "now", step: "shape", state: "unknown", title: "Fuzzy search over Mission titles"))
        out.append(card(4, project: project, status: "now", step: "build", gate: "preflighted", title: "Keyboard navigation for the board"))
        out.append(card(5, project: project, status: "now", step: "verify", trust: "failed", state: "failed", title: "Theme import keeps status colors"))
        out.append(card(6, project: project, status: "later", step: "land", title: "Localize the empty states"))
        out.append(card(7, project: project, status: "next", step: "shape", state: "unknown", gate: "stale"))
        out.append(card(8, project: project, status: "now", step: nil))
        for n in 9...14 { out.append(card(n, project: project, status: "done", step: "done")) }
        out.append(card(15, project: project, status: "done", step: "done", trust: "verified", state: "verified"))
        for n in 16...30 { out.append(card(n, project: project, status: "done", step: "shape", trust: "legacy", state: "legacy")) }
        for n in 31...33 { out.append(card(n, project: project, status: "done", step: "shape", trust: "unverified", state: "declared_done")) }
        return out
    }

    /// Every tile at zero: nothing in Now, nothing landed, nothing failed.
    static func empty(project: String = project) -> [CommandemRoadmapBoard.Mission] {
        [card(1, project: project, status: "next", step: "build"),
         card(2, project: project, status: "later", step: "build"),
         card(3, project: project, status: "done", step: "shape", trust: "legacy", state: "legacy")]
    }

    /// About 1,800 cards over many projects, shaped like this Mac's fleet.
    static func crowded() -> [CommandemRoadmapBoard.Mission] {
        let projects = ["Harbor", "Atlas", "Beacon", "Cinder", "Delta", "Ember", "Fjord", "Garnet"]
        return (1...1800).map { n in
            let p = projects[n % projects.count]
            switch n % 20 {
            case 0: return card(n, project: p, status: "now", step: "land")
            case 1, 2: return card(n, project: p, status: "now", step: "shape", state: "unknown")
            case 3: return card(n, project: p, status: "next", step: "shape", state: "unknown", gate: n % 3 == 0 ? "stale" : nil)
            case 4: return card(n, project: p, status: "next", step: nil)
            case 5: return card(n, project: p, status: "done", step: "done")
            case 6: return card(n, project: p, status: "done", step: "shape", trust: "unverified", state: "declared_done")
            default: return card(n, project: p, status: "done", step: "shape", trust: "legacy", state: "legacy")
            }
        }
    }

    static func ungraded(project: String = project) -> [CommandemRoadmapBoard.Mission] {
        busy(project: project).map { var c = $0; c.step = nil; return c }
    }

    static func cards(_ name: String, fleet: Bool) -> [CommandemRoadmapBoard.Mission] {
        switch name {
        case "empty": return fleet ? empty() + empty(project: "Atlas") : empty()
        case "crowded": return crowded()
        case "ungraded": return fleet ? ungraded() + ungraded(project: "Atlas") : ungraded()
        default: return fleet ? busy() + busy(project: "Atlas") : busy()
        }
    }

    static func lastRun(_ cards: [CommandemRoadmapBoard.Mission]) -> [String: String] {
        var out: [String: String] = [:]
        for (i, c) in cards.prefix(40).enumerated() where c.status != "done" {
            out[c.ref] = String(format: "2026-11-%02dT10:00:00Z", 19 - (i % 9))
        }
        return out
    }

    static let activeNow: [ActiveNowItem] = [
        .init(project: project, missionID: String(format: "m-%08x", 4), index: 4, title: "Keyboard navigation for the board",
              state: "running", agent: "claude", runID: "run-a1", sinceSeconds: 540, action: "watch"),
    ]

    /// Midnight and Paper palettes, the same values the toolbar cases use.
    static func theme(dark: Bool) -> LoadedTheme {
        let bg = dark ? "#0b1020" : "#f7f5ef"
        let fg = dark ? "#dbe7ff" : "#272822"
        let accent = dark ? "#7c9cff" : "#356ae6"
        let ansi = dark
            ? ["#1a1d24", "#ff6b6b", "#63d48a", "#e7c75f", "#6ea8fe", "#d782ff", "#5ed3d3", "#d9dce3",
               "#747985", "#ff8585", "#7bea9f", "#f5da78", "#8bb9ff", "#e49bff", "#7ce5e5", "#ffffff"]
            : ["#1f2430", "#b3261e", "#137333", "#7a5d00", "#185abc", "#7b1fa2", "#00796b", "#d6d9df",
               "#5f6368", "#d93025", "#188038", "#9a7600", "#1967d2", "#8e24aa", "#00897b", "#ffffff"]
        return LoadedTheme(
            name: dark ? "Commandem Midnight" : "Commandem Paper",
            appearance: dark ? "dark" : "light", background: bg, foreground: fg,
            accent: accent, editorBackground: bg, editorForeground: fg,
            terminalBackground: bg, terminalForeground: fg, ansi: ansi,
            status: ThemeStatusColors(good: ansi[2], warn: ansi[3], bad: ansi[1], info: ansi[6]),
            syntax: SyntaxColors(comment: ansi[8], string: ansi[2], keyword: ansi[5],
                                 number: ansi[3], function: ansi[4], type: ansi[6],
                                 variable: fg, constant: ansi[3]),
            surfaces: ThemeSurfaces(base: bg,
                surface: dark ? "#171d2d" : "#ebe9e3", elevated: dark ? "#242a3b" : "#dedcd6",
                sidebar: dark ? "#111627" : "#f0eee8", inset: dark ? "#0a0f1c" : "#e3e1db"),
            chrome: nil)
    }
}

extension Snapshot {
    /// COMMANDEM_SNAPSHOT_ONLY=plan-dash: the Plan dashboard strip over the
    /// real RoadmapBoardView, fleet and project, Midnight and light, in four
    /// data shapes, plus the project pane at 520 wide. Preview cards only.
    static func renderPlanDashboardSamples(into dir: String) {
        let suite = "plan-dash-snapshot-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suite) else { exit(78) }
        let prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        let priorTheme = ThemeStore.verificationOverride
        defer {
            ThemeStore.verificationOverride = priorTheme
            TestPrefsOverride.active = prior
            defaults.removePersistentDomain(forName: suite)
        }
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = nil
        let clock = PlanDeadline.timestamp("2026-11-20T12:00:00Z")

        func render(_ name: String, fixture: String, fleet: Bool, dark: Bool, width: CGFloat? = nil) {
            let theme = PlanDashboardFixture.theme(dark: dark)
            ThemeStore.verificationOverride = theme
            let cards = PlanDashboardFixture.cards(fixture, fleet: fleet)
            let size = CGSize(width: width ?? (fleet ? 1160 : 860), height: fleet ? 720 : 640)
            shot(name, into: dir, size: size) {
                Group {
                    if fleet {
                        RoadmapBoardView(model: model, previewCards: cards, previewNow: clock,
                                         previewNoSelection: true, previewPlanMode: "Missions",
                                         previewActiveNow: PlanDashboardFixture.activeNow,
                                         previewMissionLastRun: PlanDashboardFixture.lastRun(cards))
                    } else {
                        RoadmapBoardView(model: model, previewCards: cards, previewNow: clock,
                                         previewNoSelection: true,
                                         previewActiveNow: PlanDashboardFixture.activeNow,
                                         previewMissionLastRun: PlanDashboardFixture.lastRun(cards),
                                         projectScope: PlanDashboardFixture.project)
                            .padding(14)
                    }
                }
                .defaultAppStorage(defaults)
                .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
                .themedForeground()
                .tint(Color(hex: theme.accent))
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
        for fixture in PlanDashboardSnapshotCatalog.fixtures {
            for fleet in [true, false] {
                for dark in [true, false] {
                    render("plan-dash-\(fixture)-\(fleet ? "fleet" : "project")-\(dark ? "midnight" : "light")",
                           fixture: fixture, fleet: fleet, dark: dark)
                }
            }
        }
        render("plan-dash-busy-project-midnight-520", fixture: "busy", fleet: false, dark: true, width: 520)
    }
}
#endif
