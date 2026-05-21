import AppKit
import SwiftUI

// CodeEditor is a SwiftUI wrapper around NSTextView with every
// automatic substitution turned OFF -- smart quotes, smart dashes,
// data detection, text replacement, spell-check, autocorrect. The
// default SwiftUI TextEditor exposes none of these toggles and ships
// them ON, which silently converts straight `"` into curly `"` `"` as
// the user types -- breaking TOML / JSON / any structured file format
// the user is trying to edit.
//
// Used by the polaris.toml editor in the Config tab and the Add
// Project wizard -- both edit TOML where one curly quote loses the
// project.
struct CodeEditor: NSViewRepresentable {
    @Binding var text: String

    func makeNSView(context: Context) -> NSScrollView {
        let scroll = NSTextView.scrollableTextView()
        scroll.hasVerticalScroller = true
        scroll.hasHorizontalScroller = false
        scroll.autohidesScrollers = true

        guard let tv = scroll.documentView as? NSTextView else {
            return scroll
        }

        // Disable every text-mangling default. Any one of these left
        // on can silently rewrite the user's input.
        tv.isAutomaticQuoteSubstitutionEnabled = false
        tv.isAutomaticDashSubstitutionEnabled = false
        tv.isAutomaticTextReplacementEnabled = false
        tv.isAutomaticDataDetectionEnabled = false
        tv.isAutomaticLinkDetectionEnabled = false
        tv.isAutomaticSpellingCorrectionEnabled = false
        tv.isContinuousSpellCheckingEnabled = false
        tv.isGrammarCheckingEnabled = false
        tv.smartInsertDeleteEnabled = false

        tv.isEditable = true
        tv.isRichText = false
        tv.allowsUndo = true
        tv.font = .monospacedSystemFont(ofSize: 13, weight: .regular)
        tv.textContainerInset = NSSize(width: 6, height: 6)
        // Wrap at the scroll-view width so the user doesn't have to
        // scroll horizontally for long lines.
        tv.textContainer?.widthTracksTextView = true

        tv.delegate = context.coordinator
        tv.string = text
        return scroll
    }

    func updateNSView(_ nsView: NSScrollView, context: Context) {
        guard let tv = nsView.documentView as? NSTextView else { return }
        // Only push the binding -> view when the strings actually
        // diverge; otherwise every keystroke would reset selection
        // + cursor.
        if tv.string != text { tv.string = text }
    }

    func makeCoordinator() -> Coordinator { Coordinator(text: $text) }

    final class Coordinator: NSObject, NSTextViewDelegate {
        var text: Binding<String>
        init(text: Binding<String>) { self.text = text }
        func textDidChange(_ note: Notification) {
            guard let tv = note.object as? NSTextView else { return }
            text.wrappedValue = tv.string
        }
    }
}
