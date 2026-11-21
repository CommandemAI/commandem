import AppKit
import SwiftUI

/// A native accessibility text element in the bounds of its visible SwiftUI text.
/// The overlay never intercepts selection or mouse events.
struct NativeAccessibleText: NSViewRepresentable {
    let identifier: String
    let label: String
    var value: String? = nil

    final class Element: NSView {
        override func hitTest(_ point: NSPoint) -> NSView? { nil }
    }

    func makeNSView(context: Context) -> Element {
        let view = Element(frame: .zero)
        view.setAccessibilityElement(true)
        view.setAccessibilityRole(.staticText)
        view.setAccessibilityIdentifier(identifier)
        return view
    }

    func updateNSView(_ view: Element, context: Context) {
        view.setAccessibilityLabel(label)
        view.setAccessibilityValue(value)
    }
}
