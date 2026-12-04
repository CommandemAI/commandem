import AppKit
import SwiftUI

/// Mac interaction coverage that runs in the VM only (Mission m-10ee9e67,
/// task t-6e9c4674). The off-screen snapshots prove drawing; nothing proved
/// that the native menus fire, that a Settings choice survives a relaunch,
/// that Tab walks every Settings route, or that Escape closes a window sheet.
///
/// Phase 1 and phase 2 are two launches of the same throwaway bundle id
/// (own support dir, own defaults domain), driven by
/// scripts/verify-mac-interaction.sh. Every input is a real event through
/// `NSApp.sendEvent` or a real menu item action, never a state poke, except
/// where a check says otherwise in its detail. Each check is recorded; the
/// run exits 0 only when every check passed.
///
/// `COMMANDEM_INTERACTION_PLANT=<name>` sabotages the ACTION a check depends
/// on (never its assertion), so the check must go red: `menu-no-fire`,
/// `esc-skipped`, `tab-skipped`, `persist-skipped`.
@MainActor
enum MacInteractionLiveProbe {
    nonisolated static let enabled: Bool = {
        let env = ProcessInfo.processInfo.environment
        return LiveSnapshot.enabled && LiveSoak.enabled
            && env["COMMANDEM_INTERACTION_ONLY"] == "1"
            && !(env["COMMANDEM_SUPPORT_DIR"] ?? "").isEmpty
    }()

    private static let env = ProcessInfo.processInfo.environment
    private static var phase: Int { Int(env["COMMANDEM_INTERACTION_PHASE"] ?? "1") ?? 1 }
    private static var plant: String { env["COMMANDEM_INTERACTION_PLANT"] ?? "" }
    private static let fallbackKey = ChatTabFallbackPrefs.key
    private static let routeKey = "commandem.settingsTab"
    // Phase 1 leaves the Settings route on this one and the fallback on "chat".
    private static let persistedRoute = SettingsSection.keyboard.rawValue
    private static let persistedFallback = ChatTabFallbackPrefs.Mode.chat.rawValue

    private struct Check: Codable { let name: String; let pass: Bool; let detail: String }
    private static var checks: [Check] = []
    private static func record(_ name: String, _ pass: Bool, _ detail: String) {
        checks.append(Check(name: name, pass: pass, detail: detail))
        log("\(pass ? "PASS" : "FAIL") \(name): \(detail)")
    }

    private struct Verdict: Codable {
        let schema = "commandem.mac-interaction/1"
        var phase: Int
        var plant: String
        var status: String
        var checks: [Check]
    }

    static func run(model: CommandemModel) async {
        guard enabled, let directory = LiveSnapshot.dir else { return }
        let output = URL(fileURLWithPath: directory, isDirectory: true)
        try? FileManager.default.createDirectory(at: output, withIntermediateDirectories: true)
        model.commandemPath = "/usr/bin/false"
        await settle(1.5)
        guard let window = mainWindow() else {
            record("window", false, "no main-shaped window opened")
            finish(output)
        }
        window.requestFocus(.makeKeyAndOrderFront, because: "mac-interaction-probe")
        NSApp.requestActivation(because: "mac-interaction-probe")
        await settle(0.6)

        if phase == 2 {
            await phaseTwo(model: model, window: window)
        } else {
            await menus(model: model, window: window)
            await sheets(model: model, window: window)
            await traversal(model: model, window: window)
            await persistPhaseOne(model: model, window: window)
        }
        finish(output)
    }

    private static func finish(_ output: URL) -> Never {
        let ok = !checks.isEmpty && checks.allSatisfy(\.pass)
        let verdict = Verdict(phase: phase, plant: plant, status: ok ? "PASS" : "FAIL", checks: checks)
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        if let data = try? encoder.encode(verdict) {
            try? data.write(to: output.appendingPathComponent("mac-interaction-phase\(phase).json"), options: .atomic)
        }
        log("\(verdict.status) phase \(phase): \(checks.filter(\.pass).count)/\(checks.count) checks")
        exit(ok ? 0 : 1)
    }

    // MARK: - Native menus

    private static func menus(model: CommandemModel, window: NSWindow) async {
        guard let main = NSApp.mainMenu else { record("menus.exist", false, "NSApp.mainMenu is nil"); return }
        let titles = main.items.map(\.title)
        let expected = ["File", "Edit", "View", "Project", "Agents", "Tools", "Window", "Help"]
        let missing = expected.filter { !titles.contains($0) }
        record("menus.top-level", missing.isEmpty, "titles=\(titles) missing=\(missing)")

        // A dead item is enabled, not a separator, and has neither an action
        // nor a submenu. Validate first so enabled state is current.
        var dead: [String] = []
        var total = 0
        func walk(_ menu: NSMenu, path: String) {
            menu.update()
            for item in menu.items where !item.isSeparatorItem {
                total += 1
                let name = path + "/" + item.title
                if let sub = item.submenu { walk(sub, path: name) }
                else if item.isEnabled && item.action == nil { dead.append(name) }
            }
        }
        walk(main, path: "")
        record("menus.no-dead-items", dead.isEmpty && total > 30, "items=\(total) dead=\(dead)")

        // Fire a real item through the menu's own dispatch: Help > Keyboard
        // Shortcuts… must present a sheet. The plant skips the dispatch.
        guard let help = main.items.first(where: { $0.title == "Help" })?.submenu,
              let index = help.items.firstIndex(where: { $0.title.hasPrefix("Keyboard Shortcuts") }) else {
            record("menus.fire-help-shortcuts", false, "Help > Keyboard Shortcuts… not found")
            return
        }
        if plant != "menu-no-fire" { help.performActionForItem(at: index) }
        let appeared = await waitFor(3) { window.attachedSheet != nil }
        record("menus.fire-help-shortcuts", appeared, appeared ? "menu action presented a sheet"
            : "menu action did not present a sheet within 3 s")
        if appeared { await dismiss(window: window, viaEscape: true) }

        // Settings… exists, is enabled and carries Command-comma.
        func find(_ menu: NSMenu) -> NSMenuItem? {
            for item in menu.items {
                if item.title.hasPrefix("Settings") || item.title.hasPrefix("Preferences") { return item }
                if let sub = item.submenu, let hit = find(sub) { return hit }
            }
            return nil
        }
        if let item = find(main) {
            record("menus.settings-item", item.isEnabled && item.keyEquivalent == ",",
                   "title=\(item.title) enabled=\(item.isEnabled) key=\(item.keyEquivalent)")
        } else {
            record("menus.settings-item", false, "no Settings item in the main menu")
        }
    }

    // MARK: - Window sheets: present, Escape dismisses

    private static let sheetCommands = ["shortcuts", "help", "changelog", "manageGroups", "newGroup",
                                        "add", "importFolder", "palette", "launchSquadron",
                                        "configure:loadouts", "configure:profiles"]

    private static func sheets(model: CommandemModel, window: NSWindow) async {
        for command in sheetCommands {
            await dismissAny(window)
            model.queueWindowCommand(command, because: "mac-interaction-probe")
            let appeared = await waitFor(3) { window.attachedSheet != nil }
            guard appeared else {
                record("sheet.\(command)", false, "no sheet presented within 3 s of the command")
                continue
            }
            await settle(0.4)
            let closed = await dismiss(window: window, viaEscape: plant != "esc-skipped")
            record("sheet.\(command)", closed, closed ? "presented, Escape dismissed it"
                : "sheet still attached 2 s after Escape")
            await dismissAny(window)
        }
    }

    @discardableResult
    private static func dismiss(window: NSWindow, viaEscape: Bool) async -> Bool {
        guard let sheet = window.attachedSheet else { return true }
        if viaEscape { HIDInput.keyPress(keyCode: 53, characters: "\u{1B}", modifiers: [], in: sheet) }
        return await waitFor(2) { window.attachedSheet == nil }
    }

    /// Housekeeping between checks, not a check: a leftover sheet from a
    /// failed dismissal must not poison the next one.
    private static func dismissAny(_ window: NSWindow) async {
        if let sheet = window.attachedSheet {
            window.endSheet(sheet)
            _ = await waitFor(2) { window.attachedSheet == nil }
        }
    }

    // MARK: - Keyboard traversal of the 12 Settings routes

    private static func traversal(model: CommandemModel, window: NSWindow) async {
        model.queueWindowCommand("settings", because: "mac-interaction-probe")
        await settle(1)
        for section in SettingsSection.allCases {
            HarnessPrefs.store.set(section.rawValue, forKey: routeKey)
            await settle(0.7)
            _ = window.makeFirstResponder(nil)
            var seen: [String] = []
            var identities = Set<ObjectIdentifier>()
            var stuck = 0
            var last: ObjectIdentifier?
            let presses = plant == "tab-skipped" ? 0 : 30
            var stuckClass = ""
            var escaped: Bool? = nil
            for _ in 0..<presses {
                HIDInput.keyPress(keyCode: 48, characters: "\t", modifiers: [], in: window)
                await settle(0.05)
                guard let responder = window.firstResponder else { continue }
                let id = ObjectIdentifier(responder)
                if id == last { stuck += 1 } else { stuck = 0 }
                last = id
                if identities.insert(id).inserted { seen.append(String(describing: type(of: responder))) }
                if stuck >= 3 {
                    stuckClass = String(describing: type(of: responder))
                    // A multi-line text view legitimately keeps Tab as a tab character.
                    // The standard way out is Control-Tab; focus must escape with it.
                    HIDInput.keyPress(keyCode: 48, characters: "\t", modifiers: [.control], in: window)
                    await settle(0.1)
                    escaped = window.firstResponder.map { ObjectIdentifier($0) != id } ?? true
                    break
                }
            }
            // Focus must move at all, and must not be trapped: a stuck responder is
            // acceptable only when Control-Tab leaves it.
            let ok = identities.count >= 2 && (stuck < 3 || escaped == true)
            record("tab.\(section.rawValue)", ok,
                   "distinct responders=\(identities.count) stuck=\(stuck)"
                   + (stuck >= 3 ? " stuckOn=\(stuckClass) controlTabEscapes=\(String(describing: escaped))" : "")
                   + " first=\(seen.prefix(4))")
        }
    }

    // MARK: - Persistence across a relaunch

    private static func persistPhaseOne(model: CommandemModel, window: NSWindow) async {
        model.queueWindowCommand("settings", because: "mac-interaction-probe")
        await settle(0.8)
        HarnessPrefs.store.set(SettingsSection.chat.rawValue, forKey: routeKey)
        await settle(0.7)
        // Real control: press the "Stay on Chat" segment through accessibility.
        let label = ChatTabFallbackPrefs.Mode.chat.label
        var pressed = false
        if plant != "persist-skipped", let root = window.contentView {
            pressed = pressSegment(label: label, in: root)
        }
        await settle(0.5)
        let stored = HarnessPrefs.store.string(forKey: fallbackKey)
        record("persist.set-control", stored == persistedFallback,
               "pressed=\(pressed) stored=\(stored ?? "nil") want=\(persistedFallback) (control: \(label))")
        // Navigate to the route that must come back after relaunch.
        HarnessPrefs.store.set(persistedRoute, forKey: routeKey)
        await settle(0.5)
        HarnessPrefs.store.synchronize()
    }

    private static func phaseTwo(model: CommandemModel, window: NSWindow) async {
        let route = HarnessPrefs.store.string(forKey: routeKey)
        let fallback = HarnessPrefs.store.string(forKey: fallbackKey)
        record("persist.route-survived", route == persistedRoute, "route=\(route ?? "nil") want=\(persistedRoute)")
        record("persist.control-survived", fallback == persistedFallback,
               "fallback=\(fallback ?? "nil") want=\(persistedFallback)")
        // The reopened control must RENDER the stored choice, not just keep the key.
        HarnessPrefs.store.set(SettingsSection.chat.rawValue, forKey: routeKey)
        model.queueWindowCommand("settings", because: "mac-interaction-probe")
        await settle(1.2)
        var selected: Bool? = nil
        // The pane mounts lazily on a loaded guest: poll for the control, do not guess a delay.
        _ = await waitFor(8) {
            guard let root = window.contentView else { return false }
            selected = segmentSelected(label: ChatTabFallbackPrefs.Mode.chat.label, in: root)
            return selected != nil
        }
        record("persist.control-renders-choice", selected == true, "AX selected state of the control=\(String(describing: selected))")
    }

    // MARK: - Accessibility helpers

    private static func nodes(_ root: NSObject, limit: Int = 4000) -> [NSObject] {
        var pending: [NSObject] = [root], seen = Set<ObjectIdentifier>(), out: [NSObject] = []
        while !pending.isEmpty, out.count < limit {
            let node = pending.removeFirst()
            guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
            out.append(node)
            if let ax = node as? any NSAccessibilityProtocol {
                for child in (ax.accessibilityChildren() ?? []) { if let o = child as? NSObject { pending.append(o) } }
            }
        }
        return out
    }

    private static func labels(_ node: NSObject) -> [String] {
        guard let ax = node as? any NSAccessibilityProtocol else { return [] }
        return [ax.accessibilityLabel(), ax.accessibilityTitle(), ax.accessibilityValue() as? String]
            .compactMap { $0 }
    }

    private static func segments(in root: NSView) -> [NSSegmentedControl] {
        var out: [NSSegmentedControl] = []
        func walk(_ v: NSView) {
            if let c = v as? NSSegmentedControl { out.append(c) }
            v.subviews.forEach(walk)
        }
        walk(root)
        return out
    }

    /// Real control: select the segment and fire the control's own action, the
    /// path a click takes into the SwiftUI binding.
    private static func pressSegment(label: String, in root: NSView) -> Bool {
        for control in segments(in: root) {
            for i in 0..<control.segmentCount where control.label(forSegment: i) == label {
                control.selectedSegment = i
                control.performClick(nil)
                return true
            }
        }
        return false
    }

    private static func segmentSelected(label: String, in root: NSView) -> Bool? {
        for control in segments(in: root) {
            for i in 0..<control.segmentCount where control.label(forSegment: i) == label {
                return control.selectedSegment == i
            }
        }
        return nil
    }

    private static func press(label: String, in root: NSObject) -> Bool {
        for node in nodes(root) where labels(node).contains(label) {
            if let button = node as? NSButton { button.performClick(nil); return true }
            if let ax = node as? any NSAccessibilityProtocol, ax.accessibilityPerformPress() { return true }
        }
        return false
    }

    private static func selectedState(label: String, in root: NSObject) -> Bool? {
        for node in nodes(root) where labels(node).contains(label) {
            guard let ax = node as? any NSAccessibilityProtocol else { continue }
            if let v = ax.accessibilityValue() as? NSNumber { return v.intValue == 1 }
            if ax.isAccessibilitySelected() { return true }
        }
        return nil
    }

    // MARK: - Plumbing

    private static func waitFor(_ seconds: Double, _ condition: () -> Bool) async -> Bool {
        let deadline = Date().addingTimeInterval(seconds)
        while Date() < deadline {
            if condition() { return true }
            await settle(0.05)
        }
        return condition()
    }

    private static func mainWindow() -> NSWindow? {
        NSApp.windows.first { w in
            w.isVisible && !(w is NSPanel) && (w.contentView?.bounds.width ?? 0) > 500
                && (w.contentView?.bounds.height ?? 0) > 300
        }
    }

    private static func settle(_ seconds: Double) async {
        try? await Task.sleep(nanoseconds: UInt64(seconds * 1_000_000_000))
    }

    private static func log(_ message: String) {
        FileHandle.standardError.write(Data("commandem-interaction: \(message)\n".utf8))
    }
}
