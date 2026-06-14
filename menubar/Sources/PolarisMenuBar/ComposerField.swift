import AppKit
import SwiftUI

// ComposerField is the chat input. It wraps an NSTextView so we can give
// it the chat convention plain SwiftUI TextField can't on macOS 13:
//   Return        -> send
//   Shift/Opt+Ret -> insert a newline
// It grows with content (the parent frames its height) and draws a
// placeholder when empty.
struct ComposerField: NSViewRepresentable {
    @Binding var text: String
    var placeholder: String
    var isEnabled: Bool
    var onSend: () -> Void

    func makeNSView(context: Context) -> NSScrollView {
        let scroll = NSScrollView()
        scroll.drawsBackground = false
        scroll.hasVerticalScroller = true
        scroll.autohidesScrollers = true
        scroll.borderType = .noBorder

        let tv = ComposerTextView()
        tv.delegate = context.coordinator
        tv.onSend = onSend
        tv.string = text
        tv.placeholderString = placeholder
        tv.font = .systemFont(ofSize: NSFont.systemFontSize)
        tv.isRichText = false
        tv.drawsBackground = false
        tv.allowsUndo = true
        tv.textContainerInset = NSSize(width: 4, height: 5)
        tv.isAutomaticQuoteSubstitutionEnabled = false
        tv.isAutomaticDashSubstitutionEnabled = false

        // Required NSTextView-in-NSScrollView geometry: without these the
        // view can fail to lay out / crash. Mirrors what
        // NSTextView.scrollableTextView() configures.
        let big = CGFloat.greatestFiniteMagnitude
        tv.minSize = NSSize(width: 0, height: 0)
        tv.maxSize = NSSize(width: big, height: big)
        tv.isVerticallyResizable = true
        tv.isHorizontallyResizable = false
        tv.autoresizingMask = [.width]
        tv.textContainer?.containerSize = NSSize(width: 0, height: big)
        tv.textContainer?.widthTracksTextView = true

        scroll.documentView = tv
        return scroll
    }

    func updateNSView(_ nsView: NSScrollView, context: Context) {
        guard let tv = nsView.documentView as? ComposerTextView else { return }
        if tv.string != text { tv.string = text }
        tv.onSend = onSend
        // Only assign when actually changed: placeholderString's didSet
        // marks the view needsDisplay, and updateNSView runs on EVERY
        // parent re-render -- which is once per streamed delta while a
        // reply flows. Reassigning the (unchanged) placeholder each time
        // forced a composer redraw per delta, which is the typing lag.
        if tv.placeholderString != placeholder { tv.placeholderString = placeholder }
        if tv.isEditable != isEnabled { tv.isEditable = isEnabled }
    }

    func makeCoordinator() -> Coordinator { Coordinator(text: $text) }

    final class Coordinator: NSObject, NSTextViewDelegate {
        var text: Binding<String>
        init(text: Binding<String>) { self.text = text }

        func textDidChange(_ note: Notification) {
            guard let tv = note.object as? NSTextView else { return }
            text.wrappedValue = tv.string
        }

        // Return sends; Shift/Option+Return inserts a newline.
        func textView(_ tv: NSTextView, doCommandBy sel: Selector) -> Bool {
            guard sel == #selector(NSResponder.insertNewline(_:)) else { return false }
            let mods = NSApp.currentEvent?.modifierFlags ?? []
            if mods.contains(.shift) || mods.contains(.option) {
                tv.insertNewlineIgnoringFieldEditor(nil)
                return true
            }
            // Defer to the next runloop tick: running send() here would
            // mutate SwiftUI state (and rebuild this view) WHILE the text
            // view is still processing the keystroke -- a re-entrancy that
            // can crash. Async lets the event finish first.
            let send = (tv as? ComposerTextView)?.onSend
            DispatchQueue.main.async { send?() }
            return true
        }
    }
}

// ComposerTextView adds a placeholder + a send hook to NSTextView.
final class ComposerTextView: NSTextView {
    var onSend: (() -> Void)?
    var placeholderString = "" { didSet { needsDisplay = true } }

    override func draw(_ rect: NSRect) {
        super.draw(rect)
        guard string.isEmpty, !placeholderString.isEmpty else { return }
        let attrs: [NSAttributedString.Key: Any] = [
            .foregroundColor: NSColor.placeholderTextColor,
            .font: font ?? .systemFont(ofSize: NSFont.systemFontSize),
        ]
        placeholderString.draw(at: NSPoint(x: 8, y: 5), withAttributes: attrs)
    }
}
