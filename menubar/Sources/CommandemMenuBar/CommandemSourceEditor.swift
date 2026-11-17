import AppKit
import CommandemLanguages
import CodeEditSourceEditor
import CodeEditTextView
import SwiftUI

/// Moves the editor to a requested line, exactly once per request.
///
/// The editor's own state binding applies a cursor position only at mount (an
/// upstream fault: it compares the state with itself), and the text view's
/// scrollSelectionToVisible does nothing for a bare caret. So an explicit jump
/// (a clicked file link or check finding, Cmd-L) goes through the controller:
/// set the caret, then center its line. Line heights are estimates until laid
/// out, so the scroll is re-settled on the next two run loop turns; a newer
/// request supersedes the pending passes. Nothing re-applies an old request, so
/// a theme change or refresh after the user scrolls away never jumps back.
final class EditorJumper: TextViewCoordinator {
    private weak var controller: TextViewController?
    private var pendingLine: Int?
    private var generation = 0

    func prepareCoordinator(controller: TextViewController) {
        self.controller = controller
        // The text view is not loaded yet while the controller is being built;
        // apply a held request on the next turn.
        if pendingLine != nil {
            DispatchQueue.main.async { [weak self] in
                guard let self, let line = self.pendingLine else { return }
                self.pendingLine = nil
                self.jump(toLine: line)
            }
        }
    }

    func destroy() {
        controller = nil
        generation += 1
    }

    /// A request before the editor exists is held and applied once it does.
    func jump(toLine line: Int) {
        guard let controller, controller.textView != nil else { pendingLine = line; return }
        generation += 1
        let mine = generation
        controller.setCursorPositions([CursorPosition(line: line, column: 1)])
        Self.centerCaret(controller)
        for delay in [0.0, 0.15] {
            DispatchQueue.main.asyncAfter(deadline: .now() + delay) { [weak self, weak controller] in
                guard let self, let controller, self.generation == mine else { return }
                Self.centerCaret(controller)
            }
        }
    }

    private static func centerCaret(_ controller: TextViewController) {
        guard let textView = controller.textView, let scrollView = controller.scrollView,
              let offset = textView.selectionManager.textSelections.first?.range.location else { return }
        textView.layoutManager.layoutLines()
        guard let rect = textView.layoutManager.rectForOffset(offset) else { return }
        let clip = scrollView.contentView
        let maxY = max(0, (scrollView.documentView?.frame.height ?? 0) - clip.bounds.height)
        let targetY = min(max(0, rect.midY - clip.bounds.height / 2), maxY)
        clip.scroll(to: NSPoint(x: clip.bounds.origin.x, y: targetY))
        scrollView.reflectScrolledClipView(clip)
    }
}

// CommandemSourceEditor is the app's REAL code editor: a themed wrapper around
// CodeEditSourceEditor (TextKit2 + tree-sitter), replacing the plain-NSTextView
// CodeEditor. It brings live syntax highlighting for any tree-sitter language,
// a line-number gutter, and find/replace -- the second deliberate Swift dep
// after SwiftTerm, on the same "don't hand-roll a real editor" reasoning (the
// dependency doctrine's sanctioned case). Like the terminal, it honors AppTheme:
// dark/light follows the appearance mode, the caret + selection follow the
// accent, and the font follows the chat font-size pref -- so it's a themed
// commandem surface, not a foreign black box.
//
// Language is detected from the file URL when there is one (editing a real file),
// or from a short extension hint ("toml", "md") for the pathless config editors.
struct CommandemSourceEditor: View {
    @Binding var text: String
    var fileURL: URL? = nil

    /// External jump request (phase 153: the check-findings bar sets it; the
    /// editor consumes + clears). Optional so every existing call site is
    /// untouched.
    var jumpLine: Binding<Int?>? = nil
    var languageHint: String? = nil // extension-like hint when there's no URL
    // EXPERIMENTAL optional focus tracking; nil keeps existing callers untracked.
    var onEditingEnded: (() -> Void)? = nil
    @FocusState private var editorFocused: Bool

    @AppStorage(ThemePrefs.modeKey) private var appearanceMode = "system"
    @AppStorage(ThemePrefs.accentKey) private var accentName = "system"
    @ThemeGeneration private var themeGen  // live theme reload
    @AppStorage(ChatAppearancePrefs.sizeKey) private var chatFontSize = "100"

    @State private var editorState = SourceEditorState()
    @State private var jumper = EditorJumper()
    // Go-to-line prompt state (Cmd-L). See goToLineField / jumpToLine.
    @State private var showGoToLine = false
    @State private var goToLineInput = ""

    private var isDark: Bool {
        switch AppearanceMode(rawValue: appearanceMode) {
        case .dark: return true
        case .light: return false
        default: return NSApp.effectiveAppearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
        }
    }

    private var accentNS: NSColor {
        if let c = AccentChoice(rawValue: accentName)?.color { return NSColor(c) }
        return .controlAccentColor
    }

    private var fontSize: CGFloat { ChatAppearancePrefs.size(chatFontSize) }

    private var language: CodeLanguage {
        if let url = fileURL {
            return .detectLanguageFrom(url: url)
        }
        if let hint = languageHint, !hint.isEmpty {
            return .detectLanguageFrom(url: URL(fileURLWithPath: "buffer.\(hint)"))
        }
        return .default
    }

    var body: some View {
        let _ = themeGen  // re-render when a theme is imported/activated
        let editor = SourceEditor(
            $text,
            language: language,
            configuration: SourceEditorConfiguration(
                appearance: .init(
                    theme: ThemeStore.current.map { CommandemEditorTheme.fromTheme($0, accent: accentNS) }
                        ?? (isDark ? CommandemEditorTheme.dark(accent: accentNS)
                            : CommandemEditorTheme.light(accent: accentNS)),
                    font: .monospacedSystemFont(ofSize: fontSize, weight: .regular),
                    wrapLines: true
                ),
                // The pathless config editors (Brief directives, the TOML/manifest
                // buffers) are narrow; a minimap just steals ~15% of their width
                // and clips text. Keep it only for real code files (fileURL set),
                // where it aids navigation.
                peripherals: .init(showMinimap: fileURL != nil)
            ),
            state: $editorState,
            coordinators: [jumper]
        )
        // Public SwiftUI focus tracking on this representable is a prototype,
        // not a proven native CodeEdit blur bridge. Candidate controls must
        // admit the real editor -> owned button transition before using it.
        return Group {
            if onEditingEnded != nil {
                editor.focused($editorFocused)
                    .onChange(of: editorFocused) { old, new in
                        if old && !new { onEditingEnded?() }
                    }
            } else {
                editor
            }
        }
        // Minor-edit-parity commands CodeEditSourceEditor doesn't ship keybound.
        // (Comment-toggle ⌘/, indent ⌘[/], find ⌘F, jump-to-def ⌘⌃J come free.)
        // Hidden key-equivalent buttons: a command-modified shortcut is a menu
        // key equivalent, processed before the editor's keyDown, so it fires
        // even while the editor is first responder. Arrow shortcuts use ⌃⌘ to
        // avoid hijacking the editor's own ⌥-arrow word navigation.
        .background {
            Group {
                Button("") { applyLineOp(.duplicate) }
                    .keyboardShortcut("d", modifiers: [.command, .shift])
                Button("") { applyLineOp(.moveUp) }
                    .keyboardShortcut(.upArrow, modifiers: [.command, .control])
                Button("") { applyLineOp(.moveDown) }
                    .keyboardShortcut(.downArrow, modifiers: [.command, .control])
                // Go-to-line: the ONE editor command the dep ships nothing for
                // (it handles comment-toggle and indent itself). Cmd-L is the
                // conventional binding and is otherwise unclaimed in this app.
                Button("") { goToLineInput = ""; showGoToLine = true }
                    .keyboardShortcut("l", modifiers: .command)
            }
            .opacity(0).frame(width: 0, height: 0).accessibilityHidden(true)
        }
        // Anchored to the editor rather than presented as a sheet: a modal for
        // "jump to line 40" is heavier than the action deserves, and a popover
        // dismisses on Escape for free.
        .popover(isPresented: $showGoToLine, arrowEdge: .top) {
            goToLineField
        }
        // External jumps (check-findings bar): consume on change AND on
        // appear, so a jump requested before the editor mounted still lands.
        .onChange(of: jumpLine?.wrappedValue) { _, _ in consumeExternalJump() }
        .onAppear { consumeExternalJump() }
    }

    @ViewBuilder private var goToLineField: some View {
        HStack(spacing: Space.xs) {
            Text("Line")
                .font(.caption).foregroundStyle(.secondary)
            TextField("", text: $goToLineInput)
                .textFieldStyle(.roundedBorder)
                .frame(width: 70)
                .onSubmit(jumpToLine)
            Button("Go", action: jumpToLine)
                .keyboardShortcut(.defaultAction)
                .disabled(EditorLineOps.resolveGoToLine(text, input: goToLineInput) == nil)
        }
        .padding(Space.sm)
    }

    // jumpToLine moves the caret via the editor's PUBLIC state binding -- no
    // controller reference needed. Out-of-range input clamps to the last line
    // (see resolveGoToLine); unusable input leaves the caret alone.
    private func consumeExternalJump() {
        guard let b = jumpLine, let line = b.wrappedValue else { return }
        jumper.jump(toLine: line)
        b.wrappedValue = nil
    }

    private func jumpToLine() {
        defer { showGoToLine = false }
        guard let line = EditorLineOps.resolveGoToLine(text, input: goToLineInput) else { return }
        jumper.jump(toLine: line)
    }

    private enum LineOp { case duplicate, moveUp, moveDown }

    // applyLineOp runs a pure line transform at the caret's current line (read
    // from the reliably-reported cursor state) and writes the new text back.
    private func applyLineOp(_ op: LineOp) {
        let line = editorState.cursorPositions?.first?.start.line ?? 1
        let r: EditorLineOps.Result
        switch op {
        case .duplicate: r = EditorLineOps.duplicate(text, line: line)
        case .moveUp: r = EditorLineOps.moveUp(text, line: line)
        case .moveDown: r = EditorLineOps.moveDown(text, line: line)
        }
        guard r.text != text else { return }
        text = r.text
    }
}

// CommandemEditorTheme builds CodeEditSourceEditor EditorThemes that match the app:
// a One-Dark-ish dark scheme and a GitHub-ish light scheme, with the caret +
// selection tinted to the app accent so the editor reads as part of commandem.
enum CommandemEditorTheme {
    private static func c(_ hex: String) -> NSColor { NSColor(Color(hex: hex)) }
    private static func a(_ hex: String, bold: Bool = false, italic: Bool = false) -> EditorTheme.Attribute {
        EditorTheme.Attribute(color: c(hex), bold: bold, italic: italic)
    }

    static func dark(accent: NSColor) -> EditorTheme {
        EditorTheme(
            text: a("ABB2BF"),
            insertionPoint: accent,
            invisibles: a("3B4048"),
            background: c("1E2127"),
            lineHighlight: c("2C313A"),
            selection: accent.withAlphaComponent(0.30),
            keywords: a("C678DD", bold: true),
            commands: a("61AFEF"),
            types: a("E5C07B"),
            attributes: a("D19A66"),
            variables: a("E06C75"),
            values: a("56B6C2"),
            numbers: a("D19A66"),
            strings: a("98C379"),
            characters: a("98C379"),
            comments: a("5C6370", italic: true)
        )
    }

    static func light(accent: NSColor) -> EditorTheme {
        EditorTheme(
            text: a("1F2328"),
            insertionPoint: accent,
            invisibles: a("D0D7DE"),
            background: c("FFFFFF"),
            lineHighlight: c("F6F8FA"),
            selection: accent.withAlphaComponent(0.25),
            keywords: a("CF222E", bold: true),
            commands: a("0550AE"),
            types: a("953800"),
            attributes: a("0550AE"),
            variables: a("953800"),
            values: a("0A3069"),
            numbers: a("0550AE"),
            strings: a("0A3069"),
            characters: a("0A3069"),
            comments: a("6E7781", italic: true)
        )
    }

    // fromTheme builds an EditorTheme from an imported VS Code theme -- editor
    // bg/fg (phase 1) + the syntax token colors mapped Go-side (phase 2). Any
    // missing color falls back to the theme foreground so the editor is never
    // uncolored. lineHighlight is the background nudged 8% toward the text.
    static func fromTheme(_ th: LoadedTheme, accent: NSColor) -> EditorTheme {
        let bg = NSColor(hex: th.editorBackground) ?? c("1E2127")
        let fg = NSColor(hex: th.editorForeground) ?? c("ABB2BF")
        let s = th.syntax
        func at(_ hex: String, bold: Bool = false, italic: Bool = false) -> EditorTheme.Attribute {
            EditorTheme.Attribute(color: NSColor(hex: hex) ?? fg, bold: bold, italic: italic)
        }
        return EditorTheme(
            text: EditorTheme.Attribute(color: fg),
            insertionPoint: accent,
            invisibles: EditorTheme.Attribute(color: NSColor(hex: s.comment) ?? fg),
            background: bg,
            lineHighlight: bg.blended(withFraction: 0.08, of: fg) ?? bg,
            selection: accent.withAlphaComponent(0.30),
            keywords: at(s.keyword, bold: true),
            commands: at(s.function),
            types: at(s.type),
            attributes: at(s.constant),
            variables: at(s.variable),
            values: at(s.constant),
            numbers: at(s.number),
            strings: at(s.string),
            characters: at(s.string),
            comments: at(s.comment, italic: true)
        )
    }
}
