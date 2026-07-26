import AppKit
import SwiftUI

// The Dock icon's context menu: the attention view before the window even
// opens. Right-clicking the Dock mascot lists the projects that NEED you
// (attention bucket, urgency-sorted -- the same Go-computed ordering the
// sidebar uses) then the active ones, each a one-click jump into that
// project's detail via the commandem:// URL scheme (the same navigation path
// notification clicks use, so the window raises + selects consistently).
// Idle projects are deliberately omitted: this is quick ACCESS, not a
// directory -- the window's sidebar is the directory.
//
// Lives as an EXTENSION of SnapshotDelegate because @NSApplicationDelegateAdaptor
// allows exactly one delegate class and that's the one the app registers; the
// snapshot duty and this one don't overlap (the harness never right-clicks).
@MainActor
extension SnapshotDelegate {
    // The model backing the menu, set once at app init. Weak + static: the
    // menu must never keep the model alive, and the delegate is created by
    // the adaptor before the app struct exists.
    static weak var dockModel: CommandemModel?

    /// dockMenuEntries orders projects for the menu: attention first
    /// (urgency descending, name-stable), then active, capped. Pure, so the
    /// ordering is unit-testable without AppKit.
    nonisolated static func dockMenuEntries(_ projects: [CommandemProject], cap: Int = 12) -> [(name: String, attention: Bool)] {
        let attention = projects
            .filter { $0.bucket == "attention" }
            .sorted {
                let (ua, ub) = ($0.urgency ?? 0, $1.urgency ?? 0)
                return ua != ub ? ua > ub : $0.name < $1.name
            }
            .map { (name: $0.name, attention: true) }
        let active = projects
            .filter { $0.bucket == "active" }
            .sorted { $0.name < $1.name }
            .map { (name: $0.name, attention: false) }
        return Array((attention + active).prefix(cap))
    }

    public func applicationDockMenu(_ sender: NSApplication) -> NSMenu? {
        let menu = NSMenu()
        let entries = Self.dockMenuEntries(Self.dockModel?.projects ?? [])
        for e in entries {
            let item = NSMenuItem(title: (e.attention ? "⚠ " : "") + e.name,
                                  action: #selector(openProjectFromDock(_:)),
                                  keyEquivalent: "")
            item.target = self
            item.representedObject = e.name
            menu.addItem(item)
        }
        if !entries.isEmpty { menu.addItem(.separator()) }
        let open = NSMenuItem(title: "Open Commandem Window",
                              action: #selector(summonFromDock),
                              keyEquivalent: "")
        open.target = self
        menu.addItem(open)
        return menu
    }

    @objc private func openProjectFromDock(_ item: NSMenuItem) {
        guard let name = item.representedObject as? String,
              let enc = name.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed),
              let url = URL(string: "commandem://open/" + enc) else { return }
        NSWorkspace.shared.open(url)
    }

    @objc private func summonFromDock() {
        NotificationCenter.default.post(name: .commandemSummon, object: nil)
    }
}
