import AppKit
import SwiftUI

// ComposerField is the chat input. It wraps an NSTextView so we can give
// it the chat convention plain SwiftUI TextField can't on macOS 13:
//   Return        -> send
//   Shift/Opt+Ret -> insert a newline
// It grows with content (the parent frames its height) and draws a
// placeholder when empty.
//
// It also drives inline completion (Claude-Code style): typing `@` pops a
// fuzzy list of the project's git-tracked files (inserts the path); a `/` at
// the start of a line pops the slash commands claude advertises. Both reuse
// NSTextView's native completion UI (list + arrow/tab/enter + insertion); the
// only custom parts are recognizing the @/​/ tokens and supplying candidates.
struct ComposerField: NSViewRepresentable {
    @Binding var text: String
    var placeholder: String
    var isEnabled: Bool
    var slashCommands: [String] = []
    var workingDir: String = ""
    var onSend: () -> Void
    // Called when Up is pressed in an EMPTY composer: the shell/Cursor idiom
    // for "recall my last message to edit". nil disables it.
    var onRecall: (() -> Void)? = nil

    func makeNSView(context: Context) -> NSScrollView {
        let scroll = NSScrollView()
        scroll.drawsBackground = false
        scroll.hasVerticalScroller = true
        scroll.autohidesScrollers = true
        scroll.borderType = .noBorder

        let tv = ComposerTextView()
        tv.delegate = context.coordinator
        tv.onSend = onSend
        tv.onRecall = onRecall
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

        context.coordinator.slashCommands = slashCommands
        context.coordinator.reloadFiles(workingDir)

        scroll.documentView = tv
        return scroll
    }

    func updateNSView(_ nsView: NSScrollView, context: Context) {
        guard let tv = nsView.documentView as? ComposerTextView else { return }
        if tv.string != text { tv.string = text }
        tv.onSend = onSend
        tv.onRecall = onRecall
        // Only assign when actually changed: placeholderString's didSet
        // marks the view needsDisplay, and updateNSView runs on EVERY
        // parent re-render -- which is once per streamed delta while a
        // reply flows. Reassigning the (unchanged) placeholder each time
        // forced a composer redraw per delta, which is the typing lag.
        if tv.placeholderString != placeholder { tv.placeholderString = placeholder }
        if tv.isEditable != isEnabled { tv.isEditable = isEnabled }
        context.coordinator.slashCommands = slashCommands
        context.coordinator.reloadFiles(workingDir)
    }

    func makeCoordinator() -> Coordinator { Coordinator(text: $text) }

    final class Coordinator: NSObject, NSTextViewDelegate {
        var text: Binding<String>
        var slashCommands: [String] = []
        private(set) var files: [String] = []
        private var loadedDir: String?
        private var wasInToken = false
        init(text: Binding<String>) { self.text = text }

        // Cache the project's git-tracked files (for @-mentions), loaded once
        // per working dir off the main thread.
        func reloadFiles(_ dir: String) {
            guard !dir.isEmpty, dir != loadedDir else { return }
            loadedDir = dir
            DispatchQueue.global(qos: .userInitiated).async { [weak self] in
                let list = Coordinator.gitFiles(dir)
                DispatchQueue.main.async { self?.files = list }
            }
        }

        private static func gitFiles(_ dir: String) -> [String] {
            let p = Process()
            p.executableURL = URL(fileURLWithPath: "/usr/bin/git")
            p.arguments = ["-C", dir, "ls-files"]
            let out = Pipe()
            p.standardOutput = out
            p.standardError = FileHandle.nullDevice
            do { try p.run() } catch { return [] }
            let data = out.fileHandleForReading.readDataToEndOfFile()
            p.waitUntilExit()
            return String(data: data, encoding: .utf8)?
                .split(separator: "\n").map(String.init) ?? []
        }

        func textDidChange(_ note: Notification) {
            guard let tv = note.object as? ComposerTextView else { return }
            text.wrappedValue = tv.string
            // Pop the completion list when the caret first ENTERS an @file or
            // /command token; NSTextView's session then live-filters as more
            // is typed, so we don't re-invoke complete() each keystroke (which
            // would close + reopen the panel and flicker). Deferred to the next
            // tick so it runs after the keystroke finishes (avoids re-entrancy
            // into the field editor, the same reason send() is deferred).
            let r = tv.rangeForUserCompletion
            let ns = tv.string as NSString
            var inToken = false
            if r.location != NSNotFound, r.length > 0, NSMaxRange(r) <= ns.length {
                let partial = ns.substring(with: r)
                inToken = partial.hasPrefix("@") || partial.hasPrefix("/")
            }
            if inToken && !wasInToken {
                DispatchQueue.main.async { tv.complete(nil) }
            }
            wasInToken = inToken
        }

        // Supply the completion candidates for the active @/​/ token. Returning
        // [] for anything else suppresses NSTextView's default dictionary
        // completions in the composer.
        func textView(_ tv: NSTextView, completions words: [String],
                      forPartialWordRange charRange: NSRange,
                      indexOfSelectedItem index: UnsafeMutablePointer<Int>?) -> [String] {
            let ns = tv.string as NSString
            guard charRange.location != NSNotFound, NSMaxRange(charRange) <= ns.length else { return [] }
            let partial = ns.substring(with: charRange)
            if partial.hasPrefix("@") {
                // Fuzzy-rank (fzf-style) so "usrhlp" finds "user_helpers.swift"
                // and the closest match sorts first -- not a raw substring list.
                let q = String(partial.dropFirst())
                return Fuzzy.rank(q, files, limit: 25)
            }
            if partial.hasPrefix("/") {
                let q = String(partial.dropFirst()).lowercased()
                return slashCommands.filter { q.isEmpty || $0.lowercased().contains(q) }
                    .sorted().prefix(25).map { "/\($0)" }
            }
            return []
        }

        // Return sends; Shift/Option+Return inserts a newline.
        func textView(_ tv: NSTextView, doCommandBy sel: Selector) -> Bool {
            // Up on an EMPTY composer recalls the last message to edit (the
            // shell/Cursor history idiom). With text present, Up moves the
            // caret as usual. Deferred like send() to avoid re-entrancy while
            // the field editor is still processing the keystroke.
            if sel == #selector(NSResponder.moveUp(_:)) {
                if tv.string.isEmpty, let recall = (tv as? ComposerTextView)?.onRecall {
                    Task { @MainActor in recall() }
                    return true
                }
                return false
            }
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
            Task { @MainActor in send?() }
            return true
        }
    }
}

// ComposerTextView adds a placeholder + a send hook to NSTextView, and routes
// @file / line-start-/command tokens through native completion.
final class ComposerTextView: NSTextView {
    var onSend: (() -> Void)?
    var onRecall: (() -> Void)?
    var placeholderString = "" { didSet { needsDisplay = true } }

    // The range NSTextView completes. Default is the current alphanumeric
    // word; we extend it to an @file token (kept whole through slashes + dots,
    // stopping only at whitespace) or a line-start /command token.
    override var rangeForUserCompletion: NSRange {
        let ns = string as NSString
        let sel = selectedRange()
        guard sel.length == 0, sel.location != NSNotFound, sel.location <= ns.length else {
            return super.rangeForUserCompletion
        }
        let caret = sel.location
        var i = caret
        while i > 0 {
            let c = ns.character(at: i - 1)
            if c == 0x20 || c == 0x0A || c == 0x09 { return super.rangeForUserCompletion } // whitespace
            if c == 0x40 { return NSRange(location: i - 1, length: caret - (i - 1)) }       // '@'
            if c == 0x2F {                                                                   // '/'
                let lineStart = (i - 1 == 0) || ns.character(at: i - 2) == 0x0A
                return lineStart ? NSRange(location: i - 1, length: caret - (i - 1))
                                 : super.rangeForUserCompletion
            }
            i -= 1
        }
        return super.rangeForUserCompletion
    }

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
