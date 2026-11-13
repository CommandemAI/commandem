import AppKit
import Combine
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Actual detail-route / split-companion composition with a scripted receiver.
/// No process is launched by the receiver; request receipts qualify delivery
/// into Reader, not physical child/FD ownership (covered by transport tests).
@MainActor
final class ProjectNewsMountedFixture {
    enum Placement: Equatable { case primary, companionFull, companionGlance }
    struct Failure: Error, CustomStringConvertible { let description: String }
    final class Window: NSWindow { override var canBecomeKey: Bool { true } }

    let window: Window
    let pipeline: Pipeline
    let model: CommandemModel
    let chat: CommandemChat
    let placement: Placement
    private let driver: Driver
    private let root: URL
    private let preferenceNamespace: String
    private let defaults: UserDefaults
    private var closed = false
    // Whether THIS fixture armed TestPrefsOverride (vs. finding one already
    // armed by a sibling fixture still alive in the same test -- e.g.
    // testTwoMountedConsumersRetainOneReaderUntilTheLastUnmount's `first`/
    // `second`). Only the arming fixture clears it in close(), so a second
    // concurrent fixture never yanks the override out from under the first.
    private let ownsOverride: Bool

    var sessions: ProjectNewsSessions { pipeline.sessions }
    var script: Receiver { pipeline.script }
    var clock: Clock { pipeline.clock }
    var readers: [ProjectNewsReader] { pipeline.readers }
    var project: String { driver.selection.project.name }

    init(placement: Placement, width: CGFloat = 1200, height: CGFloat = 760,
         project: String = "news-mounted-" + UUID().uuidString,
         pipeline: Pipeline? = nil,
         visibility: ProjectNewsVisibilityPolicy = .attachedForTesting,
         colorScheme: ColorScheme? = nil) throws {
        _ = NSApplication.shared
        self.placement = placement
        self.pipeline = pipeline ?? Pipeline()
        preferenceNamespace = "news-mounted-prefs-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: preferenceNamespace) else {
            throw Failure(description: "Cannot create isolated AppStorage suite")
        }
        self.defaults = defaults
        // ISOLATION: @AppStorage reads inside the mounted views already go
        // through `.defaultAppStorage(defaults)` below, but the plain
        // Swift pref stores (ChatTabPrefs, ChatDraftPrefs, ...) this
        // fixture's ProjectViewState/CommandemChat also touch have no
        // injectable `defaults` parameter -- armed here too so NEITHER
        // kind of read/write reaches the real, shared UserDefaults.standard
        // domain. A sibling fixture already alive (two fixtures mounted at
        // once in one test) keeps its own override instead of being
        // silently redirected onto this one's suite.
        if TestPrefsOverride.active == nil {
            TestPrefsOverride.active = defaults
            ownsOverride = true
        } else {
            ownsOverride = false
        }
        defaults.set("list", forKey: "commandem.roadmapPhaseView")
        root = FileManager.default.temporaryDirectory.appendingPathComponent(preferenceNamespace)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        try Data("# Synthetic mounted fixture only\n".utf8)
            .write(to: root.appendingPathComponent("commandem.toml"))
        model = CommandemModel(notificationCenter: NotificationCenterStore(),
                               synchronizeManifestPreferences: false)
        model.commandemPath = self.pipeline.executable
        chat = CommandemChat() // Never attached to a chat tab or started.
        let selected = Self.selection(project: project, root: root, namespace: preferenceNamespace)
        driver = Driver(selected)
        model.projects = [selected.project]
        let configuration = ProjectNewsViewConfiguration(sessions: self.pipeline.sessions,
                                                        visibility: visibility)
        let view = RootView(driver: driver, placement: placement, model: model, chat: chat,
                            configuration: configuration, preview: Self.roadmap(), defaults: defaults,
                            colorScheme: colorScheme)
        window = Window(contentRect: NSRect(x: -10000, y: -10000, width: width, height: height),
                        styleMask: [.titled, .miniaturizable], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.animationBehavior = .none
        if let colorScheme { window.appearance = NSAppearance(named: colorScheme == .dark ? .darkAqua : .aqua) }
        window.contentView = NSHostingView(rootView: view)
        self.pipeline.mounts += 1
        settle()
    }

    /// Explicitly opt into ordered-window production visibility in a native
    /// lifecycle case; unordered snapshot fixtures never count as that proof.
    func orderFront() { window.orderFront(nil); settle() }

    func switchProject(_ name: String) {
        let selected = Self.selection(project: name, root: root, namespace: preferenceNamespace)
        model.projects = [selected.project]
        driver.selection = selected
        settle()
    }

    /// Switches the embedded Roadmap's top-level tab (Mission: m-6719091c,
    /// Phase B): News and Missions/Campaigns are mutually exclusive now, so
    /// a test exercising ProjectNewsRegion's mount lifecycle on a `.primary`/
    /// `.companionFull` placement must select `.news` explicitly -- it is no
    /// longer simultaneously present the way the old split rendered it.
    /// No-op content-wise for `.companionGlance` (RoadmapGlanceView has no
    /// tabs; its compact news strip and mission content are both always
    /// shown together, unchanged from before).
    func selectTab(_ tab: RoadmapTab) {
        driver.tab = tab
        settle()
    }

    /// Bridges an async test SCENARIO into a synchronous XCTest entry point
    /// (Mission: m-6719091c, Phase B follow-up). The mechanism and the
    /// "keep the XCTest entry point and its native window owner
    /// synchronous" rationale are UNCHANGED from the original fix (Codex,
    /// 2026-10-23, `taskDraft`/`exerciseTaskDraft` in
    /// ProjectNewsDraftContinuityTests): the async XCTest entry mounting
    /// and tearing down an NSWindow hits the known InvalidTransition
    /// failed(deinit) toolchain class. That fix was scoped to the two
    /// tests it was diagnosed against; the Phase B tab-mounting timing
    /// shift (News and Missions/Campaigns no longer co-mounted, so a tab
    /// switch tears down/rebuilds more of the tree per transition) newly
    /// tripped the SAME toolchain class in several OTHER mounted-lifecycle
    /// tests across three files that never needed this bridge before --
    /// generalized here onto the shared fixture rather than duplicated per
    /// call site. The scenario body stays async and unchanged; only the
    /// entry point's own execution context becomes synchronous.
    func runSynchronously(timeout: TimeInterval = 30, joinTimeout: TimeInterval = 5,
                         _ scenario: @escaping @MainActor () async throws -> Void) throws {
        var result: Result<Void, Error>?
        let operation = Task { @MainActor in
            do {
                try await scenario()
                result = .success(())
            } catch {
                result = .failure(error)
            }
        }
        let deadline = ProcessInfo.processInfo.systemUptime + timeout
        while result == nil, ProcessInfo.processInfo.systemUptime < deadline {
            RunLoop.main.run(until: Date().addingTimeInterval(0.005))
        }
        if result == nil {
            // The outer bound qualifies this instrument, not product readiness.
            // Release only this fixture's continuations and retain its native
            // owner while the async scenario runs its existing catch/close.
            operation.cancel()
            readers.forEach { $0.deactivate() }
            script.close()
            clock.close()
            let joinDeadline = ProcessInfo.processInfo.systemUptime + joinTimeout
            while result == nil, ProcessInfo.processInfo.systemUptime < joinDeadline {
                RunLoop.main.run(until: Date().addingTimeInterval(0.005))
            }
            withExtendedLifetime(operation) {}
            throw Failure(description:
                "INSTRUMENT_INVALID synchronous scenario exceeded \(Int(timeout))s; owned task joined=\(result != nil). Run this arm in an isolated test process; do not continue a suite after nonjoin.")
        }
        let completed = try XCTUnwrap(result, "Synchronous scenario must have a terminal result")
        withExtendedLifetime(operation) {}
        try completed.get()
    }

    func settle() {
        window.contentView?.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.005))
        window.contentView?.layoutSubtreeIfNeeded()
    }

    func settleUntil(timeout: TimeInterval = 2, _ predicate: @MainActor () -> Bool) async throws {
        let deadline = ProcessInfo.processInfo.systemUptime + timeout
        repeat {
            settle()
            if predicate() { return }
            await Task.yield()
        } while ProcessInfo.processInfo.systemUptime < deadline
        throw Failure(description: "Mounted readiness timed out; project=\(project), calls=\(script.calls.count), "
            + "pending=\(script.pendingCount), visible=\(sessions.visibleSubscriptionCount), "
            + "sessions=\(sessions.storedSessionCount)")
    }

    func call(number: Int) async throws -> Receiver.Call {
        try await settleUntil { self.script.calls.contains { $0.id == number } }
        guard let call = script.calls.first(where: { $0.id == number }) else {
            throw Failure(description: "Request disappeared after delivery")
        }
        return call
    }

    func answer(_ call: Receiver.Call, snapshot: String, titles: [String],
                kind: String = "run", urls: [String?] = []) async throws {
        // group_count/group_oldest_ts (per event) and stale_runs_dropped (top
        // level) are REQUIRED fields on the generated contract (Mission:
        // m-6719091c); 0/"" is the "ungrouped"/"nothing dropped" sentinel a
        // real response sends.
        let events: [[String: Any]] = titles.enumerated().map { index, title in
            var row: [String: Any] = ["id": "repeated-source-label", "kind": kind,
                "project": call.project, "ts": "2026-10-20T12:00:00Z", "title": title, "ok": true,
                "group_count": 0, "group_oldest_ts": ""]
            if urls.indices.contains(index), let url = urls[index] { row["url"] = url }
            return row
        }
        let value: [String: Any] = ["project": call.project, "snapshot_id": snapshot,
            "observed_from": "2026-10-20T12:00:00Z", "observed_at": "2026-10-20T12:00:01Z",
            "refresh_ms": 15000, "coverage": "recent_retained_snapshot", "older": "not_supported",
            "limit": call.limit, "git_commit_limit": 10, "count": events.count,
            "stale_runs_dropped": 0, "events": events]
        let bytes = try JSONSerialization.data(withJSONObject: value, options: [.sortedKeys])
        try await complete(call, result: ProjectNewsTransport.Result(output: bytes, exitCode: 0,
            failure: nil, launched: false, childTerminated: false, descriptorsClosed: true))
        print("news_mounted_answer id=\(call.id) reader=\(call.readerIndex) snapshot=\(snapshot) count=\(events.count)")
    }

    func fail(_ call: Receiver.Call, failure: ProjectNewsTransport.Failure = .read) async throws {
        try await complete(call, result: .refused(failure))
        print("news_mounted_failure id=\(call.id) reader=\(call.readerIndex) failure=\(failure.rawValue)")
    }

    func complete(_ call: Receiver.Call, result: ProjectNewsTransport.Result) async throws {
        guard readers.indices.contains(call.readerIndex),
              let task = readers[call.readerIndex].currentTask else {
            throw Failure(description: "Delivered request has no owning reader task")
        }
        guard script.complete(call.id, result) else {
            throw Failure(description: "Request \(call.id) was already completed or never delivered")
        }
        await task.value
        print("news_mounted_completion id=\(call.id) reader=\(call.readerIndex) bytes=\(result.output.count) "
            + "scripted=true closed=\(result.closed) pending=\(script.pendingCount)")
        settle()
    }

    func newsText() throws -> NSTextView {
        let matches = views().compactMap { $0 as? NSTextView }
            .filter { $0.accessibilityIdentifier() == "project.news.document" }
        guard matches.count == 1, let value = matches.first else {
            throw Failure(description: "Expected one actual news NSTextView, found \(matches.count)")
        }
        return value
    }

    /// Tolerant sibling of `newsText()` (Mission: m-6719091c, Phase B
    /// follow-up): nil when NO news document is mounted at all (the
    /// expected state on a `.primary`/`.companionFull` fixture whose News
    /// tab was never selected), still throwing on the genuinely invalid
    /// "more than one" case `newsText()` itself guards against.
    func newsTextIfPresent() throws -> NSTextView? {
        let matches = views().compactMap { $0 as? NSTextView }
            .filter { $0.accessibilityIdentifier() == "project.news.document" }
        guard matches.count <= 1 else {
            throw Failure(description: "Expected at most one actual news NSTextView, found \(matches.count)")
        }
        return matches.first
    }

    var missionTexts: [NSTextView] {
        views().compactMap { $0 as? NSTextView }
            .filter { !$0.isEditable && $0.accessibilityIdentifier() != "project.news.document" }
    }

    /// Scrolls the shared mission-editor NSScrollView the way a real user
    /// would, by bringing the `commandem://mission/<missionIndex>` document
    /// anchor into view via the actual AppKit `scrollToVisible(_:)` route
    /// (never a synthetic offset/jump).
    ///
    /// Trigger (2026-10-22, coordinator review): a first attempt at this
    /// regression tried to GUARANTEE the selected mission's own controls
    /// (its "Add task…" row) stay on-screen without scrolling, by capping
    /// how much height the owner-approved half-pane news allocation could
    /// claim. Rejected: the owner's request was "project news should be
    /// half the pane", not "half unless something below it would need to
    /// scroll" -- the Roadmap content below news IS a normal scrolling
    /// ScrollView (RoadmapView.body_), and a control below the fold is
    /// reachable by scrolling, same as any other list content. The real
    /// product contract was never "visible without scrolling"; the test
    /// had baked in that assumption, so the test is what changes here, not
    /// the layout.
    ///
    /// Scrolling to the SELECTED mission's own row directly isn't possible
    /// -- it has no backing NSView of its own (a plain SwiftUI row, not an
    /// NSViewRepresentable document). Scrolling to the NEXT mission's
    /// document link instead works because that link IS backed by a real
    /// NSTextView glyph range, and it sits immediately after the selected
    /// row's trailing controls in document flow: `scrollToVisible(_:)`
    /// scrolls the MINIMUM amount needed to reveal its target, so bringing
    /// `missionIndex`'s link onscreen necessarily also reveals everything
    /// between the previous visible bottom and that link -- which is
    /// exactly the selected mission's own "Add task…" row.
    func scrollMissionEditor(toRevealMission missionIndex: Int) throws {
        for text in missionTexts where text.delegate is DecoratedDocInlineView.Coordinator {
            guard let storage = text.textStorage, let layout = text.layoutManager,
                  let container = text.textContainer else { continue }
            var found: NSRange?
            storage.enumerateAttribute(.link, in: NSRange(location: 0, length: storage.length)) { value, range, stop in
                guard let url = value as? URL, url.scheme == "commandem", url.host == "mission",
                      url.path == "/\(missionIndex)" else { return }
                found = range
                stop.pointee = true
            }
            guard let range = found else { continue }
            let glyphRange = layout.glyphRange(forCharacterRange: range, actualCharacterRange: nil)
            let rect = layout.boundingRect(forGlyphRange: glyphRange, in: container)
            guard text.scrollToVisible(rect) || text.enclosingScrollView != nil else {
                throw Failure(description: "Actual installed mission/\(missionIndex) link has no enclosing scroll view to reveal it in")
            }
            settle()
            print("news_mounted_scroll_to_reveal mission=\(missionIndex) rect=\(NSStringFromRect(rect)) "
                + "scrolled=true clip_origin=\(NSStringFromPoint(text.enclosingScrollView?.contentView.bounds.origin ?? .zero))")
            return
        }
        throw Failure(description: "No installed mission/\(missionIndex) document link found to scroll to")
    }

    /// Selects the Mission at zero-based `index` through the project Missions
    /// list's REAL click path: a synthesized mouse-down on that Mission's line
    /// in the actual `PlanMissionsTextView` (the same `mouseDown` -> `onSelect`
    /// route a user click takes). The list renders one line per Mission and the
    /// selected Mission's tasks live in the details panel.
    func selectMissionInList(_ index: Int) throws {
        let id = project + "\t" + String(index + 1)
        guard let tv = views().compactMap({ $0 as? PlanMissionsTextView }).first,
              let storage = tv.textStorage, let layout = tv.layoutManager, let container = tv.textContainer else {
            throw Failure(description: "No installed Missions list (PlanMissionsTextView) found")
        }
        var found: NSRange?
        storage.enumerateAttribute(PlanMissionsDoc.missionIDAttr, in: NSRange(location: 0, length: storage.length)) { value, range, stop in
            guard (value as? String) == id else { return }
            found = range; stop.pointee = true
        }
        guard let range = found else {
            throw Failure(description: "Mission \(index) has no line in the installed Missions list")
        }
        let glyphs = layout.glyphRange(forCharacterRange: NSRange(location: range.location, length: 1), actualCharacterRange: nil)
        let rect = layout.boundingRect(forGlyphRange: glyphs, in: container)
        let origin = tv.textContainerOrigin
        let inView = NSPoint(x: rect.minX + origin.x + 4, y: rect.midY + origin.y)
        let inWindow = tv.convert(inView, to: nil)
        guard let event = NSEvent.mouseEvent(with: .leftMouseDown, location: inWindow, modifierFlags: [],
                                             timestamp: ProcessInfo.processInfo.systemUptime,
                                             windowNumber: window.windowNumber, context: nil,
                                             eventNumber: 0, clickCount: 1, pressure: 1) else {
            throw Failure(description: "Could not synthesize the Missions list click")
        }
        var clicked: String?
        let prior = tv.onSelect
        tv.onSelect = { clicked = $0; prior($0) }
        tv.mouseDown(with: event)
        tv.onSelect = prior
        guard clicked == id else {
            throw Failure(description: "Missions list click selected \(clicked ?? "nothing"), wanted \(id)")
        }
        for _ in 0..<20 { settle() }
    }

    /// Opens the selected Mission's "Add task…" field in the details panel.
    /// SwiftUI buttons inside the panel's ScrollView expose no accessibility
    /// label, so the button is identified structurally: the panel is the
    /// right-hand HostingScrollView, its checklist precedes its comments, and
    /// both add affordances are the only short (caption-height, wider than a
    /// glyph) buttons in it, so the HIGHER of the two is "Add task…".
    func openInspectorAddTaskField() throws {
        let all = views()
        guard let panel = all.filter({ String(describing: type(of: $0)) == "HostingScrollView" })
                .max(by: { $0.convert($0.bounds, to: nil).minX < $1.convert($1.bounds, to: nil).minX }) else {
            throw Failure(description: "No details panel (HostingScrollView) mounted")
        }
        let panelFrame = panel.convert(panel.bounds, to: nil)
        let candidates = all.compactMap { $0 as? NSButton }.filter {
            let f = $0.convert($0.bounds, to: nil)
            return String(describing: type(of: $0)) == "SwiftUIAppKitButton" && panelFrame.contains(f)
                && f.height <= 14 && f.width > 30
        }.sorted { $0.convert($0.bounds, to: nil).minY > $1.convert($1.bounds, to: nil).minY }
        guard let button = candidates.first else {
            throw Failure(description: "No Add task button in the details panel")
        }
        button.performClick(nil)
        settle()
    }

    func liveDraftField(placeholder: String) throws -> NSTextField {
        let matches = views().compactMap { $0 as? NSTextField }
            .filter { $0.isEditable && $0.placeholderString == placeholder }
        guard matches.count == 1, let field = matches.first else {
            throw Failure(description: "Expected one live draft field '\(placeholder)', found \(matches.count)")
        }
        return field
    }

    func capture(name: String) throws {
        guard let destination = ProcessInfo.processInfo.environment["COMMANDEM_NEWS_CAPTURE_DIR"] else { return }
        guard name == (name as NSString).lastPathComponent, name != ".", name != "..",
              let content = window.contentView,
              let bitmap = content.bitmapImageRepForCachingDisplay(in: content.bounds) else {
            throw Failure(description: "Invalid capture name or unavailable mounted bitmap")
        }
        settle()
        content.cacheDisplay(in: content.bounds, to: bitmap)
        guard let bytes = bitmap.representation(using: .png, properties: [:]) else {
            throw Failure(description: "Mounted capture did not encode PNG")
        }
        try bytes.write(to: URL(fileURLWithPath: destination).appendingPathComponent(name + ".png"))
    }

    func close() async throws {
        guard !closed else { return }
        closed = true
        driver.mounted = false
        window.orderOut(nil)
        window.contentView = nil // Actual representable dismantle releases its own subscription.
        window.close()
        // This synthetic chat is never started. Avoid unrelated published chat
        // mutations during host teardown; an accidental start remains failure.
        let unexpectedChatStart = chat.everStarted
        if unexpectedChatStart { chat.stop() }
        print("news_mounted_chat_teardown everStarted=\(unexpectedChatStart) stopCalled=\(unexpectedChatStart)")
        pipeline.mounts -= 1
        defer {
            if ownsOverride { TestPrefsOverride.active = nil }
            defaults.removePersistentDomain(forName: preferenceNamespace)
            try? FileManager.default.removeItem(at: root)
        }
        await Task.yield()
        print("news_mounted_unmount mounts=\(pipeline.mounts) visible=\(sessions.visibleSubscriptionCount) "
            + "stored=\(sessions.storedSessionCount) pending=\(script.pendingCount) polls=\(clock.pendingCount)")
        if pipeline.mounts == 0 {
            let leakedOwners = sessions.visibleSubscriptionCount
            let tasks = readers.compactMap(\.currentTask)
            script.close()
            clock.close()
            // A broken product owner must still permit finite fixture cleanup,
            // but forced cancellation never converts its leaked token to PASS.
            if leakedOwners != 0 { readers.forEach { $0.deactivate() } }
            for task in tasks { await task.value }
            print("news_mounted_drain mounts=\(pipeline.mounts) visible=\(sessions.visibleSubscriptionCount) "
                + "stored=\(sessions.storedSessionCount) pending=\(script.pendingCount) polls=\(clock.pendingCount) "
                + "joined=\(tasks.count) leakedOwners=\(leakedOwners)")
            guard leakedOwners == 0 else {
                throw Failure(description: "Actual unmount leaked \(leakedOwners) visible news subscriptions")
            }
            try await settleUntil {
                self.sessions.storedSessionCount == 0 && self.script.pendingCount == 0 && self.clock.pendingCount == 0
            }
        }
        if unexpectedChatStart { throw Failure(description: "Synthetic news fixture unexpectedly started a chat") }
    }

    private func views() -> [NSView] {
        guard let content = window.contentView else { return [] }
        var result: [NSView] = [], pending = [content]
        while let view = pending.popLast() { result.append(view); pending.append(contentsOf: view.subviews) }
        return result
    }

    private struct Selection { let project: CommandemProject; let state: ProjectViewState }
    private final class Driver: ObservableObject {
        @Published var selection: Selection
        @Published var mounted = true
        // Mission: m-6719091c, Phase B -- the full Roadmap's News tab is
        // mutually exclusive with Missions/Campaigns now (no more
        // simultaneous split), so a mounted-lifecycle test that needs to
        // exercise ProjectNewsRegion must explicitly switch here. Unused
        // by `.companionGlance`, which has no tabs at all.
        @Published var tab: RoadmapTab = .missions
        init(_ selection: Selection) { self.selection = selection }
    }
    private static func selection(project name: String, root: URL, namespace: String) -> Selection {
        let project = CommandemProject(name: name, workingDir: root.path, isPeriodic: true,
            checkOK: true, checkResults: nil, error: nil, runningPID: nil, lastCompletion: nil,
            git: nil, gh: nil, agent: nil, claude: nil, vscodeOpen: nil, tags: nil,
            group: nil, bucket: "quiet", suggest: nil, links: nil)
        let state = ProjectViewState(project: name, prefKey: namespace + "|" + name)
        state.tab = .roadmap
        return Selection(project: project, state: state)
    }
    private static func roadmap() -> RoadmapPreview {
        let missions = (0..<28).map { index in
            RoadmapMission(title: "Fixture mission \(index): preserve the selected mission and reading position",
                status: index < 4 ? "now" : "next", note: "Fixture decision history without external reads.",
                campaign: nil, tasks: index == 0 ? [RoadmapTask(title: "Fixture selected task")] : nil)
        }
        return RoadmapPreview(missions: missions, passed: 3, total: 4, failing: [],
                              next: "Continue the selected fixture mission.")
    }
    private struct RootView: View {
        @ObservedObject var driver: Driver
        let placement: Placement
        let model: CommandemModel
        let chat: CommandemChat
        let configuration: ProjectNewsViewConfiguration
        let preview: RoadmapPreview
        let defaults: UserDefaults
        let colorScheme: ColorScheme?
        @State private var fraction = 0.5

        var body: some View {
            if driver.mounted {
                if placement == .primary {
                    // Mission: m-6719091c, Phase B follow-up -- `driver.tab`
                    // is a by-value capture the content closure reads
                    // (`previewRoadmapTab: driver.tab`), so per IsolatedHost's
                    // own doc comment ("every value the content reads from
                    // the outer view... must be IN the key") it belongs in
                    // the key. Omitting it was the actual root cause of the
                    // "Mounted readiness timed out, calls=0" failures: a
                    // tab switch updated `driver.tab` but updateNSView saw
                    // an unchanged key (just the project name) and never
                    // reassigned rootView, so the already-mounted
                    // ProjectDetailView kept its STALE previewRoadmapTab
                    // forever and ProjectNewsRegion never mounted.
                    IsolatedHost(key: [driver.selection.project.name, driver.tab] as [AnyHashable],
                                 colorScheme: colorScheme) {
                        ProjectDetailView(project: driver.selection.project, model: model, chat: chat,
                            state: driver.selection.state, previewLocalCommentCount: 0,
                            previewRoadmap: preview, previewRoadmapSelect: 0, previewNews: configuration,
                            previewRoadmapTab: driver.tab)
                            .defaultAppStorage(defaults)
                            .environment(\.accessibilityEnabled, true)
                            .tint(ThemeStore.current.map { Color(hex: $0.accent) }).themedForeground()
                    }
                } else {
                    DraggableSplit(fraction: $fraction) {
                        Color.clear.frame(maxWidth: .infinity, maxHeight: .infinity)
                    } second: {
                        // Same `driver.tab`-in-the-key fix as the `.primary`
                        // branch above; harmless for `.companionGlance`
                        // (RoadmapGlanceView never reads `previewTab`), but
                        // required for `.companionFull`.
                        IsolatedHost(key: [driver.selection.project.name, driver.tab] as [AnyHashable],
                                     colorScheme: colorScheme) {
                            ProjectRoadmapCompanion(project: driver.selection.project.name, model: model,
                                full: placement == .companionFull, onClose: {}, onOpenFull: {},
                                preview: preview, previewSelect: 0, newsConfiguration: configuration,
                                previewTab: driver.tab)
                                .defaultAppStorage(defaults)
                                .environment(\.accessibilityEnabled, true)
                                .tint(ThemeStore.current.map { Color(hex: $0.accent) }).themedForeground()
                        }
                    }
                }
            } else { Color.clear }
        }
    }

    @MainActor
    final class Pipeline {
        let executable = "/private/news-mounted-scripted-only"
        let script = Receiver()
        let clock = Clock()
        fileprivate var mounts = 0
        private(set) var readers: [ProjectNewsReader] = []
        lazy var sessions = ProjectNewsSessions { [unowned self] executable, _ in
            let index = readers.count
            let reader = ProjectNewsReader(executable: executable,
                runner: { [script] executable, project, limit in
                    await script.run(executable: executable, project: project, limit: limit, readerIndex: index)
                }, sleep: { [clock] duration in try await clock.sleep(duration) }, now: { [clock] in clock.now })
            readers.append(reader)
            return reader
        }
    }

    final class Receiver: @unchecked Sendable {
        struct Call {
            let id: Int
            let executable: String
            let project: String
            let limit: Int
            let readerIndex: Int
        }
        private let lock = NSLock()
        private var recorded: [Call] = []
        private var pending: [Int: CheckedContinuation<ProjectNewsTransport.Result, Never>] = [:]
        private var closed = false
        var calls: [Call] { lock.lock(); defer { lock.unlock() }; return recorded }
        var pendingCount: Int { lock.lock(); defer { lock.unlock() }; return pending.count }
        func run(executable: String, project: String, limit: Int, readerIndex: Int) async -> ProjectNewsTransport.Result {
            await withCheckedContinuation { continuation in
                lock.lock()
                guard !closed else {
                    lock.unlock()
                    print("news_mounted_request_refused reader=\(readerIndex) closed=true pending=0")
                    continuation.resume(returning: .refused(.cancelled)); return
                }
                let call = Call(id: recorded.count + 1, executable: executable, project: project,
                                limit: limit, readerIndex: readerIndex)
                recorded.append(call); pending[call.id] = continuation
                lock.unlock()
                print("news_mounted_request id=\(call.id) reader=\(readerIndex) executable=\(executable) "
                    + "project=\(project) projectBytes=\(project.utf8.count) limit=\(limit) scripted=true")
            }
        }
        @discardableResult
        func complete(_ id: Int, _ result: ProjectNewsTransport.Result) -> Bool {
            lock.lock(); let continuation = pending.removeValue(forKey: id); lock.unlock()
            continuation?.resume(returning: result)
            return continuation != nil
        }
        func close() {
            lock.lock(); closed = true; let continuations = Array(pending.values); pending.removeAll(); lock.unlock()
            continuations.forEach { $0.resume(returning: .refused(.cancelled)) }
        }
    }

    final class Clock: @unchecked Sendable {
        private let lock = NSLock()
        private var pending: [(UUID, CheckedContinuation<Void, Error>)] = []
        private var cancelled = Set<UUID>()
        private var recorded: [UInt64] = []
        private var date = Date(timeIntervalSince1970: 1_700_000_000)
        private var closed = false
        var now: Date { lock.lock(); defer { lock.unlock() }; return date }
        var durations: [UInt64] { lock.lock(); defer { lock.unlock() }; return recorded }
        var pendingCount: Int { lock.lock(); defer { lock.unlock() }; return pending.count }
        func advance(seconds: TimeInterval = 1) { lock.lock(); date.addTimeInterval(seconds); lock.unlock() }
        func sleep(_ duration: UInt64) async throws {
            let id = UUID()
            try await withTaskCancellationHandler {
                try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
                    lock.lock()
                    guard !closed, cancelled.remove(id) == nil else {
                        lock.unlock(); continuation.resume(throwing: CancellationError()); return
                    }
                    recorded.append(duration); pending.append((id, continuation)); lock.unlock()
                }
            } onCancel: { self.cancel(id) }
        }
        @discardableResult
        func fireOne() -> Bool {
            lock.lock(); let next = pending.isEmpty ? nil : pending.removeFirst(); lock.unlock()
            next?.1.resume()
            return next != nil
        }
        private func cancel(_ id: UUID) {
            lock.lock()
            if let index = pending.firstIndex(where: { $0.0 == id }) {
                let continuation = pending.remove(at: index).1
                lock.unlock(); continuation.resume(throwing: CancellationError())
            } else { if !closed { cancelled.insert(id) }; lock.unlock() }
        }
        func close() {
            lock.lock(); closed = true; let continuations = pending
            pending.removeAll(); cancelled.removeAll(); lock.unlock()
            continuations.forEach { $0.1.resume(throwing: CancellationError()) }
        }
    }
}
