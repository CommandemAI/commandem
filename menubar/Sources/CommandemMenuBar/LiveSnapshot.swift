import AppKit
import Darwin
import SwiftUI
import Vision

#if DEBUG
// Empty local marker covers every NSHostingView<Content> specialization and
// subclasses, without relying on generic runtime class-name spellings.
private protocol SeededCaptureHostingAncestor {}
extension NSHostingView: SeededCaptureHostingAncestor {}
#endif

/// Shared `cacheDisplay` call site for every permission-free (no Screen
/// Recording) capture path in this file (`WindowSelfCapture.
/// captureViewHierarchy` and `LiveSnapshot.capture`). Three independent
/// mechanisms can make a `cacheDisplay` capture misrepresent what was
/// actually on screen; this closes the two that are actually fixable here.
/// Investigated for Mission m-59b6972f's nested `.sheet()`-on-`.sheet()`
/// capture bug (Profiles -> Personas -> Agent Builder).
///
/// 1) LAYOUT (CONVICTED against the real bug): `cacheDisplay` does not
///    itself trigger `-layout`. A view whose geometry is still dirty
///    (`needsLayout == true`, observed via `logWindowDiagnostics` at the
///    exact moment of capture, right after the Agent Builder sheet
///    presented) draws using stale prior geometry/content instead of the
///    new state that was just presented. `layoutSubtreeIfNeeded()` forces
///    the pending pass to run synchronously before the bitmap is drawn.
/// 2) APPEARANCE (hardened proactively, NOT independently reproduced
///    here): `cacheDisplay` resolves dynamic system/theme colors against
///    whatever `NSAppearance` happens to be ambient at the moment it
///    runs, not necessarily the CAPTURED window's own appearance -- the
///    exact "must not depend on ambient Aqua" class `ChromePalette.
///    resolve` already guards for layer colors via
///    `NSAppearance.performAsCurrentDrawingAppearance`. Flagged by the
///    Fleet/Swarms panes' own `live-11`/`live-12` white-background symptom
///    (only hardcoded, non-dynamic colors survived); applying the same
///    guard here is cheap insurance for any future pane that DOES depend
///    on ambient appearance, but the Agent Builder sheet's own window
///    reported `effectiveAppearance == NSAppearanceNameDarkAqua` correctly
///    even without this guard, so appearance was NOT this bug's cause.
/// 3) COMPOSITING (CONVICTED as the Agent Builder sheet's REMAINING,
///    UNFIXABLE-WITHOUT-COMPOSITING cause): `cacheDisplay` cannot
///    composite Core-Animation-hosted SwiftUI content AT ALL -- the
///    limitation this file's header comment already named before either
///    fix above existed. Measured on `live-10-agent-builder.png` with
///    BOTH fixes above applied and `needsLayout == false`: an
///    `opaqueSampleFraction` of 0.0 (vs the `WindowSelfCapture.
///    captureViewHierarchy` popover path's `completenessFloor`) --
///    `cacheDisplay` wrote an almost entirely TRANSPARENT bitmap, which an
///    image viewer renders as a misleading plain white field rather than
///    visibly "missing".
///
///    CORRECTED 2026-10-21 (Mission m-59b6972f, coordinator finding): this
///    comment used to say a true capture needed an explicit
///    `COMMANDEM_LIVE_COMPOSITE=1` opt-in. That described
///    `WindowSelfCapture.captureLatest`'s own behavior (it already tried
///    the compositor FIRST, unconditionally) but was never actually true
///    of `LiveSnapshot.capture` -- that function required the env var
///    before even ATTEMPTING the compositor-level
///    `CGWindowListCreateImage` path, so a bare `make live-snapshots` run
///    silently stayed on the `cacheDisplay` floor even on a machine that
///    already held the Screen Recording grant. `LiveSnapshot.capture` now
///    tries the compositor first, every time, with no opt-in: it costs
///    nothing extra (`CGWindowListCreateImage` never prompts for the
///    permission -- absent it, it silently returns a blank/nil image,
///    which the same `opaqueSampleFraction` gate below detects) and only
///    falls back to this permission-free `cacheDisplay` path when the
///    composited image is unavailable or itself incomplete. A
///    `cacheDisplay`-sourced capture that still logs below
///    `completenessFloor` means the compositor path was unavailable (no
///    Screen Recording grant, or an off-screen/invalid window) -- see
///    "How the ASSEMBLED window is tested visually" in CLAUDE.md for the
///    durable record and `make live-snapshots`'s end-of-run CAPTURE
///    SUMMARY for which states that applied to on the run in question.
@MainActor
func cacheDisplayCorrectly(_ view: NSView, in rect: NSRect,
                           to bitmap: NSBitmapImageRep, window: NSWindow) {
    view.layoutSubtreeIfNeeded()
    window.effectiveAppearance.performAsCurrentDrawingAppearance {
        view.cacheDisplay(in: rect, to: bitmap)
    }
}

/// A privacy-scoped capture of Commandem's own main window.
///
/// Prefer the WindowServer's composed pixels because `cacheDisplay` cannot see
/// every Core Animation-hosted SwiftUI surface. The view-only path remains a
/// permission-free fallback, but its completeness gate prevents it from being
/// mistaken for a faithful capture. The file is overwritten on each request,
/// lives under app support, and is mode 0600 because a chat or terminal may be
/// visible in the captured panes.
enum WindowSelfCapture {
    enum Source: Equatable {
        case windowServer
        case viewHierarchy

        var description: String {
            switch self {
            case .windowServer: "native window"
            case .viewHierarchy: "view-only window"
            }
        }
    }

    struct Result: Equatable {
        let url: URL
        let source: Source
        let opaqueFraction: Double
    }

    /// Shared completeness gate: below this sampled-opaque fraction, a
    /// capture is treated as missing composited content rather than a
    /// faithful render. One named constant so `captureLatest`/
    /// `captureViewHierarchy` and `LiveSnapshot.capture` can't drift to
    /// different floors by accident.
    static let completenessFloor: Double = 0.80

    enum CaptureError: LocalizedError {
        case noMainWindow
        case noContentView
        case invalidBounds
        case bitmapUnavailable
        case encodingFailed
        case incompleteViewHierarchy(opaqueFraction: Double)

        var errorDescription: String? {
            switch self {
            case .noMainWindow: "No Commandem window is available."
            case .noContentView: "The Commandem window has no content view."
            case .invalidBounds: "The Commandem window has no drawable area."
            case .bitmapUnavailable: "Commandem couldn't allocate a diagnostic bitmap."
            case .encodingFailed: "Commandem couldn't encode the diagnostic image."
            case .incompleteViewHierarchy(let fraction):
                "Commandem's view-only capture omitted composited surfaces (\(Int(fraction * 100))% captured). Use macOS Window Capture for a faithful image."
            }
        }
    }

    @MainActor
    static func captureLatest(
        window: NSWindow? = nil,
        supportDirectory: URL = ThemeStore.supportDir,
        compositeImage: @MainActor (NSWindow) -> CGImage? = compositedWindowImage
    ) throws -> Result {
        guard let window = window ?? MainWindowRegistry.shared.first() else {
            throw CaptureError.noMainWindow
        }
        let directory = supportDirectory.appendingPathComponent("diagnostics", isDirectory: true)
        let destination = directory.appendingPathComponent("window-latest.png")
        let axDestination = directory.appendingPathComponent("window-latest-ax.json")
        // Same freshness contract as the PNG: never leave an older AX shape
        // beside a newer (or failed) capture.
        try? FileManager.default.removeItem(at: axDestination)
        do {
            defer { writeAXShape(window: window, to: axDestination) }
            if let image = compositeImage(window) {
                let bitmap = NSBitmapImageRep(cgImage: image)
                let fraction = opaqueSampleFraction(bitmap)
                if fraction >= completenessFloor {
                    try write(bitmap: bitmap, to: destination)
                    return Result(url: destination, source: .windowServer,
                                  opaqueFraction: fraction)
                }
            }
            let fraction = try captureViewHierarchy(window: window, to: destination)
            return Result(url: destination, source: .viewHierarchy,
                          opaqueFraction: fraction)
        } catch {
            // `latest` must never point at an older partial capture after a
            // failed request; that stale file caused the false report this
            // contract now rejects.
            try? FileManager.default.removeItem(at: destination)
            throw error
        }
    }

    /// Writes the app's own accessibility-tree shape (AXWalk --dump, in
    /// process). Best effort: a failure here never fails the capture.
    @MainActor
    private static func writeAXShape(window: NSWindow, to destination: URL) {
        guard let view = window.contentView else { return }
        try? AXTreeDump.write(AXTreeDump.build(root: view), to: destination)
    }

    @MainActor
    private static func compositedWindowImage(_ window: NSWindow) -> CGImage? {
        let windowID = CGWindowID(window.windowNumber)
        guard windowID != 0 else { return nil }
        return CGWindowListCreateImage(
            .null,
            .optionIncludingWindow,
            windowID,
            [.boundsIgnoreFraming, .bestResolution])
    }

    @MainActor
    static func captureViewHierarchy(window: NSWindow, to destination: URL) throws -> Double {
        guard let view = window.contentView else { throw CaptureError.noContentView }
        let bounds = view.bounds
        guard bounds.width > 1, bounds.height > 1 else { throw CaptureError.invalidBounds }
        guard let bitmap = view.bitmapImageRepForCachingDisplay(in: bounds) else {
            throw CaptureError.bitmapUnavailable
        }
        bitmap.size = bounds.size
        cacheDisplayCorrectly(view, in: bounds, to: bitmap, window: window)
        // SwiftUI/AppKit controls are frequently hosted in Core Animation
        // surfaces that `cacheDisplay` cannot composite. Saving that partial
        // bitmap made normal panes look like huge black and white blocks and
        // turned the diagnostic itself into a false visual-artifact report.
        // A Commandem content window is opaque; reject a sparse render rather
        // than presenting it as the pixels the user saw.
        let fraction = opaqueSampleFraction(bitmap)
        guard fraction >= completenessFloor else {
            throw CaptureError.incompleteViewHierarchy(opaqueFraction: fraction)
        }
        try write(bitmap: bitmap, to: destination)
        return fraction
    }

    private static func write(bitmap: NSBitmapImageRep, to destination: URL) throws {
        guard let png = bitmap.representation(using: .png, properties: [:]) else {
            throw CaptureError.encodingFailed
        }

        let manager = FileManager.default
        try manager.createDirectory(
            at: destination.deletingLastPathComponent(),
            withIntermediateDirectories: true,
            attributes: [.posixPermissions: 0o700])
        try png.write(to: destination, options: .atomic)
        try manager.setAttributes([.posixPermissions: 0o600], ofItemAtPath: destination.path)
    }

    /// Cheap completeness signal for the fixed diagnostic route. A grid keeps
    /// this independent of bitmap storage layout and catches missing hosted
    /// surfaces without inspecting or persisting any visible content.
    static func opaqueSampleFraction(_ bitmap: NSBitmapImageRep) -> Double {
        guard bitmap.pixelsWide > 0, bitmap.pixelsHigh > 0 else { return 0 }
        let columns = min(24, bitmap.pixelsWide)
        let rows = min(18, bitmap.pixelsHigh)
        var opaque = 0
        var sampled = 0
        for column in 0..<columns {
            let x = min(bitmap.pixelsWide - 1,
                        ((column * 2 + 1) * bitmap.pixelsWide) / (columns * 2))
            for row in 0..<rows {
                let y = min(bitmap.pixelsHigh - 1,
                            ((row * 2 + 1) * bitmap.pixelsHigh) / (rows * 2))
                sampled += 1
                if (bitmap.colorAt(x: x, y: y)?.alphaComponent ?? 0) >= 0.95 {
                    opaque += 1
                }
            }
        }
        return sampled == 0 ? 0 : Double(opaque) / Double(sampled)
    }
}

// LiveSnapshot captures the app's OWN on-screen window across a scripted
// sequence of states, then quits. It exists because the off-screen harness
// (Snapshot.swift) fundamentally CANNOT render the assembled window --
// NavigationSplitView assertion-fails under a borderless off-screen
// NSHostingView (see Snapshot.swift's "03-detail" note), so it only covers
// individual panes. Every UI bug this project shipped unverified lived in that
// blind spot: the sidebar+detail split, Settings tab filtering, the super-pane
// overlays, and themed window chrome. This harness closes it.
//
// HOW it captures without a Screen-Recording entitlement: it does NOT
// screenshot the display. It renders the app's OWN on-screen NSView hierarchy
// via `cacheDisplay(in:to:)` -- the same bitmap path Snapshot.swift uses, but
// on the REAL laid-out window instead of an off-screen host. A view drawing
// itself needs no capture permission; NavigationSplitView renders correctly
// because it is in a genuine on-screen window.
//
// USAGE (a `make live-snapshots` target wraps this):
//   COMMANDEM_LIVE_SNAPSHOT=~/Pictures/commandem-live \
//     ./menubar/.build/release/CommandemMenuBar
// The app launches NORMALLY (window opens, real registry data), the window's
// .onAppear calls LiveSnapshot.run(model:), the script drives each state,
// captures a PNG, and terminates. Unlike POLARIS_SNAPSHOT this does NOT set
// isSnapshotting -- the window must be real + on screen.
struct WorkPaneIdleRenderFailure: Error {}

/// Harness-only policy: a state failure never prevents later state attempts,
/// and an incomplete-capture opt-out cannot erase a failed state.
struct RunPaneIdleRenderFailure: Error {}
struct PlanIdleRenderFailure: Error {}

/// Deterministic 1,522-Mission fixture (the size of the real registry's Plan
/// at the time of writing) so the Plan render rate is measured on a known
/// workload, not on whatever the owner's registry holds that day.
enum PlanLoadFixture {
    static func missions(count: Int = 1522) -> [CommandemRoadmapBoard.Mission] {
        let projects = (1...40).map { String(format: "project-%02d", $0) }
        let statuses = ["done", "done", "done", "done", "done", "done", "done", "now", "next", "later"]
        var perProject: [String: Int] = [:]
        return (0..<count).map { i in
            let project = projects[(i * 7) % projects.count]
            perProject[project, default: 0] += 1
            let index = perProject[project]!
            return CommandemRoadmapBoard.Mission(
                project: project, workingDir: "", missionID: String(format: "m-%08x", 0x1000 + i),
                index: index, title: "Fixture mission \(i + 1): deterministic Plan load row",
                status: statuses[i % statuses.count], note: nil, issue: nil,
                tasksDone: i % 5 == 0 ? 1 : nil, tasksTotal: i % 5 == 0 ? 3 : nil, due: nil,
                priority: i % 4 == 0 ? 2 : nil, estimate: i % 3 == 0 ? "M" : nil)
        }
    }

    /// The same fixture with deadline Timeline inputs (Mission m-3dcd3ddc):
    /// every third Mission has a due date, every fifth a planned range, every
    /// fourth a landing (half of those verified), so the soak's Timeline arm
    /// draws the capped dated rows and the Recently landed lane at once.
    /// Dates are spread around `now` so every state appears.
    static func timelineMissions(count: Int = 1522, now: Date = Date()) -> [CommandemRoadmapBoard.Mission] {
        let day: TimeInterval = 86_400
        let dayFormat = DateFormatter()
        dayFormat.locale = Locale(identifier: "en_US_POSIX")
        dayFormat.dateFormat = "yyyy-MM-dd"
        let iso = ISO8601DateFormatter()
        return missions(count: count).enumerated().map { i, base in
            var m = base
            if i % 3 == 0 {
                m = m.replacing(due: .some(dayFormat.string(from: now.addingTimeInterval(Double(i % 41 - 20) * day))))
            }
            if i % 5 == 0 {
                m.plannedStart = dayFormat.string(from: now.addingTimeInterval(Double(i % 29 - 18) * day))
                m.plannedEnd = dayFormat.string(from: now.addingTimeInterval(Double(i % 29 - 12) * day))
            }
            if i % 4 == 0 {
                let landed = now.addingTimeInterval(-Double(i % 23) * day)
                let verified = i % 8 == 0
                m.step = MissionStepJSON(step: "land", step_index: 3, trust: verified ? "verified" : "unverified",
                                         trust_state: verified ? "verified" : "claimed",
                                         landed_sha: "abc1234", landed_at: iso.string(from: landed),
                                         checked_at: verified ? iso.string(from: landed.addingTimeInterval(3600)) : nil)
            }
            return m
        }
    }
}

extension LiveSnapshot {
    /// The RenderWatch tick name each census pane is measured by. Every pane
    /// that opens in the main window has one, so none is reported by silence.
    static func workPaneCensusView(_ pane: WorkPane) -> String? {
        switch WorkPane.forCommand(pane.command) ?? pane {
        case .bridge: return "BridgeView"
        case .reviews: return "ReviewsDialog"
        case .automations: return "AutomationsView"
        case .experiments: return "ExperimentsView"
        case .runner: return "RunnerPanelView"
        case .monitor: return "MonitorView"
        case .usage: return "UsageView"
        case .activity: return "GlobalActivityView"
        default: return nil
        }
    }
}

struct LiveSnapshotStateLedger {
    enum State: String {
        case operationPlan = "operation-plan"
        /// An open work pane re-rendering while idle (see the work-pane census).
        case workPaneIdleRender = "workpane-idle-render"
        /// Run Reports / Replay / Context re-rendering while idle in a pane.
        case runPanesIdleRender = "run-panes-idle-render"
        /// The open Plan pane re-rendering while idle (see the Plan census).
        case planIdleRender = "plan-idle-render"
        /// An AppKit view outside the Admiral overlay that a click cannot reach.
        case admiralClickThrough = "admiral-click-through"
    }
    private(set) var failedStates: [State] = []
    /// `skip` names a reason this state cannot run in no-activate mode (for
    /// example an occluded window has no drawn content or accessibility tree);
    /// it is reported as SKIP, never as a pass and never as a failure.
    @MainActor mutating func runState(_ state: State, skip: String? = nil,
                                      action: () async throws -> Void) async {
        if let skip { LiveSnapshot.skipVMOnly("\(state.rawValue): \(skip)"); return }
        do { try await action() }
        catch { failedStates.append(state) }
    }
    func mustFail(incompleteCount: Int, allowIncomplete: Bool) -> Bool {
        !failedStates.isEmpty || (incompleteCount > 0 && !allowIncomplete)
    }
}

/// Uses only the existing rendered status and bounded controller diagnostic.
/// Diagnostic contents are never logged by the probe.
enum LiveSnapshotOperationResponse: String {
    case waiting, planned, refused, transportFailure, unknown
    static func classify(status: [String], issue: [String]) -> Self {
        if issue.contains(where: { $0.contains("Subprocess exceeded its capture timeout.") }) {
            return .transportFailure
        }
        if status.contains("Preview only. No draft has been saved.") { return .planned }
        guard status.contains("The preview is unavailable. Review the cause before trying again.") else { return .waiting }
        let marker = "Preview could not be confirmed. Commandem reported:"
        if issue.contains(where: { value in
            guard let range = value.range(of: marker) else { return false }
            let detail = value[range.upperBound...].trimmingCharacters(in: .whitespacesAndNewlines)
            return !detail.isEmpty && detail != "No Save draft was requested."
        }) { return .refused }
        return .unknown
    }
}

enum LiveSnapshot {
    /// Live harness: show the Agent Builder's field editor (fixture data).
    @MainActor static var agentBuilderEditFixture = false

    @MainActor static func agentBuilderEditSheet() -> some View {
        let agent = AgentPersonaFile(path: "/p/.claude/agents/code-reviewer.md", name: "code-reviewer",
                                     description: "Reviews changes for bugs and risk before they land.")
        let base = AgentEditorFields.liveFixture
        var draft = base
        draft.description = "Reviews a diff and reports only provable bugs."
        draft.toolsAllow = base.toolsAllow + ["bash"]
        var verdict = AgentSetResult()
        verdict.slug = "code-reviewer"; verdict.valid = true; verdict.changed = true
        return AgentBuilderSheet(fixtureProject: "Commandem", existingAgents: [agent], templates: [],
                          inspecting: .existing(agent), inspectorTab: .edit,
                          editorFields: base, editorDraft: draft, editorVerdict: verdict)
    }

    static var dir: String? {
        ProcessInfo.processInfo.commandemEnv("LIVE_SNAPSHOT").flatMap { $0.isEmpty ? nil : $0 }
    }
    static var enabled: Bool { dir != nil }

    /// No-activate mode (owner directive 2026-11-28, owner decision): the DEFAULT on the host. The harness never
    /// activates the app, never makes a window key, and orders windows front
    /// with `orderFrontRegardless`. Set COMMANDEM_LIVE_SNAPSHOT_ACTIVATE=1 only
    /// inside a VM (Tart), where taking focus costs nobody anything; checks
    /// that need a real key window run there and report SKIP on the host.
    static var noActivate: Bool {
        let env = ProcessInfo.processInfo.environment
        // The seeded-demo capture already has its own no-activation path.
        return enabled && env["COMMANDEM_LIVE_SNAPSHOT_ACTIVATE"] != "1"
            && env["COMMANDEM_SEEDED_DEMO_CAPTURE"] == nil
    }

    /// Shows a harness-owned window: key and front in a VM, front only on the host.
    @MainActor static func present(_ window: NSWindow) {
        if noActivate { window.requestFocus(.orderFrontRegardless, because: "snapshot-capture") } else { window.requestFocus(.makeKeyAndOrderFront, because: "snapshot-capture") }
    }

    /// Checks that genuinely need a key window (real key events through the
    /// responder chain, NSApp.keyWindow). On the host they report SKIP and are
    /// listed in the CAPTURE SUMMARY; a SKIP is never counted as a PASS.
    @MainActor private(set) static var vmOnlySkipped: [String] = []
    /// Failed controls (for example the key-window control in the VM). Any entry fails the run.
    @MainActor static var controlFailures: [String] = []
    @MainActor static var keyControlPassed = false
    /// States whose PRECONDITION was absent (no scrollable transcript, fewer than two
    /// recent projects). They are counted on their own CAPTURE SUMMARY line; the VM
    /// gate fails on any that is not listed in `knownSkippablePreconditions`.
    @MainActor private(set) static var preconditionSkipped: [String] = []
    /// State name -> why that state may legitimately skip. Empty on purpose: a skip
    /// is a hole in coverage (the jump-to-latest pill skipped on every clean run for
    /// weeks and nobody saw it), so an entry needs a written reason.
    static let knownSkippablePreconditions: [String: String] = [:]
    @MainActor static func skipPrecondition(_ name: String, why: String) {
        preconditionSkipped.append(name)
        log("skip \(name): \(why)")
    }
    /// Pure so a test can drive it: the skipped names with no listed reason.
    static func unlistedPreconditionSkips(_ skipped: [String], known: [String: String]) -> [String] {
        skipped.filter { known[$0] == nil }
    }
    @MainActor static func skipVMOnly(_ name: String) {
        vmOnlySkipped.append(name)
        FileHandle.standardError.write(Data(
            "commandem-livesnapshot: SKIP vm-only \(name): needs a key window; not run in no-activate mode\n".utf8))
    }

    /// On the host a window the user's other windows cover is occluded: AppKit
    /// stops drawing it, so a composited capture is blank and its accessibility
    /// tree is empty. That is a property of the desktop, not of the app, so such
    /// states report SKIP (loudly, counted) instead of a false INCOMPLETE. A
    /// window that is visible but blank (the planted control) is still red.
    /// SwiftUI builds its accessibility tree only when an accessibility client is
    /// attached. On a desktop another client usually is; in the clean QA VM none is,
    /// so the checks that read the tree (Agent Setup sheet) saw nothing. This is the
    /// switch XCTest flips for automation. It exists only in activation (VM) mode.
    static func enableAutomationAccessibility() {
        guard let h = dlopen("/usr/lib/libAccessibility.dylib", RTLD_NOW),
              let sym = dlsym(h, "_AXSSetAutomationEnabled") else {
            FileHandle.standardError.write(Data("commandem-livesnapshot: automation accessibility switch unavailable\n".utf8))
            return
        }
        typealias SetEnabled = @convention(c) (Bool) -> Void
        unsafeBitCast(sym, to: SetEnabled.self)(true)
        // What an AX client sets on an app: turns on the lazily built SwiftUI tree.
        for attr in ["AXEnhancedUserInterface", "AXManualAccessibility"] {
            _ = NSApp.perform(NSSelectorFromString("accessibilitySetValue:forAttribute:"),
                              with: NSNumber(value: true), with: attr)
        }
        FileHandle.standardError.write(Data("commandem-livesnapshot: automation accessibility enabled (activation mode)\n".utf8))
    }

    /// A window that never opened (nil) is NOT occluded: it must FAIL, not SKIP.
    @MainActor static func hostOccluded(_ w: NSWindow?) -> Bool {
        noActivate && (w.map { !$0.occlusionState.contains(.visible) } ?? false)
    }

    /// Planted-bug controls (COMMANDEM_LIVE_SNAPSHOT_PLANT=blank:<capture-name>[,...]).
    /// `blank:` blanks that one capture's window so the completeness check
    /// MUST turn red; a control that stays green means the check proves nothing.
    static func planted(_ key: String) -> Bool {
        (ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_PLANT"] ?? "")
            .split(separator: ",").contains { $0 == Substring(key) }
    }
    static var operationPlanOnly: Bool {
#if DEBUG
        OperationLiveFixture.active
#else
        false
#endif
    }
    // Internal fixed request; no provider/Profile/path payload is accepted.
    static let agentSetupRequest = Notification.Name("commandem.liveSnapshot.agentSetup")

    // Fixture-only assembled Saved Views verification. SOAK is required so
    // CommandemChat.start's existing central guard suppresses every provider.
    static var savedViewsOnly: Bool {
        enabled && LiveSoak.enabled
            && ProcessInfo.processInfo.environment["COMMANDEM_SAVED_VIEWS_ONLY"] == "1"
            && ProcessInfo.processInfo.environment["COMMANDEM_SUPPORT_DIR"] != nil
    }

    @MainActor static func savedViewFixture() -> ProjectSavedView {
        // Mission 662: the primary pane also carries a chat tab and a file
        // tab (tab 2 selected); the secondary records an explicit empty tab
        // list, which is what capture produces for a pane with one chat.
        let baseline = ProjectSavedView(name: "Build + review", primary: .init(project: "Data Pipeline", tab: ProjectDetailView.Tab.chat.rawValue,
            chat: .init(agent: "codex", account: "default", model: "gpt-6.1-sol", effort: "high", mode: "plan"),
            extraTabs: [.chat(.init(agent: "claude", account: "default", model: "opus",
                                    effort: "high", mode: "default")),
                        .file(project: "Data Pipeline", path: "README.md")],
            selectedTab: 1),
            secondary: .init(project: "Data Pipeline", tab: ProjectDetailView.Tab.chat.rawValue,
                chat: .init(agent: "claude", account: "default", model: "opus", effort: "high", mode: "default"),
                extraTabs: [], selectedTab: 0),
            vertical: false, fraction: 0.55, followsSelection: true)
#if DEBUG
        if ChatTabRedesignMode(rawValue: ProcessInfo.processInfo.environment["COMMANDEM_CHAT_TAB_REDESIGN_CAPTURE"] ?? "") != nil {
            return chatTabRedesignSavedView(baseline)
        }
#endif
        return baseline
    }

#if DEBUG
    enum ChatTabRedesignMode: String {
        case normal, iconsOnly = "icons-only"
        var usesIconsOnly: Bool { self == .iconsOnly }
    }

    /// Fixed data addition to the existing saved-view fixture, never a payload.
    static func chatTabRedesignSavedView(_ baseline: ProjectSavedView) -> ProjectSavedView {
        var view = baseline
        var extra = view.primary.extraTabs ?? []
        extra.insert(.chat(.init(agent: "codex", account: "default", model: "gpt-5.1-codex",
                                 effort: "high", mode: "plan")), at: 0)
        view.primary.extraTabs = extra
        view.primary.selectedTab = 0
        return view
    }

    // DEBUG fixture-only observations of this process's exact project roots.
    @MainActor private static func combinedNodes(_ window: NSWindow) throws -> [NSObject] {
        guard let root = window.contentView, root.window === window, window.isVisible else {
            throw setupCaptureFailure("combined window detached")
        }
        return try setupNodes(root)
    }
    @MainActor private static func combinedID(_ node: NSObject) -> String? {
        setupSelectorText(node, "accessibilityIdentifier")
            ?? (node.accessibilityAttributeValue(.identifier) as? String)
    }
    @MainActor private static func combinedVisible(_ node: NSObject, _ window: NSWindow) -> Bool {
        guard let root = window.contentView else { return false }
        let frame: NSRect?
        if let view = node as? NSView {
            guard view.window === window, !view.isHiddenOrHasHiddenAncestor else { return false }
            frame = window.convertToScreen(view.convert(view.bounds, to: nil))
        } else if let ax = node as? any NSAccessibilityProtocol { frame = ax.accessibilityFrame() }
        else { let ax: AnyObject = node; frame = ax.accessibilityFrame?() }
        let bounds = window.convertToScreen(root.convert(root.bounds, to: nil))
        guard let frame, [frame.minX, frame.minY, frame.width, frame.height].allSatisfy({ $0.isFinite }),
              frame.width > 0, frame.height > 0 else { return false }
        let clipped = bounds.intersection(frame)
        return !clipped.isNull && clipped.width > 0 && clipped.height > 0
    }
    @MainActor private static func combinedProjectNodes(_ window: NSWindow, _ project: String,
        secondary: Bool = false) throws -> [NSObject] {
        let all = try combinedNodes(window)
        let id = "combined.project.detail." + ChatRegistry.storageKey(for: project, secondary: secondary)
        let roots = all.filter { combinedID($0) == id && combinedVisible($0, window) }
        guard roots.count == 1, let root = roots.first else { return [] }
        return all.filter { node in
            var current: NSObject? = node, seen = Set<ObjectIdentifier>()
            for _ in 0..<64 {
                guard let item = current, seen.insert(ObjectIdentifier(item)).inserted else { return false }
                if item === root { return true }
                current = ((item as? any NSAccessibilityProtocol)?.accessibilityParent() as? NSObject)
                    ?? (item.accessibilityAttributeValue(.parent) as? NSObject) ?? (item as? NSView)?.superview
            }
            return false // Unknown ancestry is never another pane's evidence.
        }
    }
    @MainActor private static func combinedLoading(_ nodes: [NSObject], _ window: NSWindow) -> Bool {
        nodes.contains { combinedVisible($0, window) && (setupRole($0) == .progressIndicator
            || setupTexts($0).contains { $0.localizedCaseInsensitiveContains("Loading") }) }
    }
    @MainActor private static func combinedOverviewCards(_ window: NSWindow,
        project: String = "Data Pipeline", secondary: Bool = false) throws -> Bool {
        let nodes = try combinedProjectNodes(window, project, secondary: secondary)
        func matches(_ id: String) -> [NSObject] {
            nodes.filter { combinedID($0) == id && combinedVisible($0, window) }
        }
        let tokens = matches("combined.overview.tile.tokens")
        return !combinedLoading(nodes, window) && matches("project.dashboard.region").count == 1
            && matches("combined.overview.agents").count == 1 && tokens.count == 1
            && setupRole(tokens[0]) == .button
            && setupTexts(tokens[0]).contains(where: { $0.hasPrefix("Tokens, 30 days:") })
            && !setupTexts(tokens[0]).contains(where: { $0.localizedCaseInsensitiveContains("Loading") })
    }

    /// Data admission only; provenance remains the outer actual-CLI receipt.
    static func combinedRealProjects(from bytes: Data) throws -> [CommandemProject] {
        guard !bytes.isEmpty, bytes.count <= 65536 else { throw setupCaptureFailure("real-projects size") }
        let projects = try JSONDecoder().decode([CommandemProject].self, from: bytes)
        guard projects.count == 2, Set(projects.map(\.name)).count == 2,
              projects.filter({ $0.name == "Commandem" }).count == 1,
              projects.filter({ $0.name != "Commandem" && $0.bucket == "quiet" }).count == 1,
              projects.allSatisfy({ !$0.name.isEmpty && !$0.name.contains("\0")
                  && $0.workingDir.hasPrefix("/") && !$0.workingDir.contains("\0") }) else {
            throw setupCaptureFailure("expected Commandem plus one exact quiet project")
        }
        return projects
    }

    @MainActor private static func captureCombinedRealOverview(model: CommandemModel,
        root: URL, window: NSWindow, cli: String) async throws {
        let input = root.appendingPathComponent("real-projects.json")
        let fd = open(input.path, O_RDONLY | O_NONBLOCK | O_NOFOLLOW)
        guard fd >= 0 else { throw setupCaptureFailure("real-projects missing") }
        let file = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
        defer { try? file.close() }
        var info = stat()
        guard fstat(fd, &info) == 0, (info.st_mode & S_IFMT) == S_IFREG,
              info.st_uid == getuid(), info.st_nlink == 1, (info.st_mode & 0o777) == 0o600,
              info.st_size > 0, info.st_size <= 65536,
              let bytes = try file.read(upToCount: 65537), bytes.count == Int(info.st_size) else {
            throw setupCaptureFailure("real-projects unsafe or oversized")
        }
        let projects = try combinedRealProjects(from: bytes)
        let deadline = ProcessInfo.processInfo.systemUptime + 230
        var rows: [[String: String]] = []
        func record(_ project: String, _ check: String, _ status: String, _ detail: String = "") {
            let row = ["project": project, "check": check, "status": status, "detail": detail]
            rows.append(row)
            if let data = try? JSONSerialization.data(withJSONObject: row, options: [.sortedKeys]),
               let text = String(data: data, encoding: .utf8) { log("COMBINED_REAL_MATRIX " + text) }
        }
        func wait(_ reason: String, _ predicate: () throws -> Bool) async throws {
            let until = min(deadline, ProcessInfo.processInfo.systemUptime + 30)
            while try !predicate() {
                guard ProcessInfo.processInfo.systemUptime < until else {
                    throw setupCaptureFailure("combined timeout: " + reason)
                }
                try await Task.sleep(nanoseconds: 50_000_000)
            }
        }
        func settle(_ seconds: Double) async throws {
            try await Task.sleep(nanoseconds: UInt64(seconds * 1_000_000_000))
        }
        func scoped(_ name: String) throws -> Bool {
            guard mainWindow() === window else { return false }
            return try !combinedProjectNodes(window, name).isEmpty
        }
        func overview(_ project: String) async throws {
            model.pendingWindowCommand = WorkPane.closeCommand
            try await settle(0.15)
            model.pendingWindowCommand = "tab:" + ProjectDetailView.Tab.overview.rawValue
            try await wait("real cards for " + project) {
                try scoped(project) && ChatRegistry.shared.viewState(for: project).tab == .overview
                    && combinedOverviewCards(window, project: project)
            }
        }
        func shot(_ name: String) throws {
            guard ProcessInfo.processInfo.systemUptime < deadline else {
                throw setupCaptureFailure("combined overall bound")
            }
            let before = outcomes.count
            capture(name, window: window)
            guard outcomes.count == before + 1, let result = outcomes.last, result.name == name,
                  result.source != "none", result.fraction >= WindowSelfCapture.completenessFloor else {
                throw setupCaptureFailure("combined incomplete image: " + name)
            }
        }
        // Close only the observed saved-view fixture's own secondary pane.
        if try !combinedProjectNodes(window, "Data Pipeline", secondary: true).isEmpty {
            model.pendingWindowCommand = "toggleSecondPane"
            try await wait("second pane closed") {
                try combinedProjectNodes(window, "Data Pipeline", secondary: true).isEmpty
            }
        }
        model.projects = projects
        model.commandemPath = cli
        for (index, project) in projects.sorted(by: { $0.name == "Commandem" && $1.name != "Commandem" }).enumerated() {
            let name = project.name, prefix = "live-combined-real-\(index)"
            model.navigate(to: name, reason: "private combined capture")
            try await wait("exact project") { try scoped(name) }
            try await overview(name)
            try shot(prefix + "-overview")
            record(name, "cards-tokens-agents", "OBSERVED", "Actual mounted cards; token Loading rejected")
            record(name, "initial-loading", "UNVERIFIED", "No artificial delay or fixture reply injected")
            for (route, id) in [("diff", "tile.uncommitted"), ("missions", "missions"),
                                 ("news", "news"), ("chat", "chat"), ("usage", "tile.tokens")] {
                try await overview(name)
                let matches = try combinedProjectNodes(window, name).filter {
                    combinedID($0) == "combined.overview." + id && setupRole($0) == .button
                }
                let candidates = route == "chat" ? matches.filter { combinedVisible($0, window) } : matches
                guard (route == "chat" ? !candidates.isEmpty : candidates.count == 1),
                      let button = candidates.first else {
                    record(name, route, matches.isEmpty ? "UNAVAILABLE" : "UNVERIFIED",
                        route == "chat" ? "No visible scoped Chat action" : "Actual control missing or ambiguous"); continue
                }
                guard combinedVisible(button, window) else {
                    record(name, route, "UNVERIFIED", "Actual control lies outside visible viewport"); continue
                }
                try pressSetupButton(button, in: window)
                if route == "usage" {
                    try await wait("Usage pane terminal presentation") {
                        let nodes = try combinedNodes(window)
                        return try scoped(name) && LiveSnapshotPaneChecks.paneIsUp(window)
                            && !combinedLoading(nodes, window)
                            && nodes.contains { setupTexts($0).contains("Usage") }
                    }
                    try await settle(0.5)
                    try shot(prefix + "-usage")
                    record(name, route, "PANE_OBSERVED", "Actual Tokens button pressed")
                    record(name, "usage-real-data-scope", "UNVERIFIED", "Provider/account/source/loaded data needs independent source join")
                } else {
                    try await wait("destination " + route) {
                        guard try scoped(name) else { return false }
                        let tab = ChatRegistry.shared.viewState(for: name).tab
                        if route == "diff" { return tab == .diff }
                        if route == "chat" { return tab == .chat }
                        let raw = UserDefaults.standard.string(forKey: RoadmapTabPrefs.perProjectKey) ?? ""
                        return tab == .roadmap && RoadmapTabPrefs.rawSubTab(for: name, mapRaw: raw) == route
                    }
                    try await settle(0.4)
                    try shot(prefix + "-" + route)
                    record(name, route, "ROUTE_OBSERVED", route == "chat"
                        ? "First visible project-scoped Chat action; exact lane NOT proved"
                        : "Actual control and exact project/tab; document data separately reviewed")
                }
            }
            try await overview(name)
            // Arrange the existing secondary Overview state, then exercise the
            // normal pane toggle. This is not a claim of a tab-button click.
            ChatRegistry.shared.viewState(for: name, secondary: true).tab = .overview
            if try combinedProjectNodes(window, name, secondary: true).isEmpty {
                model.pendingWindowCommand = "toggleSecondPane"
            }
            var stableSince: TimeInterval? = nil
            try await wait("second pane mounted and settled") {
                let own = try combinedProjectNodes(window, name, secondary: true)
                var ready = own.count > 1 && !combinedLoading(own, window)
                if ChatRegistry.shared.viewState(for: name, secondary: true).tab == .overview {
                    ready = try ready && combinedOverviewCards(window, project: name, secondary: true)
                }
                if !ready { stableSince = nil; return false }
                let now = ProcessInfo.processInfo.systemUptime
                if stableSince == nil { stableSince = now }
                return now - (stableSince ?? now) >= 0.5
            }
            try shot(prefix + "-second-pane")
            record(name, "second-pane", "PANE_OBSERVED", "Own secondary Overview root/cards; no Loading sampled for 0.5s; tab state arranged before native toggle")
            model.pendingWindowCommand = "toggleSecondPane"
            try await wait("second pane closed") { try combinedProjectNodes(window, name, secondary: true).isEmpty }
            try await overview(name)
        }
        let output = root.appendingPathComponent("captures/combined-real-matrix.json")
        let result: [String: Any] = ["schema": 1, "rows": rows,
            "input_sha256_required_in_outer_receipt": true, "all_requirements_passed": false]
        let data = try JSONSerialization.data(withJSONObject: result, options: [.prettyPrinted, .sortedKeys])
        try data.write(to: output, options: .withoutOverwriting)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: output.path)
    }

    /// Executes only in the normal assembled saved-views window; its existing
    /// service-suppression branch remains in force throughout this fixture.
    @MainActor
    private static func captureChatTabRedesign(model: CommandemModel) async throws {
        enum Failure: Error { case admission, unavailable, capture }
        let env = ProcessInfo.processInfo.environment
        guard savedViewsOnly,
              let mode = ChatTabRedesignMode(rawValue: env["COMMANDEM_CHAT_TAB_REDESIGN_CAPTURE"] ?? ""),
              let home = env["HOME"], home == env["CFFIXED_USER_HOME"], home == NSHomeDirectory(),
              let bundleID = HarnessPrefsIsolation.applicationBundle.bundleIdentifier,
              bundleID.hasPrefix("org.commandem.fixture.chat-tabs."),
              (env["COMMANDEM_COMBINED_REAL_OVERVIEW_CAPTURE"] == nil
                || (env["COMMANDEM_COMBINED_REAL_OVERVIEW_CAPTURE"] == "1" && mode == .normal)),
              env["COMMANDEM_LIVE_SNAPSHOT_ALLOW_INCOMPLETE"] == nil,
              env["POLARIS_LIVE_SNAPSHOT_ALLOW_INCOMPLETE"] == nil else { throw Failure.admission }
        let homeURL = URL(fileURLWithPath: home, isDirectory: true)
        let root = homeURL.deletingLastPathComponent()
        let cli = homeURL.appendingPathComponent("go/bin/commandem").path
        let workspace = root.appendingPathComponent("workspace/Data Pipeline").path
        guard homeURL.lastPathComponent == "home",
              homeURL.resolvingSymlinksInPath().path == home,
              env["COMMANDEM_HOME"] == root.appendingPathComponent("go-state").path,
              env["COMMANDEM_SUPPORT_DIR"] == root.appendingPathComponent("go-state").path,
              env["COMMANDEM_LIVE_SNAPSHOT"] == root.appendingPathComponent("captures").path,
              HarnessPrefsIsolation.applicationBundle.bundleURL.path == root.appendingPathComponent("ChatTabsFixture.app").path,
              CommandemExec.commandemBinaryPath(home: home, environment: env) == cli,
              FileManager.default.isExecutableFile(atPath: cli) else { throw Failure.admission }
        // Caller independently pins owner/modes/bytes/resources and the fixed
        // private registry. These fixed checks never claim a same-UID sandbox.
        func wait(_ predicate: () -> Bool) async throws {
            let deadline = ProcessInfo.processInfo.systemUptime + 12
            while !predicate() {
                guard ProcessInfo.processInfo.systemUptime < deadline else { throw Failure.unavailable }
                try await Task.sleep(nanoseconds: 50_000_000)
            }
        }
        func descendants<T: NSView>(_ type: T.Type, in view: NSView) -> [T] {
            var pending = [view], result: [T] = [], count = 0
            while let next = pending.popLast() {
                count += 1
                guard count <= 4096 else { return [] }
                if let match = next as? T { result.append(match) }
                pending.append(contentsOf: next.subviews)
            }
            return result
        }
        // Observe the existing service-suppression startup, rather than merely
        // infer it from a flag. Do not start a stream or request permissions.
        try await wait { model.commandemPath == "/usr/bin/false"
            && model.projects.contains { $0.name == "Data Pipeline" } && mainWindow() != nil }
        let projectData = try JSONSerialization.data(withJSONObject: [
            "name": "Data Pipeline", "working_dir": workspace,
            "is_periodic": false, "bucket": "quiet"
        ])
        let project = try JSONDecoder().decode(CommandemProject.self, from: projectData)
        let previousProjects = model.projects, previousCLI = model.commandemPath
        defer { model.commandemPath = previousCLI; model.projects = previousProjects }
        model.projects = [project] // Fixed private presentation data, not owner registry.
        model.pendingWindowCommand = "savedViewsFixture"
        let pane = ChatRegistry.storageKey(for: "Data Pipeline")
        try await wait {
            guard let window = mainWindow(), let content = window.contentView else { return false }
            let bars = descendants(ChatTabBarContainerView.self, in: content).filter { $0.bar.paneKey == pane }
            guard bars.count == 1, let bar = bars.first?.bar else { return false }
            let chats = bar.items.filter { $0.filePath == nil }
            return bar.iconsOnly == mode.usesIconsOnly && bar.items.count == 4
                && chats.filter { $0.agent == "codex" }.count == 2
                && bar.items.filter { $0.filePath != nil }.count == 1
        }
        guard let window = mainWindow(), let content = window.contentView else { throw Failure.unavailable }
        let beforeCount = outcomes.count
        capture("live-chat-tab-redesign-duplicates-" + mode.rawValue, window: window)
        // The existing application services remain suppressed. Only this exact
        // private CLI is temporarily provided to the normal Overview loader.
        model.commandemPath = cli
        model.pendingWindowCommand = "tab:" + ProjectDetailView.Tab.overview.rawValue
        try await wait {
            guard model.commandemPath == cli,
                  model.projects.first?.workingDir == workspace,
                  window.contentView === content else { return false }
            return (try? combinedOverviewCards(window)) == true
        }
        capture("live-chat-tab-redesign-project-overview-" + mode.rawValue, window: window)
        model.pendingWindowCommand = "tab:" + ProjectDetailView.Tab.chat.rawValue
        let expected = ["live-chat-tab-redesign-duplicates-" + mode.rawValue,
                        "live-chat-tab-redesign-project-overview-" + mode.rawValue]
        let captured = Array(outcomes.dropFirst(beforeCount))
        guard captured.map(\.name) == expected,
              captured.allSatisfy({ $0.fraction >= WindowSelfCapture.completenessFloor && $0.source != "none" }) else {
            throw Failure.capture
        }
        log("chat-tab-redesign: fixed private mode=\(mode.rawValue) duplicateAgent=true projectCards=true captures=2 providerStartPolicy=SOAK-suppressed")
        if env["COMMANDEM_COMBINED_REAL_OVERVIEW_CAPTURE"] == "1" {
            try await captureCombinedRealOverview(model: model, root: root, window: window, cli: cli)
        }
    }
#endif

    /// COMMANDEM_LIVE_SNAPSHOT_ONLY=plan-mount (Mission m-aa38f554): opens only the Plan pane on
    /// the 1,522-Mission fixture and reads the mount. Emits PLAN-IDLE-BASELINE (the same 20 ms
    /// tick loop for 4 s with nothing mounting, just before the open), PLAN-MOUNT (max gap),
    /// PLAN-MOUNT-SUM (sum of gaps over 50 ms), PLAN-DASH, and DASH-STRIP when the strip mounted.
    /// COMMANDEM_LIVE_SNAPSHOT_PLANT=plan-mount-block:<s> blocks main inside the mount and prints
    /// PLANTED only when the block actually ran. COMMANDEM_LIVE_SNAPSHOT_PLAN_COLLAPSED=1 collapses
    /// the dashboard through the harness prefs. Returns false when a requested plant never fired.
    @MainActor private static func capturePlanMount(model: CommandemModel) async -> Bool {
        func settle(_ seconds: Double) async { try? await Task.sleep(nanoseconds: UInt64(seconds * 1_000_000_000)) }
        func load() -> String {
            var l = [Double](repeating: 0, count: 3)
            return getloadavg(&l, 3) == 3 ? String(format: "%.1f/%.1f/%.1f", l[0], l[1], l[2]) : "unknown"
        }
        func f(_ v: Double) -> String { String(format: "%.3f", v) }
        let env = ProcessInfo.processInfo.environment
        let defaults = HarnessPrefs.store
        let previousView = defaults.object(forKey: "commandem.plan.view")
        let previousScope = defaults.object(forKey: "commandem.plan.scope")
        let previousCollapsed = defaults.object(forKey: "commandem.plan.dashboard.collapsed")
        defer {
            if let previousView { defaults.set(previousView, forKey: "commandem.plan.view") }
            else { defaults.removeObject(forKey: "commandem.plan.view") }
            if let previousScope { defaults.set(previousScope, forKey: "commandem.plan.scope") }
            else { defaults.removeObject(forKey: "commandem.plan.scope") }
            if let previousCollapsed { defaults.set(previousCollapsed, forKey: "commandem.plan.dashboard.collapsed") }
            else { defaults.removeObject(forKey: "commandem.plan.dashboard.collapsed") }
            RoadmapBoardView.harnessCards = nil
            PlanPollPolicy.assumeActive = false
            PlanMountProbe.armedBlock = nil
        }
        defaults.set("Table", forKey: "commandem.plan.view")
        defaults.set("all", forKey: "commandem.plan.scope")
        let collapsed = env["COMMANDEM_LIVE_SNAPSHOT_PLAN_COLLAPSED"] == "1"
        defaults.set(collapsed, forKey: "commandem.plan.dashboard.collapsed")
        RoadmapBoardView.harnessCards = PlanLoadFixture.missions()
        await settle(1.0)
        let baseLoad = load()
        let idle = await PlanMountProbe.measure(seconds: 4.0)
        log("PLAN-IDLE-BASELINE max main-thread gap \(f(idle.maxGap))s sum>50ms \(f(idle.sumOver))s in 4s, nothing mounting, load \(baseLoad) -> \(load())")
        let plant = PlanMountProbe.plantSeconds(env["COMMANDEM_LIVE_SNAPSHOT_PLANT"])
        PlanMountProbe.armedBlock = plant
        let mountLoad = load()
        let mountStart = Date().timeIntervalSince1970
        let guestLoad = mountLoad.split(separator: "/").first.map(String.init) ?? "unknown"
        log("PLAN-MOUNT-START epoch=\(mountStart) guest_load_1=\(guestLoad) guest_cores=\(ProcessInfo.processInfo.processorCount)")
        HarnessPhase.reset()
        model.pendingWindowCommand = WorkPane.plan.command
        let mount = await PlanMountProbe.measure(seconds: 4.0)
        // Phase timers and counts for THIS mount only (reset just before the open); inclusive and nested.
        log("PLAN-MOUNT-PHASES " + (HarnessPhase.summary().isEmpty ? "none recorded" : HarnessPhase.summary()))
        log("PLAN-MOUNT max main-thread gap \(f(mount.maxGap))s in 4s after open, fixture=1522, load \(mountLoad) -> \(load())")
        log("PLAN-MOUNT-SUM sum of gaps over 50ms \(f(mount.sumOver))s in 4s after open, ticks=\(mount.ticks)")
        let limitVerdict = PlanMountProbe.limitVerdict(gap: mount.maxGap, limit: PlanMountProbe.limitSeconds(env: env))
        log(limitVerdict.line)
        log("PLAN-DASH collapsed=\(collapsed ? 1 : 0)")
        if let strip = DashStripDiagnostics.mountedLine { log(strip) }
        var ok = true
        if limitVerdict.exceeded && !noActivate && env["COMMANDEM_PLAN_MOUNT_HOST_GATE"] != "1" { ok = false }
        if let plant {
            if let fired = PlanMountProbe.firedBlock {
                log("PLANTED plan-mount-block \(plant) (blocked main \(f(fired.actual))s inside the mount)")
            } else {
                log("PLANT NOT DELIVERED plan-mount-block \(plant): the Plan board body never ran the block")
                ok = false
            }
        }
        capture("live-16-plan-pane-default")
        model.pendingWindowCommand = WorkPane.closeCommand
        await settle(0.6)
        return ok
    }

    /// COMMANDEM_LIVE_SNAPSHOT_ONLY=probes: the assembled chat pane with the Probes chip, the chat-options
    /// overlay with and without a pane banner, and a pending probe notice above the composer.
    /// The jump-to-latest pill state: scrolls the mounted chat transcript away from the bottom
    /// and captures. A transcript too short to scroll is a counted precondition skip, which the
    /// VM gate fails on. COMMANDEM_LIVE_SNAPSHOT_ONLY=jump-pill runs just this state.
    @MainActor private static func captureJumpPill() async {
        func settle(_ seconds: Double) async { try? await Task.sleep(nanoseconds: UInt64(seconds * 1_000_000_000)) }
        func findScrollView(_ root: NSView) -> NSScrollView? {
            if let scroll = root as? NSScrollView, scroll.documentView is HoverTextView {
                return scroll
            }
            for subview in root.subviews {
                if let found = findScrollView(subview) { return found }
            }
            return nil
        }
        if let win = mainWindow(), let content = win.contentView,
           let scroll = findScrollView(content), let doc = scroll.documentView,
           doc.bounds.height > scroll.contentView.bounds.height + 48 {
            let target = NSPoint(x: 0, y: (doc.bounds.height - scroll.contentView.bounds.height) * 0.4)
            scroll.contentView.scroll(to: target)
            scroll.reflectScrolledClipView(scroll.contentView)
            await settle(0.5)   // the pill's own onScrolledUpChanged + SwiftUI re-render
            capture("live-07c-chat-jump-pill")
            // Restore: the user's real pane must not end this run
            // scrolled away from where they left it.
            scroll.contentView.scroll(to: NSPoint(x: 0, y: doc.bounds.height))
            scroll.reflectScrolledClipView(scroll.contentView)
            await settle(0.3)
        } else {
            // Skip WITHOUT recording (the project-switcher precedent
            // above, "MRU has <2 entries"): an absent precondition
            // (a short transcript, or AppKitTranscriptView disabled)
            // is a disclosed skip, not a captured-but-blank state --
            // recording it would count it toward the CAPTURE
            // SUMMARY's incomplete total and fail the run over a
            // state that was never attempted.
            skipPrecondition("live-07c-chat-jump-pill",
                             why: "no scrollable AppKit transcript found (short transcript or AppKitTranscriptView disabled)")
        }
    }

#if DEBUG
    /// COMMANDEM_LIVE_SNAPSHOT_ONLY=agy-picker: an Antigravity tab in the assembled window
    /// with a family catalog (base names; the effort picks the exact variant per turn).
    /// Captures the composer pill on Opus 5.5 at Medium, then the picker's REAL model
    /// entries (ChatProviderModels.models) with the variant each effort sends. A real NSMenu
    /// does not start tracking from this scripted context (the persona-picker precedent), so
    /// the list is shown as a popover over the window. Disclosed: not the NSMenu itself.
    /// The selector the turn would send is logged and checked; a mismatch fails the run.
    @MainActor private static func captureAntigravityPicker(model: CommandemModel) async -> Bool {
        func settle(_ seconds: Double) async { try? await Task.sleep(nanoseconds: UInt64(seconds * 1_000_000_000)) }
        let wire = #"{"agent":"antigravity","models":["claude-opus-5-5-medium","claude-opus-5-5-high","gemini-4-pro"],"model_labels":{"claude-opus-5-5-medium":"Claude Opus 5.5 (Medium)","claude-opus-5-5-high":"Claude Opus 5.5 (High)","gemini-4-pro":"Gemini 4 Pro"},"model_families":[{"id":"claude-opus-5-5","label":"Claude Opus 5.5","variants":{"medium":"claude-opus-5-5-medium","high":"claude-opus-5-5-high"},"choices":{"medium":{"selector":"claude-opus-5-5-medium","requested_effort":"medium","applied_effort":"medium"},"high":{"selector":"claude-opus-5-5-high","requested_effort":"high","applied_effort":"high"},"low":{"selector":"claude-opus-5-5-medium","requested_effort":"low","applied_effort":"medium"},"default":{"selector":"claude-opus-5-5-medium","applied_effort":"medium"}}},{"id":"gemini-4-pro","label":"Gemini 4 Pro","variants":{"":"gemini-4-pro"},"choices":{"default":{"selector":"gemini-4-pro"}}}],"catalog_status":"available","catalog_text":"Fixture family catalog"}"#
        guard AntigravityCatalogState.shared.accept(Data(wire.utf8)) else {
            log("agy-picker: FAIL fixture catalog rejected"); return false
        }
        guard let name = model.projects.first?.name else {
            skipPrecondition("live-agy-picker", why: "no project registered"); return true
        }
        model.navigate(to: name)
        let pane = ChatRegistry.storageKey(for: name)
        let tabID = ChatTabStore.addTab(to: pane).selected
        let key = ChatRegistry.chatTabKey(paneKey: pane, tab: tabID)
        let vs = ChatRegistry.shared.viewState(project: name, key: key)
        vs.chatAgent = "antigravity"
        vs.chatModel = "claude-opus-5-5"
        vs.chatEffort = "medium"
        let c = ChatRegistry.shared.chat(project: name, key: key, agent: "antigravity")
        c.connected = true
        c.lastError = nil
        ChatRegistry.shared.viewState(for: name).tab = .chat
        await settle(2.5)
        capture("live-agy-1-pill-base-name")
        let families = AntigravityCatalogState.shared.families(for: "default")
        var ok = true
        var rows: [(label: String, detail: String, checked: Bool)] = []
        for id in ChatProviderModels.models(for: "antigravity", selected: vs.chatModel) {
            let fam = families.first(where: { $0.id == id })
            let label = id == "default" ? "Antigravity's default" : (fam?.label ?? id)
            var detail = ""
            if let fam {
                let efforts = ["low", "medium", "high"].filter { fam.choices?[$0] != nil }
                detail = efforts.map { e in
                    let sel = AntigravityTurnModel.payload(families: families, model: id, effort: e)?["selector"] ?? "?"
                    return "\(e): \(sel)"
                }.joined(separator: ", ")
            }
            rows.append((label, detail, id == vs.chatModel))
        }
        let ids = ChatProviderModels.models(for: "antigravity", selected: vs.chatModel)
        if ids.contains(where: { $0.hasSuffix("-medium") || $0.hasSuffix("-high") }) {
            log("agy-picker: FAIL picker lists effort variants as models: \(ids)"); ok = false
        }
        let sent = AntigravityTurnModel.payload(families: families, model: vs.chatModel, effort: vs.chatEffort)
        log("agy-picker: models=\(ids) turn=\(sent ?? [:])")
        if sent?["selector"] != "claude-opus-5-5-medium" { log("agy-picker: FAIL selector"); ok = false }
        if let win = mainWindow(), let cv = win.contentView {
            let list = VStack(alignment: .leading, spacing: 0) {
                Text("Model (Effort: Medium)").font(.system(size: 11, weight: .semibold)).foregroundStyle(.secondary)
                    .padding(.horizontal, 12).padding(.vertical, 6)
                ForEach(Array(rows.enumerated()), id: \.offset) { _, r in
                    VStack(alignment: .leading, spacing: 1) {
                        HStack(spacing: 6) {
                            Text(r.checked ? "\u{2713}" : " ").frame(width: 12)
                            Text(r.label)
                            Spacer(minLength: 0)
                        }.font(.system(size: 13))
                        if !r.detail.isEmpty {
                            Text(r.detail).font(.system(size: 10)).foregroundStyle(.secondary).padding(.leading, 18)
                        }
                    }.padding(.horizontal, 10).padding(.vertical, 3)
                }
            }.frame(width: 380).padding(.vertical, 6)
            let popover = NSPopover()
            popover.behavior = .applicationDefined
            popover.contentViewController = NSHostingController(rootView: list)
            popover.show(relativeTo: NSRect(x: 330, y: 80, width: 1, height: 1), of: cv, preferredEdge: .maxY)
            await settle(1.0)
            if let pw = NSApp.windows.first(where: { $0.isVisible && String(describing: type(of: $0)).contains("Popover") }) {
                capture("live-agy-2-picker", window: pw)
            } else {
                log("agy-picker: FAIL popover window not found"); ok = false
            }
            popover.close()
        }
        _ = ChatTabStore.closeTab(tabID, in: pane)
        ChatRegistry.shared.closeChatTab(namespace: key)
        await settle(0.5)
        log("agy-picker: " + (ok ? "PASS" : "FAIL"))
        return ok
    }

    /// COMMANDEM_LIVE_SNAPSHOT_ONLY=greeting-bubble: the Admiral launch greeting in the
    /// assembled window, pinned past its normal 7 s. Fails unless, at 8 s, the bubble is
    /// wider than 120 pt, its text is non-empty, the text frame sits inside the bubble, and
    /// the popover sits inside the main window. Red control:
    /// COMMANDEM_LIVE_SNAPSHOT_PLANT=greeting-zero-width (the old squeezed-to-zero failure).
    @MainActor private static func captureGreetingBubble() async -> Bool {
        func settle(_ seconds: Double) async { try? await Task.sleep(nanoseconds: UInt64(seconds * 1_000_000_000)) }
        let store = AdmiralLaunchGreetingStore.shared
        store.visibleFor = nil
        let report = AdmiralLaunchReport(outcome: .online(restored: 5, expected: 6), pendingWakes: 1, ownerSteps: 1)
        store.show(report)
        await settle(8.0)
        var ok = true
        func fail(_ why: String) { log("greeting-bubble: FAIL \(why)"); ok = false }
        if store.bubble == nil { fail("bubble gone after 8 s (pin not honored)") }
        let bubble = AdmiralLaunchBubble.measuredBubble
        let text = AdmiralLaunchBubble.measuredText
        log("greeting-bubble: bubble=\(NSStringFromRect(bubble)) text=\(NSStringFromRect(text)) greeting=\"\(report.greeting)\" plant=\(AdmiralLaunchBubble.plantZeroWidth)")
        if bubble.width <= 120 { fail("bubble width \(bubble.width) <= 120") }
        if report.greeting.isEmpty { fail("empty text") }
        if text.width <= 0 || !bubble.insetBy(dx: -0.5, dy: -0.5).contains(text) { fail("text frame outside the bubble") }
        let pw = NSApp.windows.first(where: { $0.isVisible && String(describing: type(of: $0)).contains("Popover") })
        if let pw, let main = mainWindow() {
            log("greeting-bubble: popover=\(NSStringFromRect(pw.frame)) window=\(NSStringFromRect(main.frame))")
            if !main.frame.contains(pw.frame) { fail("popover outside the window") }
            capture("live-greeting-bubble-window")
            capture("live-greeting-bubble", window: pw)
        } else {
            fail("popover window not found")
            capture("live-greeting-bubble-window")
        }
        store.dismiss()
        store.visibleFor = .seconds(7)
        await settle(0.5)
        log("greeting-bubble: " + (ok ? "PASS" : "FAIL"))
        return ok
    }

#endif

    /// COMMANDEM_LIVE_SNAPSHOT_ONLY=chat-tab-strip (Mission m-d150d87d, owner 2026-12-05): the
    /// assembled window with 24 chat tabs. Asserts on the REAL strip: tabs shrink to icon-only
    /// (selected keeps its close button), and the viewport of the scrolling tab row ends before the
    /// fixed trailing slot (search chevron and "+"), so no tab is drawn under them. Opens the tabs
    /// on the chattiest project and closes them again. Any failed assertion exits non-zero.
#if DEBUG
    @MainActor private static func captureChatTabStrip(model: CommandemModel) async -> Bool {
        func settle(_ seconds: Double) async { try? await Task.sleep(nanoseconds: UInt64(seconds * 1_000_000_000)) }
        func bars(in root: NSView) -> [ChatTabBarContainerView] {
            var pending = [root], found: [ChatTabBarContainerView] = [], count = 0
            while let next = pending.popLast() {
                count += 1
                guard count <= 8192 else { return [] }
                if let match = next as? ChatTabBarContainerView { found.append(match) }
                pending.append(contentsOf: next.subviews)
            }
            return found
        }
        guard let name = model.projects.map(\.name).max(by: { a, b in
            (ChatRegistry.shared.existingChat(for: a)?.messages.count ?? 0)
                < (ChatRegistry.shared.existingChat(for: b)?.messages.count ?? 0) }) else {
            log("chat-tab-strip: no project"); return false
        }
        model.navigate(to: name)
        ChatRegistry.shared.viewState(for: name).tab = .chat
        await settle(2.0)
        let pane = ChatRegistry.storageKey(for: name)
        let before = ChatTabStore.state(for: pane)
        var opened: [Int] = []
        // Baseline with the pane's own tabs: the strip's pill as main draws it.
        capture("live-chat-tab-strip-0-baseline")
        for _ in 0..<2 { opened.append(ChatTabStore.addTab(to: pane).selected) }
        await settle(1.5)
        capture("live-chat-tab-strip-1-three-tabs")
        for _ in 0..<22 { opened.append(ChatTabStore.addTab(to: pane).selected) }
        defer {
            for id in opened { _ = ChatTabStore.closeTab(id, in: pane) }
            ChatTabStore.select(before.selected, in: pane)
        }
        await settle(2.5)
        guard let window = mainWindow(), let content = window.contentView,
              let container = bars(in: content).first(where: { $0.bar.paneKey == pane }) else {
            log("chat-tab-strip: FAIL strip not found for pane \(pane)"); return false
        }
        capture("live-chat-tab-strip-24", window: window)
        var ok = true
        func check(_ condition: Bool, _ what: String) {
            log("chat-tab-strip: " + (condition ? "PASS " : "FAIL ") + what)
            if !condition { ok = false }
        }
        let chips = container.bar.arrangedSubviews.compactMap { $0 as? ChatTabChipView }
        check(chips.count >= 24, "strip hosts \(chips.count) tabs")
        let slot = container.overflowButtonFrameForTesting.union(container.addButtonFrameForTesting)
        check(container.scrollViewFrameForTesting.maxX <= slot.minX + 0.01,
              "scrolling viewport \(container.scrollViewFrameForTesting) ends before the trailing slot \(slot)")
        let visible = container.scrollViewFrameForTesting
        var drawnUnderSlot = 0
        for chip in chips {
            let drawn = container.convert(chip.frame, from: container.bar).intersection(visible)
            if !drawn.isNull, drawn.width > 0, drawn.intersects(slot) { drawnUnderSlot += 1 }
        }
        check(drawnUnderSlot == 0, "no tab is drawn under the trailing slot (\(drawnUnderSlot) overlap)")
        let selected = chips.first { $0.item.id == container.bar.selectedID }
        let narrowOthers = chips.filter { $0.item.id != container.bar.selectedID }
        check(narrowOthers.allSatisfy { $0.frame.width >= ChatTabWidthPlan.iconOnlyWidth - 0.5 },
              "every tab keeps at least the icon-only width")
        check(narrowOthers.contains { $0.narrowForTesting && $0.titleHiddenForTesting },
              "crowded tabs are icon-only (caption hidden)")
        if let selected {
            check((selected.closeAlphaForTesting ?? 0) > 0.4 && selected.identityAlphaForTesting == 1
                  && selected.frame.width >= ChatTabWidthPlan.selectedIconOnlyWidth - 0.5,
                  "selected tab keeps its icon and close button")
        } else { check(false, "selected tab present") }
        // A selected tab in the MIDDLE of the overflowing strip must sit clear of the
        // edge fades, close button included.
        ChatTabStore.select(opened[12], in: pane)
        await settle(2.0)
        capture("live-chat-tab-strip-2-middle-selected", window: window)
        if let mid = chips.first(where: { $0.item.id == container.bar.selectedID }) ?? container.bar.arrangedSubviews
            .compactMap({ $0 as? ChatTabChipView }).first(where: { $0.item.id == container.bar.selectedID }),
           let closeFrame = mid.closeFrameForTesting {
            let close = container.convert(closeFrame, from: mid)
            let fades = container.visibleFadeFramesForTesting
            check(container.scrollViewFrameForTesting.contains(close)
                  && !fades.contains { $0.intersects(close) },
                  "selected tab's close \(close) is inside the viewport and clear of fades \(fades)")
        } else { check(false, "mid-selected tab and its close button present") }
        return ok
    }
#endif

    @MainActor private static func captureProbes(model: CommandemModel) async {
        func settle(_ seconds: Double) async { try? await Task.sleep(nanoseconds: UInt64(seconds * 1_000_000_000)) }
        guard let name = model.projects.map(\.name).max(by: { a, b in
            (ChatRegistry.shared.existingChat(for: a)?.messages.count ?? 0)
                < (ChatRegistry.shared.existingChat(for: b)?.messages.count ?? 0) }) else { return }
        model.navigate(to: name)
        ChatRegistry.shared.viewState(for: name).tab = .chat
        await settle(2.5)
        let chat = ChatRegistry.shared.chat(for: name)
        log("probes-live: project=\(name) observeBannerDismissed=\(ObserveBannerDismissals.isDismissed(name))")
        capture("live-probes-1-composer-chip")
        chat.interruptedNotice = true
        await settle(1.0)
        capture("live-probes-2-options-with-pane-banner")
        chat.interruptedNotice = false
        chat.probeNotice = ProbeNotice(kind: .transientRetry,
                                       state: .pending(deadline: Date().addingTimeInterval(600)), attempt: 2)
        await settle(1.0)
        capture("live-probes-3-pending-notice")
        chat.probeNotice = nil
        await settle(0.3)
    }

#if DEBUG
    // MARK: Attention feedback (COMMANDEM_LIVE_SNAPSHOT_ONLY=attention-feedback)

    @MainActor private static func allViews(_ root: NSView) -> [NSView] {
        [root] + root.subviews.flatMap { allViews($0) }
    }

    @MainActor private static func click(at windowPoint: NSPoint, in window: NSWindow) {
        let t = ProcessInfo.processInfo.systemUptime
        guard let down = NSEvent.mouseEvent(with: .leftMouseDown, location: windowPoint, modifierFlags: [],
                timestamp: t, windowNumber: window.windowNumber, context: nil, eventNumber: 0, clickCount: 1, pressure: 1),
              let up = NSEvent.mouseEvent(with: .leftMouseUp, location: windowPoint, modifierFlags: [],
                timestamp: t + 0.01, windowNumber: window.windowNumber, context: nil, eventNumber: 1, clickCount: 1, pressure: 0)
        else { return }
        window.sendEvent(down)
        window.sendEvent(up)
    }

    /// The real window in dark mode with a Needs you pill: click "Not for me" on the pill,
    /// then hover another turn and click "Should have flagged me" on its menu. The real Go
    /// recorder runs against the isolated COMMANDEM_SUPPORT_DIR; the corpus file and the
    /// acks verb are read back at the end.
    @MainActor private static func captureAttentionFeedback(model: CommandemModel) async -> Bool {
        guard let project = model.projects.first?.name, let window = mainWindow() else { return false }
        window.appearance = NSAppearance(named: .darkAqua)
        // The app resolves the INSTALLED CLI (~/go/bin), which predates this verb until the next
        // install from main. Point the recorder at the candidate build for this scenario only.
        let cli = ProcessInfo.processInfo.environment["COMMANDEM_LIVE_CLI"] ?? model.commandemPath
        AttentionFeedback.shared.runner = { args, stdin, _ in
            _ = await CommandemExec.capture(commandemPath: cli, args, stdin: stdin, timeout: 15)
        }
        model.navigate(to: project)
        ChatRegistry.shared.viewState(for: project).tab = .chat
        let chat = ChatRegistry.shared.chat(for: project)
        let ask = "Should I wait for you to create the App Store Connect record?"
        let asking = CommandemChat.ChatMessage(role: "assistant", text: "I need the record first. " + ask)
        let quiet = CommandemChat.ChatMessage(role: "assistant", text: "Meanwhile I will keep the build green and the branch rebased.")
        chat.messages = [CommandemChat.ChatMessage(role: "user", text: "Can you set up the release?"), asking, quiet]
        NeedsYouChatMarkers.shared.setMarkerForLiveScenario(project: project, anchor: NeedsYouAnchor.lastAsk, excerpt: ask)
        var found: HoverTextView?
        for _ in 0..<20 {
            try? await Task.sleep(for: .milliseconds(500))
            if let root = window.contentView, let v = allViews(root).compactMap({ $0 as? HoverTextView }).first, v.string.contains("keep the build green") {
                found = v; break
            }
        }
        guard let root = window.contentView, let htv = found, let blm = htv.layoutManager as? BubbleLayoutManager else {
            let kinds = window.contentView.map { allViews($0).filter { $0 is NSTextView }.map { "\(type(of: $0)):\(($0 as? NSTextView)?.string.count ?? 0)" } } ?? []
            log("attention: no transcript view with the fixture; text views=\(kinds) tab=\(ChatRegistry.shared.viewState(for: project).tab) msgs=\(chat.messages.count)")
            return false
        }
        htv.display()
        try? await Task.sleep(for: .seconds(1))
        capture("live-attention-pill-dark")
        guard let seg = blm.needsYouActionRect else { log("attention: the pill action was not painted"); return false }
        let segPoint = htv.convert(NSPoint(x: seg.midX, y: seg.midY), to: nil)
        let hit = window.contentView?.hitTest(window.contentView?.convert(segPoint, from: nil) ?? segPoint)
        log("attention: pill action rect=\(seg) window point=\(segPoint) hitTest=\(hit.map { String(describing: type(of: $0)) } ?? "nil") isTranscript=\(hit === htv) acked before=\(NeedsYouChatMarkers.shared.acknowledgedTurns.count)")
        click(at: segPoint, in: window)
        try? await Task.sleep(for: .seconds(1))
        log("attention: after click acked=\(NeedsYouChatMarkers.shared.acknowledgedTurns.count) chatIDs=\(chat.messages.map { $0.id.uuidString.prefix(4) }) asking=\(asking.id.uuidString.prefix(4))")
        let cleared = NeedsYouChatMarkers.shared.visibleMessage(for: project, session: chat.sessionID, in: chat.messages) == nil
        capture("live-attention-pill-cleared-dark")
        log("attention: Not for me clicked; pill cleared=\(cleared)")

        // Hover the quiet turn, then click "Should have flagged me" on its menu.
        guard let range = (htv.string as NSString).range(of: "keep the build green") as NSRange?, range.location != NSNotFound,
              let lm = htv.layoutManager, let tc = htv.textContainer else { return false }
        let glyphs = lm.glyphRange(forCharacterRange: range, actualCharacterRange: nil)
        let r = lm.boundingRect(forGlyphRange: glyphs, in: tc)
        let o = htv.textContainerOrigin
        let hover = htv.convert(NSPoint(x: r.midX + o.x, y: r.midY + o.y), to: nil)
        if let move = NSEvent.mouseEvent(with: .mouseMoved, location: hover, modifierFlags: [],
                timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: window.windowNumber,
                context: nil, eventNumber: 0, clickCount: 0, pressure: 0) {
            window.sendEvent(move)
            // A synthetic mouseMoved is not always routed to the tracking-area owner by
            // sendEvent; deliver it to the transcript view's own handler as well.
            htv.mouseMoved(with: move)
        }
        try? await Task.sleep(for: .milliseconds(600))
        capture("live-attention-turnmenu-dark")
        guard let button = allViews(root).first(where: { $0 is HoverBarButton && $0.toolTip == "Should have flagged me" }) else {
            log("attention: the turn menu has no Should have flagged me button"); return false
        }
        click(at: button.convert(NSPoint(x: button.bounds.midX, y: button.bounds.midY), to: nil), in: window)
        try? await Task.sleep(for: .seconds(1))
        let raised = NeedsYouChatMarkers.shared.visibleMessage(for: project, session: chat.sessionID, in: chat.messages) == quiet.id
        capture("live-attention-raised-dark")
        log("attention: Should have flagged me clicked; pill raised=\(raised)")

        // The real Go recorder wrote both verdicts; acks reads the dismissal back.
        try? await Task.sleep(for: .seconds(2))
        let support = ProcessInfo.processInfo.environment["COMMANDEM_SUPPORT_DIR"] ?? ""
        let corpus = (try? String(contentsOfFile: support + "/attention_feedback.jsonl", encoding: .utf8)) ?? ""
        let acks = await CommandemExec.capture(commandemPath: cli, ["attention-feedback", "acks", "--json"], timeout: 15).output
        let key = NeedsYouChatMarkers.turnKey(session: chat.sessionID, message: asking)
        let wrote = corpus.contains("\"label\":\"false_flag\"") && corpus.contains("\"label\":\"missed_ask\"")
        let persisted = acks.contains(key)
        log("attention: corpus has both labels=\(wrote) acks lists the dismissed turn=\(persisted) key=\(key)")
        return cleared && raised && wrote && persisted
    }

    /// COMMANDEM_LIVE_SNAPSHOT_ONLY=admiral-collapse: the real window with the Admiral panel at pane size
    /// and 26 waiting steps plus escalations. Starts collapsed (one line each); clicks each header and
    /// checks the capped list appears. Harness-only data; the real stores are only previewed.
    @MainActor private static func captureAdmiralCollapse(model: CommandemModel) async -> Bool {
        guard let project = model.projects.first?.name, let window = mainWindow() else { return false }
        window.appearance = NSAppearance(named: .darkAqua)
        model.navigate(to: project)
        model.pendingWindowCommand = AdmiralPanelState.sizeCommandPrefix + AdmiralPanelSize.strip.rawValue
        try? await Task.sleep(for: .seconds(3))
        // Preview AFTER the panel is open so the stores' own first polls cannot overwrite it.
        AdmiralStepsStore.shared.setQueueForPreview(AdmiralStepsSnapshotFixture.manyQueue)
        AdmiralStatusStore.shared.setPhaseForPreview(.loaded(AdmiralSnapshotCatalog.fixture))
        try? await Task.sleep(for: .seconds(2))
        // SwiftUI buttons inherit the panel's container identifier, so a header is found by its
        // accessibility label (its summary text). Its frame is read from the live accessibility tree.
        func label(_ n: NSObject) -> String { setupSelectorText(n, "accessibilityLabel") ?? "" }
        func header(_ prefix: String) -> NSRect? {
            guard let nodes = try? combinedNodes(window) else { return nil }
            for n in nodes where label(n).hasPrefix(prefix) {
                let ax: AnyObject = n
                let f: NSRect? = (n as? NSView).map { window.convertToScreen($0.convert($0.bounds, to: nil)) }
                    ?? (n as? any NSAccessibilityProtocol)?.accessibilityFrame() ?? ax.accessibilityFrame?()
                if let f, f.width > 0, f.height > 0 { return f }
            }
            return nil
        }
        func center(_ f: NSRect) -> NSPoint { let w = window.convertFromScreen(f); return NSPoint(x: w.midX, y: w.midY) }
        // The check must be able to FAIL: both headers must be fully ON SCREEN inside the window, and the
        // gap between them is the height the steps section takes. One line (about 22pt) means collapsed;
        // a list (160pt cap) opens it past 100pt. Forced-expanded sections fail the collapsed assertion.
        let screen = window.convertToScreen(window.contentView?.bounds ?? .zero)
        func onScreen(_ f: NSRect) -> Bool { screen.contains(f) }
        var steps = header("26 steps waiting"), esc = header("2 escalations")
        for _ in 0..<10 where steps == nil || esc == nil {
            try? await Task.sleep(for: .milliseconds(500)); steps = header("26 steps waiting"); esc = header("2 escalations")
        }
        guard let s0 = steps, let e0 = esc else { log("admiral collapse: headers not found"); return false }
        let gap0 = abs(s0.minY - e0.minY)
        log("admiral collapse: collapsed steps=\(s0) esc=\(e0) gap=\(gap0) onScreen=\(onScreen(s0) && onScreen(e0))")
        capture("live-admiral-collapsed-dark")
        let collapsedOK = onScreen(s0) && onScreen(e0) && gap0 <= 40
        click(at: center(s0), in: window)
        try? await Task.sleep(for: .seconds(1))
        guard let s1 = header("26 steps waiting"), let e1 = header("2 escalations") else { log("admiral collapse: headers lost after steps click"); return false }
        // Opening the list pushes the escalations header down by the list height (160pt cap plus padding).
        let drop = e0.minY - e1.minY
        log("admiral collapse: steps open steps=\(s1) esc=\(e1) escalations header moved down \(drop)pt")
        capture("live-admiral-steps-expanded-dark")
        let stepsOK = onScreen(s1) && onScreen(e1) && drop >= 120 && drop <= 260
        click(at: center(e1), in: window)
        try? await Task.sleep(for: .seconds(1))
        // Accordion: opening the escalations closes the steps (both open would overflow the pane).
        let s2 = header("26 steps waiting"), e2 = header("2 escalations")
        // Steps closed means its header is back where it started, one line high, and the escalations
        // header is back at its collapsed position too (the opened escalations list sits BELOW it).
        let accordion = (s2.map { onScreen($0) && $0.height < 40 && abs($0.minY - s0.minY) <= 4 } ?? false)
            && (e2.map { onScreen($0) && abs($0.minY - e0.minY) <= 4 } ?? false)
        capture("live-admiral-escalations-expanded-dark")
        let bothOpen = accordion
        log("admiral collapse: collapsed default=\(collapsedOK) steps opens a capped list=\(stepsOK) escalations open closes the steps (accordion)=\(accordion)")
        return collapsedOK && stepsOK && bothOpen
    }

    // MARK: Admiral paste (COMMANDEM_LIVE_SNAPSHOT_ONLY=admiral-paste, Mission m-85506ede)

    /// One paste attempt, instrumented. `how` is "cmd-v" (a real key event through NSApp.sendEvent, the
    /// full key-equivalent path) or "menu" (Edit > Paste through the main menu). Every fact is one log line.
    @MainActor private static func pasteAttempt(_ baseLabel: String, how: String, window: NSWindow, editor: ComposerTextView,
                                                chat: CommandemChat, fired: inout Int, firedBox: PasteFiredBox, form: String = "png") async -> Bool {
        chat.pendingImages = []
        chat.notice = nil
        firedBox.count = 0
        let board = NSPasteboard.general
        board.clearContents()
        let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 8, pixelsHigh: 6, bitsPerSample: 8, samplesPerPixel: 4,
                                   hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
        let pngData = rep.representation(using: .png, properties: [:])!
        // The forms real macOS screenshots reach the pasteboard in (owner 2026-11-29): image data (Cmd-Ctrl-Shift-4),
        // a file URL (the floating thumbnail / Finder copy, in a TemporaryItems/NSIRD_screencaptureui_* folder) and
        // the same path as plain text.
        var shotURL: URL?
        if form == "file-url" || form == "path-text" || form == "file-url+name" {
            let dir = URL(fileURLWithPath: NSTemporaryDirectory()).appendingPathComponent("TemporaryItems/NSIRD_screencaptureui_\(UUID().uuidString.prefix(6))")
            try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            shotURL = dir.appendingPathComponent("Screenshot 2026-11-29 at 4.50.00 PM.png")
            try? pngData.write(to: shotURL!)
        }
        switch form {
        case "png": board.setData(pngData, forType: .png)
        case "tiff": board.setData(rep.tiffRepresentation!, forType: .tiff)
        case "file-url": board.writeObjects([shotURL! as NSURL])
        case "file-url+name":  // Finder copy: the file URL plus the file name as text
            board.writeObjects([shotURL! as NSURL]); board.addTypes([.string], owner: nil); board.setString(shotURL!.lastPathComponent, forType: .string)
        case "path-text": board.setString(shotURL!.path, forType: .string)
        default: break
        }
        let label = "\(baseLabel)/\(form)"
        let textBefore = editor.string
        for _ in 0..<10 where window.firstResponder !== editor {
            _ = window.makeFirstResponder(editor)
            try? await Task.sleep(for: .milliseconds(300))
        }
        let fr = window.firstResponder
        log("admiral-paste[\(label)/\(how)] first responder=\(type(of: fr as Any)) isComposer=\(fr === editor) windowKey=\(window.isKeyWindow) appActive=\(NSApp.isActive)")
        log("admiral-paste[\(label)/\(how)] pasteboard types=\(board.types?.map(\.rawValue) ?? [])")
        var editMenu: NSMenu?
        var pasteItem: NSMenuItem?
        for top in NSApp.mainMenu?.items ?? [] {
            if let item = top.submenu?.items.first(where: { $0.action == #selector(NSText.paste(_:)) }) { editMenu = top.submenu; pasteItem = item }
        }
        if let editMenu, let pasteItem {
            editMenu.update()
            let target = NSApp.target(forAction: pasteItem.action!, to: pasteItem.target, from: pasteItem)
            let viaTarget = (target as? NSUserInterfaceValidations)?.validateUserInterfaceItem(pasteItem)
            let viaEditor = editor.validateUserInterfaceItem(pasteItem)
            log("admiral-paste[\(label)/\(how)] Edit>Paste enabled=\(pasteItem.isEnabled) key=\(pasteItem.keyEquivalent) target=\(target.map { String(describing: type(of: $0)) } ?? "nil") validatedByTarget=\(viaTarget.map(String.init) ?? "n/a") validatedByComposer=\(viaEditor)")
        } else {
            log("admiral-paste[\(label)/\(how)] Edit>Paste item not found in the main menu")
        }
        if how == "cmd-v" {
            for type in [NSEvent.EventType.keyDown, .keyUp] {
                if let e = NSEvent.keyEvent(with: type, location: .zero, modifierFlags: [.command],
                                            timestamp: ProcessInfo.processInfo.systemUptime,
                                            windowNumber: window.windowNumber, context: nil,
                                            characters: "v", charactersIgnoringModifiers: "v",
                                            isARepeat: false, keyCode: 9) {
                    NSApp.sendEvent(e)
                }
            }
        } else if let editMenu, let pasteItem, let idx = Optional(editMenu.index(of: pasteItem)), idx >= 0 {
            editMenu.performActionForItem(at: idx)
        }
        try? await Task.sleep(for: .seconds(1))
        let got = chat.pendingImages.count
        let inserted = editor.string.count - textBefore.count
        log("admiral-paste[\(label)/\(how)] handler fired=\(firedBox.count) pendingImages=\(got) textInserted=\(inserted) notice=\(chat.notice ?? "nil")")
        if inserted > 0 { editor.string = textBefore }
        return got == 1
    }

    final class PasteFiredBox { var count = 0 }

    @MainActor private static func captureAdmiralPaste(model: CommandemModel) async -> Bool {
        guard let window = mainWindow() else { return false }
        let names = model.projects.map(\.name)
        guard let project = names.first, let host = AdmiralTab.hostProject(in: names) else { log("admiral-paste: no host project"); return false }
        window.appearance = NSAppearance(named: .darkAqua)
        let ns = AdmiralTab.ensureNamespace(host: host)
        let registry = ChatRegistry.shared
        let admiralChat = registry.chat(project: host, key: ns, agent: registry.viewState(project: host, key: ns).chatAgent)
        func composers() -> [ComposerTextView] { allViews(window.contentView ?? NSView()).compactMap { $0 as? ComposerTextView } }
        func wrap(_ e: ComposerTextView, _ box: PasteFiredBox) {
            guard let original = e.onPasteAttachments else { log("admiral-paste: composer has NO paste handler"); return }
            e.onPasteAttachments = { pb in box.count += 1; return original(pb) }
        }
        var fired = 0
        let box = PasteFiredBox()
        let pasteForms = ["tiff", "file-url", "file-url+name", "path-text"]
        var formResults: [String: Bool] = [:]

        // Control: an ordinary project chat with the panel closed.
        model.pendingWindowCommand = AdmiralPanelState.sizeCommandPrefix + "closed"
        model.navigate(to: project)
        ChatRegistry.shared.viewState(for: project).tab = .chat
        var controlEditor: ComposerTextView?
        for _ in 0..<30 where controlEditor == nil {
            try? await Task.sleep(for: .milliseconds(500))
            controlEditor = composers().first { window.contentView!.convert($0.bounds, from: $0).width > 100 }
        }
        var controlOK = false
        if let editor = controlEditor {
            wrap(editor, box)
            let chat = ChatRegistry.shared.chat(for: project)
            let a = await pasteAttempt("control-project-chat", how: "cmd-v", window: window, editor: editor, chat: chat, fired: &fired, firedBox: box)
            let b = await pasteAttempt("control-project-chat", how: "menu", window: window, editor: editor, chat: chat, fired: &fired, firedBox: box)
            controlOK = a && b
            for form in pasteForms {
                let ok = await pasteAttempt("control-project-chat", how: "cmd-v", window: window, editor: editor, chat: chat, fired: &fired, firedBox: box, form: form)
                formResults["control/\(form)"] = ok
            }
        } else { log("admiral-paste: no project chat composer found for the control") }

        // The Admiral panel open over the assembled window.
        model.pendingWindowCommand = AdmiralPanelState.sizeCommandPrefix + AdmiralPanelSize.strip.rawValue
        func panelCandidates() -> [ComposerTextView] {
            composers().filter { $0 !== controlEditor && window.contentView!.convert($0.bounds, from: $0).width > 100 }
        }
        for _ in 0..<30 where panelCandidates().isEmpty {
            try? await Task.sleep(for: .milliseconds(500))
        }
        try? await Task.sleep(for: .seconds(1))
        let all = panelCandidates()
        log("admiral-paste: panel composer candidates=\(all.count) of \(composers().count) composers, frames=\(all.map { window.contentView!.convert($0.bounds, from: $0).integral })")
        capture("live-admiral-paste-panel")
        // The panel docks on the right: its composer is the one furthest right.
        guard let panelEditor = all.max(by: { window.contentView!.convert($0.bounds, from: $0).minX < window.contentView!.convert($1.bounds, from: $1).minX }) else {
            log("admiral-paste: no composer in the open panel"); return false
        }
        wrap(panelEditor, box)
        let a = await pasteAttempt("admiral-panel", how: "cmd-v", window: window, editor: panelEditor, chat: admiralChat, fired: &fired, firedBox: box)
        let b = await pasteAttempt("admiral-panel", how: "menu", window: window, editor: panelEditor, chat: admiralChat, fired: &fired, firedBox: box)
        for form in pasteForms {
            let ok = await pasteAttempt("admiral-panel", how: "cmd-v", window: window, editor: panelEditor, chat: admiralChat, fired: &fired, firedBox: box, form: form)
            formResults["admiral/\(form)"] = ok
        }
        log("admiral-paste: forms \(formResults.sorted { $0.key < $1.key }.map { "\($0.key)=\($0.value ? "attached" : "FAILED")" }.joined(separator: " "))")
        log("admiral-paste: control ordinary chat attached=\(controlOK) admiral cmd-v attached=\(a) admiral menu attached=\(b)")
        return controlOK && a && b && !formResults.values.contains(false)
    }

    @MainActor private static func captureMessageInfo(model: CommandemModel) async -> Bool {
        guard let project = model.projects.first?.name else { return false }
        model.navigate(to: project)
        ChatRegistry.shared.viewState(for: project).tab = .chat
        let chat = ChatRegistry.shared.chat(for: project)
        chat.messages = MessageInfoFixture.messages + [MessageInfoFixture.finalReply]
        try? await Task.sleep(for: .seconds(2))
        let first = outcomes.count
        capture("live-message-info-rows")
        guard let window = mainWindow(), TranscriptTextView.showMessageInfoInKeyWindow(window) else {
            log("message info: keyboard route did not open the native popover")
            return false
        }
        try? await Task.sleep(for: .milliseconds(500))
        captureOverlay("live-message-info-popover")
        let results = Array(outcomes.dropFirst(first))
        return results.map(\.name) == ["live-message-info-rows", "live-message-info-popover"]
            && results.allSatisfy { $0.source == "composited" && $0.fraction >= WindowSelfCapture.completenessFloor }
    }
#endif

    private static var hasRun = false

    /// Explicit, named opt-out (Mission m-59b6972f): when an incomplete
    /// capture is found at the end of a run, the default is a loud,
    /// non-zero exit (see `run`'s CAPTURE SUMMARY). Set this to accept the
    /// gap and let the run report success anyway -- e.g. deliberately
    /// probing a state on a machine with no Screen Recording grant.
    private static var allowIncompleteCaptures: Bool {
        ProcessInfo.processInfo.commandemEnv("LIVE_SNAPSHOT_ALLOW_INCOMPLETE") == "1"
    }

    /// One entry per `capture()` call this run, so the end-of-run summary
    /// can name every state and whether it met `WindowSelfCapture.
    /// completenessFloor` -- the loud-incompleteness half of Mission
    /// m-59b6972f (a human had to notice a near-white PNG by eye before).
    private struct CaptureOutcome {
        let name: String
        let source: String
        let fraction: Double
        let width: Int?
        let height: Int?
    }
    private static var outcomes: [CaptureOutcome] = []

    private static func record(_ name: String, source: String, fraction: Double, width: Int? = nil, height: Int? = nil) {
        outcomes.append(CaptureOutcome(name: name, source: source, fraction: fraction, width: width, height: height))
    }

    private static func log(_ s: String) {
        let ts = ISO8601DateFormatter().string(from: Date())
        FileHandle.standardError.write("commandem-livesnapshot: \(ts) \(s)\n".data(using: .utf8) ?? Data())
    }

    // Diagnostic-only (Mission m-59b6972f): dumps a window's identity +
    // NSView subtree (class, frame, bounds, hidden/layer state) so a nested
    // -.sheet()-on-.sheet() capture that comes out blank can be CONVICTED
    // rather than guessed at -- is the wrong window captured, is its content
    // view not laid out yet, or does the window's own backing differ from a
    // normal top-level window. Bounded depth; stderr only, never persisted.
    @MainActor
    private static func logViewSubtree(_ view: NSView, depth: Int = 0, maxDepth: Int = 5) {
        guard depth <= maxDepth else { return }
        let indent = String(repeating: "  ", count: depth)
        log("\(indent)view=\(type(of: view)) frame=\(view.frame) bounds=\(view.bounds) "
            + "hidden=\(view.isHidden) alpha=\(view.alphaValue) wantsLayer=\(view.wantsLayer) "
            + "layer=\(view.layer != nil) subviews=\(view.subviews.count)")
        for sub in view.subviews { logViewSubtree(sub, depth: depth + 1, maxDepth: maxDepth) }
    }

    @MainActor
    private static func logWindowDiagnostics(_ window: NSWindow, label: String) {
        log("\(label): class=\(type(of: window)) number=\(window.windowNumber) "
            + "isVisible=\(window.isVisible) isKey=\(window.isKeyWindow) isSheet=\(window.isSheet) "
            + "frame=\(window.frame) backing=\(window.backingType.rawValue) "
            + "occludedVisible=\(window.occlusionState.contains(.visible)) "
            + "appearance=\(window.appearance?.name.rawValue ?? "nil(inherits)") "
            + "effectiveAppearance=\(window.effectiveAppearance.name.rawValue)")
        if let parent = window.sheetParent {
            log("\(label): sheetParent=\(type(of: parent)) number=\(parent.windowNumber)")
        }
        guard let cv = window.contentView else {
            log("\(label): contentView=nil")
            return
        }
        log("\(label): contentView=\(type(of: cv)) needsLayout=\(cv.needsLayout) "
            + "needsDisplay=\(cv.needsDisplay)")
        logViewSubtree(cv, depth: 1)
    }

    @MainActor
    private static func logAllWindows(_ label: String) {
        log("\(label): \(NSApp.windows.count) NSApp.windows total")
        for w in NSApp.windows where w.isVisible {
            logWindowDiagnostics(w, label: label)
        }
    }

#if DEBUG
    /// Pure admission for one exact CGWindowList .optionIncludingWindow row.
    /// Desktop/display capture and foreign-window discovery are not fallbacks.
    static func seededWindowIsCapturable(_ row: [String: Any], processID: Int,
                                             windowID: Int, displayBounds: CGRect) -> Bool {
        func number(_ value: Any?) -> Double? {
            guard let value = value as? NSNumber,
                  CFGetTypeID(value) != CFBooleanGetTypeID(), value.doubleValue.isFinite else { return nil }
            return value.doubleValue
        }
        func finitePositive(_ rect: CGRect) -> Bool {
            [rect.origin.x, rect.origin.y, rect.width, rect.height, rect.maxX, rect.maxY].allSatisfy { $0.isFinite }
                && rect.width > 0 && rect.height > 0
        }
        guard windowID > 0, UInt32(exactly: windowID) != nil,
              processID > 0, Int32(exactly: processID) != nil,
              number(row[kCGWindowNumber as String]) == Double(windowID),
              number(row[kCGWindowOwnerPID as String]) == Double(processID),
              row[kCGWindowIsOnscreen as String] as? Bool == true,
              let alpha = number(row[kCGWindowAlpha as String]), alpha > 0,
              let bounds = row[kCGWindowBounds as String] as? [String: Any],
              let x = number(bounds["X"]), let y = number(bounds["Y"]),
              let width = number(bounds["Width"]), let height = number(bounds["Height"]),
              width > 0, height > 0, finitePositive(displayBounds) else { return false }
        let frame = CGRect(x: x, y: y, width: width, height: height)
        guard finitePositive(frame) else { return false }
        // CGDisplayBounds and CGWindowBounds use the same global CG space.
        // Permit only rounding at the edge, never a partly off-display window.
        return displayBounds.insetBy(dx: -1, dy: -1).contains(frame)
    }

    /// Weak observation of the actual pane-owned presentation, capture only.
    /// This neither creates a history controller nor changes product authority.
    @MainActor private final class SeededHistoryRegistration {
        weak var chat: CommandemChat?
        weak var owner: ChatHistoryOwnerBox?
        weak var presentation: ChatHistoryPresentation?
        weak var nativeAnchor: NSView?
        let project: String
        let generation: Int
        init(chat: CommandemChat, project: String, owner: ChatHistoryOwnerBox,
             presentation: ChatHistoryPresentation, nativeAnchor: NSView) {
            self.chat = chat; self.project = project; self.owner = owner
            self.presentation = presentation; self.nativeAnchor = nativeAnchor; generation = chat.generation
        }
    }
    @MainActor private static var seededHistoryRegistrations: [ObjectIdentifier: [SeededHistoryRegistration]] = [:]

    @MainActor private static var seededHistoryTraceCount = 0
    @MainActor private static var seededHistoryLastLookupTrace: String?
    @MainActor private static func seededHistoryTrace(_ value: String) {
        guard ProcessInfo.processInfo.environment["COMMANDEM_SEEDED_DEMO_CAPTURE"] == "1",
              seededHistoryTraceCount < 64 else { return }
        seededHistoryTraceCount += 1
        log("seeded history diagnostic " + value)
    }
    @MainActor static func traceSeededHistoryBinding(_ stage: String, chat: CommandemChat,
        project: String, owner: ChatHistoryOwnerBox, presentation: ChatHistoryPresentation?) {
        guard ProcessInfo.processInfo.environment["COMMANDEM_SEEDED_DEMO_CAPTURE"] == "1" else { return }
        let actual = owner.owner()
        seededHistoryTrace("stage=\(stage) chatObject=\(ObjectIdentifier(chat)) ownerObject=\(ObjectIdentifier(owner)) cancelled=\(Task.isCancelled) generation=\(chat.generation)"
            + " source=\(chat.savedHistory != nil) sourceGenerationEqual=\(chat.savedHistory?.generation == chat.generation)"
            + " sourceProjectEqual=\(chat.savedHistory?.scope.context.project == project) rows=\(chat.savedHistory?.rows.count ?? -1)"
            + " path=\(chat.historyCommandemPath != nil) ownerPresented=\(owner.isPresented(chat: chat, project: project))"
            + " ownerAvailable=\(actual != nil) ownerChatEqual=\(actual?.chat === chat)"
            + " presentation=\(presentation != nil) available=\(presentation?.isAvailable == true)"
            + " hasFailure=\(presentation?.failure != nil)")
    }

    @MainActor static var seededHistoryCaptureEnabled: Bool {
        SeededDemoWorkspace.context != nil
            && ProcessInfo.processInfo.environment["COMMANDEM_SEEDED_DEMO_CAPTURE"] == "1" && enabled
    }

    /// The zero-sized anchor is not the visibility oracle. Its nearest actual
    /// hosting ancestor must be visibly attached inside this exact target window.
    @MainActor private static func seededHistoryAnchorRefusal(_ anchor: NSView,
                                                             target: NSWindow) -> String? {
        guard anchor.window === target else { return "anchorWindow=\(anchor.window?.windowNumber ?? -1)-target=\(target.windowNumber)" }
        guard target.isVisible, let root = target.contentView else { return "anchorWindowNotVisible" }
        var cursor: NSView? = anchor
        var host: NSView?
        var reachedRoot = false
        var scanned = 0
        while let item = cursor {
            scanned += 1
            guard scanned <= 64 else { return "anchorAncestorBound" }
            guard !item.isHidden, item.alphaValue > 0, (item.layer?.opacity ?? 1) > 0 else { return "anchorHiddenAncestor" }
            if host == nil, item is any SeededCaptureHostingAncestor { host = item }
            if item === root { reachedRoot = true; break }
            cursor = item.superview
        }
        guard reachedRoot, let host, host.window === target else { return "anchorHostingAncestorMissing" }
        let rect = root.convert(host.visibleRect, from: host).intersection(root.bounds)
        guard [rect.minX, rect.minY, rect.width, rect.height].allSatisfy({ $0.isFinite }),
              !rect.isNull, rect.width > 2, rect.height > 2 else { return "anchorHostingAncestorZeroOrClipped" }
        return nil
    }

    @MainActor static func registerSeededHistoryCapture(chat: CommandemChat, project: String,
        owner: ChatHistoryOwnerBox, presentation: ChatHistoryPresentation, nativeAnchor: NSView) {
        guard seededHistoryCaptureEnabled else { return }
        unregisterSeededHistoryCapture(owner: owner)
        let key = ObjectIdentifier(chat)
        seededHistoryRegistrations[key, default: []].append(.init(chat: chat, project: project,
            owner: owner, presentation: presentation, nativeAnchor: nativeAnchor))
        traceSeededHistoryBinding("registered", chat: chat, project: project, owner: owner, presentation: presentation)
    }
    @MainActor static func unregisterSeededHistoryCapture(owner: ChatHistoryOwnerBox, nativeAnchor: NSView? = nil) {
        let before = seededHistoryRegistrations.values.reduce(0) { $0 + $1.count }
        for key in Array(seededHistoryRegistrations.keys) {
            seededHistoryRegistrations[key]?.removeAll {
                ($0.owner === owner && (nativeAnchor == nil || $0.nativeAnchor === nativeAnchor))
                    || $0.owner == nil || $0.chat == nil || $0.presentation == nil || $0.nativeAnchor == nil
            }
            if seededHistoryRegistrations[key]?.isEmpty == true { seededHistoryRegistrations.removeValue(forKey: key) }
        }
        let after = seededHistoryRegistrations.values.reduce(0) { $0 + $1.count }
        if before != after { seededHistoryTrace("stage=unregister removed=\(before - after) remaining=\(after)") }
    }
    @MainActor private static func mountedSeededHistory(chat: CommandemChat,
                                                       project: String, window: NSWindow) -> ChatHistoryPresentation? {
        guard SeededDemoWorkspace.context != nil,
              ProcessInfo.processInfo.environment["COMMANDEM_SEEDED_DEMO_CAPTURE"] == "1", enabled else { return nil }
        let entries = seededHistoryRegistrations[ObjectIdentifier(chat)] ?? []
        var reasons: [String] = []
        let matches = entries.compactMap { entry -> ChatHistoryPresentation? in
            func refuse(_ reason: String) -> ChatHistoryPresentation? { reasons.append(reason); return nil }
            guard entry.chat === chat else { return refuse("differentChat") }
            guard entry.project == project else { return refuse("differentProject") }
            guard entry.generation == chat.generation else { return refuse("differentGeneration") }
            guard let owner = entry.owner else { return refuse("ownerReleased") }
            guard let actualOwner = owner.owner() else {
                return refuse("ownerBindingUnavailable-presented=\(owner.isPresented(chat: chat, project: project))")
            }
            guard actualOwner.chat === chat else { return refuse("ownerDifferentChat") }
            guard actualOwner.project == project else { return refuse("ownerDifferentProject") }
            guard let presentation = entry.presentation else { return refuse("presentationReleased") }
            guard presentation.isAvailable else { return refuse("presentationUnavailable-failure=\(presentation.failure != nil)") }
            guard let anchor = entry.nativeAnchor else { return refuse("anchorReleased") }
            if let failure = seededHistoryAnchorRefusal(anchor, target: window) { return refuse(failure) }
            reasons.append("accepted-browsing=\(presentation.isBrowsing)-anchorWindow=\(anchor.window?.windowNumber ?? -1)-target=\(window.windowNumber)")
            return presentation
        }
        let anchorWindows = entries.map { $0.nativeAnchor?.window?.windowNumber ?? -1 }
        let diagnostic = "stage=lookup anchorWindows=\(anchorWindows) target=\(window.windowNumber) chatObject=\(ObjectIdentifier(chat)) keys=\(seededHistoryRegistrations.count) totalEntries=\(seededHistoryRegistrations.values.reduce(0) { $0 + $1.count }) entries=\(entries.count) matches=\(matches.count) targetGeneration=\(chat.generation)"
            + " source=\(chat.savedHistory != nil) rows=\(chat.savedHistory?.rows.count ?? -1)"
            + " reasons=" + reasons.prefix(8).joined(separator: ",")
        if diagnostic != seededHistoryLastLookupTrace {
            seededHistoryLastLookupTrace = diagnostic; seededHistoryTrace(diagnostic)
        }
        return matches.count == 1 ? matches[0] : nil // ambiguous mounts are not an authority
    }

    /// Fixed synthetic dialogue, never a provider result or a claim of completed work.
    @MainActor static func seededHeroMessages() -> [CommandemChat.ChatMessage] {
        let turns = [
            ("user", "Plan missed-pickup expiry in Harbor API."),
            ("assistant", "Which grace period should we use?\n\n```options\n15 minutes\n30 minutes\n```"),
            ("user", "15 minutes. What checks would we need?"),
            ("assistant", "On-time pickup, expiry, and retry. No code or checks have run.")
        ]
        return turns.map { .init(role: $0.0, text: $0.1) }
    }

    /// Source-native fictional archive: eight messages plus three partial saved
    /// call/output pairs. The excerpts explicitly disclaim execution and checks.
    @MainActor static func seededHeroSavedRecords(workingDirectory: String) -> [[String: Any]] {
        let session = "harbor-capture-history"
        var rows: [[String: Any]] = [["type": "session_meta", "payload": ["id": session, "cwd": workingDirectory]]]
        func message(_ role: String, _ text: String) -> [String: Any] {
            ["type": "response_item", "payload": ["type": "message", "role": role,
                "content": [["type": role == "user" ? "input_text" : "output_text", "text": text]]]]
        }
        rows.append(message("user", "Could we sketch the reservation expiry rule? This is a fictional saved conversation."))
        rows.append(message("assistant", "I would review the equipment policy and outline boundary cases before changing anything."))
        for (index, name) in ["reservation policy", "pickup window", "expiry wording"].enumerated() {
            let call = "harbor-fictional-call-" + String(index)
            rows.append(["type": "response_item", "payload": ["type": "function_call", "name": "read_file",
                "call_id": call, "arguments": "Fictional example: " + name]])
            rows.append(["type": "response_item", "payload": ["type": "function_call_output", "call_id": call,
                "output": "Illustrative saved excerpt: " + name + ". No tool or check was executed for this demo."]])
        }
        rows.append(message("user", "Which boundaries would need tests?"))
        rows.append(message("assistant", "On-time pickup, the exact expiry instant, and a retry should be covered in the plan. Nothing has been run."))
        rows.append(message("user", "Keep those as proposed cases until we choose to implement them."))
        rows.append(message("assistant", "Agreed. Nothing has been implemented or checked in this fictional example."))
        rows.append(message("user", "What comes next?"))
        rows.append(message("assistant", "Choose a Mission and its check before implementation."))
        return rows
    }

    /// Drives only this isolated demo's normal assembled window and product routes.
    /// It never enables SOAK, starts a provider, supplies a receipt, or hides chrome.
    @MainActor private static func captureSeededHero(model: CommandemModel,
                                                    demo: SeededDemoWorkspace.Context) async throws {
        let env = ProcessInfo.processInfo.environment
        guard let output = try SeededDemoWorkspace.Context.captureDirectory(environment: env, root: demo.root),
              dir == output.path, model.commandemPath == demo.cli.path else {
            throw setupCaptureFailure("seeded capture binding")
        }
        let readinessOnly = env["COMMANDEM_SEEDED_DEMO_CAPTURE_PROBE"] == "1"
        log("capture-only omission: whole project title/toolbar row; normal app UI unchanged; ghost-strip cause unknown")
        let captureStart = outcomes.count
        var stateFailures: [[String: String]] = []
        defer {
            let summary: [String: Any] = ["schema_version": 1,
                "capture_omissions": ["project header: title and toolbar row"],
                "omission_reason": "Approved harness-only omission; ghost-strip cause remains unknown.",
                "images": outcomes.dropFirst(captureStart).map {
                    ["name": $0.name, "source": $0.source, "opaque_fraction": $0.fraction,
                     "opaque": $0.fraction, "width": $0.width ?? 0, "height": $0.height ?? 0,
                     "complete": $0.fraction >= WindowSelfCapture.completenessFloor] as [String: Any]
                }, "state_failures": stateFailures, "readiness_only": readinessOnly]
            do {
                try JSONSerialization.data(withJSONObject: summary, options: [.sortedKeys, .prettyPrinted])
                    .write(to: output.appendingPathComponent("CAPTURE_SUMMARY.json"), options: [.atomic])
            } catch { log("seeded capture summary failed: \(error)") }
        }
        guard let fixedTheme = env["COMMANDEM_SEEDED_DEMO_CAPTURE_THEME"],
              ["light", "dark"].contains(fixedTheme),
              UserDefaults.standard.string(forKey: ThemePrefs.modeKey) == fixedTheme else {
            throw setupCaptureFailure("fixed startup appearance required")
        }
        let themes = [fixedTheme]
        let project = "Harbor Desk"
        let expectedProjects = Set(SeededDemoWorkspace.Context.projects.map(\.name))
        func wait(_ name: String, _ predicate: () throws -> Bool) async throws {
            let deadline = ProcessInfo.processInfo.systemUptime + 20
            while try !predicate() {
                guard ProcessInfo.processInfo.systemUptime < deadline else { throw setupCaptureFailure(name) }
                try await Task.sleep(nanoseconds: 50_000_000)
            }
        }
        try await wait("five seeded projects and own window") {
            Set(model.projects.map(\.name)) == expectedProjects && mainWindow() != nil
        }
        guard let window = mainWindow() else { throw setupCaptureFailure("seeded main window") }
        window.setContentSize(NSSize(width: 1500, height: 900))
        let primaryState = ChatRegistry.shared.viewState(for: project)
        primaryState.chatAgent = "codex"
        primaryState.chatWorkbench = false
        model.navigate(to: project, reason: "isolated fictional hero capture")
        primaryState.tab = .chat
        try await wait("owned primary Chat model mounted") {
            ChatRegistry.shared.existingChat(for: project, agent: "codex") != nil
        }
        guard let chat = ChatRegistry.shared.existingChat(for: project, agent: "codex"),
              !chat.isRunning, !chat.connected else { throw setupCaptureFailure("synthetic chat must not have a provider") }
        chat.messages = seededHeroMessages()
        // The unchanged demo start gate may have displayed its explanatory error.
        // The visible demo banner already states providers are disabled. We do not
        // invent a connected state, token counts, costs, session or successful run.
        chat.lastError = nil
        // The Terminal capture driver uses the assembled window's own command
        // handler, not an accessibility tree that may omit SwiftUI identifiers.
        // Rendered contents still require pixel review after complete capture.
        func command(_ value: String) async throws {
            model.queueWindowCommand(value, because: "snapshot-capture")
            try await wait("scripted route consumed: " + value) { model.pendingWindowCommand == nil }
            window.contentView?.layoutSubtreeIfNeeded()
            try await Task.sleep(nanoseconds: 2_000_000_000)
        }
        try await command("seededCapture:split")
        ChatRegistry.shared.viewState(for: project, secondary: true).tab = .overview
        try await Task.sleep(nanoseconds: 2_000_000_000)
        guard chat.messages.count == 4, !chat.isRunning, !chat.connected else {
            throw setupCaptureFailure("four-message fixture changed or provider started")
        }
        var acceptedCapturePixelSize: (width: Int, height: Int)?
        func photograph(_ name: String, window target: NSWindow) async throws {
            // A capture is one independent fixed-size window, never the
            // selected child of a native tab group or a restored default frame.
            NSWindow.allowsAutomaticWindowTabbing = false
            target.tabbingMode = .disallowed
            func ungrouped() -> Bool {
                (target.tabbedWindows?.count ?? 1) <= 1 && (target.tabGroup?.windows.count ?? 1) <= 1
            }
            guard ungrouped() else {
                throw setupCaptureFailure("capture window joined native tabs: window=\(target.windowNumber) tabs=\(target.tabbedWindows?.map(\.windowNumber) ?? []) group=\(target.tabGroup?.windows.map(\.windowNumber) ?? []) selected=\(target.tabGroup?.selectedWindow?.windowNumber ?? -1)")
            }
            target.setContentSize(NSSize(width: 1500, height: 900))
            target.contentView?.layoutSubtreeIfNeeded()
            if name.hasPrefix("harbor-01-chat-overview-") {
                func transcriptScroll() -> NSScrollView? {
                    guard let content = target.contentView else { return nil }
                    var pending = [content], found: [NSScrollView] = [], scanned = 0
                    while let view = pending.popLast() {
                        scanned += 1
                        guard scanned <= 4096 else { return nil }
                        if let scroll = view as? NSScrollView, scroll.documentView != nil {
                            let rect = content.convert(scroll.bounds, from: scroll)
                            if rect.width > 300, rect.height > 250,
                               rect.minX > content.bounds.width * 0.18,
                               rect.maxX < content.bounds.width * 0.65 { found.append(scroll) }
                        }
                        pending.append(contentsOf: view.subviews)
                    }
                    return found.count == 1 ? found[0] : nil
                }
                try await wait("one owned left transcript viewport") { transcriptScroll() != nil }
                guard let scroll = transcriptScroll(), let doc = scroll.documentView else {
                    throw setupCaptureFailure("owned hero transcript disappeared")
                }
                for _ in 0..<3 {
                    target.contentView?.layoutSubtreeIfNeeded()
                    let bottom = doc.isFlipped ? max(0, doc.bounds.height - scroll.contentView.bounds.height) : 0
                    scroll.contentView.scroll(to: NSPoint(x: 0, y: bottom))
                    scroll.reflectScrolledClipView(scroll.contentView)
                    try await Task.sleep(nanoseconds: 200_000_000)
                }
                let bottom = doc.isFlipped ? max(0, doc.bounds.height - scroll.contentView.bounds.height) : 0
                guard doc.bounds.height <= scroll.contentView.bounds.height + 1 else {
                    throw setupCaptureFailure("complete hero fixture exceeds transcript viewport")
                }
                guard abs(scroll.contentView.bounds.minY - bottom) <= 1 else {
                    throw setupCaptureFailure("hero transcript did not settle at bottom")
                }
                log("hero transcript at bottom: documentHeight=\(doc.bounds.height) viewportHeight=\(scroll.contentView.bounds.height) offset=\(scroll.contentView.bounds.minY)")
            }
            let requiredWindowID = target.windowNumber
            let requiredFrameSize = target.frame.size
            func unchangedCaptureFrame() -> Bool {
                target.windowNumber == requiredWindowID && ungrouped()
                    && abs(target.frame.width - requiredFrameSize.width) <= 1
                    && abs(target.frame.height - requiredFrameSize.height) <= 1
            }
            guard target.isVisible, target.windowNumber > 0, target.contentView != nil else {
                throw setupCaptureFailure("external capture requires own visible window")
            }
            guard let screen = target.screen ?? NSScreen.main,
                  let number = screen.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? NSNumber else {
                throw setupCaptureFailure("capture display unavailable")
            }
            let available = screen.visibleFrame
            guard available.width >= target.frame.width, available.height >= target.frame.height else {
                throw setupCaptureFailure("requested capture window does not fit the display")
            }
            let before = (CGWindowListCopyWindowInfo(.optionIncludingWindow,
                CGWindowID(target.windowNumber)) as? [[String: Any]])?.first
            log("external before-order state=\(name) window=\(target.windowNumber) visible=\(target.isVisible) activeSpace=\(target.isOnActiveSpace) frame=\(target.frame) serverOnscreen=\(String(describing: before?[kCGWindowIsOnscreen as String]))")
            // Only this isolated app's window is unhidden and ordered; never
            // activate an app, select another Space, or make a window key.
            NSApp.unhideWithoutActivation()
            if target.isMiniaturized { target.requestFocus(.deminiaturize, because: "snapshot-capture") }
            target.alphaValue = 1
            target.collectionBehavior.remove(.canJoinAllSpaces)
            target.collectionBehavior.insert(.moveToActiveSpace)
            target.setFrameOrigin(NSPoint(x: available.midX - target.frame.width / 2,
                                          y: available.midY - target.frame.height / 2))
            target.requestFocus(.orderFrontRegardless, because: "snapshot-capture")
            let display = CGDisplayBounds(CGDirectDisplayID(number.uint32Value))
            do { try await wait("owned window server on-screen: " + name) {
                guard unchangedCaptureFrame(), target.isVisible, !target.isMiniaturized, target.isOnActiveSpace,
                      let entries = CGWindowListCopyWindowInfo(.optionIncludingWindow,
                          CGWindowID(target.windowNumber)) as? [[String: Any]] else { return false }
                return entries.contains { seededWindowIsCapturable($0,
                    processID: Int(ProcessInfo.processInfo.processIdentifier),
                    windowID: target.windowNumber, displayBounds: display) }
            } } catch {
                log("external window refused state=\(name) window=\(target.windowNumber) visible=\(target.isVisible) miniaturized=\(target.isMiniaturized) activeSpace=\(target.isOnActiveSpace) frame=\(target.frame) alpha=\(target.alphaValue) display=\(display)")
                throw error
            }
            log("external ready state=\(name) pid=\(ProcessInfo.processInfo.processIdentifier) window=\(target.windowNumber) frame=\(target.frame) onscreen=true alpha=\(target.alphaValue) key=\(target.isKeyWindow)")
            try await wait("one settled window appearance: " + name) {
                guard target.attachedSheet == nil, let root = target.contentView else { return false }
                let wanted: NSAppearance.Name = fixedTheme == "dark" ? .darkAqua : .aqua
                guard target.effectiveAppearance.bestMatch(from: [.aqua, .darkAqua]) == wanted else { return false }
                var pending = [root], count = 0
                while let view = pending.popLast() {
                    count += 1
                    guard count <= 4096 else { throw setupCaptureFailure("appearance tree exceeded bound") }
                    if !view.isHiddenOrHasHiddenAncestor, view.bounds.width > 0, view.bounds.height > 0,
                       view.effectiveAppearance.bestMatch(from: [.aqua, .darkAqua]) != wanted { return false }
                    pending.append(contentsOf: view.subviews)
                }
                return true
            }
            let ordinal = outcomes.count - captureStart + 1
            let request: [String: Any] = ["schema_version": 1, "name": name,
                "ordinal": ordinal, "process_id": Int(ProcessInfo.processInfo.processIdentifier),
                "window_id": target.windowNumber]
            try JSONSerialization.data(withJSONObject: request, options: [.sortedKeys])
                .write(to: output.appendingPathComponent("CAPTURE_REQUEST.json"), options: [.atomic])
            try await wait("Terminal capture acknowledgement: " + name) {
                let path = output.appendingPathComponent("CAPTURE_ACK.json")
                guard let bytes = try? Data(contentsOf: path), bytes.count < 2048,
                      let ack = try? JSONSerialization.jsonObject(with: bytes) as? [String: Any] else { return false }
                return ack["schema_version"] as? Int == 1 && ack["name"] as? String == name
                    && ack["ordinal"] as? Int == ordinal
                    && (ack["readiness_only"] as? Bool == true) == readinessOnly
            }
            guard unchangedCaptureFrame() else {
                throw setupCaptureFailure("capture window/frame/tab group changed during external capture: state=\(name) window=\(target.windowNumber) expectedWindow=\(requiredWindowID) frame=\(target.frame) expectedSize=\(requiredFrameSize) tabs=\(target.tabbedWindows?.map(\.windowNumber) ?? [])")
            }
            if readinessOnly {
                record(name, source: "readiness-only", fraction: 0, width: 0, height: 0)
                log("readiness only: " + name + "; no image requested or produced")
                return
            }
            let image = output.appendingPathComponent(name + ".png")
            let attributes = try FileManager.default.attributesOfItem(atPath: image.path)
            guard attributes[.type] as? FileAttributeType == .typeRegular,
                  let size = attributes[.size] as? NSNumber, size.intValue > 8,
                  size.intValue <= 32 * 1024 * 1024 else { throw setupCaptureFailure("external PNG size refused") }
            let bytes = try Data(contentsOf: image)
            guard bytes.count == size.intValue, let bitmap = NSBitmapImageRep(data: bytes),
                  bitmap.pixelsWide > 100, bitmap.pixelsHigh > 100 else {
                throw setupCaptureFailure("external PNG refused")
            }
            if let expectedPixels = acceptedCapturePixelSize {
                guard bitmap.pixelsWide == expectedPixels.width, bitmap.pixelsHigh == expectedPixels.height else {
                    throw setupCaptureFailure("capture PNG dimensions changed within this fixed-window run: state=\(name) actual=\(bitmap.pixelsWide)x\(bitmap.pixelsHigh) expected=\(expectedPixels.width)x\(expectedPixels.height)")
                }
            } else {
                acceptedCapturePixelSize = (bitmap.pixelsWide, bitmap.pixelsHigh)
            }
            let fraction = WindowSelfCapture.opaqueSampleFraction(bitmap)
            record(name, source: "external-window-composited", fraction: fraction,
                   width: bitmap.pixelsWide, height: bitmap.pixelsHigh)
            log("external captured \(name).png (opaque=\(pct(fraction))%)")
            guard fraction >= WindowSelfCapture.completenessFloor else {
                throw setupCaptureFailure("external capture incomplete: " + name)
            }
        }
        let first = outcomes.count
        var expected: [String] = []
        for theme in themes {
            HarnessPrefs.store.set(theme, forKey: ThemePrefs.modeKey)
            window.appearance = NSAppearance(named: theme == "light" ? .aqua : .darkAqua)
            window.contentView?.layoutSubtreeIfNeeded()
            try await Task.sleep(nanoseconds: 1_000_000_000)
            let name = "harbor-01-chat-overview-" + theme
            expected.append(name); try await photograph(name, window: window)
        }
        // Settings uses its existing navigation and loader against isolated state.
        HarnessPrefs.store.set("agents", forKey: "commandem.settingsTab")
        try await command("settings")
        for theme in themes {
            HarnessPrefs.store.set(theme, forKey: ThemePrefs.modeKey)
            window.appearance = NSAppearance(named: theme == "light" ? .aqua : .darkAqua)
            window.contentView?.layoutSubtreeIfNeeded()
            try await Task.sleep(nanoseconds: 1_000_000_000)
            let name = "harbor-02-settings-agents-" + theme
            expected.append(name); try await photograph(name, window: window)
        }
        // Use the ordinary Plan refresh over the real private queue store. A
        // source-seeded queued run is illustrative and has no worker or outcome.
        HarnessPrefs.store.set("activity", forKey: "commandem.planSort")
        try await command(WorkPane.plan.command)
        guard UserDefaults.standard.string(forKey: "commandem.planSort") == "activity" else {
            throw setupCaptureFailure("Activity sort preference changed")
        }
        for theme in themes {
            HarnessPrefs.store.set(theme, forKey: ThemePrefs.modeKey)
            window.appearance = NSAppearance(named: theme == "light" ? .aqua : .darkAqua)
            window.contentView?.layoutSubtreeIfNeeded()
            try await Task.sleep(nanoseconds: 1_000_000_000)
            let name = "harbor-03-plan-active-now-" + theme
            expected.append(name); try await photograph(name, window: window)
        }
        try await command(WorkPane.closeCommand)
        // Standalone product Overview through the shipped tab route. Closing
        // only this known demo companion preserves the hero's distinct split shot.
        try await command("seededCapture:single")
        try await command("tab:" + ProjectDetailView.Tab.overview.rawValue)
        guard ChatRegistry.shared.viewState(for: project).tab == .overview else {
            throw setupCaptureFailure("standalone Overview route changed")
        }
        for theme in themes {
            HarnessPrefs.store.set(theme, forKey: ThemePrefs.modeKey)
            window.appearance = NSAppearance(named: theme == "light" ? .aqua : .darkAqua)
            window.contentView?.layoutSubtreeIfNeeded()
            try await Task.sleep(nanoseconds: 1_000_000_000)
            let name = "harbor-05-overview-" + theme
            expected.append(name); try await photograph(name, window: window)
        }
        let historyOutcomeStart = outcomes.count
        do {
            // Restore the normal Chat route before creating the saved source.
            try await command("tab:" + ProjectDetailView.Tab.chat.rawValue)
            // Only after strict demo admission may this harness create a fictional
            // local rollout. The real CLI derives source IDs/revisions and bounded
            // metadata; no wire response, completed tool, receipt or gate is forged.
            let session = "harbor-capture-history"
            let source = demo.root.appendingPathComponent("providers/codex/sessions", isDirectory: true)
            try FileManager.default.createDirectory(at: source, withIntermediateDirectories: false,
                attributes: [.posixPermissions: 0o700])
            let records = seededHeroSavedRecords(workingDirectory: demo.root.appendingPathComponent("projects/harbor-desk").path)
            let lines = try records.map { try JSONSerialization.data(withJSONObject: $0, options: [.sortedKeys]) }
            var bytes = Data()
            for line in lines { bytes.append(line); bytes.append(10) }
            let rollout = source.appendingPathComponent("rollout-" + session + ".jsonl")
            try bytes.write(to: rollout, options: [.withoutOverwriting])
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: rollout.path)
            let pane = ChatRegistry.shared.viewState(for: project)
            pane.chatAgent = "codex"; pane.chatWorkbench = false
            pane.chatPick = .providerResume("codex", session)
            let namespace = pane.prefKey
            let candidate = ChatStartupHistory.Candidate(project: project, namespace: namespace,
                provider: "codex", account: "default", session: session, workbench: false)
            guard ChatStartupHistory.isCurrent(candidate), !chat.everStarted, !chat.isRunning,
                  let executable = ChatHistoryExecutableIdentity.inspect(demo.cli.path) else {
                throw setupCaptureFailure("fictional saved session source binding")
            }
            chat.messages = []
            await chat.restoreStartupHistory(candidate, executable: executable,
                stillCurrent: { ChatStartupHistory.isCurrent(candidate) })
            guard let projection = chat.savedHistory, projection.scope.session == session,
                  projection.rows.count == 14, !projection.metadata.hasMore,
                  projection.messages.allSatisfy({ !$0.sourceID.isEmpty && !$0.recordRevision.isEmpty }) else {
                throw setupCaptureFailure("real CLI did not admit all fourteen fictional source rows")
            }
            chat.lastError = nil
            HarnessPrefs.store.set(true, forKey: ChatAppearancePrefs.foldStepsKey)
            // Keep the default shipped document renderer. The binding leaf
            // registers only its own already-configured presentation, weakly.
            TestPrefsOverride.defaults.set(false, forKey: AppKitTranscriptView.defaultsKey)
            try await command("tab:" + ProjectDetailView.Tab.overview.rawValue)
            try await command("tab:" + ProjectDetailView.Tab.chat.rawValue)
            func documents() throws -> [NSTextView] {
                guard let root = window.contentView else { return [] }
                var pending = [root], seen = Set<ObjectIdentifier>(), result: [NSTextView] = []
                while let view = pending.popLast() {
                    guard seen.insert(ObjectIdentifier(view)).inserted else { continue }
                    guard seen.count <= 4096 else { throw setupCaptureFailure("owned native tree exceeded bound") }
                    if let text = view as? NSTextView, text.window === window,
                       !text.isHiddenOrHasHiddenAncestor { result.append(text) }
                    pending.append(contentsOf: view.subviews)
                }
                return result
            }
            var mounted: ChatHistoryPresentation?
            try await wait("actual pane history presentation registered") {
                mounted = mountedSeededHistory(chat: chat, project: project, window: window)
                return mounted != nil
            }
            guard let mounted else { throw setupCaptureFailure("actual pane history presentation disappeared") }
            chat.lastError = nil // the unchanged demo provider-start refusal remains active
            mounted.browseSavedHistory() // ordinary production semantic action, not a click claim
            try await wait("actual saved state and collapsed native document") {
                guard mountedSeededHistory(chat: chat, project: project, window: window) === mounted, mounted.isBrowsing else { return false }
                return try documents().filter { text in
                    guard let owner = text.delegate as? TranscriptDocView.Coordinator,
                          !owner.dismantled, owner.historyViewport === mounted.viewport,
                          owner.historyViewport?.currentToken != nil else { return false }
                    return text.string.contains("3 saved steps")
                }.count == 1
            }
            // The header reads this actual presentation's browsing state. Pixel
            // acceptance still requires inspecting the final capture, never AX.
            for theme in themes {
                HarnessPrefs.store.set(theme, forKey: ThemePrefs.modeKey)
                window.appearance = NSAppearance(named: theme == "light" ? .aqua : .darkAqua)
                window.contentView?.layoutSubtreeIfNeeded()
                try await Task.sleep(nanoseconds: 1_000_000_000)
                let name = "harbor-04-saved-history-" + theme
                expected.append(name); try await photograph(name, window: window)
            }
        } catch {
            if outcomes.count > historyOutcomeStart { outcomes.removeSubrange(historyOutcomeStart...) }
            stateFailures.append(["state": "saved-history", "error": String(describing: error)])
            throw error // defer retains earlier images and records this refusal; it is not waived.
        }
        let shots = Array(outcomes.dropFirst(first))
        guard shots.map(\.name) == expected,
              shots.allSatisfy({ readinessOnly ? $0.source == "readiness-only"
                  : $0.source == "external-window-composited" && $0.fraction >= WindowSelfCapture.completenessFloor }),
              readinessOnly || shots.allSatisfy({ FileManager.default.fileExists(atPath: output.appendingPathComponent($0.name + ".png").path) }) else {
            throw setupCaptureFailure("exact complete composited seeded captures required")
        }
        log("seeded hero: fictional four-turn dialogue; real Harbor planning and Git; no provider, receipt or verified-outcome fixture")
    }
#endif

    /// DIAG: why a composited capture was unavailable. Logs the chosen window, the
    /// screen-capture preflight, every window that passes mainWindow()'s predicate
    /// and the chosen window's WindowServer row. Read-only.
    @MainActor
    private static func diagnoseWindows(chosen win: NSWindow) {
        log("DIAG chosen window=\(win.windowNumber) preflight=\(CGPreflightScreenCaptureAccess())")
        for w in NSApp.windows where w.isVisible && !(w is NSPanel)
            && (w.contentView?.bounds.width ?? 0) > 500 && (w.contentView?.bounds.height ?? 0) > 300 {
            let row = (CGWindowListCopyWindowInfo(.optionIncludingWindow, CGWindowID(w.windowNumber))
                as? [[String: Any]])?.first
            log("DIAG candidate number=\(w.windowNumber) class=\(type(of: w)) visible=\(w.isVisible) key=\(w.isKeyWindow) "
                + "frame=\(w.frame) occlusionVisible=\(w.occlusionState.contains(.visible)) activeSpace=\(w.isOnActiveSpace) "
                + "chosen=\(w === win) server=\(String(describing: row))")
        }
    }

    // The main Commandem document window (the wide split-view window, not a
    // menu-bar popover / panel / dialog sheet).
    private static func mainWindow() -> NSWindow? {
        let candidates = NSApp.windows.filter { w in
            w.isVisible && !(w is NSPanel)
                && (w.contentView?.bounds.width ?? 0) > 500
                && (w.contentView?.bounds.height ?? 0) > 300
        }
        // Harness mode can hold two same-class windows; only one is composited by the
        // WindowServer (DIAG 2026-11-19: the first had no server row, the second was on screen).
        return MainWindowSelection.pick(candidates, serverOnScreen: { w in
            let row = (CGWindowListCopyWindowInfo(.optionIncludingWindow, CGWindowID(w.windowNumber))
                as? [[String: Any]])?.first
            return (row?[kCGWindowIsOnscreen as String] as? Bool) == true
                || (row?[kCGWindowIsOnscreen as String] as? Int) == 1
        })
    }

    // Render the main window to <dir>/<name>.png.
    //
    // Two capture paths, tried BEST-FIRST, EVERY call, with no opt-in
    // (Mission m-59b6972f, coordinator finding 2026-10-21 -- see this
    // file's header comment for the full correction):
    //  1) CGWindowListCreateImage of the window -- captures the COMPOSITED
    //     window exactly as shown, INCLUDING layer-hosted content the next
    //     path misses (the NavigationSplitView sidebar, and any other
    //     Core-Animation-hosted SwiftUI surface). Needs the Screen Recording
    //     permission; absent it, the call silently returns a blank/nil
    //     image rather than prompting, which `opaqueSampleFraction` catches
    //     below `completenessFloor` -- so attempting it unconditionally
    //     costs nothing and never surfaces a TCC consent dialog.
    //  2) cacheDisplay on the content view -- no permission needed, renders
    //     the laid-out NSView hierarchy, but cannot composite CA-hosted
    //     content (the sidebar, and apparently more than just the sidebar --
    //     see the "OPEN FOLLOW-UP" note in CLAUDE.md). Used only when (1)
    //     was unavailable or itself came out incomplete.
    // Every call is recorded in `outcomes` (name/source/fraction) for the
    // end-of-run CAPTURE SUMMARY in `run`, which is how an incomplete state
    // becomes a loud failure instead of something a human has to notice by
    // eye in a PNG viewer.
    //
    // `window` overrides the default main-window lookup -- needed for any
    // state presented as a REAL attached NSWindow (a `.sheet`, a popover)
    // rather than an in-window "super-pane" overlay: `mainWindow()` matches
    // the first VISIBLE window over the given size floor, and a sizable
    // `.sheet` (AgentModelSettingsView's own `minWidth: 760, minHeight:
    // 560`) satisfies that floor too, so without an explicit override the
    // capture can silently land back on the UNCHANGED main window behind
    // the sheet instead of the sheet itself (see the saved-views popover's
    // own dedicated capture path for the same class of issue).
    @MainActor
    static func capture(_ name: String, window: NSWindow? = nil) {
        guard let dir, let win = window ?? mainWindow(), let cv = win.contentView else {
            log("no window yet for \(name)")
            record(name, source: "none", fraction: 0)
            return
        }
        let out = URL(fileURLWithPath: dir)
        try? FileManager.default.createDirectory(at: out, withIntermediateDirectories: true)
        let dst = out.appendingPathComponent("\(name).png")

        if hostOccluded(win) && !planted("blank:\(name)") {
            skipVMOnly("capture \(name): window occluded on the host, nothing drawn to capture")
            return
        }

        // Planted-bug control: blank this one window (transparent and content
        // hidden, so neither the composited nor the cacheDisplay path can draw
        // it). The completeness check must report it INCOMPLETE and fail the run.
        if planted("blank:\(name)") {
            let wasAlpha = win.alphaValue
            win.alphaValue = 0
            cv.isHidden = true
            log("PLANTED blank:\(name) -- this capture must come out INCOMPLETE")
            defer { win.alphaValue = wasAlpha; cv.isHidden = false }
            // The compositor applies the change asynchronously; without this the VM captured
            // the pre-blank frame (100% opaque) and the control stayed green (found 2026-11-28).
            cv.displayIfNeeded(); win.displayIfNeeded(); CATransaction.flush()
            RunLoop.current.run(until: Date().addingTimeInterval(0.6))
            captureBody(name, win, cv, dst)
            return
        }
        captureBody(name, win, cv, dst)
    }

    private static func requiresRetina(_ name: String) -> Bool {
        name.hasPrefix("cw-") && ProcessInfo.processInfo.environment["COMMANDEM_CW_RETINA"] == "1"
    }

    @MainActor
    private static func captureBody(_ name: String, _ win: NSWindow, _ cv: NSView, _ dst: URL) {
        let retina = requiresRetina(name)
        if retina && win.backingScaleFactor != 2 {
            log("INCOMPLETE \(name): 2x backing required; window has \(win.backingScaleFactor)x")
            record(name, source: "none", fraction: 0)
            return
        }
        if let cg = compositedImage(win) {
            if retina && (cg.width < Int(cv.bounds.width * 2) || cg.height < Int(cv.bounds.height * 2)) {
                log("INCOMPLETE \(name): compositor supplied \(cg.width)x\(cg.height) pixels below 2x")
                record(name, source: "none", fraction: 0)
                return
            }
            let bitmap = NSBitmapImageRep(cgImage: cg)
            if retina { bitmap.size = NSSize(width: CGFloat(cg.width) / 2, height: CGFloat(cg.height) / 2) }
            let fraction = WindowSelfCapture.opaqueSampleFraction(bitmap)
            if fraction >= WindowSelfCapture.completenessFloor,
               let png = bitmap.representation(using: .png, properties: [:]) {
                try? png.write(to: dst)
                record(name, source: "composited", fraction: fraction)
                log("wrote \(name).png (composited, opaque=\(pct(fraction))%)")
                return
            }
            log("composited capture for \(name) incomplete (opaque=\(pct(fraction))%); "
                + "falling back to cacheDisplay")
        } else {
            let onScreen = ((CGWindowListCopyWindowInfo(.optionIncludingWindow, CGWindowID(win.windowNumber))
                as? [[String: Any]])?.first) != nil
            log("composited capture for \(name) unavailable ("
                + (onScreen ? "Screen Recording preflight denied" : "window \(win.windowNumber) is not on screen for the WindowServer")
                + "); falling back to cacheDisplay")
            diagnoseWindows(chosen: win)
        }

        if retina {
            log("INCOMPLETE \(name): no complete native 2x compositor capture")
            record(name, source: "none", fraction: 0)
            return
        }

        // Fallback: cacheDisplay (no Screen Recording permission needed).
        let b = cv.bounds
        guard b.width > 1, b.height > 1,
              let rep = cv.bitmapImageRepForCachingDisplay(in: b) else {
            log("no bitmap rep for \(name)")
            record(name, source: "cacheDisplay", fraction: 0)
            return
        }
        rep.size = b.size
        cacheDisplayCorrectly(cv, in: b, to: rep, window: win)
        guard let png = rep.representation(using: .png, properties: [:]) else {
            log("png encode failed for \(name)")
            record(name, source: "cacheDisplay", fraction: 0)
            return
        }
        do {
            try png.write(to: dst)
            // `cacheDisplay` cannot COMPOSITE Core-Animation-hosted SwiftUI
            // content at all (this file's header comment names the
            // mechanism); proven on live-10-agent-builder.png (Mission
            // m-59b6972f) at a measured 0.0 opaque fraction -- an almost
            // entirely TRANSPARENT bitmap, which an image viewer renders as
            // a misleading plain white field rather than visibly "missing".
            // Reaching this fallback at all now means the compositor path
            // above was unavailable or incomplete FOR THIS CAPTURE (logged
            // above); record + log the measured fraction either way instead
            // of silently claiming a faithful capture.
            let fraction = WindowSelfCapture.opaqueSampleFraction(rep)
            record(name, source: "cacheDisplay", fraction: fraction)
            if fraction < WindowSelfCapture.completenessFloor {
                log("wrote \(name).png (cacheDisplay) -- INCOMPLETE: only "
                    + "\(pct(fraction))% of the sampled grid is opaque. "
                    + "This view is likely Core-Animation-hosted SwiftUI content "
                    + "cacheDisplay cannot composite, and the compositor path above "
                    + "was unavailable -- grant this debug build Screen Recording "
                    + "(see signing-identity.sh for the persistent-identity setup "
                    + "that keeps the grant across rebuilds).")
            } else {
                log("wrote \(name).png (cacheDisplay, opaque=\(pct(fraction))%)")
            }
        } catch {
            log("write failed for \(name): \(error)")
            record(name, source: "cacheDisplay", fraction: 0)
        }
    }

    /// REVIEW FOLLOW-UP (width-fit loop): scripted live window resize across the
    /// fit thresholds, shrinking then growing back, with the bars' chip rebuild and
    /// fit-change counters read after every step and again after an idle wait. A
    /// stable layout shows no change in either counter during the idle wait, no
    /// rebuilds at all from resizing, and the same mode at the same width in both
    /// directions.
    @MainActor
    static func resizeFitPass() async {
        guard let win = mainWindow(), let content = win.contentView else { log("resize-fit: no window"); return }
        func allBars(_ v: NSView) -> [ProjectGroupChipBarView] {
            (v as? ProjectGroupChipBarView).map { [$0] } ?? v.subviews.flatMap(allBars)
        }
        func sleep(_ s: Double) async { try? await Task.sleep(nanoseconds: UInt64(s * 1_000_000_000)) }
        let original = win.frame
        let floor = max(win.minSize.width, 900)
        let down = stride(from: original.width, through: floor, by: -150).map { $0 }
        let widths = down + down.dropLast().reversed()
        let rebuildsAtStart = allBars(content).map(\.rebuildCount)
        var modeAtWidth: [Int: [String]] = [:]
        var unstable = false
        for (i, w) in widths.enumerated() {
            win.setFrame(NSRect(x: original.minX, y: original.minY, width: w, height: original.height), display: true)
            await sleep(0.5)
            let bars = allBars(content)
            let first = bars.map { ($0.rebuildCount, $0.fitChangeCount) }
            await sleep(0.5)
            let second = bars.map { ($0.rebuildCount, $0.fitChangeCount) }
            let steady = zip(first, second).allSatisfy { $0 == $1 }
            if !steady { unstable = true }
            let modes = bars.map { "\($0.fitMode)" }
            modeAtWidth[Int(w), default: []].append(modes.joined(separator: "/"))
            let overflow = bars.map { bar -> CGFloat in
                let chips = bar.arrangedSubviews.compactMap { $0 as? ProjectGroupChipView }
                return max(0, (chips.last?.frame.maxX ?? 0) - bar.bounds.width)
            }.max() ?? 0
            log("resize-fit: step \(i) width=\(Int(w)) bars=\(bars.count) modes=\(modes) "
                + "rebuilds=\(bars.map(\.rebuildCount)) fitChanges=\(bars.map(\.fitChangeCount)) "
                + "idle-steady=\(steady) overflow=\(overflow)")
            if i == down.count - 1 || i == 0 || i == widths.count / 4 { capture("live-15l-bar7-resize-\(Int(w))-step\(i)") }
        }
        let rebuildsAtEnd = allBars(content).map(\.rebuildCount)
        let symmetric = modeAtWidth.values.allSatisfy { Set($0).count == 1 }
        log("resize-fit: rebuilds during resize \(zip(rebuildsAtEnd, rebuildsAtStart).map { $0 - $1 }) "
            + "same-example-account=\(symmetric) "
            + ((!unstable && symmetric) ? "(PASS)" : "(FAIL)"))
        win.setFrame(original, display: true)
        await sleep(0.6)
    }

    /// Presses the project toolbar button titled `title` through the bar's own
    /// click path (the harness equivalent of a mouse click on the chip).
    @MainActor
    static func pressProjectButton(_ title: String) {
        func findBar(_ v: NSView) -> ProjectGroupChipBarView? {
            if let b = v as? ProjectGroupChipBarView { return b }
            for sub in v.subviews { if let b = findBar(sub) { return b } }
            return nil
        }
        guard let content = mainWindow()?.contentView, let bar = findBar(content),
              bar.pressForHarness(titled: title) else {
            log("no project toolbar button titled \(title)")
            return
        }
    }

    private static func pct(_ fraction: Double) -> Int { Int((fraction * 100).rounded()) }

    // compositedImage grabs the fully-composited window via the window
    // server. Returns nil when Screen Recording permission is absent (the
    // call itself returns nil/a degenerate image rather than prompting) or
    // the window id is invalid; the caller measures `opaqueSampleFraction`
    // on whatever comes back rather than trusting a cheap few-pixel sniff,
    // since a window that composites SOME but not all of its content (seen
    // on the Fleet/Settings windows before this file's other fixes) must
    // not be mistaken for a complete capture.
    @MainActor
    private static func compositedImage(_ win: NSWindow) -> CGImage? {
        let wid = CGWindowID(win.windowNumber)
        guard wid != 0,
              let cg = CGWindowListCreateImage(.null, .optionIncludingWindow, wid,
                                               [.boundsIgnoreFraming, .bestResolution]),
              cg.width > 1, cg.height > 1 else { return nil }
        return cg
    }

    // Harness-only scripted Settings state with actual attached-sheet checks.
    // Entry is not a Settings button press; the existing live gate owns calls.
    private static func setupCaptureFailure(_ detail: String) -> NSError {
        NSError(domain: "AgentSetupLiveCapture", code: 1,
                userInfo: [NSLocalizedDescriptionKey: "INVALID_INSTRUMENT: " + detail])
    }

    @MainActor
    private static func setupSelectorText(_ node: NSObject, _ name: String) -> String? {
        let selector = NSSelectorFromString(name)
        guard node.responds(to: selector) else { return nil }
        return node.perform(selector)?.takeUnretainedValue() as? String
    }

    @MainActor
    private static func setupRole(_ node: NSObject) -> NSAccessibility.Role? {
        if let ax = node as? any NSAccessibilityProtocol { return ax.accessibilityRole() }
        let ax: AnyObject = node
        if let role: NSAccessibility.Role = ax.accessibilityRole?() { return role }
        return (node.accessibilityAttributeValue(.role) as? String).map { NSAccessibility.Role(rawValue: $0) }
    }

    @MainActor
    private static func setupTexts(_ node: NSObject) -> [String] {
        [setupSelectorText(node, "accessibilityValue"),
         setupSelectorText(node, "accessibilityLabel"),
         setupSelectorText(node, "accessibilityTitle"),
         node.accessibilityAttributeValue(.value) as? String,
         node.accessibilityAttributeValue(.description) as? String,
         node.accessibilityAttributeValue(.title) as? String].compactMap { $0 }
    }

    @MainActor
    private static func setupNodes(_ root: NSView) throws -> [NSObject] {
        var pending: [NSObject] = [root], seen = Set<ObjectIdentifier>(), result: [NSObject] = []
        while !pending.isEmpty, seen.count < 2048 {
            let node = pending.removeFirst()
            guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
            result.append(node)
            func append(_ values: [Any]?) throws {
                guard let values else { return }
                guard values.count <= 2048 else { throw setupCaptureFailure("setup child array exceeded bound") }
                for value in values {
                    guard let child = value as? NSObject else { throw setupCaptureFailure("non-object setup child") }
                    pending.append(child)
                }
            }
            if let ax = node as? any NSAccessibilityProtocol {
                try append(ax.accessibilityChildren())
                try append(ax.accessibilityContents())
            } else {
                let ax: AnyObject = node
                try append(ax.accessibilityChildren?())
                try append(ax.accessibilityContents?())
            }
            // Keep legacy provider arrays raw and index within the cap.
            for attribute in [NSAccessibility.Attribute.children, .contents] {
                if let raw = node.accessibilityAttributeValue(attribute) as? NSArray {
                    guard raw.count <= 2048 else { throw setupCaptureFailure("raw setup child array exceeded bound") }
                    for index in 0..<raw.count {
                        guard let child = raw.object(at: index) as? NSObject else {
                            throw setupCaptureFailure("non-object raw setup child")
                        }
                        pending.append(child)
                    }
                }
            }
            if let view = node as? NSView { pending += view.subviews }
        }
        guard pending.isEmpty else { throw setupCaptureFailure("setup traversal exceeded bound") }
        return result
    }

    @MainActor
    private static func setupButton(in window: NSWindow, identifier: String) throws -> NSObject {
        guard let root = window.contentView else { throw setupCaptureFailure("setup window has no content") }
        let matches = try setupNodes(root).filter { node in
            setupRole(node) == .button && (setupSelectorText(node, "accessibilityIdentifier")
                ?? (node.accessibilityAttributeValue(.identifier) as? String)) == identifier
        }
        guard matches.count == 1, let node = matches.first else {
            throw setupCaptureFailure("expected one actual setup button; matching=\(matches.count)")
        }
        return node
    }

    @MainActor
    private static func pressSetupButton(_ node: NSObject, in window: NSWindow) throws {
        let ax: AnyObject = node
        let enabled: Bool?
        if let accessible = node as? any NSAccessibilityProtocol { enabled = accessible.isAccessibilityEnabled() }
        else if let value: Bool = ax.isAccessibilityEnabled?() { enabled = value }
        else if let number = node.accessibilityAttributeValue(.enabled) as? NSNumber,
                number.doubleValue == 0 || number.doubleValue == 1 { enabled = number.boolValue }
        else { enabled = nil }
        guard enabled == true, let root = window.contentView else {
            throw setupCaptureFailure("setup button is disabled or detached")
        }
        let frame: NSRect?
        if let view = node as? NSView { frame = window.convertToScreen(view.convert(view.bounds, to: nil)) }
        else if let accessible = node as? any NSAccessibilityProtocol { frame = accessible.accessibilityFrame() }
        else { frame = ax.accessibilityFrame?() }
        let bounds = window.convertToScreen(root.convert(root.bounds, to: nil))
        guard let frame, [frame.minX, frame.minY, frame.width, frame.height].allSatisfy({ $0.isFinite }),
              frame.width > 0, frame.height > 0, bounds.insetBy(dx: -1, dy: -1).contains(frame) else {
            throw setupCaptureFailure("setup button is outside its owned window")
        }
        if let button = node as? NSButton { button.performClick(nil) }
        else if let accessible = node as? any NSAccessibilityProtocol { _ = accessible.accessibilityPerformPress() }
        else {
            guard node.responds(to: NSSelectorFromString("accessibilityPerformPress")) else {
                throw setupCaptureFailure("setup native press unavailable")
            }
            _ = ax.accessibilityPerformPress?()
        }
    }

    @MainActor
    private static func observedSetupDonePoint(in sheet: NSWindow, expectedTitle: String) async throws -> NSPoint? {
        guard let image = CGWindowListCreateImage(.null, .optionIncludingWindow,
                  CGWindowID(sheet.windowNumber), [.boundsIgnoreFraming, .bestResolution]) else {
            log("agent-setup: pixel observation unavailable (CGWindowListCreateImage returned nil)")
            return nil
        }
        let frame = sheet.contentRect(forFrameRect: sheet.frame)
        // OCR can be unavailable (a VM without the Vision runtime throws nilError). That is
        // not a capture failure: the accessibility path (enabled in activation mode) is the
        // other way to observe the sheet, and the caller times out loudly if neither works.
        let button = (try? await Task.detached(priority: .utility) { () -> CGPoint? in
            let request = VNRecognizeTextRequest()
            request.usesCPUOnly = true
            request.recognitionLevel = .accurate
            request.recognitionLanguages = ["en-US"]
            do { try VNImageRequestHandler(cgImage: image).perform([request]) }
            catch {
                FileHandle.standardError.write(Data("commandem-livesnapshot: agent-setup OCR failed: \(error)\n".utf8))
                throw error
            }
            let texts = request.results ?? []
            FileHandle.standardError.write(Data("commandem-livesnapshot: agent-setup OCR saw \(texts.count) line(s): \(texts.prefix(40).compactMap { $0.topCandidates(1).first?.string }.joined(separator: " | "))\n".utf8))
            let titles = texts.filter { $0.topCandidates(1).first?.string == expectedTitle }
            let done = texts.filter { $0.topCandidates(1).first?.string == "Done" && $0.boundingBox.midY > 0.85 }
            guard titles.count == 1, done.count == 1, let box = done.first?.boundingBox else { return nil }
            return CGPoint(x: box.midX, y: box.midY)
        }.value) ?? nil
        guard let button, sheet.isVisible, sheet.contentRect(forFrameRect: sheet.frame) == frame else { return nil }
        return sheet.convertPoint(fromScreen: NSPoint(x: frame.minX + button.x * frame.width,
                                                      y: frame.minY + button.y * frame.height))
    }

    /// Builds the down/up pair for a synthetic click at `point` in `sheet`.
    static func setupClickEvents(at point: NSPoint, windowNumber: Int) -> (down: NSEvent, up: NSEvent)? {
        let time = ProcessInfo.processInfo.systemUptime
        guard let down = NSEvent.mouseEvent(with: .leftMouseDown, location: point, modifierFlags: [],
                timestamp: time, windowNumber: windowNumber,
                context: nil, eventNumber: 0, clickCount: 1, pressure: 1),
              let up = NSEvent.mouseEvent(with: .leftMouseUp, location: point, modifierFlags: [],
                timestamp: time + 0.01, windowNumber: windowNumber,
                context: nil, eventNumber: 1, clickCount: 1, pressure: 0) else { return nil }
        return (down, up)
    }

    @MainActor
    static func pressObservedSetupDone(_ point: NSPoint, in sheet: NSWindow,
                                       post: ((NSEvent) -> Void)? = nil) throws {
        guard let (down, up) = setupClickEvents(at: point, windowNumber: sheet.windowNumber) else {
            throw setupCaptureFailure("could not construct a click at the observed Done button")
        }
        // Never sendEvent synchronously: a control's mouse-down tracking
        // (NSControlTrackMouse) waits for the mouse-up, and with the up only
        // sent after sendEvent returns it waits forever (macOS 15). Queue
        // both on the application and return, so the run loop delivers them
        // in order.
        let post = post ?? { NSApp.postEvent($0, atStart: false) }
        post(down)
        post(up)
    }

    @MainActor
    private static func captureAgentSetup() async throws {
        let rawAgent = TestPrefsOverride.defaults.string(forKey: ChatAgentPrefs.defaultKey) ?? "claude"
        let expectedAgent = ChatAgentPrefs.all.contains(rawAgent) ? rawAgent : "claude"
        let expectedProfile = AgentAccountPrefs.global(agent: expectedAgent)
        let expectedTitle = "Set up " + ChatAgentPrefs.label(expectedAgent)
        let originalSheets = Dictionary(uniqueKeysWithValues: NSApp.windows.compactMap { window in
            window.attachedSheet.map { (ObjectIdentifier(window), ObjectIdentifier($0)) }
        })
        guard let parent = mainWindow(), parent.attachedSheet == nil else {
            throw setupCaptureFailure("Settings document window missing or already has an attached sheet")
        }
        func rejectOtherNewSheets() throws {
            for window in NSApp.windows where window !== parent {
                if let sheet = window.attachedSheet,
                   originalSheets[ObjectIdentifier(window)] != ObjectIdentifier(sheet) {
                    throw setupCaptureFailure("scripted request reached another sheet parent")
                }
            }
        }
        try rejectOtherNewSheets()
        NotificationCenter.default.post(name: agentSetupRequest, object: parent)
        log("agent-setup: requested scripted Settings setup in window \(parent.windowNumber), active=\(NSApp.isActive), key=\(parent.isKeyWindow); no Settings button press")
        let deadline = Date().addingTimeInterval(10)
        var reached: NSWindow?
        var doneFromPixels: NSPoint?
        var nextPixelObservation = Date().addingTimeInterval(0.6)
        var lastObservation = "no attached sheet"
        while Date() < deadline {
            try rejectOtherNewSheets()
            if let sheet = parent.attachedSheet {
                lastObservation = "attached sheet parent matches=\(sheet.sheetParent === parent), visible=\(sheet.isVisible)"
                if sheet.sheetParent === parent, sheet.isVisible, let content = sheet.contentView {
                    let nodes = try setupNodes(content)
                    let titles = nodes.filter { setupRole($0) == .staticText && setupTexts($0).contains(expectedTitle) }
                    let hasDone = (try? setupButton(in: sheet, identifier: "agent.setup.done")) != nil
                    lastObservation += ", expected title matches=\(titles.count), Done present=\(hasDone), ax nodes=\(nodes.count)"
                    if titles.count == 1 && hasDone {
                        reached = sheet
                        break
                    }
                    // An inactive fixture can render the entire sheet without
                    // publishing SwiftUI labels or buttons to the local AX tree.
                    if Date() >= nextPixelObservation {
                        doneFromPixels = try await observedSetupDonePoint(in: sheet, expectedTitle: expectedTitle)
                        if doneFromPixels != nil {
                            reached = sheet
                            break
                        }
                        nextPixelObservation = Date().addingTimeInterval(1)
                    }
                }
            }
            try await Task.sleep(nanoseconds: 100_000_000)
        }
        guard let sheet = reached, parent.attachedSheet === sheet, sheet.sheetParent === parent else {
            let windows = NSApp.windows.map { window in
                "\(window.windowNumber):visible=\(window.isVisible),key=\(window.isKeyWindow),sheet=\(window.attachedSheet?.windowNumber ?? -1)"
            }.joined(separator: "; ")
            log("agent-setup: window topology on timeout: " + windows)
            if let candidate = parent.attachedSheet {
                let rootType = candidate.contentView.map { String(describing: type(of: $0)) } ?? "missing"
                log("agent-setup: unverified sheet frame=\(candidate.frame) root=\(rootType)")
                capture("agent-setup-unverified-sheet", window: candidate)
                capture("agent-setup-parent-after-request", window: parent)
            }
            throw setupCaptureFailure("exact Agent Setup sheet did not appear: " + lastObservation)
        }
        try rejectOtherNewSheets()
        sheet.contentView?.layoutSubtreeIfNeeded()
        sheet.display()
        // The rendered Profile field is absent from the measured AX tree.
        // Record the source-selected expectation privately; actual Profile
        // identity requires independent review of this run's original PNG.
        guard let output = dir else { throw setupCaptureFailure("live capture directory missing") }
        let expectation = ["expected_provider": expectedAgent, "expected_profile": expectedProfile,
            "profile_observation": "manual_png_review_required",
            "identity_source": "global selection captured before scripted Settings request",
            "png_case": "live-14-agent-setup.png",
            "entry_delivery": "scripted Settings state; no Settings button press"]
        let identityURL = URL(fileURLWithPath: output).appendingPathComponent("live-14-agent-setup.identity.json")
        try JSONSerialization.data(withJSONObject: expectation, options: [.sortedKeys, .prettyPrinted])
            .write(to: identityURL, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: identityURL.path)
        let observation = doneFromPixels == nil ? "accessibility" : "composited pixels"
        log("agent-setup: observed actual attached title and Done via \(observation); Profile PNG review required")
        capture("live-14-agent-setup", window: sheet)
        try rejectOtherNewSheets()
        guard parent.attachedSheet === sheet, sheet.sheetParent === parent else {
            throw setupCaptureFailure("exact setup sheet changed before Done")
        }
        if let doneFromPixels {
            try pressObservedSetupDone(doneFromPixels, in: sheet)
        } else {
            try pressSetupButton(setupButton(in: sheet, identifier: "agent.setup.done"), in: sheet)
        }
        let dismissalDeadline = Date().addingTimeInterval(5)
        while Date() < dismissalDeadline, parent.attachedSheet != nil || sheet.isVisible {
            try rejectOtherNewSheets()
            try await Task.sleep(nanoseconds: 100_000_000)
        }
        try rejectOtherNewSheets()
        guard parent.attachedSheet == nil, !sheet.isVisible else {
            throw setupCaptureFailure("actual Done did not dismiss setup")
        }
        log("agent-setup: actual Done dismissed scripted state; Settings context retained")
    }

    // seedFixtureChats registers synthetic live chats so the assembled home's
    // chat-dependent sections (Chats rows, Live flow, the flow composer)
    // actually render under the harness. Without this the home review (C5)
    // found those sections appeared in NO capture, live or off-screen -- the
    // exact gap every shipped-broken home regression went through. Harness-
    // only: run() is guarded by `enabled`, and the process self-terminates.
    /// Enough transcript to overflow the chat pane at any window size the harness uses
    /// (40 turns, several lines each), so the jump-to-latest pill state has a scrollable
    /// document. The pill check needs the document more than 48 pt taller than the
    /// viewport; the two-message seed never got there, so that state skipped on every
    /// run (fable audit 2026-11-29).
    /// COMMANDEM_LIVE_SNAPSHOT_SEED_TURNS overrides the turn count (red control: 0 must skip; 1 already scrolls).
    static func longTranscript(endingAt end: Date, turns: Int? = nil) -> [CommandemChat.ChatMessage] {
        let turns = turns ?? Int(ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_SEED_TURNS"] ?? "") ?? 40
        return (0..<turns).flatMap { i -> [CommandemChat.ChatMessage] in
            let t = end.addingTimeInterval(Double(i - turns) * 6)
            return [
                .init(role: "user", text: "Step \(i + 1): check the next item on the list and tell me what you find.",
                      timestamp: t),
                .init(role: "assistant",
                      text: "Item \(i + 1) checked. The fixture output matched the expectation on the first pass.\n\n"
                          + "- the inputs were read once and compared against the stored baseline\n"
                          + "- nothing outside the working directory was touched\n"
                          + "- the follow-up for item \(i + 2) is queued behind this one",
                      timestamp: t.addingTimeInterval(3)),
            ]
        }
    }

    @MainActor
    private static func seedFixtureChats(model: CommandemModel) {
        let names = model.projects.prefix(2).map(\.name)
        let now = Date()
        if let first = names.first {
            let c = ChatRegistry.shared.chat(for: first)
            c.connected = true
            c.messages = [
                .init(role: "user", text: "add a CI badge to the README",
                      timestamp: now.addingTimeInterval(-520)),
                .init(role: "assistant",
                      text: "Added the badge and linked the workflow file; running the linter next to confirm nothing broke.",
                      timestamp: now.addingTimeInterval(-470)),
            ] + longTranscript(endingAt: now.addingTimeInterval(-300))
            log("seeded chat '\(first)': \(c.messages.count) message(s) (SEED_TURNS=\(ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_SEED_TURNS"] ?? "default"))")
        }
        if names.count > 1 {
            let c = ChatRegistry.shared.chat(for: names[1])
            c.connected = true
            c.busy = true
            c.messages = [
                .init(role: "user", text: "why is the e2e harness flaky on the trace case?",
                      timestamp: now.addingTimeInterval(-160)),
                .init(role: "assistant",
                      text: "The fixture session's mtime is racy; pinning it makes the ordering deterministic.",
                      timestamp: now.addingTimeInterval(-90)),
            ]
        }
    }

    /// Scrolls whatever scroll view sits under the middle of the content area by `dy` points with a
    /// synthetic wheel event routed through the responder chain, the way a trackpad would. Used where
    /// `scrollContent` cannot find the pane's scroll view (the Bridge reports no scrollable document).
    /// Logs the ancestor scroll view's offset before and after, so a capture can prove it moved.
    @MainActor
    private static func wheelScrollContent(by dy: CGFloat, label: String) {
        guard let cv = mainWindow()?.contentView else { return }
        let point = NSPoint(x: cv.bounds.midX + 80, y: cv.bounds.midY)
        guard let hit = cv.hitTest(point) else { log("clickwindow: \(label) wheel: nothing under the content center"); return }
        var view: NSView? = hit
        while let v = view, !(v is NSScrollView) { view = v.superview }
        let sv = view as? NSScrollView
        let before = sv?.contentView.bounds.origin.y ?? -1
        guard let cg = CGEvent(scrollWheelEvent2Source: nil, units: .pixel, wheelCount: 1,
                               wheel1: Int32(-dy), wheel2: 0, wheel3: 0),
              let event = NSEvent(cgEvent: cg) else { return }
        hit.scrollWheel(with: event)
        log("clickwindow: \(label) wheel \(Int(dy)) via \(type(of: hit)) -> \(sv.map { String(describing: type(of: $0)) } ?? "no scroll view") offset \(before) -> \(sv?.contentView.bounds.origin.y ?? -1)")
    }

    @MainActor
    private static func allTextViews(_ v: NSView, into out: inout [NSTextView]) {
        if let tv = v as? NSTextView { out.append(tv) }
        v.subviews.forEach { allTextViews($0, into: &out) }
    }

    /// Logs, for every NSTextView in the window, its effective appearance and what the dynamic
    /// text-background color resolves to under it and under the drawing context's current appearance.
    @MainActor
    private static func logPlanColorEvidence() {
        guard let root = mainWindow()?.contentView else { return }
        var tvs: [NSTextView] = []
        allTextViews(root, into: &tvs)
        func lum(_ c: NSColor) -> String {
            let d = c.usingColorSpace(.deviceRGB) ?? c
            return String(format: "%.2f", d.redComponent)
        }
        log("clickwindow: plan evidence: window=\(mainWindow()?.effectiveAppearance.name.rawValue ?? "?") NSApp=\(NSApp.effectiveAppearance.name.rawValue) current=\(NSAppearance.current.name.rawValue) textViews=\(tvs.count)")
        for (i, tv) in tvs.enumerated() {
            var resolved = "?"
            tv.effectiveAppearance.performAsCurrentDrawingAppearance { resolved = lum(.textBackgroundColor) }
            let cur = lum(.textBackgroundColor)
            log("clickwindow: plan textview \(i) size=\(Int(tv.frame.width))x\(Int(tv.frame.height)) effective=\(tv.effectiveAppearance.name.rawValue) ownAppearance=\(tv.appearance?.name.rawValue ?? "nil") textBackground(viewAppearance)=\(resolved) textBackground(current)=\(cur) layoutManager=\(type(of: tv.layoutManager as Any))")
        }
    }

    @MainActor
    private static func forceTextViewsDark() {
        guard let root = mainWindow()?.contentView else { return }
        var tvs: [NSTextView] = []
        allTextViews(root, into: &tvs)
        for tv in tvs { tv.appearance = NSAppearance(named: .darkAqua); tv.needsDisplay = true }
        log("clickwindow: forced \(tvs.count) text view(s) to darkAqua")
    }

    enum ScrollSide { case tallest, left, right }

    /// Scrolls the tallest scroll view in the content area (right of the sidebar) to `y`
    /// points from the top, so a capture can frame a lower section. Logs what it found.
    @MainActor
    private static func scrollContent(to y: CGFloat, label: String, side: ScrollSide = .tallest) {
        guard let root = mainWindow()?.contentView else { return }
        var found: [NSScrollView] = []
        func walk(_ v: NSView) {
            if let sv = v as? NSScrollView, let doc = sv.documentView,
               sv.convert(sv.bounds, to: nil).minX > 40, doc.frame.height > sv.contentView.bounds.height + 1 { found.append(sv) }
            v.subviews.forEach(walk)
        }
        walk(root)
        let best: NSScrollView?
        switch side {
        case .tallest: best = found.max { ($0.documentView?.frame.height ?? 0) < ($1.documentView?.frame.height ?? 0) }
        case .left: best = found.min { $0.convert($0.bounds, to: nil).minX < $1.convert($1.bounds, to: nil).minX }
        case .right: best = found.max { $0.convert($0.bounds, to: nil).minX < $1.convert($1.bounds, to: nil).minX }
        }
        guard let sv = best, let doc = sv.documentView else { log("clickwindow: \(label) no scroll view"); return }
        let maxY = max(0, doc.frame.height - sv.contentView.bounds.height)
        let target = doc.isFlipped ? min(y, maxY) : max(0, maxY - y)
        sv.contentView.scroll(to: NSPoint(x: 0, y: target))
        sv.reflectScrolledClipView(sv.contentView)
        log("clickwindow: \(label) scrolled to y=\(target) of doc \(doc.frame.height) (view \(sv.contentView.bounds.height))")
    }

    /// COMMANDEM_LIVE_SNAPSHOT_ONLY=review (Review redesign lane D): the assembled window with the Review
    /// pane at 1024 and 1440 (items, files, diff, evidence, fixed action bar) and the per-project branch
    /// review with the whole-branch diff. Each capture must show the diff text and the Merge button, read
    /// from the real accessibility tree, not from the fixture. COMMANDEM_LIVE_SNAPSHOT_PLANT=review-blank
    /// blanks the diff document and the run must come out red.
    @MainActor
    private static func captureReview(model: CommandemModel) async -> Bool {
        func settle(_ seconds: Double) async {
            try? await Task.sleep(nanoseconds: UInt64(seconds * 1_000_000_000))
        }
        guard let window = mainWindow() else { log("Review scenes: no main window"); return false }
        let priorReview = ClickWindowCapture.review, priorDiff = ClickWindowCapture.reviewDiff
        let priorRows = ClickWindowCapture.branchRows, priorDiffs = ClickWindowCapture.branchDiffs
        let priorBlank = ReviewDiffPaneDocs.plantBlankDocument
        defer {
            ClickWindowCapture.review = priorReview; ClickWindowCapture.reviewDiff = priorDiff
            ClickWindowCapture.branchRows = priorRows; ClickWindowCapture.branchDiffs = priorDiffs
            ReviewDiffPaneDocs.plantBlankDocument = priorBlank
        }
        if planted("review-blank") {
            ReviewDiffPaneDocs.plantBlankDocument = true
            log("PLANTED review-blank -- the Review diff document is empty; this run must come out red")
        }
#if DEBUG
        ClickWindowCapture.review = BridgeFixtures.reviewDashboard
        ClickWindowCapture.reviewDiff = .ready(ReviewDiffSnapshotCatalog.diff)
#endif
        let patch = "diff --git a/first.txt b/first.txt\n@@ -0,0 +1 @@\n+first commit file\n"
            + "diff --git a/second.txt b/second.txt\n@@ -0,0 +1 @@\n+second commit file"
        let row = BranchReviewView.BranchRow(project: "Harbor API", dir: "/tmp/none", branch: "agent/fix-retry",
                                             diffStat: "2 files changed, 2 insertions(+)", reason: "done")
        ClickWindowCapture.branchRows = [row]
        ClickWindowCapture.branchDiffs = [row.id: patch]

        func texts() -> [String] {
            guard let root = window.contentView, let nodes = try? setupNodes(root) else { return [] }
            return nodes.flatMap { setupTexts($0) }
        }
        func hasButton(_ title: String) -> Bool {
            guard let root = window.contentView, let nodes = try? setupNodes(root) else { return false }
            return nodes.contains { setupRole($0) == .button && setupTexts($0).contains(title) }
        }
        var ok = true
        func require(_ name: String, _ condition: Bool, _ what: String) {
            if !condition { log("FAILING: Review scene \(name): \(what)"); ok = false }
        }
        for width in [1024, 1440] {
            let name = "live-review-\(width)"
            window.setContentSize(NSSize(width: CGFloat(width), height: 800))
            model.queueWindowCommand(WorkPane.review.command, because: "snapshot-capture")
            await settle(2.5)
            capture(name, window: window)
            let all = texts()
            require(name, all.contains { $0.contains("@@ -40,7") }, "the diff region has no diff text")
            require(name, hasButton("Merge") && hasButton("Reject"), "the action bar is missing")
            require(name, all.contains { $0.contains("to decide") }, "the count strip is missing")
            model.pendingWindowCommand = WorkPane.closeCommand
            await settle(0.8)
        }
        window.setContentSize(NSSize(width: 1280, height: 900))
        model.queueWindowCommand(WorkPane.branchReview.command, because: "snapshot-capture")
        await settle(2.5)
        capture("live-review-branch", window: window)
        let branchTexts = texts()
        require("live-review-branch", branchTexts.contains { $0.contains("+first commit file") }
                && branchTexts.contains { $0.contains("+second commit file") }, "the whole-branch diff is not shown")
        require("live-review-branch", hasButton("Merge"), "the Merge button is missing")
        model.pendingWindowCommand = WorkPane.closeCommand
        await settle(0.5)
        let shots = outcomes.suffix(3)
        require("captures", shots.count == 3 && shots.allSatisfy {
            $0.source == "composited" && $0.fraction >= WindowSelfCapture.completenessFloor
        }, "a Review capture came out incomplete")
        if ok { log("Review scenes: 1024, 1440 and branch review captured with diff and action bar present") }
        return ok
    }

    @MainActor
    private static func captureDebrief(model: CommandemModel) async -> Bool {
        func settle(_ seconds: Double) async {
            try? await Task.sleep(nanoseconds: UInt64(seconds * 1_000_000_000))
        }
        // Use the real Run Reports handoff with synthetic Debrief contents.
#if DEBUG
        DebriefView.liveFixtureLoader = { _ in DebriefFixture.decoded(DebriefFixture.realVacuousVerified) }
        defer { DebriefView.liveFixtureLoader = nil }
#endif
        model.openDebrief(runID: "r-real")
        let deadline = ProcessInfo.processInfo.systemUptime + 10
        let name = "live-10b-debrief"
        while ProcessInfo.processInfo.systemUptime < deadline {
            await settle(0.3)
            // Two main windows can share a frame. Inspect the actual owner of
            // the sheet and require the Debrief document in that sheet.
            let sheets = NSApp.windows.compactMap { host -> NSWindow? in
                guard host.isVisible, let sheet = host.attachedSheet, sheet.isVisible,
                      sheet.sheetParent === host, let content = sheet.contentView,
                      let nodes = try? setupNodes(content),
                      nodes.contains(where: { setupSelectorText($0, "accessibilityIdentifier") == "debrief.document"
                          || ($0.accessibilityAttributeValue(.identifier) as? String) == "debrief.document" })
                else { return nil }
                return sheet
            }
            if sheets.count == 1, let sheet = sheets.first {
                log("debrief sheet: window=\(sheet.windowNumber) parent=\(sheet.sheetParent?.windowNumber ?? 0)")
                capture(name, window: sheet)
                model.pendingWindowCommand = "debriefLiveClose"
                await settle(0.6)
                return outcomes.last.map { $0.name == name && $0.fraction >= WindowSelfCapture.completenessFloor } == true
            }
        }
        logAllWindows("debrief sheet missing or ambiguous")
        record(name, source: "none", fraction: 0)
        model.pendingWindowCommand = "debriefLiveClose"
        await settle(0.6)
        return false
    }

    /// The three website clickable-window screens (Chat, Bridge, Review) through
    /// the real entry points: the project Chat tab and the hosted work panes.
    @MainActor
    private static func captureClickWindow(model: CommandemModel) async -> Bool {
        func settle(_ s: Double) async { try? await Task.sleep(nanoseconds: UInt64(s * 1_000_000_000)) }
        // Midnight, dark, set explicitly on the prefs and on the window itself
        // (the earlier run rendered light content inside dark chrome).
        // Capture-only: marketing shots leave Gemini out of the profile menu. Normal runs never set this.
        setenv("COMMANDEM_CAPTURE_HIDE_PROVIDERS", "gemini", 1)
        HarnessPrefs.store.set("midnight", forKey: ThemePrefs.presetKey)
        HarnessPrefs.store.set("dark", forKey: ThemePrefs.modeKey)
        ClickWindowCapture.install()
        let priorReviewDiff = ClickWindowCapture.reviewDiff
        let priorBlankReview = ReviewDiffPaneDocs.plantBlankDocument
        defer {
            ClickWindowCapture.reviewDiff = priorReviewDiff
            ReviewDiffPaneDocs.plantBlankDocument = priorBlankReview
        }
        // Review's preview input suppresses live diff loading. Without a
        // matching preview diff the selected receipt stays on “Reading the diff”.
#if DEBUG
        ClickWindowCapture.reviewDiff = .ready(ClickWindowCapture.harborReviewDiff)
#endif
        ReviewDiffPaneDocs.plantBlankDocument = planted("review-blank")
        if ReviewDiffPaneDocs.plantBlankDocument {
            log("PLANTED review-blank -- the Review capture must refuse an empty diff")
        }
        if let w = mainWindow() {
            // App-wide too: the VM is in Light mode, and AppKit text views (the Plan list) took it.
            NSApp.appearance = NSAppearance(named: .darkAqua)
            w.appearance = NSAppearance(named: .darkAqua)
            NSWindow.allowsAutomaticWindowTabbing = false
            w.tabbingMode = .disallowed
            w.setContentSize(NSSize(width: ClickWindowCapture.windowSize.width, height: ClickWindowCapture.windowSize.height))
            w.contentView?.layoutSubtreeIfNeeded()
        }
        // The harness can hold two same-class windows and which one the WindowServer shows can
        // change; give every candidate the same size so the shown one is never left at 1080x680.
        for other in NSApp.windows where other.isVisible && !(other is NSPanel) && (other.contentView?.bounds.width ?? 0) > 500 {
            other.setContentSize(NSSize(width: ClickWindowCapture.windowSize.width, height: ClickWindowCapture.windowSize.height))
        }
        // The harness can hold two same-class windows, each with its own command handler and its own
        // sidebar and profile state. Commands went to one while the other was on screen (a collapsed
        // sidebar that never collapsed, default tabs). Keep only the window the WindowServer shows.
        if let keep = mainWindow() {
            for other in NSApp.windows where other !== keep && other.isVisible && !(other is NSPanel)
                && (other.contentView?.bounds.width ?? 0) > 500 && (other.contentView?.bounds.height ?? 0) > 300 {
                log("clickwindow: closing extra window \(other.windowNumber), keeping \(keep.windowNumber)")
                other.close()
            }
            await settle(1.0)
        }
        model.queueWindowCommand("overview", because: "snapshot-capture")
        await settle(2.0)
        let name = model.projects.first(where: { $0.name == "Harbor Desk" })?.name ?? model.projects.first?.name
        guard let name else { log("clickwindow: no project loaded"); return false }
        model.navigate(to: name)
        model.pendingWindowCommand = "clickwindowCapture:single"   // one pane, one toolbar
        await settle(1.5)
        let state = ChatRegistry.shared.viewState(for: name)
        // Three agent tabs (Claude, Codex, Antigravity) on the selected project, each
        // with its own fictional conversation about the lending desk.
        let now = Date()
        let pane = ChatRegistry.storageKey(for: name)
        while ChatTabStore.state(for: pane).ids.count < 3 { ChatTabStore.addTab(to: pane) }
        let tabIDs = ChatTabStore.state(for: pane).ids
        ClickWindowCapture.installOwnerProfile()
        var chats: [String: CommandemChat] = [:]
        let tabSetup: [(agent: String, model: String, account: String?)] = [
            ("claude", "sonnet", "work"), ("codex", "gpt-5-codex", "personal"), ("antigravity", "default", nil)]
        for (id, tab) in zip(tabIDs, tabSetup) {
            let key = ChatRegistry.chatTabKey(paneKey: pane, tab: id)
            if let account = tab.account {
                AgentAccountPrefs.set(account, agent: tab.agent, for: name, preferenceKey: key)
            }
            let vs = ChatRegistry.shared.viewState(project: name, key: key)
            vs.chatAgent = tab.agent
            vs.chatModel = tab.model
            let c = ChatRegistry.shared.chat(project: name, key: key, agent: tab.agent)
            c.connected = true
            c.lastError = nil
            chats[tab.agent] = c
        }
        let chat = chats["claude"] ?? ChatRegistry.shared.chat(for: name)
        if name == "Harbor Desk" {
            ClickWindowCapture.linkHarborChat(address: chat.announceAddress)
        }
        func resetChats() {
            for (agent, c) in chats {
                c.messages = ClickWindowCapture.conversation(agent: agent, now: Date())
                c.pendingConfirm = nil
                c.busy = false
                c.loading = false
            }
        }
        // Side pane (dual mode): its own Claude conversation, so the pair reads as two chats.
        let secondaryKey = ChatRegistry.storageKey(for: name, secondary: true)
        let secondaryState = ChatRegistry.shared.viewState(project: name, key: secondaryKey)
        secondaryState.chatAgent = "claude"
        secondaryState.chatModel = "sonnet"
        let secondaryChat = ChatRegistry.shared.chat(project: name, key: secondaryKey, agent: "claude")
        secondaryChat.connected = true
        secondaryChat.lastError = nil
        func resetSecondary() { secondaryChat.messages = ClickWindowCapture.conversation(agent: "side", now: Date()) }
        HarnessPrefs.store.set("board", forKey: "commandem.roadmapPhaseView")   // the Now/Next/Later/Done board
        let planTab = ProjectSectionNav.navigate(to: .roadmap(.missions), project: name)
        typealias Tab = ProjectDetailView.Tab
        /// Lays out the panes for one capture: single pane, or dual with the given companion.
        func arrange(dual: Bool, left: Tab, right: Tab) async {
            model.pendingWindowCommand = "clickwindowCapture:single"   // hides any second pane
            await settle(1.0)
            state.tab = left
            if dual {
                let sec = ChatRegistry.shared.viewState(for: name, secondary: true)
                sec.tab = right
                model.pendingWindowCommand = "toggleSecondPane"
                await settle(2.0)
                sec.tab = right
                resetSecondary()
            }
            await settle(3.0)
        }
        if ClickWindowCapture.onlyCoordination {
            model.pendingWindowCommand = "sidebar:expanded"
            await settle(1.5)
            resetChats()
            ChatTabStore.select(tabIDs[0], in: pane)
            for dual in [true, false] {
                await arrange(dual: dual, left: .chat, right: .overview)
                chat.messages = Array(ClickWindowCapture.conversation(agent: "claude", now: Date()).suffix(5))
                await settle(1.0)
                capture(dual ? "cw-chat-dual-expanded" : "cw-chat-expanded")
            }
            model.queueWindowCommand(WorkPane.bridge.command, because: "snapshot-capture")
            await settle(3.0)
            capture(ClickWindowCapture.expandSquadron ? "cw-squadron-detail" : "cw-bridge-expanded")
            model.pendingWindowCommand = WorkPane.closeCommand
            return true
        }
        func captureReview(_ reviewName: String) async -> Bool {
            model.pendingWindowCommand = WorkPane.review.command
            await settle(3.0)
            guard let window = mainWindow(), let root = window.contentView,
                  let nodes = try? setupNodes(root) else {
                log("FAILING: Review scene \(reviewName): could not inspect the assembled window")
                return false
            }
            let hasDiff = nodes.contains { node in
                let nativeText = (node as? NSTextView)?.string ?? ""
                return nativeText.contains("@@ -40,7") || setupTexts(node).contains { $0.contains("@@ -40,7") }
            }
            let actions = Set(nodes.filter { setupRole($0) == .button }.flatMap { setupTexts($0) })
            guard hasDiff && actions.contains("Merge") && actions.contains("Reject") else {
                log("FAILING: Review scene \(reviewName): diff=\(hasDiff) merge=\(actions.contains("Merge")) reject=\(actions.contains("Reject"))")
                return false
            }
            capture(reviewName, window: window)
            log("Review evidence: \(reviewName) displays the diff and Merge/Reject actions")
            return true
        }

        if ProcessInfo.processInfo.environment["COMMANDEM_CW_REVIEW_EXPANDED_ONLY"] == "1" {
            model.queueWindowCommand("sidebar:expanded", because: "snapshot-capture")
            await settle(1.5)
            await arrange(dual: true, left: .chat, right: .overview)
            return await captureReview("cw-review-expanded")
        }

        var reviewOK = true
        // Dual pane is the default view; the single-pane captures stay as variants. Each combination
        // of sidebar (collapsed, expanded) and panes (dual, single) is one capture per screen.
        let compactDualOnly = ProcessInfo.processInfo.environment["COMMANDEM_CW_ONLY_COMPACT_DUAL"] == "1"
        let sidebars = compactDualOnly ? [("sidebar:compact", "")] : [
            ("sidebar:compact", ""), ("sidebar:expanded", "-expanded"),
        ]
        for (command, sbSuffix) in (ClickWindowCapture.onlyStates ? [] : sidebars) {
            model.queueWindowCommand(command, because: "snapshot-capture")
            // During a busy mount, replacing this command too early can label
            // an expanded frame as compact. Wait for the window to consume it.
            for _ in 0..<60 {
                if model.pendingWindowCommand == nil { break }
                await settle(0.25)
            }
            guard model.pendingWindowCommand == nil else {
                log("FAILING: clickwindow did not consume sidebar command \(command)")
                return false
            }
            await settle(1.5)
            for dual in (compactDualOnly ? [true] : [true, false]) {
                let suffix = (dual ? "-dual" : "") + sbSuffix
                resetChats()
                ChatTabStore.select(tabIDs[0], in: pane)
                await arrange(dual: dual, left: .overview, right: .chat)
                if dual { scrollContent(to: ClickWindowCapture.dualOverviewScroll, label: "overview", side: .left) }
                else { scrollContent(to: ClickWindowCapture.overviewScroll, label: "overview") }
                await settle(0.8)
                capture("cw-overview" + suffix)
                await arrange(dual: dual, left: planTab, right: .chat)
                capture("cw-plan" + suffix)
                if !dual && ClickWindowCapture.bridgeScrollCandidates {
                    // Evidence for the grey mission list: what each text view and the drawing context
                    // resolve, then the same screen with each text view forced dark.
                    logPlanColorEvidence()
                    await settle(0.5)
                    forceTextViewsDark()
                    await settle(1.5)
                    capture("cw-plan\(suffix)-tvdark")
                }
                await arrange(dual: dual, left: .chat, right: .overview)
                if dual { scrollContent(to: ClickWindowCapture.dualOverviewScroll, label: "overview-right", side: .right); await settle(0.8) }
                capture("cw-chat" + suffix)
                // Chat with a real pending approval card (the same ConfirmCard the
                // app shows when a gated tool waits on Allow or Deny).
                chat.messages = chat.messages + [
                    .init(role: "user", text: "Good. Run the offline checks once more before we hand off.",
                          timestamp: Date().addingTimeInterval(-60)),
                    .init(role: "assistant", text: "Checks pass. I need to run the check command again, so I am asking first.",
                          timestamp: Date().addingTimeInterval(-20)),
                ]
                chat.pendingConfirm = CommandemChat.PendingConfirm(
                    id: "confirm-h1", tool: "Bash", preview: "python3 -I checks.py", pattern: "python3 -I checks.py")
                await settle(3.0)
                if sbSuffix == "-expanded" { capture("cw-chat-approval" + suffix) }
                chat.pendingConfirm = nil
                await arrange(dual: dual, left: .chat, right: .overview)
                model.queueWindowCommand(WorkPane.bridge.command, because: "snapshot-capture")
                await settle(3.0)
                capture("cw-bridge" + suffix)
                if !dual && ClickWindowCapture.bridgeScrollCandidates {
                    // The Bridge runs past the window bottom; which scroll lands a card gap on the last
                    // row depends on the fleet, so capture candidates and let the site's edge-clip
                    // measure (scripts/png_luminance.py) choose offline.
                    for step in 1...16 {
                        wheelScrollContent(by: 25, label: "bridge")
                        await settle(0.5)
                        capture("cw-bridge\(suffix)-s\(step * 25)")
                    }
                }
                model.pendingWindowCommand = WorkPane.closeCommand
                await settle(1.0)
                // Allow verified Review frames to be captured separately from
                // the other site variants when a Review mount crashes the guest.
                if ProcessInfo.processInfo.environment["COMMANDEM_CW_SKIP_REVIEW"] == "1" { continue }
                reviewOK = await captureReview("cw-review" + suffix) && reviewOK
                model.pendingWindowCommand = WorkPane.closeCommand
                await settle(0.5)
            }
        }
        if ClickWindowCapture.captureStates {
            await captureClickStates(model: model, name: name, pane: pane, tabIDs: tabIDs, chats: chats,
                                     resetChats: resetChats, arrange: { await arrange(dual: $0, left: $1, right: $2) })
        }
        model.pendingWindowCommand = "clickwindowCapture:single"
        return reviewOK
    }

    /// Composites every window this process has on screen over the main window (menus, popovers and
    /// sheets are separate windows) into one PNG, in the main window's bounds. Real pixels only.
    @MainActor
    private static func captureOverlay(_ name: String) {
        guard let dir, let main = mainWindow() else { log("overlay \(name): no window"); return }
        let infos = (CGWindowListCopyWindowInfo(.optionOnScreenOnly, kCGNullWindowID) as? [[String: Any]]) ?? []
        guard let mainRow = infos.first(where: { ($0[kCGWindowNumber as String] as? Int) == main.windowNumber }),
              let b = mainRow[kCGWindowBounds as String] as? [String: CGFloat] else { log("overlay \(name): main not on screen"); return }
        let rect = CGRect(x: b["X"] ?? 0, y: b["Y"] ?? 0, width: b["Width"] ?? 0, height: b["Height"] ?? 0)
        let pid = Int(getpid())
        var ids: [CGWindowID] = []
        for row in infos where (row[kCGWindowOwnerPID as String] as? Int) == pid {
            guard let wb = row[kCGWindowBounds as String] as? [String: CGFloat] else { continue }
            let r = CGRect(x: wb["X"] ?? 0, y: wb["Y"] ?? 0, width: wb["Width"] ?? 0, height: wb["Height"] ?? 0)
            if r.intersects(rect), (row[kCGWindowAlpha as String] as? Double ?? 1) > 0 { ids.append(CGWindowID(row[kCGWindowNumber as String] as? Int ?? 0)) }
        }
        log("overlay \(name): windows=\(ids.count) rect=\(rect) main=\(main.windowNumber) frame=\(main.frame)")
        for row in infos where (row[kCGWindowOwnerPID as String] as? Int) == pid {
            log("  win \(row[kCGWindowNumber as String] ?? "?") layer=\(row[kCGWindowLayer as String] ?? "?") bounds=\(row[kCGWindowBounds as String] ?? "?")")
        }
        // Draw each window (back to front) at its offset inside the main window's bounds.
        let retina = requiresRetina(name)
        let scale: CGFloat = retina ? main.backingScaleFactor : 1
        guard !retina || scale == 2 else {
            log("INCOMPLETE \(name): 2x backing required; window has \(scale)x")
            record(name, source: "none", fraction: 0)
            return
        }
        guard let ctx = CGContext(data: nil, width: Int(rect.width * scale), height: Int(rect.height * scale),
                                  bitsPerComponent: 8, bytesPerRow: 0, space: CGColorSpace(name: CGColorSpace.sRGB)!,
                                  bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else {
            log("overlay \(name): no context"); record(name, source: "none", fraction: 0); return
        }
        for wid in ids.reversed() {
            guard let row = infos.first(where: { (($0[kCGWindowNumber as String] as? Int) ?? -1) == Int(wid) }),
                  let wb = row[kCGWindowBounds as String] as? [String: CGFloat],
                  let img = CGWindowListCreateImage(.null, .optionIncludingWindow, wid, [.boundsIgnoreFraming, .bestResolution])
            else { continue }
            let w = wb["Width"] ?? 0, h = wb["Height"] ?? 0
            let x = (wb["X"] ?? 0) - rect.minX
            let yTop = (wb["Y"] ?? 0) - rect.minY
            // CGContext origin is bottom-left.
            ctx.draw(img, in: CGRect(x: x * scale, y: (rect.height - yTop - h) * scale, width: w * scale, height: h * scale))
        }
        guard let cg = ctx.makeImage() else { log("overlay \(name): composite failed"); record(name, source: "none", fraction: 0); return }
        let bitmap = NSBitmapImageRep(cgImage: cg)
        if retina { bitmap.size = rect.size }
        let fraction = WindowSelfCapture.opaqueSampleFraction(bitmap)
        try? FileManager.default.createDirectory(at: URL(fileURLWithPath: dir), withIntermediateDirectories: true)
        if fraction >= WindowSelfCapture.completenessFloor, let png = bitmap.representation(using: .png, properties: [:]) {
            try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
            record(name, source: "composited", fraction: fraction)
            log("wrote \(name).png (composited \(ids.count) windows, opaque=\(pct(fraction))%)")
        } else { log("overlay \(name): incomplete (\(pct(fraction))%)"); record(name, source: "none", fraction: fraction) }
    }

    /// Opens a menu with `trigger` (which blocks in the menu's tracking loop), captures it after a
    /// moment, then dismisses it with Escape. The capture and Esc run from the main queue.
    @MainActor
    private static func captureWhileTracking(_ name: String, after delay: Double = 1.5, trigger: () -> Void) {
        DispatchQueue.main.asyncAfter(deadline: .now() + delay) {
            MainActor.assumeIsolated {
                captureOverlay(name)
                if let esc = NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: [], timestamp: 0,
                                              windowNumber: 0, context: nil, characters: "\u{1b}",
                                              charactersIgnoringModifiers: "\u{1b}", isARepeat: false, keyCode: 53) {
                    NSApp.postEvent(esc, atStart: true)
                }
            }
        }
        trigger()
    }

    /// The clickable states of the window, each opened from its real control on the dual-pane,
    /// expanded-sidebar Chat screen. Closed again before the next one.
    @MainActor
    private static func captureClickStates(model: CommandemModel, name: String, pane: String, tabIDs: [Int],
                                           chats: [String: CommandemChat], resetChats: () -> Void,
                                           arrange: (Bool, ProjectDetailView.Tab, ProjectDetailView.Tab) async -> Void) async {
        func settle(_ s: Double) async { try? await Task.sleep(nanoseconds: UInt64(s * 1_000_000_000)) }
        model.pendingWindowCommand = "sidebar:expanded"
        await settle(1.5)
        resetChats()
        ChatTabStore.select(tabIDs[0], in: pane)
        await arrange(true, .chat, .overview)
        // Same scroll as the dual Overview captures, so a card gap lands on the window's last row.
        scrollContent(to: ClickWindowCapture.dualOverviewScroll, label: "overview-right", side: .right)
        await settle(0.8)
        // (a) sidebar filter chips
        model.pendingWindowCommand = "filter:attention"
        await settle(1.5)
        capture("cw-state-needs")
        model.pendingWindowCommand = "filter:active"
        await settle(1.5)
        capture("cw-state-active")
        model.pendingWindowCommand = "filter:all"
        await settle(1.0)
        // (b) the other agent tabs
        for (index, agent) in [(1, "codex"), (2, "antigravity")] {
            let key = ChatRegistry.chatTabKey(paneKey: pane, tab: tabIDs[index])
            ChatTabStore.select(tabIDs[index], in: pane)
            await settle(1.5)
            // The registry may have rebuilt this tab's chat on selection; fill the one on screen.
            let shown = ChatRegistry.shared.chat(project: name, key: key, agent: agent)
            shown.connected = true
            shown.lastError = nil
            shown.messages = ClickWindowCapture.conversation(agent: agent, now: Date())
            await settle(1.5)
            capture("cw-state-" + agent)
        }
        ChatTabStore.select(tabIDs[0], in: pane)
        await settle(1.5)
        // (h) the bell opens Notifications in the Needs you pane
        model.pendingWindowCommand = "notifications"
        await settle(3.0)
        capture("cw-state-notifications")
        // The Inbox is a hosted pane; leaving it is a project click in the sidebar.
        model.pendingWindowCommand = "clickwindowReset"
        await settle(1.0)
        model.navigate(to: name)
        await arrange(true, .chat, .overview)
        scrollContent(to: ClickWindowCapture.dualOverviewScroll, label: "overview-right", side: .right)
        await settle(0.8)
        // (i) the command palette sheet
        model.pendingWindowCommand = "palette"
        await settle(2.0)
        captureOverlay("cw-state-palette")
        model.pendingWindowCommand = "clickwindowPaletteClose"
        await settle(1.5)
        // (g) the profile menu from the sidebar footer
        captureWhileTracking("cw-state-profile") { model.pendingWindowCommand = "profileMenu" }
        await settle(1.5)
        log("clickwindow: states done")
    }

    /// Drives only the real read-only preview. Save is deliberately never pressed.
    @MainActor
    private static func captureOperationPlan(model: CommandemModel) async throws {
        enum ProbeError: Error { case unavailable(String) }
        let probeStarted = ProcessInfo.processInfo.systemUptime
        var phase = "main-admission"
        var selectedIDs: [String] = []
        var selectedChecks = 0
        var previewPresses = 0
        var response = LiveSnapshotOperationResponse.waiting
        func observation(_ event: String, reason: String = "none") {
            let elapsed = Int((ProcessInfo.processInfo.systemUptime - probeStarted) * 1000)
            log("OPERATION PHASE phase=\(phase) event=\(event) elapsed_ms=\(elapsed) reason=\(reason) selected_count=\(selectedIDs.count) checked_count=\(selectedChecks) preview_presses=\(previewPresses) save_presses=0 response=\(response.rawValue)")
        }
        func text(_ node: NSObject, _ name: String) -> String {
            let selector = NSSelectorFromString(name)
            guard node.responds(to: selector) else { return "" }
            let value = node.perform(selector)?.takeUnretainedValue()
            return (value as? String) ?? (value as? NSAttributedString)?.string ?? ""
        }
        func nodes(_ root: NSView) throws -> [NSObject] {
            do { return try LiveSnapshotOperationAX.nodes(root) }
            catch LiveSnapshotOperationAX.Failure.unavailable(let reason) {
                throw ProbeError.unavailable(reason)
            }
        }
        func identified(_ id: String, in window: NSWindow) throws -> NSObject? {
            guard let root = window.contentView else { return nil }
            let candidates: [NSObject]
            if id.hasPrefix("operation.select.") { candidates = try nodes(root) }
            else { candidates = try LiveSnapshotOperationAX.nodes(root, hitTesting: false) }
            let identified = candidates.filter {
                text($0, "accessibilityIdentifier") == id
                    && (!id.hasPrefix("operation.select.") || LiveSnapshotOperationAX.isCheckbox($0))
            }
            guard identified.count <= 1 else { throw ProbeError.unavailable("duplicate-control") }
            return try LiveSnapshotOperationAX.uniqueControl(identified)
        }
        func enabled(_ node: NSObject) -> Bool {
            (node as? any NSAccessibilityProtocol)?.isAccessibilityEnabled()
                ?? (node as AnyObject).isAccessibilityEnabled?() ?? false
        }
        func checked(_ node: NSObject) -> Bool {
            let value = (node as? any NSAccessibilityProtocol)?.accessibilityValue()
                ?? node.accessibilityAttributeValue(.value)
            return (value as? NSNumber)?.intValue == 1 || (value as? String) == "1"
        }
        func press(_ node: NSObject) throws {
            guard enabled(node) else { throw ProbeError.unavailable("disabled-control") }
            if let ax = node as? any NSAccessibilityProtocol { _ = ax.accessibilityPerformPress() }
            else { _ = (node as AnyObject).accessibilityPerformPress?() }
        }
        func wait(_ name: String, _ predicate: () throws -> Bool) async throws {
            phase = name
            observation("start")
            do {
                try await LiveSnapshotOperationWait.until(timeout: 30, predicate)
                observation("admitted")
            } catch LiveSnapshotOperationWait.Failure.deadline {
                throw ProbeError.unavailable("wait-timeout")
            }
        }
        func captureComplete(_ name: String, _ window: NSWindow) throws {
            guard let dir else { throw ProbeError.unavailable("capture-directory") }
            let destination = URL(fileURLWithPath: dir).appendingPathComponent("\(name).png")
            let manager = FileManager.default
            let before = try? manager.attributesOfItem(atPath: destination.path)
            guard before?[.type] as? FileAttributeType != .typeSymbolicLink else {
                throw ProbeError.unavailable("capture-destination")
            }
            let started = Date()
            capture(name, window: window)
            guard let result = outcomes.last, result.name == name,
                  result.source == "composited",
                  result.fraction >= WindowSelfCapture.completenessFloor else {
                throw ProbeError.unavailable("capture-incomplete")
            }
            let after = try manager.attributesOfItem(atPath: destination.path)
            guard after[.type] as? FileAttributeType == .typeRegular,
                  let modified = after[.modificationDate] as? Date, modified >= started,
                  modified != (before?[.modificationDate] as? Date),
                  let bitmap = NSBitmapImageRep(data: try Data(contentsOf: destination)),
                  bitmap.pixelsWide > 0, bitmap.pixelsHigh > 0 else {
                throw ProbeError.unavailable("capture-freshness")
            }
        }
        observation("start")
        guard let main = mainWindow(), main.attachedSheet == nil else {
            observation("failure", reason: "main-window")
            throw ProbeError.unavailable("main-window")
        }
        observation("admitted")
        let defaults = HarnessPrefs.store
        let previousMode = defaults.object(forKey: "commandem.plan.view")
        let previousScope = defaults.object(forKey: "commandem.plan.scope")
        defer {
            if let previousMode { defaults.set(previousMode, forKey: "commandem.plan.view") }
            else { defaults.removeObject(forKey: "commandem.plan.view") }
            if let previousScope { defaults.set(previousScope, forKey: "commandem.plan.scope") }
            else { defaults.removeObject(forKey: "commandem.plan.scope") }
        }
        // Plan is a main-window SUPER-PANE (WorkPane.plan), not an attached
        // sheet. `planOpened` is the cleanup-ownership flag: this probe closes
        // only a pane it opened itself; the Operation preview stays a sheet on
        // the main window and is retained exactly as before.
        var planOpened = false
        var operationWindow: NSWindow?
        func closePlanPane() async -> Bool {
            guard planOpened else { return true }
            phase = "cleanup-plan"; observation("start")
            if let close = try? identified("workpane.close", in: main), enabled(close) {
                try? press(close)
            } else {
                model.pendingWindowCommand = WorkPane.closeCommand
            }
            let deadline = ProcessInfo.processInfo.systemUptime + 10
            while ProcessInfo.processInfo.systemUptime < deadline {
                if (try? identified("operation.catalog-state", in: main)) == nil { planOpened = false; return true }
                await withCheckedContinuation { continuation in
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { continuation.resume() }
                }
            }
            observation("failure", reason: "owned-pane-close-timeout")
            return false
        }
        func closeOwned(_ sheet: NSWindow?, parent: NSWindow?, identifier: String, name: String) async -> Bool {
            guard let sheet, let parent else { return true }
            phase = name; observation("start")
            guard parent.attachedSheet === sheet else { observation("already-detached"); return true }
            guard sheet.attachedSheet == nil else {
                observation("failure", reason: "owned-sheet-has-child")
                return false
            }
            var requested = false
            if let close = try? identified(identifier, in: sheet), enabled(close) {
                do { try press(close); requested = true } catch { }
            }
            if !requested {
                // Only the exact attachment retained after this probe's action.
                parent.endSheet(sheet); sheet.orderOut(nil)
            }
            let deadline = ProcessInfo.processInfo.systemUptime + 30
            while parent.attachedSheet === sheet && ProcessInfo.processInfo.systemUptime < deadline {
                // Yield even if the probe Task was cancelled; a cancelled
                // Task.sleep would spin and starve the sheet dismissal.
                await withCheckedContinuation { continuation in
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { continuation.resume() }
                }
            }
            if parent.attachedSheet === sheet {
                // Bounded fallback never searches or closes unrelated windows.
                parent.endSheet(sheet); sheet.orderOut(nil)
            }
            let detached = parent.attachedSheet !== sheet
            observation(detached ? "admitted" : "failure", reason: detached ? "none" : "owned-close-timeout")
            return detached
        }
        func cleanupOwned() async -> Bool {
            let operationClosed = await closeOwned(operationWindow, parent: main,
                identifier: "operation.plan.close", name: "cleanup-operation")
            let planClosed = await closePlanPane()
            return operationClosed && planClosed
        }
        func performCapture() async throws {
            defaults.set("Table", forKey: "commandem.plan.view")
            defaults.set("all", forKey: "commandem.plan.scope")
            model.pendingWindowCommand = WorkPane.plan.command
            // Retain ownership before lookup: an AX failure must not lose cleanup.
            planOpened = true; observation("attached")
            try await wait("plan-controls") {
                try identified("operation.catalog-state", in: main) != nil
            }
            let plan = main
            var catalog: LiveSnapshotOperationCatalog = .loading
            try await wait("selectable-missions") {
                guard let state = try identified("operation.catalog-state", in: plan),
                      let current = LiveSnapshotOperationCatalog(value: text(state, "accessibilityValue")) else {
                    throw ProbeError.unavailable("catalog-witness-invalid")
                }
                catalog = current
                switch current {
                case .loading: return false
                case .failed: throw ProbeError.unavailable("catalog-load-failed")
                case .ready(0): return true
                case .ready(let count):
                    guard let root = plan.contentView else { return false }
                    let options = try nodes(root).filter {
                        text($0, "accessibilityIdentifier").hasPrefix("operation.select.")
                            && LiveSnapshotOperationAX.isCheckbox($0) && enabled($0)
                    }
                    let ids = Set(options.map { text($0, "accessibilityIdentifier") }).sorted()
                    guard ids.count >= min(count, 2) else { return false }
                    selectedIDs = Array(ids.prefix(min(count, 2)))
                    return true
                }
            }
            if catalog == .ready(0) {
                phase = "empty-catalog"; observation("start")
                try captureComplete("live-01f-operation-no-selectable-missions", plan)
                observation("admitted")
                return
            }
    #if DEBUG
            if let fixture = OperationLiveFixture.configuration {
                guard selectedIDs == fixture.expectedControlIDs else { throw ProbeError.unavailable("fixture-provenance") }
            }
    #endif
            for (index, id) in selectedIDs.enumerated() {
                guard let node = try identified(id, in: plan) else { throw ProbeError.unavailable("selected-control-missing") }
                if !checked(node) { try press(node) }
                try await wait(index == 0 ? "mission-one-checked" : "mission-two-checked") {
                    try identified(id, in: plan).map(checked) == true
                }
                selectedChecks += 1
            }
            try await wait("selection-summary") {
                guard let summary = try identified("operation.selection-summary", in: plan) else { return false }
                return ["accessibilityLabel", "accessibilityValue", "accessibilityTitle"].contains {
                    text(summary, $0).hasPrefix("\(selectedIDs.count) Mission\(selectedIDs.count == 1 ? "" : "s") selected")
                }
            }
            guard let open = try identified("operation.preview", in: plan) else {
                throw ProbeError.unavailable("preview-control-missing")
            }
            phase = "open-operation"; observation("start")
            try press(open)
            try await wait("operation-controls") {
                guard let window = main.attachedSheet else { return false }
                if operationWindow == nil { operationWindow = window; observation("attached") }
                guard operationWindow === window else { throw ProbeError.unavailable("operation-attachment-changed") }
                return try identified("operation.plan.refresh", in: window) != nil
            }
            guard let operation = operationWindow,
                  let preview = try identified("operation.plan.refresh", in: operation),
                  let save = try identified("operation.plan.save", in: operation) else {
                throw ProbeError.unavailable("sheet-actions")
            }
            guard !enabled(save) else { throw ProbeError.unavailable("save-enabled-before-preview") }
    #if DEBUG
            if OperationLiveFixture.active { try OperationLiveFixture.record("before-preview", selectedIDs: selectedIDs) }
    #endif
            phase = "capture-before"; observation("start")
            try captureComplete("live-01f-operation-before-preview", operation)
            observation("admitted")
            phase = "press-preview"; observation("start")
            try press(preview) // Real read-only op plan --json, never --stage or start.
            previewPresses += 1
            observation("admitted")
            try await wait("preview-settled") {
                guard let status = try identified("operation.plan.status", in: operation) else { return false }
                let keys = ["accessibilityLabel", "accessibilityValue", "accessibilityTitle"]
                let values = keys.map { text(status, $0) }
                let issue = try identified("operation.plan.issue", in: operation)
                response = LiveSnapshotOperationResponse.classify(status: values,
                    issue: issue.map { node in keys.map { text(node, $0) } } ?? [])
                switch response {
                case .waiting: return false
                case .planned, .refused: return true
                case .transportFailure: throw ProbeError.unavailable("preview-transport-timeout")
                case .unknown: throw ProbeError.unavailable("preview-outcome-unknown")
                }
            }
    #if DEBUG
            if OperationLiveFixture.active { try OperationLiveFixture.record("after-preview", selectedIDs: selectedIDs,
                previewPresses: 1, outcome: response == .refused ? "PREVIEW_REFUSED" : "PREVIEW_PLANNED") }
    #endif
            phase = "capture-after"; observation("start")
            try captureComplete("live-01g-operation-after-preview", operation)
            observation("admitted")
            phase = "complete"; observation("admitted")
        }
        do {
            try await performCapture()
        } catch {
            let failedPhase = phase
            let reason: String
            if case let ProbeError.unavailable(value) = error { reason = value }
            else if error is CancellationError { reason = "cancelled" }
            else { reason = "observer-or-capture-error" }
            observation("failure", reason: reason)
            // Failure-only evidence from this probe's exact owned attachment.
            // A missing footer is not evidence that the registry has no Missions.
            let diagnosticWindow: NSWindow?
            if let operationWindow, main.attachedSheet === operationWindow {
                diagnosticWindow = operationWindow
            } else if planOpened {
                diagnosticWindow = main
            } else { diagnosticWindow = nil }
            if let window = diagnosticWindow, window.isVisible {
                let all: [NSObject]?
                if let root = window.contentView { all = try? nodes(root) } else { all = nil }
                let known = ["operation.preview", "operation.selection-summary", "workpane.close",
                             "operation.plan.refresh", "operation.plan.status"]
                let present = known.map { id in
                    let count = all?.filter { text($0, "accessibilityIdentifier") == id }.count ?? -1
                    return "\(id)=\(count)"
                }.joined(separator: ",")
                log("OPERATION FAILURE FACTS phase=\(failedPhase) ax_nodes=\(all?.count ?? -1) controls=\(present) width=\(window.frame.width) height=\(window.frame.height)")
                do {
                    try captureComplete("live-01h-operation-failed-state", window)
                    log("OPERATION FAILURE CAPTURE phase=\(failedPhase) result=composited")
                } catch { log("OPERATION FAILURE CAPTURE phase=\(failedPhase) result=unavailable") }
            } else { log("OPERATION FAILURE FACTS phase=\(failedPhase) owned_attachment=unavailable") }
            let clean = await cleanupOwned()
            log("OPERATION RESULT phase=\(failedPhase) result=failed reason=\(reason) cleanup=\(clean ? "detached" : "failed")")
            throw ProbeError.unavailable("phase=\(failedPhase) reason=\(reason)")
        }
        guard await cleanupOwned() else { throw ProbeError.unavailable("owned-cleanup-failed") }
        if selectedIDs.isEmpty {
            log("OPERATION RESULT phase=empty-catalog result=passed reason=no-selectable-missions cleanup=detached save_presses=0")
        }
    }

#if DEBUG
    @MainActor
    private static func captureCoordinationTile(model: CommandemModel) async -> Bool {
        guard let window = mainWindow() else {
            log("Coordination tile: no main window")
            return false
        }
        // Startup may have already mounted the Bridge. Its equatable pane
        // host ignores a changed content closure while the pane key is stable.
        model.pendingWindowCommand = WorkPane.closeCommand
        let closeDeadline = ProcessInfo.processInfo.systemUptime + 8
        var closed = false
        while ProcessInfo.processInfo.systemUptime < closeDeadline {
            try? await Task.sleep(for: .milliseconds(200))
            guard let candidate = mainWindow(), let nodes = try? combinedNodes(candidate) else { continue }
            if !nodes.contains(where: { combinedID($0) == "workpane.close" }) {
                closed = true
                break
            }
        }
        guard closed else {
            log("FAILING: Coordination could not close the startup pane")
            return false
        }
        let priorBridge = BridgePaneView.harnessInput
        let priorCards = RoadmapBoardView.harnessCards
        let priorMode = RoadmapBoardView.harnessPlanMode
        let priorFixture = CoordinationTile.liveFixture
        let defaults = HarnessPrefs.store
        let keys = ["commandem.plan.dashboard.collapsed"]
        let prior = keys.map { defaults.object(forKey: $0) }
        defer {
            for (key, value) in zip(keys, prior) {
                if let value { defaults.set(value, forKey: key) }
                else { defaults.removeObject(forKey: key) }
            }
            BridgePaneView.harnessInput = priorBridge
            RoadmapBoardView.harnessCards = priorCards
            RoadmapBoardView.harnessPlanMode = priorMode
            CoordinationTile.liveFixture = priorFixture
        }
        let fixture = CoordinationTileFixture.live
        var bridge = BridgeInput()
        if case .observed(let board) = fixture.squadron { bridge.squadrons = [board] }
        BridgePaneView.harnessInput = bridge
        RoadmapBoardView.harnessCards = []
        RoadmapBoardView.harnessPlanMode = PlanViewMode.missions.rawValue
        defaults.set(false, forKey: "commandem.plan.dashboard.collapsed")
        CoordinationTile.liveFixture = fixture
        window.setContentSize(NSSize(width: 1280, height: 900))

        let start = outcomes.count
        let facts = ["owner codex (work)", "owner unknown", "task Check release notes",
                     "age 7m", "head a12c4ef", "workbench landed", "Auto-close waiting"]
        func documents(in window: NSWindow) throws -> [NSTextView] {
            try combinedNodes(window).compactMap { $0 as? NSTextView }.filter { view in
                view.window === window && combinedVisible(view, window)
                    && (combinedID(view) == CoordinationDocument.identifier
                        || view.string.hasPrefix("Coordination · Cedar Fixture"))
            }
        }

        for (pane, name) in [(WorkPane.bridge, "bridge"), (WorkPane.plan, "plan")] {
            model.pendingWindowCommand = pane.command
            let deadline = ProcessInfo.processInfo.systemUptime + 12
            var witness: (window: NSWindow, role: NSAccessibility.Role)?
            var diagnostic = "no document"
            while ProcessInfo.processInfo.systemUptime < deadline {
                try? await Task.sleep(for: .milliseconds(200))
                guard let candidate = mainWindow(), let views = try? documents(in: candidate) else { continue }
                diagnostic = "mounted documents=\(views.count)"
                guard views.count == 1, let document = views.first else { continue }
                let role = setupRole(document)
                let rawValue = document.accessibilityAttributeValue(.value)
                let text = setupSelectorText(document, "accessibilityValue")
                    ?? (rawValue as? String) ?? (rawValue as? NSAttributedString)?.string ?? ""
                let missing = facts.filter { !text.contains($0) }
                diagnostic = "role=\(role?.rawValue ?? "none") selectable=\(document.isSelectable) missing facts=\(missing.count)"
                if let role, role == .textArea || role == .staticText,
                   document.isAccessibilityElement(), document.isSelectable, !document.isEditable, missing.isEmpty {
                    witness = (candidate, role)
                    break
                }
            }
            guard let witness else {
                log("FAILING: Coordination document in \(name) lacks visible accessible facts (\(diagnostic))")
                capture("diagnostic-coordination-\(name)", window: mainWindow() ?? window)
                return false
            }
            log("Coordination tile \(name): one selectable \(witness.role.rawValue) with all required facts")
            // The AX tree appears before the compositor completes the pane
            // transition. Admit the PNG by its own pixels after that transition.
            try? await Task.sleep(for: .milliseconds(600))
            guard (try? documents(in: witness.window).count) == 1, let dir else {
                log("FAILING: Coordination document in \(name) disappeared before capture")
                return false
            }
            let captureName = "live-coordination-\(name)"
            capture(captureName, window: witness.window)
            let png = URL(fileURLWithPath: dir).appendingPathComponent(captureName + ".png")
            let expected = ["coordination", "cedar fixture", "owner unknown", "workbench landed"]
                + (pane == .plan ? ["no roadmap items yet"] : ["bridge"])
            do {
                let missing = try await Task.detached(priority: .utility) {
                    let request = VNRecognizeTextRequest()
                    request.usesCPUOnly = true
                    request.recognitionLevel = .accurate
                    request.recognitionLanguages = ["en-US"]
                    try VNImageRequestHandler(url: png).perform([request])
                    let recognized = (request.results ?? []).compactMap { $0.topCandidates(1).first?.string }
                        .joined(separator: " ").lowercased()
                    return expected.filter { !recognized.contains($0) }
                }.value
                guard missing.isEmpty else {
                    log("FAILING: Coordination pixels in \(name) lacked \(missing.joined(separator: ", "))")
                    return false
                }
                log("Coordination tile \(name): pane and fixture text confirmed in saved pixels")
            } catch {
                log("FAILING: Coordination pixel witness in \(name) could not read its PNG: \(error)")
                return false
            }
            model.pendingWindowCommand = WorkPane.closeCommand
            let unmountDeadline = ProcessInfo.processInfo.systemUptime + 8
            var unmounted = false
            while ProcessInfo.processInfo.systemUptime < unmountDeadline {
                try? await Task.sleep(for: .milliseconds(200))
                if (try? documents(in: witness.window).isEmpty) == true {
                    unmounted = true
                    break
                }
            }
            guard unmounted else {
                log("FAILING: Coordination host did not close after \(name)")
                return false
            }
        }
        let shots = Array(outcomes.dropFirst(start))
        let incomplete = shots.filter { $0.fraction < WindowSelfCapture.completenessFloor }
        log("CAPTURE SUMMARY: \(shots.count) coordination state(s) captured, \(incomplete.count) below opaque floor")
        for shot in shots {
            log("  \(shot.source) \(shot.name) \(Int(shot.fraction * 100))% opaque")
        }
        return shots.count == 2 && incomplete.isEmpty && HarnessPrefsIsolation.isIsolated
    }

#endif

    // Drive the window through states, capturing each. Called from the window's
    // onAppear; the hasRun guard makes the re-firing onAppear a no-op.
    @MainActor
    static func run(model: CommandemModel) {
        guard enabled, !hasRun else { return }
        hasRun = true
        if !noActivate { enableAutomationAccessibility() }
        Task { @MainActor in
            func settle(_ s: Double) async { try? await Task.sleep(nanoseconds: UInt64(s * 1_000_000_000)) }
#if DEBUG
            // `make your-day`: hand the live window to the out-of-process suite
            // (YourDayHook.swift); it never captures or quits on its own.
            if YourDayHook.enabled {
                YourDayHook.start(model: model)
                return
            }
            if let demo = SeededDemoWorkspace.context,
               ProcessInfo.processInfo.environment["COMMANDEM_SEEDED_DEMO_CAPTURE"] == "1" {
                do { try await captureSeededHero(model: model, demo: demo) }
                catch { log("seeded hero capture failed: \(String(describing: error))"); exit(1) }
                NSApp.terminate(nil)
                return
            }
            if GuidedAppTestDriverSlice.enabled {
                await GuidedAppTestDriverSlice.run(model: model)
                return
            }
            if operationPlanOnly {
                do {
                    guard let fixture = OperationLiveFixture.configuration else { throw OperationLiveFixture.Refusal(reason: "admitted fixture disappeared") }
                    let deadline = ProcessInfo.processInfo.systemUptime + 30
                    while mainWindow() == nil || model.commandemPath != fixture.cli.path
                            || !model.projects.contains(where: { $0.name == "CedarFixture" }) {
                        guard ProcessInfo.processInfo.systemUptime < deadline else { throw OperationLiveFixture.Refusal(reason: "normal assembled startup witness unavailable") }
                        await settle(0.1)
                    }
                    try await captureOperationPlan(model: model)
                    let expected = ["live-01f-operation-before-preview", "live-01g-operation-after-preview"]
                    guard outcomes.map(\.name) == expected,
                          outcomes.allSatisfy({ $0.source == "composited" && $0.fraction >= WindowSelfCapture.completenessFloor }) else {
                        throw OperationLiveFixture.Refusal(reason: "exact two composited captures did not qualify")
                    }
                    try OperationLiveFixture.record("complete", previewPresses: 1,
                        captures: outcomes.map { ["name": $0.name, "source": $0.source, "fraction": $0.fraction] }, outcome: "CAPTURE_CANDIDATE")
                } catch {
                    log("Operation-only fixture INVALID: \(String(describing: error))")
                    try? OperationLiveFixture.record("failed", outcome: "INVALID")
                }
                NSApp.terminate(nil) // Normal delegate stops this process's stream.
                return
            }
#endif
            if AutoScrollLiveProbe.enabled {
                await AutoScrollLiveProbe.run(model: model)
                return
            }
            if PreviewReturnVerification.enabled {
                await PreviewReturnVerification.run(model: model)
                return
            }
            if ChatTabClickLiveProbe.enabled {
                await ChatTabClickLiveProbe.run(model: model)
                return
            }
            if OptionSendLiveProbe.enabled {
                await OptionSendLiveProbe.run(model: model)
                return
            }
            if ChatTabDragLiveProbe.enabled {
                await ChatTabDragLiveProbe.run(model: model)
                return
            }
            if ChatTabCycleLiveProbe.enabled {
                await ChatTabCycleLiveProbe.run(model: model)
                return
            }
            if MacInteractionLiveProbe.enabled {
                await MacInteractionLiveProbe.run(model: model)
                return
            }
            if savedViewsOnly {
#if DEBUG
                if ProcessInfo.processInfo.environment["COMMANDEM_CHAT_TAB_REDESIGN_CAPTURE"] != nil {
                    do { try await captureChatTabRedesign(model: model) }
                    catch { log("chat-tab-redesign fixture failed: \(String(describing: error))"); exit(1) }
                    NSApp.terminate(nil)
                    return
                }
#endif
                await settle(2)
                model.pendingWindowCommand = "savedViewsFixture"
                await settle(2)
                capture("saved-views-01-two-agents")
                model.pendingWindowCommand = "savedViews"
                await settle(1)
                capture("saved-views-02-menu")
                guard let popover = NSApp.windows.first(where: {
                    $0.isVisible && String(describing: type(of: $0)).contains("Popover")
                }) else { log("Saved Views popover did not open"); exit(1) }
                do {
                    _ = try WindowSelfCapture.captureViewHierarchy(window: popover, to:
                        URL(fileURLWithPath: dir!).appendingPathComponent("saved-views-panel.png"))
                } catch {
                    log("Popover opened; composited pixels are unavailable: \(error). Rendering the same panel off-screen instead.")
                }
#if DEBUG
                Snapshot.renderSavedViewPanel(savedViewFixture(), into: dir!)
#endif
                model.pendingWindowCommand = "savedViewsFixtureLeave"
                await settle(1)
                model.pendingWindowCommand = "savedViewsFixtureReopen"
                await settle(2)
                model.pendingWindowCommand = "savedViewsFixtureVerify"
                await settle(1)
                capture("saved-views-03-default-restored")
                let path = URL(fileURLWithPath: dir!).appendingPathComponent("saved-view-restored.json")
                do {
                    let actual = try JSONDecoder().decode(ProjectSavedView.self, from: Data(contentsOf: path))
                    let expected = savedViewFixture()
                    guard actual.primary == expected.primary, actual.secondary == expected.secondary,
                          actual.secondaryFile == expected.secondaryFile, actual.vertical == expected.vertical,
                          abs(actual.fraction - expected.fraction) < 0.001,
                          actual.followsSelection == expected.followsSelection else {
                        log("Saved View default did not restore the complete configuration")
                        exit(1)
                    }
                    log("Saved View default restored both agents/models, tabs, chat tabs and split after project re-entry")
                    exit(0)
                } catch { log("Saved View verification failed: \(error)"); exit(1) }
            }
            var stateLedger = LiveSnapshotStateLedger()
            let originalSidebarDensity = UserDefaults.standard.bool(forKey: "commandem.sidebarCollapsed")
            let originalToolbarStyle = UserDefaults.standard.string(forKey: ThemePrefs.toolbarStyleKey)

            // Owner preference for demos and captures: Midnight (throwaway
            // harness defaults domain; the real preferences are never touched).
            HarnessPrefs.store.set("midnight", forKey: ThemePrefs.presetKey)
            HarnessPrefs.store.set("dark", forKey: ThemePrefs.modeKey)
            await settle(2.6) // window up + first stream snapshot loaded

            // Wait (bounded) for the stream's first snapshot. Every fixed settle
            // below assumes the registry is loaded; with ~200 registered
            // projects a cold first snapshot outlasted them, so live-01 and every
            // later project-dependent state silently captured the EMPTY window
            // ("0 repos") and skipped the chat-pane shots (2026-10-05).
            var waitedForProjects = 0.0
            while model.projects.isEmpty && waitedForProjects < 30 {
                await settle(0.5)
                waitedForProjects += 0.5
            }
            log("registry loaded: \(model.projects.count) project(s) after \(waitedForProjects)s")
            // HOME first (the review-C5 verification gate: no window-level home
            // change ships without this capture). Clear the restored selection
            // so the assembled OverviewView renders inline, and seed fixture
            // chats so the chat-dependent sections are in frame.
            seedFixtureChats(model: model)
            // Website clickable window: only the Chat, Bridge and Review captures,
            // at the fixed window size, with fixture projects. Harness-only.
            if ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_ONLY"] == "clickwindow" {
                guard await captureClickWindow(model: model) else { exit(2) }
                NSApp.terminate(nil)
                return
            }
#if DEBUG
            if DualPaneWidthProbe.enabled {
                guard let window = mainWindow() else { log("DUAL_PANE_INVALID: no main window"); exit(2) }
                let first = outcomes.count
                let status = await DualPaneWidthProbe.run(model: model, window: window, log: log)
                if status == 2 { exit(2) }
                let shots = Array(outcomes.dropFirst(first))
                guard shots.map(\.name) == ["live-dual-pane-1080-sidebar-318", "live-dual-pane-900-sidebar-318"],
                      shots.allSatisfy({ $0.source == "composited" && $0.fraction >= WindowSelfCapture.completenessFloor })
                else { log("DUAL_PANE_INVALID: scoped capture inventory incomplete"); exit(2) }
                if status != 0 { exit(status) }
                NSApp.terminate(nil)
                return
            }
            if ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_ONLY"] == "admiral-collapse" {
                let passed = await captureAdmiralCollapse(model: model)
                log("admiral collapse: " + (passed ? "default collapsed, each header opens its list" : "FAILED"))
                if !passed { exit(1) }
                NSApp.terminate(nil)
                return
            }
            if ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_ONLY"] == "admiral-paste" {
                let passed = await captureAdmiralPaste(model: model)
                log("admiral paste: " + (passed ? "the image attached in the control and in the Admiral panel" : "FAILED"))
                if !passed { exit(1) }
                NSApp.terminate(nil)
                return
            }
            if ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_ONLY"] == "attention-feedback" {
                let passed = await captureAttentionFeedback(model: model)
                log("attention feedback: " + (passed ? "both actions verified" : "FAILED"))
                if !passed { exit(1) }
                NSApp.terminate(nil)
                return
            }
            if ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_ONLY"] == "chat-message-info" {
                let passed = await captureMessageInfo(model: model)
                log("message info: " + (passed ? "both captures complete" : "capture incomplete"))
                if !passed { exit(1) }
                NSApp.terminate(nil)
                return
            }
#endif
            // Probes chip, chat options and notice row in the real window. Harness-only.
            if ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_ONLY"] == "jump-pill" {
                if let name = model.projects.map(\.name).max(by: { a, b in
                    (ChatRegistry.shared.existingChat(for: a)?.messages.count ?? 0)
                        < (ChatRegistry.shared.existingChat(for: b)?.messages.count ?? 0) }) {
                    model.navigate(to: name)
                    ChatRegistry.shared.viewState(for: name).tab = .chat
                    try? await Task.sleep(nanoseconds: 2_500_000_000)
                    await captureJumpPill()
                }
                log("PRECONDITION SKIPPED: \(preconditionSkipped.count) state(s): \(preconditionSkipped.joined(separator: "; "))")
                if !preconditionSkipped.isEmpty { exit(1) }
                NSApp.terminate(nil)
                return
            }
#if DEBUG
            if ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_ONLY"] == "greeting-bubble" {
                let ok = await captureGreetingBubble()
                if !ok { exit(1) }
                NSApp.terminate(nil)
                return
            }
            if ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_ONLY"] == "agy-picker" {
                let ok = await captureAntigravityPicker(model: model)
                if !ok || !preconditionSkipped.isEmpty { exit(1) }
                NSApp.terminate(nil)
                return
            }
            if ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_ONLY"] == "chat-tab-strip" {
                let passed = await captureChatTabStrip(model: model)
                log("chat-tab-strip: " + (passed ? "all checks passed" : "FAILING: checks failed"))
                if !passed { exit(1) }
                NSApp.terminate(nil)
                return
            }
#endif
            if ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_ONLY"] == "probes" {
                await captureProbes(model: model)
                NSApp.terminate(nil)
                return
            }
            if ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_ONLY"] == "agent-setup" {
                model.pendingWindowCommand = "settings"
                await settle(0.8)
                HarnessPrefs.store.set("agents", forKey: "commandem.settingsTab")
                await settle(0.5)
                capture("agent-setup-parent")
                do {
                    try await captureAgentSetup()
                    guard let shot = outcomes.last, shot.name == "live-14-agent-setup",
                          shot.fraction >= WindowSelfCapture.completenessFloor else {
                        throw setupCaptureFailure("Agent Setup capture incomplete")
                    }
                } catch {
                    log("agent-setup capture FAILED: \(error.localizedDescription)")
                    exit(1)
                }
                NSApp.terminate(nil)
                return
            }
            #if DEBUG
            if ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_ONLY"] == "coordination-tile" {
                guard await captureCoordinationTile(model: model) else { exit(1) }
                NSApp.terminate(nil)
                return
            }
            #endif
            if ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_ONLY"] == "bridge-fleet" {
                guard let window = mainWindow() else { log("Fleet cards: no main window"); exit(1) }
#if DEBUG
                let previousNow = BridgeFixtures.nowOverride
                BridgeFixtures.nowOverride = Date()
                BridgePaneView.harnessInput = BridgeFixtures.dashboardFleetCards
                BridgeFixtures.nowOverride = previousNow
#endif
                window.setContentSize(NSSize(width: 1280, height: 900))
                model.queueWindowCommand(WorkPane.bridge.command, because: "snapshot-capture")
                await settle(2.0)
                let start = outcomes.count
                do {
                    let toggle = try setupButton(in: window, identifier: "bridge.fleet.quiet")
                    capture("live-bridge-fleet-collapsed", window: window)
                    try pressSetupButton(toggle, in: window)
                    await settle(0.8)
                    capture("live-bridge-fleet-expanded", window: window)
                } catch {
                    log("Fleet cards: quiet toggle unavailable: \(error)")
                    exit(1)
                }
                let shots = Array(outcomes.dropFirst(start))
                guard shots.count == 2, shots.allSatisfy({
                    $0.source == "composited" && $0.fraction >= WindowSelfCapture.completenessFloor
                }) else { log("Fleet cards: incomplete capture"); exit(1) }
                log("Fleet cards: collapsed and expanded captures complete")
                NSApp.terminate(nil)
                return
            }
            if ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_ONLY"] == "operation-catalog" {
                do { try await captureOperationPlan(model: model) }
                catch { log("Operation catalog scoped run failed: \(error)"); exit(1) }
                NSApp.terminate(nil)
                return
            }
            if ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_ONLY"] == "review" {
                let ok = await captureReview(model: model)
                if !ok { exit(1) }
                NSApp.terminate(nil)
                return
            }
            if ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_ONLY"] == "debrief" {
                let found = await captureDebrief(model: model)
                guard found else { exit(1) }
                NSApp.terminate(nil)
                return
            }
            if ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_ONLY"] == "plan-mount" {
                let ok = await capturePlanMount(model: model)
                if !ok { exit(1) }
                NSApp.terminate(nil)
                return
            }
            // Scoped title-bar check (COMMANDEM_LIVE_SNAPSHOT_ONLY=titlebar): the
            // real window at several widths, one capture each, then exit.
            if ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_ONLY"] == "titlebar" {
                model.pendingWindowCommand = "nextProject"
                await settle(1.0)
                if let w = mainWindow() {
                    for width in [1600.0, 1280.0, 1080.0, 900.0] {
                        w.setFrame(NSRect(x: w.frame.minX, y: w.frame.minY, width: width, height: w.frame.height), display: true)
                        await settle(1.2)
                        capture("live-titlebar-\(Int(width))")
                    }
                }
                NSApp.terminate(nil)
                return
            }
            model.queueWindowCommand("overview", because: "snapshot-capture")
            await settle(2.5) // fleet-feed first poll + the flow's 2s tick
            capture("live-00-home")

            // Select the first project so the detail pane is populated (not the
            // empty overview) -- the composite we most need to eyeball.
            model.pendingWindowCommand = "nextProject"
            await settle(0.8)
            capture("live-01-window-default")

            // The Admiral panel in each size (Mission m-dba62cfd): the real
            // assembled window with the panel open, plus a click-through probe
            // that proves views outside the overlay still receive the click.
            for side in AdmiralPanelSide.allCases {
                model.pendingWindowCommand = AdmiralPanelState.sideCommandPrefix + side.rawValue
                await settle(0.8)
                for size in AdmiralPanelSize.allCases {
                    model.pendingWindowCommand = AdmiralPanelState.sizeCommandPrefix + size.rawValue
                    await settle(1.2)
                    capture("live-admiral-\(side.rawValue)-\(size.rawValue)")
#if DEBUG
                    await stateLedger.runState(.admiralClickThrough, skip: hostOccluded(mainWindow()) ? "window occluded on the host (\(size.rawValue))" : nil) { try await admiralClickThrough(size: size) }
#endif
                }
            }
            model.pendingWindowCommand = AdmiralPanelState.sideCommandPrefix + AdmiralPanelSide.right.rawValue
            model.pendingWindowCommand = AdmiralPanelState.sizeCommandPrefix + AdmiralPanelSize.strip.rawValue
            await settle(0.8)
            capture("live-admiral-click-through")
            model.pendingWindowCommand = AdmiralPanelState.sizeCommandPrefix + "closed"
            await settle(0.6)

            // CROSS-PROJECT TAB SEARCH (owner decision 2026-11-26): choose a tab
            // of ANOTHER project through the tab search's own hook in the real
            // assembled window. The window must switch project and land on that
            // tab; "report" prints ok=true/false, and the capture shows it.
            model.pendingWindowCommand = "tabSearchOther:jump"
            await settle(1.2)
            model.pendingWindowCommand = "tabSearchOther:report"
            await settle(0.3)
            capture("live-01e-tab-search-other-project")
            model.pendingWindowCommand = "tabSearchOther:restore"
            await settle(0.8)

            // TOOLBAR STYLE (owner decision 2026-10-15, after
            // docs/toolbar-style-mockups.html): switch the style the SAME
            // way a user would -- writing ThemePrefs.toolbarStyleKey, the
            // exact @AppStorage key the new Settings "Toolbar style"
            // picker binds to -- and capture the ASSEMBLED window (project
            // toolbar + chat tab strip, sidebar, chrome all together),
            // which the off-screen harness structurally cannot render
            // (see "How the ASSEMBLED window is tested visually"). The
            // starting/restored style may follow a theme or an override;
            // record the actual resolution rather than infer it from the
            // image filename. Restore the original preference afterward.
            HarnessPrefs.store.set("underline", forKey: ThemePrefs.toolbarStyleKey)
            await settle(0.6)
            print("toolbar_capture case=underline pref=underline resolved=\(ToolbarChromeStyle.current(prefRaw: "underline").rawValue) theme=\(ThemeStore.current?.name ?? "none")")
            capture("live-01d-toolbar-underline")
            if let originalToolbarStyle {
                HarnessPrefs.store.set(originalToolbarStyle, forKey: ThemePrefs.toolbarStyleKey)
            } else {
                HarnessPrefs.store.removeObject(forKey: ThemePrefs.toolbarStyleKey)
            }
            await settle(0.6)
            print("toolbar_capture case=preference-restored pref=\(originalToolbarStyle ?? "follow-theme") resolved=\(ToolbarChromeStyle.current(prefRaw: originalToolbarStyle ?? "").rawValue) theme=\(ThemeStore.current?.name ?? "none")")
            capture("live-01e-toolbar-preference-restored")

            // Phase 109 P1: prove the real NavigationSplitView accepts the
            // narrow 58pt column and the project rail remains visible beside
            // the assembled detail panes. Restore expanded density for the
            // remaining fixtures, then restore the user's original preference
            // before terminating.
            model.pendingWindowCommand = "sidebar:compact"
            await settle(0.8)
            capture("live-01b-sidebar-compact")
            model.pendingWindowCommand = "sidebar:expanded"
            await settle(0.8)

            // Phase 109 P2: drive every activity destination through the same
            // pendingWindowCommand route used by app commands. The expanded
            // panel replaces the condensed rail; the captures prove the two
            // sidebar modes never render side by side.
            for destination in ["projects", "files", "search", "changes", "agents"] {
                model.pendingWindowCommand = "sidebar:\(destination)"
                await settle(1.0)
                capture("live-01c-activity-\(destination)")
            }
            model.pendingWindowCommand = "sidebar:projects"
            await settle(0.4)

            // Operation preview is read-only. The live probe never saves a draft.
            await stateLedger.runState(.operationPlan, skip: hostOccluded(mainWindow()) ? "window occluded on the host" : nil) {
                try await captureOperationPlan(model: model)
            }

            // THE CHAT PANE, on a project with a REAL transcript. Added
            // 2026-08-19 after the owner reported the document renderer "looks
            // weird" and asked for a live shot: every capture above is chrome
            // or fixture data, so the renderer they actually stare at all day
            // -- bubbles, cards, code blocks, wrapping, at the real pane width
            // with their own messages -- had NO live coverage. The off-screen
            // 34b case renders it in isolation at a fixed 640pt; only this one
            // shows it assembled, beside the sidebar and companion, at the
            // width the window really gives it.
            //
            // Pick the project with the most transcript, not the first: an
            // empty chat proves nothing about how a transcript looks.
            let chatty = model.projects
                .map(\.name)
                .max { a, b in
                    ChatRegistry.shared.existingChat(for: a)?.messages.count ?? 0
                        < (ChatRegistry.shared.existingChat(for: b)?.messages.count ?? 0)
                }
            if let chatty {
                model.navigate(to: chatty)
                ChatRegistry.shared.viewState(for: chatty).tab = .chat
                await settle(2.0)   // transcript preload + document build
                capture("live-07-chat-document")

                // JUMP-TO-LATEST PILL, scrolled up (owner report, 2026-10-28:
                // "the jump to latest message icon isn't appearing
                // consistently and it should be made bigger like the size of
                // the send button"). The off-screen harness cannot show this:
                // the pill lives in a SwiftUI overlay driven by
                // AppKitTranscriptView's `onScrolledUpChanged` callback, which
                // only fires from REAL NSScrollView geometry (a scroll
                // notification), so it needs an assembled, on-screen chat pane
                // with an actual NSScrollView to scroll. Find the mounted
                // scroll view (the AppKitTranscriptView's, when Settings >
                // Chat has it enabled, the same renderer `defaults read
                // com.scarcrux.commandem.menubar commandem.appkitChat`
                // confirms is this machine's real setting) and scroll it away
                // from the bottom by hand, mirroring AppKitTranscriptScrollAnchorTests'
                // own `middle(scroll)` helper.
                // Match `HoverTextView` specifically (AppKitTranscript.swift's
                // `makeNSView` is the only place one is created), not plain
                // `NSTextView`: the second pane's Roadmap view is ALSO a
                // TextKit document (doneDocText/openDocText, render doctrine's
                // "CONVERTED SO FAR" list) whose scroll view a generic
                // NSTextView check matched FIRST in a real run -- this
                // scrolled the roadmap, not the chat transcript, and the
                // resulting PNG showed no pill at all despite "wrote" logging
                // successfully (a real false-positive this comment-level
                // precision fixes).
                await captureJumpPill()

                // Mission 662: the same pane with a second chat tab open,
                // assembled at the real width (a window-level structural
                // change the off-screen set cannot show). The tab is closed
                // right after the capture: closeTab purges its preferences and
                // closeChatTab stops its chat, so the user's real pane is left
                // exactly as it was.
                let pane = ChatRegistry.storageKey(for: chatty)
                let before = ChatTabStore.state(for: pane)
                let opened = ChatTabStore.addTab(to: pane)
                log("chat-tabs: added tab \(opened.selected) to \(pane.debugDescription); paneDisplayed=\(ChatRegistry.shared.isDisplayedPane(pane))")
                // Behavioral proof, independent of the capture path: the pane
                // must come to host the NEW tab's chat namespace. Polled with a
                // deadline (and the latency logged) because a fixed settle
                // cannot tell "slow on a loaded machine" from "never happens".
                let expected = ChatRegistry.chatTabKey(paneKey: pane, tab: opened.selected)
                var hosted = "nil"
                var waitedForTab = 0.0
                while waitedForTab < 15 {
                    hosted = ChatRegistry.shared.displayedChatKey(pane: pane) ?? "nil"
                    if hosted.hasPrefix(expected + "\u{1}agent:") { break }
                    await settle(0.25)
                    waitedForTab += 0.25
                }
                log("chat-tabs: opened tab \(opened.selected); pane hosts "
                    + (hosted.hasPrefix(expected + "\u{1}agent:")
                       ? "the new tab after \(waitedForTab)s (PASS)"
                       : "\(hosted.debugDescription) after \(waitedForTab)s (FAIL)"))
                await settle(1.0)
                capture("live-07b-chat-tabs")

                // Mission m-c34c201d: the per-tab PERSONA picker and a tab
                // after a persona switch, in the assembled window. The picker
                // is the REAL descriptor list shown in a REAL NSMenu (opened
                // non-modally enough to capture: a main-queue block runs
                // inside menu tracking, captures the menu's own window, then
                // cancels tracking). The switch uses the same code the tab
                // menu action runs. The tab is closed right after (closeTab
                // purges persona/role/loadout markers with the tab's prefs).
                ChatPersonaCatalog.shared.refreshIfStale(path: model.commandemPath, project: chatty, maxAge: 0)
                await settle(3.0)
                var personaOptions = ChatPersonaCatalog.shared.options
                if personaOptions.isEmpty {
                    log("persona picker: CLI catalog empty; seeding fixture options")
                    personaOptions = [
                        ChatPersonaOption(slug: "developer", name: "Developer", role: "developer", source: "template"),
                        ChatPersonaOption(slug: "reviewer", name: "Reviewer", role: "reviewer", source: "template"),
                    ]
                    ChatPersonaCatalog.shared.seed(personaOptions)
                }
                let picked = personaOptions.first(where: { $0.slug == "reviewer" })
                    ?? personaOptions.first(where: { $0.role == "reviewer" }) ?? personaOptions[0]
                // A real NSMenu would not start tracking from this scripted
                // context (popUp returned at once in two attempts), so the
                // picker is shown as a popover over the assembled window,
                // listing the REAL descriptors the tab menu uses (title,
                // checkmark, enabled state). Disclosed: not the NSMenu itself.
                if let win = mainWindow(), let cv = win.contentView,
                   case .submenu(_, let items) = ChatTabPersonaMenu.entry(
                       current: nil, options: personaOptions, select: { _ in }) {
                    var rows: [(String, Bool)] = []
                    for case .action(let a) in items { rows.append((a.title, a.checked == true)) }
                    let list = VStack(alignment: .leading, spacing: 0) {
                        Text("Persona").font(.system(size: 11, weight: .semibold)).foregroundStyle(.secondary)
                            .padding(.horizontal, 12).padding(.vertical, 6)
                        ForEach(Array(rows.enumerated()), id: \.offset) { _, r in
                            HStack(spacing: 6) {
                                Text(r.1 ? "\u{2713}" : " ").frame(width: 12)
                                Text(r.0)
                                Spacer(minLength: 0)
                            }
                            .font(.system(size: 13)).padding(.horizontal, 10).padding(.vertical, 3)
                        }
                    }.frame(width: 260).padding(.vertical, 6)
                    let popover = NSPopover()
                    popover.behavior = .applicationDefined
                    popover.contentViewController = NSHostingController(rootView: list)
                    popover.show(relativeTo: NSRect(x: 330, y: cv.bounds.height - 110, width: 1, height: 1),
                                 of: cv, preferredEdge: .minY)
                    await settle(1.0)
                    if let pw = NSApp.windows.first(where: {
                        $0.isVisible && String(describing: type(of: $0)).contains("Popover")
                    }) {
                        capture("live-07d-persona-picker", window: pw)
                    } else {
                        log("persona picker: popover window not found")
                    }
                    popover.close()
                }
                ChatTabPersonaPrefs.apply(picked, project: chatty, preferenceKey: expected)
                let personaChat = ChatRegistry.shared.chat(project: chatty, key: expected, agent: "claude")
                // What the pane shows after the switch: the next-turn notice and
                // an operator note from this tab, whose header now carries the
                // persona's role (-> role robot). Messages die with the tab.
                let nowTs = Date()
                personaChat.messages.append(CommandemChat.ChatMessage(
                    role: "system", text: ChatTabPersonaMenu.feedback(picked, queued: true), timestamp: nowTs))
                personaChat.messages.append(CommandemChat.ChatMessage(
                    role: "user",
                    text: ChatAutomaticReason.operatorNote.wirePrefix
                        + "[operator from @side-lane as \(picked.role)] Reviewing the diff now. Two findings, both with repros.",
                    timestamp: nowTs, automaticReason: .operatorNote))
                model.navigate(to: chatty)
                log("persona switch: slug=\(ChatTabPersonaPrefs.slug(project: chatty, preferenceKey: expected) ?? "nil") "
                    + "role=\(ChatTabRolePrefs.role(project: chatty, preferenceKey: expected) ?? "nil")")
                await settle(1.0)
                capture("live-07e-persona-switched")
                ChatTabStore.closeTab(opened.selected, in: pane)
                ChatRegistry.shared.closeChatTab(
                    namespace: ChatRegistry.chatTabKey(paneKey: pane, tab: opened.selected))
                ChatTabStore.select(before.selected, in: pane)
                await settle(1.0)
                let restored = ChatRegistry.shared.displayedChatKey(pane: pane) ?? "nil"
                log("chat-tabs: after close, pane hosts "
                    + (restored.contains(ChatRegistry.chatTabMarker) ? "a tab (FAIL)" : "its own chat (PASS)")
                    + " \(restored.debugDescription)")

                // Mission 667: move a tab from the primary pane to its
                // secondary (companion) counterpart on the same project --
                // against the REAL ChatRegistry.shared singleton, not a
                // fresh test instance, so anything environment-specific
                // (global registry state a unit test's local ChatRegistry()
                // could never see) has a chance to surface. Proves the
                // namespace survives the move (same registry entry, not a
                // close/reopen) and that ownership resolution (basePaneKey)
                // follows it to the new pane.
                let secondaryPane = ChatRegistry.storageKey(for: chatty, secondary: true)
                let movedTab = ChatTabStore.addTab(to: pane)
                let movedNS = ChatTabStore.resolvedNamespace(forLocalID: movedTab.selected, inPane: pane)
                _ = ChatRegistry.shared.chat(project: chatty, key: movedNS, agent: "claude")
                let movedOK = ChatTabStore.move(movedTab.selected, from: pane, to: secondaryPane, before: nil)
                let ownerAfterMove = ChatRegistry.basePaneKey(movedNS)
                let resolvedAtDest = ChatTabStore.state(for: secondaryPane).ids.last
                    .map { ChatTabStore.resolvedNamespace(forLocalID: $0, inPane: secondaryPane) }
                log("chat-tab-transfer: move ok=\(movedOK) namespaceUnchanged="
                    + "\(resolvedAtDest == movedNS) ownerAfterMove=\(ownerAfterMove.debugDescription) "
                    + (movedOK && resolvedAtDest == movedNS && ownerAfterMove == secondaryPane
                       ? "(PASS)" : "(FAIL)"))
                // Clean up: close it at the destination (purges its true
                // namespace, resolved via the home ref, not the destination's
                // local formula) so the user's real state is left untouched.
                if let lastID = ChatTabStore.state(for: secondaryPane).ids.last, lastID != 0 {
                    let ns = ChatTabStore.resolvedNamespace(forLocalID: lastID, inPane: secondaryPane)
                    ChatTabStore.closeTab(lastID, in: secondaryPane)
                    ChatRegistry.shared.closeChatTab(namespace: ns)
                }

                // THE CONSOLIDATED NOTICE ROW (Mission m-a8da71ec), assembled
                // at the real pane width, beside the sidebar. The off-screen
                // 00j case proves the leaf renders; this proves it renders
                // correctly wired into the LIVE pane's own body (owner's own
                // report named the bug: a stacked interrupted+generic notice
                // leaving two banners visible instead of one consolidated
                // row -- window-level structure the off-screen harness cannot
                // see). Harness-only synthetic mutation against the SAME real
                // ChatRegistry.shared chat instance seedFixtureChats already
                // uses this way; restored and verified afterward so the
                // user's real pane is left exactly as it was.
                let noticeChat = ChatRegistry.shared.chat(for: chatty)
                noticeChat.interruptedNotice = true
                model.navigate(to: chatty)
                await settle(1.0)
                capture("live-07c-chat-notice-row")
                noticeChat.interruptedNotice = false
                await settle(0.3)
                log("chat-notice-row: restored interruptedNotice=false "
                    + (noticeChat.interruptedNotice == false ? "(PASS)" : "(FAIL)"))

                // MISSIONS | CAMPAIGNS ROADMAP TABS (owner, 2026-10-29): new
                // window-level structure in the per-project Roadmap pane -- a
                // segmented Picker above its scrolled content, switching
                // which section renders. The off-screen harness
                // (Snapshot.swift's "21-roadmap"/"21p-roadmap-campaigns-tab",
                // fixture data only) proves each tab's OWN content; it cannot
                // prove the tab switch is reachable and correctly assembled
                // inside the real split/sidebar/chrome, the gap this file
                // exists to close. Seed the REAL per-project remembered-tab
                // preference (RoadmapTabPrefs.perProjectKey, the exact
                // @AppStorage key a user's own tab click writes) to
                // .campaigns for `chatty` before switching its pane to
                // Roadmap, so this exercises the production resolve-on-load
                // path rather than a synthetic view-internal override.
                // Restored afterward so the user's own preference (if any)
                // survives the run, the same discipline chatty's other
                // mutations above already follow.
                let roadmapTabRawBefore = HarnessPrefs.store
                    .string(forKey: RoadmapTabPrefs.perProjectKey) ?? ""
                HarnessPrefs.store.set(
                    RoadmapTabPrefs.updating(roadmapTabRawBefore, project: chatty, tab: .campaigns),
                    forKey: RoadmapTabPrefs.perProjectKey)
                model.navigate(to: chatty)
                ChatRegistry.shared.viewState(for: chatty).tab = .roadmap
                await settle(1.5) // roadmap payload load + document build
                capture("live-15-roadmap-campaigns-tab")
                // OVERVIEW is now its own top-level project tab (toolbar
                // restructure): the dashboard document, no Roadmap sub-tab
                // switch. Switch the pane through Chat first so it remounts.
                ChatRegistry.shared.viewState(for: chatty).tab = .chat
                await settle(0.8)
                model.navigate(to: chatty)
                ChatRegistry.shared.viewState(for: chatty).tab = .overview
                await settle(4.0) // dashboard CLI read + document build
                capture("live-15b-overview-tab")
                // OVERVIEW of the three projects the redesign was judged on, at
                // single-pane and two-pane widths, over the real registry; plus an
                // idle render census on the first one (nothing changing).
                for (i, name) in ["Commandem", "example-portfolio", "beacon"].enumerated()
                where model.projects.contains(where: { $0.name == name }) {
                    ChatRegistry.shared.viewState(for: name).tab = .chat
                    await settle(0.5)
                    model.navigate(to: name)
                    ChatRegistry.shared.viewState(for: name).tab = .overview
                    await settle(6.0) // dashboard read + receipts + git history
                    capture("live-15f-overview-\(name)-single")
                    if i == 0 {
                        let names = ["ProjectOverviewTab", "ProjectOverviewContent", "OverviewCommitsCard", "OverviewRunsCard", "CommandemWindow"]
                        let before = names.map { RenderWatch.evaluationCount(for: $0) }
                        await settle(12)
                        let after = names.map { RenderWatch.evaluationCount(for: $0) }
                        let line = zip(names, zip(before, after)).map { "\($0) \(Double($1.1 - $1.0) / 12)/s" }.joined(separator: "; ")
                        log("overview idle census (12s): \(line)")
                    }
                    model.pendingWindowCommand = "toggleSecondPane"
                    await settle(0.8)
                    ChatRegistry.shared.viewState(for: name, secondary: true).tab = .overview
                    await settle(5.0)
                    capture("live-15g-overview-\(name)-two-pane")
                    model.pendingWindowCommand = "toggleSecondPane"
                    await settle(0.8)
                }
                // Click paths that go through the window's command route: send each
                // command the Overview sends and check the window consumed it.
                for d in [OverviewDestination.usage, .monitor, .agents, .approvals, .receipts(filter: "Commandem")] {
                    guard let cmd = d.windowCommand else { continue }
                    if case .receipts(let f) = d { model.pendingReceiptsFilter = f }
                    model.queueWindowCommand(cmd, because: "snapshot-capture")
                    await settle(1.5)
                    log("overview click path \(cmd): consumed=\(model.pendingWindowCommand == nil)")
                    model.pendingWindowCommand = WorkPane.closeCommand
                    await settle(0.6)
                }
                model.navigate(to: chatty)
                ChatRegistry.shared.viewState(for: chatty).tab = .overview
                await settle(1.0)
                // A SAVED legacy "overview" Roadmap sub-tab must open Missions
                // under Roadmap (it used to be the Overview document).
                ChatRegistry.shared.viewState(for: chatty).tab = .chat
                await settle(0.8)
                HarnessPrefs.store.set(
                    "{\"\(chatty)\":\"overview\"}",
                    forKey: RoadmapTabPrefs.perProjectKey)
                model.navigate(to: chatty)
                ChatRegistry.shared.viewState(for: chatty).tab = .roadmap
                await settle(2.0)
                capture("live-15c-roadmap-saved-overview-missions")
                // Use the real project toolbar click path. Bridge's first visit
                // opens Overview. Reopening a section restores its last entry.
                let sectionMemoryBefore = UserDefaults.standard.string(forKey: ProjectSectionMemory.key)
                HarnessPrefs.store.removeObject(forKey: ProjectSectionMemory.key)
                HarnessPrefs.store.set("{}", forKey: RoadmapTabPrefs.perProjectKey)
                ChatRegistry.shared.viewState(for: chatty).tab = .chat
                await settle(1.0)
                capture("live-15d-bar7-1-chat")
                pressProjectButton(ProjectNavStrip.Section.monitor.key)
                await settle(2.5)
                capture("live-15d-bar7-2-overview")
                pressProjectButton("Plan")          // default: Missions
                await settle(2.0)
                capture("live-15e-bar7-3-plan-missions")
                // Switch within Plan from the strip's own path, then leave and return:
                // the button must reopen Campaigns.
                ChatRegistry.shared.viewState(for: chatty).tab =
                    ProjectSectionNav.navigate(to: .roadmap(.campaigns), project: chatty)
                await settle(1.5)
                capture("live-15e2-bar7-plan-campaigns-via-strip")
                model.pendingWindowCommand = "tab:Actions"                 // Bridge > Control
                await settle(1.5)
                capture("live-15f-bar7-4-monitor-control")
                ChatRegistry.shared.viewState(for: chatty).tab =
                    ProjectSectionNav.navigate(to: .tab(.log), project: chatty)
                await settle(1.2)
                pressProjectButton("Chat")
                await settle(1.2)
                pressProjectButton(ProjectNavStrip.Section.monitor.key)       // remembered: Log
                await settle(1.5)
                capture("live-15f2-bar7-monitor-reopens-log")
                pressProjectButton("Review")        // default: News (same Roadmap tab as Plan)
                await settle(2.0)
                capture("live-15g-bar7-5-review-news")
                pressProjectButton("Plan")          // back to Campaigns, Roadmap pane stays mounted
                await settle(1.5)
                capture("live-15g2-bar7-plan-back-to-campaigns")
                ChatRegistry.shared.viewState(for: chatty).tab = .history
                await settle(1.2)
                capture("live-15g3-bar7-review-history-strip")
                ChatRegistry.shared.viewState(for: chatty).tab = .files
                await settle(1.2)
                capture("live-15h-bar7-6-code-files")
                pressProjectButton("Chat")
                await settle(1.0)
                pressProjectButton(ProjectNavStrip.Section.code.key)        // remembered: Files
                await settle(1.2)
                capture("live-15h2-bar7-code-button-strip")
                pressProjectButton("Terminal")
                await settle(1.5)
                capture("live-15i-bar7-7-terminal")
                // REVIEW FOLLOW-UP: the cycle route. Control remembered, cycle to Log
                // (cycleTab only sets the tab), click the LIT Monitor button: the pane
                // must not change.
                pressProjectButton(ProjectNavStrip.Section.monitor.key)
                await settle(0.8)
                ChatRegistry.shared.viewState(for: chatty).tab = .log
                await settle(0.6)
                pressProjectButton(ProjectNavStrip.Section.monitor.key)
                await settle(0.6)
                let afterLitClick = ChatRegistry.shared.viewState(for: chatty).tab
                log("lit-button-click: tab after clicking lit Monitor on Log = \(afterLitClick.rawValue) "
                    + (afterLitClick == .log ? "(PASS)" : "(FAIL)"))
                capture("live-15j-bar7-lit-click-keeps-log")
                // The longest project name, Plan lit: the name keeps its reserve.
                if let longest = model.projects.map(\.name).max(by: { $0.count < $1.count }) {
                    model.navigate(to: longest)
                    await settle(0.8)
                    pressProjectButton("Plan")
                    await settle(2.0)
                    capture("live-15k-bar7-long-name-\(longest.count)chars")
                    model.navigate(to: chatty)
                    await settle(0.8)
                }
                await resizeFitPass()
                ChatRegistry.shared.viewState(for: chatty).tab = .chat
                await settle(0.5)
                if let sectionMemoryBefore {
                    HarnessPrefs.store.set(sectionMemoryBefore, forKey: ProjectSectionMemory.key)
                } else {
                    HarnessPrefs.store.removeObject(forKey: ProjectSectionMemory.key)
                }
                log("roadmap-campaigns-tab: restored per-project tab prefs")
            }

            // PROJECT SWITCHER overlay (phase 165). The Ctrl-Tab MRU switcher
            // is hosted in CommandemWindow's existing settings `.overlay` and
            // driven by an AppKit LOCAL NSEvent monitor whose COMMIT fires on
            // key-UP (a `.flagsChanged` with Ctrl cleared). A scripted harness
            // cannot reliably synthesize that release into a local monitor, so
            // instead of faking modifier events we drive the SAME production
            // presentation path the controller uses on a real Ctrl-Tab:
            // populate the MRU by visiting a few projects (the real selection
            // onChange the app records from -> ProjectMRU.record), then call
            // the identical ProjectSwitcherState.open the controller calls in
            // `activate` with the same MRU snapshot. This renders the overlay's
            // REAL SwiftUI, not a stand-in, and it is not a runtime seam: the
            // call is reachable only from here, and this whole run() body is
            // guarded by `enabled` (COMMANDEM_LIVE_SNAPSHOT), so it can never
            // fire in normal app use.
            let switcherNames = Array(model.projects.map(\.name).prefix(3))
            for name in switcherNames {
                model.navigate(to: name)
                await settle(0.5) // let selection onChange fire -> ProjectMRU.record
            }
            let mru = ProjectMRU.shared.snapshot()
            if mru.count >= 2 {
                ProjectSwitcherState.shared.open(entries: mru) // == controller.activate
                await settle(0.6) // activation + the easeOut(0.12) opacity transition
                capture("live-08-project-switcher")
                ProjectSwitcherState.shared.close()
                await settle(0.3)
            } else {
                skipPrecondition("live-08-project-switcher", why: "MRU has \(mru.count) entries (<2)")
            }

            // AGENT BUILDER sheet (Mission m-ad137ec2 task t-04075665, U1):
            // a NEW window-level overlay (a sheet stacked two levels deep --
            // Profiles -> Personas -> Agent Builder), which the off-screen
            // harness renders in isolation (Snapshot.swift) but cannot prove
            // reachable from the real assembled window. "agentBuilderLive"
            // opens Profiles straight to Personas with the sheet already
            // presented (see CommandemWindow's pendingWindowCommand switch),
            // skipping two levels of synthetic clicks.
            let windowBeforeSheet = mainWindow()
            model.pendingWindowCommand = "agentBuilderLive"
            // DIAGNOSTIC + FIX (Mission m-59b6972f): the Agent Builder sheet
            // opens only after AgentPersonaSettingsPane's own .task(id:
            // project) finishes an ASYNC model.reload (it shells the CLI to
            // list personas), so a fixed settle raced that reload on a loaded
            // machine. Worse, the ORIGINAL logic broke on the FIRST non-main
            // window it found, which is the OUTER Profiles sheet (it becomes
            // key within ~0.3s) -- never proving the INNER Agent Builder sheet
            // had actually presented. Track the non-main window COUNT over
            // time instead (bounded poll, same discipline as the chat-tab
            // wait above) and log every visible window + its content view's
            // layout state right before capture, so a capture that lands on
            // the outer sheet -- or comes out blank -- is CONVICTED, not
            // silently accepted as "found".
            var waitedForBuilder = 0.0
            var sheetWindow: NSWindow? = nil
            var sawSecondSheet = false
            while waitedForBuilder < 10.0 {
                await settle(0.3)
                waitedForBuilder += 0.3
                let otherWindows = NSApp.windows.filter { $0.isVisible && $0 !== windowBeforeSheet
                    && !($0 is NSPanel) && String(describing: type(of: $0)) != "NSStatusBarWindow" }
                log("agent-builder-timeline: t=\(waitedForBuilder) otherWindows=\(otherWindows.count) "
                    + "numbers=\(otherWindows.map(\.windowNumber))")
                if otherWindows.count >= 2 {
                    // Two sheets deep: the LAST (most recently ordered-front)
                    // entry in NSApp.windows is the innermost/topmost one in
                    // practice, confirmed against isKeyWindow below.
                    sheetWindow = otherWindows.first { $0.isKeyWindow } ?? otherWindows.last
                    sawSecondSheet = true
                    break
                }
                if waitedForBuilder >= 3.0, let only = otherWindows.first, otherWindows.count == 1 {
                    // Only the outer sheet ever showed up; stop waiting once
                    // this has been stable for a few ticks rather than running
                    // the full 10s budget every time.
                    sheetWindow = only
                }
            }
            log("agent-builder sheet window: sawSecondSheet=\(sawSecondSheet) "
                + (sheetWindow != nil ? "captured a window after \(waitedForBuilder)s" : "NOT FOUND after \(waitedForBuilder)s, falling back to the main window"))
            logAllWindows("agent-builder-pre-capture")
            // The content view can report isVisible/keyWindow true while still
            // mid-layout on the very frame it was just attached in -- settle one
            // more beat so cacheDisplay draws a laid-out tree, not a transient one.
            await settle(0.4)
            if let sheetWindow { logWindowDiagnostics(sheetWindow, label: "agent-builder-captured-window") }
            capture("live-10-agent-builder", window: sheetWindow)
            model.pendingWindowCommand = "agentBuilderLiveClose"
            await settle(0.4)

            // Round 2 (Mission m-ad137ec2): the same real sheet stack, but the
            // inner sheet shows the field editor with an unsaved change.
            LiveSnapshot.agentBuilderEditFixture = true
            let windowBeforeEdit = mainWindow()
            model.pendingWindowCommand = "agentBuilderLive"
            var editSheet: NSWindow? = nil
            var waitedEdit = 0.0
            while waitedEdit < 10.0 {
                await settle(0.3)
                waitedEdit += 0.3
                let others = NSApp.windows.filter { $0.isVisible && $0 !== windowBeforeEdit
                    && !($0 is NSPanel) && String(describing: type(of: $0)) != "NSStatusBarWindow" }
                if others.count >= 2 { editSheet = others.first { $0.isKeyWindow } ?? others.last; break }
            }
            await settle(0.6)
            capture("live-10b-agent-builder-edit", window: editSheet)
            model.pendingWindowCommand = "agentBuilderLiveClose"
            LiveSnapshot.agentBuilderEditFixture = false
            await settle(0.4)

            _ = await captureDebrief(model: model)

            // RUN REPORTS / REPLAY / CONTEXT as main-window PANES. Run Reports
            // reads FIXTURE receipts (ReceiptsView.loaderOverride: 12 invented
            // runs, nothing from the owner's receipts.jsonl); Replay and Context
            // read the real CLI for a run that does not exist, so what they
            // capture is the honest failed-read state. Populated Replay/Context
            // layouts come from the off-screen fixture snapshots (44i/44j).
#if DEBUG
            ReceiptsView.loaderOverride = { _ in RunPaneFixture.parsed }
#endif
            model.pendingWindowCommand = WorkPane.receipts.command
            await settle(1.5)
            capture("live-10c-receipts-pane")
            model.pendingReplayRunID = "r-live-missing"
            model.pendingWindowCommand = WorkPane.replay.command
            await settle(2.5)
            capture("live-10d-replay-pane-failed-read")
            model.pendingContextOwner = "r-live-missing"
            model.pendingContextTurn = 1
            model.pendingWindowCommand = WorkPane.context.command
            await settle(2.5)
            capture("live-10e-context-pane-failed-read")
            // Failed read in Run Reports: a loader that returns the failure.
#if DEBUG
            ReceiptsView.loaderOverride = { _ in RunPaneFixture.failed }
#endif
            model.pendingWindowCommand = WorkPane.closeCommand
            await settle(0.5)
            model.pendingWindowCommand = WorkPane.receipts.command
            await settle(1.5)
            capture("live-10f-receipts-pane-failed-read")
#if DEBUG
            ReceiptsView.loaderOverride = { _ in RunPaneFixture.parsed }
#endif
            model.pendingWindowCommand = WorkPane.closeCommand
            await settle(0.5)
            // Idle census: lifetime body-eval counters before/after a quiet
            // window per pane. Ceiling 1.0/s (COMMANDEM_WORKPANE_IDLE_MAX_RATE).
            for (pane, view) in [(WorkPane.receipts, "ReceiptsView"), (.replay, "ReplayView"), (.context, "ContextInspectorView")] {
                if pane == .replay { model.pendingReplayRunID = "r-live-missing" }
                if pane == .context { model.pendingContextOwner = "r-live-missing"; model.pendingContextTurn = 1 }
                model.queueWindowCommand(pane.command, because: "snapshot-capture")
                await settle(3)
                await stateLedger.runState(.runPanesIdleRender) {
                    let ceiling = Double(ProcessInfo.processInfo.environment["COMMANDEM_WORKPANE_IDLE_MAX_RATE"] ?? "") ?? 1.0
                    var l0 = [Double](repeating: 0, count: 3); getloadavg(&l0, 3)
                    let before = RenderWatch.evaluationCount(for: view)
                    await settle(15)
                    let evals = RenderWatch.evaluationCount(for: view) - before
                    let rate = Double(evals) / 15
                    log("IDLE-CENSUS \(view) evals=\(evals) in 15s rate=\(String(format: "%.2f", rate))/s ceiling=\(ceiling)/s load1 \(String(format: "%.1f", l0[0])) cores \(ProcessInfo.processInfo.activeProcessorCount)")
                    if rate > ceiling { throw RunPaneIdleRenderFailure() }
                }
                model.pendingWindowCommand = WorkPane.closeCommand
                await settle(0.5)
            }
            // Idle census at a real 30-day size: 100 FIXTURE rows (the 12-row census
            // above understates an eager list of composed rows).
#if DEBUG
            ReceiptsView.loaderOverride = { _ in RunPaneFixture.parsed(count: 100) }
#endif
            model.pendingWindowCommand = WorkPane.receipts.command
            await settle(3)
            await stateLedger.runState(.runPanesIdleRender) {
                let ceiling = Double(ProcessInfo.processInfo.environment["COMMANDEM_WORKPANE_IDLE_MAX_RATE"] ?? "") ?? 1.0
                var l0 = [Double](repeating: 0, count: 3); getloadavg(&l0, 3)
                let before = RenderWatch.evaluationCount(for: "ReceiptsView")
                let rowsBefore = RenderWatch.evaluationCount(for: "ReceiptRow")
                await settle(15)
                let evals = RenderWatch.evaluationCount(for: "ReceiptsView") - before
                let rowEvals = RenderWatch.evaluationCount(for: "ReceiptRow") - rowsBefore
                let rate = Double(evals) / 15
                log("IDLE-CENSUS ReceiptsView@100rows evals=\(evals) in 15s rate=\(String(format: "%.2f", rate))/s rowEvals=\(rowEvals) ceiling=\(ceiling)/s load1 \(String(format: "%.1f", l0[0])) cores \(ProcessInfo.processInfo.activeProcessorCount)")
                if rate > ceiling { throw RunPaneIdleRenderFailure() }
            }
            capture("live-10i-receipts-pane-100rows")
            model.pendingWindowCommand = WorkPane.closeCommand
            await settle(0.5)
            // The same panes at the window's 900x560 minimum.
            if let win = mainWindow() {
                let original = win.frame
                win.setContentSize(NSSize(width: 900, height: 560))
                await settle(0.8)
                log("run-panes min-size window frame: \(win.frame.size)")
#if DEBUG
                ReceiptsView.loaderOverride = { _ in RunPaneFixture.parsed }
#endif
                model.pendingWindowCommand = WorkPane.receipts.command
                await settle(1.5)
                capture("live-10g-receipts-pane-900x560")
                model.pendingReplayRunID = "r-live-missing"
                model.pendingWindowCommand = WorkPane.replay.command
                await settle(2.5)
                capture("live-10h-replay-pane-900x560")
                win.setFrame(original, display: true)
                await settle(0.5)
            }
            ReceiptsView.loaderOverride = nil
            model.pendingWindowCommand = WorkPane.closeCommand
            await settle(0.6)

            // Inbox super-pane (titled (owner request) from the owner's
            // 2026-10-28 Option C merge until the 2026-10-29 rename back
            // to "Inbox" -- replaces the former dedicated Notifications
            // super-pane plus the standalone Approvals/Inbox sheets):
            // driven open through the SAME production command the menu +
            // toolbar icon fire, so the capture eyeballs the real
            // assembled pane (header, tab bar, rows + inline actions)
            // over the panes -- the window-level structural verification
            // the off-screen 27b case cannot give. Capture state names
            // (below) are kept as-is; they are not user-visible strings.
            model.pendingWindowCommand = "notifications"
            await settle(1.2) // super-pane transition + first inbox fetch
            capture("live-09-notification-center")

            // The SAME pane, opened via the "approvals" entry point --
            // proves every former separate destination (the overflow
            // menu, the native-notification click-through in
            // CommandemApp.swift, Home's glance tile) lands on the ONE
            // consolidated pane, pre-selected to its Approvals tab,
            // instead of a separate sheet.
            model.pendingWindowCommand = "approvals"
            await settle(1.0)
            capture("live-09b-needsyou-approvals")

            // Inbox with a LIVE approval card plus EXPIRED rows (4d9cd7713,
            // 24ce7cedc): the empty-state capture above proves nothing about
            // either. Fixture rows only; the ledger stays in memory so the
            // fixture support dir is not written.
            let priorApprovals = model.pendingApprovals
            let priorLedgerFile = ExpiredApprovalLedger.shared.fileURL
            let priorLedgerRows = ExpiredApprovalLedger.shared.items
            ExpiredApprovalLedger.shared.fileURL = nil
            ExpiredApprovalLedger.shared.removeAll()
            ExpiredApprovalLedger.shared.record(project: "Fixture web", waited: "10 min",
                at: Date().addingTimeInterval(-1800), id: "live-exp-1",
                preferenceKey: "fixture-pane/1", preview: "npm run lint --fix")
            ExpiredApprovalLedger.shared.record(project: "Fixture api", waited: "25 min",
                at: Date().addingTimeInterval(-5400), id: "live-exp-2")
            model.pendingApprovals = [
                ApprovalItem(id: "live-ap-1", project: "Fixture api", tool: "Bash",
                             preview: "go test ./internal/...", pattern: "go test *", kind: "gate")]
            await settle(1.0)
            capture("live-09b2-inbox-live-card-and-expired-rows")
            model.pendingApprovals = priorApprovals
            ExpiredApprovalLedger.shared.removeAll()
            for row in priorLedgerRows.reversed() {
                ExpiredApprovalLedger.shared.record(project: row.project, waited: row.waited, at: row.at,
                    id: row.id, preferenceKey: row.preferenceKey, preview: row.preview)
            }
            ExpiredApprovalLedger.shared.fileURL = priorLedgerFile

            // Hover cards vs menus (fe4897304): with a sidebar card and a tab
            // card showing in the assembled app, a menu beginning must hide
            // both, and the card level must sit below menu windows.
            MenuTrackingObserver.install(logging: false)
            HoverCardPolicy.clearSuppression()
            if let main = mainWindow() {
                let anchor = NSPoint(x: main.frame.minX + 140, y: main.frame.maxY - 160)
                ChatTabHoverCardController.shared.show(
                    ChatTabHoverSnapshot(project: "Fixture", agentLabel: ChatAgentPrefs.label("claude"), modelLabel: "Fixture model",
                                         effortLabel: "medium", stateLabel: "idle"),
                    owner: UUID(), near: anchor)
                await settle(0.5)
                capture("live-09b3-tab-hover-card-shown")
                let level = ChatTabHoverCardController.shared.debugPanel?.level.rawValue ?? Int.max
                let shown = ChatTabHoverCardController.shared.debugPanel?.isVisible ?? false
                NotificationCenter.default.post(name: NSMenu.didBeginTrackingNotification,
                                                object: NSMenu(title: "live-fixture"))
                let hidden = !(ChatTabHoverCardController.shared.debugPanel?.isVisible ?? false)
                log("hover-vs-menu: shown=\(shown) level=\(level) menuLevel=\(NSWindow.Level.popUpMenu.rawValue) hiddenAtMenuBegin=\(hidden)")
                if !(shown && level < NSWindow.Level.popUpMenu.rawValue && hidden) {
                    log("FAIL hover card must show below menu level and hide when a menu begins")
                    exit(1)
                }
                NotificationCenter.default.post(name: NSMenu.didEndTrackingNotification,
                                                object: NSMenu(title: "live-fixture"))
                HoverCardPolicy.clearSuppression()
            }

            // Discover / Review & Merge / Git rollup / Directives / Activity /
            // Matrix are main-window SUPER-PANES (WorkPane), no longer sheets:
            // open each by its saved pendingWindowCommand, capture the
            // assembled window, close through the same close command.
            for (pane, tag) in [(WorkPane.discover, "discover"), (.branchReview, "branch-review"),
                                (.gitRollup, "git-rollup"), (.brief, "brief"),
                                (.insights, "insights"), (.matrix, "matrix")] {
                model.queueWindowCommand(pane.command, because: "snapshot-capture")
                await settle(1.5)
                capture("live-09d-pane-\(tag)")
                model.pendingWindowCommand = WorkPane.closeCommand
                await settle(0.6)
            }
            // Same panes at the main window's MINIMUM (900x560 content), so
            // the ~650pt detail area is the real one, not a snapshot guess.
            if let win = mainWindow() {
                let originalSize = win.contentView?.bounds.size
                win.setContentSize(NSSize(width: 900, height: 560))
                await settle(0.8)
                for (pane, tag) in [(WorkPane.discover, "discover"), (.branchReview, "branch-review"),
                                    (.gitRollup, "git-rollup"), (.brief, "brief"),
                                    (.insights, "insights"), (.matrix, "matrix")] {
                    model.queueWindowCommand(pane.command, because: "snapshot-capture")
                    await settle(1.5)
                    capture("live-09e-pane-min-\(tag)")
                    model.pendingWindowCommand = WorkPane.closeCommand
                    await settle(0.6)
                }
                if let originalSize { win.setContentSize(originalSize); await settle(0.8) }
            }
            // IDLE RENDER RATE per pane: lifetime RenderWatch evals 10s apart,
            // with the pane open and nothing changing, logged with the machine
            // load. Panes load real data first (8s) so rows are populated when
            // the CLI answers in time.
            func evalCounts() -> [String: Int] {
                var out: [String: Int] = [:]
                for item in RenderWatch.evalReport(top: 400).components(separatedBy: ", ") {
                    guard let r = item.range(of: " x", options: .backwards),
                          let n = Int(item[r.upperBound...]) else { continue }
                    out[String(item[..<r.lowerBound])] = n
                }
                return out
            }
            for (pane, names) in [(WorkPane.discover, ["DiscoverView", "SuperPaneChrome"]),
                                  (.branchReview, ["BranchReviewView", "BranchRowCard"]),
                                  (.gitRollup, ["GitRollupView"]), (.brief, ["BriefEditorView"]),
                                  (.insights, ["InsightsView"]), (.matrix, ["AllSessionsGraphView", "SuperPaneChrome"])] {
                model.queueWindowCommand(pane.command, because: "snapshot-capture")
                await settle(8.0)
                let idleBefore = evalCounts()
                await settle(10.0)
                let idleAfter = evalCounts()
                var load = [Double](repeating: 0, count: 3)
                getloadavg(&load, 3)
                let cores = ProcessInfo.processInfo.activeProcessorCount
                for view in names {
                    let d = (idleAfter[view] ?? 0) - (idleBefore[view] ?? 0)
                    log("IDLE-RATE \(pane.rawValue) \(view): \(d) evals in 10s = \(Double(d) / 10.0)/s "
                        + "(load1=\(load[0]) cores=\(cores))")
                }
                capture("live-09f-idle-\(pane.rawValue)")
                model.pendingWindowCommand = WorkPane.closeCommand
                await settle(0.6)
            }

            // Esc in Discover's filter field with REAL key events through
            // NSApp.sendEvent (the full key-equivalent path): the first Esc must
            // clear the text and keep the pane, the second resigns focus, the third closes.
            do {
                func findField(_ root: NSView?) -> NSTextField? {
                    guard let root else { return nil }
                    if let f = root as? NSTextField, f.placeholderString == "Filter your recipes" { return f }
                    for sub in root.subviews { if let f = findField(sub) { return f } }
                    return nil
                }
                func sendKey(_ chars: String, keyCode: UInt16, in window: NSWindow) {
                    for type in [NSEvent.EventType.keyDown, .keyUp] {
                        if let e = NSEvent.keyEvent(with: type, location: .zero, modifierFlags: [],
                                                    timestamp: ProcessInfo.processInfo.systemUptime,
                                                    windowNumber: window.windowNumber, context: nil,
                                                    characters: chars, charactersIgnoringModifiers: chars,
                                                    isARepeat: false, keyCode: keyCode) {
                            NSApp.sendEvent(e)
                        }
                    }
                }
                func text(_ f: NSTextField) -> String { f.currentEditor()?.string ?? f.stringValue }
                if noActivate {
                    skipVMOnly("ESC-TEST discover filter (real key events, first responder)")
                } else if let win = mainWindow() {
                    model.pendingWindowCommand = WorkPane.discover.command
                    await settle(2.5)
                    if let field = findField(win.contentView), win.makeFirstResponder(field) {
                        for ch in "abc" { sendKey(String(ch), keyCode: 0, in: win); await settle(0.05) }
                        await settle(0.3)
                        log("ESC-TEST typed text='\(text(field))'")
                        // Key-window control (audit 2026-11-28): proves the VM carries real key
                        // events. The window must be key and the sentinel keystrokes must land.
                        if win.isKeyWindow && text(field) == "abc" {
                            keyControlPassed = true
                            log("KEY-WINDOW CONTROL ok: window is key and the sentinel keystrokes landed")
                        } else {
                            controlFailures.append("key-window control: isKeyWindow=\(win.isKeyWindow) typed='\(text(field))' (expected key window and 'abc')")
                        }
                        sendKey("\u{1b}", keyCode: 53, in: win)
                        await settle(0.5)
                        let after1 = findField(win.contentView)
                        log("ESC-TEST after first Esc: pane up=\(after1 != nil) text='\(after1.map(text) ?? "-")'")
                        sendKey("\u{1b}", keyCode: 53, in: win)
                        await settle(0.5)
                        log("ESC-TEST after second Esc (focus resigns first): pane up=\(findField(win.contentView) != nil)")
                        sendKey("\u{1b}", keyCode: 53, in: win)
                        await settle(0.8)
                        log("ESC-TEST after third Esc: pane up=\(findField(win.contentView) != nil)")
                    } else {
                        log("ESC-TEST skipped: filter field not found or not focusable")
                        controlFailures.append("key-window control: discover filter field not found or not focusable")
                    }
                    model.pendingWindowCommand = WorkPane.closeCommand
                    await settle(0.6)
                }
            }

            // The retired top-right Usage button now lands here: the "usage"
            // command opens Monitor scoped to Providers, whose header carries
            // the "Usage details" action. Monitor, Usage details and the
            // Activity timeline are main-window WORK PANES (not sheets), so
            // each is captured from the main window and closed with the
            // pane close command.
            model.pendingWindowCommand = "usage"
            await settle(1.5)
            capture("live-09c-monitor-providers-usage")
            model.pendingWindowCommand = WorkPane.usage.command
            await settle(1.5)
            capture("live-09d-usage-pane")
            model.pendingWindowCommand = WorkPane.activity.command
            await settle(1.2)
            capture("live-09e-activity-pane")
            // Pane census + real key events (LiveSnapshotPaneChecks).
            model.pendingWindowCommand = WorkPane.closeCommand
            await settle(0.8)
#if DEBUG
            await LiveSnapshotPaneChecks.snapshotEqualityCost(model: model)
            await LiveSnapshotPaneChecks.idleCensus(model: model, pane: .monitor, view: "MonitorView")
            await LiveSnapshotPaneChecks.idleCensus(model: model, pane: .usage, view: "UsageView")
            await LiveSnapshotPaneChecks.idleCensus(model: model, pane: .activity, view: "GlobalActivityView")
            if noActivate {
                skipVMOnly("pane Esc checks (NSApp.keyWindow, real key path)")
            } else if let win = mainWindow() { await LiveSnapshotPaneChecks.escapeChecks(model: model, window: win) }
#endif
            // The same three panes at the main window's 900x560 minimum.
            if let win = mainWindow() {
                let original = win.frame
                win.setContentSize(NSSize(width: 900, height: 560))
                await settle(0.8)
                log("min-size window frame: \(win.frame.size)")
                for (pane, tag) in [(WorkPane.monitor, "monitor"), (WorkPane.usage, "usage"), (WorkPane.activity, "activity")] {
                    model.queueWindowCommand(pane.command, because: "snapshot-capture")
                    await settle(1.5)
                    capture("live-09f-\(tag)-pane-900x560")
                }
                win.setFrame(original, display: true)
                await settle(0.5)
            }
            model.pendingWindowCommand = WorkPane.closeCommand
            await settle(0.8)

            // Main-window work SUPER-PANES (WorkPane): Agents, Reviews,
            // Automations, Experiments, Runner opened through the SAME
            // pendingWindowCommand the menu fires. They are panes of the main
            // window (not attached sheets), so the default main-window capture
            // is the right subject. Each is captured at the window's current
            // size and again at the 900x560 minimum (detail ~650pt wide), then
            // closed through the close command.
            let paneWindow = mainWindow()
            let paneFrame = paneWindow?.frame
            func loadAverage() -> String {
                var l = [Double](repeating: 0, count: 3)
                return getloadavg(&l, 3) == 3 ? String(format: "%.1f/%.1f/%.1f", l[0], l[1], l[2]) : "unknown"
            }
            for pane in [WorkPane.agents, .reviews, .automations, .experiments, .runner, .monitor, .usage, .activity] {
                model.queueWindowCommand(pane.command, because: "snapshot-capture")
                await settle(1.2)
                capture("live-09d-workpane-\(pane.rawValue)")
                if let w = paneWindow {
                    w.setContentSize(NSSize(width: 900, height: 560))
                    await settle(0.8)
                    log("workpane \(pane.rawValue) min-size window: \(Int(w.frame.width))x\(Int(w.frame.height)) frame (content min \(Int(w.contentMinSize.width))x\(Int(w.contentMinSize.height)))")
                    capture("live-09d-workpane-\(pane.rawValue)-900x560")
                    if let paneFrame { w.setFrame(paneFrame, display: true) }
                    await settle(0.5)
                }
                if let view = Self.workPaneCensusView(pane) {
                    // IDLE RENDER CENSUS. Counts the pane's own body evaluations over
                    // 20 idle seconds (RenderWatch.evaluationCount, exact, not the
                    // warn log) and FAILS the run when the rate exceeds the ceiling,
                    // so a re-rendering pane goes red instead of only being logged.
                    // Ceiling 1.0/s (COMMANDEM_WORKPANE_IDLE_MAX_RATE overrides).
                    await stateLedger.runState(.workPaneIdleRender) {
                        let ceiling = Double(ProcessInfo.processInfo.environment["COMMANDEM_WORKPANE_IDLE_MAX_RATE"] ?? "") ?? 1.0
                        let before = RenderWatch.evaluationCount(for: view)
                        // A zero rate only means something if the view rendered at all.
                        if before == 0 {
                            log("IDLE-CENSUS \(view) NEVER RENDERED: the pane did not mount or has no render tick, so 0.00/s would be vacuous")
                            throw WorkPaneIdleRenderFailure()
                        }
                        let load0 = loadAverage()
                        await settle(20)
                        let evals = RenderWatch.evaluationCount(for: view) - before
                        let rate = Double(evals) / 20
                        log("IDLE-CENSUS \(view) evals=\(evals) in 20s rate=\(String(format: "%.2f", rate))/s ceiling=\(ceiling)/s load \(load0) -> \(loadAverage())")
                        if rate > ceiling { throw WorkPaneIdleRenderFailure() }
                    }
                }
                model.pendingWindowCommand = WorkPane.closeCommand
                await settle(0.6)
            }

            // PLAN as a main-window SUPER-PANE on a deterministic 1,522-Mission
            // fixture (RoadmapBoardView.harnessCards: the preview path, so no CLI
            // and no poll; this isolates RENDER churn). Reports the mount
            // main-thread gap, then an IDLE RENDER CENSUS over 20 s that FAILS the
            // run above the ceiling, then captures per mode at the 900x560 minimum
            // and a wide size with the frame set programmatically.
            if let planMain = mainWindow() {
                let defaults = HarnessPrefs.store
                let previousView = defaults.object(forKey: "commandem.plan.view")
                let previousScope = defaults.object(forKey: "commandem.plan.scope")
                let originalFrame = planMain.frame
                // Cleanup is a defer so a throw anywhere below can never leave the
                // real defaults, the window frame or the fixture changed.
                defer {
                    planMain.setFrame(originalFrame, display: true, animate: false)
                    if let previousView { defaults.set(previousView, forKey: "commandem.plan.view") }
                    else { defaults.removeObject(forKey: "commandem.plan.view") }
                    if let previousScope { defaults.set(previousScope, forKey: "commandem.plan.scope") }
                    else { defaults.removeObject(forKey: "commandem.plan.scope") }
                    RoadmapBoardView.harnessCards = nil
                    PlanPollPolicy.assumeActive = false
                    if model.pendingWindowCommand == nil { model.pendingWindowCommand = WorkPane.closeCommand }
                }
                func planLoad() -> String {
                    var l = [Double](repeating: 0, count: 3)
                    return getloadavg(&l, 3) == 3 ? String(format: "%.1f/%.1f/%.1f", l[0], l[1], l[2]) : "unknown"
                }
                defaults.set("Table", forKey: "commandem.plan.view")
                defaults.set("all", forKey: "commandem.plan.scope")
                RoadmapBoardView.harnessCards = PlanLoadFixture.missions()
                let mountLoad = planLoad()
                let mountStart = Date().timeIntervalSince1970
                let guestLoad = mountLoad.split(separator: "/").first.map(String.init) ?? "unknown"
                log("PLAN-MOUNT-START epoch=\(mountStart) guest_load_1=\(guestLoad) guest_cores=\(ProcessInfo.processInfo.processorCount)")
                model.pendingWindowCommand = WorkPane.plan.command
                // Max gap between 20ms main-actor ticks while the pane mounts.
                let mountStats = await PlanMountProbe.measure(seconds: 4.0)
                let worstGap = mountStats.maxGap
                log("PLAN-MOUNT max main-thread gap \(String(format: "%.3f", worstGap))s in 4s after open, fixture=1522, load \(mountLoad) -> \(planLoad())")
                log("PLAN-MOUNT-SUM sum of gaps over 50ms \(String(format: "%.3f", mountStats.sumOver))s in 4s after open, ticks=\(mountStats.ticks)")
                let limitVerdict = PlanMountProbe.limitVerdict(
                    gap: worstGap, limit: PlanMountProbe.limitSeconds(env: ProcessInfo.processInfo.environment))
                log(limitVerdict.line)
                if limitVerdict.exceeded && !noActivate && ProcessInfo.processInfo.environment["COMMANDEM_PLAN_MOUNT_HOST_GATE"] != "1" {
                    controlFailures.append("PLAN-MOUNT over its limit: \(limitVerdict.line)")
                }
                capture("live-16-plan-pane-default")
                await stateLedger.runState(.planIdleRender) {
                    // Plan is tighter than the generic 1.0/s: an idle pane must not
                    // evaluate its body even once in 5 s (5 in 20 s fails), nor render
                    // more than 10 rows in 20 s. 20 body evals in 20 s is a failure.
                    let ceiling = Double(ProcessInfo.processInfo.environment["COMMANDEM_WORKPANE_IDLE_MAX_RATE"] ?? "") ?? 0.25
                    let rowCeiling = ceiling * 2
                    let rowsBefore = RenderWatch.evaluationCount(for: "PlanTableRow")
                    let viewBefore = RenderWatch.evaluationCount(for: "RoadmapBoardView")
                    let chromeBefore = RenderWatch.evaluationCount(for: "SuperPaneChrome")
                    let windowBefore = RenderWatch.evaluationCount(for: "CommandemWindow")
                    let load0 = planLoad()
                    await settle(20)
                    let rows = RenderWatch.evaluationCount(for: "PlanTableRow") - rowsBefore
                    let view = RenderWatch.evaluationCount(for: "RoadmapBoardView") - viewBefore
                    let chrome = RenderWatch.evaluationCount(for: "SuperPaneChrome") - chromeBefore
                    let window = RenderWatch.evaluationCount(for: "CommandemWindow") - windowBefore
                    log("PLAN-IDLE-CENSUS in 20s: PlanTableRow=\(rows) (\(String(format: "%.2f", Double(rows) / 20))/s) RoadmapBoardView=\(view) (\(String(format: "%.2f", Double(view) / 20))/s) SuperPaneChrome=\(chrome) CommandemWindow=\(window) body ceiling=\(ceiling)/s rows ceiling=\(rowCeiling)/s load \(load0) -> \(planLoad())")
                    if Double(rows) / 20 > rowCeiling || Double(view) / 20 > ceiling { throw PlanIdleRenderFailure() }
                }
                func planResize(_ width: CGFloat, _ height: CGFloat) async {
                    var f = planMain.frame
                    f.origin.y += f.height - height
                    f.size = CGSize(width: width, height: height)
                    planMain.setFrame(f, display: true, animate: false)
                    await settle(0.8)
                }
                await planResize(900, 560)
                for (mode, tag) in [("Table", "table"), ("Board", "board"),
                                    ("Timeline", "timeline"), ("Dependencies", "deps")] {
                    defaults.set(mode, forKey: "commandem.plan.view")
                    await settle(1.0)
                    capture("live-16-plan-pane-min-\(tag)")
                }
                await planResize(1500, 800)
                for (mode, tag) in [("Table", "table"), ("Board", "board")] {
                    defaults.set(mode, forKey: "commandem.plan.view")
                    await settle(1.0)
                    capture("live-16-plan-pane-wide-\(tag)")
                }
                // REAL REGISTRY census (harnessCards nil, the real CLI, the real poll):
                // close, reopen, then count ticks across 3+ poll cycles (the poll is
                // told to treat the harness app as active). Logged, not gated: real
                // data can legitimately change. Compare with the fixture census above.
                model.pendingWindowCommand = WorkPane.closeCommand
                await settle(0.8)
                RoadmapBoardView.harnessCards = nil
                PlanPollPolicy.assumeActive = true
                await planResize(1500, 800)
                model.pendingWindowCommand = WorkPane.plan.command
                await settle(8) // first real load
                let realRowsBefore = RenderWatch.evaluationCount(for: "PlanTableRow")
                let realViewBefore = RenderWatch.evaluationCount(for: "RoadmapBoardView")
                let realLoad0 = planLoad()
                await settle(50) // >= 3 poll cycles at 15 s
                let realRows = RenderWatch.evaluationCount(for: "PlanTableRow") - realRowsBefore
                let realView = RenderWatch.evaluationCount(for: "RoadmapBoardView") - realViewBefore
                log("PLAN-REAL-REGISTRY-CENSUS in 50s (>=3 polls): PlanTableRow=\(realRows) (\(String(format: "%.2f", Double(realRows) / 50))/s) RoadmapBoardView=\(realView) (\(String(format: "%.2f", Double(realView) / 50))/s) load \(realLoad0) -> \(planLoad())")
                PlanPollPolicy.assumeActive = false
                model.pendingWindowCommand = WorkPane.closeCommand
                await settle(0.8)
            }

            // Settings super-pane + each tab. Opening settings closes the notif
            // center (the command cases are mutually exclusive). Cycling the
            // re-capturing is the direct verification of the filter that shipped
            // broken (scrollTo-in-Form): each capture must show a DIFFERENT
            // section group, proving the sidebar selection swaps content.
            model.pendingWindowCommand = "settings"
            await settle(0.8)
            for (i, tab) in ["chat-defaults", "audio", "notifications", "agents", "appearance", "layout", "system"].enumerated() {
                HarnessPrefs.store.set(tab, forKey: "commandem.settingsTab")
                await settle(0.5)
                capture(String(format: "live-%02d-settings-%@", i + 2, tab))
                if tab == "agents" {
                    if hostOccluded(mainWindow()) {
                        skipVMOnly("agent-setup sheet (window occluded on the host)")
                    } else {
                        do {
                            try await captureAgentSetup()
                        } catch {
                            record("live-14-agent-setup", source: "none", fraction: 0)
                            log("agent-setup capture FAILED: \(error.localizedDescription)")
                            exit(1)
                        }
                    }
                }
            }

            // Command-center super-pane (renders under settings; settings closes
            // are not command-driven, so capture home LAST is not possible while
            // settings is up -- instead we already have it: reopen fresh is
            // overkill for a v1 audit). Home is captured via a clean relaunch if
            // needed; the default + settings tabs are the high-value set.

            // Fleet area (Mission m-7aaf3a41, S13): a STANDALONE NSWindow
            // (FleetWindow, not a sheet on the main window -- the documented
            // CommandemWindow type-check ceiling), opened through the SAME
            // production command every entry point (menu/palette/keybinding/
            // the home Fleet widget) uses. The off-screen harness
            // (Snapshot.swift's 65/65b cases) already proves the document +
            // overview render correctly with fixture data in isolation; this
            // proves the window-level assembly (a real top-level window, the
            // segmented tab control, the HSplitView) is actually REACHABLE
            // from the real app and lays out at a real window size -- the
            // same "static reasoning is least trustworthy on the assembled
            // window" rationale as the Agent Builder capture above.
            let windowBeforeFleet = mainWindow()
            model.pendingWindowCommand = "fleet"
            await settle(0.8) // window creation + first swarm-list poll tick
            let fleetWindow = (NSApp.keyWindow.flatMap { $0 !== windowBeforeFleet ? $0 : nil })
                ?? NSApp.windows.first { w in
                    w.isVisible && w !== windowBeforeFleet && w.title == ProductWorkspace.fleet.title
                }
            log("fleet window: \(fleetWindow != nil ? "found" : "NOT FOUND, falling back to the main window")")
            // Coordinator review (2026-10-21), FINAL finding after four
            // independent checks -- recorded honestly, including what did
            // NOT work, per the causal-design directive. The default
            // (no-Screen-Recording) cacheDisplay capture of this BRAND-NEW
            // top-level window shows only literal/explicit colors
            // (StatusPalette.bad's red dot + error text) and NO
            // `.primary`/`.secondary`-colored Text at all -- title, tabs
            // (except the AppKit-backed segmented control's own labels),
            // headers, node name, the remediation line. FOUR candidate
            // fixes were tried and MEASURED, not three assumed:
            //   1. layoutSubtreeIfNeeded() before capture -- no change.
            //   2. display() (a synchronous full display-if-needed pass,
            //      stronger than layout alone) -- no change.
            //   3. Explicitly applying the app's theme (.preferredColorScheme/
            //      .tint/.themedForeground, which this window previously
            //      lacked entirely -- a real, independent correctness fix,
            //      kept below) -- no change to the capture either.
            //   4. the compositor-level CGWindowListCreateImage capture --
            //      renders EVERY element correctly, every time, confirmed
            //      against this exact window state.
            // Four fixes converging on "only the compositor-level capture
            // works" rules out a color/appearance/layout BUG in the view
            // (hypothesis b; already independently ruled out by the
            // off-screen fixture reproduction rendering perfectly in both
            // light and dark, Snapshot.swift's 65c/65e) and instead names
            // the mechanism precisely: this is NOT a timing race fixable by
            // forcing layout/display/appearance earlier -- it is that
            // cacheDisplay's AppKit -drawRect: machinery cannot read
            // SwiftUI's Core-Animation-composited layer tree for a window
            // that was never added to the real window-server compositing
            // cycle a human (or CGWindowListCreateImage) would see. This is
            // the SAME documented class as the sidebar's blank cacheDisplay
            // capture (LiveSnapshot.swift's capture() doc comment) -- an
            // ACCEPTED cacheDisplay-fallback gap, not a product bug, and
            // covered by the off-screen + composited evidence above.
            // CORRECTED 2026-10-21: `capture()` tries the compositor path
            // FIRST, automatically, on every call (no opt-in) -- so on a
            // machine that already holds the Screen Recording grant for
            // this debug build (per signing-identity.sh's persistent
            // identity), this specific capture is fixed by construction and
            // needs no manual flag or one-off re-run. The four measurements
            // above stay as the causal record of WHY cacheDisplay alone
            // cannot capture this window, not as a manual workaround.
            fleetWindow?.contentView?.layoutSubtreeIfNeeded()
            fleetWindow?.display()
            capture("live-11-fleet-overview", window: fleetWindow)
            fleetWindow?.close()

            // The Swarms tab with REAL (likely empty) data. NOT routed back
            // through FleetWindow.show: its `current` weak reference can
            // still be non-nil for a moment after `.close()` above (AppKit
            // defers a closed, isReleasedWhenClosed=false window's actual
            // deallocation past this call frame), so an immediate second
            // `FleetWindow.show(initialTab: .swarms)` risks silently REUSING
            // the just-closed Overview window instead of opening a fresh
            // Swarms-tab one -- caught here because a first attempt produced
            // two byte-identical captures, both still on Overview. The first
            // capture above already proves the real entry point (the
            // pendingWindowCommand dispatch -> FleetWindow.show path) opens
            // the window; this one only needs to prove the SAME production
            // `FleetAreaView` renders the Swarms tab's real-data empty
            // state, so it hosts one directly in its own throwaway window.
            let swarmsView = FleetAreaView(model: model, previewTab: .swarms)
                .tint(FleetWindow.currentAccent)
                .themedForeground()
                .preferredColorScheme(FleetWindow.currentColorScheme)
            let fleetSwarmsWindow = NSWindow(
                contentRect: NSRect(x: 0, y: 0, width: 920, height: 640),
                styleMask: [.titled, .closable, .resizable],
                backing: .buffered, defer: false)
            fleetSwarmsWindow.isReleasedWhenClosed = false
            fleetSwarmsWindow.title = ProductWorkspace.fleet.title
            fleetSwarmsWindow.contentView = NSHostingView(rootView: swarmsView)
            fleetSwarmsWindow.center()
            LiveSnapshot.present(fleetSwarmsWindow)
            await settle(0.8) // window creation + first swarm-list poll tick
            // Same accepted cacheDisplay gap as live-11 above (see its
            // comment for the four-fix measurement); kept for consistency
            // and because display() genuinely is the stronger primitive
            // even though neither closes this particular gap.
            fleetSwarmsWindow.contentView?.layoutSubtreeIfNeeded()
            fleetSwarmsWindow.display()
            capture("live-12-fleet-swarms", window: fleetSwarmsWindow)
            fleetSwarmsWindow.close()

            // live-13: S14's live page -- the window-level assembly of the
            // control bar (Stop all / Steer all / Budget / Add worker /
            // Export) above the per-worker link-run document, for a
            // RUNNING swarm with live workers (so Steer/Budget/Kill links
            // are actually present to eyeball, not just the finished-swarm
            // shape #65/67 in Snapshot.swift already cover off-screen).
            // Same rationale as live-11/12 above: the off-screen harness
            // proves the document's pixels; this proves the ASSEMBLED
            // window (control bar + HSplitView + document) is reachable
            // and lays out at a real size.
            let runningRow: [SwarmsModel.ListRow] = {
                let json = """
                [{"id":"sw-live-13-running","name":"dep-audit-payments","origin":"conduct","status":"running","verdict":"incomplete","worker_counts":{"passed":0,"failed":0,"killed":0,"pending":1,"removed":0,"ungraded":0,"unverified":0,"cost_usd":0,"cost_label":"estimate","turns":0,"in_tokens":0,"out_tokens":0,"duration_s":0},"created_at":"2026-10-21T08:37:56Z","goal":"Audit dependencies across the payments group"}]
                """
                return (try? JSONDecoder().decode([SwarmsModel.ListRow].self, from: Data(json.utf8))) ?? []
            }()
            let runningRecord: SwarmsModel.Record? = {
                let json = """
                {"id":"sw-live-13-running","name":"dep-audit-payments","origin":"conduct","goal":"Audit dependencies across the payments group","status":"running","caps":{"max_turns":30,"max_budget_usd":8,"fanout":4},"workers":[{"id":"w1","project":"Pathem","surface":"local","role":"worker","agent":"claude","model":"sonnet","effort":"medium","task":"Audit go.mod/go.sum for known CVEs","state":"launched","run_id":"r-live-1","added_at":"2026-10-21T08:37:56Z"},{"id":"w2","project":"samplemodel-repro","surface":"local","task":"Audit requirements.txt for known CVEs","state":"pending","added_at":"2026-10-21T08:37:56Z"}],"created_at":"2026-10-21T08:37:56Z","live_workers":[{"id":"w1","project":"Pathem","surface":"local","role":"worker","agent":"claude","model":"sonnet","effort":"medium","task":"Audit go.mod/go.sum for known CVEs","state":"launched","run_id":"r-live-1","added_at":"2026-10-21T08:37:56Z","phase":"executing","passed":false},{"id":"w2","project":"samplemodel-repro","surface":"local","task":"Audit requirements.txt for known CVEs","state":"pending","added_at":"2026-10-21T08:37:56Z","passed":false}]}
                """
                return try? JSONDecoder().decode(SwarmsModel.Record.self, from: Data(json.utf8))
            }()
            let liveView = FleetAreaView(model: model, previewRows: runningRow, previewNodes: [],
                                         previewTab: .swarms, previewSelectedID: "sw-live-13-running",
                                         previewRecord: runningRecord, previewReport: nil)
                .tint(FleetWindow.currentAccent)
                .themedForeground()
                .preferredColorScheme(FleetWindow.currentColorScheme)
            let fleetLiveWindow = NSWindow(
                contentRect: NSRect(x: 0, y: 0, width: 920, height: 640),
                styleMask: [.titled, .closable, .resizable],
                backing: .buffered, defer: false)
            fleetLiveWindow.isReleasedWhenClosed = false
            fleetLiveWindow.title = ProductWorkspace.fleet.title
            fleetLiveWindow.contentView = NSHostingView(rootView: liveView)
            fleetLiveWindow.center()
            LiveSnapshot.present(fleetLiveWindow)
            await settle(0.8)
            fleetLiveWindow.contentView?.layoutSubtreeIfNeeded()
            fleetLiveWindow.display()
            capture("live-13-fleet-swarm-live-page", window: fleetLiveWindow)
            fleetLiveWindow.close()

            HarnessPrefs.store.set(originalSidebarDensity, forKey: "commandem.sidebarCollapsed")

            // CAPTURE SUMMARY (Mission m-59b6972f): printed EVERY run, not
            // only on failure, so `make live-snapshots`'s captured log
            // always has a durable, scannable record of what was actually
            // produced. This is the direct answer to the trigger that
            // opened this Mission -- Fleet panes, the Agent Builder sheet,
            // and several other states came out blank/mostly-transparent
            // with nobody told until a human happened to notice a
            // suspiciously plain PNG. An incomplete capture is now a build
            // failure by default, not a silent gap.
            let incomplete = outcomes.filter { $0.fraction < WindowSelfCapture.completenessFloor }
            log("CAPTURE SUMMARY: \(outcomes.count) state(s) captured, "
                + "\(incomplete.count) below the \(pct(WindowSelfCapture.completenessFloor))% opaque floor")
            for o in outcomes.sorted(by: { $0.fraction < $1.fraction }) {
                let tag = o.fraction < WindowSelfCapture.completenessFloor ? "INCOMPLETE" : "ok        "
                log("  \(tag) \(pct(o.fraction))% \(o.source.padding(toLength: 11, withPad: " ", startingAt: 0)) \(o.name)")
            }
            log("VM-ONLY SKIPPED: \(vmOnlySkipped.count) check(s)"
                + (vmOnlySkipped.isEmpty ? "" : ": " + vmOnlySkipped.joined(separator: "; "))
                + (noActivate ? " (no-activate mode: nothing here counts as a pass)" : ""))
            log("PRECONDITION SKIPPED: \(preconditionSkipped.count) state(s)"
                + (preconditionSkipped.isEmpty ? "" : ": " + preconditionSkipped.joined(separator: "; ")))
            log("PHASE-TIMES " + (HarnessPhase.summary().isEmpty ? "none recorded" : HarnessPhase.summary()))
            log("STATE FAILURES: \(stateLedger.failedStates.count) state(s): \(stateLedger.failedStates.map(\.rawValue).joined(separator: ", "))")
            if !stateLedger.failedStates.isEmpty {
                log("FAILING: a named state failed; allow-incomplete cannot override it")
                exit(1)
            }
            if !controlFailures.isEmpty {
                log("FAILING: \(controlFailures.count) control(s) failed: \(controlFailures.joined(separator: "; "))")
                exit(1)
            }
            if !noActivate && !keyControlPassed && ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_ONLY"] == nil {
                log("FAILING: the key-window control never ran, so this VM run proves nothing about key-window checks")
                exit(1)
            }
            // Declared minimum (audit 2026-11-28): a run that captured almost
            // nothing, or skipped checks it was supposed to run, is not green.
            // In the VM (activation on) nothing may SKIP and at least
            // COMMANDEM_LIVE_SNAPSHOT_MIN_STATES (default 100) states must exist.
            let minStates = Int(ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_MIN_STATES"] ?? "") ?? (noActivate ? 0 : 100)
            if outcomes.count < minStates {
                log("FAILING: only \(outcomes.count) state(s) captured, below the declared minimum \(minStates)")
                exit(1)
            }
            let unlisted = unlistedPreconditionSkips(preconditionSkipped, known: knownSkippablePreconditions)
            if !noActivate && !unlisted.isEmpty {
                log("FAILING: \(unlisted.count) state(s) skipped for an absent precondition and not listed as known-skippable: "
                    + unlisted.joined(separator: ", "))
                exit(1)
            }
            if !noActivate && !vmOnlySkipped.isEmpty {
                log("FAILING: \(vmOnlySkipped.count) check(s) skipped with activation on; in the VM nothing may SKIP")
                exit(1)
            }
            if stateLedger.mustFail(incompleteCount: incomplete.count, allowIncomplete: allowIncompleteCaptures) {
                log("FAILING: \(incomplete.count) capture(s) this doctrine relies on came out "
                    + "incomplete: \(incomplete.map(\.name).joined(separator: ", ")). "
                    + "Grant this debug build Screen Recording (see signing-identity.sh for the "
                    + "persistent-identity setup that keeps the grant across rebuilds), or set "
                    + "COMMANDEM_LIVE_SNAPSHOT_ALLOW_INCOMPLETE=1 to accept the gap and exit 0 anyway.")
                exit(1)
            }
            guard HarnessPrefsIsolation.isIsolated else {
                log("shutdown refused: live snapshot preferences are not isolated")
                exit(1)
            }
            log("done")
            // The full capture sequence can leave AppKit refusing a quit
            // request before delegate dispatch. Run the same cleanup after
            // this capture task releases its window references.
            Task { @MainActor in
                let stream = CommandemStream.active
                let attempt = stream?.attemptDiagnostics
                SnapshotDelegate.cleanupForTermination()
                await stream?.waitForStop()
                if let progress = attempt?.snapshot(), let pid = progress.processID {
                    guard progress.processExited else {
                        log("shutdown failed: stream exit unconfirmed for pid \(pid)")
                        exit(1)
                    }
                    log("shutdown observed stream exit: pid=\(pid)")
                }
                log("shutdown cleanup completed")
                exit(0)
            }
        }
    }
}

extension AgentEditorFields {
    /// Live-harness fixture for the Agent Builder editor state.
    static var liveFixture: AgentEditorFields {
        var f = AgentEditorFields()
        f.name = "code-reviewer"
        f.description = "Reviews changes for bugs and risk before they land."
        f.system = "You review a diff.\n\nReport only bugs you can prove, each cited by file and line."
        f.modelID = "claude-opus-5-5"
        f.modelEffort = "high"
        f.routingEngine = "claude"
        f.personaRole = "reviewer"
        f.toolsAllow = ["read", "grep", "glob"]
        f.permissionMode = "ask"
        f.outcomeGoal = "Every finding is cited"
        f.mcpServers = [.init(name: "commandem", commandem: true)]
        return f
    }
}


/// Pure choice among main-window candidates: the first one the WindowServer reports on
/// screen, else the first candidate (the old rule). Unit-tested without any window.
enum MainWindowSelection {
    static func pick<T>(_ candidates: [T], serverOnScreen: (T) -> Bool) -> T? {
        candidates.first(where: serverOnScreen) ?? candidates.first
    }
}

#if DEBUG
extension LiveSnapshot {
    /// Hit-tests AppKit views that lie OUTSIDE the open Admiral panel's frame
    /// (the uncovered work area beside a strip or pane, the sidebar in wide; the
    /// panel may dock on either side) and
    /// requires the window to route a click at their center to them. An overlay
    /// that swallowed clicks would return the hosting view or another view.
    @MainActor
    static func admiralClickThrough(size: AdmiralPanelSize) async throws {
        guard let win = mainWindow(), let root = win.contentView, let host = root.superview else {
            throw admiralProbeFailure(size, "admiral click-through: no window")
        }
        func screenFrame(_ n: NSObject) -> NSRect? {
            if let v = n as? NSView { return win.convertToScreen(v.convert(v.bounds, to: nil)) }
            if let ax = n as? any NSAccessibilityProtocol { return ax.accessibilityFrame() }
            return (n as AnyObject).accessibilityFrame?()
        }
        // The accessibility tree fills in lazily after the panel appears, so
        // look a few times. The panel spans the leftmost to the rightmost small
        // visible "admiral." control (size buttons at one end, pin and close at
        // the other, 12pt of padding each); it runs the full height of the work area.
        var left: CGFloat?
        var right: CGFloat?
        for _ in 0..<14 where left == nil {
            let nodes = try combinedNodes(win)
            let xs = nodes.compactMap { n -> CGFloat? in
                // The panel's controls (size buttons, pin, close) are small; the
                // container id "admiral.panel" is inherited by their nodes.
                guard let id = combinedID(n), id.hasPrefix("admiral."), combinedVisible(n, win), let f = screenFrame(n),
                      f.width > 4, f.width <= 24, f.height > 4, f.height <= 24 else { return nil }
                return root.convert(win.convertFromScreen(f), from: nil).minX
            }
            left = xs.min()
            right = nodes.compactMap { n -> CGFloat? in
                guard let id = combinedID(n), id.hasPrefix("admiral."), combinedVisible(n, win), let f = screenFrame(n),
                      f.width > 4, f.width <= 24, f.height > 4, f.height <= 24 else { return nil }
                return root.convert(win.convertFromScreen(f), from: nil).maxX
            }.max()
            if left == nil { try await Task.sleep(nanoseconds: 500_000_000) }
        }
        if size != .strip, left == nil || size == .wide, let nodes = try? combinedNodes(win) {
            // Diagnostic: every visible admiral node and where it sits.
            for n in nodes {
                guard let id = combinedID(n), id.hasPrefix("admiral."), combinedVisible(n, win), let f = screenFrame(n) else { continue }
                log("admiral node \(id) frame=\(root.convert(win.convertFromScreen(f), from: nil).integral)")
            }
        }
        guard let left else { throw admiralProbeFailure(size, "admiral click-through: no admiral nodes visible in \(size.rawValue)") }
        let panelRect = NSRect(x: left - 12, y: root.bounds.minY, width: (right ?? root.bounds.maxX) - left + 24, height: root.bounds.height)

        var tested = 0, reached = 0
        var misses: [String] = []
        var stack: [NSView] = root.subviews
        while let v = stack.popLast(), tested < 40 {
            stack.append(contentsOf: v.subviews)
            guard !v.isHiddenOrHasHiddenAncestor, v.window === win, !String(describing: type(of: v)).contains("NSHostingView"),
                  v is NSControl || v is NSTextView || (v is NSScrollView && !String(describing: type(of: v)).contains("Outline")) else { continue }
            let r = root.convert(v.bounds, from: v)
            guard r.width >= 24, r.height >= 16, root.bounds.contains(CGPoint(x: r.midX, y: r.midY)),
                  !r.intersects(panelRect) else { continue }
            tested += 1
            let hit = host.hitTest(root.convert(CGPoint(x: r.midX, y: r.midY), to: host))
            var cur: NSView? = hit
            var ok = false
            while let c = cur { if c === v { ok = true; break }; cur = c.superview }
            if !ok, let h = hit, h.isDescendant(of: v) { ok = true }
            if ok { reached += 1 } else { misses.append("\(type(of: v)) hit=\(hit.map { String(describing: type(of: $0)) } ?? "nil")") }
        }
        // SwiftUI controls (buttons) outside the panel. Each must be reached
        // by the view that OWNS it: in wide that is the sidebar column's own
        // hosting view, which the overlay must not cover.
        var swiftUITested = 0, swiftUIReached = 0
        if let nodes = try? combinedNodes(win) {
            for n in nodes where swiftUITested < 8 {
                guard setupRole(n) == .button, combinedVisible(n, win), let f = screenFrame(n),
                      f.width >= 12, f.height >= 10 else { continue }
                let r = root.convert(win.convertFromScreen(f), from: nil)
                guard !r.intersects(panelRect), root.bounds.contains(CGPoint(x: r.midX, y: r.midY)),
                      let owner = admiralOwningView(n),
                      let point = admiralProbePoint(frame: r, owner: owner, root: root) else { continue }
                swiftUITested += 1
                let hit = host.hitTest(root.convert(point, to: host))
                if let hit, hit === owner || hit.isDescendant(of: owner) { swiftUIReached += 1 }
                else {
                    // Roadmap 1267.16: name the view that took the click, not
                    // just its class, so the next miss convicts the overlay
                    // (or the probe geometry) instead of guessing at a tooltip.
                    misses.append("button \(combinedID(n) ?? "?") owner=\(type(of: owner)) hit=\(hit.map { String(describing: type(of: $0)) } ?? "nil") "
                        + admiralMissDetail(point: point, ownerFrame: root.convert(owner.visibleRect, from: owner), hit: hit, root: root))
                }
            }
        }
        tested += swiftUITested; reached += swiftUIReached
        log("admiral click-through size=\(size.rawValue) swiftUIButtons tested=\(swiftUITested) reached=\(swiftUIReached)")
        if size == .wide, swiftUITested == 0, let nodes = try? combinedNodes(win) {
            var roles: [String: Int] = [:]
            for n in nodes where !(n is NSView) {
                guard combinedVisible(n, win), let f = screenFrame(n), f.width >= 8 else { continue }
                let r = root.convert(win.convertFromScreen(f), from: nil)
                if r.maxX <= panelRect.minX { roles[setupRole(n)?.rawValue ?? "none", default: 0] += 1 }
            }
            log("admiral click-through wide: AX roles left of the overlay \(roles)")
        }
        if size == .wide, swiftUITested == 0 {
            // Follow-up: the role dump above shows AXButton nodes outside the
            // overlay, but none passes the candidate filter (visibility, size,
            // owning view). Until that is explained, wide is not proven.
            log("admiral click-through INCONCLUSIVE size=wide: no sidebar control passed the candidate filter")
            return
        }
        log("admiral click-through size=\(size.rawValue) panel=\(panelRect.integral) tested=\(tested) reached=\(reached) misses=\(misses.prefix(5))")
        if tested == 0 {
            // Nothing outside the panel is an AppKit control here (wide covers
            // the work area), so this size proves nothing either way.
            log("admiral click-through INCONCLUSIVE size=\(size.rawValue): no AppKit control outside the panel")
            return
        }
        guard reached == tested else { throw admiralProbeFailure(size, "admiral click-through: \(tested - reached) of \(tested) views outside the panel were not reached in \(size.rawValue)") }
    }

    /// The nearest NSView that owns an accessibility node.
    /// Where a real click at the owner's accessibility frame would land. The
    /// frame (`r`, root coordinates) is unclipped, so a chip scrolled out of its
    /// tab strip still reports a frame whose center sits over whatever is
    /// beneath the strip (the transcript). Aim at the part the owner really
    /// shows, or nil when none of it is on screen.
    /// Where a click-through miss happened: the probe point, the owner's visible
    /// frame, and the hit view's frame and ancestor chain (root coordinates).
    @MainActor static func admiralMissDetail(point: CGPoint, ownerFrame: NSRect, hit: NSView?, root: NSView) -> String {
        var chain: [String] = []
        var cur = hit?.superview
        while let c = cur, chain.count < 6 { chain.append(String(describing: type(of: c))); cur = c.superview }
        let hitFrame = hit.map { NSStringFromRect(root.convert($0.bounds, from: $0).integral) } ?? "nil"
        return "point=\(NSStringFromPoint(point)) ownerVisible=\(NSStringFromRect(ownerFrame.integral)) "
            + "hitFrame=\(hitFrame) hitChain=\(chain.joined(separator: "<"))"
    }
    @MainActor static func admiralProbePoint(frame r: NSRect, owner: NSView, root: NSView) -> CGPoint? {
        let shown = root.convert(owner.visibleRect, from: owner).intersection(r)
        guard !shown.isNull, shown.width >= 1, shown.height >= 1 else { return nil }
        return CGPoint(x: shown.midX, y: shown.midY)
    }

    @MainActor private static func admiralOwningView(_ node: NSObject) -> NSView? {
        var cur: NSObject? = node
        for _ in 0..<40 {
            guard let c = cur else { return nil }
            if let v = c as? NSView { return v }
            cur = (c as? any NSAccessibilityProtocol)?.accessibilityParent() as? NSObject
                ?? (c.accessibilityAttributeValue(.parent) as? NSObject)
        }
        return nil
    }

    private static func admiralProbeFailure(_ size: AdmiralPanelSize, _ detail: String) -> NSError {
        log("admiral click-through FAILED size=\(size.rawValue): \(detail)")
        return setupCaptureFailure(detail)
    }
}
#endif
