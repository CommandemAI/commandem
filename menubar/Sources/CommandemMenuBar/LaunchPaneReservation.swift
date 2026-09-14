import Foundation

/// One source of truth for the fresh-install/reset second-pane choice.
/// The normal project detail keeps the pane toolbar and independent tab state;
/// the tab-less roadmap companion remains available as an explicit preference.
enum SecondPanePreference {
    static let defaultMode = "project"
}

// LaunchPaneReservation predicts, from prefs alone, whether the detail area
// will END UP split once launch settles -- so the window can paint the split
// GEOMETRY on its very first frame instead of visibly re-splitting seconds
// later.
//
// Trigger (owner, 2026-09-13): "the app shows a single pane that splits into
// a double pane" at launch. Mechanism: the second pane's real content cannot
// exist at first paint by DESIGN -- the roadmap companion is gated behind the
// launch-settle latch (first stream snapshot + a 4s quiet margin, so its
// full-pane mount never coincides with the first-snapshot layout storm; see
// roadmapCompanionProject / the phase-46 companion-remount wedge), and a
// restored pin waits for the first snapshot to validate its project. Both
// protections stay. What CAN be known at frame 1 is whether a split is
// coming, because every input is a synchronously-readable pref:
//   - commandem.lastSecondary: a persisted .project pin (cross-project split).
//   - commandem.companionExpected: the project whose roadmap companion was
//     live when the app last quit (written from the live companion state).
//   - the dual-pane default prefs, which auto-open a diff/project split.
// When a split is predicted, the window keeps DraggableSplit UNCOLLAPSED from
// the first frame with a cheap ghost in the second slot; the real pane mounts
// at exactly the same protected moment it does today, replacing the ghost
// in place. A wrong prediction (project removed, companion pref stale)
// collapses the pane when the settle latch resolves -- the rare reverse of
// the common jump, and the prediction inputs make it rare by construction.
//
// Pure + total so the decision table is unit-pinned (LaunchPaneReservationTests).
enum LaunchPaneReservation {
    static func expect(lastSecondaryRaw: String, companionExpected: String,
                       lastSelection: String, defaultSecondPane: String,
                       dualPaneDefault: Bool, roadmapCompanionHidden: Bool,
                       savedSecondaryTab: String? = nil) -> Bool {
        // A persisted .project pin, mirroring restoreSecondaryContent's
        // survival rules. A cross-project split always restores. A same-project
        // Chat split also restores now that pane-scoped conversations make it
        // deliberate; non-Chat same-project pins retain the old discard rule.
        if case .project(let pinned)? = PaneContent(encoded: lastSecondaryRaw) {
            let action = SecondaryPaneRestoreDecision.decide(
                pinnedProject: pinned,
                primaryProject: lastSelection.isEmpty ? nil : lastSelection,
                projectExists: true, // project validity is unavailable at first paint
                defaultSecondPane: defaultSecondPane,
                savedSecondaryIsChat: savedSecondaryTab == ProjectDetailView.Tab.chat.rawValue)
            if action != .discard { return true }
        }
        // The roadmap companion was live for the project about to be restored.
        // roadmapCompanionHidden is re-checked here so hiding the companion in
        // Settings between sessions cancels the reservation.
        if !companionExpected.isEmpty, companionExpected == lastSelection,
           !roadmapCompanionHidden {
            return true
        }
        // The dual-pane auto-default opens a diff/project split on restore
        // (applyDefaultPanesIfNeeded) whenever a selection exists to restore.
        if dualPaneDefault, !lastSelection.isEmpty,
           defaultSecondPane == "diff" || defaultSecondPane == "project" {
            return true
        }
        return false
    }

    /// The launch-time read, from the same UserDefaults keys the window's
    /// @AppStorage properties use. Called from the @State initializer so the
    /// FIRST frame already has the answer (no onAppear ordering race).
    static func expect(defaults: UserDefaults) -> Bool {
        let secondaryRaw = defaults.string(forKey: "commandem.lastSecondary") ?? ""
        let secondaryTab: String?
        if case .project(let project)? = PaneContent(encoded: secondaryRaw) {
            secondaryTab = ChatTabPrefs.tab(
                forKey: ChatRegistry.storageKey(for: project, secondary: true),
                defaults: defaults)
        } else {
            secondaryTab = nil
        }
        return expect(lastSecondaryRaw: secondaryRaw,
               companionExpected: defaults.string(forKey: "commandem.companionExpected") ?? "",
               lastSelection: defaults.string(forKey: "commandem.lastSelection") ?? "",
               defaultSecondPane: defaults.string(forKey: "commandem.defaultSecondPane")
                   ?? SecondPanePreference.defaultMode,
               dualPaneDefault: defaults.object(forKey: "commandem.dualPaneDefault") as? Bool ?? true,
               roadmapCompanionHidden: defaults.bool(forKey: "commandem.roadmapCompanionHidden"),
               savedSecondaryTab: secondaryTab)
    }
}
