import SwiftUI

/// The chat pane's header actions behind ONE overflow menu (design review
/// 2026-11-11, macOS #2): "Saved history", "Mission checks..." and "Browse
/// saved history" used to be three separate links stacked above the
/// transcript. Pure model so every action's reachability is testable.
enum ChatHeaderMenu {
    struct Item: Equatable { let id: String; let title: String; let enabled: Bool }

    static func items(browseAvailable: Bool, browsing: Bool,
                      hasCheckScope: Bool, checksDisabled: Bool,
                      rawShown: Bool = false) -> [Item] {
        [Item(id: "browse", title: "Browse saved history", enabled: browseAvailable && !browsing),
         Item(id: "checks",
              title: hasCheckScope ? "Mission checks and Debrief\u{2026}" : "Mission checks\u{2026}",
              enabled: !checksDisabled),
         Item(id: "raw", title: rawShown ? "Show formatted chat" : "Show raw stream", enabled: true)]
    }
}
