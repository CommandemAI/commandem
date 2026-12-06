import AppKit
import SwiftUI

// The Dock icon's context menu: a compact operational switchboard before the
// window even opens. Attention/active projects remain one-click jumps, while
// Notifications, account Profiles, and global Loadouts reuse their existing
// app-owned routes and stores. Idle projects are deliberately omitted: this is
// quick ACCESS, not a directory -- the window's sidebar is the directory.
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

    nonisolated static func dockLoadoutEntries(_ loadouts: [WorkMode], activeID: String?)
        -> [(id: String, name: String, active: Bool)] {
        loadouts.map { (id: $0.id, name: $0.name, active: $0.id == activeID) }
    }

    public func applicationDockMenu(_ sender: NSApplication) -> NSMenu? {
        let menu = NSMenu()
        let admiral = NSMenuItem(title: AdmiralMenuItemLabel.title(
            unread: AdmiralStepsStore.shared.unreadAlertCount,
            shortcut: AdmiralShortcutSettings.shared.selection),
            action: #selector(openAdmiralFromDock), keyEquivalent: "")
        admiral.target = self
        admiral.image = NSImage(systemSymbolName: "exclamationmark.circle", accessibilityDescription: nil)
        menu.addItem(admiral)
        menu.addItem(.separator())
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

        let notificationCount = Self.dockModel?.notificationCount ?? 0
        let notifications = NSMenuItem(
            title: notificationCount > 0 ? "Notifications (\(notificationCount))" : "Notifications",
            action: #selector(openNotificationsFromDock), keyEquivalent: "")
        notifications.target = self
        notifications.image = NSImage(systemSymbolName: "bell", accessibilityDescription: nil)
        menu.addItem(notifications)

        let profiles = NSMenuItem(title: "Accounts", action: nil, keyEquivalent: "")
        profiles.image = NSImage(systemSymbolName: "person.crop.circle", accessibilityDescription: nil)
        profiles.submenu = profileMenu()
        menu.addItem(profiles)

        let loadouts = NSMenuItem(title: "Loadouts", action: nil, keyEquivalent: "")
        loadouts.image = NSImage(systemSymbolName: "slider.horizontal.3", accessibilityDescription: nil)
        loadouts.submenu = loadoutMenu()
        menu.addItem(loadouts)

        let privacy = NSMenuItem(title: "Privacy Mode", action: nil, keyEquivalent: "")
        privacy.image = NSImage(systemSymbolName: "lock.shield", accessibilityDescription: nil)
        privacy.submenu = privacyMenu()
        menu.addItem(privacy)

        menu.addItem(.separator())
        let open = NSMenuItem(title: "Open Commandem Window",
                              action: #selector(summonFromDock),
                              keyEquivalent: "")
        open.target = self
        open.image = NSImage(systemSymbolName: "macwindow", accessibilityDescription: nil)
        menu.addItem(open)
        return menu
    }

    private func profileMenu() -> NSMenu {
        let menu = NSMenu()
        for provider in AgentAccountProfiles.supportedProviders {
            let providerItem = NSMenuItem(
                title: ChatAgentPrefs.label(provider), action: nil, keyEquivalent: "")
            let accounts = NSMenu()
            let selected = AgentAccountPrefs.global(agent: provider)
            var available = AgentAccountProfiles.accounts(for: provider)
            if !available.contains(where: { $0.name == selected }) {
                // A transient CLI refresh failure must not make the persisted
                // selection disappear or falsely check another account.
                available.append(.init(name: selected, managed: true))
            }
            for account in available {
                let item = NSMenuItem(title: account.name,
                                      action: #selector(selectProfileFromDock(_:)),
                                      keyEquivalent: "")
                item.target = self
                item.representedObject = [provider, account.name]
                item.state = account.name == selected ? .on : .off
                accounts.addItem(item)
            }
            providerItem.submenu = accounts
            menu.addItem(providerItem)
        }
        menu.addItem(.separator())
        let manage = NSMenuItem(title: "Manage accounts…",
                                action: #selector(manageProfilesFromDock), keyEquivalent: "")
        manage.target = self
        menu.addItem(manage)
        return menu
    }

    private func loadoutMenu() -> NSMenu {
        let menu = NSMenu()
        let rows = Self.dockLoadoutEntries(
            WorkModeStore.all(), activeID: WorkModeStore.activeID())
        for row in rows {
            let item = NSMenuItem(title: row.name,
                                  action: #selector(selectLoadoutFromDock(_:)),
                                  keyEquivalent: "")
            item.target = self
            item.representedObject = row.id
            item.state = row.active ? .on : .off
            menu.addItem(item)
        }
        menu.addItem(.separator())
        let manage = NSMenuItem(title: "Manage Loadouts…",
                                action: #selector(manageLoadoutsFromDock), keyEquivalent: "")
        manage.target = self
        menu.addItem(manage)
        return menu
    }

    private func privacyMenu() -> NSMenu {
        let menu = NSMenu()
        let selected = PrivacyModePrefs.effective()
        let agent = ChatAgentPrefs.globalAgent
        for mode in PrivacyMode.allCases {
            let item = NSMenuItem(title: mode.label,
                                  action: #selector(selectPrivacyModeFromDock(_:)),
                                  keyEquivalent: "")
            item.target = self
            item.representedObject = mode.rawValue
            item.state = mode == selected ? .on : .off
            item.isEnabled = mode.isSupported(agent: agent)
            item.toolTip = mode.isSupported(agent: agent)
                ? mode.explanation
                : "Unavailable for \(ChatAgentPrefs.label(agent)); no verified ephemeral adapter exists."
            menu.addItem(item)
        }
        menu.addItem(.separator())
        let settings = NSMenuItem(title: "Privacy Settings…",
                                  action: #selector(managePrivacyFromDock), keyEquivalent: "")
        settings.target = self
        menu.addItem(settings)
        return menu
    }

    @objc private func openProjectFromDock(_ item: NSMenuItem) {
        guard let name = item.representedObject as? String,
              let enc = name.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed),
              let url = URL(string: "commandem://open/" + enc) else { return }
        WindowFocusEvidence.request("open-commandem-url", because: "dock-menu.project-link")
        NSWorkspace.shared.open(url)
    }

    @objc private func openAdmiralFromDock() {
        NotificationCenter.default.post(name: .commandemOpenAdmiral, object: nil)
    }

    @objc private func openNotificationsFromDock() {
        Self.dockModel?.pendingWindowCommand = "notifications"
        summonFromDock()
    }

    @objc private func selectProfileFromDock(_ item: NSMenuItem) {
        guard let values = item.representedObject as? [String], values.count == 2 else { return }
        let provider = values[0]
        let account = values[1]
        guard let model = Self.dockModel else { return }
        ProfileDefaultAccountSwitch.select(provider: provider, account: account, model: model)
    }

    @objc private func selectLoadoutFromDock(_ item: NSMenuItem) {
        guard let id = item.representedObject as? String,
              let loadout = WorkModeStore.all().first(where: { $0.id == id }),
              let model = Self.dockModel else { return }
        Task { @MainActor in
            if let warning = await WorkModeApplier.apply(
                loadout, scope: .app, project: "", commandemPath: model.commandemPath) {
                model.flash(warning)
            } else {
                model.flash("Switched to \(loadout.name)")
            }
        }
    }

    @objc private func selectPrivacyModeFromDock(_ item: NSMenuItem) {
        guard let raw = item.representedObject as? String,
              let mode = PrivacyMode(rawValue: raw) else { return }
        let agent = ChatAgentPrefs.globalAgent
        guard mode.isSupported(agent: agent) else {
            Self.dockModel?.flash("\(mode.label) is unavailable for \(ChatAgentPrefs.label(agent))")
            return
        }
        PrivacyModePrefs.set(mode)
        Self.dockModel?.flash("Privacy Mode: \(mode.label)")
    }

    @objc private func manageProfilesFromDock() {
        Self.dockModel?.openConfiguration(.profiles)
        summonFromDock()
    }

    @objc private func manageLoadoutsFromDock() {
        Self.dockModel?.openConfiguration(.loadouts)
        summonFromDock()
    }

    @objc private func managePrivacyFromDock() {
        Self.dockModel?.openConfiguration(.security)
        summonFromDock()
    }

    @objc private func summonFromDock() {
        WindowFocusEvidence.withRoute(.named("dock-menu")) {
            NotificationCenter.default.post(name: .commandemSummon, object: nil)
        }
    }

    // Folder drops on the Dock icon (declared via CFBundleDocumentTypes:
    // public.folder). The command-center gesture: an already-registered
    // project's folder just opens; a new folder REGISTERS headlessly
    // (`commandem add` auto-detects the check command) and then opens.
    // Registration is registry-only and trivially reversible (`remove`).
    public func application(_ application: NSApplication, open urls: [URL]) {
        WindowFocusEvidence.withRoute(.named("open-documents"), senderPID: WindowFocusEvidence.senderPID(for: .documents)) {
            receiveDocuments(urls)
        }
    }

    private func receiveDocuments(_ urls: [URL]) {
        Task { @MainActor in
            let paths = urls.compactMap { url -> String? in
                var isDir: ObjCBool = false
                guard FileManager.default.fileExists(atPath: url.path, isDirectory: &isDir),
                      isDir.boolValue else { return nil }
                return url.path
            }
            Self.openOrRegisterFolders(paths)
        }
    }

    @MainActor
    static func openOrRegisterFolders(_ paths: [String]) {
        // Dock historically calls add only: missing manifests remain an add
        // failure. The shared batch owns counting/navigation, not this loop.
        dockModel?.addProjectsAtPaths(paths, scaffoldIfMissing: false)
    }

    @MainActor
    static func openOrRegisterFolder(_ path: String) async {
        openOrRegisterFolders([path])
    }

}
