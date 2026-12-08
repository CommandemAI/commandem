import Foundation
import Observation

/// Preferences read by CommandemWindowView's expensive root body.
///
/// Dotted @AppStorage keys fall back to the global defaults notification. This
/// object receives that notification once, compares every tracked value, and
/// publishes only properties that actually changed.
@MainActor @Observable
final class WindowPreferences {
    private let defaults: UserDefaults
    @ObservationIgnored private var observer: NSObjectProtocol?

    var lastSelectionRaw: String { didSet { store(lastSelectionRaw, key: "commandem.lastSelection") } }
    var sidebarSingleClick: String { didSet { store(sidebarSingleClick, key: "commandem.sidebarSingleClick") } }
    var sidebarDoubleClick: String { didSet { store(sidebarDoubleClick, key: "commandem.sidebarDoubleClick") } }
    var lastSecondaryRaw: String { didSet { store(lastSecondaryRaw, key: "commandem.lastSecondary") } }
    var roadmapCompanionHidden: Bool { didSet { store(roadmapCompanionHidden, key: "commandem.roadmapCompanionHidden") } }
    var companionExpectedRaw: String { didSet { store(companionExpectedRaw, key: "commandem.companionExpected") } }
    var sidebarCollapsed: Bool { didSet { store(sidebarCollapsed, key: "commandem.sidebarCollapsed") } }
    var dualPaneDefault: Bool { didSet { store(dualPaneDefault, key: "commandem.dualPaneDefault") } }
    var simpleLayoutPref: Bool { didSet { store(simpleLayoutPref, key: "commandem.simpleLayout") } }
    var defaultSecondPane: String { didSet { store(defaultSecondPane, key: "commandem.defaultSecondPane") } }
    var hiddenRaw: String { didSet { store(hiddenRaw, key: "commandem.hiddenProjects") } }
    var lastProject: String { didSet { store(lastProject, key: "commandem.lastProject") } }
    var pinnedRaw: String { didSet { store(pinnedRaw, key: "commandem.pinnedProjects") } }
    var sortRaw: String { didSet { store(sortRaw, key: "commandem.sortMode") } }
    var sidebarStatusRaw: String { didSet { store(sidebarStatusRaw, key: "commandem.sidebarStatus") } }
    var sidebarGroup: String { didSet { store(sidebarGroup, key: "commandem.sidebarGroup") } }
    var sidebarGroupOrderRaw: String { didSet { store(sidebarGroupOrderRaw, key: SidebarGroupOrder.Mode.groups.key) } }
    var sidebarTagOrderRaw: String { didSet { store(sidebarTagOrderRaw, key: SidebarGroupOrder.Mode.tags.key) } }
    var sidebarShowInfra: Bool { didSet { store(sidebarShowInfra, key: "commandem.sidebarShowInfra") } }
    var paneSplit: Double { didSet { store(paneSplit, key: "commandem.paneSplit") } }
    var paneSplitVertical: Bool { didSet { store(paneSplitVertical, key: "commandem.paneSplitVertical") } }
    var focusGroup: String { didSet { store(focusGroup, key: "commandem.focusGroup") } }
    var hostAccentName: String { didSet { store(hostAccentName, key: ThemePrefs.accentKey) } }
    var hostThemeGen: Int { didSet { store(hostThemeGen, key: ThemeStore.generationKey) } }

    /// The defaults keys that are per-window navigation, not shared settings.
    static let navigationKeys: Set<String> = [
        "commandem.lastSelection", "commandem.lastSecondary", "commandem.roadmapCompanionHidden",
        "commandem.companionExpected", "commandem.sidebarCollapsed", "commandem.paneSplit",
        "commandem.paneSplitVertical", "commandem.focusGroup", "commandem.lastProject",
        PaneLayoutPersistence.defaultsKey,
    ]

    init(defaults: UserDefaults = .standard, observe: Bool = true) {
        self.defaults = defaults
        lastSelectionRaw = defaults.string(forKey: "commandem.lastSelection") ?? ""
        sidebarSingleClick = defaults.string(forKey: "commandem.sidebarSingleClick") ?? "open"
        sidebarDoubleClick = defaults.string(forKey: "commandem.sidebarDoubleClick") ?? "sidebar-files"
        lastSecondaryRaw = defaults.string(forKey: "commandem.lastSecondary") ?? ""
        roadmapCompanionHidden = Self.bool(defaults, "commandem.roadmapCompanionHidden", fallback: false)
        companionExpectedRaw = defaults.string(forKey: "commandem.companionExpected") ?? ""
        sidebarCollapsed = Self.bool(defaults, "commandem.sidebarCollapsed", fallback: false)
        dualPaneDefault = Self.bool(defaults, "commandem.dualPaneDefault", fallback: true)
        simpleLayoutPref = Self.bool(defaults, "commandem.simpleLayout", fallback: false)
        defaultSecondPane = defaults.string(forKey: "commandem.defaultSecondPane") ?? SecondPanePreference.defaultMode
        hiddenRaw = defaults.string(forKey: "commandem.hiddenProjects") ?? ""
        lastProject = defaults.string(forKey: "commandem.lastProject") ?? ""
        pinnedRaw = defaults.string(forKey: "commandem.pinnedProjects") ?? ""
        sortRaw = defaults.string(forKey: "commandem.sortMode") ?? "name"
        sidebarStatusRaw = defaults.string(forKey: "commandem.sidebarStatus") ?? "action"
        sidebarGroup = defaults.string(forKey: "commandem.sidebarGroup") ?? "status"
        sidebarGroupOrderRaw = defaults.string(forKey: SidebarGroupOrder.Mode.groups.key) ?? ""
        sidebarTagOrderRaw = defaults.string(forKey: SidebarGroupOrder.Mode.tags.key) ?? ""
        sidebarShowInfra = Self.bool(defaults, "commandem.sidebarShowInfra", fallback: false)
        paneSplit = defaults.object(forKey: "commandem.paneSplit") == nil ? 0.5 : defaults.double(forKey: "commandem.paneSplit")
        paneSplitVertical = Self.bool(defaults, "commandem.paneSplitVertical", fallback: false)
        focusGroup = defaults.string(forKey: "commandem.focusGroup") ?? ""
        hostAccentName = defaults.string(forKey: ThemePrefs.accentKey) ?? "system"
        hostThemeGen = defaults.integer(forKey: ThemeStore.generationKey)

        if observe {
            observer = NotificationCenter.default.addObserver(
                forName: UserDefaults.didChangeNotification, object: defaults, queue: .main
            ) { [weak self] _ in
                Task { @MainActor in self?.reloadChangedValues() }
            }
        }
    }

    deinit {
        if let observer { NotificationCenter.default.removeObserver(observer) }
    }

    /// Internal for deterministic tests; the notification observer calls the
    /// same comparison path for live Settings and cross-process writes.
    ///
    /// Only APP-WIDE preferences reload here. Per-window navigation (the
    /// selected project, second pane, companion state, sidebar collapse, split
    /// and focus group) is written through to defaults as the seed for the NEXT
    /// window and for relaunch, but is never pushed back into another open
    /// window: reloading it made a second window mirror the first (owner test
    /// 2026-11-28, Mission "Independent windows"). See `navigationKeys`.
    func reloadChangedValues() {
        update(\.sidebarSingleClick, defaults.string(forKey: "commandem.sidebarSingleClick") ?? "open")
        update(\.sidebarDoubleClick, defaults.string(forKey: "commandem.sidebarDoubleClick") ?? "sidebar-files")
        update(\.dualPaneDefault, Self.bool(defaults, "commandem.dualPaneDefault", fallback: true))
        update(\.simpleLayoutPref, Self.bool(defaults, "commandem.simpleLayout", fallback: false))
        update(\.defaultSecondPane, defaults.string(forKey: "commandem.defaultSecondPane") ?? SecondPanePreference.defaultMode)
        update(\.hiddenRaw, defaults.string(forKey: "commandem.hiddenProjects") ?? "")
        update(\.pinnedRaw, defaults.string(forKey: "commandem.pinnedProjects") ?? "")
        update(\.sortRaw, defaults.string(forKey: "commandem.sortMode") ?? "name")
        update(\.sidebarStatusRaw, defaults.string(forKey: "commandem.sidebarStatus") ?? "action")
        update(\.sidebarGroup, defaults.string(forKey: "commandem.sidebarGroup") ?? "status")
        update(\.sidebarGroupOrderRaw, defaults.string(forKey: SidebarGroupOrder.Mode.groups.key) ?? "")
        update(\.sidebarTagOrderRaw, defaults.string(forKey: SidebarGroupOrder.Mode.tags.key) ?? "")
        update(\.sidebarShowInfra, Self.bool(defaults, "commandem.sidebarShowInfra", fallback: false))
        update(\.hostAccentName, defaults.string(forKey: ThemePrefs.accentKey) ?? "system")
        update(\.hostThemeGen, defaults.integer(forKey: ThemeStore.generationKey))
    }

    private func update<T: Equatable>(_ keyPath: ReferenceWritableKeyPath<WindowPreferences, T>, _ next: T) {
        if self[keyPath: keyPath] != next { self[keyPath: keyPath] = next }
    }

    private func store(_ value: Any, key: String) {
        if let current = defaults.object(forKey: key) as? NSObject,
           let next = value as? NSObject, current.isEqual(next) {
            return
        }
        defaults.set(value, forKey: key)
    }

    private static func bool(_ defaults: UserDefaults, _ key: String, fallback: Bool) -> Bool {
        defaults.object(forKey: key) == nil ? fallback : defaults.bool(forKey: key)
    }
}
