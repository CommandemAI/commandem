import AppKit
import CoreGraphics
import SwiftUI

/// Real-HID-layer input shared by the chat-tab drag/cycle live probes.
/// Posts directly to `.cghidEventTap` (Quartz Event Services) rather than
/// `NSApp.sendEvent`/`postEvent`: docs/design-pane-tab-transfer.md's
/// Mission 760 follow-up measured that an in-process `sendEvent` drag
/// produces ZERO effect on a real `NSDraggingSession`, because AppKit's
/// drag tracking loop polls actual hardware mouse-button state that a
/// posted event never touches -- while a `CGEvent` posted at the HID tap is
/// indistinguishable from real hardware to that same polling loop. This
/// needed NO Accessibility grant on the machine that proved it
/// (`AXIsProcessTrusted()` stayed false); only automation-style Apple
/// Events need that permission, not raw mouse/keyboard `CGEventPost`.
///
/// SAFETY: a posted mouse event moves the REAL system cursor and can click
/// whatever is actually under it, so every caller targets the isolated
/// fixture window (brought key + frontmost first) and keeps a burst short.
/// This is explicitly NOT for driving the installed, actively-used
/// `/Applications/Commandem.app` -- see ChatTabDragLiveProbe's header.
enum HIDInput {
    private static func post(_ type: CGEventType, at point: CGPoint, button: CGMouseButton = .left) {
        guard let event = CGEvent(mouseEventSource: nil, mouseType: type,
                                   mouseCursorPosition: point, mouseButton: button) else { return }
        event.post(tap: .cghidEventTap)
    }

    /// A window-local AppKit point (as returned by `NSView.convert(_:to:nil)`,
    /// origin bottom-left of the window) to a global CG screen point (origin
    /// top-left of the screen that hosts `window`) -- the coordinate space
    /// `CGEventPost` requires. Single-display assumption: acceptable for this
    /// throwaway verification instance, not shipped product code.
    static func screenPoint(_ windowPoint: NSPoint, in window: NSWindow) -> CGPoint {
        let appKitScreen = window.convertPoint(toScreen: windowPoint)
        let screenFrame = (window.screen ?? NSScreen.main)?.frame ?? .zero
        return CGPoint(x: appKitScreen.x, y: screenFrame.maxY - appKitScreen.y)
    }

    /// Updates the WindowServer's notion of cursor position WITHOUT a
    /// button transition. Load-bearing: a `leftMouseDown` posted cold (no
    /// preceding `mouseMoved`) was observed to have ZERO effect on this
    /// app's real window -- the click never registered, not even as a
    /// misplaced hit -- while the identical point preceded by a `mouseMoved`
    /// registers correctly. Every `click`/`drag`/`selfDrag` below moves to
    /// the start point first for exactly this reason.
    static func moveTo(_ point: CGPoint) {
        post(.mouseMoved, at: point)
    }

    /// A plain click: moveTo (hit-test registration), mouseDown, mouseUp.
    static func click(_ point: CGPoint) async {
        moveTo(point)
        try? await Task.sleep(nanoseconds: 60_000_000)
        post(.leftMouseDown, at: point)
        try? await Task.sleep(nanoseconds: 50_000_000)
        post(.leftMouseUp, at: point)
        try? await Task.sleep(nanoseconds: 80_000_000)
    }

    /// moveTo, mouseDown at `from`, N interpolated mouseDragged steps to
    /// `to`, mouseUp at `to` -- the sequence Mission 760's follow-up proved
    /// reorders a live chat-tab strip (and the roadmap board) exactly as
    /// the drop target predicts.
    static func drag(from: CGPoint, to: CGPoint, steps: Int = 24) async {
        moveTo(from)
        try? await Task.sleep(nanoseconds: 60_000_000)
        post(.leftMouseDown, at: from)
        try? await Task.sleep(nanoseconds: 70_000_000)
        if steps > 0 {
            for i in 1...steps {
                let t = Double(i) / Double(steps)
                let p = CGPoint(x: from.x + (to.x - from.x) * t, y: from.y + (to.y - from.y) * t)
                post(.leftMouseDragged, at: p)
                try? await Task.sleep(nanoseconds: 12_000_000)
            }
        }
        post(.leftMouseUp, at: to)
        try? await Task.sleep(nanoseconds: 100_000_000)
    }

    /// One continuous pickup that jogs away from `point` and releases back
    /// over it -- a genuine drag start (unlike a plain click, so it cannot
    /// be dismissed as "never picked up"), landing on its OWN origin. Drives
    /// the self-drop-refusal control.
    static func selfDrag(at point: CGPoint, jog: CGFloat = 26, steps: Int = 8) async {
        moveTo(point)
        try? await Task.sleep(nanoseconds: 60_000_000)
        post(.leftMouseDown, at: point)
        try? await Task.sleep(nanoseconds: 70_000_000)
        for i in 1...steps {
            let t = CGFloat(i) / CGFloat(steps)
            post(.leftMouseDragged, at: CGPoint(x: point.x + jog * t, y: point.y))
            try? await Task.sleep(nanoseconds: 12_000_000)
        }
        try? await Task.sleep(nanoseconds: 60_000_000)
        for i in 1...steps {
            let t = CGFloat(i) / CGFloat(steps)
            post(.leftMouseDragged, at: CGPoint(x: point.x + jog - jog * t, y: point.y))
            try? await Task.sleep(nanoseconds: 12_000_000)
        }
        post(.leftMouseUp, at: point)
        try? await Task.sleep(nanoseconds: 100_000_000)
    }

    /// A real keyDown/keyUp delivered through `NSApp.sendEvent`, matching
    /// commit 56303e0d's own root-cause methodology ("Drove a real NSEvent
    /// through NSApp.sendEvent against the actual composer NSTextView type
    /// and recorded which selector AppKit invoked"). Unlike a drag, AppKit's
    /// menu key-equivalent matching and a text view's standard key-binding
    /// table both resolve from ordinary event dispatch, not a hardware
    /// button-state poll, so this does not need `.cghidEventTap`.
    static func keyPress(keyCode: UInt16, characters: String, modifiers: NSEvent.ModifierFlags,
                          in window: NSWindow) {
        let timestamp = ProcessInfo.processInfo.systemUptime
        func event(_ type: NSEvent.EventType) -> NSEvent? {
            NSEvent.keyEvent(with: type, location: .zero, modifierFlags: modifiers,
                              timestamp: timestamp, windowNumber: window.windowNumber,
                              context: nil, characters: characters, charactersIgnoringModifiers: characters,
                              isARepeat: false, keyCode: keyCode)
        }
        if let down = event(.keyDown) { NSApp.sendEvent(down) }
        if let up = event(.keyUp) { NSApp.sendEvent(up) }
    }
}

/// Real-window, real-HID-input verification of the chat-tab drag surface:
/// same-pane reorder, the self-drop refusal (e85ea6e44), a cross-pane move
/// (docs/design-pane-tab-transfer.md's disclosed "a live cross-pane drag was
/// not separately re-driven... time-boxed" gap), and the first tab's
/// close/move behavior. Mirrors ChatTabClickLiveProbe's isolated-instance
/// doctrine exactly (own support dir, defaults domain, bundle id -- never
/// the already-running `/Applications/Commandem.app`) and reuses its pill
/// geometry witness (`ChatTabClickLiveProbe.register`/`frame`) rather than a
/// second collection point.
///
/// Verdict comes from real `ChatTabStore` state (read back through the
/// production `ChatTabStore.resolvedNamespace` for the cross-pane identity
/// check), never from pixels; screenshots are supplementary evidence only.
@MainActor
enum ChatTabDragLiveProbe {
    nonisolated static let enabled: Bool = {
        let env = ProcessInfo.processInfo.environment
        return LiveSnapshot.enabled && LiveSoak.enabled
            && env["COMMANDEM_TABDRAG_ONLY"] == "1"
            && !(env["COMMANDEM_SUPPORT_DIR"] ?? "").isEmpty
    }()

    static let dragProject = "Tab Drag Project"
    static let closeSoleProject = "Tab Close Sole"
    static let closeSiblingProject = "Tab Close Sibling"

    private enum Failure: Error {
        case blocked(String)
        case failed(String)
        var detail: String {
            switch self {
            case .blocked(let m), .failed(let m): return m
            }
        }
        var status: String {
            switch self {
            case .blocked: return "BLOCKED"
            case .failed: return "FAIL"
            }
        }
    }

    private struct Verdict: Codable {
        let schema = "commandem.tabdrag-verification/1"
        var status: String
        var detail: String
        var assertions: [String: Bool]
        var raw: [String: String]
        let interaction = "CGEventPost(tap: .cghidEventTap) mouseDown/mouseDragged/mouseUp -- genuine HID-layer input (see HIDInput's header)."
        let limitations = [
            "Runs an isolated throwaway app process (own support dir, defaults domain, bundle id); never the already-running, actively-used /Applications/Commandem.app.",
            "No live provider process (LiveSoak suppresses chat spawn); exercises ChatTabStrip/ChatTabStore/ChatRegistry topology end to end, not a real conversation.",
            "Moves the REAL system mouse cursor for the duration of each drag burst.",
        ]
    }

    private struct DragSnapshot {
        let primaryIDs: [Int]
        let primarySelected: Int
        let primaryNamespaces: [String: String]
        let secondaryIDs: [Int]
        let secondaryNamespaces: [String: String]
        let closeSoleIDs: [Int]
        let closeSoleTab: String
        let closeSiblingIDs: [Int]
        let closeSiblingTab: String
        let debugSelection: String
        let debugProjects: [String]
    }

    static func run(model: CommandemModel) async {
        guard enabled, let directory = LiveSnapshot.dir else { return }
        let output = URL(fileURLWithPath: directory, isDirectory: true)
        var assertions: [String: Bool] = [:]
        var raw: [String: String] = [:]
        do {
            try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true)
            try seedProjects(model: model)
            await settle(1)
            guard let window = mainWindow() else { throw Failure.blocked("No fixture document window.") }
            for extra in NSApp.windows where extra !== window && isMainShaped(extra) { extra.close() }
            window.requestFocus(.makeKeyAndOrderFront, because: "tab-drag-probe")
            NSApp.requestActivation(because: "tab-drag-probe")
            await settle(0.5)
            log("DEBUG windows=\(NSApp.windows.map { "\(type(of: $0))#\($0.windowNumber) visible=\($0.isVisible) main=\(isMainShaped($0)) frame=\($0.frame)" })")
            log("DEBUG target window frame=\(window.frame) screen=\(String(describing: window.screen?.frame)) isKey=\(window.isKeyWindow) isMain=\(window.isMainWindow)")

            try await command("tabDragFixture:setup", model: model)
            await settle(1.0)
            capture("tabdrag-01-setup")

            let primaryKey = ChatRegistry.storageKey(for: dragProject, secondary: false)
            let secondaryKey = ChatRegistry.storageKey(for: dragProject, secondary: true)

            let initial = try await recordDrag(model: model)
            raw["00-initial"] = describe(initial)
            log("DEBUG selection=\(initial.debugSelection) projects=\(initial.debugProjects)")
            if let v = try? pillPoint(paneKey: primaryKey, id: 2, window: window) {
                log("DEBUG primary id=2 screen point=\(v)")
                log("DEBUG CGEventSource.buttonState(.left) before=\(CGEventSource.buttonState(.combinedSessionState, button: .left))")
                log("DEBUG NSEvent.mouseLocation before moveTo=\(NSEvent.mouseLocation)")
                HIDInput.moveTo(v)
                try? await Task.sleep(nanoseconds: 150_000_000)
                log("DEBUG NSEvent.mouseLocation after moveTo=\(NSEvent.mouseLocation) (AppKit screen coords, target was cg=\(v))")
                if let probe = CGEvent(source: nil) {
                    log("DEBUG CGEvent(source: nil).location=\(probe.location)")
                }
            } else {
                log("DEBUG primary id=2 pill point lookup threw")
            }
            guard initial.primaryIDs == [0, 1, 2] else {
                throw Failure.blocked("Fixture setup did not produce primary ids [0,1,2] (got \(initial.primaryIDs)).")
            }
            guard initial.secondaryIDs == [0] else {
                throw Failure.blocked("Fixture setup did not produce a fresh companion pane (secondary ids \(initial.secondaryIDs)).")
            }

            // Preflight, logged before the FIRST HID burst (owner correction,
            // 2026-10-15: this Mac has no Accessibility category under
            // Privacy & Security at all, and HIDInput's own header already
            // records that a `.cghidEventTap` post needs no such grant --
            // AXIsProcessTrusted() stayed false on the machine that proved
            // it). CGPreflightPostEventAccess() checks event-posting access
            // specifically (Input Monitoring, a DIFFERENT TCC bucket than
            // Accessibility), which is the one permission a `CGEventPost`
            // drag could in principle still be denied under on some other
            // machine's posture. Logging it here -- and failing LOUDLY,
            // naming the denial, rather than letting every subsequent
            // assertion read as "the drag mechanism is broken" -- is the
            // whole point: a denied preflight and a real drag-logic bug must
            // never be indistinguishable from this harness's own output.
            let eventAccess = CGPreflightPostEventAccess()
            raw["00a-preflight"] = "CGPreflightPostEventAccess()=\(eventAccess)"
            log("CGPreflightPostEventAccess()=\(eventAccess)")
            guard eventAccess else {
                throw Failure.blocked("CGPreflightPostEventAccess() returned false: event posting is "
                    + "denied on this machine's current permission posture. This is a PERMISSION "
                    + "denial, not a drag-mechanism bug -- every assertion below would otherwise read "
                    + "as a failed drag. No Accessibility grant is expected or required for this "
                    + "harness (see HIDInput's header); if this fires, check Input Monitoring under "
                    + "System Settings > Privacy & Security instead.")
            }

            // ---- 1: same-pane reorder (drag tab 2 before tab 1) ----
            log("moving the mouse now for ~2s (same-pane reorder: drag tab 2 onto tab 1)")
            try await dragPill(paneKey: primaryKey, id: 2, ontoPaneKey: primaryKey, id: 1, window: window)
            await settle(0.6)
            capture("tabdrag-02-reorder")
            let afterReorder = try await recordDrag(model: model)
            raw["01-after-reorder"] = describe(afterReorder)
            assertions["same_pane_reorder_changed_order"] =
                afterReorder.primaryIDs == [0, 2, 1] && afterReorder.primaryIDs != initial.primaryIDs

            // ---- 2: self-drop refusal (drag tab 2 onto itself) ----
            log("moving the mouse now for ~2s (self-drop control: drag tab 2 onto itself)")
            try await selfDragPill(paneKey: primaryKey, id: 2, window: window)
            await settle(0.6)
            capture("tabdrag-03-selfdrop")
            let afterSelfDrop = try await recordDrag(model: model)
            raw["02-after-selfdrop"] = describe(afterSelfDrop)
            // Meaningful only because the step above proved this exact
            // mechanism CAN produce a detectable order change -- a no-op
            // result here is a real discriminator, not a harness blind spot.
            assertions["self_drop_refused"] = afterSelfDrop.primaryIDs == afterReorder.primaryIDs

            // ---- 3: cross-pane move of the FIRST tab (also covers "first tab can be moved") ----
            log("moving the mouse now for ~2s (cross-pane drag: move the FIRST tab to the companion pane)")
            try await dragPill(paneKey: primaryKey, id: 0, ontoPaneKey: secondaryKey, id: 0, window: window)
            await settle(0.8)
            capture("tabdrag-04-crosspane")
            let afterCross = try await recordDrag(model: model)
            raw["03-after-crosspane"] = describe(afterCross)
            assertions["cross_pane_tab_left_source"] =
                !afterCross.primaryIDs.contains(0) && afterCross.primaryIDs.count == afterSelfDrop.primaryIDs.count - 1
            let arrived = Set(afterCross.secondaryIDs).subtracting(Set(afterSelfDrop.secondaryIDs))
            assertions["cross_pane_tab_arrived_at_dest"] = arrived.count == 1
            if let newID = arrived.first {
                let destNS = afterCross.secondaryNamespaces["\(newID)"]
                let originNS = initial.primaryNamespaces["0"]
                assertions["cross_pane_same_session_namespace"] = destNS != nil && destNS == originNS
                raw["04-moved-id"] = "local id \(newID) in secondary resolves to namespace "
                    + "\(destNS ?? "nil") (origin tab-0 namespace was \(originNS ?? "nil"))"
            } else {
                assertions["cross_pane_same_session_namespace"] = false
            }

            // ---- 4a: first tab close, SOLE tab (positive) ----
            try await command("tabDragFixture:setupCloseSole", model: model)
            await settle(0.8)
            let soleKey = ChatRegistry.storageKey(for: closeSoleProject, secondary: false)
            capture("tabdrag-05-close-sole-before")
            log("delivering a real in-process click (no cursor movement, like check 1) for: close the sole first tab")
            try await clickCloseArea(paneKey: soleKey, id: 0, window: window)
            await settle(0.6)
            capture("tabdrag-06-close-sole-after")
            let afterCloseSole = try await recordDrag(model: model)
            raw["05-after-close-sole"] = describe(afterCloseSole)
            assertions["sole_first_tab_close_switches_away_from_chat"] = afterCloseSole.closeSoleTab == "Roadmap"
            assertions["sole_first_tab_close_preserves_the_tab"] = afterCloseSole.closeSoleIDs == [0]

            // ---- 4b: first tab close, SIBLING present (ordinary close) ----
            try await command("tabDragFixture:setupCloseSibling", model: model)
            await settle(0.8)
            let sibKey = ChatRegistry.storageKey(for: closeSiblingProject, secondary: false)
            capture("tabdrag-07-close-sibling-before")
            // Diagnostic control (2026-10-14): a PLAIN center click selecting
            // tab 1 (the same mechanism check 1 already proved works) run
            // in THIS fixture/window, to isolate whether click delivery
            // generally still works here vs. the close icon specifically.
            if let view = ChatTabClickLiveProbe.frame(paneKey: sibKey, id: 1), view.window === window {
                let beforeSel = try await recordSelectedSibling(model: model)
                let centerWindowPoint = view.convert(NSPoint(x: view.bounds.midX, y: view.bounds.midY), to: nil)
                log("DEBUG control: clicking pill id=1 CENTER (window point \(centerWindowPoint)) to select it; selected before=\(beforeSel)")
                try await clickWindowPoint(centerWindowPoint, window: window)
                await settle(0.4)
                let afterSel = try await recordSelectedSibling(model: model)
                log("DEBUG control result: selected after=\(afterSel) (expect 1 if plain click delivery still works here)")
            } else {
                log("DEBUG control: no frame for sibling pill id=1, skipping center-click control")
            }
            log("delivering a real in-process click (no cursor movement, like check 1) for: ordinary close, first tab with a sibling present")
            try await clickCloseArea(paneKey: sibKey, id: 0, window: window)
            await settle(0.6)
            capture("tabdrag-08-close-sibling-after")
            let afterCloseSibling = try await recordDrag(model: model)
            raw["06-after-close-sibling"] = describe(afterCloseSibling)
            assertions["sibling_present_first_tab_closes_normally"] =
                afterCloseSibling.closeSiblingIDs == [1] && afterCloseSibling.closeSiblingTab == "Chat"

            let overall = !assertions.isEmpty && assertions.values.allSatisfy { $0 }
            try write(Verdict(status: overall ? "PASS" : "FAIL",
                detail: overall ? "All chat-tab drag/close checks passed against the real, assembled, isolated window."
                    : "One or more chat-tab drag/close checks failed; see assertions and raw.",
                assertions: assertions, raw: raw),
                to: output.appendingPathComponent("tabdrag-verification.json"))
            log("\(overall ? "PASS" : "FAIL"); evidence: \(output.path)")
            exit(overall ? 0 : 1)
        } catch {
            let failure = error as? Failure ?? .blocked("Harness error: \(error.localizedDescription)")
            try? write(Verdict(status: failure.status, detail: failure.detail, assertions: assertions, raw: raw),
                to: output.appendingPathComponent("tabdrag-verification.json"))
            log("\(failure.status): \(failure.detail); evidence: \(output.path)")
            exit(failure.status == "BLOCKED" ? 2 : 1)
        }
    }

    // MARK: - Fixture plumbing

    private static func seedProjects(model: CommandemModel) throws {
        guard let support = ProcessInfo.processInfo.environment["COMMANDEM_SUPPORT_DIR"] else {
            throw Failure.blocked("The fixture support directory is unavailable.")
        }
        LiveSoak.claimTabDragFixtureProjects()
        let fixtures = URL(fileURLWithPath: support, isDirectory: true)
            .appendingPathComponent("tabdrag-fixtures", isDirectory: true)
        var projects: [[String: Any]] = []
        for (name, slug) in [(dragProject, "tab-drag"), (closeSoleProject, "tab-close-sole"),
                              (closeSiblingProject, "tab-close-sibling")] {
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
        model.queueWindowCommand(value, because: "tab-drag-probe")
        for _ in 0..<80 {
            if model.pendingWindowCommand == nil { await settle(0.3); return }
            await settle(0.025)
        }
        throw Failure.blocked("The window did not consume \(value).")
    }

    private static func recordDrag(model: CommandemModel) async throws -> DragSnapshot {
        let path = URL(fileURLWithPath: LiveSnapshot.dir!).appendingPathComponent("tabdrag-state.json")
        if FileManager.default.fileExists(atPath: path.path) { try? FileManager.default.removeItem(at: path) }
        try await command("tabDragFixture:record", model: model)
        guard FileManager.default.fileExists(atPath: path.path),
              let data = try? Data(contentsOf: path),
              let root = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            throw Failure.blocked("The window did not write a fresh tabdrag-state.json receipt.")
        }
        func pane(_ key: String) -> [String: Any] { (root[key] as? [String: Any]) ?? [:] }
        func ids(_ key: String) -> [Int] { (pane(key)["ids"] as? [Int]) ?? [] }
        func selected(_ key: String) -> Int { pane(key)["selected"] as? Int ?? -1 }
        func namespaces(_ key: String) -> [String: String] { (pane(key)["namespaces"] as? [String: String]) ?? [:] }
        return DragSnapshot(
            primaryIDs: ids("dragPrimary"), primarySelected: selected("dragPrimary"),
            primaryNamespaces: namespaces("dragPrimary"),
            secondaryIDs: ids("dragSecondary"), secondaryNamespaces: namespaces("dragSecondary"),
            closeSoleIDs: (root["closeSoleIds"] as? [Int]) ?? [],
            closeSoleTab: (root["closeSoleTab"] as? String) ?? "",
            closeSiblingIDs: (root["closeSiblingIds"] as? [Int]) ?? [],
            closeSiblingTab: (root["closeSiblingTab"] as? String) ?? "",
            debugSelection: (root["selection"] as? String) ?? "",
            debugProjects: (root["projects"] as? [String]) ?? [])
    }

    /// Minimal helper for the center-click control: re-issues "record" and
    /// reads back just the sibling pane's current selection.
    private static func recordSelectedSibling(model: CommandemModel) async throws -> Int {
        let path = URL(fileURLWithPath: LiveSnapshot.dir!).appendingPathComponent("tabdrag-state.json")
        if FileManager.default.fileExists(atPath: path.path) { try? FileManager.default.removeItem(at: path) }
        try await command("tabDragFixture:record", model: model)
        guard let data = try? Data(contentsOf: path),
              let root = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            throw Failure.blocked("The window did not write a fresh tabdrag-state.json receipt.")
        }
        return (root["closeSiblingSelected"] as? Int) ?? -1
    }

    private static func describe(_ s: DragSnapshot) -> String {
        "primary=\(s.primaryIDs) sel=\(s.primarySelected) secondary=\(s.secondaryIDs)"
    }

    // MARK: - Input

    private static func pillPoint(paneKey: String, id: Int, window: NSWindow) throws -> CGPoint {
        guard let view = ChatTabClickLiveProbe.frame(paneKey: paneKey, id: id),
              view.window === window, view.bounds.width > 1, view.bounds.height > 1 else {
            throw Failure.blocked("No usable rendered frame for pane=\(paneKey) id=\(id) "
                + "(known keys: \(ChatTabClickLiveProbe.knownFrameKeys)).")
        }
        let windowPoint = view.convert(NSPoint(x: view.bounds.midX, y: view.bounds.midY), to: nil)
        return HIDInput.screenPoint(windowPoint, in: window)
    }

    /// The trailing edge of a pill -- where its close "x" renders when
    /// present (closable tab), else still inside the pill's own tap target.
    /// WINDOW-local point (not screen): the close click below is delivered
    /// via `window.sendEvent`, like `ChatTabClickLiveProbe.press()`, not
    /// `CGEventPost` -- see `clickCloseArea`'s header for why.
    private static func closeAreaWindowPoint(paneKey: String, id: Int, window: NSWindow) throws -> NSPoint {
        guard let view = ChatTabClickLiveProbe.frame(paneKey: paneKey, id: id),
              view.window === window, view.bounds.width > 1, view.bounds.height > 1 else {
            throw Failure.blocked("No usable rendered frame for pane=\(paneKey) id=\(id).")
        }
        // Tuned originally against the SwiftUI capsule's padding (its close
        // icon sat inboard of a trailing `.padding(.horizontal, Space.sm)`;
        // maxX-8 landed in that dead zone, maxX-18 did not). The AppKit drag
        // port (docs/design-tab-strip-appkit-drag.md) replaced that capsule
        // with `ChatTabChipView`, whose own close `NSButton` is pinned
        // `trailingAnchor - 6`, width 16 -- i.e. it spans [maxX-22, maxX-6].
        // maxX-18 falls inside that range by source-level inspection, so the
        // offset is UNCHANGED here rather than re-guessed; the design doc's
        // "what remains unverified" section still names this as something
        // only a real run against the live window can confirm outright.
        return view.convert(NSPoint(x: view.bounds.maxX - 18, y: view.bounds.midY), to: nil)
    }

    private static func dragPill(paneKey: String, id: Int, ontoPaneKey destPaneKey: String, id destID: Int,
                                  window: NSWindow) async throws {
        let from = try pillPoint(paneKey: paneKey, id: id, window: window)
        let to = try pillPoint(paneKey: destPaneKey, id: destID, window: window)
        await HIDInput.drag(from: from, to: to)
    }

    private static func selfDragPill(paneKey: String, id: Int, window: NSWindow) async throws {
        let point = try pillPoint(paneKey: paneKey, id: id, window: window)
        await HIDInput.selfDrag(at: point)
    }

    /// A plain click needs no HID-tap injection the way a real drag does
    /// (docs/design-pane-tab-transfer.md / HIDInput's header): AppKit's own
    /// `NSApplication.sendEvent`/`postEvent`, queued exactly like
    /// `ChatTabClickLiveProbe.press()` (a queued mouse-up beats native
    /// tracking consuming it synchronously), delivers a real click without
    /// `.cghidEventTap` at all -- so it needs no grant of any kind, not even
    /// the one HIDInput's own header already shows a `CGEventPost` drag does
    /// NOT require either (`AXIsProcessTrusted()` stayed false on the
    /// machine that proved it; the owner's current Mac has no Accessibility
    /// category under Privacy & Security at all). Proven by check 1
    /// (ChatTabClickLiveProbe) already passing with this exact technique.
    /// The exact queued-mouse-up click technique `ChatTabClickLiveProbe.press()`
    /// already proved routes correctly -- originally through a `.draggable`-
    /// wrapped SwiftUI pill's `.onTapGesture`, and since the AppKit drag port
    /// (docs/design-tab-strip-appkit-drag.md) through `ChatTabChipView.mouseDown`
    /// directly -- applied to an arbitrary WINDOW-local point so it can be
    /// reused for the close icon and, as a control, a plain chip center.
    private static func clickWindowPoint(_ point: NSPoint, window: NSWindow) async throws {
        let timestamp = ProcessInfo.processInfo.systemUptime
        func event(_ type: NSEvent.EventType) throws -> NSEvent {
            guard let e = NSEvent.mouseEvent(with: type, location: point, modifierFlags: [],
                timestamp: timestamp + (type == .leftMouseUp ? 0.01 : 0),
                windowNumber: window.windowNumber, context: nil, eventNumber: 1,
                clickCount: 1, pressure: type == .leftMouseDown ? 1 : 0)
            else { throw Failure.blocked("Could not construct mouse events for \(point).") }
            return e
        }
        let up = try event(.leftMouseUp)
        NSApplication.shared.postEvent(up, atStart: true)
        window.sendEvent(try event(.leftMouseDown))
        if let pending = NSApplication.shared.nextEvent(matching: .leftMouseUp,
            until: Date(), inMode: .eventTracking, dequeue: true) {
            window.sendEvent(pending)
        }
        try? await Task.sleep(nanoseconds: 100_000_000)
    }

    private static func clickCloseArea(paneKey: String, id: Int, window: NSWindow) async throws {
        if let v = ChatTabClickLiveProbe.frame(paneKey: paneKey, id: id) {
            log("DEBUG close pill bounds=\(v.bounds) for pane=\(paneKey)")
        }
        let point = try closeAreaWindowPoint(paneKey: paneKey, id: id, window: window)
        try await clickWindowPoint(point, window: window)
    }

    // MARK: - Harness plumbing (mirrors ChatTabClickLiveProbe)

    private static func mainWindow() -> NSWindow? {
        NSApp.windows.first(where: isMainShaped)
    }

    private static func isMainShaped(_ window: NSWindow) -> Bool {
        window.isVisible && !(window is NSPanel)
            && (window.contentView?.bounds.width ?? 0) > 500
            && (window.contentView?.bounds.height ?? 0) > 300
    }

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
        FileHandle.standardError.write(Data("commandem-tabdrag: \(message)\n".utf8))
    }
}
