import AppKit
import SwiftUI

/// Menu and local key routing share one current-window action. A mounted
/// endpoint calls the pane's existing tab-close request, including its alert.
@MainActor
enum CloseTabShortcut {
    static func isCommandW(_ event: NSEvent) -> Bool {
        event.modifierFlags.intersection(.deviceIndependentFlagsMask) == .command
            && event.charactersIgnoringModifiers?.lowercased() == "w"
    }

    static func performCurrent() {
        guard let window = NSApp.keyWindow, window.attachedSheet == nil else { return }
        if !perform(in: window) { window.performClose(nil) }
    }

    static func undoCurrent() {
        guard let window = NSApp.keyWindow else { return }
        _ = undo(in: window)
    }
    @discardableResult
    static func undo(in window: NSWindow) -> Bool {
        guard window.attachedSheet == nil, let content = window.contentView,
              MainWindowRegistry.shared.liveWindows().contains(where: { $0 === window }),
              let marker = FindShortcutController.shared.activePaneMarker(in: window),
              let pane = FindShortcutController.Pane(markerID: marker.paneID),
              case .project(let project, let secondary) = pane else { return false }
        let paneKey = ChatRegistry.storageKey(for: project, secondary: secondary)
        let frame = marker.convert(marker.bounds, to: nil)
        let targets = CloseTabTargetNSView.all(in: content).filter {
            $0.paneKey == paneKey && $0.convert($0.bounds, to: nil).intersects(frame)
        }
        guard targets.count == 1 else { return false }
        targets[0].undoCloseTab?(); return true
    }

    /// False means this is a different window or a modal sheet; the monitor
    /// leaves its event to the normal handler. Callers resolve the key window
    /// before dispatch; tests supply an admitted off-screen window directly.
    @discardableResult
    static func perform(in window: NSWindow) -> Bool {
        guard window.attachedSheet == nil,
              window.sheetParent == nil,
              MainWindowRegistry.shared.liveWindows().contains(where: { $0 === window }),
              let content = window.contentView else { return false }
        if let marker = FindShortcutController.shared.activePaneMarker(in: window),
           let pane = FindShortcutController.Pane(markerID: marker.paneID),
           case .project(let project, let secondary) = pane {
            let paneKey = ChatRegistry.storageKey(for: project, secondary: secondary)
            let frame = marker.convert(marker.bounds, to: nil)
            let targets = CloseTabTargetNSView.all(in: content).filter {
                $0.paneKey == paneKey && $0.convert($0.bounds, to: nil).intersects(frame)
            }
            // Ambiguous mounting cannot authorize a window close or two tab
            // closes. Wait for the mounted pane to settle instead.
            if targets.count > 1 { return true }
            if let target = targets.first {
                target.closeSelectedTab?()
                return true
            }
        }
        // No active chat/file tab: ordinary window close. Pane layout is
        // never a shortcut target; its explicit close button owns that action.
        window.performClose(nil)
        return true
    }
}

/// Lives only while ProjectDetailView shows Chat (including selected files).
/// updateNSView refreshes the callback after selection/project changes.
struct CloseTabTarget: NSViewRepresentable {
    let paneKey: String
    let closeSelectedTab: () -> Void
    var undoCloseTab: () -> Void = {}

    init(paneKey: String, closeSelectedTab: @escaping () -> Void, undoCloseTab: @escaping () -> Void = {}) {
        self.paneKey = paneKey; self.closeSelectedTab = closeSelectedTab; self.undoCloseTab = undoCloseTab
    }
    func makeNSView(context: Context) -> CloseTabTargetNSView {
        let view = CloseTabTargetNSView()
        updateNSView(view, context: context)
        return view
    }

    func updateNSView(_ view: CloseTabTargetNSView, context: Context) {
        view.paneKey = paneKey
        view.closeSelectedTab = closeSelectedTab
        view.undoCloseTab = undoCloseTab
    }
}

final class CloseTabTargetNSView: NSView {
    var paneKey = ""
    var closeSelectedTab: (() -> Void)?
    var undoCloseTab: (() -> Void)?
    override func hitTest(_ point: NSPoint) -> NSView? { nil }

    static func all(in root: NSView) -> [CloseTabTargetNSView] {
        var result: [CloseTabTargetNSView] = []
        var stack = [root]
        while let view = stack.popLast() {
            if let target = view as? CloseTabTargetNSView, !target.paneKey.isEmpty,
               target.window != nil, !target.isHiddenOrHasHiddenAncestor { result.append(target) }
            stack.append(contentsOf: view.subviews)
        }
        return result
    }
}
