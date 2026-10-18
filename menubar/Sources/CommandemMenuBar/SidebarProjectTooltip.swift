import SwiftUI

/// Rich project cards replace native project-information tooltips. Reused rows
/// without a card keep their original help, including its accessibility value.
/// The choice follows the row's card capability, never its palette or hover
/// phase, so theme previews cannot flip the branch containing row content.
struct SidebarProjectTooltip: ViewModifier {
    let showsCard: Bool
    let legacyText: String

    @ViewBuilder
    func body(content: Content) -> some View {
        if showsCard {
            content
        } else {
            content.help(legacyText)
        }
    }
}

extension View {
    func sidebarProjectTooltip(showsCard: Bool, legacyText: String) -> some View {
        modifier(SidebarProjectTooltip(showsCard: showsCard, legacyText: legacyText))
    }
}
