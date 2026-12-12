#if DEBUG
import AppKit
import SwiftUI

// Live-window checks for the main-window WORK PANES (WorkPane): an idle render
// census per pane and real key events (Esc) through the window, the way
// LiveSoak types. Gated by COMMANDEM_LIVE_SNAPSHOT like the rest of the live
// harness; it launches nothing of its own and never touches the owner's app.
@MainActor
enum LiveSnapshotPaneChecks {
    private static func log(_ s: String) {
        let ts = ISO8601DateFormatter().string(from: Date())
        FileHandle.standardError.write("commandem-livesnapshot: \(ts) PANE-CHECK \(s)\n".data(using: .utf8) ?? Data())
    }

    private static func settle(_ s: Double) async {
        try? await Task.sleep(nanoseconds: UInt64(s * 1_000_000_000))
    }

    /// Bounded walk of views + accessibility children.
    private static func walk(_ root: NSView, limit: Int = 6000, _ visit: (NSObject) -> Bool) {
        var pending: [NSObject] = [root]
        var seen = Set<ObjectIdentifier>()
        while !pending.isEmpty, seen.count < limit {
            let node = pending.removeFirst()
            guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
            if visit(node) { return }
            if let ax = node as? any NSAccessibilityProtocol {
                pending += (ax.accessibilityChildren() ?? []).compactMap { $0 as? NSObject }
            }
            pending += (node.accessibilityAttributeValue(.children) as? [NSObject]) ?? []
            if let view = node as? NSView { pending += view.subviews }
        }
    }

    private static func identifier(_ node: NSObject) -> String {
        let selector = NSSelectorFromString("accessibilityIdentifier")
        guard node.responds(to: selector) else { return "" }
        return (node.perform(selector)?.takeUnretainedValue() as? String) ?? ""
    }

    static func paneIsUp(_ window: NSWindow) -> Bool {
        guard let root = window.contentView else { return false }
        var found = false
        walk(root) { node in
            if identifier(node) == "workpane.close" { found = true; return true }
            return false
        }
        return found
    }

    private static func textField(in window: NSWindow, placeholder: String) -> NSTextField? {
        guard let root = window.contentView else { return nil }
        var result: NSTextField?
        walk(root) { node in
            if let f = node as? NSTextField, f.placeholderString == placeholder { result = f; return true }
            return false
        }
        return result
    }

    private static func key(_ window: NSWindow, chars: String, code: UInt16) {
        let t = ProcessInfo.processInfo.systemUptime
        for (type, dt) in [(NSEvent.EventType.keyDown, 0.0), (.keyUp, 0.01)] {
            if let e = NSEvent.keyEvent(with: type, location: .zero, modifierFlags: [], timestamp: t + dt,
                                        windowNumber: window.windowNumber, context: nil,
                                        characters: chars, charactersIgnoringModifiers: chars,
                                        isARepeat: false, keyCode: code) {
                window.sendEvent(e)
            }
        }
    }

    private static func load() -> String {
        var l = [Double](repeating: 0, count: 3)
        getloadavg(&l, 3)
        return "load1 \(String(format: "%.1f", l[0])) on \(ProcessInfo.processInfo.activeProcessorCount) cores"
    }

    /// Idle census: pane open, nothing changing, lifetime eval counters
    /// before/after a window.
    static func idleCensus(model: CommandemModel, pane: WorkPane, view: String, seconds: Double = 12) async {
        // Monitor: worst case is the All scope (every signal in the document).
        let defaults = TestPrefsOverride.defaults
        let previousScope = defaults.object(forKey: "commandem.monitor.scope")
        if pane == .monitor { defaults.set("all", forKey: "commandem.monitor.scope") }
        defer {
            if pane == .monitor {
                if let previousScope { defaults.set(previousScope, forKey: "commandem.monitor.scope") }
                else { defaults.removeObject(forKey: "commandem.monitor.scope") }
            }
        }
        model.queueWindowCommand(pane.command, because: "snapshot-pane-probe")
        await settle(3)
        let v0 = RenderWatch.evaluationCount(for: view)
        let c0 = RenderWatch.evaluationCount(for: "SuperPaneChrome")
        let w0 = RenderWatch.evaluationCount(for: "CommandemWindow")
        await settle(seconds)
        let v = RenderWatch.evaluationCount(for: view) - v0
        let c = RenderWatch.evaluationCount(for: "SuperPaneChrome") - c0
        let w = RenderWatch.evaluationCount(for: "CommandemWindow") - w0
        log("idle \(pane.rawValue): \(view) \(v) evals in \(Int(seconds))s = \(String(format: "%.2f", Double(v) / seconds))/s; SuperPaneChrome \(String(format: "%.2f", Double(c) / seconds))/s; CommandemWindow \(String(format: "%.2f", Double(w) / seconds))/s; \(load())")
        model.pendingWindowCommand = WorkPane.closeCommand
        await settle(0.8)
    }

    /// What `.onChange(of: model.monitorSnapshot)` pays per stream push: an
    /// Equatable compare of two fully-equal, separately allocated snapshots.
    static func snapshotEqualityCost(model: CommandemModel) async {
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, ["observe", "--json"])
        guard let data = r.output.data(using: .utf8),
              let a = decodeJSON(CommandemMonitor.Snapshot.self, from: data, context: "pane-check"),
              let b = decodeJSON(CommandemMonitor.Snapshot.self, from: data, context: "pane-check") else {
            log("snapshot equality: observe decode FAILED (\(data0(r.output)) bytes)")
            return
        }
        var equal = false
        let t0 = ProcessInfo.processInfo.systemUptime
        for _ in 0..<20 { equal = (a == b) }
        let ms = (ProcessInfo.processInfo.systemUptime - t0) / 20 * 1000
        log("snapshot equality: \(a.signals.count) signals, \(data.count) bytes, == is \(equal), \(String(format: "%.2f", ms)) ms per compare")
    }
    private static func data0(_ s: String) -> Int { s.utf8.count }

    /// Esc through the real key path.
    static func escapeChecks(model: CommandemModel, window: NSWindow) async {
        // The pane's Esc reads NSApp.keyWindow (a user's Esc always arrives at the
        // key window); an inactive harness app has none, so make ours key.
        window.requestFocus(.makeKey, because: "snapshot-pane-probe")
        // 1. Filter text: first Esc clears it and keeps the pane, second closes.
        model.pendingWindowCommand = WorkPane.monitor.command
        await settle(3)
        if let field = textField(in: window, placeholder: "Filter signals") {
            window.makeFirstResponder(field)
            key(window, chars: "z", code: 6); key(window, chars: "z", code: 6)
            await settle(0.4)
            log("esc: typed, field=\"\(field.stringValue)\" paneUp=\(paneIsUp(window))")
            key(window, chars: "\u{1B}", code: 53)
            await settle(0.6)
            log("esc#1 with filter text: field=\"\(field.stringValue)\" paneUp=\(paneIsUp(window)) (expect empty, true)")
            key(window, chars: "\u{1B}", code: 53)
            await settle(0.6)
            log("esc#2 (field focused, empty): paneUp=\(paneIsUp(window)) (expect true: the field resigns first)")
            key(window, chars: "\u{1B}", code: 53)
            await settle(0.8)
            log("esc#3: paneUp=\(paneIsUp(window)) (expect false)")
        } else {
            log("esc: filter field NOT FOUND")
        }
        // 2. Esc under a nested sheet closes the SHEET, not the pane.
        model.pendingWindowCommand = WorkPane.monitor.command
        await settle(2.5)
        model.pendingWindowCommand = "shortcuts"
        await settle(1.5)
        let sheet = window.attachedSheet
        sheet?.requestFocus(.makeKey, because: "snapshot-pane-probe")
        let sheetIsSeparate = sheet != nil
        log("esc nested: sheet window present=\(sheetIsSeparate) paneUp=\(paneIsUp(window))")
        if let sheet, sheetIsSeparate {
            key(sheet, chars: "\u{1B}", code: 53)
            await settle(1.0)
            window.requestFocus(.makeKey, because: "snapshot-pane-probe")
            log("esc nested after Esc: paneUp=\(paneIsUp(window)) (expect true) mainHasSheet=\(window.attachedSheet != nil) (expect false)")
        }
        model.pendingWindowCommand = WorkPane.closeCommand
        await settle(0.8)
    }
}
#endif
