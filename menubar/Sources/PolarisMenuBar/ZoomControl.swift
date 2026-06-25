import AppKit
import SwiftUI

// ZoomControl is the composer's chat text-size control. Unlike a plain
// Menu it SHOWS the current size, lets you scroll over it to step the
// size up/down, and still click to pick a value from a menu. macOS
// scroll-wheel handling needs AppKit, hence the NSViewRepresentable.
struct ZoomControl: NSViewRepresentable {
    @Binding var sizeName: String
    let sizes: [String] // small -> large, e.g. ["Small", "Medium", "Large"]

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    func makeNSView(context: Context) -> ZoomButton {
        let b = ZoomButton()
        b.isBordered = false
        b.bezelStyle = .roundRect
        b.imagePosition = .imageLeading
        b.image = NSImage(systemSymbolName: "textformat.size",
                          accessibilityDescription: "Text size")
        b.imageHugsTitle = true
        b.font = .systemFont(ofSize: 11, weight: .medium)
        b.contentTintColor = .secondaryLabelColor
        b.coordinator = context.coordinator
        b.target = context.coordinator
        b.action = #selector(Coordinator.clicked(_:))
        b.setContentHuggingPriority(.required, for: .horizontal)
        b.setContentCompressionResistancePriority(.required, for: .horizontal)
        return b
    }

    func updateNSView(_ b: ZoomButton, context: Context) {
        context.coordinator.parent = self
        // Show the zoom as a percentage (a legacy "Medium" renders as 100%).
        b.title = " " + String(ChatAppearancePrefs.percent(sizeName)) + "%"
        b.toolTip = "Chat text size — scroll to change, click to pick"
    }

    final class Coordinator: NSObject {
        var parent: ZoomControl
        init(_ p: ZoomControl) { parent = p }

        // direction: +1 = larger, -1 = smaller. Clamps at the ends.
        func step(_ direction: Int) {
            // Tolerate a legacy qualitative value by mapping it to its numeric
            // equivalent first, so scrolling works without a click-pick first.
            let i = parent.sizes.firstIndex(of: parent.sizeName)
                ?? parent.sizes.firstIndex(of: String(ChatAppearancePrefs.percent(parent.sizeName)))
                ?? parent.sizes.count / 2
            let j = max(0, min(parent.sizes.count - 1, i + direction))
            if j != i { parent.sizeName = parent.sizes[j] }
        }

        @objc func clicked(_ sender: ZoomButton) {
            let menu = NSMenu()
            for s in parent.sizes {
                let item = NSMenuItem(title: s + "%", action: #selector(pick(_:)), keyEquivalent: "")
                item.target = self
                item.representedObject = s
                item.state = (ChatAppearancePrefs.percent(s) == ChatAppearancePrefs.percent(parent.sizeName)) ? .on : .off
                menu.addItem(item)
            }
            menu.popUp(positioning: nil,
                       at: NSPoint(x: 0, y: sender.bounds.height + 4), in: sender)
        }

        @objc func pick(_ item: NSMenuItem) {
            if let s = item.representedObject as? String { parent.sizeName = s }
        }
    }

    final class ZoomButton: NSButton {
        weak var coordinator: Coordinator?
        private var accum: CGFloat = 0

        // Scroll up over the control = larger, down = smaller. Accumulate
        // so a single notch (or a flick of a trackpad) steps exactly once.
        override func scrollWheel(with event: NSEvent) {
            accum += event.scrollingDeltaY
            let threshold: CGFloat = 6
            if accum >= threshold { coordinator?.step(1); accum = 0 } // up -> larger
            else if accum <= -threshold { coordinator?.step(-1); accum = 0 }
        }
    }
}
