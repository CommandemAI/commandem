import SwiftUI

/// Selection markers for menu items — a text checkmark, never an SF Symbol.
///
/// `Label(title, systemImage: "checkmark")` is the obvious spelling and it is
/// expensive in exactly the place it gets used. Every symbol label makes
/// SwiftUI resolve an ACCESSIBILITY DESCRIPTION for the symbol
/// (AccessibilityImageLabel.SystemSymbolTextStorage ->
/// AXSwiftUIDescriptionForSymbolName -> uncached
/// _CFBundleCopyLocalizedString), and a Menu builds its content EAGERLY, so
/// that lookup runs for every item on every evaluation.
///
/// Measured twice. Removing it from the composer menu did not help the mode
/// menu one file over, because the guard test was scoped to a single file --
/// the user hit it again by changing a project's tool-permission mode
/// (154 samples in SystemSymbolTextStorage, 142 in
/// AXSwiftUIDescriptionForSymbolName).
///
/// A leading "✓ " carries the same meaning to sighted users and to VoiceOver
/// (it is part of the item's text) and resolves nothing.
@ViewBuilder
func menuCheck(_ title: String, selected: Bool) -> some View {
    Text(selected ? "✓ \(title)" : "   \(title)")
}
