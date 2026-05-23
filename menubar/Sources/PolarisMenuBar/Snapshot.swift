import AppKit
import SwiftUI

// Snapshot is a development UI-audit harness. Set POLARIS_SNAPSHOT to
// an output directory and launch the app: it renders every major
// view (with a deterministic fixture model — no subprocesses, no
// network, reproducible) to PNGs via ImageRenderer, then exits. No
// UI-scripting / accessibility flakiness. Not in any normal path —
// the delegate is a no-op unless the env var is set.
//
//   POLARIS_SNAPSHOT=~/Pictures/polaris-snapshots \
//     ./menubar/.build/release/PolarisMenuBar
//
// (menubar/snapshots.sh wraps build + run + reveal.)
final class SnapshotDelegate: NSObject, NSApplicationDelegate {

    // Single-instance lock. macOS does NOT enforce one-Polaris.app
    // per user automatically (the bundle identifier dedup only
    // applies to Launch Services double-clicks; binary-launched
    // copies, `open -n`, and debug-built copies coexist freely,
    // which is exactly what the user was hitting). We do it
    // ourselves: at applicationWillFinishLaunching, scan
    // NSWorkspace's running apps for another with our bundle id;
    // if found, activate it and bail. Inert under POLARIS_SNAPSHOT
    // (the snapshot harness runs the binary directly + exits).
    func applicationWillFinishLaunching(_ note: Notification) {
        if ProcessInfo.processInfo.environment["POLARIS_SNAPSHOT"] != nil {
            return
        }
        let me = ProcessInfo.processInfo.processIdentifier
        let myBundle = Bundle.main.bundleIdentifier ?? ""
        let myExeURL = Bundle.main.executableURL?.resolvingSymlinksInPath()
        // Dedupe on two complementary signals:
        //   - bundle id (the standard case: signed/wrapped .app)
        //   - executable URL (catches debug-binary copies launched
        //     directly out of .build/, which have no bundle id and
        //     would otherwise silently coexist with the production
        //     /Applications/Polaris.app -- the user's earlier
        //     '4 instances' was exactly that scenario)
        let others = NSWorkspace.shared.runningApplications.filter { app in
            guard app.processIdentifier != me else { return false }
            if !myBundle.isEmpty,
               app.bundleIdentifier == myBundle { return true }
            if let theirExe = app.executableURL?.resolvingSymlinksInPath(),
               theirExe == myExeURL { return true }
            return false
        }
        if let existing = others.first {
            // Bring the older instance to front (its menubar icon
            // is already there) and exit. NSApp.terminate doesn't
            // work this early in launch; use exit(0) directly.
            existing.activate(options: [.activateIgnoringOtherApps])
            FileHandle.standardError.write(Data(
                "polaris: another instance already running (pid \(existing.processIdentifier)); bringing it forward and exiting.\n".utf8))
            exit(0)
        }
    }

    func applicationDidFinishLaunching(_ note: Notification) {
        guard let out = ProcessInfo.processInfo
            .environment["POLARIS_SNAPSHOT"], !out.isEmpty else { return }
        let dir = (out as NSString).expandingTildeInPath
        try? FileManager.default.createDirectory(
            atPath: dir, withIntermediateDirectories: true)
        MainActor.assumeIsolated {
            Snapshot.renderAll(into: dir)
        }
        FileHandle.standardError.write(
            Data("polaris: wrote UI snapshots to \(dir)\n".utf8))
        NSApp.terminate(nil)
    }

    // Quit / Cmd-Q: SwiftUI does not guarantee the Window scene's
    // .onDisappear fires on terminate, so stop every live chat here —
    // otherwise a quit with the window open orphans the `polaris
    // chat` (and its claude + quota lock) until pipe EOF eventually
    // reaps it. This is the deterministic teardown.
    func applicationWillTerminate(_ note: Notification) {
        MainActor.assumeIsolated {
            ChatRegistry.shared.stopAll()
            PolarisStream.active?.stop()
            PolarisStream.active = nil
        }
    }
}

@MainActor
enum Snapshot {
    // Deterministic fixture: projects across every bucket + an agent
    // "planned" task, so the audit shows real layout with real-ish
    // strings (long names, failing/finished/running states).
    static func fixtureModel() -> PolarisModel {
        let json = """
        [
          {"name":"Stellar Research","working_dir":"/Users/x/Stellar Research",
           "is_periodic":false,"last_completion":"s135_sentiment_25yr.log",
           "git":{"branch":"main","dirty":true,"ahead":0,"behind":0}},
          {"name":"Berkeley Bot","working_dir":"/Users/x/berkeleybot",
           "is_periodic":true,"check_ok":false,
           "check_results":[{"name":"go_test","ok":false},{"name":"go_vet","ok":true}],
           "git":{"branch":"main","dirty":true,"ahead":2,"behind":0}},
          {"name":"Claimer","working_dir":"/Users/x/claimer",
           "is_periodic":false,"running_pid":4321,"running_elapsed":"12m",
           "progress_done":7,"progress_total":20},
          {"name":"Polaris","working_dir":"/Users/x/polaris",
           "is_periodic":true,"check_ok":true,
           "git":{"branch":"master","dirty":false,"ahead":0,"behind":0},
           "agent":{"task":"add a usage section to the README","phase":"planned"},
           "claude":{"session_count":3,"last_activity":"2026-05-16T11:00:00Z"}},
          {"name":"HearthSim","working_dir":"/Users/x/HearthSim",
           "is_periodic":true,"check_ok":true},
          {"name":"a tester Portfolio 2026","working_dir":"/Users/x/tester-2026-portfolio",
           "is_periodic":true,"check_ok":true}
        ]
        """
        let m = PolarisModel()
        if let data = json.data(using: .utf8),
           let ps = try? JSONDecoder().decode([PolarisProject].self, from: data) {
            m.projects = ps
        }
        m.streamConnected = true
        m.lastUpdated = Date(timeIntervalSince1970: 1_747_400_000)
        m.polarisPath = nil  // dispatch inert; panes show their static layout
        return m
    }

    static func renderAll(into dir: String) {
        let m = fixtureModel()
        let attn = m.attentionProjects.first
            ?? m.projects.first ?? PolarisProject(
                name: "Demo", workingDir: "/tmp/demo", isPeriodic: true,
                checkOK: true, checkResults: nil, error: nil, runningPID: nil,
                runningElapsed: nil, progressDone: nil, progressTotal: nil,
                lastCompletion: nil, git: nil, gh: nil, agent: nil, claude: nil,
                vscodeOpen: nil)
        let trace = { (name: String) in
            FileHandle.standardError.write(
                Data("polaris-snapshot: rendering \(name)\n".utf8))
        }

        trace("01-overview")
        shot("01-overview", into: dir, size: CGSize(width: 720, height: 760)) {
            OverviewView(model: m, chatRegistry: ChatRegistry.shared,
                         connection: "connected · updated 11:00:00",
                         onSelect: { _ in }, onAdd: {}, onPalette: {}, onUsage: {},
                         onHealth: {}, onMonitor: {})
        }
        // The composed PolarisWindowView (NavigationSplitView with
        // a sidebar + per-project detail) aborts under the
        // off-screen NSHostingView render in newer macOS SDKs --
        // something in NavigationSplitView's layout under a
        // borderless window assertion-fails. The composite is fully
        // covered by 01-overview + 03-detail + 07-sidebar
        // individually, so the composite shot is skipped rather
        // than the harness halting after one PNG. Revisit if the
        // SwiftUI / SDK behavior changes.
        shot("03-detail", into: dir, size: CGSize(width: 860, height: 720)) {
            ProjectDetailView(project: attn, model: m, chat: PolarisChat(),
                              state: ProjectViewState(project: attn.name))
        }
        shot("04-command-palette", into: dir, size: CGSize(width: 560, height: 460)) {
            CommandPaletteView(model: m, selection: .constant(nil))
        }
        shot("05-add-project", into: dir, size: CGSize(width: 560, height: 280)) {
            AddProjectView(model: m)
        }
        shot("06-usage", into: dir, size: CGSize(width: 800, height: 720)) {
            UsageView(model: m)
        }
        trace("08-search")
        shot("08-search", into: dir, size: CGSize(width: 860, height: 500)) {
            SearchPaneView(project: attn.name, workingDir: attn.workingDir,
                           model: m)
        }
        trace("09-files")
        shot("09-files", into: dir, size: CGSize(width: 860, height: 600)) {
            FilesPaneView(project: attn.name, workingDir: attn.workingDir,
                          model: m)
        }
        trace("10-diff")
        shot("10-diff", into: dir, size: CGSize(width: 860, height: 600)) {
            DiffPaneView(project: attn.name, workingDir: attn.workingDir,
                         model: m)
        }
        trace("11-brief-editor")
        shot("11-brief-editor", into: dir, size: CGSize(width: 640, height: 520)) {
            BriefEditorView(model: m)
        }
        trace("12-runner-panel")
        shot("12-runner-panel", into: dir, size: CGSize(width: 640, height: 520)) {
            RunnerPanelView(model: m)
        }
        trace("13-agents")
        shot("13-agents", into: dir, size: CGSize(width: 800, height: 680)) {
            AgentsView(model: m)
        }

        trace("14-monitor")
        shot("14-monitor", into: dir, size: CGSize(width: 720, height: 480)) {
            MonitorView(model: m)
        }

        shot("07-sidebar", into: dir, size: CGSize(width: 264, height: 700)) {
            List {
                bucket("Needs attention", m.attentionProjects, .orange)
                bucket("Active", m.activeProjects, .blue)
                bucket("Idle", m.quietProjects, .secondary)
            }
            .listStyle(.sidebar)
        }
    }

    @ViewBuilder
    private static func bucket(_ title: String, _ ps: [PolarisProject],
                               _ color: Color) -> some View {
        if !ps.isEmpty {
            let isAttn = color == .orange
            let isActive = color == .blue
            Section(title) {
                ForEach(ps) { p in
                    ProjectRow(
                        name: p.name,
                        detail: sidebarDetail(p, attention: isAttn,
                                              active: isActive),
                        dotColor: color)
                }
            }
        }
    }

    // ImageRenderer renders ScrollView / observed-model / async app
    // views blank. Host the view in an off-screen NSHostingView in a
    // real window, spin the runloop so layout + `.task`/`.onAppear`
    // settle, then cacheDisplay the actual rendered pixels — the real
    // SwiftUI pipeline, no Screen-Recording permission.
    private static func shot(_ name: String, into dir: String,
                             size: CGSize,
                             @ViewBuilder _ view: () -> some View) {
        let root = view()
            .frame(width: size.width, height: size.height)
            .background(Color(nsColor: .windowBackgroundColor))
        let host = NSHostingView(rootView: AnyView(root))
        host.frame = CGRect(origin: .zero, size: size)
        let offscreen = CGRect(x: -10000, y: -10000,
                               width: size.width, height: size.height)
        let win = NSWindow(contentRect: offscreen,
                            styleMask: [.borderless], backing: .buffered,
                            defer: false)
        win.contentView = host
        win.setIsVisible(true)
        // Let SwiftUI lay out and async work (.task/.onAppear) finish.
        RunLoop.current.run(until: Date().addingTimeInterval(0.8))
        host.layoutSubtreeIfNeeded()
        guard let rep = host.bitmapImageRepForCachingDisplay(in: host.bounds)
        else { win.orderOut(nil); return }
        host.cacheDisplay(in: host.bounds, to: rep)
        if let png = rep.representation(using: .png, properties: [:]) {
            try? png.write(to: URL(fileURLWithPath: "\(dir)/\(name).png"))
        }
        win.orderOut(nil)
    }
}
