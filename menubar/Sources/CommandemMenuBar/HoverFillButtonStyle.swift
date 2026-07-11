import SwiftUI

// HoverFillButtonStyle gives a flat (claude-style) button the hover/press
// affordance that `.buttonStyle(.plain)` strips: a subtle rounded background
// that fades in under the pointer and deepens on press. Use it instead of
// .plain on icon controls that should react to the cursor (composer/toolbar
// buttons), so they aren't dead on hover the way only-the-toolbar-highlights
// felt. Reusable: apply `.buttonStyle(HoverFillButtonStyle())` anywhere.
struct HoverFillButtonStyle: ButtonStyle {
    var cornerRadius: CGFloat = 6
    var inset: CGFloat = 3

    func makeBody(configuration: Configuration) -> some View {
        HoverBody(configuration: configuration, cornerRadius: cornerRadius, inset: inset)
    }

    private struct HoverBody: View {
        let configuration: ButtonStyleConfiguration
        let cornerRadius: CGFloat
        let inset: CGFloat
        @State private var hovering = false

        var body: some View {
            configuration.label
                .padding(inset)
                .background(
                    RoundedRectangle(cornerRadius: cornerRadius)
                        .fill(Color.primary.opacity(
                            configuration.isPressed ? 0.16 : (hovering ? 0.09 : 0)))
                )
                .contentShape(RoundedRectangle(cornerRadius: cornerRadius))
                .onHover { hovering = $0 }
                .animation(Motion.animation(.easeOut(duration: 0.12)), value: hovering)
        }
    }
}

// HoverFillModifier is the same hover affordance for views that aren't
// Buttons -- a Menu's label, in particular, since ButtonStyle doesn't reach
// a Menu. It carries its own @State, so `.hoverFill()` works inside a
// computed property with no parent state.
struct HoverFillModifier: ViewModifier {
    var cornerRadius: CGFloat = 6
    @State private var hovering = false

    func body(content: Content) -> some View {
        content
            .background(
                RoundedRectangle(cornerRadius: cornerRadius)
                    .fill(Color.primary.opacity(hovering ? 0.09 : 0))
            )
            .onHover { hovering = $0 }
            .animation(Motion.animation(.easeOut(duration: 0.12)), value: hovering)
    }
}

extension View {
    func hoverFill(cornerRadius: CGFloat = 6) -> some View {
        modifier(HoverFillModifier(cornerRadius: cornerRadius))
    }
}
