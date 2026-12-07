import AppKit

/// Which pane a window-level tab shortcut (Cmd-1..9, next/previous detail tab,
/// next/previous/new/search chat tab) acts on.
///
/// Trigger: owner report, 2026-12-06, Cmd-1 with keyboard focus in the RIGHT
/// pane of a split changed the LEFT pane. Mechanism: those commands ran in
/// CommandemWindow against `selection` (always the primary pane). Policy now:
/// the pane holding keyboard focus, else the last-clicked pane, else the pane
/// under the pointer (`FindShortcutController.activePaneMarker`), else the
/// primary pane of the selected project.
@MainActor
enum PaneShortcutTarget {
    struct Target: Equatable {
        let project: String
        let secondary: Bool
        var paneKey: String { ChatRegistry.storageKey(for: project, secondary: secondary) }
    }

    static func resolve(in window: NSWindow?, fallbackProject: String?) -> Target? {
        if let window, let marker = FindShortcutController.shared.activePaneMarker(in: window),
           let pane = FindShortcutController.Pane(markerID: marker.paneID) {
            switch pane {
            case .project(let project, let secondary): return Target(project: project, secondary: secondary)
            case .companion(let project): return Target(project: project, secondary: true)
            }
        }
        return fallbackProject.map { Target(project: $0, secondary: false) }
    }

    /// Cmd-`index`: the Nth visible toolbar button of the resolved pane.
    /// False when the bar has fewer buttons (caller beeps) or no pane resolves.
    @discardableResult
    static func selectToolbarButton(_ index: Int, in window: NSWindow?, fallbackProject: String?,
                                    registry: ChatRegistry) -> Bool {
        guard let target = resolve(in: window, fallbackProject: fallbackProject) else { return false }
        let d = TestPrefsOverride.defaults
        let hidden = d.string(forKey: TabLayoutPrefs.hiddenKey) ?? ""
        let state = registry.viewState(for: target.project, secondary: target.secondary)
        switch ToolbarShortcuts.buttonTarget(index: index, hiddenRaw: hidden,
                                             orderRaw: d.string(forKey: TabLayoutPrefs.orderKey) ?? "") {
        case .tab(let t)?: state.tab = t; return true
        case .section(let section)?:
            guard let entry = ProjectSectionNav.target(for: section, project: target.project, hiddenRaw: hidden)
            else { return false }
            state.tab = ProjectSectionNav.navigate(to: entry, project: target.project)
            return true
        case nil: return false
        }
    }
}
