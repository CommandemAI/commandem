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

    // Folder drops on the Dock icon (declared via CFBundleDocumentTypes:
    // public.folder). The command-center gesture: an already-registered
    // project's folder just opens; a new folder REGISTERS headlessly
    // (`commandem add` auto-detects the check command) and then opens.
    // Registration is registry-only and trivially reversible (`remove`).
    public func application(_ application: NSApplication, open urls: [URL]) {
        Task { @MainActor in
            for url in urls {
                var isDir: ObjCBool = false
                guard FileManager.default.fileExists(atPath: url.path, isDirectory: &isDir),
                      isDir.boolValue else { continue }
                await Self.openOrRegisterFolder(url.path)
            }
        }
    }

    @MainActor
    static func openOrRegisterFolder(_ path: String) async {
        guard let model = dockModel else { return }
        let std = URL(fileURLWithPath: path).standardizedFileURL.path
        if let p = model.projects.first(where: {
            URL(fileURLWithPath: $0.workingDir).standardizedFileURL.path == std
        }) {
            model.navigate(to: p.name)
            model.flash("Opening \(p.name)")
            return
        }
        let name = (std as NSString).lastPathComponent
        model.flash("Registering \(name)…")
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, ["add", std])
        if r.ok {
            // Navigation lands once the next snapshot carries the new project.
            model.navigate(to: name, reason: "just registered")
            model.flash("Registered \(name) — opening")
        } else {
            let first = r.combined.split(separator: "\n").first.map(String.init) ?? "unknown error"
            model.flash("Add failed: \(first)")
        }
    }
}
