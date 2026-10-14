import AppKit
import SwiftUI

/// Mission 662 task 9: real-window verification of the pane-switch pill-
/// callback routing fix (commit e2dfc9171, "fix(ux): refresh chat tab
/// callbacks when the pane changes"). The task's existing automated coverage
/// (ChatTabClickRoutingTests) mounts `ChatTabStrip` ALONE in an off-screen
/// `NSHostingView`, driven by a `Driver` stand-in for the real window. This
/// harness instead exercises the REAL assembled window, the REAL
/// `ChatTabStore`/`ChatRegistry`, and a REAL project-pane switch through
/// `CommandemWindowView.selection` -- the production path the design doc
/// (docs/design-662-tab-click-routing.md) could not certify live ("Installed/
/// live first-tab click: UNKNOWN; CUA app-change guard prevented further live
/// input").
///
/// Deliberately NOT the single already-running `/Applications/Commandem.app`
/// process: that instance is in active concurrent use (many live chat/agent
/// sessions attached), and scripting clicks into its real panes risks
/// disrupting work in progress. This harness runs an ISOLATED, throwaway copy
/// of the same fixed source (its own support dir, defaults domain, and
/// bundle id -- the same doctrine `verify-chat-autoscroll.sh` and
/// `verify-saved-views.sh` already use for this project's other assembled-
/// window checks), so it is real production code, a real on-screen window,
/// and a real `NSEvent` mouse click -- just never the shared instance.
@MainActor
enum ChatTabClickLiveProbe {
    nonisolated static let enabled: Bool = {
        let env = ProcessInfo.processInfo.environment
        return LiveSnapshot.enabled && LiveSoak.enabled
            && env["COMMANDEM_TABCLICK_ONLY"] == "1"
            && !(env["COMMANDEM_SUPPORT_DIR"] ?? "").isEmpty
    }()

    private struct Verdict: Codable {
        let schema = "commandem.tabclick-verification/1"
        var status: String
        var detail: String
        var actualMousePresses: Int
        let interaction = "NSEvent mouse down/up through NSWindow.sendEvent at the rendered root chat-tab pill"
        var selectedPaneA: Int
        var selectedPaneB: Int
        var assertions: [String: Bool]
        let limitations = [
            "Runs an isolated throwaway app process (own support dir, defaults domain, bundle id); not the already-running, actively-used /Applications/Commandem.app instance.",
            "Two synthetic projects with no provider process (LiveSoak suppresses chat/session spawn); it exercises ChatTabStrip/ChatTabStore/ChatRegistry/selection end to end, not a real conversation.",
        ]
    }

    private enum Failure: Error {
        case blocked(String)
        case failed(String)

        var detail: String {
            switch self {
            case .blocked(let message), .failed(let message): return message
            }
        }

        var status: String {
            switch self {
            case .blocked: return "BLOCKED"
            case .failed: return "FAIL"
            }
        }
    }

    static let projectA = "Tab Click A"
    static let projectB = "Tab Click B"

    private static var pillFrames: [String: NSView] = [:]
    private static var actualMousePresses = 0

    /// Registered by `ChatTabPill` itself (ChatTabStrip.swift), gated on
    /// `enabled` -- a content-free geometry witness, same pattern as
    /// `AutoScrollBottomProbe`/`ChatStylePresetButtonProbe`/
    /// `PreviewReturnCloseButtonProbe`. Never intercepts input or replaces
    /// the pill's own action.
    static func register(_ frame: NSView, paneKey: String, id: Int) {
        // Shared geometry witness: the chat-tab drag live probe (Mission
        // ???, docs/design-pane-tab-transfer.md's disclosed CGEventPost
        // gap) needs the SAME rendered pill frames this click probe already
        // collects, so it reuses this registry rather than duplicating a
        // second NSViewRepresentable witness. Gated on EITHER probe's own
        // env var; a normal run (both false) still registers nothing.
        guard enabled || ChatTabDragLiveProbe.enabled else { return }
        pillFrames["\(paneKey)\u{1}\(id)"] = frame
    }

    /// Read-only accessor for a registered pill's frame, keyed exactly as
    /// `register` stores it. Used by `ChatTabDragLiveProbe` so a second
    /// probe can drive real drags against the same geometry without a
    /// second collection point to drift out of sync.
    static func frame(paneKey: String, id: Int) -> NSView? {
        pillFrames["\(paneKey)\u{1}\(id)"]
    }

    static var knownFrameKeys: [String] { pillFrames.keys.sorted() }

    static func run(model: CommandemModel) async {
        guard enabled, let directory = LiveSnapshot.dir else { return }
        let output = URL(fileURLWithPath: directory, isDirectory: true)
        do {
            try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true)
            try seedProjects(model: model)
            await settle(1)
            guard let window = mainWindow() else { throw Failure.blocked("No fixture document window.") }
            // More than one main-shaped window can exist at launch (window
            // restoration). Each hosts its OWN CommandemWindowView observing
            // the SAME `model`, so a single `pendingWindowCommand` mutation
            // would otherwise be consumed by EVERY window's handler --
            // calling ChatTabStore.addTab twice per project, exactly the
            // doubled-tab corruption a first run of this harness hit
            // (ids [0,1,2] instead of [0,1]). Mirrors
            // PreviewReturnVerification's identical guard.
            let windows = NSApp.windows.filter { $0.isVisible && !($0 is NSPanel)
                && ($0.contentView?.bounds.width ?? 0) > 500
                && ($0.contentView?.bounds.height ?? 0) > 300 }
            for extra in windows where extra !== window { extra.close() }
            window.makeKeyAndOrderFront(nil)
            await settle(0.5)

            try await command("tabClickFixture:setup", model: model)
            await settle(0.8)
            capture("tabclick-01-pane-a")

            // The switch itself: the production path a sidebar click takes
            // (CommandemWindowView.selection), not a backdoor model mutation.
            // Pane A and pane B were set up with the IDENTICAL shape (ids
            // [0, 1], tab 0 "Claude" and currently UNSELECTED in both -- the
            // reproduced mechanism needs the rendered pill to look the same
            // across the switch, not just the project underneath it).
            try await command("tabClickFixture:switchToB", model: model)
            await settle(0.8)
            capture("tabclick-02-pane-b-before-click")

            let key = "\(projectB)\u{1}0"
            guard let frame = pillFrames[key], frame.window === window,
                  frame.bounds.width > 1, frame.bounds.height > 1 else {
                throw Failure.blocked("Root chat-tab pill for pane B has no usable rendered frame "
                    + "(known keys: \(pillFrames.keys.sorted())).")
            }
            log("Pressing pane B's root tab pill at \(frame.convert(frame.bounds, to: nil)).")
            try press(frame, window: window)
            await settle(0.8)
            capture("tabclick-03-pane-b-after-click")

            let receipt = try await record(model: model, output: output)
            let selectedA = receipt[projectA] ?? -1
            let selectedB = receipt[projectB] ?? -1
            var assertions: [String: Bool] = [:]
            assertions["clicked_pane_selected_root_tab"] = selectedB == 0
            assertions["other_pane_selection_untouched"] = selectedA == 1
            capture("tabclick-04-final")

            guard selectedB == 0 else {
                throw Failure.failed("The click on pane B's root tab pill did not select it "
                    + "(pane B selected=\(selectedB)); the first-tab-click regression reproduced.")
            }
            guard selectedA == 1 else {
                throw Failure.failed("Pane A's own selection changed (now \(selectedA)) from a "
                    + "click delivered while pane B was displayed; the stale-callback-from-the-"
                    + "previous-pane regression (docs/design-662-tab-click-routing.md) reproduced.")
            }

            try write(Verdict(status: "PASS",
                detail: "A real NSEvent click on the root chat-tab pill, delivered after switching "
                    + "the displayed project pane while the pill stayed visually identical (same "
                    + "id, title, and unselected state), selected the CURRENTLY DISPLAYED pane's "
                    + "root tab and left the other pane's own selection untouched.",
                actualMousePresses: actualMousePresses, selectedPaneA: selectedA, selectedPaneB: selectedB,
                assertions: assertions), to: output.appendingPathComponent("tabclick-verification.json"))
            log("PASS; evidence: \(output.path)")
            exit(0)
        } catch {
            let failure = error as? Failure ?? .blocked("Harness error: \(error.localizedDescription)")
            try? write(Verdict(status: failure.status, detail: failure.detail,
                actualMousePresses: actualMousePresses, selectedPaneA: -1, selectedPaneB: -1, assertions: [:]),
                to: output.appendingPathComponent("tabclick-verification.json"))
            log("\(failure.status): \(failure.detail); evidence: \(output.path)")
            exit(failure.status == "BLOCKED" ? 2 : 1)
        }
    }

    private static func seedProjects(model: CommandemModel) throws {
        guard let support = ProcessInfo.processInfo.environment["COMMANDEM_SUPPORT_DIR"] else {
            throw Failure.blocked("The fixture support directory is unavailable.")
        }
        LiveSoak.claimTabClickFixtureProjects()
        let fixtures = URL(fileURLWithPath: support, isDirectory: true)
            .appendingPathComponent("tabclick-fixtures", isDirectory: true)
        var projects: [[String: Any]] = []
        for (name, slug) in [(projectA, "tab-click-a"), (projectB, "tab-click-b")] {
            let directory = fixtures.appendingPathComponent(slug, isDirectory: true)
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
            try "name = \"\(name)\"\n".write(to: directory.appendingPathComponent("commandem.toml"),
                                             atomically: true, encoding: .utf8)
            projects.append(["name": name, "working_dir": directory.path,
                             "bucket": "active", "check_ok": true])
        }
        let data = try JSONSerialization.data(withJSONObject: projects)
        model.commandemPath = "/usr/bin/false"
        model.projects = try JSONDecoder().decode([CommandemProject].self, from: data)
    }

    private static func command(_ value: String, model: CommandemModel) async throws {
        model.pendingWindowCommand = value
        for _ in 0..<80 {
            if model.pendingWindowCommand == nil { await settle(0.3); return }
            await settle(0.025)
        }
        throw Failure.blocked("The window did not consume \(value).")
    }

    /// Reads the receipt `tabClickFixtureCommand("record")` writes and
    /// returns each project's root pane `selected` tab id.
    private static func record(model: CommandemModel, output: URL) async throws -> [String: Int] {
        let path = URL(fileURLWithPath: LiveSnapshot.dir!).appendingPathComponent("tabclick-state.json")
        if FileManager.default.fileExists(atPath: path.path) { try FileManager.default.removeItem(at: path) }
        try await command("tabClickFixture:record", model: model)
        guard FileManager.default.fileExists(atPath: path.path),
              let data = try? Data(contentsOf: path),
              let root = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              let panes = root["panes"] as? [String: [String: Any]] else {
            throw Failure.blocked("The window did not write a fresh tabclick-state.json receipt.")
        }
        var out: [String: Int] = [:]
        for (project, pane) in panes { out[project] = pane["selected"] as? Int ?? -1 }
        return out
    }

    /// A chat-tab pill carries `.draggable(...)` in production (the real
    /// `pillView` always wires `onMove`), so its `.onTapGesture` sits under
    /// the same native drag-tracking the strip's own mounted regression
    /// test (ChatTabClickRoutingTests.mousePress) found needed a queued
    /// mouse-up, not a plain down+up pair -- native tracking can consume the
    /// up event synchronously before SwiftUI's gesture recognizer sees it.
    /// Mirrors that proven helper exactly, against the IDENTICAL production
    /// view type, rather than the simpler press() this file's AutoScrollLiveProbe/
    /// PreviewReturnVerification siblings use for a plain SwiftUI `Button`.
    private static func press(_ frame: NSView, window: NSWindow) throws {
        let point = frame.convert(NSPoint(x: frame.bounds.midX, y: frame.bounds.midY), to: nil)
        let timestamp = ProcessInfo.processInfo.systemUptime
        func event(_ type: NSEvent.EventType) throws -> NSEvent {
            guard let e = NSEvent.mouseEvent(with: type, location: point, modifierFlags: [],
                timestamp: timestamp + (type == .leftMouseUp ? 0.01 : 0),
                windowNumber: window.windowNumber, context: nil, eventNumber: 1,
                clickCount: 1, pressure: type == .leftMouseDown ? 1 : 0)
            else { throw Failure.blocked("Could not construct the real pill mouse events.") }
            return e
        }
        let up = try event(.leftMouseUp)
        // Queued in THIS test process only -- no CGEvent, no desktop input.
        NSApplication.shared.postEvent(up, atStart: true)
        window.sendEvent(try event(.leftMouseDown))
        if let pending = NSApplication.shared.nextEvent(matching: .leftMouseUp,
                until: Date(), inMode: .eventTracking, dequeue: true) {
            window.sendEvent(pending)
        }
        actualMousePresses += 1
    }

    private static func mainWindow() -> NSWindow? {
        NSApp.windows.first { $0.isVisible && !($0 is NSPanel)
            && ($0.contentView?.bounds.width ?? 0) > 500
            && ($0.contentView?.bounds.height ?? 0) > 300 }
    }

    /// Best-effort visual evidence only -- the PASS/FAIL verdict is decided
    /// from `ChatTabStore`'s real persisted state (`record`), never from
    /// pixels. The chat pane's own List/ScrollView-based transcript is a
    /// Core-Animation-hosted surface `cacheDisplay` can under-capture (same
    /// class as the sidebar, see WindowSelfCapture's header), so unlike
    /// PreviewReturnVerification/AutoScrollLiveProbe's strict
    /// `captureViewHierarchy` (right for THEM, since a blank capture there
    /// would hide a real preview-content bug) this never throws on an
    /// incomplete capture.
    private static func capture(_ name: String) {
        LiveSnapshot.capture(name)
    }

    private static func write<T: Encodable>(_ value: T, to path: URL) throws {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        try encoder.encode(value).write(to: path, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: path.path)
    }

    private static func settle(_ seconds: Double) async {
        try? await Task.sleep(nanoseconds: UInt64(seconds * 1_000_000_000))
    }

    private static func log(_ message: String) {
        FileHandle.standardError.write(Data("commandem-tabclick: \(message)\n".utf8))
    }
}

/// A geometry witness attached only to a `ChatTabPill` under the isolated
/// verification gate. It neither owns the pill's action nor handles events
/// (`hitTest` returns nil), so it cannot change production tap routing.
struct ChatTabPillFrameProbe: NSViewRepresentable {
    let paneKey: String
    let id: Int

    final class FrameView: NSView {
        override func hitTest(_ point: NSPoint) -> NSView? { nil }
    }

    func makeNSView(context: Context) -> FrameView {
        let view = FrameView(frame: .zero)
        ChatTabClickLiveProbe.register(view, paneKey: paneKey, id: id)
        return view
    }
    func updateNSView(_ view: FrameView, context: Context) {
        ChatTabClickLiveProbe.register(view, paneKey: paneKey, id: id)
    }
    func sizeThatFits(_ proposal: ProposedViewSize, nsView: FrameView, context: Context) -> CGSize? {
        CGSize(width: proposal.width ?? 16, height: proposal.height ?? 16)
    }
}
